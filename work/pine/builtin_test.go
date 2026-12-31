package pine

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"candle/market"
)

func testBars(n int) []market.Bar {
	bars := make([]market.Bar, n)
	p := 100.0
	for i := range bars {
		o := p
		c := o * (1 + math.Sin(float64(i)*0.7)*0.01 + math.Cos(float64(i)*0.31)*0.006)
		bars[i] = market.Bar{T: int64(i) * 3_600_000, O: o, C: c, H: math.Max(o, c) * 1.004, L: math.Min(o, c) * 0.995, V: 100 + float64(i%7)*30}
		p = c
	}
	return bars
}

// Every indicator OpenBar ships compiles and gives values.
func TestShippedIndicatorsRun(t *testing.T) {
	files, _ := filepath.Glob("../indicators/*.pine")
	if len(files) < 21 {
		t.Fatalf("found %d indicators", len(files))
	}
	bars := testBars(300)
	for _, f := range files {
		src, _ := os.ReadFile(f)
		s, err := Compile(string(src))
		if err != nil {
			e := err.(*Error)
			t.Errorf("%s:%d: %v", f, Line(string(src), e.Start), err)
			continue
		}
		m := s.Run(nil, bars, nil, 0, Env{IntervalMs: 3_600_000, Period: "60"})
		if m.Err != nil {
			t.Errorf("%s: %v", f, m.Err)
			continue
		}
		// A trend's stop is drawn by its uptrend's plot or its downtrend's,
		// one of them on any bar.
		oneSide := map[string]bool{"supertrend.pine": true, "vstop.pine": true}[filepath.Base(f)]
		shown := 0
		for j, p := range s.Plots {
			if p.Hidden {
				continue
			}
			v := m.Plots[j][len(bars)-1]
			if !math.IsNaN(v) {
				shown++
			} else if !oneSide && !(filepath.Base(f) == "vwap.pine" && j > 0) && !(filepath.Base(f) == "vegas.pine" && j >= 3) && !((filepath.Base(f) == "strat_ma_system.pine" || filepath.Base(f) == "ma_system.pine") && p.Title == "保护价（收盘提交/次根生效）") {
				t.Errorf("%s: %s has no value on the last bar", f, p.Title)
			}
		}
		if oneSide && shown != 1 {
			t.Errorf("%s: %d of its trends drawn on the last bar", f, shown)
		}
		if len(s.Warnings) > 0 {
			t.Errorf("%s: warnings %v", f, s.Warnings[0])
		}
	}
}

// Running the newest bar again as it changes, and each new one as it
// comes, gives what running every bar from the start does.
func TestIncrementalRunsMatchFullOnes(t *testing.T) {
	files, _ := filepath.Glob("../indicators/*.pine")
	for _, f := range files {
		src, _ := os.ReadFile(f)
		checkIncremental(t, f, string(src))
	}
}

func checkIncremental(t *testing.T, name, src string) {
	t.Helper()
	all := testBars(260)
	env := Env{IntervalMs: 3_600_000, Period: "60", DayOf: func(t int64) int64 { return t / 86_400_000 * 86_400_000 }}
	s, err := Compile(src)
	if err != nil {
		t.Fatal(err)
	}
	var m *Machine
	for n := 200; n <= len(all); n++ {
		// The newest bar first arrives half formed, then complete.
		partial := append([]market.Bar(nil), all[:n]...)
		last := &partial[n-1]
		last.C = (last.O + last.C) / 2
		last.H, last.L = math.Max(last.O, last.C)*1.001, math.Min(last.O, last.C)*0.999
		from := 0
		if m != nil {
			from = n - 2 // the bar before was half formed: it is run again
		}
		m = s.Run(m, partial, nil, from, env)
		// A script that keys drawings off last_bar_index or the last
		// confirmed-history bar is allowed to rerun from the first bar when a
		// new bar arrives: that event changes the global tail, so the engine
		// deliberately invalidates the incremental prefix. The bar-by-bar
		// comparison against the full run below still checks the result.
		globalResize := s.globalTail || s.lastHistory || s.securityLookahead
		if from > 0 && m.lastFrom != from && !(globalResize && m.lastFrom == 0) {
			t.Fatalf("%s: n=%d partial fell back to lastFrom=%d, want %d", name, n, m.lastFrom, from)
		}
		m = s.Run(m, all[:n], nil, n-1, env)
		if m.lastFrom != n-1 {
			t.Fatalf("%s: n=%d close fell back to lastFrom=%d, want %d", name, n, m.lastFrom, n-1)
		}
	}
	full := s.Run(nil, all, nil, 0, env)
	if m.Err != nil || full.Err != nil {
		t.Fatalf("%s: %v, %v", name, m.Err, full.Err)
	}
	for j := range s.Plots {
		for i := range all {
			a, b := m.Plots[j][i], full.Plots[j][i]
			if !(a == b || math.IsNaN(a) && math.IsNaN(b)) {
				t.Fatalf("%s: %s bar %d: %v run bar by bar, %v at once", name, s.Plots[j].Title, i, a, b)
			}
		}
	}
	if s.IsStrategy {
		assertStrategyBitIdentical(t, name, m.Strategy, full.Strategy)
	}
}

// ta.highest and the other windows, called only on some bars, see the bars
// before as the source has them, not just those they were called on.
func TestWindowCalledSometimes(t *testing.T) {
	_, m := run(t, `//@version=6
indicator("x")
float hi = na
float avg = na
if bar_index == 4
    hi := ta.highest(3)
    avg := ta.sma(close, 3)
plot(hi)
plot(avg)
`, closes(5, 1, 9, 2, 3))
	checkPlot(t, m, 0, na, na, na, na, 10) // high: 6 2 10 3 4
	checkPlot(t, m, 1, na, na, na, na, 14.0/3)
}

// bar_index and time a few bars back, read in an if that did not run on
// those bars, are those bars'.
func TestBarHistoryInAnIf(t *testing.T) {
	_, m := run(t, `//@version=6
indicator("x")
float b = na
float tm = na
if bar_index == 3
    b := bar_index[2]
    tm := time[1]
plot(b)
plot(tm)
`, closes(5, 1, 9, 2))
	checkPlot(t, m, 0, na, na, na, 1)
	checkPlot(t, m, 1, na, na, na, 2*3_600_000)
}

// The ta functions whose definition is easily taken for another, against what
// TradingView's gives by hand.
func TestTaDefinitions(t *testing.T) {
	for _, c := range []struct {
		name, expr string
		bars       []market.Bar
		want       []float64
	}{
		{"the length values before the newest", "ta.percentrank(close, 3)", closes(1, 3, 2, 2, 5, 0), []float64{na, na, na, 200.0 / 3, 100, 0}},
		{"length 3 is smoothed over 1", "ta.hma(close, 3)", closes(1, 2, 6), []float64{na, na, 2*6 - (1+2*2+3*6)/6.0}},
		{"in percent", "ta.bbw(close, 2, 2)", closes(9, 11), []float64{na, 40}},
		{"the first bar has no true range", "upper", closes(10, 12, 11), []float64{na, na, 11 + 2.5}},
		{"nor in the width", "ta.kcw(close, 2, 1)", closes(10, 12, 11), []float64{na, na, 5.0 / 11}},
		{"nothing flows out", "ta.mfi(close, 2)", closes(1, 2, 3, 3), []float64{na, 100 - 100/(1+50.0/10), 100, 100}},
		{"a touch is no cross", "ta.cross(close, 2) ? 1 : 0", closes(1, 3, 2, 3, 2, 2, 1), []float64{0, 1, 0, 0, 0, 0, 1}},
		{"each bar above the one before", "ta.rising(close, 3) ? 1 : 0", closes(1, 4, 3, 5, 6, 7), []float64{0, 0, 0, 0, 0, 1}},
		{"each bar below the one before", "ta.falling(close, 2) ? 1 : 0", closes(5, 2, 3, 1, 0), []float64{0, 0, 0, 0, 1}},
		{"na is no step", "ta.rising(close[2], 2) ? 1 : 0", closes(1, 2, 3, 4, 5), []float64{0, 0, 0, 0, 1}},
	} {
		t.Run(c.expr, func(t *testing.T) {
			_, m := run(t, "//@version=6\nindicator(\"x\")\n[basis, upper, lower] = ta.kc(close, 2, 1)\nplot("+c.expr+")\n", c.bars)
			for i, w := range c.want {
				if !near(m.Plots[0][i], w) {
					t.Fatalf("%s: %v, want %v", c.name, m.Plots[0], c.want)
				}
			}
		})
	}
	quiet := closes(1, 2, 3, 3)
	for i := range quiet {
		quiet[i].V = 0
	}
	_, m := run(t, "//@version=6\nindicator(\"x\")\nplot(ta.mfi(close, 2))\n", quiet)
	checkPlot(t, m, 0, na, na, na, na)
	checkIncremental(t, "cross", "//@version=6\nindicator(\"x\")\nplot(ta.cross(close, ta.sma(close, 5)) ? 1 : 0)\nplot(ta.percentrank(close, 20))\nplot(ta.rising(close, 2) ? 1 : 0)\n")
}

// ta.cog, mode, percentile_linear_interpolation and rci, and the ta variables
// made of a bar's prices and volume, against what they are by hand.
func TestTaOfTheReference(t *testing.T) {
	_, m := run(t, `//@version=6
indicator("x")
some = close == 8 ? na : close
plot(ta.cog(close, 3))
plot(ta.mode(close, 4))
plot(ta.percentile_linear_interpolation(close, 4, 50))
plot(ta.rci(close, 3))
plot(ta.cog(some, 2))
plot(ta.mode(some, 3))
`, closes(5, 3, 8, 3, 5, 5, 4))
	cog := func(old, mid, now float64) float64 { return -(3*old + 2*mid + now) / (old + mid + now) }
	checkPlot(t, m, 0, na, na, cog(5, 3, 8), cog(3, 8, 3), cog(8, 3, 5), cog(3, 5, 5), cog(5, 5, 4))
	checkPlot(t, m, 1, na, na, na, 3, 3, 5, 5)
	checkPlot(t, m, 2, na, na, na, 4, 4, 5, 4.5)
	alike := 100 * math.Sqrt(3) / 2 // two of the three alike
	checkPlot(t, m, 3, na, na, na, 0, -50, alike, -alike)
	two := func(old, now float64) float64 { return -(2*old + now) / (old + now) }
	checkPlot(t, m, 4, na, two(5, 3), two(5, 3), two(3, 3), two(3, 5), two(5, 5), two(5, 4))
	checkPlot(t, m, 5, na, na, na, 3, 3, 5, 5)

	bars := []market.Bar{
		{T: 0, O: 10, H: 12, L: 8, C: 11, V: 100},
		{T: 3_600_000, O: 13, H: 14, L: 12, C: 13, V: 50}, // opens above the close before
		{T: 7_200_000, O: 13, H: 13, L: 9, C: 10, V: 200},
		{T: 10_800_000, O: 10, H: 10, L: 10, C: 10, V: 0},
	}
	_, m = run(t, "//@version=6\nindicator(\"x\")\nplot(ta.iii)\nplot(ta.wvad)\nplot(ta.pvt)\nplot(ta.wad)\n", bars)
	checkPlot(t, m, 0, 50, 0, -100, na)
	checkPlot(t, m, 1, 25, 0, -150, na)
	checkPlot(t, m, 2, 0, 2.0/11*50, 2.0/11*50-3.0/13*200, 2.0/11*50-3.0/13*200)
	checkPlot(t, m, 3, 0, 13-11, 2+10-13, -1)
	checkIncremental(t, "reference", "//@version=6\nindicator(\"x\")\nsome = close > open ? close : na\nplot(ta.cog(some, 10))\nplot(ta.mode(math.round(some), 9))\nplot(ta.percentile_linear_interpolation(close, 20, 30))\nplot(ta.rci(close, 9))\nplot(ta.pvt)\nplot(ta.wad)\n")
}
