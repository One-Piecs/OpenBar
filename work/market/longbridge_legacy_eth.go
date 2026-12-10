package market

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	json "encoding/json/v2"
)

// Legacy ETH compatibility only. Native vendor OHLCV charts never use
// quote-driven aggregation here. Capable Hub subscriptions retire this
// bridge after the first validated dedicated preview.
var (
	hubOvernightStartDelay   = 300 * time.Millisecond
	hubOvernightIdleCheck    = 15 * time.Second
	hubOvernightRolloverWait = 1500 * time.Millisecond
	hubOvernightPollOverride time.Duration
)

type usOvernightState struct {
	lastNativePush atomic.Int64
	mu             sync.Mutex
	curBar         Bar
	hasCurBar      bool
	curQuoteTime   int64
}

func isUSOvernightLiveWindow(t time.Time) bool {
	return IsUSOvernightTime(t)
}

// usExtendedBridgeSession identifies the active scheduled ETH window. The
// event's actual tradeSession must agree; wall clock alone is not a trade.
func usExtendedBridgeSession(t time.Time) string {
	if IsUSOvernightTime(t) {
		return "Overnight"
	}
	local := t.In(newYork)
	if local.Weekday() == time.Saturday || local.Weekday() == time.Sunday {
		return ""
	}
	switch USSession(t.UnixMilli()) {
	case SessionPre:
		return "Pre"
	case SessionPost:
		return "Post"
	}
	return ""
}

func hubOvernightPollInterval(interval string) time.Duration {
	if hubOvernightPollOverride > 0 {
		return hubOvernightPollOverride
	}
	switch interval {
	case "1m":
		return 4 * time.Second
	case "2m", "3m", "5m":
		return 6 * time.Second
	case "10m", "15m", "20m", "30m", "45m":
		return 12 * time.Second
	case "1h", "2h", "3h", "4h":
		return 22 * time.Second
	default:
		return 10 * time.Second
	}
}

func hubOvernightCacheWindowSec(interval string) int64 {
	switch interval {
	case "1m":
		return 4
	case "2m", "3m", "5m":
		return 6
	case "10m", "15m", "20m", "30m", "45m":
		return 11
	case "1h", "2h", "3h", "4h":
		return 21
	default:
		return 11
	}
}

func usOvernightBarStart(unixSec, ivMs int64) int64 {
	local := time.Unix(unixSec, 0).In(newYork)
	midnight := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, newYork)
	mins := max(1, int(ivMs/60_000))
	curMin := local.Hour()*60 + local.Minute()
	startMin := (curMin / mins) * mins
	return midnight.Add(time.Duration(startMin) * time.Minute).UnixMilli()
}

// runUSOvernightBridge covers all US extended sessions when the native
// candle stream is quiet, including pre/post and the quarantined overnight
// session. Quote-driven prices are provisional until kline reconciliation.
func (h Longbridge) runUSOvernightBridge(
	ctx context.Context,
	symbol, hs, interval string,
	iv Interval,
	state *usOvernightState,
	emit func(Bar, bool, int64),
) {
	timer := time.NewTimer(hubOvernightStartDelay)
	select {
	case <-ctx.Done():
		timer.Stop()
		return
	case <-timer.C:
	}

	emittedClosed := make(map[int64]Bar, 8)
	for ctx.Err() == nil {
		now := hubNow()
		if usExtendedBridgeSession(now) == "" || now.Unix()-state.lastNativePush.Load() < 10 {
			wait := time.NewTimer(hubOvernightIdleCheck)
			select {
			case <-ctx.Done():
				wait.Stop()
				return
			case <-wait.C:
			}
			continue
		}

		sessCtx, cancelSess := context.WithCancel(ctx)
		rolloverCh := make(chan struct{}, 1)
		signalRollover := func() {
			select {
			case rolloverCh <- struct{}{}:
			default:
			}
		}

		pollOnce := func() {
			pollStartSec := hubNow().Unix()
			bars, err := h.hubKlines(sessCtx, symbol, interval, 0, 3)
			if err != nil || len(bars) == 0 {
				return
			}
			nowMs := hubNow().UnixMilli()
			type closedItem struct {
				bar    Bar
				closed bool
			}
			var toEmit []closedItem
			last := bars[len(bars)-1]

			for _, b := range bars[:len(bars)-1] {
				if prev, seen := emittedClosed[b.T]; !seen || prev != b {
					emittedClosed[b.T] = b
					toEmit = append(toEmit, closedItem{bar: b, closed: true})
				}
			}
			if len(emittedClosed) > 8 {
				for ts := range emittedClosed {
					if ts < bars[0].T {
						delete(emittedClosed, ts)
					}
				}
			}

			state.mu.Lock()
			switch {
			case !state.hasCurBar || last.T > state.curBar.T:
				state.curBar = last
				state.hasCurBar = true
				state.curQuoteTime = 0
				toEmit = append(toEmit, closedItem{bar: last, closed: false})
			case last.T < state.curBar.T:
				// Poll caught the just-finished bucket slightly before the new bar opened upstream.
				toEmit = append(toEmit, closedItem{bar: last, closed: false})
			default:
				cur := state.curBar
				cur.O = last.O
				if last.H > cur.H {
					cur.H = last.H
				}
				if last.L < cur.L || cur.L == 0 {
					cur.L = last.L
				}
				if last.Session != "" {
					cur.Session = last.Session
				}
				cacheWin := hubOvernightCacheWindowSec(interval)
				if state.curQuoteTime > 0 && state.curQuoteTime >= pollStartSec-cacheWin {
					cur.V = max(last.V, cur.V)
				} else {
					cur.C = last.C
					cur.V = last.V
				}
				state.curBar = cur
				toEmit = append(toEmit, closedItem{bar: cur, closed: false})
			}
			state.mu.Unlock()

			for _, item := range toEmit {
				emit(item.bar, item.closed, nowMs)
			}
		}

		// Seed authoritative bar state before live quote pushes begin mutating curBar.
		pollOnce()

		var quoteWG sync.WaitGroup
		quoteWG.Go(func() {
			req := map[string]any{"action": "subscribe", "symbols": []string{hs}, "channels": []string{"quote"}}
			for sessCtx.Err() == nil {
				_ = h.stream(sessCtx, req, func(msg []byte) error {
					var v struct {
						Type string   `json:"type"`
						Data hubQuote `json:"data"`
					}
					if err := json.Unmarshal(msg, &v); err != nil {
						return err
					}
					if v.Type != "quote" && v.Type != "quote_snapshot" {
						return nil
					}
					nowT := hubNow()
					if usExtendedBridgeSession(nowT) == "" || nowT.Unix()-state.lastNativePush.Load() < 10 {
						return nil
					}
					var price float64
					var tickSec int64
					var curVol int64
					hasTradeActivity := false
					switch v.Type {
					case "quote_snapshot":
						latest, _ := v.Data.latest()
						if latest.Last == nil || *latest.Last <= 0 {
							return nil
						}
						price, tickSec = *latest.Last, latest.Time
					case "quote":
						if !strings.EqualFold(v.Data.Session, usExtendedBridgeSession(nowT)) || v.Data.Last == nil || *v.Data.Last <= 0 {
							return nil
						}
						price, tickSec, curVol = *v.Data.Last, v.Data.Time, v.Data.CurrentVol
						hasTradeActivity = v.Data.CurrentVol > 0 || v.Data.Volume > 0
					}
					if price <= 0 || tickSec <= 0 {
						return nil
					}
					tickTime := time.Unix(tickSec, 0)
					session := usExtendedBridgeSession(tickTime)
					if session == "" || session != usExtendedBridgeSession(nowT) || tickSec < nowT.Unix()-120 {
						return nil
					}
					tickMs := tickSec * 1000
					var toEmit *Bar
					shouldRollover := false

					state.mu.Lock()
					if tickSec < state.curQuoteTime {
						state.mu.Unlock()
						return nil
					}
					switch {
					case state.hasCurBar && tickMs >= state.curBar.T && tickMs < state.curBar.T+iv.Ms():
						b := state.curBar
						b.C = price
						if price > b.H {
							b.H = price
						}
						if price < b.L {
							b.L = price
						}
						// Pre/post quotes are a provisional price view, not a
						// complete trade tape. Leave volume to the kline pull.
						if session == "Overnight" && curVol > 0 {
							b.V += float64(curVol)
						}
						state.curBar = b
						state.curQuoteTime = tickSec
						toEmit = &b
					case iv.Ms() <= 3_600_000 && (!state.hasCurBar || tickMs >= state.curBar.T+iv.Ms()) && tickSec >= nowT.Unix()-120:
						if session == "Overnight" || hasTradeActivity {
							newT := usOvernightBarStart(tickSec, iv.Ms())
							volume := float64(0)
							if session == "Overnight" {
								volume = float64(max(0, curVol))
							}
							b := Bar{
								T:       newT,
								O:       price,
								H:       price,
								L:       price,
								C:       price,
								V:       volume,
								Session: session,
							}
							state.curBar = b
							state.hasCurBar = true
							state.curQuoteTime = tickSec
							toEmit = &b
							shouldRollover = true
						}
					case state.hasCurBar && tickMs >= state.curBar.T+iv.Ms():
						shouldRollover = true
					}
					state.mu.Unlock()

					if shouldRollover {
						signalRollover()
					}
					if toEmit != nil {
						emit(*toEmit, false, nowT.UnixMilli())
					}
					return nil
				})
				if sessCtx.Err() != nil {
					return
				}
				retry := time.NewTimer(time.Second)
				select {
				case <-sessCtx.Done():
					retry.Stop()
					return
				case <-retry.C:
				}
			}
		})

		pollTicker := time.NewTicker(hubOvernightPollInterval(interval))
		var rolloverTimer *time.Timer
		var rolloverC <-chan time.Time

		for sessCtx.Err() == nil {
			now = hubNow()
			if usExtendedBridgeSession(now) == "" || now.Unix()-state.lastNativePush.Load() < 10 {
				break
			}
			select {
			case <-sessCtx.Done():
			case <-pollTicker.C:
				pollOnce()
			case <-rolloverCh:
				if rolloverTimer == nil {
					rolloverTimer = time.NewTimer(hubOvernightRolloverWait)
					rolloverC = rolloverTimer.C
				}
			case <-rolloverC:
				rolloverTimer = nil
				rolloverC = nil
				pollOnce()
			}
		}

		if rolloverTimer != nil {
			rolloverTimer.Stop()
		}
		pollTicker.Stop()
		cancelSess()
		quoteWG.Wait()
	}
}

