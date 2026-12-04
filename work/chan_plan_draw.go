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

func (a *application) drawChanCallouts(cv canvas, header string, zoneLow, zoneHigh float64, zoneColor ui.Color, hasZone bool, tags []chanPriceTag) {
	if len(tags) == 0 {
		return
	}
	for i := range tags {
		tags[i].y = cv.y(tags[i].price)
	}
	slices.SortStableFunc(tags, func(x, y chanPriceTag) int { return cmp.Compare(x.y, y.y) })
	width := float32(150)
	if cv.r.W < 300 {
		width = 110
	}
	left := cv.r.X + cv.r.W - width - 8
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
