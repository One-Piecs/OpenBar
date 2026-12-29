package pine

import "math"

// Register the Fork’s additional time and chart built-ins alongside upstream.
func init() {
	// time(timeframe, bars_back) and time_close(timeframe, bars_back): the
	// open or close of the bar bars_back bars away on timeframe, counted on
	// the chart's bars, na when that bar is not loaded (a negative count on
	// the newest bars). Without bars_back it is time's own three parameters,
	// its timezone read as TradingView does: a zone's name, or UTC+8, GMT-5.
	for _, ct := range []bool{false, true} {
		own := compileTimeFn(ct)
		builtinFuncs[map[bool]string{false: "time", true: "time_close"}[ct]] = &bfn{params: []string{"timeframe", "session", "timezone", "bars_back"}, compile: func(c *compiler, a []cx, x *callX) (cx, error) {
			if !given(a[3]) || a[3].k == kMissing {
				if a[1].k != kMissing && a[1].k != kStr { // time("D", -1): the count in session's place
					a[3] = a[1]
				} else {
					return own(c, a[:3], x)
				}
			}
			back := a[3]
			if back.k != kFloat || !given(a[0]) || a[0].k != kStr {
				return cx{}, errAt(x.t, "time 的 bars_back 要是数字，周期要是文字，如 \"D\"")
			}
			tfFn := a[0].s
			var tzFn func(*Machine) string
			if given(a[2]) && a[2].k == kStr {
				tzFn = a[2].s
			}
			return numX(func(m *Machine) float64 {
				k := back.f(m)
				if math.IsNaN(k) {
					return nan
				}
				// bars_back counts toward the past: positive reads earlier
				// bars, negative reads bars still to come.
				j := m.i - int(k)
				if j < 0 || j >= len(m.bars) {
					return nan
				}
				// bars_back offsets the chart bar first (positive into the
				// past, negative into the future); the result is then the
				// open/close of the timeframe bucket that bar lands in.
				tf := tfFn(m)
				if tf == "" {
					tf = m.env.Period
				}
				loc := m.env.Loc
				if tzFn != nil {
					if z, ok := formatTimeLocation(tzFn(m)); ok {
						loc = z
					}
				}
				start := m.periodOfIn(tf, m.bars[j].T, loc, tzFn != nil)
				if ct {
					return float64(start + tfMillis(tf, m.env))
				}
				return float64(start)
			}), nil
		}}
	}
	builtinVars["chart.is_standard"] = func(*compiler) cx {
		return numX(func(m *Machine) float64 { return boolF(!m.env.ChartTransformed) })
	}
}
