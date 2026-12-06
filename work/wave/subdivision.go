package wave

import (
	"fmt"
	"slices"
	"strings"
)

func expectedSubLabels(label string) []string {
	if label == "" {
		return nil
	}
	switch strings.ToUpper(label) {
	case "1", "3", "5", "C":
		return slices.Clone(ImpulseLabels)
	default:
		return []string{"a", "b", "c"}
	}
}

func chartPointFor(times []string, date string, value float64) ChartPoint {
	return ChartPoint{
		Time:  DisplayTime(times, date),
		Date:  date,
		Value: value,
	}
}

func makeSegment(level Degree, start Pivot, end *Pivot, label, parentID, floor string, direction int, endSource string) Segment {
	endID := "live"
	endTime := ""
	endPrice := 0.0
	avail := start.ConfirmedAt
	if floor > avail {
		avail = floor
	}
	dir := direction
	if end != nil {
		endID = end.Time
		endTime = end.Time
		endPrice = end.Price
		if end.ConfirmedAt > avail {
			avail = end.ConfirmedAt
		}
		if end.Price > start.Price {
			dir = 1
		} else if end.Price < start.Price {
			dir = -1
		} else {
			dir = 0
		}
	}
	seg := Segment{
		ID:                fmt.Sprintf("%s:%s:%s", level, start.Time, endID),
		ParentSegmentID:   parentID,
		Label:             label,
		State:             "active",
		StartTime:         start.Time,
		StartPrice:        start.Price,
		EndTime:           endTime,
		EndPrice:          endPrice,
		Direction:         dir,
		ExpectedStructure: expectedSubLabels(label),
		AvailableSince:    avail,
	}
	if end != nil {
		if label != "" {
			seg.State = "counted"
		} else {
			seg.State = "technical"
		}
		seg.EndSource = endSource
		seg.EndpointConfirmedAt = end.ConfirmedAt
	}
	return seg
}

func countLegs(level Degree, count Count, parentID, floor string, inheritedEnd *Pivot) []Segment {
	labels := slices.Clone(count.Labels)
	if !slices.Equal(count.Labels, ImpulseLabels) {
		for i, lbl := range labels {
			labels[i] = strings.ToLower(lbl)
		}
	}
	legs := make([]Segment, 0, len(count.Points)-1)
	for i := 0; i+1 < len(count.Points) && i < len(labels); i++ {
		end := count.Points[i+1]
		src := "atr"
		if inheritedEnd != nil && end.Time == inheritedEnd.Time && end.Price == inheritedEnd.Price && end.Kind == inheritedEnd.Kind {
			src = "parent_endpoint"
		}
		legs = append(legs, makeSegment(level, count.Points[i], &end, labels[i], parentID, floor, 0, src))
	}
	return legs
}

func technicalLegs(level Degree, pivots []Pivot, parentID, floor string, inheritedEnd *Pivot) []Segment {
	if len(pivots) < 2 {
		return nil
	}
	legs := make([]Segment, 0, len(pivots)-1)
	for i := 0; i+1 < len(pivots); i++ {
		end := pivots[i+1]
		src := "atr"
		if inheritedEnd != nil && end.Time == inheritedEnd.Time && end.Price == inheritedEnd.Price && end.Kind == inheritedEnd.Kind {
			src = "parent_endpoint"
		}
		legs = append(legs, makeSegment(level, pivots[i], &end, "", parentID, floor, 0, src))
	}
	return legs
}

func cleanPrefix(m *MarketBars, count Count, overlap float64, level Degree, logScale bool) Count {
	for i := 1; i <= count.Done(); i++ {
		sub := Count{Labels: count.Labels, Points: count.Points[:i+1], Direction: count.Direction}
		if code, _ := CompletedLegsViolationWithScale(m, sub, overlap, level, logScale); code != "" {
			return Count{Labels: count.Labels, Points: count.Points[:i], Direction: count.Direction}
		}
	}
	return count
}

func groupFor(times []string, waves []Segment, source *Segment, status string) SubWaveGroup {
	var closed []Segment
	for _, w := range waves {
		if w.EndTime != "" {
			closed = append(closed, w)
		}
	}
	var path []ChartPoint
	var marks []WaveMark
	if len(closed) > 0 {
		first := closed[0]
		path = append(path, chartPointFor(times, first.StartTime, first.StartPrice))
		for _, w := range closed {
			pt := chartPointFor(times, w.EndTime, w.EndPrice)
			pt.State = w.State
			pt.AvailableSince = w.AvailableSince
			path = append(path, pt)
			if w.Label != "" {
				marks = append(marks, WaveMark{
					ChartPoint:     pt,
					Label:          w.Label,
					Kind:           w.Direction,
					AvailableSince: w.AvailableSince,
				})
			}
		}
	}
	grp := SubWaveGroup{
		Status:   status,
		Path:     path,
		Marks:    marks,
		Segments: waves,
	}
	if source != nil {
		grp.ParentSegmentID = source.ID
		grp.ParentLabel = source.Label
		grp.StartTime = source.StartTime
		grp.EndTime = source.EndTime
		grp.AvailableSince = source.AvailableSince
	} else if len(waves) > 0 {
		grp.StartTime = waves[0].StartTime
	}
	return grp
}

func historicalGroup(m *MarketBars, level Degree, source Segment, times []string, atr map[string]float64, factor float64, gap, atrLength int, overlap float64, logScale bool) SubWaveGroup {
	startDate, endDate := source.StartTime, source.EndTime
	floor := source.AvailableSince
	direction := source.Direction
	pid := source.ID
	seed := Pivot{
		Time:           startDate,
		Price:          source.StartPrice,
		Kind:           -direction,
		ConfirmedAt:    floor,
		BarTime:        chartPointFor(times, startDate, 0).Time,
		AvailableSince: floor,
	}
	terminal := Pivot{
		Time:           endDate,
		Price:          source.EndPrice,
		Kind:           direction,
		ConfirmedAt:    source.EndpointConfirmedAt,
		BarTime:        chartPointFor(times, endDate, 0).Time,
		AvailableSince: source.EndpointConfirmedAt,
	}
	if direction == 0 {
		return groupFor(times, technicalLegs(level, []Pivot{seed, terminal}, pid, floor, &terminal), &source, "unresolved")
	}

	bars := m.SampleAfter(level, startDate, endDate)
	det := DetectWithScale(bars, factor, gap, atrLength, &seed, atr, logScale)
	var interior []Pivot
	for _, p := range det.Pivots[1:] {
		if p.Time < endDate {
			interior = append(interior, p)
		}
	}
	pivots := make([]Pivot, 0, len(interior)+2)
	pivots = append(pivots, seed)
	pivots = append(pivots, interior...)
	pivots = append(pivots, terminal)

	templates := [][]string{ImpulseLabels, CorrectionLabels}
	if len(source.ExpectedStructure) > 0 {
		upper := make([]string, len(source.ExpectedStructure))
		for i, s := range source.ExpectedStructure {
			upper[i] = strings.ToUpper(s)
		}
		templates = [][]string{upper}
	}

	var result *Count
	var bestPartial *Count
	for _, tpl := range templates {
		candidates := ChildCandidatesWithScale(pivots, direction, tpl, overlap, logScale)
		for idx := range candidates {
			cand := candidates[idx]
			lastPt := cand.Points[len(cand.Points)-1]
			atTerminal := lastPt.Time == terminal.Time && lastPt.Price == terminal.Price && lastPt.Kind == terminal.Kind
			complete := cand.Done() == len(tpl) && atTerminal
			if !complete && (cand.Done() == len(tpl) || atTerminal) {
				continue
			}
			if code, _ := CompletedLegsViolationWithScale(m, cand, overlap, level, logScale); code != "" {
				continue
			}
			if complete {
				cp := cand
				result = &cp
				break
			}
			if bestPartial == nil ||
				cand.Done() > bestPartial.Done() ||
				(cand.Done() == bestPartial.Done() && lastPt.Time > bestPartial.Points[len(bestPartial.Points)-1].Time) {
				cp := cand
				bestPartial = &cp
			}
		}
		if result != nil {
			break
		}
	}

	var selected *Count
	if result != nil {
		selected = result
	} else if !level.IsHourly() && bestPartial != nil {
		selected = bestPartial
	}

	state := "unresolved"
	if result != nil {
		state = "complete"
	} else if selected != nil {
		state = "partial"
	}

	var waves []Segment
	if selected != nil {
		waves = countLegs(level, *selected, pid, floor, &terminal)
	}
	if result == nil {
		var tail []Pivot
		if selected != nil {
			tail = append(tail, selected.Points[len(selected.Points)-1])
		} else {
			tail = append(tail, seed)
		}
		anchorTime := tail[0].Time
		for _, p := range interior {
			if p.Time > anchorTime {
				tail = append(tail, p)
			}
		}
		tail = append(tail, terminal)
		waves = append(waves, technicalLegs(level, tail, pid, floor, &terminal)...)
	}
	return groupFor(times, waves, &source, state)
}

func rootPrefix(m *MarketBars, level Degree, pivots []Pivot, overlap float64, logScale bool) []Segment {
	var records []Segment
	i := 0
	for i+1 < len(pivots) {
		end := min(len(pivots), i+6)
		sample := pivots[i:end]
		count := ReadCountWithScale(sample, -sample[0].Kind, ImpulseLabels, overlap, logScale)
		if count.Done() == 5 && count.Violation == "" {
			if code, _ := CompletedLegsViolationWithScale(m, count, overlap, level, logScale); code == "" {
				records = append(records, countLegs(level, count, "", sample[len(sample)-1].ConfirmedAt, nil)...)
				i += count.Done()
				corrEnd := min(len(pivots), i+4)
				correction := ReadCountWithScale(pivots[i:corrEnd], -count.Direction, CorrectionLabels, overlap, logScale)
				if correction.Done() == 3 && correction.Violation == "" {
					records = append(records, countLegs(level, correction, "", correction.Points[len(correction.Points)-1].ConfirmedAt, nil)...)
					i += correction.Done()
				}
				continue
			}
		}
		records = append(records, technicalLegs(level, pivots[i:i+2], "", "", nil)...)
		i++
	}
	return records
}

func liveGroup(m *MarketBars, level Degree, row *LevelResult, count *Count, times []string, source *Segment, overlap float64, logScale bool) SubWaveGroup {
	raw := row.Pivots
	floor := ""
	parentID := ""
	if source != nil {
		floor = source.AvailableSince
		parentID = source.ID
	}

	var records []Segment
	if count != nil {
		cleaned := cleanPrefix(m, *count, overlap, level, logScale)
		currentAnchor := ""
		if row.Active != nil {
			currentAnchor = row.Active.AnchorStartTime
		}
		first := cleaned.Points[0]
		if source == nil {
			var pre []Pivot
			for _, p := range raw {
				if p.Time < first.Time {
					pre = append(pre, p)
				}
			}
			pre = append(pre, first)
			records = append(records, rootPrefix(m, level, pre, overlap, logScale)...)
		}
		recognition := cleaned.Points[len(cleaned.Points)-1].ConfirmedAt
		if floor > recognition {
			recognition = floor
		}
		records = append(records, countLegs(level, cleaned, parentID, recognition, nil)...)
		lastCleanedTime := cleaned.Points[len(cleaned.Points)-1].Time
		if currentAnchor != "" && currentAnchor > lastCleanedTime {
			tail := []Pivot{cleaned.Points[len(cleaned.Points)-1]}
			for _, p := range raw {
				if p.Time > lastCleanedTime && p.Time <= currentAnchor {
					tail = append(tail, p)
				}
			}
			records = append(records, technicalLegs(level, tail, parentID, floor, nil)...)
		}
	}

	if row.Active != nil {
		item := row.Active
		seed := Pivot{
			Time:           item.AnchorStartTime,
			Price:          item.AnchorStartPrice,
			Kind:           -item.Direction,
			ConfirmedAt:    item.AvailableSince,
			BarTime:        item.ChartTime,
			AvailableSince: item.AvailableSince,
		}
		lbl := item.Label
		if lbl != "" && !(lbl >= "1" && lbl <= "5") {
			lbl = strings.ToLower(lbl)
		}
		records = append(records, makeSegment(level, seed, nil, lbl, parentID, floor, item.Direction, "atr"))
	}
	return groupFor(times, records, source, "live")
}

func skeletonFor(times []string, parents []Segment, latest Bar) []SkeletonPiece {
	pieces := make([]SkeletonPiece, 0, len(parents))
	for _, src := range parents {
		start := chartPointFor(times, src.StartTime, src.StartPrice)
		endTime := src.EndTime
		endPrice := src.EndPrice
		if endTime == "" {
			endTime = latest.Label
			endPrice = latest.Close
		}
		end := chartPointFor(times, endTime, endPrice)
		var mark *SkeletonMark
		if src.Label != "" {
			lbl := fmt.Sprintf("[%s]", strings.ToUpper(src.Label))
			if src.EndTime == "" {
				lbl = fmt.Sprintf("[%s?]", strings.ToUpper(src.Label))
			}
			mark = &SkeletonMark{
				ChartPoint: end,
				Label:      lbl,
				Kind:       src.Direction,
			}
		}
		pieces = append(pieces, SkeletonPiece{
			SegmentID: src.ID,
			State:     src.State,
			Path:      []ChartPoint{start, end},
			Mark:      mark,
		})
	}
	return pieces
}

// NestedLayers links parent-degree skeletons to historical and live subwave subdivisions across all analyzed degrees.
func NestedLayers(m *MarketBars, order []Degree, levels map[Degree]*LevelResult, counts map[Degree]*Count, cfg Config, overlap float64) {
	NestedLayersWithScale(m, order, levels, counts, cfg, overlap, cfg.ScaleMode == ScaleLog)
}

// NestedLayersWithScale links parent-degree skeletons to subwave subdivisions in linear or log-price space.
func NestedLayersWithScale(m *MarketBars, order []Degree, levels map[Degree]*LevelResult, counts map[Degree]*Count, cfg Config, overlap float64, logScale bool) {
	latestDate := m.Daily[len(m.Daily)-1].date
	var previous *LevelResult
	for _, level := range order {
		row := levels[level]
		if row == nil {
			continue
		}
		row.Segments = nil
		row.ParentSkeleton = nil
		row.SubWaves = nil
		row.Coverage = nil
		if len(row.Bars) == 0 {
			previous = row
			continue
		}

		times := make([]string, len(row.Bars))
		for i, b := range row.Bars {
			times[i] = b.Label
		}
		hourly := level.IsHourly()
		var cutoff string
		if hourly {
			months := 2
			if level == Degree4H {
				months = 6
			}
			cutoff = AddDateLabel(times[len(times)-1], 0, -months, 0)
		} else {
			years := 4
			if level == Degree1D {
				years = 2
			}
			cutoff = AddDateLabel(latestDate, -years, 0, 0)
		}

		var parents []Segment
		if previous != nil {
			parents = previous.Segments
		}
		if hourly {
			recentIDs := map[string]bool{}
			for i := max(0, len(parents)-3); i < len(parents); i++ {
				recentIDs[parents[i].ID] = true
			}
			firstHour := ""
			if len(m.HourPrices) > 0 {
				firstHour = m.HourPrices[0].Time
			}
			lastBarTime := times[len(times)-1]
			var remapped []Segment
			for _, p := range parents {
				endOrLast := p.EndTime
				if endOrLast == "" {
					endOrLast = lastBarTime
				}
				if !recentIDs[p.ID] && endOrLast < cutoff {
					continue
				}
				np := p
				np.StartTime = m.HourAnchor(p.StartTime, p.StartPrice, -p.Direction)
				if p.EndTime != "" {
					np.EndTime = m.HourAnchor(p.EndTime, p.EndPrice, p.Direction)
					np.EndpointConfirmedAt = m.SessionClose(p.EndpointConfirmedAt)
				}
				np.AvailableSince = m.SessionClose(p.AvailableSince)
				if firstHour != "" && firstHour <= np.StartTime && np.StartTime <= lastBarTime &&
					(np.EndTime == "" || (np.StartTime < np.EndTime && np.EndTime <= lastBarTime)) {
					remapped = append(remapped, np)
				}
			}
			parents = remapped
		} else if level == Degree1D {
			lastBarTime := times[len(times)-1]
			var filtered []Segment
			for _, p := range parents {
				endOrLast := p.EndTime
				if endOrLast == "" {
					endOrLast = lastBarTime
				}
				if endOrLast >= cutoff {
					filtered = append(filtered, p)
				}
			}
			parents = filtered
		}

		row.ParentSkeleton = skeletonFor(times, parents, row.Bars[len(row.Bars)-1])
		var finished []Segment
		var activeParent *Segment
		for i := range parents {
			if parents[i].EndTime != "" {
				finished = append(finished, parents[i])
			} else if activeParent == nil && parents[i].State == "active" {
				cp := parents[i]
				activeParent = &cp
			}
		}

		if len(finished) > 0 {
			atr := WilderATRWithScale(m.Frames[level], cfg.ATRLength, logScale)
			for _, fp := range finished {
				row.SubWaves = append(row.SubWaves, historicalGroup(m, level, fp, times, atr, cfg.Factor(level), cfg.MinGap, cfg.ATRLength, overlap, logScale))
			}
		}
		if cnt := counts[level]; cnt != nil && (row.Parent == nil || activeParent != nil) {
			row.SubWaves = append(row.SubWaves, liveGroup(m, level, row, cnt, times, activeParent, overlap, logScale))
		}

		for _, grp := range row.SubWaves {
			row.Segments = append(row.Segments, grp.Segments...)
		}

		states := make(map[string]int)
		for _, grp := range row.SubWaves {
			states[grp.Status]++
		}
		var recent []Segment
		countedCnt, techCnt := 0, 0
		first := times[0]
		if cutoff > first {
			first = cutoff
		}
		hasRecent := false
		for _, w := range row.Segments {
			if w.EndTime != "" && w.EndTime >= cutoff {
				recent = append(recent, w)
				if w.State == "counted" {
					countedCnt++
				} else if w.State == "technical" {
					techCnt++
				}
				if !hasRecent || w.StartTime < first {
					first = w.StartTime
					hasRecent = true
				}
			}
		}
		_ = recent

		recentOrigin := AddDateLabel(latestDate, -4, -4, 0)
		if (level == Degree1M || level == Degree1W) && activeParent != nil &&
			recentOrigin <= activeParent.StartTime && activeParent.StartTime < cutoff {
			if activeParent.StartTime < first {
				first = activeParent.StartTime
			}
		}
		displayFrom := first
		minFloor := recentOrigin
		if level == Degree1D {
			minFloor = cutoff
		}
		if minFloor > displayFrom {
			displayFrom = minFloor
		}
		if hourly {
			displayFrom = cutoff
			if len(parents) > 0 && parents[0].StartTime < displayFrom {
				displayFrom = parents[0].StartTime
			}
		}
		row.Coverage = &Coverage{
			Counted:     countedCnt,
			Technical:   techCnt,
			Groups:      states,
			DisplayFrom: chartPointFor(times, displayFrom, 0).Time,
		}
		previous = row
	}
}
