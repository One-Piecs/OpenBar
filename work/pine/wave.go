package pine

import (
	"math"
	"slices"
	"strings"
	"time"

	"candle/wave"
)

type waveRun struct {
	seq    uint64
	states []wave.BarWaveState
	mode   string
	valid  bool
}

func initWaveBuiltins() {
	builtinFuncs["wave.mode"] = &bfn{compile: func(c *compiler, _ []cx, _ *callX) (cx, error) {
		c.s.UsesWave = true
		return cx{k: kStr, s: func(m *Machine) string { return waveAnalysisMode(m) }}, nil
	}}
	boolState := func(fn func(wave.BarWaveState) bool) *bfn {
		return &bfn{compile: func(c *compiler, _ []cx, _ *callX) (cx, error) {
			c.s.UsesWave = true
			out := numX(func(m *Machine) float64 {
				st, ok := waveStateAt(m, 0)
				return boolF(ok && fn(st))
			})
			out.lit = "bool"
			out.hist = func(m *Machine, k int) float64 {
				if k > m.i {
					return nan
				}
				st, ok := waveStateAt(m, k)
				return boolF(ok && fn(st))
			}
			return out, nil
		}}
	}

	numState := func(fn func(wave.BarWaveState) float64) *bfn {
		return &bfn{compile: func(c *compiler, _ []cx, _ *callX) (cx, error) {
			c.s.UsesWave = true
			out := numX(func(m *Machine) float64 {
				st, ok := waveStateAt(m, 0)
				if !ok {
					return nan
				}
				return fn(st)
			})
			out.hist = func(m *Machine, k int) float64 {
				st, ok := waveStateAt(m, k)
				if !ok {
					return nan
				}
				return fn(st)
			}
			return out, nil
		}}
	}

	builtinFuncs["wave.ready"] = boolState(func(st wave.BarWaveState) bool {
		return st.Ready
	})

	builtinFuncs["wave.confirmed"] = boolState(func(st wave.BarWaveState) bool {
		return st.Ready && st.Confirmed
	})

	builtinFuncs["wave.direction"] = numState(func(st wave.BarWaveState) float64 {
		if !st.Ready || st.Direction == 0 {
			return nan
		}
		return float64(st.Direction)
	})

	builtinFuncs["wave.parent_direction"] = numState(func(st wave.BarWaveState) float64 {
		if !st.HasParentDir || st.ParentDirection == 0 {
			return nan
		}
		return float64(st.ParentDirection)
	})

	builtinFuncs["wave.invalidation"] = numState(func(st wave.BarWaveState) float64 {
		if !st.Ready || !st.HasInvalidation {
			return nan
		}
		return st.Invalidation
	})

	builtinFuncs["wave.phase"] = &bfn{compile: func(c *compiler, _ []cx, _ *callX) (cx, error) {
		c.s.UsesWave = true
		return cx{k: kStr, s: func(m *Machine) string {
			st, ok := waveStateAt(m, 0)
			if !ok || !st.Ready {
				return ""
			}
			return st.Phase
		}}, nil
	}}

	builtinFuncs["wave.target"] = &bfn{params: []string{"n"}, compile: func(c *compiler, a []cx, x *callX) (cx, error) {
		c.s.UsesWave = true
		if given(a[0]) && a[0].k != kFloat {
			return cx{}, errAt(a[0].tok, "%s 的参数 %s 要是数值", x.fn, "n")
		}
		arg := or(a[0], 1)
		out := numX(func(m *Machine) float64 {
			st, ok := waveStateAt(m, 0)
			if !ok || !st.Ready {
				return nan
			}
			return waveTargetValue(st, length(arg.f(m)))
		})
		if arg.konst {
			idx := length(arg.kv)
			out.hist = func(m *Machine, k int) float64 {
				st, ok := waveStateAt(m, k)
				if !ok || !st.Ready {
					return nan
				}
				return waveTargetValue(st, idx)
			}
		}
		return out, nil
	}}

	builtinFuncs["wave.fib"] = &bfn{params: []string{"ratio"}, compile: func(c *compiler, a []cx, x *callX) (cx, error) {
		c.s.UsesWave = true
		if err := need(x, a, []string{"ratio"}, "ratio"); err != nil {
			return cx{}, err
		}
		arg := a[0]
		out := numX(func(m *Machine) float64 {
			st, ok := waveStateAt(m, 0)
			if !ok {
				return nan
			}
			return waveFibValue(st, arg.f(m))
		})
		if arg.konst {
			r := arg.kv
			out.hist = func(m *Machine, k int) float64 {
				st, ok := waveStateAt(m, k)
				if !ok {
					return nan
				}
				return waveFibValue(st, r)
			}
		}
		return out, nil
	}}
}

func waveTargetValue(st wave.BarWaveState, n int) float64 {
	switch n {
	case 1:
		if st.HasTarget1 {
			return st.Target1
		}
	case 2:
		if st.HasTarget2 {
			return st.Target2
		}
	case 3:
		if st.HasTarget3 {
			return st.Target3
		}
	}
	return nan
}

func waveFibValue(st wave.BarWaveState, ratio float64) float64 {
	if !st.HasFib || math.IsNaN(ratio) || math.IsInf(ratio, 0) || ratio < 0 {
		return nan
	}
	switch {
	case math.Abs(ratio-0.236) < 1e-4:
		return st.Fib236
	case math.Abs(ratio-0.382) < 1e-4:
		return st.Fib382
	case math.Abs(ratio-0.500) < 1e-4:
		return st.Fib500
	case math.Abs(ratio-0.618) < 1e-4:
		return st.Fib618
	case math.Abs(ratio-0.786) < 1e-4:
		return st.Fib786
	case math.Abs(ratio-1.272) < 1e-4:
		return st.Fib1272
	case math.Abs(ratio-1.618) < 1e-4:
		return st.Fib1618
	}
	delta := st.FibEnd - st.FibStart
	if delta == 0 {
		return nan
	}
	var price float64
	if st.EffectiveScale == wave.ScaleLog && st.FibStart > 0 && st.FibEnd > 0 {
		logStart := math.Log(st.FibStart)
		logEnd := math.Log(st.FibEnd)
		logDelta := logEnd - logStart
		if ratio < 1 {
			price = math.Exp(logEnd - logDelta*ratio)
		} else {
			price = math.Exp(logStart + logDelta*ratio)
		}
	} else {
		if ratio < 1 {
			price = st.FibEnd - delta*ratio
		} else {
			price = st.FibStart + delta*ratio
		}
	}
	if price <= 0 || math.IsNaN(price) || math.IsInf(price, 0) {
		return nan
	}
	return price
}

func waveStateAt(m *Machine, back int) (wave.BarWaveState, bool) {
	if back < 0 || back > m.i || m.i >= len(m.bars) {
		return wave.BarWaveState{}, false
	}
	wr := ensureWaveRun(m)
	if wr == nil || !wr.valid {
		return wave.BarWaveState{}, false
	}
	idx := m.i - back
	if idx < 0 || idx >= len(wr.states) {
		return wave.BarWaveState{}, false
	}
	return wr.states[idx], true
}

func ensureWaveRun(m *Machine) *waveRun {
	if m.wave != nil && m.wave.seq == m.waveRunSeq {
		return m.wave
	}
	if strings.TrimSpace(m.env.WaveMode) == "full" {
		valid := len(m.env.WaveStates) == len(m.bars) && len(m.env.WaveStateTimes) == len(m.bars)
		if valid {
			for i, b := range m.bars {
				if m.env.WaveStateTimes[i] != b.T {
					valid = false
					break
				}
			}
		}
		m.wave = &waveRun{seq: m.waveRunSeq, states: slices.Clone(m.env.WaveStates), mode: "full", valid: valid}
		return m.wave
	}
	if mode := strings.TrimSpace(m.env.WaveMode); mode != "" && mode != "local" {
		m.wave = &waveRun{seq: m.waveRunSeq, mode: "unavailable"}
		return m.wave
	}
	cfg := wave.DefaultConfig()
	if m.env.WaveConfig != nil {
		cfg = *m.env.WaveConfig
	}
	cfg = cfg.Validate()

	degree, spanMs := pineWaveDegree(m.env.Period, m.env.IntervalMs)
	calendarName := strings.TrimSpace(m.env.Calendar)
	if calendarName == "" {
		calendarName = wave.CalendarForSymbol(m.env.Ticker)
	}
	session := strings.TrimSpace(m.env.Session)
	intervalKey := strings.TrimSpace(m.env.WaveInterval)
	if intervalKey == "" {
		intervalKey = pineWaveInterval(m.env.Period, degree)
	}
	cal := wave.LookupCalendar(calendarName)
	strictCal := m.env.WaveInterval != "" || m.env.Calendar != "" || (calendarName != "" && !cal.Supports24H)
	rawBars := make([]wave.RawBar, len(m.bars))
	for i, b := range m.bars {
		closeMs := b.T + spanMs
		if resolved, _, ok := wave.ResolveBarCloseTimeForSession(calendarName, session, intervalKey, time.UnixMilli(b.T)); ok {
			closeMs = resolved.UnixMilli()
		} else if strictCal {
			closeMs = 0
		}
		open, high, low, close := b.O, b.H, b.L, b.C
		if closeMs == 0 && strictCal {
			open, high, low, close = math.NaN(), math.NaN(), math.NaN(), math.NaN()
		}
		rawBars[i] = wave.RawBar{
			Time:      b.T,
			CloseTime: closeMs,
			Open:      open,
			High:      high,
			Low:       low,
			Close:     close,
			Volume:    b.V,
		}
	}

	loc := m.env.Loc
	if loc == nil {
		loc = time.UTC
	}
	parentBars := buildCausalPineParentBars(m, rawBars, degree, loc, cal.Supports24H, strictCal)

	states := wave.EvaluateSeries(rawBars, parentBars, cfg, degree, m.env.Ticker, "", m.env.LastClosed)
	m.wave = &waveRun{seq: m.waveRunSeq, states: states, mode: "local", valid: true}
	return m.wave
}

func waveAnalysisMode(m *Machine) string {
	wr := ensureWaveRun(m)
	if wr == nil || !wr.valid {
		return "unavailable"
	}
	return wr.mode
}

func pineWaveInterval(period string, degree wave.Degree) string {
	switch strings.TrimSpace(period) {
	case "1", "1m":
		return "1m"
	case "5", "5m":
		return "5m"
	case "15", "15m":
		return "15m"
	case "30", "30m":
		return "30m"
	case "60", "1H", "1h":
		return "1h"
	case "240", "4H", "4h":
		return "4h"
	case "D", "1D", "1d":
		return "1d"
	case "W", "1W", "1w":
		return "1w"
	case "M", "1M":
		return "1M"
	case "3M":
		return "3M"
	default:
		return string(degree)
	}
}

func pineWaveDegree(period string, intervalMs int64) (wave.Degree, int64) {
	switch strings.TrimSpace(period) {
	case "3M", "3mth":
		return wave.Degree3M, 90 * 86_400_000
	case "1M", "M":
		return wave.Degree1M, 30 * 86_400_000
	case "1W", "W", "1w":
		return wave.Degree1W, 7 * 86_400_000
	case "1D", "D", "1d":
		return wave.Degree1D, 86_400_000
	case "240", "4H", "4h":
		return wave.Degree4H, 4 * 3_600_000
	case "60", "1H", "1h":
		return wave.Degree1H, 3_600_000
	case "30", "30m", "30M":
		return wave.Degree30m, 30 * 60_000
	case "15", "15m", "15M":
		return wave.Degree15m, 15 * 60_000
	case "5", "5m", "5M":
		return wave.Degree5m, 5 * 60_000
	case "1", "1m":
		return wave.Degree1m, 60_000
	}
	span := intervalMs
	if span <= 0 {
		span = 86_400_000
	}
	switch {
	case intervalMs >= 85*86_400_000:
		return wave.Degree3M, span
	case intervalMs >= 28*86_400_000:
		return wave.Degree1M, span
	case intervalMs >= 6*86_400_000:
		return wave.Degree1W, span
	case intervalMs >= 20*3_600_000:
		return wave.Degree1D, span
	case intervalMs >= 3*3_600_000:
		return wave.Degree4H, span
	case intervalMs >= 50*60_000:
		return wave.Degree1H, span
	case intervalMs >= 25*60_000:
		return wave.Degree30m, span
	case intervalMs >= 12*60_000:
		return wave.Degree15m, span
	case intervalMs >= 4*60_000:
		return wave.Degree5m, span
	case intervalMs > 0:
		return wave.Degree1m, span
	default:
		return wave.Degree1D, span
	}
}

func pineParentTF(deg wave.Degree) string {
	switch deg {
	case wave.Degree1m, wave.Degree5m, wave.Degree15m, wave.Degree30m:
		return "60"
	case wave.Degree1H:
		return "240"
	case wave.Degree4H:
		return "D"
	case wave.Degree1D:
		return "W"
	case wave.Degree1W:
		return "M"
	case wave.Degree1M:
		return "3M"
	default:
		return ""
	}
}

func pineParentCloseTime(tf string, bucketStart, sampleOpen int64, m *Machine, loc *time.Location, cal24, strictCal bool) int64 {
	calName := strings.TrimSpace(m.env.Calendar)
	if calName == "" {
		calName = wave.CalendarForSymbol(m.env.Ticker)
	}
	session := strings.TrimSpace(m.env.Session)
	interval := tf
	switch tf {
	case "D":
		interval = "1d"
	case "W":
		interval = "1w"
	case "M":
		interval = "1M"
	case "3M":
		interval = "3M"
	case "60":
		interval = "1h"
	case "240":
		interval = "4h"
	}
	// For calendar daily/weekly/monthly/quarterly periods, resolve using sampleOpen so
	// local-midnight UTC+8 bucket stamps never shift back a day or month.
	if tf == "D" || tf == "W" || tf == "M" || tf == "3M" {
		if closeAt, _, ok := wave.ResolveBarCloseTimeForSession(calName, session, interval, time.UnixMilli(sampleOpen)); ok {
			return closeAt.UnixMilli()
		}
	} else {
		if closeAt, _, ok := wave.ResolveBarCloseTimeForSession(calName, session, interval, time.UnixMilli(bucketStart)); ok {
			return closeAt.UnixMilli()
		}
		// UTC-aligned intraday period buckets (e.g. 08:00/09:00 EDT) may open earlier than
		// the exchange RTH open (09:30 EDT) while sampleOpen sits inside the session.
		cal := wave.LookupCalendar(calName)
		if !cal.Supports24H && cal.Name != "UNSUPPORTED" {
			sampleT := time.UnixMilli(sampleOpen).UTC()
			if w, ok := cal.SessionWindowFor(sampleT.In(cal.Loc)); ok && !sampleT.Before(w.Open) && sampleT.Before(w.Close) {
				slots := wave.SessionSlots(w)
				for idx, slot := range slots {
					endMs := slot.End().UnixMilli()
					startMs := slot.Start().UnixMilli()
					if sampleOpen >= startMs && sampleOpen < endMs {
						if tf == "240" {
							grpEnd := min((idx/4)*4+3, len(slots)-1)
							return slots[grpEnd].End().UnixMilli()
						}
						return endMs
					}
				}
			}
		}
	}
	if strictCal {
		return 0
	}
	switch tf {
	case "60":
		return bucketStart + 3_600_000
	case "240":
		return bucketStart + 4*3_600_000
	case "D":
		return m.dayOf(sampleOpen) + 86_400_000
	case "W":
		days := 5
		if cal24 {
			days = 7
		}
		return time.UnixMilli(bucketStart).In(loc).AddDate(0, 0, days).UnixMilli()
	case "M":
		return time.UnixMilli(bucketStart).In(loc).AddDate(0, 1, 0).UnixMilli()
	case "3M":
		return time.UnixMilli(bucketStart).In(loc).AddDate(0, 3, 0).UnixMilli()
	default:
		return sampleOpen + 86_400_000
	}
}

func buildCausalPineParentBars(m *Machine, bars []wave.RawBar, deg wave.Degree, loc *time.Location, cal24, strictCal bool) []wave.RawBar {
	tf := pineParentTF(deg)
	if tf == "" || len(bars) == 0 {
		return nil
	}
	var out []wave.RawBar
	var prevKey int64
	invalidPeriods := make(map[int64]bool)
	for _, rb := range bars {
		if math.IsNaN(rb.Open) || math.IsNaN(rb.High) || math.IsNaN(rb.Low) || math.IsNaN(rb.Close) ||
			math.IsInf(rb.Open, 0) || math.IsInf(rb.High, 0) || math.IsInf(rb.Low, 0) || math.IsInf(rb.Close, 0) {
			continue
		}
		key := m.periodOf(tf, rb.Time)
		if invalidPeriods[key] {
			continue
		}
		if len(out) == 0 || key != prevKey {
			closeTime := pineParentCloseTime(tf, key, rb.Time, m, loc, cal24, strictCal)
			if closeTime == 0 {
				invalidPeriods[key] = true
				continue
			}
			prevKey = key
			out = append(out, wave.RawBar{
				Time:      key,
				CloseTime: closeTime,
				Open:      rb.Open,
				High:      rb.High,
				Low:       rb.Low,
				Close:     rb.Close,
				Volume:    rb.Volume,
			})
			continue
		}
		last := &out[len(out)-1]
		if rb.High > last.High {
			last.High = rb.High
		}
		if rb.Low < last.Low {
			last.Low = rb.Low
		}
		last.Close = rb.Close
		last.Volume += rb.Volume
	}
	return out
}
