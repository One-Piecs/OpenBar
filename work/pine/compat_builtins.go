package pine

import (
	"math"
	"strings"
)

// TradingView's str.startswith, str.endswith, str.substring, str.replace_all
// and str.repeat, and time's and time_close's bars_back, which OpenBar's
// own scripts never called. They are registered here, apart from
// builtinFuncs's own table, so that table stays as upstream has it.

func init() {
	builtinFuncs["str.startswith"] = strPairFunc(func(s, p string) bool { return strings.HasPrefix(s, p) })
	builtinFuncs["str.endswith"] = strPairFunc(func(s, p string) bool { return strings.HasSuffix(s, p) })
	builtinFuncs["str.replace_all"] = &bfn{params: []string{"source", "target", "replacement"}, pure: true, compile: func(c *compiler, a []cx, x *callX) (cx, error) {
		if !allStrings(a) {
			return cx{}, errAt(x.t, "str.replace_all 要三段文字")
		}
		return cx{k: kStr, simple: true, s: func(m *Machine) string {
			return strings.ReplaceAll(a[0].s(m), a[1].s(m), a[2].s(m))
		}}, nil
	}}
	builtinFuncs["str.substring"] = &bfn{params: []string{"source", "begin_pos", "end_pos"}, pure: true, compile: func(c *compiler, a []cx, x *callX) (cx, error) {
		if !given(a[0]) || a[0].k != kStr || !given(a[1]) {
			return cx{}, errAt(x.t, "str.substring 要一段文字和开始位置")
		}
		return cx{k: kStr, simple: true, s: func(m *Machine) string {
			r := []rune(a[0].s(m))
			from, to := int(a[1].f(m)), len(r)
			if given(a[2]) {
				if to = int(a[2].f(m)); to < 0 {
					to += len(r)
				}
			}
			if from < 0 {
				from += len(r)
			}
			from, to = max(from, 0), min(to, len(r))
			if from >= to {
				return ""
			}
			return string(r[from:to])
		}}, nil
	}}
	builtinFuncs["str.repeat"] = &bfn{params: []string{"str", "repeat"}, pure: true, compile: func(c *compiler, a []cx, x *callX) (cx, error) {
		if !given(a[0]) || a[0].k != kStr || !given(a[1]) {
			return cx{}, errAt(x.t, "str.repeat 要一段文字和次数")
		}
		return cx{k: kStr, simple: true, s: func(m *Machine) string {
			n := max(int(a[1].f(m)), 0)
			if n > 1_000_000 {
				n = 1_000_000
			}
			return strings.Repeat(a[0].s(m), n)
		}}, nil
	}}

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
				start := m.periodOfIn(tf, m.bars[j].T, loc)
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

// allStrings is whether every argument of a is a string.
func allStrings(a []cx) bool {
	for _, v := range a {
		if !given(v) || v.k != kStr {
			return false
		}
	}
	return true
}

// strPairFunc is str.startswith or str.endswith of test on two strings.
func strPairFunc(test func(s, p string) bool) *bfn {
	return &bfn{params: []string{"source", "str"}, pure: true, compile: func(c *compiler, a []cx, x *callX) (cx, error) {
		if !allStrings(a) {
			return cx{}, errAt(x.t, "这个 str 函数要两段文字")
		}
		return numX(func(m *Machine) float64 { return boolF(test(a[0].s(m), a[1].s(m))) }), nil
	}}
}
