package chanlun

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strconv"
)

type ForecastContext struct {
	Market     string
	Symbol     string
	Interval   string
	Source     string
	Adjustment string
	AsOf       int64 // optional historical cutoff in Unix ms; 0 omits cutoff
}

type ForecastLevel struct {
	Price       float64
	Source      string // confirmed-center | confirmed-stroke | confirmed-fractal | atr-reference
	Estimated   bool
	Time        int64
	Index       int
	ConfirmedAt int
}

type ForecastSide struct {
	Side              string // long | short
	Status            string // ready | insufficient
	ID                string
	Kind              string // breakout | pullback | breakdown | rebound
	ZoneLow           float64
	ZoneHigh          float64
	TriggerPrice      float64
	InvalidationPrice float64
	Targets           [2]ForecastLevel
	Anchor            ForecastLevel
	Basis             []string
	TriggerRule       string // close-above | close-below | touch-then-close-above | touch-then-close-below
}

func Positive(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v > 0
}

func UniqueStrings(values []string) []string {
	if len(values) <= 1 {
		return values
	}
	out := make([]string, 0, len(values))
	for _, v := range values {
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

func BlankForecastSide(side string) ForecastSide {
	kind, rule := "breakout", "close-above"
	if side == "short" {
		kind, rule = "breakdown", "close-below"
	}
	return ForecastSide{
		Side:        side,
		Status:      "insufficient",
		Kind:        kind,
		TriggerRule: rule,
	}
}

func EstimatedLevel(price float64) ForecastLevel {
	return ForecastLevel{
		Price:       price,
		Source:      "atr-reference",
		Estimated:   true,
		Index:       -1,
		ConfirmedAt: -1,
	}
}

func ForecastReadySide(side string, price, vol float64, direction string, support, resistance ForecastLevel, levels []ForecastLevel, ctx ForecastContext) ForecastSide {
	buy := side == "long"
	anchor := resistance
	if !buy {
		anchor = support
	}
	retestCandidate := support
	if !buy {
		retestCandidate = resistance
	}
	retest := direction == side && !retestCandidate.Estimated && math.Abs(retestCandidate.Price-price) <= vol*1.5
	if retest {
		anchor = retestCandidate
	}

	kind := "breakdown"
	if buy {
		if retest {
			kind = "pullback"
		} else {
			kind = "breakout"
		}
	} else if retest {
		kind = "rebound"
	}

	var zoneLow, zoneHigh, triggerPrice, invalidationPrice float64
	if retest {
		zoneLow = anchor.Price - vol*0.12
		zoneHigh = anchor.Price + vol*0.12
		triggerPrice = anchor.Price
		if buy {
			invalidationPrice = anchor.Price - vol*0.55
		} else {
			invalidationPrice = anchor.Price + vol*0.55
		}
	} else if buy {
		zoneLow = anchor.Price + vol*0.1
		zoneHigh = anchor.Price + vol*0.35
		triggerPrice = zoneLow
		invalidationPrice = anchor.Price - vol*0.45
	} else {
		zoneLow = anchor.Price - vol*0.35
		zoneHigh = anchor.Price - vol*0.1
		triggerPrice = zoneHigh
		invalidationPrice = anchor.Price + vol*0.45
	}

	conservativeEntry := zoneLow
	if buy {
		conservativeEntry = zoneHigh
	}
	risk := math.Abs(conservativeEntry - invalidationPrice)

	var targetLevels []ForecastLevel
	for _, lv := range levels {
		if buy {
			if lv.Price > conservativeEntry+vol*0.3 && math.Abs(lv.Price-conservativeEntry) <= vol*8 {
				targetLevels = append(targetLevels, lv)
			}
		} else if lv.Price < conservativeEntry-vol*0.3 && math.Abs(lv.Price-conservativeEntry) <= vol*8 {
			targetLevels = append(targetLevels, lv)
		}
	}
	slices.SortFunc(targetLevels, func(a, b ForecastLevel) int {
		if buy {
			return cmp.Compare(a.Price, b.Price)
		}
		return cmp.Compare(b.Price, a.Price)
	})

	var first ForecastLevel
	if len(targetLevels) > 0 {
		first = targetLevels[0]
	} else if buy {
		first = EstimatedLevel(conservativeEntry + max(risk*1.5, vol))
	} else {
		first = EstimatedLevel(conservativeEntry - max(risk*1.5, vol))
	}

	var second ForecastLevel
	foundSecond := false
	for _, lv := range targetLevels {
		if buy && lv.Price > first.Price+vol*0.25 || !buy && lv.Price < first.Price-vol*0.25 {
			second = lv
			foundSecond = true
			break
		}
	}
	if !foundSecond {
		if buy {
			second = EstimatedLevel(max(conservativeEntry+risk*2.5, first.Price+vol))
		} else {
			second = EstimatedLevel(min(conservativeEntry-risk*2.5, first.Price-vol))
		}
	}

	basis := []string{anchor.Source, "atr-buffer"}
	if first.Estimated || second.Estimated {
		basis = append(basis, "estimated-target")
	}
	if !first.Estimated || !second.Estimated {
		basis = append(basis, "structural-target")
	}

	rule := "close-below"
	if buy {
		if retest {
			rule = "touch-then-close-above"
		} else {
			rule = "close-above"
		}
	} else if retest {
		rule = "touch-then-close-below"
	}

	confirmedTag := "atr"
	if anchor.ConfirmedAt >= 0 {
		confirmedTag = strconv.Itoa(anchor.ConfirmedAt)
	}
	id := fmt.Sprintf("%s:%s:%s:%s:%s:%s:%s:%s",
		ctx.Market, ctx.Symbol, ctx.Interval, side, kind, anchor.Source, confirmedTag,
		strconv.FormatFloat(triggerPrice, 'g', 12, 64))

	return ForecastSide{
		Side:              side,
		Status:            "ready",
		ID:                id,
		Kind:              kind,
		ZoneLow:           zoneLow,
		ZoneHigh:          zoneHigh,
		TriggerPrice:      triggerPrice,
		InvalidationPrice: invalidationPrice,
		Targets:           [2]ForecastLevel{first, second},
		Anchor:            anchor,
		Basis:             UniqueStrings(basis),
		TriggerRule:       rule,
	}
}

func ValidForecastGeometry(s ForecastSide) bool {
	for _, v := range []float64{s.ZoneLow, s.ZoneHigh, s.TriggerPrice, s.InvalidationPrice, s.Targets[0].Price, s.Targets[1].Price} {
		if !Positive(v) {
			return false
		}
	}
	if s.ZoneLow > s.ZoneHigh || s.TriggerPrice < s.ZoneLow || s.TriggerPrice > s.ZoneHigh {
		return false
	}
	if s.Side == "long" {
		return s.InvalidationPrice < s.ZoneLow && s.ZoneHigh < s.Targets[0].Price && s.Targets[0].Price < s.Targets[1].Price
	}
	return s.InvalidationPrice > s.ZoneHigh && s.ZoneLow > s.Targets[0].Price && s.Targets[0].Price > s.Targets[1].Price
}

