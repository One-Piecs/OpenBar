package wave

import (
	"math"
	"testing"
	"time"
)

func syntheticSeriesBars(n int, iv time.Duration) []RawBar {
	start := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	bars := make([]RawBar, n)
	price := 100.0
	for i := 0; i < n; i++ {
		t := start.Add(time.Duration(i) * iv)
		wave := 8.0*math.Sin(float64(i)/6.0) + 0.08*float64(i)
		c := price + wave - 7.5*math.Sin(float64(max(0, i-1))/6.0)
		if c < 10 {
			c = 10
		}
		o := price
		h := max(o, c) + 0.7
		l := min(o, c) - 0.7
		bars[i] = RawBar{
			Time:      t.UnixMilli(),
			CloseTime: t.Add(iv).UnixMilli(),
			Open:      o,
			High:      h,
			Low:       l,
			Close:     c,
			Volume:    1000 + float64(i%7)*100,
		}
		price = c
	}
	return bars
}

func TestEvaluateSeriesZeroLookaheadAndFutureMutationInvariance(t *testing.T) {
	bars := syntheticSeriesBars(240, time.Hour)
	parent := syntheticSeriesBars(40, 4*time.Hour)
	cfg := DefaultConfig()

	full := EvaluateSeries(bars, parent, cfg, Degree1H, "BTCUSDT", "CRYPTO", true)

	// Mutate future bars beyond cutoff k=120 drastically; bars[0..120] must stay bit-identical.
	mutated := append([]RawBar(nil), bars...)
	mutatedParent := append([]RawBar(nil), parent...)
	cutoff := 120
	cutoffClose := bars[cutoff].CloseTime
	for i := cutoff + 1; i < len(mutated); i++ {
		mutated[i].Open *= 4
		mutated[i].High *= 5
		mutated[i].Low *= 0.2
		mutated[i].Close *= 4
	}
	for i := range mutatedParent {
		if mutatedParent[i].CloseTime > cutoffClose {
			mutatedParent[i].High *= 10
			mutatedParent[i].Close *= 10
		}
	}

	altered := EvaluateSeries(mutated, mutatedParent, cfg, Degree1H, "BTCUSDT", "CRYPTO", true)
	for i := 0; i <= cutoff; i++ {
		if full[i] != altered[i] {
			t.Fatalf("future bar mutation leaked into bar %d: full=%+v altered=%+v", i, full[i], altered[i])
		}
	}

	// Prefix replay equivalence: running EvaluateSeries on prefix[:cutoff+1] matches full[cutoff].
	prefix := EvaluateSeries(bars[:cutoff+1], parent, cfg, Degree1H, "BTCUSDT", "CRYPTO", true)
	if prefix[cutoff] != full[cutoff] {
		t.Fatalf("prefix replay[%d] != full[%d]: prefix=%+v full=%+v", cutoff, cutoff, prefix[cutoff], full[cutoff])
	}
}

func TestAnalyzeCausalAsOfBlocksFutureDailyAndHourlyLeakage(t *testing.T) {
	daily := listingHistory(t, "2026-06-01", "2026-12-03", 14)
	obs := time.Date(2026, 12, 4, 5, 0, 0, 0, time.UTC)
	asOf := time.Date(2026, 10, 15, 21, 0, 0, 0, time.UTC) // mid-October cutoff

	baseCut, err := Analyze(AnalysisInput{
		Symbol: "SPY", AssetType: "ETF", Calendar: "XNYS",
		ObservedAt: obs, AsOf: asOf, Daily: daily,
	}, DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}

	// Spike every daily bar after 2026-10-15 massively.
	mutated := append([]RawBar(nil), daily...)
	asOfStr := "2026-10-15"
	for i := range mutated {
		d := time.UnixMilli(mutated[i].Time).UTC().Format("2006-01-02")
		if d > asOfStr {
			mutated[i].Open = 99999
			mutated[i].High = 99999
			mutated[i].Low = 90000
			mutated[i].Close = 99999
		}
	}
	mutCut, err := Analyze(AnalysisInput{
		Symbol: "SPY", AssetType: "ETF", Calendar: "XNYS",
		ObservedAt: obs, AsOf: asOf, Daily: mutated,
	}, DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	if baseCut.Chain != mutCut.Chain || baseCut.LatestDate != mutCut.LatestDate || baseCut.LatestClose != mutCut.LatestClose {
		t.Fatalf("future daily bars leaked across AsOf boundary: base=(%s,%s,%v) mut=(%s,%s,%v)",
			baseCut.Chain, baseCut.LatestDate, baseCut.LatestClose, mutCut.Chain, mutCut.LatestDate, mutCut.LatestClose)
	}
}
