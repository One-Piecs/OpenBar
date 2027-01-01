package main

import (
	"context"
	"slices"
	"sync/atomic"
	"time"

	"candle/market"
)

// runMarketFeed owns the shared chart subscription lifecycle. The UI still
// owns applying bars, replay state and signal baselines. Keep that boundary
// and callback ordering unchanged; the optional provider capability lives
// in market, not in the core application.
func (a *application) runMarketFeed(ctx context.Context, f *sharedFeed, feed market.Feed, sym, iv string) {
	providerInterval := intradayOf(iv)
	var bars []market.Bar
	var err error
	var initialSource *marketSourceEpoch
	previewed := false
	if lb, ok := feed.(market.ChartFeed); ok {
		lb = lb.WithChartVendorOHLCV(lb.UseVendorOHLCV(sym, providerInterval))
		feed = lb // chart-local copy; Watch/other Feed consumers are unchanged.
		if store := a.chartStore(); store != nil {
			for _, id := range chartSQLiteCandidates(feed, sym, providerInterval) {
				cached, cacheErr := store.readLatest(ctx, id, firstPageBars, false)
				if cacheErr != nil || len(cached) == 0 {
					continue
				}
				a.postStream(sym, nil, func() {
					if ctx.Err() != nil || a.feeds[f.key] != f {
						return
					}
					f.preview = true
					a.each(f, func() {
						a.feedPage = &feedPage{bars: cached}
						if !a.replay.restoring() {
							a.bars, a.loading, a.atStart = slices.Clone(cached), false, false
							a.historyChanged()
						}
					})
				})
				break
			}
		}
		var source market.ChartSource
		var verified bool
		endpoint := &market.ChartEndpointScope{}
		bars, source, verified, err = lb.ChartSeedWithStatus(endpoint.Context(ctx), sym, providerInterval, func(reason string) { f.marketDiagnostic.Store(&reason) })
		if err == nil {
			if store := a.chartStore(); store != nil && len(bars) > 0 {
				if id, valid := chartSQLiteIdentity(feed, sym, providerInterval, source); valid {
					state := cachePending
					if verified {
						state = cacheVerified
					}
					_ = store.upsert(ctx, id, bars, state, bars[0].T, bars[len(bars)-1].T)
				}
			}
			initialSource = f.beginMarketSourceAt(source, endpoint, lb.ChartVendorOHLCV(), !verified)
			if source == market.ChartHub && verified {
				f.marketDiagnostic.Store(nil)
			}
		}
	} else {
		bars, err = initialKlines(ctx, feed, sym, providerInterval, firstPageBars, func(cached []market.Bar) {
			previewed = true
			a.postStream(sym, nil, func() {
				if ctx.Err() != nil || a.feeds[f.key] != f {
					return
				}
				f.preview = true
				page := &feedPage{bars: cached}
				a.each(f, func() {
					a.feedPage = page
					if a.replay.restoring() { // its cut waits for the live bars: the cached go past it
						return
					}
					a.bars, a.loading, a.atStart = page.bars, false, len(cached) < firstPageBars
					a.historyChanged()
				})
			})
		})
	}
	if ctx.Err() != nil {
		return
	}
	if _, chartFeed := feed.(market.ChartFeed); !chartFeed {
		for n := 1; !previewed && len(bars) == 0 && n <= throttleTries; n++ {
			until, ok := throttledUntil(err)
			if !ok {
				break
			}
			refused, why := err, shorten(errText(err), 160)
			a.postStream(sym, nil, func() {
				if ctx.Err() != nil || a.feeds[f.key] != f {
					return
				}
				a.each(f, func() {
					a.loading, a.err = false, why
					if n == 1 {
						a.notifyReplayThrottled(refused, false)
					}
				})
			})
			if !awaitThrottle(ctx, until, n) {
				return
			}
			bars, err = initialKlines(ctx, feed, sym, providerInterval, firstPageBars, nil)
			if ctx.Err() != nil {
				return
			}
		}
	}
	initialBars, initialErr := bars, err
	a.postStream(sym, nil, func() {
		bars, err := initialBars, initialErr
		if ctx.Err() != nil || a.feeds[f.key] != f || f.marketSource.Load() != initialSource {
			return
		}
		if previewed && err != nil && len(bars) == 0 {
			a.each(f, func() {
				a.stream = reconnecting
				a.notifyReplayThrottled(err, false)
			})
			return
		}
		if err != nil && len(bars) == 0 && a.feeds[f.key] == f {
			delete(a.feeds, f.key)
		}
		if previewed {
			a.refreshPreview(f, bars, sym, iv)
			if err != nil {
				a.each(f, func() { a.atStart = false })
			}
			return
		}
		page := &feedPage{bars: slices.Clone(bars)}
		a.each(f, func() {
			a.loading, a.err = false, ""
			if err != nil {
				a.err = shorten(errText(err), 160)
				if len(bars) == 0 {
					a.notifyReplayThrottled(err, true)
					return
				}
			}
			a.cell.marketSource = initialSource
			if initialSource == nil {
				a.feedPage, a.bars = page, page.bars
			} else {
				a.feedPage, a.bars = nil, slices.Clone(bars)
			}
			if initialSource == nil {
				a.atStart = err == nil && len(bars) < firstPageBars
			} else {
				a.atStart = len(bars) < fullPageBars && !initialSource.vendorOHLCV
			}
			a.resumeReplay()
			a.historyChanged()
			if err == nil && a.trades() {
				a.strategySignalHook()
			}
			if (iv == "1h" || iv == "1d") && a.waveData != nil {
				a.invalidateWaveInputs(sym, iv)
			}
		})
		if err == nil {
			if initialSource != nil && initialSource.vendorOHLCV && !initialSource.vendorSeedPending.Load() {
				initialSource.lastVendorAt = time.Now().UnixMilli()
				initialSource.vendorTailChangedAt = initialSource.lastVendorAt
				if len(bars) > 0 {
					initialSource.vendorTail = bars[len(bars)-1]
				}
				if p, ok := market.ParseInterval(providerInterval); ok && p.Intraday() {
					initialSource.vendorAlertClosedThrough = marketVendorElapsedThrough(bars, initialSource.lastVendorAt, p.Ms())
				}
			}
			a.seedIndicatorAlerts(sym, iv, bars)
		}
	})
	if err != nil && !previewed && len(bars) == 0 {
		return
	}
	if _, isChartFeed := feed.(market.ChartFeed); !isChartFeed {
		for wait := time.Second; previewed && len(bars) == 0; wait = min(wait*2, 30*time.Second) {
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
			bars, err = initialKlines(ctx, feed, sym, providerInterval, firstPageBars, nil)
			if ctx.Err() != nil {
				return
			}
			if len(bars) > 0 {
				got, retryErr := bars, err
				a.postStream(sym, nil, func() {
					if ctx.Err() != nil || a.feeds[f.key] != f {
						return
					}
					a.refreshPreview(f, got, sym, iv)
					if retryErr != nil {
						a.each(f, func() { a.atStart = false })
					}
				})
			}
		}
	}
	if lb, ok := feed.(market.ChartFeed); ok {
		go a.reconcileMarketBars(ctx, f, lb, sym, iv)
		// Verify the recent closed tail soon after initial cache-first seed.
		if initialSource != nil && initialSource.source == market.ChartHub {
			select {
			case f.previewRecovery <- struct{}{}:
			default:
			}
		}
	}
	pause := time.Second
	for {
		var heard atomic.Bool
		onBar := func(bar market.Bar, closed bool, _ int64) {
			heard.Store(true)
			sourceEpoch := f.marketSource.Load()
			state := f.recoveryAt(sourceEpoch)
			state.watermark.mark(bar.T)
			a.postStream(sym, nil, func() {
				if ctx.Err() != nil || a.feeds[f.key] != f || f.marketSource.Load() != sourceEpoch || !sourceEpoch.endpointCurrent() {
					return
				}
				if sourceEpoch != nil && sourceEpoch.source == market.ChartHub {
					// A closed vendor snapshot is stronger than the Hub's
					// locally assembled trade stream, even when its frame
					// arrives later. Re-query conflicts; never replay them.
					if sealed, conflict := sourceEpoch.vendorClosed.check(bar); sealed {
						if conflict {
							if state.integrity.note(market.CandleIntegrityNotice{Times: []int64{bar.T}}) && a.share == f {
								a.resetTradingChartContext()
							}
							f.requestPreviewRecovery(iv, time.Now().UnixMilli())
						}
						return
					}
				}
				if closed && sourceEpoch != nil && sourceEpoch.source == market.ChartHub {
					f.closedThrough = max(f.closedThrough, bar.T)
				}
				var liveBars []market.Bar
				now := time.Now().UnixMilli()
				wasCandleMissing := sourceEpoch != nil && sourceEpoch.candles.overdue(now)
				if sourceEpoch == nil {
					a.receiveBars(f, []market.Bar{bar}, false)
				}
				a.each(f, func() {
					if a.cell.marketSource != sourceEpoch {
						return
					}
					a.stream = live
					if sourceEpoch != nil {
						a.feedPage = nil
						a.addBars([]market.Bar{bar})
					}
					if a.trades() {
						a.strategySignalHook()
					}
					liveBars = a.live()
					if sourceEpoch != nil && sourceEpoch.source == market.ChartHub {
						if len(liveBars) > 0 && bar.T == liveBars[len(liveBars)-1].T {
							sourceEpoch.lastBarAt = now
						}
						sourceEpoch.candles.cover(liveBars)
					}
					// The watchlist's quote keeps up with the chart's newest bar.
					if q, ok := a.quotes[sym]; ok && q.ExchangeTime == 0 && len(liveBars) > 0 && bar.T == liveBars[len(liveBars)-1].T && a.fresherThanQuote(bar) {
						q.Last = bar.C
						a.quotes[sym] = q
						a.refreshWatch()
					}
				})
				if len(liveBars) > 0 && !state.integrity.uncertain() && state.recoveryAnchor.Load() == 0 && (sourceEpoch == nil || !sourceEpoch.candles.overdue(time.Now().UnixMilli())) {
					if wasCandleMissing {
						// The row that resolves missing history is a recovery
						// boundary, not a newly discovered trading signal.
						a.seedIndicatorAlerts(sym, iv, liveBars)
						return
					}
					if a.quotes[sym].ExchangeTime == 0 && a.barPricesAreQuotes(sym, iv) {
						a.onPrice(sym, bar.C)
					}
					a.checkIndicatorAlerts(sym, iv, liveBars, closed)
				}
			})
		}
		if lb, ok := feed.(market.ChartFeed); ok {
			sourceEpoch := f.marketSource.Load()
			if sourceEpoch == nil {
				return
			}
			lb.StreamChart(ctx, sym, providerInterval, sourceEpoch.source, market.ChartStreamHooks{
				Endpoint: sourceEpoch.endpoint,
				FormingOrdered: func(b market.Bar, at int64, order market.CandleStreamOrder) {
					if epoch := f.marketSource.Load(); epoch != nil && epoch.vendorOHLCV && epoch.endpointCurrent() && ctx.Err() == nil {
						a.publishVendorForming(ctx, f, epoch, b, at, order)
						if market.MarketTraceEnabled(sym, iv) {
							market.TraceMarket(market.MarketTraceRecord{Kind: "forming_received", Symbol: sym, Period: iv, At: at, Bar: &b, Frame: &market.VendorForming{Bar: b, At: at, Order: order}})
						}
						if b.T > 0 && b.V > 0 {
							epoch.candles.observe(market.CandlePricePreview{T: b.T, Session: b.Session, HasTradeActivity: true}, at)
						}
					}
				},
				Activity: func() {
					if epoch := f.marketSource.Load(); epoch != nil && epoch.vendorOHLCV && epoch.endpointCurrent() && ctx.Err() == nil {
						heard.Store(true)
						now := time.Now().UnixMilli()
						epoch.vendorActivity.Store(now)
						f.requestPreviewRecovery(iv, now)
					}
				},
				Bar: func(source market.ChartSource, b market.Bar, closed bool, at int64) {
					if epoch := f.marketSource.Load(); epoch != nil && epoch.source == source && epoch.endpointCurrent() {
						onBar(b, closed, at)
					}
				},
				Connection: func(source market.ChartSource, ready bool) {
					epoch := f.marketSource.Load()
					if epoch == nil || epoch.source != source || ctx.Err() != nil {
						return
					}
					a.postStream(sym, nil, func() {
						if ctx.Err() != nil || a.feeds[f.key] != f || f.marketSource.Load() != epoch {
							return
						}
						a.each(f, func() {
							if a.cell.marketSource != epoch {
								return
							}
							if !ready {
								a.stream = reconnecting
							} else if a.stream != live {
								a.stream = subscribed
							}
						})
					})
				},
				Preview: func(p market.CandlePricePreview) {
					if f.marketSource.Load().endpointCurrent() {
						a.publishCandlePreview(ctx, f, iv, p)
						if market.MarketTraceEnabled(sym, iv) {
							market.TraceMarket(market.MarketTraceRecord{Kind: "preview_received", Symbol: sym, Period: iv, Preview: &p})
						}
					}
				},
				Repair: func() {
					if ctx.Err() == nil {
						select {
						case f.recoverMarket <- struct{}{}:
						default:
						}
					}
				},
				Correction: func(rows []market.Bar) { a.applyHubHistoryCorrections(ctx, f, sym, iv, rows) },
				Integrity: func(n market.CandleIntegrityNotice) {
					epoch := f.marketSource.Load()
					if ctx.Err() != nil || epoch == nil || epoch.source != market.ChartHub || !epoch.endpointCurrent() {
						return
					}
					if !epoch.integrity.note(n) {
						return
					}
					a.postStream(sym, nil, func() {
						if ctx.Err() != nil || a.feeds[f.key] != f || f.marketSource.Load() != epoch || !epoch.endpointCurrent() {
							return
						}
						if a.share == f && epoch.integrity.uncertain() {
							a.resetTradingChartContext()
						}
					})
				},
				Diagnostic: func(reason string) { f.marketDiagnostic.Store(&reason) },
				SwitchEpoch: func(source market.ChartSource, rows []market.Bar, verified bool, endpoint *market.ChartEndpointScope) {
					if store := a.chartStore(); store != nil && len(rows) > 0 {
						if id, valid := chartSQLiteIdentity(feed, sym, providerInterval, source); valid {
							state := cachePending
							if verified {
								state = cacheVerified
							}
							_ = store.upsert(ctx, id, rows, state, rows[0].T, rows[len(rows)-1].T)
						}
					}
					if source == market.ChartHub && verified {
						f.marketDiagnostic.Store(nil)
					}
					a.replaceMarketSourceAt(ctx, f, sym, iv, source, rows, endpoint, lb.ChartVendorOHLCV(), !verified)
				},
			})
		} else {
			feed.Stream(ctx, sym, providerInterval, onBar)
		}
		if ctx.Err() != nil {
			return
		}
		if heard.Load() {
			pause = time.Second
		}
		a.postStream(sym, nil, func() {
			a.each(f, func() { a.stream = reconnecting })
		})
		select {
		case <-ctx.Done():
			return
		case <-time.After(pause):
		}
		pause = min(pause*2, 30*time.Second)
		sourceEpoch := f.marketSource.Load()
		var got []market.Bar
		var err error
		if lb, ok := feed.(market.ChartFeed); ok && sourceEpoch != nil {
			if sourceEpoch.source == market.ChartHub {
				// The existing recovery loop checks both the vendor
				// attestation and concurrent push watermark. Never merge
				// a cached Hub ring as reconnect history.
				select {
				case f.recoverMarket <- struct{}{}:
				default:
				}
				continue
			}
			got, err = lb.ChartKlinesAt(ctx, sym, providerInterval, 0, 1000, sourceEpoch.source)
		} else {
			got, err = feed.Klines(ctx, sym, providerInterval, 0, 1000)
		}
		if len(got) > 0 && (err == nil || sourceEpoch == nil) {
			partial := err != nil
			a.postStream(sym, nil, func() {
				if ctx.Err() != nil || a.feeds[f.key] != f || f.marketSource.Load() != sourceEpoch || !sourceEpoch.endpointCurrent() {
					return
				}
				a.each(f, func() {
					if a.cell.marketSource != sourceEpoch {
						return
					}
					// Away longer than a page: start over rather than leave a
					// hole, the replay of the bars before it too.
					live := a.live()
					_, isHub := feed.(market.ChartFeed)
					disjoint := len(live) == 0 || got[0].T > live[len(live)-1].T
					if isHub && len(live) > 0 {
						disjoint = !marketRecoveryOverlaps(live, got)
					}
					if disjoint {
						if partial {
							a.atStart = false
							return
						}
						if isHub && len(live) > 0 {
							f.requireMarketAnchorAt(sourceEpoch, live[len(live)-1].T)
							if a.trades() {
								a.resetTradingChartContext()
							}
							return
						}
						a.resetWaveReplayState()
						a.replay, a.glide = replayState{}, glide{}
						a.bars, a.atStart, a.view.offset = slices.Clone(got), len(got) < 1000, a.home()
						if (iv == "1h" || iv == "1d") && a.waveData != nil {
							a.invalidateWaveInputs(sym, iv)
						}
						return
					}
					a.addBars(got)
					if partial {
						a.atStart = false
					}
				})
			})
		}
	}
}
