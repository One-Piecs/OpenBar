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
	cfg.ScaleMode = ScaleAuto
	// The post-cutoff prices cross the 10x Auto threshold. Earlier state must stay fixed.
	for i := 121; i < len(bars); i++ {
		bars[i].Open *= 20
		bars[i].High *= 20
		bars[i].Low *= 20
		bars[i].Close *= 20
	}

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

func TestScaleAutoHistoricalAsOf(t *testing.T) {
	daily := listingHistory(t, "2026-06-01", "2026-12-03", 14)
	obs := time.Date(2026, 12, 4, 5, 0, 0, 0, time.UTC)
	asOf := time.Date(2026, 10, 15, 21, 0, 0, 0, time.UTC)
	cfg := DefaultConfig()
	cfg.ScaleMode = ScaleAuto
	base, err := Analyze(AnalysisInput{Symbol: "SPY", AssetType: "ETF", Calendar: "XNYS", ObservedAt: obs, AsOf: asOf, Daily: daily}, cfg)
	if err != nil {
		t.Fatal(err)
	}
	mutated := append([]RawBar(nil), daily...)
	for i := range mutated {
		if time.UnixMilli(mutated[i].Time).UTC().After(asOf) {
			mutated[i].High *= 100
			mutated[i].Low *= 100
			mutated[i].Close *= 100
		}
	}
	after, err := Analyze(AnalysisInput{Symbol: "SPY", AssetType: "ETF", Calendar: "XNYS", ObservedAt: obs, AsOf: asOf, Daily: mutated}, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if base.ScaleUsed != after.ScaleUsed || base.PriceSpanRatio != after.PriceSpanRatio || base.Chain != after.Chain {
		t.Fatalf("future daily bars changed historical Auto analysis: base=(%s %.3f %s) after=(%s %.3f %s)", base.ScaleUsed, base.PriceSpanRatio, base.Chain, after.ScaleUsed, after.PriceSpanRatio, after.Chain)
	}
}

func TestScaleAutoPrefixInvariant(t *testing.T) {
	bars := syntheticSeriesBars(180, time.Hour)
	for i := 120; i < len(bars); i++ {
		bars[i].Low *= 0.05
	}
	cfg := DefaultConfig()
	cfg.ScaleMode = ScaleAuto
	full := EvaluateSeries(bars, nil, cfg, Degree1H, "BTCUSDT", "CRYPTO", true)
	for cutoff := 20; cutoff < len(bars); cutoff += 17 {
		prefix := EvaluateSeries(bars[:cutoff+1], nil, cfg, Degree1H, "BTCUSDT", "CRYPTO", true)
		if full[cutoff] != prefix[cutoff] {
			t.Fatalf("Auto state differs at prefix %d: full=%+v prefix=%+v", cutoff, full[cutoff], prefix[cutoff])
		}
	}
}

func TestScaleAutoFutureMutationInvariant(t *testing.T) {
	bars := syntheticSeriesBars(160, time.Hour)
	cfg := DefaultConfig()
	cfg.ScaleMode = ScaleAuto
	base := EvaluateSeries(bars, nil, cfg, Degree1H, "BTCUSDT", "CRYPTO", true)
	mutated := append([]RawBar(nil), bars...)
	for i := 90; i < len(mutated); i++ {
		mutated[i].Low *= 0.01
		mutated[i].High *= 40
		mutated[i].Close *= 8
	}
	after := EvaluateSeries(mutated, nil, cfg, Degree1H, "BTCUSDT", "CRYPTO", true)
	for i := 0; i < 90; i++ {
		if base[i] != after[i] {
			t.Fatalf("future mutation changed Auto state at %d: base=%+v after=%+v", i, base[i], after[i])
		}
	}
}

func TestScaleAutoThresholdCrossing(t *testing.T) {
	bars := syntheticSeriesBars(80, time.Hour)
	bars[60].Low = 1
	cfg := DefaultConfig()
	cfg.ScaleMode = ScaleAuto
	states := EvaluateSeries(bars, nil, cfg, Degree1H, "BTCUSDT", "CRYPTO", true)
	if states[59].EffectiveScale != ScaleLinear || states[59].ScaleTransition {
		t.Fatalf("before threshold expected stable linear mode, got %+v", states[59])
	}
	if states[60].EffectiveScale != ScaleLog || !states[60].ScaleTransition {
		t.Fatalf("threshold bar must record log transition, got %+v", states[60])
	}
}

func TestScaleAutoFormingBarIsolation(t *testing.T) {
	bars := syntheticSeriesBars(80, time.Hour)
	forming := bars[len(bars)-1]
	forming.Low = 0.1
	forming.High = 10_000
	forming.Close = 100
	bars[len(bars)-1] = forming
	cfg := DefaultConfig()
	cfg.ScaleMode = ScaleAuto
	states := EvaluateSeries(bars, nil, cfg, Degree1H, "BTCUSDT", "CRYPTO", false)
	if states[len(states)-1].EffectiveScale != ScaleLinear {
		t.Fatalf("forming bar changed its own scale to %s", states[len(states)-1].EffectiveScale)
	}

	// Analyze() must also ignore a forming daily bar when choosing ScaleAuto.
	daily := listingHistory(t, "2026-06-01", "2026-10-16", 14)
	obs := time.Date(2026, 10, 16, 18, 0, 0, 0, time.UTC) // 14:00 EDT: 2026-10-16 daily bar is still forming
	daily[len(daily)-1].High *= 50
	daily[len(daily)-1].Low *= 0.05
	res, err := Analyze(AnalysisInput{
		Symbol: "SPY", AssetType: "ETF", Calendar: "XNYS",
		ObservedAt: obs, AsOf: obs, Daily: daily,
	}, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if res.ScaleUsed != ScaleLinear {
		t.Fatalf("forming daily bar changed Analyze ScaleAuto to %s (span=%.2f)", res.ScaleUsed, res.PriceSpanRatio)
	}
}

func TestScaleModeTransitionSnapshot(t *testing.T) {
	bars := syntheticSeriesBars(90, time.Hour)
	cfg := DefaultConfig()
	cfg.ScaleMode = ScaleAuto
	before := EvaluateSeries(bars[:60], nil, cfg, Degree1H, "BTCUSDT", "CRYPTO", true)
	withTransition := append([]RawBar(nil), bars...)
	withTransition[60].Low = 1
	after := EvaluateSeries(withTransition, nil, cfg, Degree1H, "BTCUSDT", "CRYPTO", true)
	for i := range before {
		if before[i] != after[i] {
			t.Fatalf("scale transition rewrote frozen historical state at %d: before=%+v after=%+v", i, before[i], after[i])
		}
	}
	if !after[60].ScaleTransition || after[60].EffectiveScale != ScaleLog ||
		after[60].ScaleTransitionAt != withTransition[60].Time ||
		after[60].ScaleModeVersion != AlgorithmVersion || !after[60].ScaleRecount {
		t.Fatalf("transition event missing transition metadata: %+v", after[60])
	}
}

func TestAnalyzeAsOfExcludesFutureFromDataRevisionAndQuality(t *testing.T) {
	daily := listingHistory(t, "2026-06-01", "2026-12-03", 14)
	obs := time.Date(2026, 12, 4, 5, 0, 0, 0, time.UTC)
	asOf := time.Date(2026, 10, 15, 21, 0, 0, 0, time.UTC)
	cfg := DefaultConfig()
	cfg.ScaleMode = ScaleAuto

	base, err := Analyze(AnalysisInput{
		Symbol: "SPY", AssetType: "ETF", Calendar: "XNYS",
		ObservedAt: obs, AsOf: asOf, Daily: daily,
	}, cfg)
	if err != nil {
		t.Fatal(err)
	}

	mutated := append([]RawBar(nil), daily...)
	for i := range mutated {
		if time.UnixMilli(mutated[i].Time).UTC().After(asOf) {
			mutated[i].Low = -10 // invalid bar strictly after AsOf
		}
	}
	after, err := Analyze(AnalysisInput{
		Symbol: "SPY", AssetType: "ETF", Calendar: "XNYS",
		ObservedAt: obs, AsOf: asOf, Daily: mutated,
	}, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if base.DataRevision != after.DataRevision {
		t.Fatalf("post-AsOf bar mutation changed DataRevision: %s vs %s", base.DataRevision, after.DataRevision)
	}
	if base.Quality.InvalidDropped != after.Quality.InvalidDropped {
		t.Fatalf("post-AsOf invalid bar leaked into Quality.InvalidDropped: %d vs %d", base.Quality.InvalidDropped, after.Quality.InvalidDropped)
	}
}

func TestEvaluateSeriesAutoIgnoresUnclosedParentAndPreservesTransitionAcrossInvalidBar(t *testing.T) {
	bars := syntheticSeriesBars(80, time.Hour)
	// Parent bars with CloseTime == 0 must fail closed and never leak 10x span or parent direction.
	parent := syntheticSeriesBars(20, 4*time.Hour)
	for i := range parent {
		if parent[i].Time >= bars[40].Time {
			parent[i].CloseTime = 0
			parent[i].Low = 0.01
			parent[i].High = 10000
		}
	}
	cfg := DefaultConfig()
	cfg.ScaleMode = ScaleAuto
	states := EvaluateSeries(bars, parent, cfg, Degree1H, "BTCUSDT", "CRYPTO", true)
	if states[40].EffectiveScale != ScaleLinear {
		t.Fatalf("parent bar with CloseTime==0 leaked into ScaleAuto at bar 40: %+v", states[40])
	}

	// An invalid bar before a ScaleAuto threshold crossing must not swallow ScaleTransition on the next valid bar.
	withInvalid := syntheticSeriesBars(80, time.Hour)
	withInvalid[59].High = math.NaN()
	withInvalid[60].Low = 1
	res := EvaluateSeries(withInvalid, nil, cfg, Degree1H, "BTCUSDT", "CRYPTO", true)
	if res[59].Status != "invalid_input" || res[59].ScaleTransition {
		t.Fatalf("invalid bar emitted unexpected state: %+v", res[59])
	}
	if !res[60].ScaleTransition || res[60].EffectiveScale != ScaleLog || res[60].ScaleTransitionAt != withInvalid[60].Time {
		t.Fatalf("valid bar after invalid bar lost ScaleTransition: %+v", res[60])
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
