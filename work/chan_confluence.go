package main

import (
	"math"
	"strings"
	"time"

	"candle/market"
)

type chanConfluence struct {
	MACDReady      bool
	MACDDirection  int
	MACDMomentum   int
	VolumeReady    bool
	VolumeRatio    float64
	VolumeSamples  int
	PriceDirection int
}

// chanEvidence uses only bars supplied by the closed-candle chart snapshot.
func chanEvidence(bars []market.Bar, symbol, interval string) chanConfluence {
	var result chanConfluence
	if len(bars) == 0 {
		return result
	}
	fast, slow, dea := bars[0].C, bars[0].C, 0.0
	hist := make([]float64, 0, len(bars))
	for _, b := range bars {
		fast += 2.0 / 13 * (b.C - fast)
		slow += 2.0 / 27 * (b.C - slow)
		dif := fast - slow
		dea += 2.0 / 10 * (dif - dea)
		hist = append(hist, 2*(dif-dea))
	}
	last := bars[len(bars)-1]
	if last.C > last.O {
		result.PriceDirection = 1
	} else if last.C < last.O {
		result.PriceDirection = -1
	}
	if len(bars) >= 35 && last.C > 0 {
		tolerance := max(last.C*.00001, math.SmallestNonzeroFloat64)
		sign := func(v float64) int {
			if v > tolerance {
				return 1
			}
			if v < -tolerance {
				return -1
			}
			return 0
		}
		trend, impulse := sign(fast-slow), sign(hist[len(hist)-1])
		if trend == impulse {
			result.MACDDirection = trend
		}
		average := (math.Abs(hist[len(hist)-2]) + math.Abs(hist[len(hist)-3]) + math.Abs(hist[len(hist)-4])) / 3
		result.MACDMomentum = sign(math.Abs(hist[len(hist)-1]) - average)
		result.MACDReady = true
	}
	iv, ok := market.ParseInterval(interval)
	stock := strings.HasPrefix(symbol, "US:") || strings.HasPrefix(symbol, "SSE:") || strings.HasPrefix(symbol, "SZSE:") || strings.HasPrefix(symbol, "HKEX:") || strings.HasPrefix(symbol, "KRX:") || strings.HasPrefix(symbol, "TSE:")
	slot := stock && ok && iv.Intraday()
	loc := time.UTC
	if slot {
		if in, found := market.InstrumentOf(symbol); found && in.Loc != nil {
			loc = in.Loc
		} else {
			loc, _ = time.LoadLocation("America/New_York")
			if loc == nil {
				loc = time.FixedZone("New York", -5*3600)
			}
		}
	}
	current := time.UnixMilli(last.T).In(loc)
	dates := map[string]bool{}
	var volume float64
	for i := len(bars) - 2; i >= 0 && result.VolumeSamples < 20; i-- {
		b := bars[i]
		if b.T >= last.T {
			continue
		}
		if slot {
			at := time.UnixMilli(b.T).In(loc)
			if at.Hour() != current.Hour() || at.Minute() != current.Minute() {
				continue
			}
			date := at.Format("2006-01-02")
			if date >= current.Format("2006-01-02") || dates[date] {
				continue
			}
			dates[date] = true
		}
		if b.V <= 0 || math.IsNaN(b.V) || math.IsInf(b.V, 0) {
			return result
		}
		volume += b.V
		result.VolumeSamples++
	}
	minimum := 20
	if slot {
		minimum = 5
	}
	if result.VolumeSamples >= minimum && last.V > 0 && !math.IsNaN(last.V) && !math.IsInf(last.V, 0) && volume > 0 {
		result.VolumeRatio = last.V / (volume / float64(result.VolumeSamples))
		result.VolumeReady = true
	}
	return result
}

// chanHigher reports only independently loaded, completed higher-period bars.
type chanHigher struct {
	Interval  string
	Status    string
	Direction int
	Bars      int
	AsOf      int64
}

func chanHigherInterval(mkt, symbol, interval string) string {
	if mkt == "cn" || strings.HasPrefix(symbol, "SSE:") || strings.HasPrefix(symbol, "SZSE:") {
		if interval == "1h" {
			return "1d"
		}
		if interval == "4h" {
			return "1w"
		}
	}
	return map[string]string{"1m": "5m", "5m": "15m", "15m": "1h", "30m": "4h", "1h": "4h", "4h": "1d", "1d": "1w", "1w": "1M"}[interval]
}

func higherChanInterval(symbol, interval string) string {
	return chanHigherInterval("", symbol, interval)
}

type chanSnapshotInput struct {
	Market     string
	Interval   string
	Symbol     string
	Source     string
	Adjustment string
	HistoryHash uint64
	Count      int
	FirstTime  int64
	LastBar    market.Bar
	HasLastBar bool
}

type chanConfluenceSnapshot struct {
	Input       *chanSnapshotInput
	AsOf        int64
	Evidence    chanConfluence
	Higher      chanHigher
	LongStatus  string
	ShortStatus string
}

func assessChanConfluenceSide(side string, evidence chanConfluence, higher chanHigher) string {
	want := 1
	if side == "short" {
		want = -1
	}

	m := "aligned"
	switch {
	case !evidence.MACDReady:
		m = "insufficient"
	case evidence.MACDDirection == 0:
		m = "mixed"
	case evidence.MACDDirection != want:
		m = "opposed"
	case evidence.MACDMomentum < 0:
		m = "mixed"
	}

	v := "aligned"
	switch {
	case !evidence.VolumeReady:
		v = "insufficient"
	case evidence.VolumeRatio < 0.8:
		v = "mixed"
	case evidence.VolumeRatio < 1.2 || evidence.PriceDirection == 0:
		v = "mixed"
	case evidence.PriceDirection != want:
		v = "opposed"
	}

	h := "aligned"
	switch {
	case higher.Status != "ready":
		h = "insufficient"
	case higher.Direction == 0:
		h = "mixed"
	case higher.Direction != want:
		h = "opposed"
	}

	if m == "insufficient" || v == "insufficient" || h == "insufficient" {
		return "insufficient"
	}
	if m == "aligned" && v == "aligned" && h == "aligned" {
		return "aligned"
	}
	if m == "opposed" && h == "opposed" {
		return "opposed"
	}
	return "mixed"
}

func buildChanConfluenceSnapshot(bars []market.Bar, symbol, interval string, evidence chanConfluence, higher chanHigher, input *chanSnapshotInput, asOf int64) *chanConfluenceSnapshot {
	if input == nil && len(bars) > 0 {
		input = new(chanSnapshotInput{
			Market:     chanMarketOf(symbol),
			Interval:   interval,
			Symbol:     symbol,
			Count:      len(bars),
			FirstTime:  bars[0].T,
			LastBar:    bars[len(bars)-1],
			HasLastBar: true,
		})
	}
	return &chanConfluenceSnapshot{
		Input:       input,
		AsOf:        asOf,
		Evidence:    evidence,
		Higher:      higher,
		LongStatus:  assessChanConfluenceSide("long", evidence, higher),
		ShortStatus: assessChanConfluenceSide("short", evidence, higher),
	}
}
