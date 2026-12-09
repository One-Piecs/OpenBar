package main

import (
	"context"
	"strings"
	"time"

	"candle/market"
)

// recoverFeedGap follows Binance's reconnect path: request the missing history
// range, then merge it by candle open time with the continuing live stream.
func (a *application) recoverFeedGap(f *sharedFeed, feed market.Feed, symbol, interval string, previous, current int64) {
	iv, ok := market.ParseInterval(interval)
	if !ok || !iv.Intraday() || current-previous <= iv.Ms() || f.recovering || f.ctx == nil {
		return
	}
	missing := int((current - previous) / iv.Ms())
	if market.IsUSStock(symbol) {
		missing = expectedUSBarsBetween(previous, current, iv.Ms(), strings.HasSuffix(f.key, " eth"))
	}
	limit := missing + 2
	if limit <= 2 {
		return
	}
	f.recovering = true
	epoch := f.feedEpoch
	limit = min(limit, 1000)
	a.spawn(func() {
		ctx, cancel := context.WithTimeout(f.ctx, 30*time.Second)
		defer cancel()
		bars, err := feed.Klines(ctx, symbol, interval, current-1, limit)
		requestErr := ctx.Err()
		a.post(func() {
			if f.feedEpoch != epoch {
				return
			}
			f.recovering = false
			if err != nil || requestErr != nil || a.feeds[f.key] != f || f.ctx.Err() != nil {
				return
			}
			var missed []market.Bar
			for _, bar := range bars {
				if bar.T > previous && bar.T < current {
					missed = append(missed, bar)
				}
			}
			if len(missed) == 0 {
				return
			}
			a.each(f, func() { a.addBars(missingFeedRows(a.live(),missed)) })
		})
	})
}

// recoverFeedBootstrap checks the recent history page once when a feed opens.
// A live stream can bridge a gap between updates, but it cannot reveal a hole
// already present inside the initial page. Only refetch when that page has a
// plausible missing interval, and then only request its recent tail.
func (a *application) recoverFeedBootstrap(f *sharedFeed, feed market.Feed, symbol, interval string, initial []market.Bar) {
	if f.bootstrapChecked {
		return
	}
	f.bootstrapChecked = true
	epoch := f.feedEpoch
	iv, ok := market.ParseInterval(interval)
	if !ok || !iv.Intraday() || !hasRecentFeedGap(f.key, symbol, iv.Ms(), initial) {
		return
	}
	a.spawn(func() {
		ctx, cancel := context.WithTimeout(f.ctx, 30*time.Second)
		defer cancel()
		bars, err := feed.Klines(ctx, symbol, interval, 0, 128)
		requestErr := ctx.Err()
		a.post(func() {
			if f.feedEpoch != epoch || err != nil || requestErr != nil || a.feeds[f.key] != f || f.ctx.Err() != nil || len(bars) == 0 {
				return
			}
			a.each(f, func() { a.addBars(missingFeedRows(a.live(),bars)) })
		})
	})
}

func hasRecentFeedGap(key, symbol string, interval int64, bars []market.Bar) bool {
	if interval <= 0 || len(bars) < 2 {
		return false
	}
	start := max(1, len(bars)-128)
	extended := strings.HasSuffix(key, " eth")
	for i := start; i < len(bars); i++ {
		previous, current := bars[i-1].T, bars[i].T
		if current-previous <= interval {
			continue
		}
		missing := int((current - previous) / interval)
		if market.IsUSStock(symbol) {
			missing = expectedUSBarsBetween(previous, current, interval, extended)
		} else {
			missing--
		}
		if missing > 0 {
			return true
		}
	}
	return false
}

func expectedUSBarsBetween(previous, current, interval int64, extended bool) int {
	if interval <= 0 || current <= previous {
		return 0
	}
	count := 0
	for at := previous + interval; at < current && count < 1000; at += interval {
		local := time.UnixMilli(at).In(newYork)
		weekday := local.Weekday()
		if weekday == time.Saturday || weekday == time.Sunday {
			if !extended || !market.IsUSOvernightTime(local) {
				continue
			}
		} else if !extended {
			if market.USSession(at) != market.SessionRegular {
				continue
			}
		} else if local.Hour() >= 4 && local.Hour() < 20 || market.IsUSMaintenancePause(local) {
			// The daytime session is active on weekdays, except the scheduled
			// maintenance break. Overnight has its own Sunday-Friday schedule.
			if local.Hour() < 4 || !market.IsUSMaintenancePause(local) {
				count++
			}
			continue
		}
		if extended && market.IsUSOvernightTime(local) || !extended && market.USSession(at) == market.SessionRegular {
			count++
		}
	}
	return count
}

// Repair queries run concurrently with live updates. Their response can
// only fill still-missing labels, never replace a row adopted meanwhile.
// Ordinary provider stream/reconnect remains the correction path.
func missingFeedRows(current,repair []market.Bar)[]market.Bar{
	existing:=make(map[int64]struct{},len(current))
	for _,b:=range current{existing[b.T]=struct{}{}}
	out:=make([]market.Bar,0,len(repair))
	for _,b:=range repair{
		if _,ok:=existing[b.T];ok{continue}
		existing[b.T]=struct{}{}
		out=append(out,b)
	}
	return out
}
