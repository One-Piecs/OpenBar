package wave

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
)

var (
	scenarioNames = [3]string{"正常顺势走（主看）", "走强加速 / 横盘磨人", "破位走坏（认错重看）"}
	scenarioCodes = [3]string{"normal", "alternate", "invalidation"}
	scenarioExts  = []float64{0.618, 1.0, 1.618, 2.0, 2.618, 3.618, 4.236, 5.236, 6.854}
	traceIndices  = [5]int{1, 3, 6, 8, 10}
)

const phi = 1.618033988749895

// Waiting builds the default 3 hidden waiting scenarios.
func Waiting(reason, impact string) []Scenario {
	if impact == "" {
		impact = "等大一级走势更清楚，再往下看。"
	}
	out := make([]Scenario, 3)
	for i := 0; i < 3; i++ {
		out[i] = Scenario{
			ID:           i + 1,
			Code:         scenarioCodes[i],
			Name:         scenarioNames[i],
			Visible:      false,
			Trigger:      reason,
			ParentImpact: impact,
			Points:       []ScenarioPoint{},
			DataStatus:   "waiting",
		}
	}
	return out
}

// ReferenceAmplitude selects the reference wave excursion scale for target extensions.
func ReferenceAmplitude(count Count, direction int, atr *float64, progress, price float64, pivots []Pivot) (float64, string) {
	return ReferenceAmplitudeWithScale(count, direction, atr, progress, price, pivots, false)
}

// ReferenceAmplitudeWithScale selects reference wave excursion scale in linear or log-price units.
func ReferenceAmplitudeWithScale(count Count, direction int, atr *float64, progress, price float64, pivots []Pivot, logScale bool) (float64, string) {
	points := count.Points
	minFloor := price * 0.002
	if logScale {
		minFloor = 0.002
	}
	if len(points) == 1 {
		atr2 := 0.0
		if atr != nil {
			atr2 = 2 * (*atr)
		}
		return max(progress, atr2, minFloor), "anchor_progress_or_two_atr"
	}
	if slices.Equal(count.Labels, ImpulseLabels) && direction == count.Direction && count.Done() >= 1 {
		i := count.Done()
		if i%2 == 0 {
			i--
		}
		return math.Abs(priceDelta(points[i].Price, points[i-1].Price, logScale)), "completed_impulse"
	}
	lastTime := points[len(points)-1].Time
	swing := points[max(0, len(points)-2):]
	for j := len(pivots) - 1; j >= 1; j-- {
		if pivots[j].Time <= lastTime {
			swing = pivots[j-1 : j+1]
			break
		}
	}
	if len(swing) < 2 {
		return minFloor, "confirmed_swing"
	}
	return math.Abs(priceDelta(swing[1].Price, swing[0].Price, logScale)), "confirmed_swing"
}

// NextExtensions returns the next 3 Fibonacci extension ratios strictly exceeding current progress.
func NextExtensions(progress, amplitude, initialRatio float64) []float64 {
	var multiples []float64
	for _, r := range scenarioExts {
		if r >= initialRatio && r*amplitude > progress {
			multiples = append(multiples, r)
		}
	}
	tier := scenarioExts[len(scenarioExts)-1]
	for len(multiples) < 3 {
		tier *= phi
		if tier*amplitude > progress {
			multiples = append(multiples, tier)
		}
	}
	return multiples[:3]
}

// Projections computes the three conditional forward scenarios with structural clipping.
func Projections(
	lastTime string,
	price float64,
	dates []string,
	count Count,
	active *ActiveWave,
	bounds []Boundary,
	atr *float64,
	parent *ParentContext,
	breach *BreachInfo,
	conflict string,
	observedExtreme *float64,
	pivots []Pivot,
	transition string,
	availableSince string,
) []Scenario {
	return ProjectionsWithScale(
		lastTime, price, dates, count, active, bounds, atr, parent,
		breach, conflict, observedExtreme, pivots, transition, availableSince, false,
	)
}

// ProjectionsWithScale computes the three conditional forward scenarios in linear or log-price space.
func ProjectionsWithScale(
	lastTime string,
	price float64,
	dates []string,
	count Count,
	active *ActiveWave,
	bounds []Boundary,
	atr *float64,
	parent *ParentContext,
	breach *BreachInfo,
	conflict string,
	observedExtreme *float64,
	pivots []Pivot,
	transition string,
	availableSince string,
	logScale bool,
) []Scenario {
	waitReason := conflict
	if waitReason == "" {
		waitReason = "等收盘后出现新的转折点再看。"
	}
	result := Waiting(waitReason, "")
	if transition != "" {
		for i := range result {
			result[i].ParentImpact = transition
		}
	}
	if len(bounds) == 0 || len(dates) < 11 || active == nil || len(count.Points) == 0 {
		return result
	}

	d := active.Direction
	df := float64(d)
	points := count.Points
	base := points[len(points)-1].Price
	obsExt := price
	if observedExtreme != nil {
		obsExt = *observedExtreme
	}
	useLog := logScale && price > 0 && base > 0 && obsExt > 0
	project := func(anchor, offset float64) float64 {
		if useLog && anchor > 0 {
			if offset > 20 {
				offset = 20
			} else if offset < -20 {
				offset = -20
			}
			return anchor * math.Exp(offset)
		}
		return anchor + offset
	}

	var progress, extreme, amp float64
	var refSource string
	if useLog {
		progress = max(0, df*(math.Log(price)-math.Log(base)), df*(math.Log(obsExt)-math.Log(base)))
		extreme = project(base, df*progress)
		amp, refSource = ReferenceAmplitudeWithScale(count, d, atr, progress, price, pivots, true)
		amp = max(amp, 0.002)
	} else {
		progress = max(0, df*(price-base), df*(obsExt-base))
		extreme = base + df*progress
		amp, refSource = ReferenceAmplitudeWithScale(count, d, atr, progress, price, pivots, false)
		amp = max(amp, price*0.002)
	}

	low := 0.0
	high := math.Inf(1)
	var directional []Boundary
	wantDirBreach := "above"
	if d > 0 {
		wantDirBreach = "below"
	}
	for _, b := range bounds {
		if b.Breach == "below" && b.Price > low {
			low = b.Price
		}
		if b.Breach == "above" && b.Price < high {
			high = b.Price
		}
		if b.Breach == wantDirBreach {
			directional = append(directional, b)
		}
	}
	ordinary := bounds[0]
	if len(directional) > 0 {
		ordinary = directional[0]
		for _, b := range directional[1:] {
			if math.Abs(price-b.Price) < math.Abs(price-ordinary.Price) {
				ordinary = b
			}
		}
	}
	primary := ordinary
	if breach != nil {
		for _, b := range bounds {
			if b.Level == breach.Level && b.Price == breach.Price {
				primary = b
				break
			}
		}
	}
	impact := "这个大周期先按原来的走势看，等收盘确认下一处转折。"
	if parent != nil {
		impact = fmt.Sprintf("大一级%s先按原来的走势看。等当前周期收盘确认下一处转折。", parent.Level.NameCN())
	}

	clip := func(v float64) float64 {
		return min(high, max(low, v))
	}

	type pathStep struct {
		slotIdx int
		val     float64
	}
	buildTrace := func(steps []pathStep) []ScenarioPoint {
		pts := make([]ScenarioPoint, 0, len(steps)+1)
		pts = append(pts, ScenarioPoint{Time: lastTime, Value: price})
		for _, st := range steps {
			pts = append(pts, ScenarioPoint{Time: dates[traceIndices[st.slotIdx]], Value: st.val})
		}
		return pts
	}

	publish := func(index int, route string, targetA, targetB float64, steps []pathStep, bound Boundary, scenDir int) {
		item := &result[index]
		minV := min(targetA, targetB)
		for _, st := range steps {
			if st.val < minV {
				minV = st.val
			}
		}
		if minV <= 0 {
			item.Trigger = "眼下的涨跌幅还推不出合适的目标价，先等一等。"
			return
		}
		t := [2]float64{min(targetA, targetB), max(targetA, targetB)}
		bCopy := bound
		imp := impact
		if transition != "" {
			imp = transition + " " + impact
		}
		item.Visible = true
		item.Route = route
		item.Direction = scenDir
		item.Targets = &t
		item.Invalidation = &bCopy
		item.ParentImpact = imp
		item.Points = buildTrace(steps)
		item.GeneratedAt = lastTime
		item.AvailableSince = availableSince
		item.DataStatus = "ready"
	}

	if breach == nil && conflict == "" && low <= price && price <= high && low < high {
		corrective := active.Label == "2" || active.Label == "4" || active.Label == "B"
		if corrective {
			retrA := clip(project(base, df*amp*0.382))
			retrB := clip(project(base, df*amp*0.500))
			alt := clip(project(base, df*amp*0.618))
			standard := clip((retrA + retrB) / 2)
			if useLog && retrA > 0 && retrB > 0 {
				standard = clip(math.Sqrt(retrA * retrB))
			}
			resumed := clip(project(standard, -df*amp))
			altResumed := clip(project(alt, -df*amp*0.618))
			publish(0, "pullback", retrA, retrB, []pathStep{{1, standard}, {4, resumed}}, primary, d)
			publish(1, "deep_pullback", clip(project(alt, -df*amp*0.118)), alt, []pathStep{{1, standard}, {2, alt}, {4, altResumed}}, primary, d)
		} else {
			initRatio := 1.0
			if slices.Equal(count.Labels, CorrectionLabels) {
				initRatio = 0.618
			}
			ratios := NextExtensions(progress, amp, initRatio)
			rawNear := project(base, df*amp*ratios[0])
			rawFar := project(base, df*amp*ratios[1])
			rawAlt := project(base, df*amp*ratios[2])
			near, far, altFar := clip(rawNear), clip(rawFar), clip(rawAlt)
			retest := clip(project(price, -df*amp*0.382))

			result[0].ReferenceAmplitude = amp
			result[0].ReferenceSource = refSource
			result[0].ObservedExtreme = extreme
			result[0].FibMultipliers = []float64{ratios[0], ratios[1]}
			result[0].TargetClipped = near != rawNear || far != rawFar

			result[1].ReferenceAmplitude = amp
			result[1].ReferenceSource = refSource
			result[1].ObservedExtreme = extreme

			if min(near, far) > 0 && df*(near-extreme) > 0 && df*(far-near) > 0 {
				publish(0, "follow", near, far, []pathStep{{0, retest}, {2, far}}, primary, d)
			} else {
				result[0].Trigger = "高低点和防守线之间暂时留不出新的目标区，先等下一处转折。"
			}

			if result[0].Visible && altFar > 0 && df*(altFar-far) > 0 {
				result[1].FibMultipliers = []float64{ratios[1], ratios[2]}
				result[1].TargetClipped = far != rawFar || altFar != rawAlt
				publish(1, "extend", far, altFar, []pathStep{
					{0, clip(project(price, -df*amp*0.15))},
					{2, clip(project(price, df*amp*0.25))},
					{4, altFar},
				}, primary, d)
			} else if df*(retest-price) < 0 {
				shallow := clip(project(price, -df*amp*0.236))
				if fmt.Sprintf("%.2f", retest) == fmt.Sprintf("%.2f", shallow) {
					shallow = price
					compact := price + (retest-price)*0.618
					if fmt.Sprintf("%.2f", compact) != fmt.Sprintf("%.2f", price) {
						retest = compact
					}
				}
				if fmt.Sprintf("%.2f", retest) != fmt.Sprintf("%.2f", shallow) {
					publish(1, "range", retest, shallow, []pathStep{{0, retest}, {2, shallow}, {4, retest}}, primary, -d)
				} else {
					result[1].Trigger = "现价太贴近防守线，暂时看不出可用的横盘区间。"
				}
			}
		}
	} else {
		reason := conflict
		if reason == "" {
			reason = "防守线已经被穿过，先放下原来的看法，等下一处转折。"
		}
		result[0].Trigger = reason
		result[1].Trigger = reason
		if breach != nil {
			result[0].DataStatus = "invalidated"
			result[1].DataStatus = "invalidated"
		}
	}

	side := 1
	baseBreak := max(primary.Price, price)
	if primary.Breach == "below" {
		side = -1
		baseBreak = min(primary.Price, price)
	}
	lastLeg := 0.0
	if len(points) >= 2 {
		lastLeg = math.Abs(priceDelta(points[len(points)-1].Price, points[len(points)-2].Price, useLog))
	}
	atrVal := 0.0
	if atr != nil {
		atrVal = *atr
	}
	minStep := price * 0.002
	if useLog {
		minStep = 0.002
	}
	defScale := max(lastLeg, atrVal, minStep)
	def0 := max(price*0.001, project(baseBreak, float64(side)*defScale*0.5))
	def1 := max(price*0.001, project(baseBreak, float64(side)*defScale*1.0))
	revSide := "below"
	if side < 0 {
		revSide = "above"
	}
	reversal := Boundary{
		Price:         primary.Price,
		Breach:        revSide,
		Level:         primary.Level,
		ReasonCode:    "break_reversal",
		Reason:        "价格穿回原来的防守线时，先停下红线方案",
		EffectiveFrom: lastTime,
	}
	if !math.IsNaN(def0) && !math.IsInf(def0, 0) && !math.IsNaN(def1) && !math.IsInf(def1, 0) {
		publish(2, "break", def0, def1, []pathStep{{0, primary.Price}, {2, def0}, {4, def1}}, reversal, side)
		if breach != nil {
			result[2].DataStatus = "triggered"
		}
	}
	return result
}

// DirectionalLevels filters positive FibLevels strictly beyond price in direction (up to optional limit).
func DirectionalLevels(ruler *FibRuler, price float64, direction int, limit *float64) []FibLevel {
	if ruler == nil {
		return nil
	}
	df := float64(direction)
	var out []FibLevel
	for _, line := range ruler.Levels {
		if line.Price <= 0 || df*(line.Price-price) <= 0 {
			continue
		}
		if limit != nil && df*(line.Price-*limit) > 0 {
			continue
		}
		out = append(out, line)
	}
	sort.SliceStable(out, func(i, j int) bool {
		return df*out[i].Price < df*out[j].Price
	})
	return out
}

func formatZone(targets [2]float64) string {
	return fmt.Sprintf("%.2f–%.2f", targets[0], targets[1])
}

// TargetGuidance generates Fib checkpoint + target text matching WaveDesk scenarios.py.
func TargetGuidance(ruler *FibRuler, price float64, targets [2]float64, direction int) string {
	low, high := targets[0], targets[1]
	if price <= low && price < high {
		direction = 1
	} else if price >= high && price > low {
		direction = -1
	}
	far := low
	if direction > 0 {
		far = high
	}
	checkpoints := DirectionalLevels(ruler, price, direction, &far)
	if len(checkpoints) > 2 {
		checkpoints = checkpoints[:2]
	}
	side, kind, move := "下方", "支撑", "走弱"
	if direction > 0 {
		side, kind, move = "上方", "压力", "走强"
	}
	ahead := ""
	if len(checkpoints) > 0 {
		parts := make([]string, len(checkpoints))
		for i, cp := range checkpoints {
			parts[i] = fibPriceText(cp)
		}
		ahead = fmt.Sprintf("%s先看 %s的%s，", side, strings.Join(parts, " 和 "), kind)
	}
	beyond := DirectionalLevels(ruler, far, direction, nil)
	tail := ""
	if len(beyond) > 0 {
		tail = fmt.Sprintf("若继续%s，再留意 %s。", move, fibPriceText(beyond[0]))
	}
	return fmt.Sprintf("%s目标 %s。%s", ahead, formatZone(targets), tail)
}

// DescribeScenarios enriches visible scenarios with Fib checkpoints and parent-degree impact prose.
func DescribeScenarios(row *LevelResult, ruler *FibRuler, parent *LevelResult) {
	if row == nil || row.Active == nil || len(row.Bars) == 0 {
		return
	}
	d := row.Active.Direction
	price := row.Bars[len(row.Bars)-1].Close
	var parentBound *Boundary
	parentName := ""
	if parent != nil && parent.Active != nil {
		b := parent.Active.Invalidation
		parentBound = &b
		parentName = parent.Level.NameCN()
	}
	up := d > 0
	sameMove := "往上走"
	if !up {
		sameMove = "往下探"
	}

	for i := range row.Scenarios {
		item := &row.Scenarios[i]
		if !item.Visible || item.Targets == nil || item.Invalidation == nil {
			continue
		}
		targets := *item.Targets
		bound := *item.Invalidation
		border := bound.Price
		hold := fmt.Sprintf("价格还没突破 %.2f", border)
		if bound.Breach == "below" {
			hold = fmt.Sprintf("守住 %.2f", border)
		}
		switch item.Route {
		case "follow":
			pause := "短线反弹走弱"
			if up {
				pause = "小回踩稳住"
			}
			guide := TargetGuidance(ruler, price, targets, d)
			item.Trigger = fmt.Sprintf("只要%s，%s后就还有机会%s。%s", hold, pause, sameMove, guide)
		case "pullback", "deep_pullback":
			retest := "反弹"
			if !up {
				retest = "回踩"
			}
			guide := TargetGuidance(ruler, price, targets, d)
			if item.Route == "pullback" {
				restart := item.Points[len(item.Points)-1].Value
				item.Trigger = fmt.Sprintf("只要%s，先观察这次%s。%s如果在目标区转头，再看能不能回到 %.2f。", hold, retest, guide, restart)
			} else {
				item.Trigger = fmt.Sprintf("如果%s走得更深，%s在目标区反复拉锯，整理时间就会拉长。", retest, guide)
			}
		case "extend":
			guide := TargetGuidance(ruler, price, targets, d)
			item.Trigger = fmt.Sprintf("如果价格加快%s，%s要是反复走不动，就多看几根 K 线再定。", sameMove, guide)
		case "range":
			guide := TargetGuidance(ruler, price, targets, -d)
			item.Trigger = fmt.Sprintf("如果走不动，先按横盘看。%s等价格走出区间再定方向。", guide)
		default: // "break"
			breaksDown := bound.Breach == "above"
			side := 1
			cross := "突破"
			if breaksDown {
				side = -1
				cross = "跌破"
			}
			opener := fmt.Sprintf("一旦%s", cross)
			if row.Breach != nil {
				opener = fmt.Sprintf("%s 已%s", row.Breach.Date, cross)
			}
			guide := TargetGuidance(ruler, price, targets, side)
			item.Trigger = fmt.Sprintf("%s %.2f，前两种看法先放下。%s", opener, border, guide)
			var impact string
			if parentBound != nil {
				crossing := "突破"
				if parentBound.Breach == "below" {
					crossing = "跌破"
				}
				biggerPrice := parentBound.Price
				together := crossing == cross && float64(side)*(border-biggerPrice) >= 0
				if together {
					impact = fmt.Sprintf("这个走法也穿过了%s的防守价 %.2f，两个周期一起重看。", parentName, biggerPrice)
				} else {
					impact = fmt.Sprintf("先重看当前周期。%s还按原来的节奏看，等价格%s它自己的防守价 %.2f，再把%s一起重看。", parentName, crossing, biggerPrice, parentName)
				}
			} else {
				impact = "这是当前最大周期的防守线。破了就从上一个确认的高低点重新数，小周期跟着重排。"
			}
			if row.Transition != "" {
				item.ParentImpact = row.Transition + " " + impact
			} else {
				item.ParentImpact = impact
			}
		}
	}
}
