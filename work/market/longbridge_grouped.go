package market

import (
	"context"
	"fmt"
	"slices"
	"time"
)

// KlineReader is the history-only subset of a Feed.
type KlineReader interface {
	Klines(context.Context, string, string, int64, int) ([]Bar, error)
}

func LongbridgeNativePeriod(interval string) bool {
	return slices.Contains(hubPeriods, interval)
}

// LongbridgeGroupedKlines is the original V2 grouping path, shared by V2
// HTTP and V3 Native. It never changes the underlying provider or session.
// A positive sourceBudget bounds Native's interactive history requests;
// zero retains the original V2 request size. A budget-limited page may be
// shorter than limit without implying the start of available history.
func LongbridgeGroupedKlines(ctx context.Context, reader KlineReader, symbol, interval string, end int64, limit, sourceBudget int) ([]Bar, error) {
	in, ok := InstrumentOf(symbol)
	if !ok || reader == nil || LongbridgeNativePeriod(interval) {
		return nil, fmt.Errorf("unsupported grouped Longbridge interval")
	}
	if limit <= 0 {
		return []Bar{}, nil
	}
	bounded := func(n int) int {
		if sourceBudget <= 0 {
			return limit
		}
		return min(limit, max(1, sourceBudget/n-1))
	}
	if g, ok := calendarGrouping(interval, in.clock()); ok {
		return g.klines(ctx, reader, symbol, end, bounded(g.n), 1000)
	}
	g, grouped, err := groupingOf(interval, hubPeriods, in.clock())
	if err != nil || !grouped {
		return nil, fmt.Errorf("unsupported interval")
	}
	if !g.iv.Intraday() {
		return g.klines(ctx, reader, symbol, end, bounded(g.n), 1000)
	}
	// V2 custom intraday alignment, including the Asian midday break.
	// Use complete provider minute rows rather than aggregating quote ticks.
	limit = bounded(int(g.iv.Ms() / 60_000))
	var source []Bar
	want := (limit + 1) * int(g.iv.Ms()/60_000)
	for len(source) < want {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		count := min(1000, want-len(source))
		page, err := reader.Klines(ctx, symbol, "1m", end, count)
		if err != nil {
			return nil, err
		}
		source = append(page, source...)
		if len(page) < count || len(page) == 0 {
			break
		}
		end = page[0].T - 1
	}
	if len(source) == 0 {
		return nil, nil
	}
	var bars []Bar
	if in.Loc == shanghai || in.Loc == hongKong {
		bars = in.group(source, in.starts(time.Duration(g.iv.Ms())*time.Millisecond, 1))
	} else {
		sessionStart := func(t int64) int64 {
			start := in.SessionStart(t)
			if t < start {
				start -= ((start - t + g.iv.Ms() - 1) / g.iv.Ms()) * g.iv.Ms()
			}
			return start
		}
		bars = groupBars(source, int(g.iv.Ms()/60_000), 60_000, sessionStart, source[0].T)
	}
	return bars[max(0, len(bars)-limit):], nil
}

// FilterLongbridgeDisplayBars preserves V2's exclusion of zero-volume flat
// US rows in maintenance/closed periods. Actual trades are never removed.
func FilterLongbridgeDisplayBars(symbol, interval string, bars []Bar) []Bar {
	return slices.DeleteFunc(bars, func(b Bar) bool { return isUSClosedFlatBar(symbol, interval, b) })
}
