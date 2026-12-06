package wave

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"
)

func testCandles(values []float64, formingLast bool) []Bar {
	start := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	bars := make([]Bar, len(values))
	for i, p := range values {
		day := start.AddDate(0, 0, i)
		label := day.Format("2006-01-02")
		closeMs := day.Add(21 * time.Hour).UnixMilli()
		bars[i] = Bar{
			Time:      day.UnixMilli(),
			CloseTime: closeMs,
			Label:     label,
			PeriodEnd: label,
			Open:      p,
			High:      p + 0.25,
			Low:       p - 0.25,
			Close:     p,
			Volume:    1,
			HighOn:    label,
			LowOn:     label,
			HighTime:  day.UnixMilli(),
			LowTime:   day.UnixMilli(),
			IsForming: formingLast && i == len(values)-1,
		}
	}
	return bars
}

type sliceMock struct {
	rows         []PriceBar
	firstHourDay string
	hasHourly    bool
}

func (s sliceMock) PriceSlice(_ Degree, start, end string, _ bool) []PriceBar {
	var out []PriceBar
	pastStart := false
	for _, r := range s.rows {
		if r.Time >= start && (end == "" || r.Time <= end) {
			if !pastStart {
				pastStart = true
				continue // Python price_slice does subset.iloc[1:] on daily bars
			}
			out = append(out, r)
		}
	}
	return out
}

func (s sliceMock) FirstHourDay() (string, bool) {
	return s.firstHourDay, s.hasHourly
}

func TestConfirmedPivotsArePrefixInvariant(t *testing.T) {
	vals := []float64{
		100, 100, 100, 100, 100, 100, 100, 100, 100, 100, 100, 100, 100, 100,
		98, 96, 99, 102, 107, 103, 101, 99, 103, 110, 106, 98, 109, 93, 115,
	}
	bars := testCandles(vals, false)
	full := Detect(bars, 1.0, 2, 14, nil, nil)
	if len(full.Pivots) < 4 {
		t.Fatalf("expected >= 4 pivots, got %d", len(full.Pivots))
	}
	for _, p := range full.Pivots {
		if !(p.Time < p.ConfirmedAt) {
			t.Fatalf("pivot %v confirmed at %v violates strict causality", p.Time, p.ConfirmedAt)
		}
		if p.ConfirmedTime <= p.EventTime {
			t.Fatalf("pivot confirmed ms %d <= event ms %d", p.ConfirmedTime, p.EventTime)
		}
	}
	for end := 14; end <= len(bars); end++ {
		partial := Detect(bars[:end], 1.0, 2, 14, nil, nil)
		cutoff := bars[end-1].Label
		var expected []Pivot
		for _, p := range full.Pivots {
			if p.ConfirmedAt <= cutoff {
				expected = append(expected, p)
			}
		}
		if len(partial.Pivots) != len(expected) {
			t.Fatalf("end=%d: got %d pivots, want %d", end, len(partial.Pivots), len(expected))
		}
		for i := range expected {
			if partial.Pivots[i] != expected[i] {
				t.Fatalf("end=%d pivot[%d] mismatch: got %+v, want %+v", end, i, partial.Pivots[i], expected[i])
			}
		}
	}
}

func TestIncrementalPivotDetectorMatchesBatch(t *testing.T) {
	vals := []float64{
		100, 100, 100, 100, 100, 100, 100, 100, 100, 100, 100, 100, 100, 100,
		98, 96, 99, 102, 107, 103, 101, 99, 103, 110, 106, 98, 109, 93, 115, 118,
	}
	bars := testCandles(vals, true)
	batch := Detect(bars, 1.0, 2, 14, nil, nil)

	atrState := NewATRState(14)
	det := NewPivotDetector(1.0, 2, nil)
	for _, b := range bars[:len(bars)-1] {
		v, ok := atrState.Update(b)
		det.StepClosed(b, v, ok)
	}
	inc := det.Snapshot(bars[len(bars)-1])
	if len(inc.Pivots) != len(batch.Pivots) {
		t.Fatalf("incremental pivots=%d, batch=%d", len(inc.Pivots), len(batch.Pivots))
	}
	for i := range batch.Pivots {
		if inc.Pivots[i] != batch.Pivots[i] {
			t.Fatalf("pivot[%d] mismatch: inc=%+v batch=%+v", i, inc.Pivots[i], batch.Pivots[i])
		}
	}
	if (inc.Pending == nil) != (batch.Pending == nil) || (inc.Pending != nil && *inc.Pending != *batch.Pending) {
		t.Fatalf("pending mismatch: inc=%+v batch=%+v", inc.Pending, batch.Pending)
	}
	if math.Abs(inc.ATR-batch.ATR) > 1e-12 {
		t.Fatalf("atr mismatch: inc=%v batch=%v", inc.ATR, batch.ATR)
	}
}

func TestFormingBarDoesNotConfirmOrChangeATR(t *testing.T) {
	vals := []float64{
		100, 100, 100, 100, 100, 100, 100, 100, 100, 100, 100, 100, 100, 100,
		95, 92, 109, 113, 115,
	}
	closed := testCandles(vals, false)
	closedATR := WilderATR(closed, 14)
	closedDet := Detect(closed, 1.1, 2, 14, nil, nil)

	for _, spike := range []float64{15, 325} {
		withForming := testCandles(append(append([]float64{}, vals...), spike), true)
		gotATR := WilderATR(withForming, 14)
		gotDet := Detect(withForming, 1.1, 2, 14, nil, nil)
		if len(gotATR) != len(closedATR) {
			t.Fatalf("spike %v changed ATR map length: %d vs %d", spike, len(gotATR), len(closedATR))
		}
		for k, v := range closedATR {
			if gotATR[k] != v {
				t.Fatalf("spike %v changed ATR[%s]: %v vs %v", spike, k, gotATR[k], v)
			}
		}
		if len(gotDet.Pivots) != len(closedDet.Pivots) {
			t.Fatalf("spike %v changed confirmed pivots: %d vs %d", spike, len(gotDet.Pivots), len(closedDet.Pivots))
		}
	}
}

func TestIronRulesInBothDirections(t *testing.T) {
	cases := []struct {
		name   string
		prices []float64
		prefix string
	}{
		{"Rule1", []float64{100, 110, 95}, "铁律 1"},
		{"Rule2", []float64{100, 110, 108, 116, 111, 130}, "铁律 2"},
		{"Rule3", []float64{100, 110, 105, 129, 109}, "铁律 3"},
	}
	for _, tc := range cases {
		for _, dir := range []int{1, -1} {
			prices := make([]float64, len(tc.prices))
			for i, v := range tc.prices {
				if dir > 0 {
					prices[i] = v
				} else {
					prices[i] = 250 - v
				}
			}
			_, msg := ImpulseViolation(prices, dir, 0)
			if !strings.HasPrefix(msg, tc.prefix) {
				t.Fatalf("%s dir=%d: got %q, want prefix %q", tc.name, dir, msg, tc.prefix)
			}
		}
	}
}

func TestValidImpulseAndETFOverlap(t *testing.T) {
	if code, msg := ImpulseViolation([]float64{100, 110, 106, 125, 115, 127}, 1, 0); code != ViolationNone {
		t.Fatalf("unexpected violation: %s", msg)
	}
	if _, msg := ImpulseViolation([]float64{100, 110, 106, 125, 109.8}, 1, 0); !strings.HasPrefix(msg, "铁律 3") {
		t.Fatalf("expected 铁律 3 without overlap, got %q", msg)
	}
	if code, msg := ImpulseViolation([]float64{100, 110, 106, 125, 109.8}, 1, 0.03); code != ViolationNone {
		t.Fatalf("expected valid with 3%% ETF overlap, got %s", msg)
	}
}

func TestIgnoredLowerDegreeExtremeCannotHideRuleBreach(t *testing.T) {
	dates := []string{"2026-01-05", "2026-01-06", "2026-01-07", "2026-01-08"}
	vals := []float64{100, 115, 95, 106}
	rows := make([]PriceBar, len(dates))
	for i, d := range dates {
		rows[i] = PriceBar{Time: d, Open: vals[i], High: vals[i] + 0.25, Low: vals[i] - 0.25, Close: vals[i]}
	}
	points := []Pivot{
		{Time: dates[0], Price: 99.75, Kind: -1, ConfirmedAt: dates[0]},
		{Time: dates[1], Price: 115.25, Kind: 1, ConfirmedAt: dates[1]},
		{Time: dates[3], Price: 105.75, Kind: -1, ConfirmedAt: dates[3]},
	}
	count := ReadCount(points, 1, ImpulseLabels, 0)
	if count.Violation != "" {
		t.Fatalf("unexpected direct count violation: %s", count.Violation)
	}
	_, msg := CompletedLegsViolation(sliceMock{rows: rows}, count, 0, Degree1D)
	if !strings.HasPrefix(msg, "铁律 1") {
		t.Fatalf("expected 铁律 1 from interior low breach, got %q", msg)
	}
}

func TestOddWaveInteriorBreachAndRepair(t *testing.T) {
	prices := []float64{100, 120, 112, 150, 132, 168}
	for _, waveNum := range []int{1, 3, 5} {
		for _, dir := range []int{1, -1} {
			mirror := func(p float64) float64 {
				if dir == 1 {
					return p
				}
				return 300 - p
			}
			var vals []float64
			for leg := 1; leg <= waveNum; leg++ {
				origin, target := prices[leg-1], prices[leg]
				interior := (origin + target) / 2
				if leg == waveNum {
					interior = origin - 2
				}
				vals = append(vals, origin, interior)
			}
			vals = append(vals, prices[waveNum])
			rows := make([]PriceBar, len(vals))
			for i, v := range vals {
				mv := mirror(v)
				rows[i] = PriceBar{
					Time:  fmt.Sprintf("2026-01-%02d", 5+i),
					Open:  mv,
					High:  mv + 0.25,
					Low:   mv - 0.25,
					Close: mv,
				}
			}
			var points []Pivot
			for idx := 0; idx <= waveNum; idx++ {
				kind := dir
				if idx%2 == 0 {
					kind = -dir
				}
				d := rows[idx*2].Time
				points = append(points, Pivot{
					Time:        d,
					Price:       mirror(prices[idx]) + float64(kind)*0.25,
					Kind:        kind,
					ConfirmedAt: d,
				})
			}
			count := ReadCount(points, dir, ImpulseLabels, 0)
			if count.Done() != waveNum || count.Violation != "" {
				t.Fatalf("wave=%d dir=%d: count done=%d violation=%q", waveNum, dir, count.Done(), count.Violation)
			}
			_, msg := CompletedLegsViolation(sliceMock{rows: rows}, count, 0, Degree1D)
			if !strings.Contains(msg, fmt.Sprintf("第 %d 浪", waveNum)) {
				t.Fatalf("wave=%d dir=%d: expected violation mentioning wave %d, got %q", waveNum, dir, waveNum, msg)
			}

			mid := mirror((prices[waveNum-1] + prices[waveNum]) / 2)
			rows[len(rows)-2].Open = mid
			rows[len(rows)-2].High = mid + 0.25
			rows[len(rows)-2].Low = mid - 0.25
			rows[len(rows)-2].Close = mid
			if _, msg := CompletedLegsViolation(sliceMock{rows: rows}, count, 0, Degree1D); msg != "" {
				t.Fatalf("wave=%d dir=%d repaired should pass, got %q", waveNum, dir, msg)
			}
		}
	}
}

func TestCrossedHandlesEmptyHourlyWithoutPanic(t *testing.T) {
	m := sliceMock{hasHourly: false}
	bounds := []Boundary{{Price: 100, Breach: "below", Level: Degree1D, EffectiveFrom: "2026-01-01"}}
	if got := Crossed(m, bounds, false, Degree1H); got != nil {
		t.Fatalf("expected nil breach on empty mock, got %+v", got)
	}
}

func TestConfigPresetsAndHashDeterminism(t *testing.T) {
	std := ConfigForPreset(PresetStandard)
	fine := ConfigForPreset(PresetFine)
	macro := ConfigForPreset(PresetMacro)
	if std.Hash() == fine.Hash() || std.Hash() == macro.Hash() {
		t.Fatal("distinct presets must produce distinct config hashes")
	}
	if std.Factor(Degree1D) != 1.8 || fine.Factor(Degree3M) != 1.2 || macro.Factor(Degree1H) != 2.5 {
		t.Fatal("preset factors do not match WaveDesk defaults")
	}
	if std.ActiveOverlap("SPY", "UNKNOWN") != 0 {
		t.Fatal("overlap should be disabled when AllowETFOverlap is false")
	}
	std.AllowETFOverlap = true
	if std.ActiveOverlap("SPY", "UNKNOWN") != 0.03 {
		t.Fatalf("expected 0.03 overlap for SPY ETF, got %v", std.ActiveOverlap("SPY", "UNKNOWN"))
	}
}
