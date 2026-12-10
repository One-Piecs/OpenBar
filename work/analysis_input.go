package main

import (
	"math"
	"strings"
	"time"

	"candle/market"
	"candle/wave"
)

// analysisBarsHash preserves the existing persisted OHLCV/session fingerprint.
func analysisBarsHash(bars []market.Bar) uint64 {
	h := uint64(14695981039346656037)
	for _, b := range bars {
		for _, v := range []uint64{uint64(b.T), math.Float64bits(b.O), math.Float64bits(b.H), math.Float64bits(b.L), math.Float64bits(b.C), math.Float64bits(b.V)} {
			h = (h ^ v) * 1099511628211
		}
		h=(h^uint64(len(b.Session)))*1099511628211
		for i:=0;i<len(b.Session);i++{h=(h^uint64(b.Session[i]))*1099511628211}
	}
	return h
}

// analysisMarketOf classifies the symbol for both analysis engines.
func analysisMarketOf(symbol string) string {
	switch {
	case strings.HasPrefix(symbol, "SSE:") || strings.HasPrefix(symbol, "SZSE:"):
		return "cn"
	case strings.HasPrefix(symbol, "HKEX:"):
		return "hk"
	case strings.HasPrefix(symbol, "US:"):
		return "us"
	case !market.IsListed(symbol):
		return "crypto"
	default:
		return "other"
	}
}

// splitAnalysisBars preserves the legacy interval-based closure policy.
func splitAnalysisBars(bars []market.Bar, interval string, nowMs int64, replay bool) (closed []market.Bar, forming *market.Bar) {
	if !replay && len(bars) > 0 {
		if iv, ok := intervalOf(interval); ok && barClose(bars[len(bars)-1].T, iv) > nowMs {
			return bars[:len(bars)-1], &bars[len(bars)-1]
		}
	}
	return bars, nil
}

// analysisSessionTag returns the current chart session policy.
func analysisSessionTag(a *application, symbol string) string {
	if market.IsUSStock(symbol) {
		if a.set.StocksETH {
			return "eth"
		}
		return "rth"
	}
	if len(symbol) > 4 && symbol[:4] == "CME:" {
		if a.set.FuturesRTH {
			return "rth"
		}
		return "eth"
	}
	return "default"
}

// analysisClosedBars excludes developing replay substeps and live forming bars.
func (a *application) analysisClosedBars() []market.Bar {
	if len(a.bars) == 0 {
		return nil
	}
	if a.replay.active {
		if a.replay.subbed() {
			r := &a.replay
			b := r.bucket(r.subCut)
			hasNextSubInBucket := r.subCut+1 < len(r.sub) && r.bucket(r.subCut+1) == b
			if hasNextSubInBucket {
				return a.bars[:len(a.bars)-1]
			}
		}
		return a.bars
	}
	return a.analysisLiveClosedBars(a.bars)
}

func (a *application) analysisLiveClosedBars(bars []market.Bar) []market.Bar {
	if len(bars) == 0 {
		return nil
	}
	nowMs := time.Now().UnixMilli() + a.clock
	calName := wave.CalendarForSymbol(a.symbol)
	session := analysisSessionTag(a, a.symbol)
	last := bars[len(bars)-1]
	if closeAt, _, ok := wave.ResolveBarCloseTimeForSession(calName, session, a.interval, time.UnixMilli(last.T)); ok {
		if closeAt.UnixMilli() > nowMs {
			return bars[:len(bars)-1]
		}
		return bars
	}
	closed, _ := splitAnalysisBars(bars, a.interval, nowMs, false)
	return closed
}
