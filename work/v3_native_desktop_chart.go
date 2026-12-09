package main

import (
	"context"
	"errors"
	"math"
	"strconv"
	"time"

	"candle/market"
	"candle/market/v3feed"
)

// Desktop only: provider-adjusted candles in memory. Research snapshot
// readers, durable retention and factor validation are unchanged.
type nativeDesktopChart struct {
	v3ChartFeed
}

type nativeDesktopCandleReader interface {
	DesktopCandles(context.Context, string, string, string, int, int64) ([]v3feed.Bar, error)
}

func (f nativeDesktopChart) FeedSource() string {
	return "Longbridge Hub V3 (provider candles, polling)"
}

func (f nativeDesktopChart) Klines(ctx context.Context, sym, iv string, end int64, limit int) ([]market.Bar, error) {
	symbol, err := v3ChartSymbol(sym)
	if err != nil {
		return nil, err
	}
	period := iv
	switch period {
	case "1m", "5m", "15m", "30m", "1h", "1d", "1w", "1M":
	default:
		return nil, v3feed.ErrInvalid
	}
	session := "regular"
	if interval, ok := market.ParseInterval(iv); ok && interval.Intraday() && f.extended && market.IsUSStock(sym) {
		session = "all"
	}
	client, err := f.owner.Client(1000)
	if err != nil {
		return nil, err
	}
	defer client.Close()
	reader, ok := client.(nativeDesktopCandleReader)
	if !ok {
		return nil, v3feed.ErrInvalid
	}
	rows, err := reader.DesktopCandles(ctx, symbol, period, session, min(limit, 1000), end)
	if err != nil {
		return nil, err
	}
	return desktopProviderBars(rows)
}

func desktopProviderBars(rows []v3feed.Bar) ([]market.Bar, error) {
	bars := make([]market.Bar, 0, len(rows))
	var prev int64
	for _, b := range rows {
		var price [4]float64
		for i, raw := range []string{b.Open, b.High, b.Low, b.Close} {
			p, err := strconv.ParseFloat(raw, 64)
			if err != nil || p <= 0 || math.IsNaN(p) || math.IsInf(p, 0) {
				return nil, v3feed.ErrInvalid
			}
			price[i] = p
		}
		if b.OpenAt <= prev || b.Volume < 0 || b.Volume > 9007199254740991 || price[1] < max(price[0], price[2], price[3]) || price[2] > min(price[0], price[1], price[3]) {
			return nil, v3feed.ErrInvalid
		}
		prev = b.OpenAt
		bars = append(bars, market.Bar{T: b.OpenAt, O: price[0], H: price[1], L: price[2], C: price[3], V: float64(b.Volume)})
	}
	return bars, nil
}

// Poll actual upstream OHLCV. Never build candles from quote samples or
// claim confirmed finality; budget and cancellation are owned by the Hub.
func (f nativeDesktopChart) Stream(ctx context.Context, sym, iv string, fn func(market.Bar, bool, int64)) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(15 * time.Second):
		}
		rows, err := f.Klines(ctx, sym, iv, 0, 4)
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			return errors.New("native candle poll returned no rows")
		}
		for _, bar := range rows {
			fn(bar, false, time.Now().UnixMilli())
		}
	}
}

func (a *application) nativeDesktopChartActive() bool {
	if a.share == nil {
		return false
	}
	_, ok := a.share.feed.(nativeDesktopChart)
	return ok
}
