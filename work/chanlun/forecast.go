package chanlun

import (
	"cmp"
	"math"
	"slices"

	analysisinput "candle/analysis"
	"candle/market"
)

const (
	ForecastModelVersion = "forecast-2.1"
	ForecastParamVersion = "chan-atr14-v1"
	AnalysisRuleVersion  = "chan-v1"
)

type ForecastAnalysis struct {
	Chart          Chart
	Bias           Bias
	LastClosedTime int64
	RuleVersion    string
	Input          *SnapshotInput
	Confluence     *ConfluenceSnapshot
}

type TimeframeAssessment struct {
	Status           string // aligned | countertrend | mixed | unavailable
	CurrentDirection string
	HigherDirection  string
	HigherInterval   string
	AsOf             int64
	HigherAsOf       int64
	Reason           string
}

// Forecast is a fresh conditional outlook decoupled from frozen trade-plan state.
type Forecast struct {
	ModelVersion    string
	ParamVersion    string
	AnalysisVersion string
	Regime          Regime
	Timeframe       TimeframeAssessment
	Status          string // ready | insufficient
	Mode            string // structure | volatility | insufficient
	Context         ForecastContext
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
	Support         *ForecastLevel
	Resistance      *ForecastLevel
	Long            ForecastSide
	Short           ForecastSide
}

type indexedChanBar struct {
	ForecastBar
	idx int
}


// BuildForecast uses the caller's bar availability policy to preserve exchange
// calendar semantics. All decision, prefix and structure rules live here.
func validChanForecastBars(bars []ForecastBar, ctx ForecastContext, availableAt func(ForecastBar, string) int64) (valid []indexedChanBar, notices []string) {
	valid = make([]indexedChanBar, 0, len(bars))
	for idx, b := range bars {
		if !BarValidOHLCV(b.Bar) || (len(valid) > 0 && b.T <= valid[len(valid)-1].T) {
			notices = append(notices, "invalid-candles-excluded")
			continue
		}
		if ctx.AsOf > 0 && availableAt(b, ctx.Interval) > ctx.AsOf {
			notices = append(notices, "future-candles-excluded")
			continue
		}
		valid = append(valid, indexedChanBar{ForecastBar: b, idx: idx})
	}
	return valid, UniqueStrings(notices)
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

func chanConfirmedLevels(closed []indexedChanBar, chart Chart) []ForecastLevel {
	if len(closed) == 0 {
		return nil
	}
	byIndex := make(map[int]market.Bar, len(closed))
	for _, b := range closed {
		byIndex[b.idx] = b.Bar
	}
	lastIdx := closed[len(closed)-1].idx

	pointValid := func(p Point) bool {
		b, ok := byIndex[p.Index]
		return ok && Positive(p.Price) && p.Price >= b.L && p.Price <= b.H
	}

	var levels []ForecastLevel
	add := func(p Point, source string, confirmedAt, activityIndex int) {
		if !pointValid(p) {
			return
		}
		if _, ok := byIndex[confirmedAt]; !ok || confirmedAt < p.Index || activityIndex < lastIdx-160 {
			return
		}
		levels = append(levels, ForecastLevel{
			Price:       p.Price,
			Source:      source,
			Time:        byIndex[p.Index].T,
			Index:       p.Index,
			ConfirmedAt: confirmedAt,
		})
	}

	for _, f := range chart.Pivots {
		if f.Known > f.Index {
			add(f.Point, "confirmed-fractal", f.Known, f.Index)
		}
	}

	hasSpan := func(line Leg) bool {
		return line.Span.Low.Price != 0 || line.Span.High.Price != 0
	}
	legRange := func(line Leg) (float64, float64) {
		if hasSpan(line) {
			return line.Span.Low.Price, line.Span.High.Price
		}
		return min(line.From.Price, line.To.Price), max(line.From.Price, line.To.Price)
	}
	rangeValid := func(line Leg) bool {
		if !hasSpan(line) {
			return true
		}
		lo, hi := line.Span.Low, line.Span.High
		if !Positive(lo.Price) || !Positive(hi.Price) {
			return false
		}
		if lo.Price > min(line.From.Price, line.To.Price) || hi.Price < max(line.From.Price, line.To.Price) {
			return false
		}
		if !pointValid(lo) || !pointValid(hi) {
			return false
		}
		return lo.Index >= line.From.Index && lo.Index <= line.To.Index && hi.Index >= line.From.Index && hi.Index <= line.To.Index
	}
	eligibleLine := func(line Leg) bool {
		if !line.Confirmed {
			return false
		}
		if _, ok := byIndex[line.Known]; !ok || line.Known < line.To.Index {
			return false
		}
		return pointValid(line.From) && pointValid(line.To) && rangeValid(line)
	}

	for _, line := range chart.Pens {
		if !eligibleLine(line) {
			continue
		}
		add(line.From, "confirmed-stroke", line.Known, line.From.Index)
		add(line.To, "confirmed-stroke", line.Known, line.To.Index)
	}

	segments := make([]Leg, 0, len(chart.Segments))
	for _, s := range chart.Segments {
		if eligibleLine(s) {
			segments = append(segments, s)
		}
	}

	for _, center := range chart.SegmentZones {
		if center.Last > lastIdx || center.Last < lastIdx-160 || !(center.Low < center.High) {
			continue
		}
		var group []Leg
		for _, s := range segments {
			if s.From.Index >= center.First && s.To.Index <= center.Last {
				group = append(group, s)
			}
		}
		if len(group) < 3 || group[0].From.Index != center.First || group[len(group)-1].To.Index != center.Last {
			continue
		}
		validGroup := true
		for i, line := range group {
			if line.From.Index >= line.To.Index || line.From.Price == line.To.Price {
				validGroup = false
				break
			}
			if i > 0 {
				prev := group[i-1]
				prevUp := prev.To.Price > prev.From.Price
				curUp := line.To.Price > line.From.Price
				if prevUp == curUp || prev.To.Index != line.From.Index || prev.To.Price != line.From.Price {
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
		if lo != center.Low || hi != center.High {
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
			known = max(known, s.Known)
		}
		for _, price := range []float64{lo, hi} {
			var best Point
			found := false
			for _, s := range group {
				pts := []Point{s.From, s.To}
				if hasSpan(s) {
					pts = append(pts, s.Span.Low, s.Span.High)
				}
				for _, p := range pts {
					if p.Price == price && (!found || p.Index > best.Index) {
						best = p
						found = true
					}
				}
			}
			if found {
				add(best, "confirmed-center", known, center.Last)
			}
		}
	}

	pref := map[string]int{
		"confirmed-center":  0,
		"confirmed-stroke":  1,
		"confirmed-fractal": 2,
		"atr-reference":     3,
	}
	slices.SortFunc(levels, func(a, b ForecastLevel) int {
		return cmp.Or(cmp.Compare(pref[a.Source], pref[b.Source]), cmp.Compare(b.Index, a.Index))
	})
	dedup := make([]ForecastLevel, 0, len(levels))
	for _, lv := range levels {
		if !slices.ContainsFunc(dedup, func(prev ForecastLevel) bool { return prev.Price == lv.Price }) {
			dedup = append(dedup, lv)
		}
	}
	return dedup
}

func chanMatchesInput(input *SnapshotInput, ctx ForecastContext, closed []indexedChanBar) bool {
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
		if analysisinput.BarsHash(rows)!=input.HistoryHash{return false}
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

func assessChanTimeframes(analysis ForecastAnalysis, ctx ForecastContext, asOf int64, currentDir string, currentReady bool) TimeframeAssessment {
	expected := HigherInterval(ctx.Market, ctx.Symbol, ctx.Interval)
	base := TimeframeAssessment{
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
	return TimeframeAssessment{
		Status:           status,
		CurrentDirection: currentDir,
		HigherDirection:  higherDir,
		HigherInterval:   expected,
		AsOf:             asOf,
		HigherAsOf:       higher.AsOf,
		Reason:           "ready",
	}
}

func BuildForecast(candles []ForecastBar, analysis ForecastAnalysis, ctx ForecastContext, availableAt func(ForecastBar, string) int64) Forecast {
	bars, notices := validChanForecastBars(candles, ctx, availableAt)
	var closed []indexedChanBar
	for _, b := range bars {
		if !b.Open {
			closed = append(closed, b)
		}
	}

	var structureAsOf int64
	if len(closed) > 0 {
		structureAsOf = availableAt(closed[len(closed)-1].ForecastBar, ctx.Interval)
	}

	result := Forecast{
		ModelVersion:    ForecastModelVersion,
		ParamVersion:    ForecastParamVersion,
		AnalysisVersion: cmp.Or(analysis.RuleVersion, AnalysisRuleVersion),
		Status:          "insufficient",
		Mode:            "insufficient",
		Context:         ctx,
		ReferenceClosed: true,
		StructureAsOf:   structureAsOf,
		Direction:       "neutral",
		ReasonCodes:     []string{"history-insufficient"},
		NoticeCodes:     notices,
		Long:            BlankForecastSide("long"),
		Short:           BlankForecastSide("short"),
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

	closedInput := make([]ForecastBar, len(closed))
	for i, b := range closed {
		closedInput[i] = b.ForecastBar
	}
	result.Regime = EvaluateRegime(closedInput, result.AsOf)
	result.Timeframe = assessChanTimeframes(analysis, ctx, structureAsOf, "neutral", false)

	if len(bars) > 0 && bars[len(bars)-1].Open {
		result.NoticeCodes = append(result.NoticeCodes, "live-reference")
	}
	if ctx.Market == "cn" {
		result.NoticeCodes = append(result.NoticeCodes, "cn-short-restricted")
	}
	if len(bars) == 0 || len(closed) < 14 {
		result.NoticeCodes = UniqueStrings(append(result.NoticeCodes, "short-history"))
		return result
	}

	price := bars[len(bars)-1].C
	atr := chanATR14(closed)
	vol := max(price*0.002, min(atr, price*0.08))
	if !Positive(vol) || math.IsNaN(atr) || math.IsInf(atr, 0) {
		result.NoticeCodes = UniqueStrings(result.NoticeCodes)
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

	var levels []ForecastLevel
	if analysisMatches {
		levels = chanConfirmedLevels(closed, analysis.Chart)
	}

	var support, resistance ForecastLevel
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
		support = EstimatedLevel(price - vol)
	}
	if !hasResistance {
		resistance = EstimatedLevel(price + vol)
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
		result.Timeframe = TimeframeAssessment{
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

	longSide := ForecastReadySide("long", price, vol, direction, support, resistance, levels, ctx)
	shortSide := ForecastReadySide("short", price, vol, direction, support, resistance, levels, ctx)
	if !ValidForecastGeometry(longSide) || !ValidForecastGeometry(shortSide) {
		result.Mode = "insufficient"
		result.ReasonCodes = []string{"history-insufficient"}
		result.NoticeCodes = UniqueStrings(result.NoticeCodes)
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
	result.NoticeCodes = UniqueStrings(result.NoticeCodes)
	return result
}
