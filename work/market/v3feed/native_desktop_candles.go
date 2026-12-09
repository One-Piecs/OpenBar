//go:build openbar_v3_native && hub_native_sdk

package v3feed

import (
	"context"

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
