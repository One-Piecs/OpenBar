package wave

import (
	"math"
	"sort"
	"time"
)

// FullSeriesInput configures causal multi-timeframe BarWaveState computation aligned to ChartBars.
type FullSeriesInput struct {
	Symbol          string
	Market          string
	AssetType       string
	Calendar        string
	Session         string
	Adjustment      string
	DataSource      string
	CalendarVersion string
	Degree          Degree
	Daily           []RawBar
	Hourly          []RawBar
	ChartBars       []RawBar
	ObservedAt      time.Time
	ExtendedHourly  bool
	LastClosed      bool
}

// ProjectBarWaveState projects an AnalysisResult for target degree onto a causal BarWaveState.
// Invalidated and conflicted states never emit active Target1..3 projections.
func ProjectBarWaveState(res AnalysisResult, degree Degree, barClose float64, pivotConfirmed bool) BarWaveState {
	scale := res.ScaleUsed
	if scale == "" {
		scale = ScaleLinear
	}
	ver := res.ScaleModeVersion
	if ver == "" {
		ver = AlgorithmVersion
	}
	st := BarWaveState{
		PivotConfirmed:    pivotConfirmed,
		Status:            "insufficient",
		EffectiveScale:    scale,
		ScaleTransition:   res.ScaleTransitionFrom != "" && res.ScaleTransitionAt > 0,
		ScaleTransitionAt: res.ScaleTransitionAt,
		ScaleModeVersion:  ver,
	}

	row := res.Levels[degree]
	if row == nil && degree == "" && res.HighestLevel != "" {
		row = res.Levels[res.HighestLevel]
	}
	if row == nil {
		return st
	}
	if row.Status != "" {
		st.Status = row.Status
	}

	if row.Parent != nil && row.Parent.Direction != 0 {
		parentRow := res.Levels[row.Parent.Level]
		if parentRow == nil || (parentRow.Status != "invalidated" && parentRow.Status != "conflict") {
			st.ParentDirection = row.Parent.Direction
			st.HasParentDir = true
		}
	}

	if row.Fibonacci != nil && row.Fibonacci.Start.Price > 0 && row.Fibonacci.End.Price > 0 {
		projectFibonacciIntoState(&st, row.Fibonacci, scale == ScaleLog)
	}

	if row.Active == nil || row.Skipped || st.Status == "blocked" || st.Status == "complete" || st.Status == "insufficient" {
		return st
	}

	st.Ready = true
	st.Direction = row.Active.Direction
	st.Phase = row.Active.Label
	inv := row.Active.Invalidation.Price
	if inv <= 0 && row.Breach != nil {
		inv = row.Breach.Price
	}
	if inv > 0 {
		st.Invalidation = inv
		st.HasInvalidation = true
	}
	st.Confirmed = st.Status == "active"

	if st.Status != "active" && st.Status != "provisional" {
		// Suppress targets on invalidated or conflicted states to match Pine parity rules.
		return st
	}

	targets := collectProjectionTargets(row.Scenarios, row.Active.Direction, row.Active.AnchorStartPrice)
	if len(targets) > 0 {
		st.Target1, st.HasTarget1 = targets[0], true
	}
	if len(targets) > 1 {
		st.Target2, st.HasTarget2 = targets[1], true
	}
	if len(targets) > 2 {
		st.Target3, st.HasTarget3 = targets[2], true
	}
	_ = barClose
	return st
}

func projectFibonacciIntoState(st *BarWaveState, fib *FibRuler, useLog bool) {
	st.HasFib = true
	st.FibStart = fib.Start.Price
	st.FibEnd = fib.End.Price
	setRatio := func(ratio, price float64) {
		switch {
		case math.Abs(ratio-0.236) < 1e-4:
			st.Fib236 = price
		case math.Abs(ratio-0.382) < 1e-4:
			st.Fib382 = price
		case math.Abs(ratio-0.500) < 1e-4:
			st.Fib500 = price
		case math.Abs(ratio-0.618) < 1e-4:
			st.Fib618 = price
		case math.Abs(ratio-0.786) < 1e-4:
			st.Fib786 = price
		case math.Abs(ratio-1.272) < 1e-4:
			st.Fib1272 = price
		case math.Abs(ratio-1.618) < 1e-4:
			st.Fib1618 = price
		}
	}
	for _, lv := range fib.Levels {
		setRatio(lv.Ratio, lv.Price)
	}
	delta := st.FibEnd - st.FibStart
	logMode := useLog && st.FibStart > 0 && st.FibEnd > 0
	var logStart, logEnd, logDelta float64
	if logMode {
		logStart = math.Log(st.FibStart)
		logEnd = math.Log(st.FibEnd)
		logDelta = logEnd - logStart
	}
	computeStd := func(ratio float64) float64 {
		if logMode {
			if ratio < 1 {
				return math.Exp(logEnd - logDelta*ratio)
			}
			return math.Exp(logStart + logDelta*ratio)
		}
		if ratio < 1 {
			return st.FibEnd - delta*ratio
		}
		return st.FibStart + delta*ratio
	}
	if st.Fib236 == 0 {
		st.Fib236 = computeStd(0.236)
	}
	if st.Fib382 == 0 {
		st.Fib382 = computeStd(0.382)
	}
	if st.Fib500 == 0 {
		st.Fib500 = computeStd(0.500)
	}
	if st.Fib618 == 0 {
		st.Fib618 = computeStd(0.618)
	}
	if st.Fib786 == 0 {
		st.Fib786 = computeStd(0.786)
	}
	if st.Fib1272 == 0 {
		st.Fib1272 = computeStd(1.272)
	}
	if st.Fib1618 == 0 {
		st.Fib1618 = computeStd(1.618)
	}
}

func collectProjectionTargets(scenarios []Scenario, dir int, anchor float64) []float64 {
	if len(scenarios) == 0 {
		return nil
	}
	var vals []float64
	addTarget := func(v float64) {
		if v <= 0 || math.IsNaN(v) || math.IsInf(v, 0) {
			return
		}
		for _, prev := range vals {
			if math.Abs(prev-v) <= 1e-9*max(1.0, math.Abs(v)) {
				return
			}
		}
		vals = append(vals, v)
	}
	if s0 := scenarios[0]; s0.Visible && s0.Targets != nil && (s0.Route == "follow" || s0.Route == "pullback") {
		addTarget(s0.Targets[0])
		addTarget(s0.Targets[1])
	}
	if len(scenarios) > 1 {
		if s1 := scenarios[1]; s1.Visible && s1.Targets != nil && (s1.Route == "extend" || s1.Route == "deep_pullback") {
			addTarget(s1.Targets[0])
			addTarget(s1.Targets[1])
		}
	}
	df := float64(dir)
	if df == 0 {
		df = 1
	}
	sort.SliceStable(vals, func(i, j int) bool {
		return df*(vals[i]-anchor) < df*(vals[j]-anchor)
	})
	if len(vals) > 3 {
		vals = vals[:3]
	}
	return vals
}

// EvaluateFullSeries computes strictly causal per-bar wave state matching Native Analyze
// for every bar in in.ChartBars without lookahead. Returns errors fail-closed.
func EvaluateFullSeries(in FullSeriesInput, cfg Config) ([]BarWaveState, error) {
	cfg = cfg.Validate()
	calName := in.Calendar
	if calName == "" {
		calName = CalendarForSymbol(in.Symbol)
	}
	cal := LookupCalendar(calName)
	if cal.Name == "UNSUPPORTED" {
		return nil, ErrUnsupportedCalendar
	}
	if len(in.ChartBars) == 0 {
		return []BarWaveState{}, nil
	}
	if len(in.Daily) == 0 {
		return nil, ErrNoDailyBars
	}

	degree := in.Degree
	if degree == "" {
		if len(in.Hourly) > 0 {
			degree = Degree1H
		} else {
			degree = Degree1D
		}
	}
	intervalKey := degreeToIntervalKey(degree)
	isExt := in.ExtendedHourly || cal.Supports24H

	// Determine the maximum causal horizon needed across all ChartBars.
	cutoffs := make([]time.Time, len(in.ChartBars))
	validClose := make([]bool, len(in.ChartBars))
	var maxCutoff time.Time
	for i, rb := range in.ChartBars {
		ctMs := rb.CloseTime
		if ctMs <= rb.Time {
			if closeAt, _, ok := ResolveBarCloseTimeForSession(cal.Name, in.Session, intervalKey, time.UnixMilli(rb.Time)); ok {
				ctMs = closeAt.UnixMilli()
			} else if cal.Supports24H {
				ctMs = rb.Time + fallbackSpanMs(degree)
			} else {
				ctMs = 0
			}
		}
		isFormingLast := !in.LastClosed && i == len(in.ChartBars)-1
		if isFormingLast {
			t := time.UnixMilli(rb.Time).UTC()
			if rb.Time > 0 && (ctMs > 0 || cal.Supports24H) {
				cutoffs[i] = t
				validClose[i] = true
			}
		} else if ctMs > 0 {
			cutoffs[i] = time.UnixMilli(ctMs).UTC()
			validClose[i] = true
		}
		if validClose[i] && (maxCutoff.IsZero() || cutoffs[i].After(maxCutoff)) {
			maxCutoff = cutoffs[i]
		}
	}
	if maxCutoff.IsZero() {
		return nil, ErrCalendarOutOfCoverage
	}
	obsMax := in.ObservedAt.UTC()
	if obsMax.IsZero() || obsMax.Before(maxCutoff) {
		obsMax = maxCutoff
	}

	baseMB, err := NewMarketBars(in.Daily, in.Hourly, obsMax, maxCutoff, MarketOpts{
		CalendarName:   cal.Name,
		Extended:       isExt,
		HourlyObserved: obsMax,
		StrictCalendar: !cal.Supports24H,
	})
	if err != nil {
		return nil, err
	}

	anIn := AnalysisInput{
		Symbol:          in.Symbol,
		Market:          in.Market,
		AssetType:       in.AssetType,
		Calendar:        cal.Name,
		Session:         in.Session,
		Adjustment:      in.Adjustment,
		DataSource:      in.DataSource,
		CalendarVersion: in.CalendarVersion,
		Daily:           in.Daily,
		Hourly:          in.Hourly,
		ExtendedHourly:  isExt,
	}

	// Pre-extract daily close timestamps and hourly close timestamps to build prefix slices in O(1)/step.
	dailyCloses := make([]time.Time, len(baseMB.Daily))
	for i, dr := range baseMB.Daily {
		if w, ok := baseMB.SessionByDate[dr.date]; ok {
			dailyCloses[i] = w.Close
		}
	}
	fullHourly := baseMB.Frames[Degree1H]
	hourlyCloses := make([]time.Time, len(fullHourly))
	for i, hb := range fullHourly {
		hourlyCloses[i] = time.UnixMilli(hb.CloseTime).UTC()
	}

	// Maintain incremental pivot detectors & scale tracking to avoid re-solving unchanged quiet bars.
	var (
		prevRes          *AnalysisResult
		prevLiveCounts   map[Degree]*Count
		prevScaleUsed    ScaleMode = ScaleLinear
		prevPivotCount   int
		prevLastPivotKey string
	)

	// Track lightweight incremental pivot confirmation on target and higher degrees.
	detLinear := newIncrementalDegreeTracker(cfg, degree, false)
	detLog := newIncrementalDegreeTracker(cfg, degree, true)
	var higherOrder []Degree
	for _, d := range DailyDegrees {
		if d == degree {
			break
		}
		higherOrder = append(higherOrder, d)
	}
	if degree.IsHourly() && degree != Degree4H {
		higherOrder = append(higherOrder, Degree4H)
	}
	higherTrackLin := make(map[Degree]*incrementalDegreeTracker, len(higherOrder))
	higherTrackLog := make(map[Degree]*incrementalDegreeTracker, len(higherOrder))
	for _, hd := range higherOrder {
		higherTrackLin[hd] = newIncrementalDegreeTracker(cfg, hd, false)
		higherTrackLog[hd] = newIncrementalDegreeTracker(cfg, hd, true)
	}

	out := make([]BarWaveState, len(in.ChartBars))
	var scaleSpan autoScaleSpan
	lastDailyClosedCount := 0
	for i, rb := range in.ChartBars {
		if !validClose[i] || !validSeriesBar(rb, cfg.ScaleMode == ScaleLog) {
			out[i] = BarWaveState{
				Status:           "invalid_input",
				EffectiveScale:   prevScaleUsed,
				ScaleModeVersion: AlgorithmVersion,
			}
			continue
		}
		cutoff := cutoffs[i]
		isForming := !in.LastClosed && i == len(in.ChartBars)-1

		// Build lightweight causal prefix MarketBars using obsMax so AsOf < ObservedAt triggers
		// exact historical filtering identical to Analyze(ObservedAt: obsMax, AsOf: cutoff).
		mbPrefix, dailyClosedCount, hasDaily := buildPrefixMarketBars(baseMB, dailyCloses, fullHourly, hourlyCloses, obsMax, cutoff, degree, isForming)
		if !hasDaily {
			out[i] = BarWaveState{
				Status:           "insufficient",
				EffectiveScale:   prevScaleUsed,
				ScaleModeVersion: AlgorithmVersion,
			}
			continue
		}

		// Determine if Auto scale transitioned on any newly closed daily bars.
		scaleChanged := false
		if cfg.ScaleMode == ScaleAuto {
			for k := lastDailyClosedCount; k < dailyClosedCount; k++ {
				scaleSpan.add(baseMB.Daily[k].bar)
			}
			lastDailyClosedCount = dailyClosedCount
			wantLog := !scaleSpan.hasNonPositive && scaleSpan.ratio() >= AutoLogPriceRatio
			wantScale := ScaleLinear
			if wantLog {
				wantScale = ScaleLog
			}
			if prevRes != nil && wantScale != prevScaleUsed {
				scaleChanged = true
			}
		}

		targetBars := mbPrefix.Frames[degree]
		needLog := prevScaleUsed == ScaleLog
		if cfg.ScaleMode == ScaleLog {
			needLog = true
		} else if cfg.ScaleMode == ScaleLinear {
			needLog = false
		}

		// Step linear & log trackers so ScaleAuto transitions remain instantaneously accurate.
		pConfLin, cntChgLin := detLinear.advance(targetBars)
		pConfLog, cntChgLog := detLog.advance(targetBars)
		higherChgLin := false
		higherChgLog := false
		for _, hd := range higherOrder {
			hb := mbPrefix.Frames[hd]
			if _, chg := higherTrackLin[hd].advance(hb); chg {
				higherChgLin = true
			}
			if _, chg := higherTrackLog[hd].advance(hb); chg {
				higherChgLog = true
			}
		}
		pivotConfirmedNow := pConfLin
		cntChanged := cntChgLin || higherChgLin
		if needLog {
			pivotConfirmedNow = pConfLog
			cntChanged = cntChgLog || higherChgLog
		}

		// Check if any boundary is newly breached or higher degree transitioned on current bar.
		breachedNow := false
		parentObservedExtMoved := false
		newPeriodOpened := false
		if prevRes != nil {
			prevRow := prevRes.Levels[degree]
			if prevRow == nil {
				cntChanged = true
			} else {
				if prevRow.Status == "insufficient" || prevRow.Status == "blocked" || prevRow.Status == "complete" || prevRow.Skipped {
					cntChanged = true
				}
				if len(prevRow.Bars) != len(targetBars) && len(prevRow.Bars) < ExperimentalIntradayMinBars+25 {
					cntChanged = true
				}
				if len(targetBars) > 0 && len(prevRow.Bars) > 0 && targetBars[len(targetBars)-1].IsForming != prevRow.Bars[len(prevRow.Bars)-1].IsForming {
					cntChanged = true
				}
				if !breachedNow && (prevRow.Status == "active" || prevRow.Status == "provisional") {
					for _, bnd := range prevRow.Constraints {
						if bnd.Breached(rb.Low, rb.High) {
							breachedNow = true
							break
						}
					}
				}
				if prevRow.Fibonacci != nil && prevRow.Fibonacci.Source == "observed_parent" && prevRow.Active != nil {
					if (prevRow.Active.Direction > 0 && rb.High > prevRow.Fibonacci.End.Price) ||
						(prevRow.Active.Direction <= 0 && rb.Low < prevRow.Fibonacci.End.Price) {
						parentObservedExtMoved = true
					}
				}
				if !prevScaleUsed.IsLog() && cfg.ScaleMode == ScaleAuto && !scaleSpan.hasNonPositive && scaleSpan.ratio() >= AutoLogPriceRatio {
					scaleChanged = true
				}
			}
			// Re-solve when any higher degree above target breaches a constraint or leaves waiting/incomplete state.
			for _, hl := range higherOrder {
				curFrames := mbPrefix.Frames[hl]
				if len(curFrames) == 0 {
					continue
				}
				pr := prevRes.Levels[hl]
				if pr == nil {
					newPeriodOpened = true
					break
				}
				if pr.Skipped || pr.Status == "insufficient" || pr.Status == "blocked" || pr.Status == "complete" {
					if closedFrameCount(curFrames) != pr.ClosedBars {
						newPeriodOpened = true
						break
					}
				}
				if len(pr.Bars) != len(curFrames) && pr.Active != nil && pr.Fibonacci != nil && pr.Fibonacci.Source == "observed_parent" {
					newPeriodOpened = true
					break
				}
				for _, bnd := range pr.Constraints {
					if bnd.Breached(rb.Low, rb.High) {
						newPeriodOpened = true
						break
					}
				}
				if newPeriodOpened {
					break
				}
			}
		}

		mustSolve := prevRes == nil || scaleChanged || cntChanged || breachedNow || parentObservedExtMoved || newPeriodOpened || i == len(in.ChartBars)-1
		if mustSolve {
			res, liveCnts := analyzeFromMarketBarsWithCounts(mbPrefix, anIn, cfg, cutoff, obsMax, false)
			// Check pivot confirmation strictly against Analyze row's confirmed pivots.
			if row := res.Levels[degree]; row != nil {
				curCnt := len(row.Pivots)
				curLast := ""
				if curCnt > 0 {
					lp := row.Pivots[curCnt-1]
					curLast = lp.Time + "|" + lp.ConfirmedAt
				}
				if curCnt > prevPivotCount || (curLast != "" && curLast != prevLastPivotKey) {
					pivotConfirmedNow = !isForming && curCnt > 0 && row.Pivots[curCnt-1].ConfirmedTime == cutoff.UnixMilli()
				}
				prevPivotCount = curCnt
				prevLastPivotKey = curLast
			}
			prevScaleUsed = res.ScaleUsed
			prevRes = &res
			prevLiveCounts = liveCnts
			out[i] = ProjectBarWaveState(res, degree, rb.Close, pivotConfirmedNow)
			if scaleChanged {
				out[i].ScaleTransition = true
				out[i].ScaleTransitionAt = rb.Time
				out[i].ScaleRecount = true
			}
			continue
		}

		// Quiet bar: active structure, constraints, confirmed pivots, and Fib anchors are unchanged.
		// Update O(1) observed extreme & ProjectionsWithScale targets to stay exact with Analyze.
		rowCopy := *prevRes.Levels[degree]
		staticDates := [12]string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11", "12"}
		if rowCopy.Active != nil && (rowCopy.Status == "active" || rowCopy.Status == "provisional") {
			obsExt := rb.Close
			dir := rowCopy.Active.Direction
			if len(rowCopy.Scenarios) > 0 && rowCopy.Scenarios[0].ObservedExtreme > 0 {
				obsExt = rowCopy.Scenarios[0].ObservedExtreme
			} else if len(rowCopy.Bars) > 0 {
				lastB := rowCopy.Bars[len(rowCopy.Bars)-1]
				if dir > 0 {
					obsExt = lastB.High
				} else {
					obsExt = lastB.Low
				}
			}
			if dir > 0 && rb.High > obsExt {
				obsExt = rb.High
			}
			if dir <= 0 && rb.Low < obsExt {
				obsExt = rb.Low
			}
			if len(targetBars) != len(rowCopy.Bars) && len(targetBars) > 0 {
				atrMap := WilderATRWithScale(targetBars, cfg.ATRLength, prevScaleUsed == ScaleLog)
				if atrPtr := lastATRValue(targetBars, atrMap); atrPtr != nil {
					rowCopy.ATR14 = atrPtr
				}
			}
			if cnt := prevLiveCounts[degree]; cnt != nil && len(cnt.Points) > 0 {
				var targetLabel string
				if len(targetBars) > 0 {
					targetLabel = targetBars[len(targetBars)-1].Label
				}
				rowCopy.Scenarios = ProjectionsWithScale(
					targetLabel,
					rb.Close,
					staticDates[:],
					*cnt,
					rowCopy.Active,
					rowCopy.Constraints,
					rowCopy.ATR14,
					rowCopy.Parent,
					rowCopy.Breach,
					"",
					&obsExt,
					rowCopy.Pivots,
					rowCopy.Transition,
					rowCopy.Active.AvailableSince,
					prevScaleUsed == ScaleLog,
				)
			}
		}
		resShallow := *prevRes
		levelsShallow := make(map[Degree]*LevelResult, len(prevRes.Levels))
		for k, v := range prevRes.Levels {
			levelsShallow[k] = v
		}
		levelsShallow[degree] = &rowCopy
		resShallow.Levels = levelsShallow
		out[i] = ProjectBarWaveState(resShallow, degree, rb.Close, false)
	}

	return out, nil
}

func (s ScaleMode) IsLog() bool { return s == ScaleLog }

func closedFrameCount(bars []Bar) int {
	n := len(bars)
	if n > 0 && bars[n-1].IsForming {
		n--
	}
	return n
}

type incrementalDegreeTracker struct {
	factor    float64
	gap       int
	atrLen    int
	logScale  bool
	atr       ATRState
	det       *PivotDetector
	processed int
}

func newIncrementalDegreeTracker(cfg Config, deg Degree, logScale bool) *incrementalDegreeTracker {
	return &incrementalDegreeTracker{
		factor:   cfg.Factor(deg),
		gap:      cfg.MinGap,
		atrLen:   cfg.ATRLength,
		logScale: logScale,
		atr:      NewATRStateWithScale(cfg.ATRLength, logScale),
		det:      NewPivotDetectorWithScale(cfg.Factor(deg), cfg.MinGap, nil, logScale),
	}
}

func (tr *incrementalDegreeTracker) advance(bars []Bar) (pivotConfirmed bool, closedOrCountChanged bool) {
	closedCount := len(bars)
	if closedCount > 0 && bars[closedCount-1].IsForming {
		closedCount--
	}
	if closedCount < tr.processed {
		// Series reset (e.g. truncated)
		tr.atr = NewATRStateWithScale(tr.atrLen, tr.logScale)
		tr.det = NewPivotDetectorWithScale(tr.factor, tr.gap, nil, tr.logScale)
		tr.processed = 0
		closedOrCountChanged = true
	}
	for tr.processed < closedCount {
		b := bars[tr.processed]
		v, ok := tr.atr.Update(b)
		if tr.det.StepClosed(b, v, ok) {
			pivotConfirmed = true
			closedOrCountChanged = true
		}
		tr.processed++
	}
	return pivotConfirmed, closedOrCountChanged
}

func parentTrackLinAndLog(tr *incrementalDegreeTracker, bars []Bar) (bool, bool) {
	return tr.advance(bars)
}

func degreeToIntervalKey(d Degree) string {
	switch d {
	case Degree3M:
		return "3M"
	case Degree1M:
		return "1M"
	case Degree1W:
		return "1w"
	case Degree1D:
		return "1d"
	case Degree4H:
		return "4h"
	case Degree1H:
		return "1h"
	default:
		return string(d)
	}
}

func fallbackSpanMs(d Degree) int64 {
	switch d {
	case Degree4H:
		return 4 * 3_600_000
	case Degree1H:
		return 3_600_000
	case Degree30m:
		return 30 * 60_000
	case Degree15m:
		return 15 * 60_000
	case Degree5m:
		return 5 * 60_000
	case Degree1m:
		return 60_000
	default:
		return 86_400_000
	}
}

func buildPrefixMarketBars(
	base *MarketBars,
	dailyCloses []time.Time,
	fullHourly []Bar,
	hourlyCloses []time.Time,
	obsAt, asOf time.Time,
	targetDegree Degree,
	targetIsForming bool,
) (*MarketBars, int, bool) {
	asOfUTC := asOf.UTC()
	obsUTC := obsAt.UTC()
	if asOfUTC.Before(obsUTC) {
		obsUTC = asOfUTC
	}
	historical := asOfUTC.Before(obsAt.UTC())
	todayLocal := asOfUTC.In(base.Cal.Loc).Format("2006-01-02")

	// Binary search daily rows with dr.date <= todayLocal.
	dEnd := sort.Search(len(base.Daily), func(i int) bool {
		return base.Daily[i].date > todayLocal
	})
	if historical {
		for dEnd > 0 && dailyCloses[dEnd-1].After(asOfUTC) {
			dEnd--
		}
	}
	if dEnd == 0 {
		return nil, 0, false
	}

	finalClosed := ""
	closedSessIdx := sort.Search(len(base.Sessions), func(i int) bool {
		return base.Sessions[i].Close.After(obsUTC)
	})
	if closedSessIdx > 0 {
		finalClosed = base.Sessions[closedSessIdx-1].Date
	}

	mb := &MarketBars{
		Cal:                base.Cal,
		AsOf:               asOfUTC,
		Observed:           obsUTC,
		HourlyObserved:     obsUTC,
		Extended:           base.Extended,
		HasHourly:          base.HasHourly,
		Daily:              base.Daily[:dEnd],
		Sessions:           base.Sessions,
		SessionByDate:      base.SessionByDate,
		FinalClosedSession: finalClosed,
		Frames:             make(map[Degree][]Bar, 6),
		CalendarStatus:     base.CalendarStatus,
		OmittedPeriods:     make(map[string]bool),
		DataRevision:       base.DataRevision,
		StrictCalendar:     base.StrictCalendar,
		periodEnds:         base.periodEnds,
		futureSessions:     base.futureSessions,
	}

	dailyClosedCount := dEnd
	if finalClosed != "" {
		for dailyClosedCount > 0 && mb.Daily[dailyClosedCount-1].date > finalClosed {
			dailyClosedCount--
		}
	} else {
		dailyClosedCount = 0
	}

	// Build causal Daily/Weekly/Monthly/Quarterly frames using closed prefix + trailing forming bucket.
	for _, lvl := range DailyDegrees {
		full := base.Frames[lvl]
		if lvl == Degree1D && dEnd == len(base.Daily) && !targetIsForming && len(full) == dEnd {
			mb.Frames[lvl] = full
			continue
		}
		mb.Frames[lvl] = resamplePrefixFrame(mb, full, dEnd, lvl, finalClosed, obsUTC, asOfUTC)
	}

	// Build causal 1H & 4H frames if base has hourly data.
	if len(fullHourly) > 0 && base.HasHourly {
		cutoffMs := obsUTC.UnixMilli()
		hEnd := sort.Search(len(fullHourly), func(i int) bool {
			if fullHourly[i].Time >= cutoffMs {
				return true
			}
			return historical && hourlyCloses[i].After(obsUTC)
		})
		if mb.Extended {
			mb.buildExtendedHourlyPrefix(base, fullHourly, hEnd, obsUTC, historical)
		} else {
			rawSub := make([]RawBar, hEnd)
			for k := 0; k < hEnd; k++ {
				b := fullHourly[k]
				rawSub[k] = RawBar{
					Time: b.Time, CloseTime: b.CloseTime,
					Open: b.Open, High: b.High, Low: b.Low, Close: b.Close, Volume: b.Volume,
					Session: b.Session, Source: b.Source,
				}
			}
			mb.loadRegularHours(rawSub, obsAt, obsAt)
		}
	} else if base.HasHourly {
		mb.Frames[Degree1H] = nil
		mb.Frames[Degree4H] = nil
	}
	_ = targetDegree
	return mb, dailyClosedCount, true
}

func resamplePrefixFrame(mb *MarketBars, full []Bar, dEnd int, lvl Degree, finalClosed string, obs, asOf time.Time) []Bar {
	if dEnd == len(full) && lvl == Degree1D && len(full) > 0 && !full[len(full)-1].IsForming {
		return full
	}
	// Find count of strictly immutable closed bars in full whose PeriodEnd <= last visible closed session.
	lastDailyDate := mb.Daily[dEnd-1].date
	if lvl == Degree1D {
		closedPrefix := sort.Search(len(full), func(i int) bool {
			return full[i].PeriodEnd > finalClosed || full[i].PeriodEnd > lastDailyDate || full[i].IsForming
		})
		if closedPrefix == dEnd {
			return full[:closedPrefix]
		}
		out := make([]Bar, closedPrefix, dEnd)
		copy(out, full[:closedPrefix])
		for k := closedPrefix; k < dEnd; k++ {
			dr := mb.Daily[k]
			w := mb.SessionByDate[dr.date]
			lbl := dr.date
			out = append(out, Bar{
				Time: w.Open.UnixMilli(), CloseTime: w.Close.UnixMilli(),
				Label: lbl, PeriodEnd: lbl,
				Open: dr.bar.Open, High: dr.bar.High, Low: dr.bar.Low, Close: dr.bar.Close, Volume: dr.bar.Volume,
				HighOn: lbl, LowOn: lbl, HighTime: w.Open.UnixMilli(), LowTime: w.Open.UnixMilli(),
				IsForming: w.Close.After(obs), Session: dr.bar.Session, Source: dr.bar.Source,
			})
		}
		return out
	}

	// For 1W/1M/3M: closed period buckets have scheduled close <= finalClosed AND are not forming.
	ends := mb.periodEnds[lvl]
	closedEnd := sort.Search(len(full), func(i int) bool {
		if full[i].IsForming {
			return true
		}
		sched := ends[full[i].PeriodEnd]
		if sched == "" {
			sched = full[i].PeriodEnd
		}
		return finalClosed == "" || sched > finalClosed || full[i].Label > lastDailyDate || time.UnixMilli(full[i].CloseTime).UTC().After(obs)
	})
	lastCoveredDate := ""
	if closedEnd > 0 {
		lastCoveredDate = full[closedEnd-1].PeriodEnd
	}
	tailStart := sort.Search(dEnd, func(i int) bool {
		return mb.Daily[i].date > lastCoveredDate
	})
	if tailStart >= dEnd {
		return full[:closedEnd]
	}
	// Sample only tail rows matching MarketBars.Sample logic for lvl.
	tailMB := *mb
	tailMB.Daily = mb.Daily[tailStart:dEnd]
	tailSample := tailMB.Sample(lvl, "", "")
	if closedEnd == 0 {
		return tailSample
	}
	out := make([]Bar, closedEnd+len(tailSample))
	copy(out, full[:closedEnd])
	copy(out[closedEnd:], tailSample)
	return out
}

func (m *MarketBars) buildExtendedHourlyPrefix(base *MarketBars, fullHourly []Bar, hEnd int, obs time.Time, historical bool) {
	hBars := make([]Bar, hEnd)
	copy(hBars, fullHourly[:hEnd])
	hPrices := make([]PriceBar, hEnd)
	if len(base.HourPrices) >= hEnd {
		copy(hPrices, base.HourPrices[:hEnd])
	} else {
		for i, b := range hBars {
			hPrices[i] = PriceBar{Time: b.Label, TimeMs: b.CloseTime, Open: b.Open, High: b.High, Low: b.Low, Close: b.Close, Volume: b.Volume}
		}
	}
	for i := hEnd - 1; i >= 0; i-- {
		isF := time.UnixMilli(hBars[i].CloseTime).UTC().After(obs)
		if hBars[i].IsForming == isF {
			break
		}
		hBars[i].IsForming = isF
	}
	m.Frames[Degree1H] = hBars
	m.HourPrices = hPrices
	m.HourlyCoverage = base.HourlyCoverage

	// Rebuild HourGroups from closed group prefix + trailing partial group so 4H is exact without allocation storm.
	groups := base.HourGroups
	if len(groups) == 0 || hEnd == 0 {
		m.Frames[Degree4H] = nil
		return
	}
	cutoffLabel := hBars[hEnd-1].Label
	// Groups are sorted chronologically by periodEnd. Keep groups whose last bar Label <= cutoffLabel AND <= obs.
	closedGroups := sort.Search(len(groups), func(i int) bool {
		bs := groups[i].bars
		lastB := bs[len(bs)-1]
		if lastB.Label > cutoffLabel {
			return true
		}
		if len(bs) > 0 && time.UnixMilli(lastB.CloseTime).UTC().After(obs) {
			return true
		}
		return false
	})
	m.HourGroups = make([]hourGroup, 0, closedGroups+2)
	m.HourGroups = append(m.HourGroups, groups[:closedGroups]...)
	// Collect any visible hourly bars past the last closed group.
	startIdx := 0
	if closedGroups > 0 {
		lastClosedGrp := groups[closedGroups-1].bars
		lastClosedT := lastClosedGrp[len(lastClosedGrp)-1].Time
		startIdx = sort.Search(hEnd, func(i int) bool {
			return hBars[i].Time > lastClosedT
		})
	}
	if startIdx < hEnd {
		curGroups := make(map[string][]Bar, 2)
		var gKeys []string
		for _, b := range hBars[startIdx:hEnd] {
			local := time.UnixMilli(b.Time).UTC().In(m.Cal.Loc)
			wallHour := ((local.Hour() / 4) + 1) * 4
			var wallEnd time.Time
			if wallHour >= 24 {
				nextDay := time.Date(local.Year(), local.Month(), local.Day(), 12, 0, 0, 0, m.Cal.Loc).AddDate(0, 0, 1)
				wallEnd = time.Date(nextDay.Year(), nextDay.Month(), nextDay.Day(), 0, 0, 0, 0, m.Cal.Loc)
			} else {
				wallEnd = time.Date(local.Year(), local.Month(), local.Day(), wallHour, 0, 0, 0, m.Cal.Loc)
			}
			gk := UTCLabel(wallEnd.UTC())
			if _, exists := curGroups[gk]; !exists {
				gKeys = append(gKeys, gk)
			}
			curGroups[gk] = append(curGroups[gk], b)
		}
		sort.Strings(gKeys)
		for _, gk := range gKeys {
			m.HourGroups = append(m.HourGroups, hourGroup{periodEnd: gk, bars: curGroups[gk]})
		}
	}
	m.Frames[Degree4H] = m.Sample(Degree4H, "", "")
	_ = historical
}
