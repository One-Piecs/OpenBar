package market

import (
	"math"
	"strings"
)

// CandlePricePreview is an observation of a price, not an OHLCV bar. Times are
// normalized to OpenBar milliseconds at the adapter boundary.
type CandlePricePreview struct {
	T, At int64
	ReceivedAt int64 // local receipt on the candle subscription; zero for legacy observations
	Order CandleStreamOrder `json:",omitempty"`
	Price float64
	Session string
	HasTradeActivity bool
}

type hubPricePreview struct {
	Symbol string `json:"symbol"`
	Period string `json:"period"`
	Session string `json:"session"`
	BarTime int64 `json:"barTime"`
	EventTime int64 `json:"eventTime"`
	Price float64 `json:"price"`
	HasTradeActivity bool `json:"hasTradeActivity"`
}

func (p hubPricePreview) forChart(symbol, interval, session string, now int64) (CandlePricePreview, bool) {
	iv, ok := ParseInterval(interval)
	if !ok || !iv.Intraday() || p.Symbol != symbol || p.Period != interval ||
		p.BarTime <= 0 || p.EventTime < p.BarTime || p.EventTime-p.BarTime >= iv.Ms()/1000 ||
		p.EventTime < now/1000-120 || p.EventTime > now/1000+2 ||
		p.Price <= 0 || math.IsNaN(p.Price) || math.IsInf(p.Price,0) {
		return CandlePricePreview{}, false
	}
	switch strings.ToLower(p.Session) {
	case "intraday":
	case "pre","post","overnight":
		if session != "all" {
			return CandlePricePreview{}, false
		}
	default:
		return CandlePricePreview{}, false
	}
	return CandlePricePreview{T:p.BarTime*1000, At:p.EventTime*1000, ReceivedAt:now, Price:p.Price, Session:p.Session, HasTradeActivity:p.HasTradeActivity}, true
}
