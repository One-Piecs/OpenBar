package main

import (
	"context"
	"slices"
	"time"

	"candle/market"
	"candle/chanlun"
)

// chanDataFresh reports whether live market data is fresh enough to display a forward forecast.
func (a *application) chanDataFresh() bool {
	if a.marketHistoryUncertain(){return false}
	if a.replay.active {
		return true
	}
	return a.err == "" && !a.loading && a.stream != reconnecting
}

// clearStaleReconnect drops the websocket-disconnect latch once merged bars
// show the canonical feed is current. Hub 1m data keeps flowing via HTTP/vendor
// recovery while the socket is down; without this the forecast stays paused
// forever because the smallest period expires its grace window first.
func (a *application) clearStaleReconnect() {
	if a.stream != reconnecting || a.replay.active || a.err != "" || a.loading ||
		len(a.bars) == 0 || a.marketHistoryUncertain() || !a.marketLastBarCurrent() {
		return
	}
	a.stream = subscribed
}

func (a *application) marketLastBarCurrent() bool {
	iv, ok := intervalOf(a.interval)
	if !ok || iv.ms >= 86_400_000 {
		return true
	}
	last := a.bars[len(a.bars)-1]
	closeAt, closeOK := chanListedClose(a.symbol, analysisSessionTag(a, a.symbol), a.interval, last.T)
	if !closeOK {
		closeAt = barClose(last.T, iv)
	}
	now := time.Now().UnixMilli() + a.clock
	if now < closeAt {
		return now >= last.T
	}
	return now-closeAt <= 2*iv.ms
}

func (a *application) activeChanForecastSide(f chanForecast) (chanForecastSide, bool) {
	if f.Status != "ready" || f.Direction == "neutral" {
		return chanForecastSide{}, false
	}
	sideName := f.Direction
	if a.chanForecastGen == a.gen && a.chanForecastPick != 0 {
		if a.chanForecastPick > 0 {
			sideName = "long"
		} else {
			sideName = "short"
		}
	}
	side := f.Long
	if sideName == "short" {
		side = f.Short
	}
	if side.Status != "ready" {
		return chanForecastSide{}, false
	}
	return side, true
}

// syncChanSeries owns Chan's analysis, asynchronous plan and snapshot lifecycle.
func (a *application) syncChanSeries(ind *indicator, k *indKind, s *series, bars []market.Bar) {
	if k.key == forkChanKind {
		s.ensureChanState()
		s.evidence = chanEvidence(bars, a.symbol, a.interval)
		if !a.replay.active {
			s.replayPlan = nil
		}
	}
	if k.key == forkChanKind && len(bars) >= 3 {
		scope,source,basis:=a.chanMarketIdentity()
		showVWAP := chanShowBreakoutVWAP(ind.Params)
		planKey := a.chanPlanInputKey(bars,ind.Params[0]!=0,showVWAP)
		fresh := a.chanDataFresh()
		if a.replay.active && fresh {
			a.syncChanReplayPlans(ind, s, bars)
			if s.planKey != planKey {
				s.clearReplayPlanDetails()
			}
		}
		if !fresh {
			s.planReady=false
			s.planKey=""
			s.higher,s.higherAsOf,s.higherInput=chanHigher{},0,nil
		} else if s.planKey != planKey && !s.planBusy {
			previous, previousLast := s.plans, s.planLast
			previousBars := s.planBars
			previousVWAP := s.breakoutVWAP
			previousCalibration:=s.calibrationCache
			previousHigher,previousHigherAsOf:=s.higher,s.higherAsOf
			canResume := s.planReady && s.planGen == a.gen && s.planScope==scope && s.planOld == (ind.Params[0] != 0) && !a.replay.active && !s.planReplay
			cell := a.cell
			work := a.chanWorkContext()
			indicatorID:=ind.ID
			generation, replaying := a.gen, a.replay.active
			rth := a.chanRTH()
			planPath := a.chanPlansPath()
			store := &a.planStore
			s.planBusy = true
			if !replaying {
				s.planReady = false
			}
			snapshot := slices.Clone(bars)
			symbol, interval := a.symbol, a.interval
			mkt := analysisMarketOf(symbol)
			higherInterval := chanHigherInterval(mkt, symbol, interval)
			feed := a.feedOf(symbol)
			old := ind.Params[0] != 0
			session := analysisSessionTag(a, symbol)
			asOf := chanForecastAvailableAt(symbol, session, source, chanForecastBar{Bar:snapshot[len(snapshot)-1]}, interval)
			var listedFeed market.Feed
			var listedPeer []market.Bar
			if higherInterval != "" && market.IsListed(symbol) && source == "hub" {
				if closeAt, ok := chanListedClose(symbol,session,interval,snapshot[len(snapshot)-1].T); ok && closeAt == asOf {
					listedFeed = a.chanListedHigherFeed(symbol,basis)
					if listedFeed != nil && a.waveFeed == nil {
						listedPeer,_ = a.existingBarsSnapshot(symbol,higherInterval,asOf)
					}
				}
			}
			snapshotInput := new(chanSnapshotInput{
				Market:     mkt,
				Interval:   interval,
				Symbol:     symbol,
				Source: source, Adjustment:basis, HistoryHash:analysisBarsHash(snapshot),
				Count:      len(snapshot),
				FirstTime:  snapshot[0].T,
				LastBar:    snapshot[len(snapshot)-1],
				HasLastBar: true,
			})
			a.spawn(func() {
				var plans [2]chanPlan
				if !replaying {
					resumed := false
					if canResume {
						plans, resumed = resumeChanPlans(snapshot, old, previous, previousLast, previousBars)
					}
					if !resumed {
						if saved, ok := store.get(planPath, symbol, interval, old, rth,scope); ok &&
							(scope=="" || chanCheckpointMatches(snapshot,saved.InputFirst,saved.Last.T,saved.InputCount,saved.InputHash)) {
							plans, resumed = resumeChanPlans(snapshot, old, saved.plans(), saved.Last.toMarketBar(), saved.tailBars())
						}
					}
					if !resumed {
						plans = rebuildChanPlans(snapshot, old)
					}
				}
				calibrationBars:=previousBars
				if !canResume{previousCalibration=chanlun.CalibrationCache{};calibrationBars=nil}
				calibration,calibrationCache:=chanlun.CalibrateAppend(snapshot,old,assessChan(snapshot,analyzeChan(snapshot,old)),previousCalibration,calibrationBars)
				higher := chanHigher{Interval: higherInterval, Status: "unavailable"}
				if canResume&&previousHigher.Status=="ready"&&previousHigher.Interval==higherInterval&&previousHigherAsOf==asOf&&slices.Equal(previousBars,snapshot)&&(!market.IsListed(symbol)||listedFeed!=nil){
					// A display-parameter toggle on the same closed input is not
					// a new higher-period history observation.
					higher=previousHigher
				} else if listedFeed != nil {
					higher = chanListedHigherResult(listedPeer,symbol,session,higherInterval,asOf,old)
					if higher.Status != "ready" {
						ctx,cancel := context.WithTimeout(work,12*time.Second)
						hb,err := listedFeed.Klines(ctx,symbol,higherInterval,asOf,1000)
						cancel()
						if err != nil {
							higher = chanHigher{Interval:higherInterval,Status:"error"}
						} else {
							higher = chanListedHigherResult(hb,symbol,session,higherInterval,asOf,old)
						}
					}
				} else if higherInterval != "" && !market.IsListed(symbol) {
					higher.Status = "insufficient"
					higherIV, _ := intervalOf(higherInterval)
					ctx, cancel := context.WithTimeout(work, 12*time.Second)
					hb, err := feed.Klines(ctx, symbol, higherInterval, asOf, 1000)
					cancel()
					if err != nil {
						higher.Status = "error"
					} else {
						hb = slices.DeleteFunc(hb, func(b market.Bar) bool { return barClose(b.T, higherIV) > asOf })
						higher.Bars = len(hb)
						if len(hb) > 0 {
							higher.AsOf = barClose(hb[len(hb)-1].T, higherIV)
						}
						if len(hb) >= 35 {
							available := barClose(hb[len(hb)-1].T, higherIV)
							if asOf-available > 2*higherIV.ms {
								higher.Status = "stale"
							} else {
								b := assessChan(hb, analyzeChan(hb, old))
								higher.Direction = chanlun.HigherDirection(b)
								higher.Status = "ready"
							}
						}
					}
				}

				if work.Err()!=nil {
					a.post(func(){a.on(cell,func(){s.planBusy=false})})
					return
				}
				vwap := chanBreakoutVWAP{}
				if showVWAP {
					if canResume && previousVWAP.Status!="" && len(previousBars)<=len(snapshot) && slices.Equal(previousBars,snapshot[:len(previousBars)]) {
						vwap=computeChanBreakoutVWAP(snapshot,symbol,session,source,interval,old,len(previousBars),previousVWAP)
					} else {
						vwap=computeChanBreakoutVWAP(snapshot,symbol,session,source,interval,old,0,chanBreakoutVWAP{})
					}
				}
				breakout := chanBreakout{}
				flow := market.SpotFlow{}
				flowReady := false
				if !market.IsListed(symbol) && !market.IsPerp(symbol) {
					breakout = chanRecentBreakout(snapshot, interval, old)
					if breakout.Found && (symbol == "BTCUSDT" || symbol == "ETHUSDT") {
						if bin, ok := feed.(market.Binance); ok {
							ctx, cancel := context.WithTimeout(work, 8*time.Second)
							var err error
							flow, err = bin.BreakoutFlow(ctx, symbol, breakout.Start, breakout.End, breakout.Boundary, breakout.Close, breakout.Up)
							cancel()
							flowReady = err == nil
						}
					}
				}
				a.post(func() {
					a.on(cell,func(){
					s.planBusy=false
					if work.Err()!=nil || cell.gen != generation || cell.series[indicatorID]!=s || !a.chanDataFresh() ||
						!a.chanPlanRequestCurrent(planKey,indicatorID) {
						return
					}
					// Persist only the accepted input, not a stale worker's result.
					if !replaying {
						_ = store.put(planPath,symbol,interval,old,rth,plans,snapshot,scope)
						s.planScope = scope
						s.plans = plans
						s.planLast = snapshot[len(snapshot)-1]
						s.planBars = snapshot
						s.planGen = generation
						s.planOld = old
						s.planReplay = false
						s.planReady = true
					}
					s.calibration = calibration
					s.calibrationCache=calibrationCache
					s.higher = higher
					s.higherAsOf = asOf
					s.higherInput = snapshotInput
					s.breakout = breakout
					s.breakoutVWAP = vwap
					s.flow = flow
					s.flowReady = flowReady
					s.planKey = planKey
					s.planBusy = false
					a.repaintAnalysisResult(cell)
					})
				})
			})
		}
	} else if k.key == forkChanKind {
		s.planReady = false
		s.planKey = ""
		s.higher = chanHigher{}
		s.higherAsOf = 0
		s.higherInput = nil
	}
	if k.key == forkChanKind {
		var firstTime int64
		var lastBar, lastClosed market.Bar
		if len(a.bars) > 0 {
			firstTime = a.bars[0].T
			lastBar = a.bars[len(a.bars)-1]
		}
		if len(bars) > 0 {
			lastClosed = bars[len(bars)-1]
		}
		scope,source,basis:=a.chanMarketIdentity()
		fkey := chanForecastCacheKey{
			gen:        a.gen,
			marketScope:scope,
			historyHash:analysisBarsHash(bars),
			symbol:     a.symbol,
			interval:   a.interval,
			totalBars:  len(a.bars),
			closedBars: len(bars),
			firstTime:  firstTime,
			lastBar:    lastBar,
			lastClosed: lastClosed,
			old:        ind.Params[0] != 0,
			replay:     a.replay.active,
			higher:     s.higher,
			higherAsOf: s.higherAsOf,
			higherInput: s.higherInput,
		}
		if s.forecastKey != fkey || s.forecastDraft.ModelVersion == "" {
			fbars := make([]chanForecastBar, 0, len(bars))
			for _, b := range bars {
				fbars = append(fbars, chanForecastBar{Bar: b, Open: false})
			}
			ctx := chanForecastContext{
				Market:   analysisMarketOf(a.symbol),
				Symbol:   a.symbol,
				Interval: a.interval,
				Source:source, Adjustment:basis,
			}
			analysis := chanForecastAnalysis{
				Chart:       s.structure,
				Bias:        s.bias,
				RuleVersion: chanAnalysisRuleVersion,
			}
			if len(bars) > 0 {
				analysis.LastClosedTime = bars[len(bars)-1].T
				analysis.Input = new(chanSnapshotInput{
					Market:     ctx.Market,
					Interval:   ctx.Interval,
					Symbol:     ctx.Symbol,
					Source:source, Adjustment:basis, HistoryHash:fkey.historyHash,
					Count:      len(bars),
					FirstTime:  bars[0].T,
					LastBar:    bars[len(bars)-1],
					HasLastBar: true,
				})
				if s.higherInput != nil && s.higherAsOf > 0 {
					analysis.Confluence = buildChanConfluenceSnapshot(bars, a.symbol, a.interval, s.evidence, s.higher, s.higherInput, s.higherAsOf)
				}
			}
			session := analysisSessionTag(a,ctx.Symbol)
			s.forecastDraft = buildChanForecastWithClock(fbars, analysis, ctx, func(b chanForecastBar, interval string) int64 {
				return chanForecastAvailableAt(ctx.Symbol, session,ctx.Source,b,interval)
			})
			s.forecastKey = fkey
		}
		a.syncChanForecastSnapshot(s, bars, ind.Params[0] != 0)
	}
}

type chanForecastCacheKey struct {
	gen        int
	marketScope string
	historyHash uint64
	symbol     string
	interval   string
	totalBars  int
	closedBars int
	firstTime  int64
	lastBar    market.Bar
	lastClosed market.Bar
	old        bool
	replay     bool
	higher     chanHigher
	higherAsOf int64
	higherInput *chanSnapshotInput
}

