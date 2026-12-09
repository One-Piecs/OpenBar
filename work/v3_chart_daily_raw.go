package main

import (
	"context"
	"errors"
	"math"
	"slices"
	"strconv"
	"time"

	"candle/market"
	"candle/market/v3feed"
)

// Raw daily is a separate explicit native chart mode. It never enters
// adjusted research, quote previews or minute aggregation.
func (s *v3ChartSession) rawDailyBars(ctx context.Context, p v3feed.Checkpoint, now time.Time) ([]market.Bar, error) {
	if err := v3feed.ValidateRawDailyCheckpoint(p, now); err != nil {
		return nil, err
	}
	bars := make([]market.Bar, 0, len(p.Bars))
	for _, o := range p.Bars {
		b := o.Bar
		var price [4]float64
		for i, raw := range []string{b.Open, b.High, b.Low, b.Close} {
			f, err := strconv.ParseFloat(raw, 64)
			if err != nil || f <= 0 || math.IsNaN(f) || math.IsInf(f, 0) {
				return nil, v3feed.ErrInvalid
			}
			price[i] = f
		}
		if b.Volume > 9007199254740991 {
			return nil, v3feed.ErrInvalid
		}
		finality := uint8(market.FinalityUnknown)
		if b.Confirmed != nil {
			if *b.Confirmed {
				finality = market.FinalityConfirmed
			} else {
				finality = market.FinalityProvisional
			}
		}
		bars = append(bars, market.Bar{T: b.OpenAt, O: price[0], H: price[1], L: price[2], C: price[3], V: float64(b.Volume), Finality: finality})
	}
	if len(bars) == 0 {
		return nil, errors.New("Hub V3 has no cached raw daily rows for this chart")
	}
	return slices.Clone(bars[max(0, len(bars)-s.limit):]), ctx.Err()
}
