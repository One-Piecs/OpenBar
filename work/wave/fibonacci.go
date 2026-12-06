package wave

import (
	"fmt"
	"math"
	"slices"
	"sort"
)

func fibPriceText(lvl FibLevel) string {
	return fmt.Sprintf("%.3f（%.2f）", lvl.Ratio, lvl.Price)
}

// FibPricePosition locates current price relative to sorted positive FibLevels.
func FibPricePosition(levels []FibLevel, current float64) (FibPosition, string) {
	ordered := make([]FibLevel, 0, len(levels))
	for _, item := range levels {
		if item.Price > 0 {
			ordered = append(ordered, item)
		}
	}
	sort.SliceStable(ordered, func(i, j int) bool {
		return ordered[i].Price < ordered[j].Price
	})
	if len(ordered) == 0 {
		return FibPosition{State: "above"}, ""
	}
	curFmt := fmt.Sprintf("%.2f", current)
	for i := range ordered {
		if fmt.Sprintf("%.2f", ordered[i].Price) == curFmt {
			exact := ordered[i]
			return FibPosition{State: "at", Lower: &exact, Upper: &exact},
				fmt.Sprintf("现价 %.2f 正好在 %s 附近", current, fibPriceText(exact))
		}
	}
	idx := sort.Search(len(ordered), func(i int) bool { return ordered[i].Price >= current })
	var lower, upper *FibLevel
	if idx > 0 {
		v := ordered[idx-1]
		lower = &v
	}
	if idx < len(ordered) {
		v := ordered[idx]
		upper = &v
	}
	if lower != nil && upper != nil {
		return FibPosition{State: "between", Lower: lower, Upper: upper},
			fmt.Sprintf("现价 %.2f 位于 %s 与 %s 之间", current, fibPriceText(*lower), fibPriceText(*upper))
	}
	ref := upper
	side := "下方"
	state := "below"
	if lower != nil {
		ref = lower
		side = "上方"
		state = "above"
	}
	return FibPosition{State: state, Lower: lower, Upper: upper},
		fmt.Sprintf("现价 %.2f 在 %s %s", current, fibPriceText(*ref), side)
}

// BuildRuler constructs a FibRuler from start -> end with configurable retracement/extension ratios.
func BuildRuler(start, end FibPoint, current float64, source string, confirmed bool, availableSince string, retracements, extensions []float64) *FibRuler {
	return BuildRulerWithScale(start, end, current, source, confirmed, availableSince, retracements, extensions, false)
}

// BuildRulerWithScale constructs a FibRuler in linear or log-price space.
func BuildRulerWithScale(start, end FibPoint, current float64, source string, confirmed bool, availableSince string, retracements, extensions []float64, logScale bool) *FibRuler {
	delta := end.Price - start.Price
	if delta == 0 || start.Time >= end.Time {
		return nil
	}
	useLog := logScale && start.Price > 0 && end.Price > 0
	var logStart, logEnd, logDelta float64
	if useLog {
		logStart = math.Log(start.Price)
		logEnd = math.Log(end.Price)
		logDelta = logEnd - logStart
	}
	if len(retracements) == 0 {
		retracements = DefaultRetracements
	}
	if len(extensions) == 0 {
		extensions = DefaultExtensions
	}
	levels := make([]FibLevel, 0, len(retracements)+len(extensions))
	var g382, g618 float64
	has382, has618 := false, false
	for _, r := range retracements {
		p := end.Price - delta*r
		if useLog {
			p = math.Exp(logEnd - logDelta*r)
		}
		levels = append(levels, FibLevel{Ratio: r, Kind: "retracement", Price: p})
		if math.Abs(r-0.382) < 1e-6 {
			g382, has382 = p, true
		}
		if math.Abs(r-0.618) < 1e-6 {
			g618, has618 = p, true
		}
	}
	for _, r := range extensions {
		p := start.Price + delta*r
		if useLog {
			p = math.Exp(logStart + logDelta*r)
		}
		levels = append(levels, FibLevel{Ratio: r, Kind: "extension", Price: p})
	}
	pos, desc := FibPricePosition(levels, current)
	dir := 1
	startKind, endKind := "低点", "高点"
	if delta < 0 {
		dir = -1
		startKind, endKind = "高点", "低点"
	}
	ruler := &FibRuler{
		Start:          start,
		End:            end,
		Direction:      dir,
		Source:         source,
		Confirmed:      confirmed,
		AvailableSince: availableSince,
		CurrentPrice:   current,
		Levels:         levels,
		Position:       pos,
		PositionDesc:   desc,
		AnchorDesc:     fmt.Sprintf("标尺基准：%s %s %.2f → %s %s %.2f", start.Time, startKind, start.Price, end.Time, endKind, end.Price),
	}
	if has382 && has618 && g382 > 0 && g618 > 0 {
		ruler.GoldenZone = [2]float64{min(g382, g618), max(g382, g618)}
		ruler.HasGoldenZone = true
	}
	return ruler
}

type pullbackAnchor struct {
	date      string
	price     float64
	direction int
}

func pullbackOrigin(row *LevelResult, count *Count) (pullbackAnchor, bool) {
	if row == nil || row.Active == nil {
		return pullbackAnchor{}, false
	}
	active := row.Active
	label := active.Label
	date, price := active.AnchorStartTime, active.AnchorStartPrice
	if active.Phase == "after_subdivision" || label == "2" || label == "4" {
		return pullbackAnchor{date: date, price: price, direction: -active.Direction}, true
	}
	if slices.Contains(CorrectionLabels, label) {
		if count != nil && slices.Equal(count.Labels, CorrectionLabels) && len(count.Points) > 0 {
			date = count.Points[0].Time
			price = count.Points[0].Price
		}
		dir := -active.Direction
		if label == "B" {
			dir = active.Direction
		}
		return pullbackAnchor{date: date, price: price, direction: dir}, true
	}
	if row.Breach != nil && row.Breach.EffectiveFrom == date {
		dir := -1
		if row.Breach.Breach == "below" {
			dir = 1
		}
		return pullbackAnchor{date: date, price: price, direction: dir}, true
	}
	return pullbackAnchor{}, false
}

type confirmedCycleCandidate struct {
	start      string
	startPrice float64
	end        string
	endPrice   float64
	known      string
	source     string
}

func collectConfirmedCycles(m *MarketBars, scope *LevelResult, origin pullbackAnchor, allowABC bool, source string) []confirmedCycleCandidate {
	if scope == nil {
		return nil
	}
	wantedByEndLabel := map[string][]string{
		"3": ImpulseLabels[:3],
		"5": ImpulseLabels,
	}
	if allowABC {
		wantedByEndLabel["c"] = []string{"a", "b", "c"}
	}
	var out []confirmedCycleCandidate
	for _, grp := range scope.SubWaves {
		legs := grp.Segments
		for i, end := range legs {
			if end.State != "counted" || end.Direction != origin.direction || end.EndPrice != origin.price {
				continue
			}
			if m.HourAnchor(end.EndTime, origin.price, origin.direction) != origin.date {
				continue
			}
			wanted := wantedByEndLabel[end.Label]
			if len(wanted) == 0 || i+1 < len(wanted) {
				continue
			}
			cycle := legs[i+1-len(wanted) : i+1]
			valid := true
			for k, seg := range cycle {
				if seg.Label != wanted[k] || seg.State != "counted" {
					valid = false
					break
				}
				if k > 0 && (cycle[k-1].EndTime != seg.StartTime || cycle[k-1].EndPrice != seg.StartPrice) {
					valid = false
					break
				}
			}
			if !valid {
				continue
			}
			first := cycle[0]
			extreme := cycle[0]
			known := ""
			for _, seg := range cycle {
				if float64(origin.direction)*seg.EndPrice > float64(origin.direction)*extreme.EndPrice {
					extreme = seg
				}
				sc := m.SessionClose(seg.AvailableSince)
				if sc > known {
					known = sc
				}
			}
			start := m.HourAnchor(first.StartTime, first.StartPrice, -origin.direction)
			finish := m.HourAnchor(extreme.EndTime, extreme.EndPrice, origin.direction)
			out = append(out, confirmedCycleCandidate{
				start:      start,
				startPrice: first.StartPrice,
				end:        finish,
				endPrice:   extreme.EndPrice,
				known:      known,
				source:     source,
			})
		}
	}
	return out
}

func hourlyPullbackRuler(
	m *MarketBars,
	row, parent *LevelResult,
	count *Count,
	origin pullbackAnchor,
	pointFn func(string, float64) FibPoint,
	current float64,
	cfg Config,
	logScale bool,
) *FibRuler {
	if row == nil || row.Active == nil || len(row.Bars) == 0 || len(m.HourPrices) == 0 {
		return nil
	}
	allowABC := row.Active.Phase == "after_subdivision" && count != nil && slices.Equal(count.Labels, CorrectionLabels)
	firstHour := m.HourPrices[0].Time
	lastBarTime := row.Bars[len(row.Bars)-1].Label
	asOfLabel := UTCLabel(m.AsOf)

	var best *confirmedCycleCandidate
	for _, pair := range []struct {
		scope *LevelResult
		src   string
	}{{row, "confirmed_cycle_local"}, {parent, "confirmed_cycle_parent"}} {
		for _, cand := range collectConfirmedCycles(m, pair.scope, origin, allowABC, pair.src) {
			known := cand.known
			if row.Active.AvailableSince > known {
				known = row.Active.AvailableSince
			}
			if firstHour <= cand.start && cand.start < cand.end && cand.end <= lastBarTime &&
				cand.end <= known && known <= asOfLabel {
				cand.known = known
				if best == nil || cand.start < best.start {
					cp := cand
					best = &cp
				}
			}
		}
	}
	if best == nil {
		return nil
	}
	return BuildRulerWithScale(
		pointFn(best.start, best.startPrice),
		pointFn(best.end, best.endPrice),
		current, best.source, true, best.known,
		cfg.RetracementRatios, cfg.ExtensionRatios, logScale,
	)
}

// LevelRuler automatically chooses the most authoritative swing anchor for row's FibRuler.
func LevelRuler(m *MarketBars, row, parent *LevelResult, localCount *Count, cfg Config) *FibRuler {
	return LevelRulerWithScale(m, row, parent, localCount, cfg, false)
}

// LevelRulerWithScale builds row's FibRuler using linear or log-price proportions.
func LevelRulerWithScale(m *MarketBars, row, parent *LevelResult, localCount *Count, cfg Config, logScale bool) *FibRuler {
	if m == nil || row == nil || len(row.Bars) == 0 {
		return nil
	}
	times := make([]string, len(row.Bars))
	for i, b := range row.Bars {
		times[i] = b.Label
	}
	current := row.Bars[len(row.Bars)-1].Close
	hourly := row.Level.IsHourly()
	asOfLabel := UTCLabel(m.AsOf)

	pointFn := func(date string, price float64) FibPoint {
		return FibPoint{Time: date, Price: price, ChartTime: DisplayTime(times, date)}
	}
	knownFn := func(date string) bool {
		return !hourly || m.SessionClose(date) <= asOfLabel
	}

	active := row.Active
	origin, hasOrigin := pullbackOrigin(row, localCount)
	if !hourly {
		hasOrigin = false
	}
	if hasOrigin {
		if r := hourlyPullbackRuler(m, row, parent, localCount, origin, pointFn, current, cfg, logScale); r != nil {
			return r
		}
	}

	if active != nil && active.Phase == "after_subdivision" && localCount != nil &&
		slices.Equal(localCount.Labels, ImpulseLabels) && localCount.Done() == len(ImpulseLabels) &&
		localCount.Violation == "" && knownFn(active.AvailableSince) {
		start, end := localCount.Points[0], localCount.Points[len(localCount.Points)-1]
		avail := end.ConfirmedAt
		if active.AvailableSince > avail {
			avail = active.AvailableSince
		}
		return BuildRulerWithScale(
			pointFn(start.Time, start.Price),
			pointFn(end.Time, end.Price),
			current, "completed_impulse", true, avail,
			cfg.RetracementRatios, cfg.ExtensionRatios, logScale,
		)
	}

	if parent != nil && parent.Active != nil {
		pActive := parent.Active
		start := pActive.AnchorStartTime
		var latestDone *Segment
		for i := len(parent.Segments) - 1; i >= 0; i-- {
			seg := parent.Segments[i]
			if seg.State == "counted" && seg.EndTime == start && knownFn(seg.AvailableSince) {
				cp := seg
				latestDone = &cp
				break
			}
		}
		if latestDone != nil {
			base := latestDone.StartTime
			recognition := latestDone.AvailableSince
			if hourly && row.Parent != nil {
				base = m.HourAnchor(base, latestDone.StartPrice, -latestDone.Direction)
				start = row.Parent.ChildAnchorTime
				recognition = m.SessionClose(recognition)
			}
			firstDay := ""
			if len(times[0]) >= 10 {
				firstDay = times[0][:10]
			}
			if !hourly || (firstDay <= base && base < start && start <= times[len(times)-1]) {
				return BuildRulerWithScale(
					pointFn(base, latestDone.StartPrice),
					pointFn(start, latestDone.EndPrice),
					current, "confirmed_parent", true, recognition,
					cfg.RetracementRatios, cfg.ExtensionRatios, logScale,
				)
			}
		}
		if hourly && row.Parent != nil {
			start = row.Parent.ChildAnchorTime
		}
		endCap := ""
		if hourly {
			endCap = times[len(times)-1]
		}
		dates := m.PriceSlice(row.Level, start, endCap, false)
		if !hasOrigin && len(dates) > 0 {
			dir := pActive.Direction
			extreme := dates[0]
			for _, d := range dates[1:] {
				if (dir > 0 && d.High > extreme.High) || (dir <= 0 && d.Low < extreme.Low) {
					extreme = d
				}
			}
			price := extreme.Low
			if dir > 0 {
				price = extreme.High
			}
			if float64(dir)*(price-pActive.AnchorStartPrice) > 0 {
				return BuildRulerWithScale(
					pointFn(start, pActive.AnchorStartPrice),
					pointFn(extreme.Time, price),
					current, "observed_parent", false, "",
					cfg.RetracementRatios, cfg.ExtensionRatios, logScale,
				)
			}
		}
	}

	for i := len(row.Segments) - 1; i >= 0; i-- {
		seg := row.Segments[i]
		if seg.State == "counted" && knownFn(seg.AvailableSince) {
			return BuildRulerWithScale(
				pointFn(seg.StartTime, seg.StartPrice),
				pointFn(seg.EndTime, seg.EndPrice),
				current, "confirmed_local", true, seg.AvailableSince,
				cfg.RetracementRatios, cfg.ExtensionRatios, logScale,
			)
		}
	}

	var knownPivots []Pivot
	for _, p := range row.Pivots {
		if knownFn(p.AvailableSince) {
			knownPivots = append(knownPivots, p)
		}
	}
	if len(knownPivots) >= 2 {
		a, b := knownPivots[len(knownPivots)-2], knownPivots[len(knownPivots)-1]
		avail := a.AvailableSince
		if b.AvailableSince > avail {
			avail = b.AvailableSince
		}
		return BuildRulerWithScale(
			pointFn(a.Time, a.Price),
			pointFn(b.Time, b.Price),
			current, "confirmed_swing", true, avail,
			cfg.RetracementRatios, cfg.ExtensionRatios, logScale,
		)
	}
	return nil
}
