package wave

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
)

// AnalysisInput bundles raw multi-timeframe OHLCV bars and causal observation timestamps.
type AnalysisInput struct {
	Symbol           string
	Market           string
	AssetType        string
	Calendar         string
	Session          string
	Adjustment       string
	DataSource       string
	CalendarVersion  string
	ObservedAt       time.Time
	HourlyObservedAt time.Time
	AsOf             time.Time
	Daily            []RawBar
	Hourly           []RawBar
	ExtendedHourly   bool
	HourlyWarning    string
	Warning          string
	IntradayExt      map[Degree][]RawBar // optional sub-hour bars for EnableIntradayExt
}

func focusTime(bars []Bar, date string) string {
	if date == "" || len(bars) == 0 {
		return ""
	}
	times := make([]string, len(bars))
	for i, b := range bars {
		times[i] = b.Label
	}
	return DisplayTime(times, date)
}

func chainShortLabel(level Degree, tag, status string) string {
	lower := strings.ToLower(tag)
	var base string
	switch level {
	case Degree3M:
		base = fmt.Sprintf("季[%s]", tag)
	case Degree1M:
		base = fmt.Sprintf("月(%s)", tag)
	case Degree1W:
		base = "周" + tag
	case Degree1D:
		base = "日" + lower
	case Degree4H:
		base = "4时" + lower
	case Degree1H:
		base = "1时" + lower
	default:
		base = string(level) + lower
	}
	switch status {
	case "conflict", "invalidated":
		return base + "×"
	case "provisional":
		return base + "?"
	default:
		return base
	}
}

func lastATRValue(bars []Bar, atr map[string]float64) *float64 {
	for i := len(bars) - 1; i >= 0; i-- {
		if v, ok := atr[bars[i].PeriodEnd]; ok && v > 0 {
			val := v
			return &val
		}
	}
	return nil
}

// Analyze executes the full top-down multi-degree Elliott Wave cascade, matching
// WaveDesk backend/engine.py:analyze with explicit causal timestamps and OpenBar extensions.
func Analyze(in AnalysisInput, cfg Config) (AnalysisResult, error) {
	cfg = cfg.Validate()
	calName := in.Calendar
	if calName == "" {
		calName = CalendarForSymbol(in.Symbol)
	}
	asOf := in.AsOf.UTC()
	if asOf.IsZero() {
		asOf = in.ObservedAt.UTC()
	}
	obsAt := in.ObservedAt.UTC()
	if obsAt.IsZero() {
		obsAt = asOf
	}
	intraday := len(in.Hourly) > 0
	var hourlyRaw []RawBar
	if intraday {
		hourlyRaw = in.Hourly
	}

	mb, err := NewMarketBars(in.Daily, hourlyRaw, obsAt, asOf, MarketOpts{
		CalendarName:   calName,
		Extended:       in.ExtendedHourly || calName == "24/7",
		HourlyObserved: in.HourlyObservedAt,
	})
	if err != nil {
		return AnalysisResult{}, err
	}
	res, _ := analyzeFromMarketBarsWithCounts(mb, in, cfg, asOf, obsAt, true)
	return res, nil
}

func analyzeFromMarketBarsWithCounts(mb *MarketBars, in AnalysisInput, cfg Config, asOf, obsAt time.Time, includeFutureDates bool) (AnalysisResult, map[Degree]*Count) {
	overlap := cfg.ActiveOverlap(in.Symbol, in.AssetType)
	// Resolve the scale from the same calendar-filtered, AsOf-bounded input used by
	// the analysis. Raw input may contain future sessions that MarketBars excludes.
	visibleDaily := make([]RawBar, 0, len(mb.Daily))
	for _, row := range mb.Daily {
		// Auto scale is selected from completed sessions only. A forming daily
		// bar may affect the live wave state but cannot change its scale mode.
		if mb.FinalClosedSession != "" && row.date <= mb.FinalClosedSession {
			visibleDaily = append(visibleDaily, row.bar)
		}
	}
	useLog, spanRatio := cfg.ResolveLogScale(visibleDaily)
	scaleUsed := ScaleLinear
	if useLog {
		scaleUsed = ScaleLog
	}
	var scaleTransFrom ScaleMode
	var scaleTransAt int64
	if cfg.ScaleMode == ScaleAuto && useLog {
		var span autoScaleSpan
		for _, rb := range visibleDaily {
			span.add(rb)
			if !span.hasNonPositive && span.ratio() >= AutoLogPriceRatio {
				scaleTransFrom = ScaleLinear
				scaleTransAt = rb.Time
				break
			}
		}
	}
	intraday := len(mb.Frames[Degree1H]) > 0 || len(in.Hourly) > 0
	order := DegreesFor(intraday || (cfg.EnableIntradayExt && len(in.IntradayExt) > 0), cfg)
	// When EnableIntradayExt is on, keep sub-hour degrees out if no independent sub-hour feed exists.
	var evalOrder []Degree
	for _, d := range order {
		if slices.Contains(IntradayExtensionDegrees, d) {
			if !cfg.EnableIntradayExt || len(in.IntradayExt[d]) == 0 {
				continue
			}
			continue // handled below in experimental pass so standard 6 degrees remain 100% pure
		}
		evalOrder = append(evalOrder, d)
	}

	top := evalOrder[0]
	levels := make(map[Degree]*LevelResult, len(order))
	liveCounts := make(map[Degree]*Count, len(order))
	var parent *LevelResult
	staticDates := [12]string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11", "12"}

	for _, level := range evalOrder {
		bars := mb.Frames[level]
		hourly := level.IsHourly()
		times := make([]string, len(bars))
		closed := 0
		for i, b := range bars {
			times[i] = b.Label
			if !b.IsForming {
				closed++
			}
		}
		atr := WilderATRWithScale(bars, cfg.ATRLength, useLog)

		var upstream *ParentContext
		var inherited []Boundary
		if parent != nil && parent.Active != nil &&
			parent.Status != "invalidated" && parent.Status != "conflict" && parent.Status != "blocked" {
			pa := parent.Active
			upstream = &ParentContext{
				Level:              pa.Level,
				AnchorStartTime:    pa.AnchorStartTime,
				AnchorStartPrice:   pa.AnchorStartPrice,
				ChartTime:          focusTime(bars, pa.AnchorStartTime),
				Direction:          pa.Direction,
				ExpectedStructure:  slices.Clone(pa.ExpectedStructure),
				AvailableSince:     pa.AvailableSince,
				ParentInvalidation: pa.Invalidation,
			}
			inherited = slices.Clone(parent.Constraints)
			if hourly {
				anchor := mb.HourAnchor(pa.AnchorStartTime, pa.AnchorStartPrice, -pa.Direction)
				upstream.ChildAnchorTime = anchor
				upstream.ChartTime = focusTime(bars, anchor)
				upstream.AvailableSince = mb.SessionClose(pa.AvailableSince)
			}
		}

		var futureDates []string
		if len(bars) > 0 {
			if includeFutureDates {
				futureDates = mb.FutureDates(level, bars[len(bars)-1], 12)
			} else {
				futureDates = staticDates[:]
			}
		}

		row := &LevelResult{
			Level:         level,
			Label:         level.LabelCN(),
			Status:        "insufficient",
			ClosedBars:    closed,
			Bars:          bars,
			Pivots:        []Pivot{},
			ConfirmedPath: []ChartPoint{},
			PendingPath:   []ChartPoint{},
			WaveMarks:     []WaveMark{},
			Parent:        upstream,
			Constraints:   []Boundary{},
			Scenarios:     Waiting("等待可验证的活跃浪。", ""),
			FutureDates:   futureDates,
			Segments:      []Segment{},
			SubWaves:      []SubWaveGroup{},
		}
		if upstream != nil {
			row.FocusTime = upstream.ChartTime
		}
		levels[level] = row
		if parent != nil && (parent.Status == "invalidated" || parent.Status == "conflict" || parent.Status == "blocked") {
			row.Status = "blocked"
			row.ATR14 = lastATRValue(bars, atr)
			row.Message = fmt.Sprintf("%s已失效或待重数，暂不从失效父级继续细分。", parent.Level.NameCN())
			row.Scenarios = Waiting(row.Message, "")
			parent = row
			continue
		}

		var det *Detection
		if parent == nil {
			d := DetectWithScale(bars, cfg.Factor(level), cfg.MinGap, cfg.ATRLength, nil, atr, useLog)
			if skip, nextLvl, msg, hint := checkRootInsufficiency(level, closed, d); skip {
				top = nextLvl
				row.Skipped = true
				row.Message = msg
				row.PivotCount = len(d.Pivots)
				row.ATR14 = lastATRValue(bars, atr)
				row.Scenarios = Waiting(msg, hint)
				continue
			}
			det = &d
		}

		if level == Degree1D && closed < 20 {
			msg := "上市不足 20 个交易日，暂不数浪。"
			row.Message = msg
			row.Scenarios = Waiting(msg, "等日线收满 20 根再看。")
			parent = row
			continue
		}
		if len(bars) == 0 {
			if hourly {
				if in.HourlyWarning != "" {
					row.Message = in.HourlyWarning
				} else {
					row.Message = "小时行情还不够，请尝试刷新。"
				}
			} else {
				row.Message = "可用行情不足。"
			}
			parent = row
			continue
		}

		var count *Count
		if upstream != nil {
			anchorTime := upstream.AnchorStartTime
			if upstream.ChildAnchorTime != "" {
				anchorTime = upstream.ChildAnchorTime
			}
			if hourly {
				firstHourDay, hasH := mb.FirstHourDay()
				if !hasH || !(firstHourDay <= anchorTime && anchorTime <= times[len(times)-1]) {
					row.Message = "大一级起点在当前小时行情范围外，先等行情补齐或大一级换浪。"
					row.Status = "blocked"
					parent = row
					continue
				}
			}
			seed := Pivot{
				Time:           anchorTime,
				EventTime:      ParseLabelMs(anchorTime, mb.Cal.Loc),
				Price:          upstream.AnchorStartPrice,
				Kind:           -upstream.Direction,
				ConfirmedAt:    upstream.AvailableSince,
				ConfirmedTime:  ParseLabelMs(upstream.AvailableSince, mb.Cal.Loc),
				BarTime:        upstream.ChartTime,
				AvailableSince: upstream.AvailableSince,
				AvailableTime:  ParseLabelMs(upstream.AvailableSince, mb.Cal.Loc),
			}
			subBars := mb.SampleAfter(level, seed.Time, "")
			d := DetectWithScale(subBars, cfg.Factor(level), cfg.MinGap, cfg.ATRLength, &seed, atr, useLog)
			det = &d
			c := ReadCountWithScale(det.Pivots, upstream.Direction, upstream.ExpectedStructure, overlap, useLog)
			lastPivot := det.Pivots[len(det.Pivots)-1]
			if code, msg := CompletedLegsViolationWithScale(mb, c, overlap, level, useLog); code != "" {
				c.ViolationCode = code
				c.Violation = msg
			}
			if c.Points[len(c.Points)-1] != lastPivot || c.Violation != "" {
				for _, option := range ChildCandidatesWithScale(det.Pivots, upstream.Direction, upstream.ExpectedStructure, overlap, useLog) {
					if option.Points[len(option.Points)-1] != lastPivot {
						continue
					}
					if code, _ := CompletedLegsViolationWithScale(mb, option, overlap, level, useLog); code != "" {
						continue
					}
					if option.Done() == len(upstream.ExpectedStructure) ||
						Crossed(mb, BoundsForWithScale(option, level, overlap, useLog), true, level) == nil {
						c = option
						break
					}
				}
			}
			count = &c
		} else {
			if det == nil {
				d := DetectWithScale(bars, cfg.Factor(level), cfg.MinGap, cfg.ATRLength, nil, atr, useLog)
				det = &d
			}
			options := RootCandidatesWithScale(det.Pivots, overlap, useLog, func(cand Count) bool {
				code, _ := CompletedLegsViolationWithScale(mb, cand, overlap, level, useLog)
				return code == ""
			})
			var picked *Count
			for i := range options {
				if Crossed(mb, BoundsForWithScale(options[i], level, overlap, useLog), true, level) == nil {
					cp := options[i]
					picked = &cp
					break
				}
			}
			if picked == nil && len(options) > 0 {
				cp := options[0]
				picked = &cp
			}
			count = picked
		}

		pivots := det.Pivots
		pivotOffset := 0
		if upstream != nil {
			pivotOffset = 1
		}
		row.PivotCount = max(0, len(pivots)-pivotOffset)
		row.ATR14 = lastATRValue(bars, atr)
		row.Pending = det.Pending

		if parent != nil && parent.Active == nil {
			phrase := fmt.Sprintf("先等%s找出这段走势的起点。", parent.Level.NameCN())
			row.Status = "blocked"
			row.Message = phrase
			row.Scenarios = Waiting(phrase, "")
			parent = row
			continue
		}
		if count == nil {
			row.Message = "还没出现幅度足够大的反转，先等收盘确认。"
			parent = row
			continue
		}

		availOf := func(p Pivot) (string, int64) {
			if upstream != nil && upstream.AvailableSince > p.ConfirmedAt {
				return upstream.AvailableSince, ParseLabelMs(upstream.AvailableSince, mb.Cal.Loc)
			}
			return p.ConfirmedAt, p.ConfirmedTime
		}

		rowPivots := make([]Pivot, len(pivots))
		path := make([]ChartPoint, len(pivots))
		sizes := make(map[string]int, len(pivots))
		for i, p := range pivots {
			avS, avMs := availOf(p)
			p.AvailableSince = avS
			if avMs > 0 {
				p.AvailableTime = avMs
			}
			rowPivots[i] = p
			pt := chartPointFor(times, p.Time, p.Price)
			pt.EventTime = p.EventTime
			path[i] = pt
			sizes[pt.Time]++
		}
		orderCount := make(map[string]int, len(pivots))
		pointsByDate := make(map[string]ChartPoint, len(pivots))
		for i := range path {
			t := path[i].Time
			orderCount[t]++
			path[i].SameBarOrder = orderCount[t]
			path[i].SameBarCount = sizes[t]
			pointsByDate[path[i].Date] = path[i]
		}
		row.Pivots = rowPivots
		row.ConfirmedPath = path

		if det.Pending != nil && len(pivots) > 0 && det.Pending.Time > pivots[len(pivots)-1].Time {
			pendPt := chartPointFor(times, det.Pending.Time, det.Pending.Price)
			pendPt.EventTime = det.Pending.EventTime
			row.PendingPath = []ChartPoint{path[len(path)-1], pendPt}
		}

		row.Structure = slices.Clone(count.Labels)
		countCopy := *count
		liveCounts[level] = &countCopy

		marks := make([]WaveMark, 0, len(count.Labels))
		for i := 0; i < len(count.Labels) && i+1 < len(count.Points); i++ {
			pt := count.Points[i+1]
			avS, _ := availOf(pt)
			marks = append(marks, WaveMark{
				ChartPoint:     pointsByDate[pt.Time],
				Label:          count.Labels[i],
				Kind:           pt.Kind,
				AvailableSince: avS,
			})
		}
		row.WaveMarks = marks
		if row.FocusTime == "" && len(count.Points) > 0 {
			row.FocusTime = chartPointFor(times, count.Points[0].Time, count.Points[0].Price).Time
		}

		phase := "subdivision"
		if count.Done() == len(count.Labels) && count.Violation == "" {
			row.CompletedStructure = slices.Clone(count.Labels)
			if count.Points[len(count.Points)-1] != pivots[len(pivots)-1] {
				row.Status = "complete"
				row.Message = "这一波小浪已经走完，暂时还看不出下一波怎么走。"
				row.Scenarios = Waiting("先等大一级走出新方向，或等这里出现新的转折。", "")
				parent = row
				continue
			}
			phase = "after_subdivision"
			following := ImpulseLabels
			if slices.Equal(count.Labels, ImpulseLabels) {
				following = CorrectionLabels
			}
			nextCount := ReadCountWithScale(count.Points[len(count.Points)-1:], -count.Direction, following, overlap, useLog)
			count = &nextCount
		}

		if count.Done() == len(count.Labels) {
			row.Status = "conflict"
			row.Message = count.Violation
			row.Scenarios = Waiting(count.Violation, "")
			parent = row
			continue
		}

		activeLabel := count.Labels[count.Done()]
		dir := count.Direction
		if count.Done()%2 != 0 {
			dir = -count.Direction
		}
		origin := count.Points[len(count.Points)-1]
		localBounds := BoundsForWithScale(*count, level, overlap, useLog)
		localBound := localBounds[0]
		bounds := make([]Boundary, 0, len(inherited)+len(localBounds))
		bounds = append(bounds, inherited...)
		bounds = append(bounds, localBounds...)

		expectedStruct := CorrectionLabels
		if activeLabel == "1" || activeLabel == "3" || activeLabel == "5" || activeLabel == "C" {
			expectedStruct = ImpulseLabels
		}
		origAvail, _ := availOf(origin)
		active := &ActiveWave{
			Level:             level,
			Label:             activeLabel,
			Direction:         dir,
			Phase:             phase,
			ExpectedStructure: slices.Clone(expectedStruct),
			AnchorStartTime:   origin.Time,
			AnchorStartPrice:  origin.Price,
			ChartTime:         chartPointFor(times, origin.Time, origin.Price).Time,
			AvailableSince:    origAvail,
			Invalidation:      localBound,
		}

		transition := ""
		if phase == "after_subdivision" && upstream != nil {
			below := localBound.Breach == "below"
			side := "突破"
			if below {
				side = "跌破"
			}
			candidate := "反向回调"
			move := "回调"
			if dir > 0 {
				candidate = "反向反弹"
				move = "反弹"
			}
			trend := "下跌"
			if upstream.Direction > 0 {
				trend = "上涨"
			}
			cond := "反弹不过"
			if below {
				cond = "守住"
			}
			transition = fmt.Sprintf("这一波小浪暂时走完了，先当%s看。%s %.2f，这段%s还能继续。一旦%s，就回到%s原来的%s节奏。",
				candidate, cond, localBound.Price, move, side, upstream.Level.NameCN(), trend)
		}

		breakInfo := Crossed(mb, bounds, false, level)
		status, message := "active", "这段还在走，等收盘后确认下一次转折。"
		ancestorConflict := ""
		if upstream != nil && parent.Status == "conflict" {
			ancestorConflict = fmt.Sprintf("%s得重新数，这里先保留起点方便对照。", parent.Level.NameCN())
		}
		structuralIssue := ancestorConflict
		if structuralIssue == "" {
			structuralIssue = count.Violation
		}
		if structuralIssue != "" {
			status, message = "conflict", structuralIssue
		} else if breakInfo != nil {
			edge := "突破"
			if breakInfo.Breach == "below" {
				edge = "跌破"
			}
			status = "invalidated"
			message = fmt.Sprintf("%s 已%s%s防守价 %.2f，这段走势要重看。", breakInfo.Date, edge, breakInfo.Level.NameCN(), breakInfo.Price)
		} else if count.Done() == 0 {
			status = "provisional"
			if transition != "" {
				message = transition
			} else {
				message = "目前先看这个起点，等下一次转折来确认。"
			}
		}
		if transition != "" && status != "provisional" {
			message += transition
		}

		sinceOrigin := mb.PriceSlice(level, origin.Time, "", false)
		lastClose := bars[len(bars)-1].Close
		extreme := lastClose
		if len(sinceOrigin) > 0 {
			extreme = sinceOrigin[0].Low
			if dir > 0 {
				extreme = sinceOrigin[0].High
			}
			for _, rowSlice := range sinceOrigin[1:] {
				if dir > 0 && rowSlice.High > extreme {
					extreme = rowSlice.High
				}
				if dir <= 0 && rowSlice.Low < extreme {
					extreme = rowSlice.Low
				}
			}
		}

		row.Status = status
		row.Message = message
		row.Transition = transition
		row.Active = active
		row.Constraints = bounds
		row.Breach = breakInfo
		row.Scenarios = ProjectionsWithScale(
			bars[len(bars)-1].Label, lastClose, futureDates, *count, active, bounds,
			row.ATR14, upstream, breakInfo, structuralIssue, &extreme, pivots, transition, origAvail, useLog,
		)
		parent = row
	}

	NestedLayersWithScale(mb, evalOrder, levels, liveCounts, cfg, overlap, useLog)

	// Experimental intraday extension pass (30m -> 15m -> 5m -> 1m) when opted in explicitly.
	if cfg.EnableIntradayExt {
		for _, d := range IntradayExtensionDegrees {
			if !slices.Contains(cfg.Degrees, d) {
				continue
			}
			rawSub := in.IntradayExt[d]
			if len(rawSub) > 0 {
				levels[d] = analyzeExperimentalIntraday(rawSub, d, cfg, parent, asOf, mb.Cal.Loc, overlap, useLog)
				if levels[d] != nil && levels[d].Active != nil {
					parent = levels[d]
				}
			}
		}
	}

	var chainParts []string
	var larger *LevelResult
	for _, level := range evalOrder {
		row := levels[level]
		if row == nil {
			continue
		}
		ruler := LevelRulerWithScale(mb, row, larger, liveCounts[level], cfg, useLog)
		row.Fibonacci = ruler
		DescribeScenarios(row, ruler, larger)
		larger = row
		if row.Active != nil {
			chainParts = append(chainParts, chainShortLabel(level, row.Active.Label, row.Status))
		}
	}

	dailyBars := mb.Frames[Degree1D]
	lastDaily := dailyBars[len(dailyBars)-1]
	calendarVersion := in.CalendarVersion
	if calendarVersion == "" {
		calendarVersion = CalendarVersion
	}
	mbDataRev := mb.DataRevision
	if cfg.EnableIntradayExt && len(in.IntradayExt) > 0 {
		mbDataRev = ComputeDataRevisionAll(visibleDaily, nil, in.IntradayExt) + ":" + mb.DataRevision
	}
	dataRevision := ComputeAnalysisRevision(mbDataRev, in.DataSource, calendarVersion, in.Session, in.Adjustment, mb.AsOf.UnixMilli())
	provenance := "live_observed"
	if asOf.Before(obsAt) {
		provenance = "replay_reconstructed"
	}
	calStatus := mb.CalendarStatus
	if calStatus == "" {
		calStatus = "ok"
	}
	return AnalysisResult{
		Symbol:              in.Symbol,
		Market:              in.Market,
		Calendar:            mb.Cal.Name,
		Session:             in.Session,
		Adjustment:          in.Adjustment,
		DataSource:          in.DataSource,
		CalendarVersion:     calendarVersion,
		AssetType:           in.AssetType,
		AlgorithmVersion:    AlgorithmVersion,
		ConfigHash:          cfg.Hash(),
		DataRevision:        dataRevision,
		Timezone:            mb.Cal.Loc.String(),
		AsOf:                UTCLabel(mb.AsOf),
		AsOfMs:              mb.AsOf.UnixMilli(),
		ObservedAt:          UTCLabel(obsAt),
		LatestDate:          lastDaily.Label,
		LatestClose:         lastDaily.Close,
		LatestIsForming:     lastDaily.IsForming,
		EarliestDate:        dailyBars[0].Label,
		HighestLevel:        top,
		Chain:               strings.Join(chainParts, " → "),
		Levels:              levels,
		Order:               evalOrder,
		ETFOverlapUsed:      overlap > 0,
		ScaleUsed:           scaleUsed,
		ScaleTransitionFrom: scaleTransFrom,
		ScaleTransitionAt:   scaleTransAt,
		ScaleModeVersion:    AlgorithmVersion,
		PriceSpanRatio:      spanRatio,
		CalendarStatus:      calStatus,
		DataProvenance:      provenance,
		Factors:             cfg.Factors,
		MinGap:              cfg.MinGap,
		ATRLength:           cfg.ATRLength,
		Quality:             mb.Quality,
		HourlyCoverage:      mb.HourlyCoverage,
		Warning:             in.Warning,
	}, liveCounts
}

func analyzeExperimentalIntraday(raw []RawBar, degree Degree, cfg Config, parent *LevelResult, asOf time.Time, loc *time.Location, overlap float64, logScale bool) *LevelResult {
	norm, _ := NormalizeBars(raw, true, loc)
	asOfMs := asOf.UnixMilli()
	bars := make([]Bar, 0, len(norm))
	for _, rb := range norm {
		ct := rb.CloseTime
		if ct == 0 {
			ct = rb.Time + 60_000
		}
		if ct > asOfMs && rb.Time >= asOfMs {
			continue
		}
		lbl := UTCLabel(time.UnixMilli(ct).UTC())
		bars = append(bars, Bar{
			Time:      rb.Time,
			CloseTime: ct,
			Label:     lbl,
			PeriodEnd: lbl,
			Open:      rb.Open,
			High:      rb.High,
			Low:       rb.Low,
			Close:     rb.Close,
			Volume:    rb.Volume,
			HighOn:    lbl,
			LowOn:     lbl,
			HighTime:  rb.Time,
			LowTime:   rb.Time,
			IsForming: ct > asOfMs,
			Session:   rb.Session,
			Source:    rb.Source,
		})
	}
	row := &LevelResult{
		Level:     degree,
		Label:     degree.LabelCN(),
		Status:    "insufficient",
		Bars:      bars,
		Scenarios: Waiting("实验性分钟周期样本不足。", ""),
	}
	if len(bars) < ExperimentalIntradayMinBars {
		row.Message = fmt.Sprintf("实验性分钟周期至少需要 %d 根已收盘 K 线。", ExperimentalIntradayMinBars)
		return row
	}
	atr := WilderATRWithScale(bars, cfg.ATRLength, logScale)
	var seed *Pivot
	if parent != nil && parent.Active != nil {
		pa := parent.Active
		seed = &Pivot{
			Time:           pa.AnchorStartTime,
			Price:          pa.AnchorStartPrice,
			Kind:           -pa.Direction,
			ConfirmedAt:    pa.AvailableSince,
			AvailableSince: pa.AvailableSince,
		}
	}
	det := DetectWithScale(bars, cfg.Factor(degree), cfg.MinGap, cfg.ATRLength, seed, atr, logScale)
	row.ClosedBars = len(bars)
	row.PivotCount = len(det.Pivots)
	row.Pivots = det.Pivots
	row.ATR14 = lastATRValue(bars, atr)
	row.Pending = det.Pending
	times := make([]string, len(bars))
	for i, b := range bars {
		times[i] = b.Label
	}
	path := make([]ChartPoint, len(det.Pivots))
	for i, p := range det.Pivots {
		path[i] = ChartPoint{Time: p.Time, Date: p.Time, EventTime: p.EventTime, Value: p.Price, State: "counted", AvailableSince: p.ConfirmedAt}
	}
	row.ConfirmedPath = path
	if det.Pending != nil && len(path) > 0 && det.Pending.Time > det.Pivots[len(det.Pivots)-1].Time {
		row.PendingPath = []ChartPoint{
			path[len(path)-1],
			{Time: det.Pending.Time, Date: det.Pending.Time, EventTime: det.Pending.EventTime, Value: det.Pending.Price},
		}
	}

	var cnt *Count
	if parent != nil && parent.Active != nil && parent.Status != "invalidated" && parent.Status != "conflict" && parent.Status != "blocked" {
		c := ReadCountWithScale(det.Pivots, parent.Active.Direction, parent.Active.ExpectedStructure, overlap, logScale)
		cnt = &c
	} else {
		opts := RootCandidatesWithScale(det.Pivots, overlap, logScale, nil)
		if len(opts) > 0 {
			pickedIdx := -1
			for i, cand := range opts {
				if cand.Violation != "" {
					continue
				}
				candBounds := BoundsForWithScale(cand, degree, overlap, logScale)
				candOrig := cand.Points[len(cand.Points)-1]
				candBreached := false
				for _, b := range bars {
					if b.Time <= candOrig.EventTime {
						continue
					}
					for _, bnd := range candBounds {
						if bnd.Breached(b.Low, b.High) {
							candBreached = true
							break
						}
					}
					if candBreached {
						break
					}
				}
				if !candBreached {
					pickedIdx = i
					break
				}
			}
			if pickedIdx < 0 {
				pickedIdx = 0
			}
			c := opts[pickedIdx]
			if c.Done() == len(c.Labels) && len(det.Pivots) > 0 && c.Points[len(c.Points)-1] == det.Pivots[len(det.Pivots)-1] {
				nextLbls := ImpulseLabels
				if slices.Equal(c.Labels, ImpulseLabels) {
					nextLbls = CorrectionLabels
				}
				c = ReadCountWithScale(c.Points[len(c.Points)-1:], -c.Direction, nextLbls, overlap, logScale)
			}
			cnt = &c
		}
	}
	if len(det.Pivots) >= 2 {
		pA, pB := det.Pivots[len(det.Pivots)-2], det.Pivots[len(det.Pivots)-1]
		row.Fibonacci = BuildRulerWithScale(
			FibPoint{Time: pA.Time, Price: pA.Price, ChartTime: pA.Time},
			FibPoint{Time: pB.Time, Price: pB.Price, ChartTime: pB.Time},
			bars[len(bars)-1].Close, "confirmed_swing", true, pB.ConfirmedAt,
			cfg.RetracementRatios, cfg.ExtensionRatios, logScale,
		)
	}
	if cnt == nil || len(cnt.Points) == 0 {
		row.Message = "还没出现幅度足够大的反转，先等收盘确认。"
		return row
	}
	marks := make([]WaveMark, 0, len(cnt.Labels))
	for i := 0; i < len(cnt.Labels) && i+1 < len(cnt.Points); i++ {
		pt := cnt.Points[i+1]
		marks = append(marks, WaveMark{
			ChartPoint:     ChartPoint{Time: pt.Time, Date: pt.Time, EventTime: pt.EventTime, Value: pt.Price},
			Label:          cnt.Labels[i],
			Kind:           pt.Kind,
			AvailableSince: pt.ConfirmedAt,
		})
	}
	row.WaveMarks = marks
	if cnt.Done() == len(cnt.Labels) && cnt.Violation == "" {
		row.Status = "complete"
		row.CompletedStructure = slices.Clone(cnt.Labels)
		return row
	}
	if cnt.Done() == len(cnt.Labels) {
		row.Status = "conflict"
		row.Message = cnt.Violation
		row.Scenarios = Waiting(cnt.Violation, "")
		return row
	}

	idx := min(cnt.Done(), len(cnt.Labels)-1)
	dir := cnt.Direction
	if idx%2 != 0 {
		dir = -dir
	}
	bounds := BoundsForWithScale(*cnt, degree, overlap, logScale)
	row.Constraints = bounds
	row.Structure = slices.Clone(cnt.Labels)
	origin := cnt.Points[len(cnt.Points)-1]
	row.Active = &ActiveWave{
		Level:            degree,
		Label:            cnt.Labels[idx],
		Direction:        dir,
		Phase:            "subdivision",
		AnchorStartTime:  origin.Time,
		AnchorStartPrice: origin.Price,
		ChartTime:        origin.Time,
		AvailableSince:   origin.ConfirmedAt,
		Invalidation:     bounds[0],
	}
	var breach *BreachInfo
	obsExt := bars[len(bars)-1].Close
	for _, b := range bars {
		if b.Time <= origin.EventTime {
			continue
		}
		if dir > 0 && b.High > obsExt {
			obsExt = b.High
		}
		if dir <= 0 && b.Low < obsExt {
			obsExt = b.Low
		}
		if breach == nil {
			for _, bnd := range bounds {
				if bnd.Breached(b.Low, b.High) {
					breach = &BreachInfo{
						Boundary: bnd, Date: b.Label, BreachTime: b.CloseTime,
					}
					break
				}
			}
		}
	}
	row.Breach = breach
	switch {
	case cnt.Violation != "":
		row.Status = "conflict"
		row.Message = cnt.Violation
	case breach != nil:
		row.Status = "invalidated"
		row.Message = fmt.Sprintf("%s 已破位防守价 %.2f，这段走势要重看。", breach.Date, breach.Price)
	case cnt.Done() == 0:
		row.Status = "provisional"
		row.Message = "目前先看这个起点，等下一次转折来确认。"
	default:
		row.Status = "active"
		row.Message = "这段还在走，等收盘后确认下一次转折。"
	}
	stepMs := fallbackSpanMs(degree)
	future := make([]string, 12)
	for i := range future {
		future[i] = UTCLabel(time.UnixMilli(bars[len(bars)-1].CloseTime + int64(i+1)*stepMs).UTC())
	}
	row.FutureDates = future
	row.Scenarios = ProjectionsWithScale(
		bars[len(bars)-1].Label, bars[len(bars)-1].Close, future, *cnt, row.Active, bounds,
		row.ATR14, row.Parent, breach, cnt.Violation, &obsExt, det.Pivots, "", row.Active.AvailableSince, logScale,
	)
	DescribeScenarios(row, row.Fibonacci, parent)
	return row
}

// EvaluateSeries computes strictly causal per-bar wave state using incremental ATR & pivots
// for Pine Script extensions and backtesting in O(N) time without lookahead.
func EvaluateSeries(bars []RawBar, parentBars []RawBar, cfg Config, degree Degree, symbol, assetType string, lastClosed bool) []BarWaveState {
	cfg = cfg.Validate()
	out := make([]BarWaveState, len(bars))
	if len(bars) == 0 {
		return out
	}
	if cfg.ScaleMode == ScaleAuto {
		// Maintain both fixed-scale causal tracks. Select each output from the
		// scale justified by data visible at that bar, never from the full series.
		linearCfg, logCfg := cfg, cfg
		linearCfg.ScaleMode = ScaleLinear
		logCfg.ScaleMode = ScaleLog
		linear := EvaluateSeries(bars, parentBars, linearCfg, degree, symbol, assetType, lastClosed)
		logarithmic := EvaluateSeries(bars, parentBars, logCfg, degree, symbol, assetType, lastClosed)
		previous := ScaleLinear
		hasPrevValid := false
		var span autoScaleSpan
		pIdx := 0
		for i := range bars {
			forming := !lastClosed && i == len(bars)-1
			closeAt := bars[i].CloseTime
			if closeAt <= bars[i].Time {
				closeAt = bars[i].Time
			}
			validBar := validSeriesBar(bars[i], true)
			if forming {
				closeAt = bars[i].Time
			} else if validBar {
				span.add(bars[i])
			}
			for pIdx < len(parentBars) {
				parentClose := parentBars[pIdx].CloseTime
				if parentClose <= parentBars[pIdx].Time {
					pIdx++
					continue
				}
				if parentClose > closeAt {
					break
				}
				if validSeriesBar(parentBars[pIdx], true) {
					span.add(parentBars[pIdx])
				}
				pIdx++
			}
			if !validBar {
				out[i] = BarWaveState{
					Status:           "invalid_input",
					EffectiveScale:   previous,
					ScaleModeVersion: AlgorithmVersion,
				}
				continue
			}
			useLog := !span.hasNonPositive && span.ratio() >= AutoLogPriceRatio
			mode := ScaleLinear
			state := linear[i]
			if useLog {
				mode = ScaleLog
				state = logarithmic[i]
			}
			state.EffectiveScale = mode
			state.ScaleModeVersion = AlgorithmVersion
			if hasPrevValid && mode != previous {
				state.ScaleTransition = true
				state.ScaleTransitionAt = bars[i].Time
				state.ScaleRecount = true
			}
			out[i] = state
			previous = mode
			hasPrevValid = true
		}
		return out
	}

	factor := cfg.Factor(degree)
	overlap := cfg.ActiveOverlap(symbol, assetType)
	useLog, _ := cfg.ResolveLogScale(bars)
	atrState := NewATRStateWithScale(cfg.ATRLength, useLog)
	det := NewPivotDetectorWithScale(factor, cfg.MinGap, nil, useLog)

	// Optional parent-degree causal state machine: only consumes parent bars whose CloseTime <= bar[i].CloseTime.
	parentATR := NewATRStateWithScale(cfg.ATRLength, useLog)
	parentDet := NewPivotDetectorWithScale(cfg.Factor(parentDegreeOf(degree)), cfg.MinGap, nil, useLog)
	pIdx := 0
	lastParentDir := 0
	hasParentDir := false

	stepParentUpTo := func(cutoffMs int64) {
		for pIdx < len(parentBars) {
			pb := parentBars[pIdx]
			pClose := pb.CloseTime
			if pClose <= pb.Time {
				pIdx++
				continue
			}
			if pClose > cutoffMs {
				break
			}
			if !validSeriesBar(pb, useLog) {
				pIdx++
				continue
			}
			lbl := UTCLabel(time.UnixMilli(pClose).UTC())
			wb := Bar{
				Time: pb.Time, CloseTime: pClose, Label: lbl, PeriodEnd: lbl,
				Open: pb.Open, High: pb.High, Low: pb.Low, Close: pb.Close, Volume: pb.Volume,
				HighOn: lbl, LowOn: lbl, HighTime: pb.Time, LowTime: pb.Time,
			}
			v, ok := parentATR.Update(wb)
			if parentDet.StepClosed(wb, v, ok) {
				pivots := parentDet.pivots
				opts := RootCandidatesWithScale(pivots, overlap, useLog, nil)
				if len(opts) > 0 {
					c := opts[0]
					if c.Done() == len(c.Labels) && len(pivots) > 0 && c.Points[len(c.Points)-1] == pivots[len(pivots)-1] {
						nextLabels := ImpulseLabels
						if slices.Equal(c.Labels, ImpulseLabels) {
							nextLabels = CorrectionLabels
						}
						c = ReadCountWithScale(c.Points[len(c.Points)-1:], -c.Direction, nextLabels, overlap, useLog)
					}
					if c.Done() < len(c.Labels) {
						d := c.Direction
						if c.Done()%2 != 0 {
							d = -d
						}
						lastParentDir = d
						hasParentDir = true
					}
				}
			}
			pIdx++
		}
	}

	var (
		cachedCountCount = -1
		hasCachedCount   bool
		cachedCount      Count
		cachedDir        int
		cachedPhase      string
		cachedBounds     []Boundary
		cachedBnd        Boundary
		countInvalidated bool
		countConflict    string
		hasObsExtreme    bool
		obsExtreme       float64
		hasCachedFib     bool
		cachedFibStart   float64
		cachedFibEnd     float64
		cachedFibVals    [7]float64
	)

	for i, rb := range bars {
		if !validSeriesBar(rb, useLog) {
			out[i] = BarWaveState{Status: "invalid_input", EffectiveScale: cfg.ScaleMode, ScaleModeVersion: AlgorithmVersion}
			continue
		}
		isForming := !lastClosed && i == len(bars)-1
		ct := rb.CloseTime
		if ct <= rb.Time {
			ct = rb.Time
		}
		lbl := UTCLabel(time.UnixMilli(ct).UTC())
		wb := Bar{
			Time: rb.Time, CloseTime: ct, Label: lbl, PeriodEnd: lbl,
			Open: rb.Open, High: rb.High, Low: rb.Low, Close: rb.Close, Volume: rb.Volume,
			HighOn: lbl, LowOn: lbl, HighTime: rb.Time, LowTime: rb.Time, IsForming: isForming,
		}
		if len(parentBars) > 0 {
			parentCutoff := ct
			if isForming || rb.CloseTime <= rb.Time {
				parentCutoff = rb.Time
			}
			stepParentUpTo(parentCutoff)
		}

		confirmedThisBar := false
		var curATR float64
		var hasATR bool
		if !isForming {
			curATR, hasATR = atrState.Update(wb)
			confirmedThisBar = det.StepClosed(wb, curATR, hasATR)
		} else {
			curATR, hasATR = atrState.Value()
		}

		pivots := det.pivots
		if len(pivots) != cachedCountCount {
			cachedCountCount = len(pivots)
			hasCachedFib = false
			if len(pivots) >= 2 {
				pA, pB := pivots[len(pivots)-2], pivots[len(pivots)-1]
				delta := pB.Price - pA.Price
				if delta != 0 {
					hasCachedFib = true
					cachedFibStart = pA.Price
					cachedFibEnd = pB.Price
					if useLog && pA.Price > 0 && pB.Price > 0 {
						logA := math.Log(pA.Price)
						logB := math.Log(pB.Price)
						logDelta := logB - logA
						cachedFibVals = [7]float64{
							math.Exp(logB - logDelta*0.236),
							math.Exp(logB - logDelta*0.382),
							math.Exp(logB - logDelta*0.500),
							math.Exp(logB - logDelta*0.618),
							math.Exp(logB - logDelta*0.786),
							math.Exp(logA + logDelta*1.272),
							math.Exp(logA + logDelta*1.618),
						}
					} else {
						cachedFibVals = [7]float64{
							pB.Price - delta*0.236,
							pB.Price - delta*0.382,
							pB.Price - delta*0.500,
							pB.Price - delta*0.618,
							pB.Price - delta*0.786,
							pA.Price + delta*1.272,
							pA.Price + delta*1.618,
						}
					}
				}
			}

			hasCachedCount = false
			countInvalidated = false
			countConflict = ""
			hasObsExtreme = false
			opts := RootCandidatesWithScale(pivots, overlap, useLog, nil)
			if len(opts) > 0 {
				c := opts[0]
				if c.Done() == len(c.Labels) && len(pivots) > 0 && c.Points[len(c.Points)-1] == pivots[len(pivots)-1] {
					nextLabels := ImpulseLabels
					if slices.Equal(c.Labels, ImpulseLabels) {
						nextLabels = CorrectionLabels
					}
					c = ReadCountWithScale(c.Points[len(c.Points)-1:], -c.Direction, nextLabels, overlap, useLog)
				}
				if c.Done() < len(c.Labels) {
					d := c.Direction
					if c.Done()%2 != 0 {
						d = -d
					}
					hasCachedCount = true
					cachedCount = c
					cachedDir = d
					cachedPhase = c.Labels[c.Done()]
					cachedBounds = BoundsForWithScale(c, degree, overlap, useLog)
					cachedBnd = cachedBounds[0]
					countConflict = c.Violation
					origin := c.Points[len(c.Points)-1]
					originBarMs := origin.EventTime
					if originBarMs == 0 {
						originBarMs = ParseLabelMs(origin.Time, time.UTC)
					}
					for j := 0; j < i; j++ {
						pb := bars[j]
						if pb.Time <= originBarMs || !validSeriesBar(pb, useLog) {
							continue
						}
						for _, bnd := range cachedBounds {
							if bnd.Breached(pb.Low, pb.High) {
								countInvalidated = true
								break
							}
						}
						if d > 0 && (!hasObsExtreme || pb.High > obsExtreme) {
							obsExtreme = pb.High
							hasObsExtreme = true
						}
						if d <= 0 && (!hasObsExtreme || pb.Low < obsExtreme) {
							obsExtreme = pb.Low
							hasObsExtreme = true
						}
					}
				}
			}
		}

		st := BarWaveState{
			PivotConfirmed:   confirmedThisBar,
			ParentDirection:  lastParentDir,
			HasParentDir:     hasParentDir,
			Status:           "insufficient",
			EffectiveScale:   cfg.ScaleMode,
			ScaleModeVersion: AlgorithmVersion,
		}

		if hasCachedFib {
			st.HasFib = true
			st.FibStart = cachedFibStart
			st.FibEnd = cachedFibEnd
			st.Fib236 = cachedFibVals[0]
			st.Fib382 = cachedFibVals[1]
			st.Fib500 = cachedFibVals[2]
			st.Fib618 = cachedFibVals[3]
			st.Fib786 = cachedFibVals[4]
			st.Fib1272 = cachedFibVals[5]
			st.Fib1618 = cachedFibVals[6]
		}

		if hasCachedCount {
			st.Ready = true
			st.Direction = cachedDir
			st.Phase = cachedPhase
			st.Invalidation = cachedBnd.Price
			st.HasInvalidation = true
			if cachedDir > 0 && (!hasObsExtreme || rb.High > obsExtreme) {
				obsExtreme = rb.High
				hasObsExtreme = true
			}
			if cachedDir <= 0 && (!hasObsExtreme || rb.Low < obsExtreme) {
				obsExtreme = rb.Low
				hasObsExtreme = true
			}
			if !countInvalidated {
				for _, bnd := range cachedBounds {
					if bnd.Breached(rb.Low, rb.High) {
						countInvalidated = true
						break
					}
				}
			}
			switch {
			case countConflict != "":
				st.Status = "conflict"
			case countInvalidated:
				st.Status = "invalidated"
			case cachedCount.Done() == 0:
				st.Status = "provisional"
			default:
				st.Status = "active"
			}
			st.Confirmed = st.Status == "active"

			if st.Status == "active" || st.Status == "provisional" {
				base := cachedCount.Points[len(cachedCount.Points)-1].Price
				df := float64(cachedDir)
				extPrice := rb.Close
				if hasObsExtreme {
					extPrice = obsExtreme
				}
				var progress, amp float64
				useLogSeries := useLog && rb.Close > 0 && base > 0 && extPrice > 0
				projectSeries := func(offset float64) float64 {
					if useLogSeries {
						if offset > 20 {
							offset = 20
						} else if offset < -20 {
							offset = -20
						}
						return base * math.Exp(offset)
					}
					return base + offset
				}
				var atrPtr *float64
				if hasATR {
					v := curATR
					atrPtr = &v
				}
				if useLogSeries {
					progress = max(0, df*(math.Log(rb.Close)-math.Log(base)), df*(math.Log(extPrice)-math.Log(base)))
					amp, _ = ReferenceAmplitudeWithScale(cachedCount, cachedDir, atrPtr, progress, rb.Close, pivots, true)
					amp = max(amp, 0.002)
				} else {
					progress = max(0, df*(rb.Close-base), df*(extPrice-base))
					amp, _ = ReferenceAmplitudeWithScale(cachedCount, cachedDir, atrPtr, progress, rb.Close, pivots, false)
					amp = max(amp, rb.Close*0.002)
				}
				lowCap := 0.0
				highCap := math.Inf(1)
				for _, bnd := range cachedBounds {
					if bnd.Breach == "below" && bnd.Price > lowCap {
						lowCap = bnd.Price
					}
					if bnd.Breach == "above" && bnd.Price < highCap {
						highCap = bnd.Price
					}
				}
				clipTarget := func(v float64) float64 {
					return min(highCap, max(lowCap, v))
				}
				if lowCap <= rb.Close && rb.Close <= highCap && lowCap < highCap {
					if st.Phase == "2" || st.Phase == "4" || st.Phase == "B" {
						t1 := clipTarget(projectSeries(df * amp * 0.382))
						t2 := clipTarget(projectSeries(df * amp * 0.500))
						t3 := clipTarget(projectSeries(df * amp * 0.618))
						if t1 > 0 {
							st.Target1, st.HasTarget1 = t1, true
						}
						if t2 > 0 {
							st.Target2, st.HasTarget2 = t2, true
						}
						if t3 > 0 {
							st.Target3, st.HasTarget3 = t3, true
						}
					} else {
						initRatio := 1.0
						if slices.Equal(cachedCount.Labels, CorrectionLabels) {
							initRatio = 0.618
						}
						ratios := NextExtensions(progress, amp, initRatio)
						t1 := clipTarget(projectSeries(df * amp * ratios[0]))
						t2 := clipTarget(projectSeries(df * amp * ratios[1]))
						t3 := clipTarget(projectSeries(df * amp * ratios[2]))
						if t1 > 0 && !math.IsNaN(t1) {
							st.Target1, st.HasTarget1 = t1, true
						}
						if t2 > 0 && !math.IsNaN(t2) {
							st.Target2, st.HasTarget2 = t2, true
						}
						if t3 > 0 && !math.IsNaN(t3) {
							st.Target3, st.HasTarget3 = t3, true
						}
					}
				}
			}
		}

		out[i] = st
	}
	return out
}

func validSeriesBar(b RawBar, logScale bool) bool {
	if math.IsNaN(b.Open) || math.IsInf(b.Open, 0) || (logScale && b.Open < 0) {
		return false
	}
	prices := [...]float64{b.High, b.Low, b.Close}
	for _, p := range prices {
		if math.IsNaN(p) || math.IsInf(p, 0) || (logScale && p <= 0) {
			return false
		}
	}
	bodyTop := b.Close
	bodyBottom := b.Close
	if b.Open != 0 {
		bodyTop = max(b.Open, b.Close)
		bodyBottom = min(b.Open, b.Close)
	}
	return b.High >= bodyTop-1e-8 && b.Low <= bodyBottom+1e-8 && b.Low <= b.High
}

func parentDegreeOf(d Degree) Degree {
	switch d {
	case Degree1m, Degree5m, Degree15m, Degree30m:
		return Degree1H
	case Degree1H:
		return Degree4H
	case Degree4H:
		return Degree1D
	case Degree1D:
		return Degree1W
	case Degree1W:
		return Degree1M
	default:
		return Degree3M
	}
}
