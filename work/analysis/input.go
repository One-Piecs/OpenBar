// Package analysis contains stable, shared analysis input primitives.
package analysis

import (
	"math"
	"strings"

	"candle/market"
)

// BarsHash retains the existing persisted OHLCV/session fingerprint.
func BarsHash(bars []market.Bar) uint64 {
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

// MarketOf classifies an instrument for structural analysis.
func MarketOf(symbol string) string {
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
