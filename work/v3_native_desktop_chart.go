package main

import (
	"context"
	"errors"
	"math"
	"strconv"
	"strings"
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
	return "Longbridge Hub V3 (provider candles)"
}

func (f nativeDesktopChart) Klines(ctx context.Context, sym, iv string, end int64, limit int) ([]market.Bar, error) {
	symbol, err := nativeDesktopSymbol(sym)
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		return []market.Bar{}, nil
	}
	if !market.LongbridgeNativePeriod(iv) {
		return market.LongbridgeGroupedKlines(ctx, f, sym, iv, end, limit, nativeGroupedSourceBudget)
	}
	period := iv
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
	bars, err := desktopProviderBars(rows)
	if err != nil {
		return nil, err
	}
	return market.FilterLongbridgeDisplayBars(sym, iv, bars), nil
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
	poll, count := nativeDesktopPollPlan(iv)
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(poll):
		}
		rows, err := f.Klines(ctx, sym, iv, 0, count)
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

const (
	nativeCandlePushSource = "Longbridge Hub V3 (live stream)"
	nativeCandlePollSource = "Longbridge Hub V3 (provider polling)"
	nativeCalendarSource   = "Longbridge Hub V3 (provider refresh)"
)

type nativeDesktopCandleStreamer interface {
	DesktopCandleStream(context.Context, string, string, string, int, func(v3feed.DesktopCandleEvent) error) error
}

// StreamDisplay preserves snapshot replacement and reconnect state across the
// Native boundary. Unsupported basis/period stays on provider-forward polling;
// other failures propagate to the existing Yahoo/Eastmoney fallback.
func (f nativeDesktopChart) StreamDisplay(ctx context.Context, sym, iv string, snapshot func([]market.Bar, string), bar func(market.Bar, bool, int64, string), stale func()) error {
	symbol, err := nativeDesktopSymbol(sym)
	if err != nil {
		return err
	}
	session, supported := nativeDesktopStreamSession(sym, iv, f.extended)
	if !supported {
		return f.Stream(ctx, sym, iv, func(b market.Bar, closed bool, at int64) { bar(b, closed, at, nativeCandlePollSource) })
	}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		client, err := f.owner.Client(1000)
		if err != nil {
			return err
		}
		stream, ok := client.(nativeDesktopCandleStreamer)
		source := nativeCandlePushSource
		if iv == "1w" || iv == "1M" {
			source = nativeCalendarSource
		}
		if ok {
			err = stream.DesktopCandleStream(ctx, symbol, iv, session, 1000, func(event v3feed.DesktopCandleEvent) error {
				if err := ctx.Err(); err != nil {
					return err
				}
				switch event.Kind {
				case "snapshot":
					rows, err := desktopProviderBars(event.Bars)
					rows = market.FilterLongbridgeDisplayBars(sym, iv, rows)
					if err != nil || len(rows) == 0 {
						return v3feed.ErrInvalid
					}
					snapshot(rows, source)
				case "bar":
					if event.Bar == nil {
						return v3feed.ErrInvalid
					}
					rows, err := desktopProviderBars([]v3feed.Bar{*event.Bar})
					if err != nil {
						return err
					}
					rows = market.FilterLongbridgeDisplayBars(sym, iv, rows)
					if len(rows) == 0 {
						return nil
					}
					b := rows[0]
					// LocalClosed is not provider confirmation. Display-only
					// correction stays separate from the alert price path.
					b.Finality = market.FinalityProvisional
					if event.Quality == "provider_corrected" {
						b.Finality = market.FinalityConfirmed
					}
					bar(b, event.Quality == "provider_corrected", time.Now().UnixMilli(), source)
				case "reconnecting":
					stale()
				case "bootstrap", "gap":
					// Hub owns bounded gap repair; no fabricated bars.
				default:
					return v3feed.ErrInvalid
				}
				return nil
			})
		} else {
			err = v3feed.ErrNativeCandleStreamUnsupported
		}
		client.Close()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !errors.Is(err, v3feed.ErrNativeCandleStreamUnsupported) {
			if err == nil {
				return errors.New("native candle stream ended")
			}
			return err
		}
		// A price-basis guard can reject the first minute or a corporate
		// action. Replace the entire display with provider-forward rows.
		stale()
		rows, err := f.Klines(ctx, sym, iv, 0, 1000)
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			return errors.New("native candle poll returned no rows")
		}
		snapshot(rows, nativeCandlePollSource)
		for polls := 0; ; polls++ {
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
			for _, b := range rows {
				bar(b, false, time.Now().UnixMilli(), nativeCandlePollSource)
			}
			if polls >= 3 && nativeDesktopRetryMarket(sym, session, time.Now()) {
				break
			}
		}
	}
}

func nativeDesktopStreamSession(sym, iv string, extended bool) (string, bool) {
	if !market.HubSupportsSymbol(sym) {
		return "", false
	}
	if _, err := nativeDesktopSymbol(sym); err != nil {
		return "", false
	}
	switch iv {
	case "1d", "1w", "1M":
		return "regular", true
	case "1m", "2m", "3m", "5m", "10m", "15m", "20m", "30m", "45m", "1h", "2h", "3h", "4h":
	default:
		return "", false
	}
	if extended && market.IsUSStock(sym) {
		return "all", true
	}
	return "regular", true
}

func nativeDesktopRetrySession(session string, now time.Time) bool {
	if session == "regular" {
		return market.USSession(now.UnixMilli()) == market.SessionRegular
	}
	local := now.In(newYork)
	if market.IsUSOvernightTime(local) {
		return true
	}
	wd, hour := local.Weekday(), local.Hour()
	return wd >= time.Monday && wd <= time.Friday && hour >= 4 && hour < 20 && !market.IsUSMaintenancePause(local)
}

const nativeGroupedSourceBudget = 3000

// A grouped page may be intentionally short to respect the Hub's separate
// offset budget. Do not treat it as the start of market history.
func nativeDesktopAtStart(feed market.Feed, interval string, n int) bool {
	if _, ok := feed.(nativeDesktopChart); ok && !market.LongbridgeNativePeriod(interval) {
		return n == 0
	}
	return n < 1000
}

func nativeDesktopPollPlan(interval string) (time.Duration, int) {
	if market.LongbridgeNativePeriod(interval) {
		return 15 * time.Second, 4
	}
	// Custom intervals use the V2 history-grouping path. Limit the recent
	// poll to two groups, at most three source pages per request.
	return 30 * time.Second, 2
}

func nativeDesktopRetryMarket(sym, session string, now time.Time) bool {
	if market.IsUSStock(sym) {
		return nativeDesktopRetrySession(session, now)
	}
	zone, end := "Asia/Shanghai", 15*60
	if strings.HasPrefix(sym, "HKEX:") {
		zone, end = "Asia/Hong_Kong", 16*60
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return false
	}
	at := now.In(loc)
	if at.Weekday() == time.Saturday || at.Weekday() == time.Sunday {
		return false
	}
	minute := at.Hour()*60 + at.Minute()
	return minute >= 9*60+30 && minute < end
}

// Desktop may display provider-authorized index candles without relaxing
// research stock/factor symbol admission. Only listed numeric mainland
// indices already known to OpenBar are added here. Hub still validates
// the provider board before using quote-driven aggregation.
func nativeDesktopSymbol(sym string) (string, error) {
	in, ok := market.InstrumentOf(sym)
	if ok && in.Index {
		ex, code, _ := strings.Cut(sym, ":")
		if (ex == "SSE" || ex == "SZSE") && len(code) == 6 && strings.Trim(code, "0123456789") == "" {
			if ex == "SSE" {
				return code + ".SH", nil
			}
			return code + ".SZ", nil
		}
	}
	return v3ChartSymbol(sym)
}
