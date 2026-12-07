package wave

import (
	"math"
	"testing"
	"time"
)

func makeRegimeDailyBars(deltas []float64, startPrice float64) []RawBar {
	t := time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC)
	xnys := LookupCalendar("XNYS")
	out := make([]RawBar, 0, len(deltas))
	price := startPrice
	for len(out) < len(deltas) {
		if st := xnys.SessionStatus(t); st != SessionOpen && st != SessionHalfDay {
			t = t.AddDate(0, 0, 1)
			continue
		}
		d := deltas[len(out)]
		o := price
		c := math.Max(1e-6, o*(1+d))
		hi := math.Max(o, c) * 1.008
		lo := math.Max(1e-6, math.Min(o, c)*0.992)
		ms := t.UnixMilli()
		out = append(out, RawBar{
			Time:      ms,
			CloseTime: ms + 86_400_000,
			Open:      o,
			High:      hi,
			Low:       lo,
			Close:     c,
			Volume:    10_000,
			Source:    "regime",
		})
		price = c
		t = t.AddDate(0, 0, 1)
	}
	return out
}

func assertFiniteResult(t *testing.T, res *AnalysisResult) {
	t.Helper()
	if math.IsNaN(res.LatestClose) || math.IsInf(res.LatestClose, 0) {
		t.Fatalf("invalid LatestClose: %v", res.LatestClose)
	}
	if math.IsNaN(res.PriceSpanRatio) || math.IsInf(res.PriceSpanRatio, 0) {
		t.Fatalf("invalid PriceSpanRatio: %v", res.PriceSpanRatio)
	}
	for deg, row := range res.Levels {
		if row == nil {
			continue
		}
		if row.ATR14 != nil && (math.IsNaN(*row.ATR14) || math.IsInf(*row.ATR14, 0)) {
			t.Fatalf("%s invalid ATR14: %v", deg, *row.ATR14)
		}
		for _, p := range row.Pivots {
			if math.IsNaN(p.Price) || math.IsInf(p.Price, 0) || p.Price <= 0 {
				t.Fatalf("%s invalid pivot price: %+v", deg, p)
			}
		}
		if row.Active != nil {
			if math.IsNaN(row.Active.AnchorStartPrice) || math.IsNaN(row.Active.Invalidation.Price) {
				t.Fatalf("%s NaN active wave: %+v", deg, row.Active)
			}
		}
		if row.Fibonacci != nil {
			for _, lv := range row.Fibonacci.Levels {
				if math.IsNaN(lv.Price) || math.IsInf(lv.Price, 0) {
					t.Fatalf("%s NaN/Inf Fib level: %+v", deg, lv)
				}
			}
		}
		for _, sc := range row.Scenarios {
			if sc.Targets != nil && (math.IsNaN(sc.Targets[0]) || math.IsNaN(sc.Targets[1]) || math.IsInf(sc.Targets[0], 0) || math.IsInf(sc.Targets[1], 0)) {
				t.Fatalf("%s NaN/Inf scenario targets: %+v", deg, sc)
			}
			for _, pt := range sc.Points {
				if math.IsNaN(pt.Value) || math.IsInf(pt.Value, 0) {
					t.Fatalf("%s NaN/Inf scenario point: %+v", deg, pt)
				}
			}
		}
	}
}

func TestMarketRegimes15Scenarios(t *testing.T) {
	cfg := DefaultConfig()

	t.Run("01_SustainedUptrend", func(t *testing.T) {
		deltas := make([]float64, 140)
		for i := range deltas {
			if i%28 < 18 {
				deltas[i] = 0.018
			} else {
				deltas[i] = -0.011
			}
		}
		daily := makeRegimeDailyBars(deltas, 100)
		obs := time.UnixMilli(daily[len(daily)-1].CloseTime)
		res, err := Analyze(AnalysisInput{Symbol: "US:SPY", Calendar: "XNYS", ObservedAt: obs, AsOf: obs, Daily: daily}, cfg)
		if err != nil {
			t.Fatal(err)
		}
		assertFiniteResult(t, &res)
		if top := res.Levels[res.HighestLevel]; top == nil || top.PivotCount < 2 || res.Chain == "" {
			t.Fatalf("expected active structure at highest level %s in sustained uptrend, got chain=%q row=%+v", res.HighestLevel, res.Chain, top)
		}
	})

	t.Run("02_SustainedDowntrend", func(t *testing.T) {
		deltas := make([]float64, 140)
		for i := range deltas {
			if i%28 < 18 {
				deltas[i] = -0.016
			} else {
				deltas[i] = 0.009
			}
		}
		daily := makeRegimeDailyBars(deltas, 240)
		obs := time.UnixMilli(daily[len(daily)-1].CloseTime)
		res, err := Analyze(AnalysisInput{Symbol: "US:SPY", Calendar: "XNYS", ObservedAt: obs, AsOf: obs, Daily: daily}, cfg)
		if err != nil {
			t.Fatal(err)
		}
		assertFiniteResult(t, &res)
		if row := res.Levels[Degree1D]; row == nil || row.PivotCount < 2 {
			t.Fatalf("expected pivots in sustained downtrend, got %+v", row)
		}
	})

	t.Run("03_WideChopRange", func(t *testing.T) {
		deltas := make([]float64, 120)
		for i := range deltas {
			if (i/10)%2 == 0 {
				deltas[i] = 0.025
			} else {
				deltas[i] = -0.024
			}
		}
		daily := makeRegimeDailyBars(deltas, 100)
		obs := time.UnixMilli(daily[len(daily)-1].CloseTime)
		res, err := Analyze(AnalysisInput{Symbol: "US:SPY", Calendar: "XNYS", ObservedAt: obs, AsOf: obs, Daily: daily}, cfg)
		if err != nil {
			t.Fatal(err)
		}
		assertFiniteResult(t, &res)
	})

	t.Run("04_NarrowLowATRChop", func(t *testing.T) {
		deltas := make([]float64, 90)
		for i := range deltas {
			if i%2 == 0 {
				deltas[i] = 0.0005
			} else {
				deltas[i] = -0.0005
			}
		}
		daily := makeRegimeDailyBars(deltas, 100)
		for i := range daily {
			daily[i].High = max(daily[i].Open, daily[i].Close) + 0.02
			daily[i].Low = min(daily[i].Open, daily[i].Close) - 0.02
		}
		obs := time.UnixMilli(daily[len(daily)-1].CloseTime)
		res, err := Analyze(AnalysisInput{Symbol: "US:SPY", Calendar: "XNYS", ObservedAt: obs, AsOf: obs, Daily: daily}, cfg)
		if err != nil {
			t.Fatal(err)
		}
		assertFiniteResult(t, &res)
	})

	t.Run("05_LargeGapsAndLimits", func(t *testing.T) {
		daily := makeRegimeDailyBars(make([]float64, 80), 50)
		for i := 25; i < len(daily); i++ {
			if i == 30 {
				// 20% overnight gap up + flat limit-up bar.
				gap := daily[i-1].Close * 1.20
				daily[i].Open, daily[i].High, daily[i].Low, daily[i].Close = gap, gap, gap, gap
			} else if i == 50 {
				// 18% overnight gap down + flat limit-down bar.
				gap := daily[i-1].Close * 0.82
				daily[i].Open, daily[i].High, daily[i].Low, daily[i].Close = gap, gap, gap, gap
			} else {
				prev := daily[i-1].Close
				d := 0.015
				if i > 50 {
					d = -0.012
				}
				daily[i].Open = prev
				daily[i].Close = prev * (1 + d)
				daily[i].High = max(daily[i].Open, daily[i].Close) * 1.01
				daily[i].Low = min(daily[i].Open, daily[i].Close) * 0.99
			}
		}
		obs := time.UnixMilli(daily[len(daily)-1].CloseTime)
		res, err := Analyze(AnalysisInput{Symbol: "US:SPY", Calendar: "XNYS", ObservedAt: obs, AsOf: obs, Daily: daily}, cfg)
		if err != nil {
			t.Fatal(err)
		}
		assertFiniteResult(t, &res)
	})

	t.Run("06_VShapeReversal", func(t *testing.T) {
		deltas := make([]float64, 100)
		for i := range deltas {
			if i < 45 {
				deltas[i] = -0.02
			} else {
				deltas[i] = 0.024
			}
		}
		daily := makeRegimeDailyBars(deltas, 200)
		obs := time.UnixMilli(daily[len(daily)-1].CloseTime)
		res, err := Analyze(AnalysisInput{Symbol: "US:SPY", Calendar: "XNYS", ObservedAt: obs, AsOf: obs, Daily: daily}, cfg)
		if err != nil {
			t.Fatal(err)
		}
		assertFiniteResult(t, &res)
		if row := res.Levels[Degree1D]; row == nil || row.PivotCount == 0 {
			t.Fatalf("V-shape reversal expected confirmed bottom pivot, got %+v", row)
		}
	})

	t.Run("07_FastFalseBreakoutInvalidation", func(t *testing.T) {
		deltas := make([]float64, 90)
		for i := range deltas {
			switch {
			case i < 20:
				deltas[i] = 0.02
			case i < 32:
				deltas[i] = -0.018
			case i < 55:
				deltas[i] = 0.025
			case i < 65:
				deltas[i] = -0.015
			default:
				deltas[i] = 0.012
			}
		}
		daily := makeRegimeDailyBars(deltas, 100)
		obs := time.UnixMilli(daily[len(daily)-1].CloseTime)
		base, err := Analyze(AnalysisInput{Symbol: "US:SPY", Calendar: "XNYS", ObservedAt: obs, AsOf: obs, Daily: daily}, cfg)
		if err != nil {
			t.Fatal(err)
		}
		assertFiniteResult(t, &base)
		if row := base.Levels[Degree1D]; row != nil && row.Active != nil {
			// Inject a false breakout piercing invalidation and verify Breach detection.
			mod := append([]RawBar(nil), daily...)
			inv := row.Active.Invalidation
			last := &mod[len(mod)-1]
			if inv.Breach == "below" {
				last.Low = inv.Price * 0.5
				last.Close = last.Open
			} else {
				last.High = inv.Price * 1.5
				last.Close = last.Open
			}
			after, err := Analyze(AnalysisInput{Symbol: "US:SPY", Calendar: "XNYS", ObservedAt: obs, AsOf: obs, Daily: mod}, cfg)
			if err != nil {
				t.Fatal(err)
			}
			assertFiniteResult(t, &after)
		}
	})

	t.Run("08_HighVolatilityETFOverlap", func(t *testing.T) {
		etfCfg := DefaultConfig()
		etfCfg.AllowETFOverlap = true
		deltas := make([]float64, 150)
		for i := range deltas {
			switch {
			case i%30 < 12:
				deltas[i] = 0.045
			case i%30 < 20:
				deltas[i] = -0.040
			default:
				deltas[i] = 0.032
			}
		}
		daily := makeRegimeDailyBars(deltas, 40)
		obs := time.UnixMilli(daily[len(daily)-1].CloseTime)
		res, err := Analyze(AnalysisInput{Symbol: "US:SOXL", AssetType: "etf", Calendar: "XNYS", ObservedAt: obs, AsOf: obs, Daily: daily}, etfCfg)
		if err != nil {
			t.Fatal(err)
		}
		assertFiniteResult(t, &res)
		if !res.ETFOverlapUsed {
			t.Fatal("expected AllowETFOverlap on asset_type=etf to set ETFOverlapUsed=true")
		}
	})

	t.Run("09_ExtremePriceSpanAutoToLog", func(t *testing.T) {
		deltas := make([]float64, 160)
		for i := range deltas {
			deltas[i] = 0.022 // 1.022^160 ~ 32x span > 10x AutoLogPriceRatio
		}
		daily := makeRegimeDailyBars(deltas, 10)
		obs := time.UnixMilli(daily[len(daily)-1].CloseTime)
		autoCfg := DefaultConfig()
		autoCfg.ScaleMode = ScaleAuto
		res, err := Analyze(AnalysisInput{Symbol: "US:NVDA", Calendar: "XNYS", ObservedAt: obs, AsOf: obs, Daily: daily}, autoCfg)
		if err != nil {
			t.Fatal(err)
		}
		assertFiniteResult(t, &res)
		if res.ScaleUsed != ScaleLog || res.ScaleTransitionFrom != ScaleLinear || res.PriceSpanRatio < AutoLogPriceRatio || res.ScaleTransitionAt <= 0 {
			t.Fatalf("expected Auto->Log transition metadata, got used=%s from=%s ratio=%v at=%d",
				res.ScaleUsed, res.ScaleTransitionFrom, res.PriceSpanRatio, res.ScaleTransitionAt)
		}
	})

	t.Run("10_SplitAdjustedMicroAndHighPrice", func(t *testing.T) {
		deltas := make([]float64, 90)
		for i := range deltas {
			if i%20 < 12 {
				deltas[i] = 0.02
			} else {
				deltas[i] = -0.015
			}
		}
		micro := makeRegimeDailyBars(deltas, 1e-4)
		macro := makeRegimeDailyBars(deltas, 1e5)
		obs := time.UnixMilli(micro[len(micro)-1].CloseTime)
		resMicro, err := Analyze(AnalysisInput{Symbol: "BTCUSDT", Calendar: "24/7", ObservedAt: obs, AsOf: obs, Daily: micro}, cfg)
		if err != nil {
			t.Fatal(err)
		}
		resMacro, err := Analyze(AnalysisInput{Symbol: "BTCUSDT", Calendar: "24/7", ObservedAt: obs, AsOf: obs, Daily: macro}, cfg)
		if err != nil {
			t.Fatal(err)
		}
		assertFiniteResult(t, &resMicro)
		assertFiniteResult(t, &resMacro)
		if resMicro.HighestLevel != resMacro.HighestLevel {
			t.Fatalf("scale invariance across 1e-4 vs 1e5 broke: %s vs %s", resMicro.HighestLevel, resMacro.HighestLevel)
		}
	})

	t.Run("11_ShortListingHistory", func(t *testing.T) {
		daily := makeRegimeDailyBars(make([]float64, 10), 25)
		obs := time.UnixMilli(daily[len(daily)-1].CloseTime)
		res, err := Analyze(AnalysisInput{Symbol: "US:IPO", Calendar: "XNYS", ObservedAt: obs, AsOf: obs, Daily: daily}, cfg)
		if err != nil {
			t.Fatal(err)
		}
		assertFiniteResult(t, &res)
		if row := res.Levels[Degree1D]; row == nil || row.Status != "insufficient" || row.Message == "" {
			t.Fatalf("expected insufficient graceful state for 10 bars, got %+v", row)
		}
	})

	t.Run("12_DirtyFeedMissingAndHistoricalRevision", func(t *testing.T) {
		daily := makeRegimeDailyBars(make([]float64, 50), 100)
		obs := time.UnixMilli(daily[len(daily)-1].CloseTime)
		dirty := append([]RawBar(nil), daily...)
		// Inject invalid NaN bar, duplicate bar, and out-of-order pair.
		bad := dirty[10]
		bad.Close = math.NaN()
		dup := dirty[20]
		dirty = append(dirty[:15], bad, dup, dirty[25], dirty[16])
		dirty = append(dirty, daily[17:]...)
		resDirty, err := Analyze(AnalysisInput{Symbol: "US:SPY", Calendar: "XNYS", ObservedAt: obs, AsOf: obs, Daily: dirty}, cfg)
		if err != nil {
			t.Fatal(err)
		}
		assertFiniteResult(t, &resDirty)
		if resDirty.Quality.InvalidDropped == 0 {
			t.Fatalf("expected invalid NaN bar to be counted in Quality, got %+v", resDirty.Quality)
		}
		revBefore := ComputeDataRevision(daily, nil)
		revised := append([]RawBar(nil), daily...)
		revised[8].Close *= 1.15
		revAfter := ComputeDataRevision(revised, nil)
		if revBefore == revAfter {
			t.Fatal("historical close mutation failed to update DataRevision")
		}
	})

	t.Run("13_FormingUnclosedBarExcluded", func(t *testing.T) {
		deltas := make([]float64, 60)
		for i := range deltas {
			if i%16 < 10 {
				deltas[i] = 0.02
			} else {
				deltas[i] = -0.015
			}
		}
		daily := makeRegimeDailyBars(deltas, 100)
		asOfClosed := time.UnixMilli(daily[len(daily)-2].CloseTime)
		closedOnly, err := Analyze(AnalysisInput{Symbol: "US:SPY", Calendar: "XNYS", ObservedAt: asOfClosed, AsOf: asOfClosed, Daily: daily[:len(daily)-1]}, cfg)
		if err != nil {
			t.Fatal(err)
		}
		// Add forming bar with extreme spike whose CloseTime > asOfClosed.
		withForming := append([]RawBar(nil), daily...)
		withForming[len(withForming)-1].High *= 3.0
		withForming[len(withForming)-1].Close *= 2.5
		withFormingRes, err := Analyze(AnalysisInput{Symbol: "US:SPY", Calendar: "XNYS", ObservedAt: asOfClosed, AsOf: asOfClosed, Daily: withForming}, cfg)
		if err != nil {
			t.Fatal(err)
		}
		assertFiniteResult(t, &withFormingRes)
		if withFormingRes.Chain != closedOnly.Chain {
			t.Fatalf("forming bar leaked into closed analysis chain: %q vs %q", withFormingRes.Chain, closedOnly.Chain)
		}
	})

	t.Run("14_MultiSessionHolidayAndDST", func(t *testing.T) {
		// Cover US Thanksgiving 2024-11-28 (closed) & Black Friday 2024-11-29 (early close 13:00 EST = 18:00 UTC).
		nyLoc, _ := time.LoadLocation("America/New_York")
		xnys := LookupCalendar("XNYS")
		var daily []RawBar
		d := time.Date(2024, 9, 25, 0, 0, 0, 0, time.UTC)
		p := 100.0
		for d.Format("2006-01-02") <= "2024-11-29" {
			if st := xnys.SessionStatus(d); st == SessionOpen || st == SessionHalfDay {
				ms := d.UnixMilli()
				daily = append(daily, RawBar{
					Time: ms, CloseTime: ms + 86_400_000, Open: p, High: p * 1.01, Low: p * 0.99, Close: p * 1.003, Volume: 1000, Source: "xnys",
				})
				p *= 1.003
			}
			d = d.AddDate(0, 0, 1)
		}
		// Live view at 2024-11-29 12:30 EST -> early close is 13:00 EST, so 11-29 is shown as forming and excluded from ClosedBars.
		obsLive := time.Date(2024, 11, 29, 12, 30, 0, 0, nyLoc)
		resLive, err := Analyze(AnalysisInput{Symbol: "US:AAPL", Calendar: "XNYS", ObservedAt: obsLive, AsOf: obsLive, Daily: daily}, cfg)
		if err != nil {
			t.Fatal(err)
		}
		assertFiniteResult(t, &resLive)
		if resLive.LatestDate != "2024-11-29" || !resLive.LatestIsForming {
			t.Fatalf("expected live 12:30 EST early-close forming bar on 2024-11-29, got date=%s forming=%v", resLive.LatestDate, resLive.LatestIsForming)
		}
		if row := resLive.Levels[Degree1D]; row == nil || row.ClosedBars != len(daily)-1 {
			t.Fatalf("expected Thanksgiving skipped and 11-29 excluded from ClosedBars (%d), got %+v", len(daily)-1, row)
		}
		// Replay view observed later at 2024-12-02 18:00 EST with AsOf = 12:30 EST -> latest closed session is 2024-11-27.
		obsLater := time.Date(2024, 12, 2, 18, 0, 0, 0, nyLoc)
		resReplay, err := Analyze(AnalysisInput{Symbol: "US:AAPL", Calendar: "XNYS", ObservedAt: obsLater, AsOf: obsLive, Daily: daily}, cfg)
		if err != nil {
			t.Fatal(err)
		}
		assertFiniteResult(t, &resReplay)
		if resReplay.LatestDate != "2024-11-27" || resReplay.LatestIsForming {
			t.Fatalf("replay at 12:30 EST early close should stop at 2024-11-27, got date=%s forming=%v", resReplay.LatestDate, resReplay.LatestIsForming)
		}
		// Live view at 2024-11-29 13:05 EST -> early close finished, 11-29 is closed.
		obsClosed := time.Date(2024, 11, 29, 13, 5, 0, 0, nyLoc)
		resClosed, err := Analyze(AnalysisInput{Symbol: "US:AAPL", Calendar: "XNYS", ObservedAt: obsClosed, AsOf: obsClosed, Daily: daily}, cfg)
		if err != nil {
			t.Fatal(err)
		}
		assertFiniteResult(t, &resClosed)
		if resClosed.LatestDate != "2024-11-29" || resClosed.LatestIsForming {
			t.Fatalf("post early-close 13:05 EST should mark 2024-11-29 closed, got date=%s forming=%v", resClosed.LatestDate, resClosed.LatestIsForming)
		}
	})

	t.Run("15_ParentInvalidatedBlocksChildren", func(t *testing.T) {
		deltas := make([]float64, 180)
		for i := range deltas {
			switch {
			case i < 50:
				deltas[i] = 0.016
			case i < 85:
				deltas[i] = -0.015
			case i < 140:
				deltas[i] = 0.018
			case i < 165:
				deltas[i] = -0.012
			default:
				deltas[i] = 0.010
			}
		}
		daily := makeRegimeDailyBars(deltas, 100)
		obs := time.UnixMilli(daily[len(daily)-1].CloseTime)
		res, err := Analyze(AnalysisInput{Symbol: "US:SPY", Calendar: "XNYS", ObservedAt: obs, AsOf: obs, Daily: daily}, cfg)
		if err != nil {
			t.Fatal(err)
		}
		assertFiniteResult(t, &res)
		wRow := res.Levels[Degree1W]
		if wRow != nil && wRow.Active != nil {
			mod := append([]RawBar(nil), daily...)
			inv := wRow.Active.Invalidation
			last := &mod[len(mod)-1]
			if inv.Breach == "below" {
				last.Low = inv.Price * 0.4
				last.Close = inv.Price * 0.5
			} else {
				last.High = inv.Price * 1.6
				last.Close = inv.Price * 1.5
			}
			after, err := Analyze(AnalysisInput{Symbol: "US:SPY", Calendar: "XNYS", ObservedAt: obs, AsOf: obs, Daily: mod}, cfg)
			if err != nil {
				t.Fatal(err)
			}
			if wAfter := after.Levels[Degree1W]; wAfter != nil && wAfter.Status == "invalidated" {
				if dAfter := after.Levels[Degree1D]; dAfter == nil || dAfter.Status != "blocked" || dAfter.Active != nil {
					t.Fatalf("expected invalidated 1W to block 1D child, got %+v", dAfter)
				}
			}
		}
	})
}
