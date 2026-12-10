package main

import (
	"cmp"
	"math"
	"slices"

	"candle/chanlun"
	"candle/lang"
	"candle/market"
)

const (
	chanForecastModelVersion = "forecast-2.1"
	chanForecastParamVersion = "chan-atr14-v1"
	chanAnalysisRuleVersion  = "chan-v1"
)

type chanForecastContext = chanlun.ForecastContext

type chanForecastAnalysis struct {
	Chart          chanChart
	Bias           chanBias
	LastClosedTime int64
	RuleVersion    string
	Input          *chanSnapshotInput
	Confluence     *chanConfluenceSnapshot
}

type chanForecastLevel = chanlun.ForecastLevel

type chanForecastSide = chanlun.ForecastSide

type chanTimeframeAssessment struct {
	Status           string // aligned | countertrend | mixed | unavailable
	CurrentDirection string
	HigherDirection  string
	HigherInterval   string
	AsOf             int64
	HigherAsOf       int64
	Reason           string
}

// chanForecast is a fresh conditional outlook decoupled from frozen trade-plan state.
type chanForecast struct {
	ModelVersion    string
	ParamVersion    string
	AnalysisVersion string
	Regime          chanRegime
	Timeframe       chanTimeframeAssessment
	Status          string // ready | insufficient
	Mode            string // structure | volatility | insufficient
	Context         chanForecastContext
	ReferencePrice  float64
	HasReference    bool
	ReferenceTime   int64
	ReferenceClosed bool
	LastClosedPrice float64
	HasLastClosed   bool
	LastClosedTime  int64
	StructureAsOf   int64
	AsOf            int64
	ATR             float64
	Buffer          float64
	HasATR          bool
	Direction       string // long | short | neutral
	ReasonCodes     []string
	NoticeCodes     []string
	Support         *chanForecastLevel
	Resistance      *chanForecastLevel
	Long            chanForecastSide
	Short           chanForecastSide
}

type indexedChanBar struct {
	chanForecastBar
	idx int
}

func chanPositive(v float64) bool {
	return chanlun.Positive(v)
}

func chanUniqueStrings(values []string) []string {
	return chanlun.UniqueStrings(values)
}

func blankChanForecastSide(side string) chanForecastSide {
	return chanlun.BlankForecastSide(side)
}

func chanMarketOf(symbol string) string { return analysisMarketOf(symbol) }


// splitChanBars separates completed bars from an in-progress trailing candle.
func splitChanBars(bars []market.Bar, interval string, nowMs int64, replay bool) (closed []market.Bar, forming *market.Bar) {
	return splitAnalysisBars(bars, interval, nowMs, replay)
}


func chanBarAvailableAt(b chanForecastBar, interval string) int64 {
	if b.T <= 0 {
		return math.MaxInt64
	}
	if b.Open {
		return b.T
	}
	if iv, ok := intervalOf(interval); ok {
		return barClose(b.T, iv)
	}
	return b.T
}

func validChanForecastBars(bars []chanForecastBar, ctx chanForecastContext) (valid []indexedChanBar, notices []string) {
	valid = make([]indexedChanBar, 0, len(bars))
	for idx, b := range bars {
		if !chanBarValidOHLCV(b.Bar) || (len(valid) > 0 && b.T <= valid[len(valid)-1].T) {
			notices = append(notices, "invalid-candles-excluded")
			continue
		}
		if ctx.AsOf > 0 && chanBarAvailableAt(b, ctx.Interval) > ctx.AsOf {
			notices = append(notices, "future-candles-excluded")
			continue
		}
		valid = append(valid, indexedChanBar{chanForecastBar: b, idx: idx})
	}
	return valid, chanUniqueStrings(notices)
}

func chanATR14(closed []indexedChanBar) float64 {
	if len(closed) == 0 {
		return 0
	}
	first := max(0, len(closed)-14)
	n := float64(min(14, len(closed)))
	var total float64
	for i := first; i < len(closed); i++ {
		c := closed[i]
		prev := c.O
		if i > 0 {
			prev = closed[i-1].C
		}
		tr := max(c.H-c.L, math.Abs(c.H-prev), math.Abs(c.L-prev))
		total += tr / n
	}
	return total
}

func chanConfirmedLevels(closed []indexedChanBar, chart chanChart) []chanForecastLevel {
	if len(closed) == 0 {
		return nil
	}
	byIndex := make(map[int]market.Bar, len(closed))
	for _, b := range closed {
		byIndex[b.idx] = b.Bar
	}
	lastIdx := closed[len(closed)-1].idx

	pointValid := func(p chanPoint) bool {
		b, ok := byIndex[p.i]
		return ok && chanPositive(p.price) && p.price >= b.L && p.price <= b.H
	}

	var levels []chanForecastLevel
	add := func(p chanPoint, source string, confirmedAt, activityIndex int) {
		if !pointValid(p) {
			return
		}
		if _, ok := byIndex[confirmedAt]; !ok || confirmedAt < p.i || activityIndex < lastIdx-160 {
			return
		}
		levels = append(levels, chanForecastLevel{
			Price:       p.price,
			Source:      source,
			Time:        byIndex[p.i].T,
			Index:       p.i,
			ConfirmedAt: confirmedAt,
		})
	}

	for _, f := range chart.pivots {
		if f.known > f.i {
			add(f.chanPoint, "confirmed-fractal", f.known, f.i)
		}
	}

	hasSpan := func(line chanLeg) bool {
		return line.span.low.price != 0 || line.span.high.price != 0
	}
	legRange := func(line chanLeg) (float64, float64) {
		if hasSpan(line) {
			return line.span.low.price, line.span.high.price
		}
		return min(line.from.price, line.to.price), max(line.from.price, line.to.price)
	}
	rangeValid := func(line chanLeg) bool {
		if !hasSpan(line) {
			return true
		}
		lo, hi := line.span.low, line.span.high
		if !chanPositive(lo.price) || !chanPositive(hi.price) {
			return false
		}
		if lo.price > min(line.from.price, line.to.price) || hi.price < max(line.from.price, line.to.price) {
			return false
		}
		if !pointValid(lo) || !pointValid(hi) {
			return false
		}
		return lo.i >= line.from.i && lo.i <= line.to.i && hi.i >= line.from.i && hi.i <= line.to.i
	}
	eligibleLine := func(line chanLeg) bool {
		if !line.confirmed {
			return false
		}
		if _, ok := byIndex[line.known]; !ok || line.known < line.to.i {
			return false
		}
		return pointValid(line.from) && pointValid(line.to) && rangeValid(line)
	}

	for _, line := range chart.pens {
		if !eligibleLine(line) {
			continue
		}
		add(line.from, "confirmed-stroke", line.known, line.from.i)
		add(line.to, "confirmed-stroke", line.known, line.to.i)
	}

	segments := make([]chanLeg, 0, len(chart.segments))
	for _, s := range chart.segments {
		if eligibleLine(s) {
			segments = append(segments, s)
		}
	}

	for _, center := range chart.segmentZones {
		if center.last > lastIdx || center.last < lastIdx-160 || !(center.low < center.high) {
			continue
		}
		var group []chanLeg
		for _, s := range segments {
			if s.from.i >= center.first && s.to.i <= center.last {
				group = append(group, s)
			}
		}
		if len(group) < 3 || group[0].from.i != center.first || group[len(group)-1].to.i != center.last {
			continue
		}
		validGroup := true
		for i, line := range group {
			if line.from.i >= line.to.i || line.from.price == line.to.price {
				validGroup = false
				break
			}
			if i > 0 {
				prev := group[i-1]
				prevUp := prev.to.price > prev.from.price
				curUp := line.to.price > line.from.price
				if prevUp == curUp || prev.to.i != line.from.i || prev.to.price != line.from.price {
					validGroup = false
					break
				}
			}
		}
		if !validGroup {
			continue
		}
		lo := math.Inf(-1)
		hi := math.Inf(1)
		for _, s := range group[:3] {
			rlo, rhi := legRange(s)
			lo = max(lo, rlo)
			hi = min(hi, rhi)
		}
		if lo != center.low || hi != center.high {
			continue
		}
		disjoint := false
		for _, s := range group[3:] {
			rlo, rhi := legRange(s)
			if rlo > hi || rhi < lo {
				disjoint = true
				break
			}
		}
		if disjoint {
			continue
		}
		known := 0
		for _, s := range group {
			known = max(known, s.known)
		}
		for _, price := range []float64{lo, hi} {
			var best chanPoint
			found := false
			for _, s := range group {
				pts := []chanPoint{s.from, s.to}
				if hasSpan(s) {
					pts = append(pts, s.span.low, s.span.high)
				}
				for _, p := range pts {
					if p.price == price && (!found || p.i > best.i) {
						best = p
						found = true
					}
				}
			}
			if found {
				add(best, "confirmed-center", known, center.last)
			}
		}
	}

	pref := map[string]int{
		"confirmed-center":  0,
		"confirmed-stroke":  1,
		"confirmed-fractal": 2,
		"atr-reference":     3,
	}
	slices.SortFunc(levels, func(a, b chanForecastLevel) int {
		return cmp.Or(cmp.Compare(pref[a.Source], pref[b.Source]), cmp.Compare(b.Index, a.Index))
	})
	dedup := make([]chanForecastLevel, 0, len(levels))
	for _, lv := range levels {
		if !slices.ContainsFunc(dedup, func(prev chanForecastLevel) bool { return prev.Price == lv.Price }) {
			dedup = append(dedup, lv)
		}
	}
	return dedup
}

func estimatedChanLevel(price float64) chanForecastLevel {
	return chanlun.EstimatedLevel(price)
}

func chanForecastReadySide(side string, price, vol float64, direction string, support, resistance chanForecastLevel, levels []chanForecastLevel, ctx chanForecastContext) chanForecastSide {
	return chanlun.ForecastReadySide(side, price, vol, direction, support, resistance, levels, ctx)
}

func validChanForecastGeometry(s chanForecastSide) bool {
	return chanlun.ValidForecastGeometry(s)
}

func chanMatchesInput(input *chanSnapshotInput, ctx chanForecastContext, closed []indexedChanBar) bool {
	if input == nil {
		return true
	}
	if len(closed) == 0 || !input.HasLastBar {
		return false
	}
	last := closed[len(closed)-1].Bar
	if input.HistoryHash!=0{
		rows:=make([]market.Bar,len(closed))
		for i,b:=range closed{rows[i]=b.Bar}
		if chanBarsHash(rows)!=input.HistoryHash{return false}
	}
	return input.Market == ctx.Market &&
		input.Interval == ctx.Interval &&
		(input.Symbol == "" || input.Symbol == ctx.Symbol) &&
		(input.Source == "" || input.Source == ctx.Source) &&
		(input.Adjustment == "" || input.Adjustment == ctx.Adjustment) &&
		input.Count == len(closed) &&
		input.FirstTime == closed[0].T &&
		last == input.LastBar
}

func chanDirString(dir int) string {
	switch {
	case dir > 0:
		return "long"
	case dir < 0:
		return "short"
	default:
		return "neutral"
	}
}

func assessChanTimeframes(analysis chanForecastAnalysis, ctx chanForecastContext, asOf int64, currentDir string, currentReady bool) chanTimeframeAssessment {
	expected := chanHigherInterval(ctx.Market, ctx.Symbol, ctx.Interval)
	base := chanTimeframeAssessment{
		Status:           "unavailable",
		CurrentDirection: currentDir,
		HigherInterval:   expected,
		AsOf:             asOf,
		Reason:           "current-unavailable",
	}
	if !currentReady || asOf <= 0 {
		return base
	}
	if expected == "" {
		base.Reason = "no-higher-timeframe"
		return base
	}
	c := analysis.Confluence
	if c == nil {
		base.Reason = "higher-unavailable"
		return base
	}
	if c.AsOf != asOf {
		base.Reason = "snapshot-mismatch"
		return base
	}
	higher := c.Higher
	if higher.Status != "ready" || higher.AsOf <= 0 || higher.Bars < 35 {
		base.Reason = "higher-unavailable"
		return base
	}
	if higher.Interval != expected {
		base.Reason = "interval-mismatch"
		return base
	}
	if higher.AsOf > asOf {
		base.Reason = "future-higher"
		return base
	}
	higherDir := chanDirString(higher.Direction)
	status := "countertrend"
	if currentDir == "neutral" || higherDir == "neutral" {
		status = "mixed"
	} else if currentDir == higherDir {
		status = "aligned"
	}
	return chanTimeframeAssessment{
		Status:           status,
		CurrentDirection: currentDir,
		HigherDirection:  higherDir,
		HigherInterval:   expected,
		AsOf:             asOf,
		HigherAsOf:       higher.AsOf,
		Reason:           "ready",
	}
}

// buildChanForecast builds an independent forward market outlook from the supplied
// reference bar and confirmed structure only. It never reads chanPlan state.
func buildChanForecast(candles []chanForecastBar, analysis chanForecastAnalysis, ctx chanForecastContext) chanForecast {
	bars, notices := validChanForecastBars(candles, ctx)
	var closed []indexedChanBar
	for _, b := range bars {
		if !b.Open {
			closed = append(closed, b)
		}
	}

	var structureAsOf int64
	if len(closed) > 0 {
		structureAsOf = chanBarAvailableAt(closed[len(closed)-1].chanForecastBar, ctx.Interval)
	}

	result := chanForecast{
		ModelVersion:    chanForecastModelVersion,
		ParamVersion:    chanForecastParamVersion,
		AnalysisVersion: cmp.Or(analysis.RuleVersion, chanAnalysisRuleVersion),
		Status:          "insufficient",
		Mode:            "insufficient",
		Context:         ctx,
		ReferenceClosed: true,
		StructureAsOf:   structureAsOf,
		Direction:       "neutral",
		ReasonCodes:     []string{"history-insufficient"},
		NoticeCodes:     notices,
		Long:            blankChanForecastSide("long"),
		Short:           blankChanForecastSide("short"),
	}

	if len(bars) > 0 {
		ref := bars[len(bars)-1]
		result.ReferencePrice = ref.C
		result.HasReference = true
		result.ReferenceTime = ref.T
		result.ReferenceClosed = !ref.Open
	}
	if len(closed) > 0 {
		last := closed[len(closed)-1]
		result.LastClosedPrice = last.C
		result.HasLastClosed = true
		result.LastClosedTime = last.T
	}

	switch {
	case ctx.AsOf > 0:
		result.AsOf = ctx.AsOf
	case len(bars) > 0:
		ref := bars[len(bars)-1]
		if ref.Open {
			result.AsOf = ref.T
		} else {
			result.AsOf = cmp.Or(structureAsOf, ref.T)
		}
	}

	closedInput := make([]chanForecastBar, len(closed))
	for i, b := range closed {
		closedInput[i] = b.chanForecastBar
	}
	result.Regime = evaluateChanRegime(closedInput, result.AsOf)
	result.Timeframe = assessChanTimeframes(analysis, ctx, structureAsOf, "neutral", false)

	if len(bars) > 0 && bars[len(bars)-1].Open {
		result.NoticeCodes = append(result.NoticeCodes, "live-reference")
	}
	if ctx.Market == "cn" {
		result.NoticeCodes = append(result.NoticeCodes, "cn-short-restricted")
	}
	if len(bars) == 0 || len(closed) < 14 {
		result.NoticeCodes = chanUniqueStrings(append(result.NoticeCodes, "short-history"))
		return result
	}

	price := bars[len(bars)-1].C
	atr := chanATR14(closed)
	vol := max(price*0.002, min(atr, price*0.08))
	if !chanPositive(vol) || math.IsNaN(atr) || math.IsInf(atr, 0) {
		result.NoticeCodes = chanUniqueStrings(result.NoticeCodes)
		return result
	}
	result.ATR = atr
	result.Buffer = vol
	result.HasATR = true
	if vol != atr {
		result.NoticeCodes = append(result.NoticeCodes, "bounded-volatility")
	}

	lastClosed := closed[len(closed)-1]
	analysisMatches := analysis.LastClosedTime == lastClosed.T && chanMatchesInput(analysis.Input, ctx, closed)
	if !analysisMatches {
		result.NoticeCodes = append(result.NoticeCodes, "analysis-prefix-mismatch")
	}

	var levels []chanForecastLevel
	if analysisMatches {
		levels = chanConfirmedLevels(closed, analysis.Chart)
	}

	var support, resistance chanForecastLevel
	var hasSupport, hasResistance bool
	for _, lv := range levels {
		dist := math.Abs(lv.Price - price)
		if dist < vol*0.15 || dist > vol*3 {
			continue
		}
		if lv.Price < price && (!hasSupport || lv.Price > support.Price) {
			support = lv
			hasSupport = true
		}
		if lv.Price > price && (!hasResistance || lv.Price < resistance.Price) {
			resistance = lv
			hasResistance = true
		}
	}
	if !hasSupport {
		support = estimatedChanLevel(price - vol)
	}
	if !hasResistance {
		resistance = estimatedChanLevel(price + vol)
	}
	result.Support = new(support)
	result.Resistance = new(resistance)
	if support.Estimated && resistance.Estimated {
		result.Mode = "volatility"
		result.NoticeCodes = append(result.NoticeCodes, "volatility-reference")
	} else {
		result.Mode = "structure"
	}

	longBias := analysis.Bias.Long
	shortBias := 100 - longBias
	validBias := (analysis.Bias.Samples > 0 || analysis.Bias.Long > 0) && longBias >= 0 && longBias <= 100 && shortBias >= 0 && shortBias <= 100
	direction := "neutral"
	var reasons []string
	switch {
	case result.Mode != "structure":
		reasons = append(reasons, "structure-insufficient")
	case len(closed) < 35 || !analysisMatches || !validBias:
		reasons = append(reasons, "direction-unavailable")
	case longBias >= 60:
		direction = "long"
		reasons = append(reasons, "bias-long")
	case shortBias >= 60:
		direction = "short"
		reasons = append(reasons, "bias-short")
	default:
		reasons = append(reasons, "balanced")
	}

	currentReady := result.Mode == "structure" && len(closed) >= 35 && analysisMatches && validBias
	result.Timeframe = assessChanTimeframes(analysis, ctx, structureAsOf, direction, currentReady)
	confluence := analysis.Confluence
	if confluence != nil && confluence.Input != nil && result.Timeframe.Status != "unavailable" && !chanMatchesInput(confluence.Input, ctx, closed) {
		result.Timeframe = chanTimeframeAssessment{
			Status:           "unavailable",
			CurrentDirection: direction,
			HigherInterval:   result.Timeframe.HigherInterval,
			AsOf:             result.Timeframe.AsOf,
			Reason:           "snapshot-mismatch",
		}
	}

	if direction != "neutral" && confluence != nil && result.Timeframe.Status != "unavailable" {
		sideStatus := confluence.LongStatus
		if direction == "short" {
			sideStatus = confluence.ShortStatus
		}
		if sideStatus == "opposed" && result.Timeframe.Status == "countertrend" {
			direction = "neutral"
			reasons = append(reasons, "confluence-opposed")
		} else if sideStatus == "aligned" && result.Timeframe.Status == "aligned" {
			reasons = append(reasons, "confluence-aligned")
		}
	}

	longSide := chanForecastReadySide("long", price, vol, direction, support, resistance, levels, ctx)
	shortSide := chanForecastReadySide("short", price, vol, direction, support, resistance, levels, ctx)
	if !validChanForecastGeometry(longSide) || !validChanForecastGeometry(shortSide) {
		result.Mode = "insufficient"
		result.ReasonCodes = []string{"history-insufficient"}
		result.NoticeCodes = chanUniqueStrings(result.NoticeCodes)
		return result
	}

	if longSide.Targets[0].Estimated || longSide.Targets[1].Estimated || shortSide.Targets[0].Estimated || shortSide.Targets[1].Estimated {
		result.NoticeCodes = append(result.NoticeCodes, "estimated-targets")
	}
	result.Status = "ready"
	result.Direction = direction
	result.ReasonCodes = reasons
	result.Long = longSide
	result.Short = shortSide
	result.NoticeCodes = chanUniqueStrings(result.NoticeCodes)
	return result
}

// Bilingual display helpers for the forecast panel and chart.

func chanForecastPeriodLabel(interval string) string {
	switch interval {
	case "1m":
		return lang.T("1分钟")
	case "5m":
		return lang.T("5分钟")
	case "15m":
		return lang.T("15分钟")
	case "30m":
		return lang.T("30分钟")
	case "1h":
		return lang.T("1小时|预判")
	case "4h":
		return lang.T("4小时|预判")
	case "1d":
		return lang.T("日线|预判")
	case "1w":
		return lang.T("周线|预判")
	case "1M":
		return lang.T("月线|预判")
	default:
		if iv, ok := intervalOf(interval); ok {
			return iv.name()
		}
		return interval
	}
}

func chanForecastTimeframeLabel(interval, direction string) string {
	period := chanForecastPeriodLabel(interval)
	switch direction {
	case "long":
		return lang.F("%s偏多", period)
	case "short":
		return lang.F("%s偏空", period)
	default:
		return lang.F("%s方向待明", period)
	}
}

func chanForecastTitleParts(f chanForecast, dataFresh bool) (selected, higher string) {
	if !dataFresh {
		return lang.T("数据待更新 · 暂不提供新预判"), ""
	}
	if f.Status != "ready" {
		return lang.F("%s数据不足", chanForecastPeriodLabel(f.Context.Interval)), ""
	}
	current := chanForecastTimeframeLabel(f.Context.Interval, f.Direction)
	tf := f.Timeframe
	if f.Direction == "neutral" || tf.Status == "unavailable" || tf.CurrentDirection != f.Direction || tf.HigherInterval == "" || tf.HigherDirection == "" {
		return current, ""
	}
	return current, chanForecastTimeframeLabel(tf.HigherInterval, tf.HigherDirection)
}

func chanForecastTitle(f chanForecast, dataFresh bool) string {
	selected, higher := chanForecastTitleParts(f, dataFresh)
	if higher == "" {
		return selected
	}
	return selected + " · " + higher
}

func chanForecastSummary(f chanForecast, dataFresh bool) string {
	if !dataFresh {
		return lang.T("行情恢复后继续跟踪冻结方案。")
	}
	if f.Status != "ready" {
		return lang.T("已完成K线不足，暂不生成操作价位。")
	}
	if f.Mode == "volatility" {
		return lang.T("已确认结构不足，先观察波动参考支撑与阻力。")
	}
	if f.Direction == "neutral" {
		return lang.T("当前方向不明确，先观察支撑与阻力。")
	}
	explanation := lang.F("入场区间、止损和止盈按%s计算。", chanForecastPeriodLabel(f.Context.Interval))
	if f.Timeframe.Status != "unavailable" {
		return explanation
	}
	if f.Timeframe.Reason == "no-higher-timeframe" {
		return explanation + " " + lang.T("未提供更大周期。")
	}
	return explanation + " " + lang.T("更大周期暂不可用。")
}

func chanForecastKindText(side chanForecastSide) string {
	switch side.Kind {
	case "breakout":
		return lang.T("突破后做多")
	case "pullback":
		return lang.T("回踩后做多")
	case "rebound":
		return lang.T("反弹后做空")
	default:
		return lang.T("跌破后做空")
	}
}

func chanForecastConditionText(side chanForecastSide, format func(float64) string) string {
	trigger := format(side.TriggerPrice)
	switch side.TriggerRule {
	case "touch-then-close-above":
		return lang.F("入场条件：先回踩入场区间，随后本周期K线结束价在区间内站上 %s。", trigger)
	case "touch-then-close-below":
		return lang.F("入场条件：先反弹至入场区间，随后本周期K线结束价在区间内跌回 %s 或以下。", trigger)
	case "close-above":
		return lang.F("入场条件：本周期K线结束价突破 %s，且仍在入场区间内；区间外不追价。", trigger)
	default:
		return lang.F("入场条件：本周期K线结束价跌破 %s，且仍在入场区间内；区间外不追价。", trigger)
	}
}

func chanForecastTargetLabel(index int, estimated bool) string {
	if index == 0 {
		if estimated {
			return lang.T("第一止盈（估算）")
		}
		return lang.T("第一止盈")
	}
	if estimated {
		return lang.T("第二止盈（估算）")
	}
	return lang.T("第二止盈")
}

func chanForecastRegimeText(r chanRegime) string {
	if r.Status != "ready" {
		return lang.T("历史不足，暂未分类")
	}
	switch r.State {
	case "trend":
		switch r.Direction {
		case "long":
			return lang.T("上行趋势")
		case "short":
			return lang.T("下行趋势")
		default:
			return lang.T("趋势行情")
		}
	case "range":
		return lang.T("区间震荡")
	case "volatile":
		return lang.T("高波动")
	default:
		return lang.T("趋势过渡")
	}
}

func chanForecastHigherText(f chanForecast) string {
	tf := f.Timeframe
	if tf.Status == "unavailable" {
		if tf.Reason == "no-higher-timeframe" {
			return lang.T("未提供更大周期")
		}
		return lang.T("暂无可用的同一时点数据")
	}
	switch tf.HigherDirection {
	case "long":
		return lang.T("偏多")
	case "short":
		return lang.T("偏空")
	default:
		return lang.T("方向尚不明确")
	}
}
