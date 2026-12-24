package market

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
)

func (h Longbridge) autoAShareChart(symbol string) (Eastmoney, bool) {
	f, ok := h.Fallback.(Eastmoney)
	return f, ok && f.AShareSource.Normalized() == AShareAuto && IsAShare(symbol)
}

func (h Longbridge) rawAShareChart(symbol, interval string) bool {
	_, ok := h.autoAShareChart(symbol)
	if !ok {
		return false
	}
	in, _ := InstrumentOf(symbol)
	iv, valid := ParseInterval(interval)
	return valid && (iv.Intraday() || in.Index || h.Adjust == "none")
}

// ChartSourceOrder returns eligible sources in preference order. TDX has no
// adjusted prices, so it cannot replace an adjusted seed.
func (h Longbridge) ChartSourceOrder(symbol, interval string) []ChartSource {
	if f, ok := h.autoAShareChart(symbol); ok && f.hasTDX() && h.rawAShareChart(symbol, interval) {
		in, _ := InstrumentOf(symbol)
		_, grouped := calendarGrouping(interval, in.Loc)
		_, supported := tdxPlanOf(interval)
		if _, err := tdxMarket(in); err == nil && (grouped || supported) {
			return []ChartSource{ChartHub, ChartTDX, ChartFallback, ChartSecondary}
		}
	}
	return []ChartSource{ChartHub, ChartFallback, ChartSecondary}
}

func (h Longbridge) aShareChartKlines(ctx context.Context, f Eastmoney, symbol, interval string, end int64, limit int, source ChartSource) ([]Bar, error) {
	switch source {
	case ChartTDX:
		if !slices.Contains(h.ChartSourceOrder(symbol, interval), ChartTDX) {
			return nil, fmt.Errorf("TDX unavailable for this chart")
		}
		f.AShareSource = AShareTDX
		q, cancel := context.WithTimeout(ctx, tdxTimeout)
		defer cancel()
		return f.Klines(q, symbol, interval, end, limit)
	case ChartFallback:
		f.AShareSource = AShareEastmoney
	case ChartSecondary:
		if bars, _ := f.tencent(); bars == "" {
			return nil, fmt.Errorf("Tencent chart source unavailable")
		}
		f.AShareSource = AShareTencent
	default:
		return nil, fmt.Errorf("unknown A-share chart source")
	}
	if h.rawAShareChart(symbol, interval) {
		f.Adjustment = AdjustmentNone
	}
	return f.Klines(ctx, symbol, interval, end, limit)
}

// A fallback page belongs to one supplier. An empty page from every
// reachable supplier still means an empty range to ordinary history users.
func (h Longbridge) rawAShareFallbackPage(ctx context.Context, symbol, interval string, end int64, limit int, initial error, order []ChartSource) ([]Bar, error) {
	failure, empty := initial, false
	for _, source := range order[1:] {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		rows, err := h.ChartKlinesAt(ctx, symbol, interval, end, limit, source)
		if err == nil && len(rows) > 0 {
			return rows, nil
		}
		failure = errors.Join(failure, err)
		empty = empty || err == nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if empty {
		return nil, nil
	}
	return nil, failure
}

func (h Longbridge) streamAShareChartFallback(ctx context.Context, f Eastmoney, symbol, interval string, source ChartSource, fn func(Bar, bool, int64)) error {
	in, err := f.market(symbol)
	if err != nil {
		return err
	}
	var delay pollDelay
	for ctx.Err() == nil {
		rows, err := h.ChartKlinesAt(ctx, symbol, interval, 0, 2, source)
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			return fmt.Errorf("empty A-share live page")
		}
		now := time.Now()
		for _, b := range rows {
			fn(b, false, now.UnixMilli())
		}
		if err := delay.wait(ctx, f.pace([]Instrument{in}, now)); err != nil {
			return err
		}
	}
	return ctx.Err()
}

// During a failed polling cycle each tier can fail once. A healthy window
// clears that cycle and permits recovery to any higher-priority source.
func aShareRecoverySources(order []ChartSource, current ChartSource, healthyWindow bool, failed map[ChartSource]bool) []ChartSource {
	if healthyWindow {
		clear(failed)
		if index := slices.Index(order, current); index >= 0 {
			return order[:index]
		}
		return order
	}
	failed[current] = true
	var candidates []ChartSource
	for _, source := range order {
		if !failed[source] {
			candidates = append(candidates, source)
		}
	}
	return candidates
}
