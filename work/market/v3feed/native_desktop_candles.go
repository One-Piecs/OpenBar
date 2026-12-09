//go:build openbar_v3_native && hub_native_sdk

package v3feed

import (
	"context"
	"errors"

	"github.com/One-Piecs/longbridge-hub/v3/native"
)

func (c *NativeClient) DesktopCandles(ctx context.Context, symbol, period, session string, limit int, endMS int64) ([]Bar, error) {
	if ctx == nil || c == nil || !symbolPattern.MatchString(symbol) || limit < 1 || limit > 1000 {
		return nil, ErrInvalid
	}
	r, ok := c.reader.(interface {
		DesktopCandles(context.Context, native.DesktopCandleQuery, int64) (native.DesktopCandleSeries, error)
	})
	if !ok {
		return nil, ErrInvalid
	}
	q := native.DesktopCandleQuery{Symbol: symbol, Period: period, Session: session, Adjustment: "forward", Count: limit}
	s, err := r.DesktopCandles(ctx, q, endMS)
	if err != nil {
		return nil, nativeReadError(err)
	}
	if s.Symbol != symbol || s.Period != period || s.Session != session || s.Adjustment != q.Adjustment || s.Source != "longbridge" || len(s.Bars) > limit {
		return nil, ErrInvalid
	}
	out := make([]Bar, 0, len(s.Bars))
	for _, b := range s.Bars {
		out = append(out, Bar{OpenAt: b.OpenAt, Open: b.Open, High: b.High, Low: b.Low, Close: b.Close, Volume: b.Volume})
	}
	return out, ctx.Err()
}

func (c *NativeClient) DesktopCandleStream(ctx context.Context, symbol, period, session string, limit int, emit func(DesktopCandleEvent) error) error {
	if ctx == nil || c == nil || emit == nil || !symbolPattern.MatchString(symbol) || limit < 1 || limit > 1000 {
		return ErrInvalid
	}
	reader, ok := c.reader.(interface {
		DesktopCandleStream(context.Context, native.DesktopCandleQuery, func(native.DesktopCandleEvent) error) error
	})
	if !ok {
		return ErrNativeCandleStreamUnsupported
	}
	q := native.DesktopCandleQuery{Symbol: symbol, Period: period, Session: session, Adjustment: "forward", Count: limit}
	var order DesktopCandleOrder
	err := reader.DesktopCandleStream(ctx, q, func(v native.DesktopCandleEvent) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		ev := DesktopCandleEvent{Kind: v.Kind, Generation: v.Generation, Quality: v.Quality, LocalClosed: v.LocalClosed, Ambiguous: v.Ambiguous, GapFromMS: v.GapFromMS, GapToMS: v.GapToMS}
		if v.Series != nil {
			s := v.Series
			if s.Symbol != symbol || s.Period != period || s.Session != session || s.Adjustment != q.Adjustment || s.Source != "longbridge" || len(s.Bars) > limit {
				return ErrInvalid
			}
			ev.Bars = make([]Bar, 0, len(s.Bars))
			for _, b := range s.Bars {
				ev.Bars = append(ev.Bars, Bar{OpenAt: b.OpenAt, Open: b.Open, High: b.High, Low: b.Low, Close: b.Close, Volume: b.Volume})
			}
		}
		if b := v.Bar; b != nil {
			ev.Bar = &Bar{OpenAt: b.OpenAt, Open: b.Open, High: b.High, Low: b.Low, Close: b.Close, Volume: b.Volume}
		}
		if v.Source != "longbridge" {
			return ErrInvalid
		}
		if err := order.Accept(ev); err != nil {
			return err
		}
		return emit(ev)
	})
	if errors.Is(err, native.ErrUnsupported) {
		return errors.Join(ErrNativeCandleStreamUnsupported, err)
	}
	return nativeReadError(err)
}
