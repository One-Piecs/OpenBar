package main

import (
	"cmp"
	"fmt"
	"slices"

	"candle/lang"
	"github.com/egoist/mygo/ui"
)

type chanPriceTag struct {
	label, value string
	price        float64
	color        ui.Color
	dashed       bool
	y            float32
}

func chanCalloutWidth(plotWidth float32) float32 {
	width := float32(150)
	if plotWidth < 300 {
		width = 110
	}
	return max(0, min(width, plotWidth-16))
}

// Keep room for the cards and a small part of the chart on narrow panes.
func chanVPVRWidth(plotWidth float32, widthPct float64, avoid bool) float32 {
	width := max(0, plotWidth*float32(widthPct/100))
	if avoid {
		width = min(width, max(0, plotWidth-chanCalloutWidth(plotWidth)-24-60))
	}
	return width
}

func (a *application) chanCalloutsActive(to int) bool {
	bars, _ := a.displayBars()
	if len(bars) == 0 || to != len(bars)-1 {
		return false
	}
	for i := range a.indicators {
		ind := &a.indicators[i]
		if ind.Hidden || ind.Kind != "chan" || !chanShowCallouts(ind.Params) {
			continue
		}
		s := a.seriesFor(ind)
		if a.chanShowPlan {
			side := 0
			if a.chanShort {
				side = 1
			}
			p := s.plans[side]
			if s.planReady && p.status != "" && p.entryLow > 0 && p.stop > 0 {
				return true
			}
			continue
		}
		if !a.chanDataFresh() || s.forecast.Status != "ready" {
			continue
		}
		if _, ok := a.activeChanForecastSide(s.forecast); ok {
			return true
		}
		if s.forecast.Support != nil || s.forecast.Resistance != nil {
			return true
		}
	}
	return false
}

func (a *application) chanCalloutLeft(plot ui.Rect, to int) (float32, float32) {
	width := chanCalloutWidth(plot.W)
	regions := a.vpvrRightRegions(plot, to)
	reserved := float32(0)
	for _, region := range regions {
		reserved = max(reserved, plot.X+plot.W-region.X)
	}
	gap := float32(8)
	if reserved > 0 {
		gap = 12
	}
	return max(plot.X+4, plot.X+plot.W-reserved-gap-width), width
}

// Every fixed right-side chart component can expose its occupied rectangle
// here. Rectangles use plot coordinates and do not include the price axis.
func (a *application) vpvrRightRegions(plot ui.Rect, to int) []ui.Rect {
	var regions []ui.Rect
	if a.chanCalloutsActive(to) {
		for i := range a.indicators {
			ind := &a.indicators[i]
			if !ind.Hidden && ind.Kind == "vpvr" {
				_, _, widthPct, _ := vpvrParams(ind)
				width := chanVPVRWidth(plot.W, widthPct, true)
				if width > 0 {
					regions = append(regions, ui.Rect{X: plot.X + plot.W - width, Y: plot.Y, W: width, H: plot.H})
				}
			}
		}
	}
	return regions
}

func (a *application) chartRightOverlayRegions(cv canvas) []ui.Rect {
	regions := a.vpvrRightRegions(cv.r, cv.to)
	if a.replay.active {
		if pill, ok := a.replayPill(cv.p, cv.r, cv.y, cv.k, float32(a.set.Chart.TextSize), cv.mid); ok {
			regions = append(regions, pill.outer)
		}
	}
	return regions
}

// Prefer moving the card group left; if there is no horizontal room, try
// moving it vertically while keeping each connector on its actual price.
func chanAvoidRightRegions(plot ui.Rect, left, width, top, bottom float32, regions []ui.Rect) (float32, float32) {
	shiftY := float32(0)
	const gap = float32(8)
	for _, r := range regions {
		if left+width <= r.X-gap || left >= r.X+r.W+gap || bottom+shiftY <= r.Y-gap || top+shiftY >= r.Y+r.H+gap {
			continue
		}
		if candidate := r.X - gap - width; candidate >= plot.X+4 {
			left = candidate
			continue
		}
		down := r.Y + r.H + gap - (top + shiftY)
		up := r.Y - gap - (bottom + shiftY)
		switch {
		case bottom+shiftY+down <= plot.Y+plot.H-4:
			shiftY += down
		case top+shiftY+up >= plot.Y+4:
			shiftY += up
		}
	}
	return left, shiftY
}

func (a *application) drawChanCallouts(cv canvas, header string, zoneLow, zoneHigh float64, zoneColor ui.Color, hasZone bool, tags []chanPriceTag) {
	if len(tags) == 0 {
		return
	}
	for i := range tags {
		tags[i].y = cv.y(tags[i].price)
	}
	slices.SortStableFunc(tags, func(x, y chanPriceTag) int { return cmp.Compare(x.y, y.y) })
	left, width := a.chanCalloutLeft(cv.r, cv.to)
	if width <= 0 {
		return
	}
	top, bottom := cv.r.Y+4, cv.r.Y+cv.r.H-4
	const height float32 = 34
	if bottom-top < height*float32(len(tags)) {
		return
	}
	for i := range tags {
		y := max(top, tags[i].y-height/2)
		if i > 0 {
			y = max(y, tags[i-1].y+height+2)
		}
		tags[i].y = y
	}
	if end := tags[len(tags)-1].y + height; end > bottom {
		delta := end - bottom
		for i := range tags {
			tags[i].y -= delta
		}
	}
	groupTop := tags[0].y
	occupiedWidth := width
	if header != "" {
		groupTop -= 15
		textWidth, _ := cv.p.MeasureText(0, span(header, 11, cv.k.text, 600))
		occupiedWidth = max(occupiedWidth, textWidth)
	}
	for _, tag := range tags {
		labelWidth, _ := cv.p.MeasureText(0, span(tag.label, 11, tag.color, 600))
		valueWidth, _ := cv.p.MeasureText(0, span(tag.value, 11, cv.k.text, 500))
		occupiedWidth = max(occupiedWidth, 5+max(labelWidth, valueWidth))
	}
	left, shiftY := chanAvoidRightRegions(cv.r, left, occupiedWidth, groupTop, tags[len(tags)-1].y+height, a.chartRightOverlayRegions(cv))
	for i := range tags {
		tags[i].y += shiftY
	}
	zoneStartX := max(cv.r.X, min(left-70, cv.x(max(cv.from, cv.to-20))))
	if hasZone && zoneHigh > zoneLow && zoneStartX < left {
		yTop := max(cv.r.Y, cv.y(zoneHigh))
		yBot := min(cv.r.Y+cv.r.H, cv.y(zoneLow))
		if yBot > yTop {
			cv.p.Fill(ui.Rect{X: zoneStartX, Y: yTop, W: left - zoneStartX, H: yBot - yTop}, zoneColor.Alpha(0.08), 0)
		}
	}
	if header != "" {
		cv.p.RichText(left, max(cv.r.Y, tags[0].y-15), 0, span(header, 11, cv.k.text, 600))
	}
	for _, tag := range tags {
		actual := cv.y(tag.price)
		if actual < cv.r.Y || actual > cv.r.Y+cv.r.H {
			continue
		}
		pattern := "dotted"
		if tag.dashed {
			pattern = "dashed"
		}
		if zoneStartX < left {
			dash(cv.p, zoneStartX, actual, left, actual, 1, tag.color.Alpha(.7), pattern)
		}
		strokeLine(cv.p, left-5, actual, left, tag.y+height/2, 1, tag.color, lineSolid)
		box := ui.Rect{X: left, Y: tag.y, W: width, H: height}
		cv.p.Fill(box, cv.k.bg, 3)
		strokeBox(cv.p, box, 1, tag.color, lineSolid)
		cv.p.RichText(left+5, tag.y+2, 0, span(tag.label, 11, tag.color, 600))
		cv.p.RichText(left+5, tag.y+17, 0, span(tag.value, 11, cv.k.text, 500))
	}
}

func (a *application) drawChanPlan(cv canvas, p chanPlan) {
	if p.status == "" || p.entryLow <= 0 || p.stop <= 0 {
		return
	}
	format := func(v float64) string { return formatPrice(v, a.chartDecimals(v)) }
	risk, profit := ui.Hex("#c33549"), ui.Hex("#087c67")
	entryColor := profit
	if !p.long {
		entryColor = risk
	}
	tags := []chanPriceTag{
		{label: lang.T("入场区间"), value: fmt.Sprintf("%s – %s", format(p.entryLow), format(p.entryHigh)), price: p.trigger, color: entryColor, dashed: true},
		{label: lang.T("止损价"), value: format(p.stop), price: p.stop, color: risk},
		{label: lang.T("第一止盈"), value: format(p.target1), price: p.target1, color: profit},
		{label: lang.T("第二止盈"), value: format(p.target2), price: p.target2, color: profit},
	}
	status := map[string]string{"waiting": "未触发", "triggered": "已触发", "invalidated": "已失效", "target": "目标已到"}[p.status]
	header := ""
	if status != "" {
		header = lang.T(status)
	}
	a.drawChanCallouts(cv, header, p.entryLow, p.entryHigh, entryColor, true, tags)
}

func (a *application) drawChanForecast(cv canvas, f chanForecast, dataFresh bool, snapshot chanForecastSnapshot) {
	if !dataFresh || f.Status != "ready" {
		return
	}
	format := func(v float64) string { return formatPrice(v, a.chartDecimals(v)) }
	risk, profit, warn := ui.Hex("#c33549"), ui.Hex("#087c67"), ui.Hex("#e49d27")
	if side, ok := a.activeChanForecastSide(f); ok {
		entryColor := profit
		if side.Side == "short" {
			entryColor = risk
		}
		tags := []chanPriceTag{
			{label: lang.T("入场区间"), value: fmt.Sprintf("%s – %s", format(side.ZoneLow), format(side.ZoneHigh)), price: side.TriggerPrice, color: entryColor, dashed: true},
			{label: lang.T("止损价"), value: format(side.InvalidationPrice), price: side.InvalidationPrice, color: risk},
			{label: chanForecastTargetLabel(0, side.Targets[0].Estimated), value: format(side.Targets[0].Price), price: side.Targets[0].Price, color: profit},
			{label: chanForecastTargetLabel(1, side.Targets[1].Estimated), value: format(side.Targets[1].Price), price: side.Targets[1].Price, color: profit},
		}
		header := chanForecastKindText(side)
		if side.Side != f.Direction {
			header += " · " + lang.T("备选")
		}
		if status := chanForecastSnapshotStatus(snapshot.Status); status != "" {
			header += " · " + lang.T(status)
		}
		a.drawChanCallouts(cv, header, side.ZoneLow, side.ZoneHigh, entryColor, true, tags)
		return
	}
	var tags []chanPriceTag
	if f.Support != nil {
		label := lang.T("参考支撑")
		if f.Support.Estimated {
			label = lang.T("参考支撑（估算）")
		}
		tags = append(tags, chanPriceTag{label: label, value: format(f.Support.Price), price: f.Support.Price, color: profit})
	}
	if f.Resistance != nil {
		label := lang.T("参考阻力")
		if f.Resistance.Estimated {
			label = lang.T("参考阻力（估算）")
		}
		tags = append(tags, chanPriceTag{label: label, value: format(f.Resistance.Price), price: f.Resistance.Price, color: warn})
	}
	a.drawChanCallouts(cv, lang.T("方向待明"), 0, 0, profit, false, tags)
}
