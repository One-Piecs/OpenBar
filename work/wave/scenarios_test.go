package wave

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"
)

func projectScenarioTest(prices []float64, direction int, closePrice, extreme float64, failureCap *float64) []Scenario {
	today := "2026-01-01"
	baseDay := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	dates := make([]string, 12)
	for i := 0; i < 12; i++ {
		dates[i] = baseDay.AddDate(0, 0, i+1).Format("2006-01-02")
	}
	points := make([]Pivot, len(prices))
	for i, p := range prices {
		k := -direction
		if i%2 != 0 {
			k = direction
		}
		points[i] = Pivot{Time: today, Price: p, Kind: k, ConfirmedAt: today, BarTime: today}
	}
	active := &ActiveWave{Level: Degree1D, Direction: direction, Label: ImpulseLabels[len(points)-1]}
	base := prices[len(prices)-1]
	breach := "above"
	if direction > 0 {
		breach = "below"
	}
	bounds := []Boundary{{Price: base, Breach: breach, Level: Degree1D, EffectiveFrom: today}}
	if failureCap != nil {
		capBreach := "below"
		if direction > 0 {
			capBreach = "above"
		}
		bounds = append(bounds, Boundary{Price: *failureCap, Breach: capBreach, Level: Degree1W, EffectiveFrom: today})
	}
	atr := 10.0
	return Projections(today, closePrice, dates, Count{Labels: ImpulseLabels, Points: points, Direction: direction},
		active, bounds, &atr, nil, nil, "", &extreme, nil, "", today)
}

func approxEqual(a, b, tol float64) bool {
	return math.Abs(a-b) <= tol
}

func TestStandardExtendsPastSwingExtremeOnFixedFibLevels(t *testing.T) {
	for _, d := range []int{1, -1} {
		p := func(x float64) float64 { return 500 + float64(d)*x }
		scens := projectScenarioTest([]float64{p(0), p(60), p(40)}, d, p(165), p(170), nil)
		std, alt := scens[0], scens[1]
		if std.ReferenceSource != "completed_impulse" || std.ReferenceAmplitude != 60 {
			t.Fatalf("dir=%d unexpected ref: %s %v", d, std.ReferenceSource, std.ReferenceAmplitude)
		}
		if len(std.FibMultipliers) != 2 || std.FibMultipliers[0] != 2.618 || std.FibMultipliers[1] != 3.618 {
			t.Fatalf("dir=%d unexpected fib multipliers: %+v", d, std.FibMultipliers)
		}
		wantA := p(40 + 60*2.618)
		wantB := p(40 + 60*3.618)
		lo, hi := min(wantA, wantB), max(wantA, wantB)
		if std.Targets == nil || !approxEqual(std.Targets[0], lo, 1e-6) || !approxEqual(std.Targets[1], hi, 1e-6) {
			t.Fatalf("dir=%d target mismatch: got %+v want [%v,%v]", d, std.Targets, lo, hi)
		}
		if float64(d)*(std.Targets[0]-p(170)) <= 0 || float64(d)*(std.Targets[1]-p(170)) <= 0 {
			t.Fatalf("dir=%d targets must exceed observed extreme", d)
		}
		if len(alt.FibMultipliers) != 2 || alt.FibMultipliers[0] != 3.618 || alt.FibMultipliers[1] != 4.236 {
			t.Fatalf("dir=%d unexpected alt multipliers: %+v", d, alt.FibMultipliers)
		}
	}
}

func TestSingleAnchorUsesObservedExcursionOrTwoATR(t *testing.T) {
	for _, tc := range []struct{ extreme, amp float64 }{{105, 20}, {140, 40}} {
		scens := projectScenarioTest([]float64{100}, 1, 102, tc.extreme, nil)
		std := scens[0]
		if std.ReferenceSource != "anchor_progress_or_two_atr" || std.ReferenceAmplitude != tc.amp {
			t.Fatalf("extreme=%v: got src=%s amp=%v", tc.extreme, std.ReferenceSource, std.ReferenceAmplitude)
		}
		if std.Targets == nil || std.Targets[0] <= tc.extreme {
			t.Fatalf("expected target > extreme: %+v", std.Targets)
		}
	}
}

func TestParentCapClipsOrSuppressesStandardExtension(t *testing.T) {
	cap1 := 125.0
	open := projectScenarioTest([]float64{100}, 1, 104, 105, &cap1)[0]
	if open.Targets == nil || open.Targets[0] != 120 || open.Targets[1] != 125 || !open.TargetClipped {
		t.Fatalf("expected clipped [120, 125], got %+v clipped=%v", open.Targets, open.TargetClipped)
	}
	cap2 := 115.0
	closed := projectScenarioTest([]float64{100}, 1, 104, 105, &cap2)[0]
	if closed.Visible || closed.Targets != nil {
		t.Fatalf("expected suppressed scenario, got %+v", closed)
	}
}

func TestRangeUsesCloseWhenPullbacksClipAndSkipsIndistinguishable(t *testing.T) {
	for _, dir := range []int{1, -1} {
		base := 100.0
		closePrice := base + float64(dir)*4
		capVal := base + float64(dir)*15
		scens := projectScenarioTest([]float64{base}, dir, closePrice, closePrice, &capVal)
		if scens[0].Visible || scens[1].Route != "range" {
			t.Fatalf("dir=%d expected hidden standard + range alt, got std.Visible=%v route=%s", dir, scens[0].Visible, scens[1].Route)
		}
		inner := closePrice + (base-closePrice)*0.618
		lo, hi := min(inner, closePrice), max(inner, closePrice)
		if !approxEqual(scens[1].Targets[0], lo, 1e-6) || !approxEqual(scens[1].Targets[1], hi, 1e-6) {
			t.Fatalf("dir=%d range targets mismatch: %+v want [%v,%v]", dir, scens[1].Targets, lo, hi)
		}
	}
	capVal := 110.0
	tiny := projectScenarioTest([]float64{100}, 1, 100.004, 100.004, &capVal)[1]
	if tiny.Visible || tiny.Targets != nil || len(tiny.Points) != 0 {
		t.Fatalf("tiny indistinguishable range should stay hidden: %+v", tiny)
	}
}

func TestSpyHourlyBoundaryProducesCompactRange(t *testing.T) {
	capVal := 781.62
	alt := projectScenarioTest([]float64{700, 760, 732.98}, 1, 739.03, 741.32, &capVal)[1]
	if alt.Route != "range" {
		t.Fatalf("expected range route, got %s", alt.Route)
	}
	if fmt.Sprintf("%.2f,%.2f", alt.Targets[0], alt.Targets[1]) != "735.29,739.03" {
		t.Fatalf("unexpected SPY targets: %+v", alt.Targets)
	}
}

func TestDescriptionsListFibonacciLevelsInPriceOrder(t *testing.T) {
	ruler := &FibRuler{
		Levels: []FibLevel{
			{Ratio: 0.236, Kind: "retracement", Price: 659.49},
			{Ratio: 0.382, Kind: "retracement", Price: 649.60},
			{Ratio: 0.500, Kind: "retracement", Price: 641.60},
			{Ratio: 0.618, Kind: "retracement", Price: 633.61},
			{Ratio: 0.786, Kind: "retracement", Price: 622.23},
		},
	}
	for _, route := range []string{"follow", "extend", "pullback", "deep_pullback", "range", "break"} {
		for _, dir := range []int{-1, 1} {
			tgs := [2]float64{655, 662}
			breach := "below"
			if dir < 0 {
				tgs = [2]float64{628.70, 638.16}
				breach = "above"
			}
			item := Scenario{
				ID: 1, Visible: true, Route: route, Targets: &tgs,
				Points:       []ScenarioPoint{{Value: 647.61}},
				Invalidation: &Boundary{Price: 670, Breach: breach},
			}
			row := &LevelResult{
				Level:     Degree1D,
				Active:    &ActiveWave{Direction: dir},
				Bars:      []Bar{{Close: 647.61}},
				Scenarios: []Scenario{item},
			}
			DescribeScenarios(row, ruler, nil)
			trig := row.Scenarios[0].Trigger
			if dir < 0 {
				if !strings.Contains(trig, "下方先看 0.500（641.60） 和 0.618（633.61）的支撑，目标 628.70–638.16。若继续走弱，再留意 0.786（622.23）。") {
					t.Fatalf("route=%s dir=-1 bad trigger: %s", route, trig)
				}
				if strings.Contains(trig, "0.382（649.60）") {
					t.Fatalf("unexpected 0.382 in dir=-1 trigger: %s", trig)
				}
			} else {
				if !strings.Contains(trig, "上方先看 0.382（649.60） 和 0.236（659.49）的压力，目标 655.00–662.00。") {
					t.Fatalf("route=%s dir=1 bad trigger: %s", route, trig)
				}
				if strings.Contains(trig, "0.500（641.60）") {
					t.Fatalf("unexpected 0.500 in dir=1 trigger: %s", trig)
				}
			}
		}
	}
}

func listingHistory(t *testing.T, start, finish string, swingPeriod float64) []RawBar {
	t.Helper()
	base := buildMarketDF(t, start, finish, nil)
	vals := make([]float64, len(base))
	for i := range base {
		vals[i] = 100 + 16*math.Sin(2*math.Pi*float64(i)/swingPeriod) + float64(i)*0.03
	}
	return buildMarketDF(t, start, finish, vals)
}

func TestShortHistoryDegreeDegradation(t *testing.T) {
	// 1. ~2.7 years -> downgrades 3M to 1M
	data2y := listingHistory(t, "2024-03-01", "2026-12-03", 120)
	now := time.Date(2026, 12, 4, 5, 0, 0, 0, time.UTC)
	res2y, err := Analyze(AnalysisInput{Symbol: "NEW", AssetType: "EQUITY", Calendar: "XNYS", ObservedAt: now, AsOf: now, Daily: data2y}, DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	if res2y.HighestLevel != Degree1M || res2y.Levels[Degree3M].Status != "insufficient" || res2y.Levels[Degree1M].Parent != nil {
		t.Fatalf("2y listing unexpected top=%s 3M=%s parent=%+v", res2y.HighestLevel, res2y.Levels[Degree3M].Status, res2y.Levels[Degree1M].Parent)
	}

	// 2. ~8 months -> downgrades to 1W and anchors 1D
	data8m := listingHistory(t, "2026-04-01", "2026-11-30", 22)
	res8m, err := Analyze(AnalysisInput{Symbol: "NEW", AssetType: "ETF", Calendar: "XNYS", ObservedAt: now, AsOf: now, Daily: data8m}, DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	if res8m.HighestLevel != Degree1W {
		t.Fatalf("8m listing expected 1W, got %s", res8m.HighestLevel)
	}
	if !res8m.Levels[Degree3M].Skipped || !res8m.Levels[Degree1M].Skipped {
		t.Fatal("expected 3M and 1M skipped for 8m listing")
	}
	week, day := res8m.Levels[Degree1W], res8m.Levels[Degree1D]
	if week.Active == nil || day.Parent == nil || day.Parent.Level != Degree1W {
		t.Fatalf("expected 1W active anchoring 1D: week.Active=%+v day.Parent=%+v", week.Active, day.Parent)
	}
	if week.Fibonacci == nil || day.Fibonacci == nil {
		t.Fatal("expected Fibonacci rulers on 1W and 1D")
	}

	// 3. ~2.5 months -> starts at 1D
	data2m := listingHistory(t, "2026-09-21", "2026-12-03", 9)
	res2m, err := Analyze(AnalysisInput{Symbol: "NEW", AssetType: "EQUITY", Calendar: "XNYS", ObservedAt: now, AsOf: now, Daily: data2m}, DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	if res2m.HighestLevel != Degree1D || res2m.Levels[Degree1D].Active == nil || res2m.Levels[Degree1D].Fibonacci == nil {
		t.Fatalf("2.5m listing unexpected: top=%s active=%+v", res2m.HighestLevel, res2m.Levels[Degree1D].Active)
	}

	// 4. 10 sessions -> candles only
	data10 := listingHistory(t, "2026-11-19", "2026-12-03", 8)
	res10, err := Analyze(AnalysisInput{Symbol: "NEW", AssetType: "EQUITY", Calendar: "XNYS", ObservedAt: now, AsOf: now, Daily: data10}, DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	if res10.HighestLevel != Degree1D || res10.Chain != "" || res10.Levels[Degree1D].ClosedBars != 10 {
		t.Fatalf("10d listing unexpected: top=%s chain=%q closed=%d", res10.HighestLevel, res10.Chain, res10.Levels[Degree1D].ClosedBars)
	}
	if !strings.Contains(res10.Levels[Degree1D].Message, "上市不足 20 个交易日") {
		t.Fatalf("expected <20 session warning, got %q", res10.Levels[Degree1D].Message)
	}
}
