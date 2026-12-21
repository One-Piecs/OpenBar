package main

import (
	"cmp"
	"fmt"
	"math"
	"slices"

	"candle/lang"
	"candle/market"
	"candle/pine"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	chanBoxForwardBars  = 4   // extends 4 bars past newest bar (matches Pine bar_index + 4)
	chanBoxMinWidth     = 48  // DIPs: readable minimum width when zoomed out
	chanTagTip          = 5   // triangular pointer width in DIPs
	chanTagLeader       = 4   // horizontal offset for de-overlapped connector lines
	chanTagGap          = 3   // minimum vertical gap between adjacent tag pills
	chanObstacleGap     = 14  // horizontal gap between Pine objects and shifted Chan box
	chanSideBoxMinWidth = 64  // compact minimum box width when shifted side-by-side
	chanSideBoxMaxWidth = 112 // maximum box width when shifted side-by-side
)

type chanZoneTag struct {
	text    string
	price   float64
	bg, fg  mygostyle.Color
	sp      ui.Span
	pillW   float32
	pillH   float32
	actualY float32
	drawY   float32
}

type chanTradeVisual struct {
	header      string
	startIdx    int
	lastIdx     int
	hasSetup    bool
	entry       float64
	entryLow    float64
	entryHigh   float64
	stop        float64
	target1     float64
	target2     float64
	refLow      float64
	refHigh     float64
	rewardLabel string
	riskLabel   string
	tags        []chanZoneTag
}

type chanPalette struct {
	bull, bullInk    mygostyle.Color
	t1Bg, t1Fg, t2Fg mygostyle.Color
	bear, bearInk    mygostyle.Color
	bearFg           mygostyle.Color
	entryBg, entryFg mygostyle.Color
	entryLine        mygostyle.Color
	warn, warnFg     mygostyle.Color
}

func blendOver(bg, fg mygostyle.Color, alpha float32) mygostyle.Color {
	a := min(max(alpha, 0), 1)
	inv := 1 - a
	return mygostyle.RGB(
		uint8(math.Round(float64(bg.R)*float64(inv)+float64(fg.R)*float64(a))),
		uint8(math.Round(float64(bg.G)*float64(inv)+float64(fg.G)*float64(a))),
		uint8(math.Round(float64(bg.B)*float64(inv)+float64(fg.B)*float64(a))),
	)
}

func chanVisualPalette(bg mygostyle.Color) chanPalette {
	var pal chanPalette
	if luma(bg) > 0.5 {
		pal.bull = mygostyle.Hex("#00d46a")
		pal.bullInk = mygostyle.Hex("#008f47")
		pal.bear = mygostyle.Hex("#ff5252")
		pal.bearInk = mygostyle.Hex("#d63646")
		pal.entryBg = mygostyle.Hex("#161b26")
		pal.entryFg = mygostyle.Hex("#f1f4f9")
		pal.entryLine = mygostyle.Hex("#161b26")
		pal.warn = mygostyle.Hex("#e49d27")
	} else {
		pal.bull = mygostyle.Hex("#00e676")
		pal.bullInk = mygostyle.Hex("#00e676")
		pal.bear = mygostyle.Hex("#ff5252")
		pal.bearInk = mygostyle.Hex("#ff6b6b")
		pal.entryBg = mygostyle.Hex("#262e3d")
		pal.entryFg = mygostyle.Hex("#e6e9ef")
		pal.entryLine = mygostyle.Hex("#cbd5e1")
		pal.warn = mygostyle.Hex("#f0b429")
	}
	pal.t1Bg = blendOver(bg, pal.bull, 0.55)
	pal.t1Fg = onColor(pal.t1Bg)
	pal.t2Fg = onColor(pal.bull)
	pal.bearFg = mygostyle.Hex("#ffffff")
	pal.warnFg = onColor(pal.warn)
	return pal
}

func chanFinitePos(v float64) bool {
	return v > 0 && !math.IsNaN(v) && !math.IsInf(v, 0)
}

func resolveBarIndex(bars []market.Bar, hintIdx int, ts int64) int {
	if len(bars) == 0 {
		return 0
	}
	last := len(bars) - 1
	if ts > 0 {
		if hintIdx >= 0 && hintIdx <= last && bars[hintIdx].T == ts {
			return hintIdx
		}
		i, found := slices.BinarySearchFunc(bars, ts, func(b market.Bar, t int64) int {
			return cmp.Compare(b.T, t)
		})
		if found {
			return i
		}
		if i <= 0 {
			return 0
		}
		if i > last {
			return last
		}
		return i
	}
	if hintIdx > 0 && hintIdx <= last {
		return hintIdx
	}
	return last
}

func chanPlanStartIndex(bars []market.Bar, p chanPlan) int {
	return resolveBarIndex(bars, p.GeneratedIndex, p.Generated)
}

func chanForecastStartIndex(bars []market.Bar, f chanForecast, snapshot chanForecastSnapshot) int {
	if snapshot.valid() && !snapshot.terminal() && snapshot.Forecast.LastClosedTime > 0 {
		return resolveBarIndex(bars, -1, snapshot.Forecast.LastClosedTime)
	}
	if f.LastClosedTime > 0 {
		return resolveBarIndex(bars, -1, f.LastClosedTime)
	}
	return max(0, len(bars)-1)
}

func (a *application) chanCalloutStartIndex(s *series, bars []market.Bar) (int, bool) {
	if len(bars) == 0 || !a.chanSeriesCalloutsVisible(s) {
		return 0, false
	}
	if a.chanShowPlan {
		plan, ok := a.chanChartPlan(s)
		if !ok {
			return 0, false
		}
		return chanPlanStartIndex(bars, plan), true
	}
	if !a.chanForecastChartVisible(s.forecast, a.chanDataFresh(), s.forecastSnapshot) {
		return 0, false
	}
	return chanForecastStartIndex(bars, s.forecast, s.forecastSnapshot), true
}

func (a *application) chanCalloutsActive(to int) bool {
	bars, _ := a.displayBars()
	if len(bars) == 0 {
		return false
	}
	for i := range a.indicators {
		ind := &a.indicators[i]
		if !a.indShown(ind) || ind.Kind != forkChanKind || !chanShowCallouts(ind.Params) {
			continue
		}
		s := a.seriesFor(ind)
		if startIdx, ok := a.chanCalloutStartIndex(s, bars); ok && to >= startIdx {
			return true
		}
	}
	return false
}

// Every fixed right-side chart component can expose its occupied rectangle
// here. Rectangles use plot coordinates and do not include the price axis.
func (a *application) vpvrRightRegions(plot ui.Rect) []ui.Rect {
	var regions []ui.Rect
	for i := range a.indicators {
		ind := &a.indicators[i]
		if a.indShown(ind) && ind.Kind == "vpvr" {
			_, _, widthPct, _ := vpvrParams(ind)
			width := max(0, plot.W*float32(widthPct/100))
			if width > 0 {
				regions = append(regions, ui.Rect{X: plot.X + plot.W - width, Y: plot.Y, W: width, H: plot.H})
			}
		}
	}
	return regions
}

func (a *application) paperOverlayRegions(cv canvas) []ui.Rect {
	sim, _, _ := a.paperShown()
	if sim == nil || len(a.bars) == 0 || len(sim.Positions) == 0 {
		return nil
	}
	cur := a.bars[len(a.bars)-1].C
	tagSize := max(float32(a.set.Chart.TextSize), 11.5)
	const (
		tagH     = float32(22)
		tagPad   = float32(7)
		tagRight = float32(32)
	)
	type tagSpan struct {
		y, at float32
		w     float32
	}
	var tags []tagSpan
	addStopTag := func(pos paperPosition, at float64, prefix string) {
		gain := pos.gain(at)
		s0 := span(prefix+" "+a.commaPrice(a.symbol, at), tagSize, cv.k.text, 600)
		s1 := span(formatSignedUSD(gain)+" ("+pctText(pos.movePct(at), 1)+")", tagSize, cv.k.text, 600)
		s2 := span("×", tagSize+1, cv.k.text, 600)
		w0, _ := paintTextSize(cv.p, 0, s0)
		w1, _ := paintTextSize(cv.p, 0, s1)
		w2, _ := paintTextSize(cv.p, 0, s2)
		tags = append(tags, tagSpan{y: cv.mid(cv.y(at)), w: w0 + w1 + w2 + 6*tagPad})
	}
	for _, pos := range sim.Positions {
		gain := pos.gain(cur)
		s0 := span(positionSideText(pos.Side)+" "+a.commaPrice(a.symbol, pos.Entry), tagSize, cv.k.text, 600)
		s1 := span(formatSignedUSD(gain)+" ("+pctText(pos.movePct(cur), 1)+")", tagSize, cv.k.text, 600)
		w := float32(0)
		for _, sp := range []ui.Span{s0, s1} {
			tw, _ := paintTextSize(cv.p, 0, sp)
			w += tw + 2*tagPad
		}
		if pos.TP == 0 {
			tw, _ := paintTextSize(cv.p, 0, span("TP", tagSize, cv.k.text, 700))
			w += tw + 2*tagPad
		}
		if pos.SL == 0 {
			tw, _ := paintTextSize(cv.p, 0, span("SL", tagSize, cv.k.text, 700))
			w += tw + 2*tagPad
		}
		tw, _ := paintTextSize(cv.p, 0, span("×", tagSize+1, cv.k.text, 600))
		w += tw + 2*tagPad
		tags = append(tags, tagSpan{y: cv.mid(cv.y(pos.Entry)), w: w})
		if pos.TP > 0 {
			addStopTag(pos, pos.TP, lang.T("止盈"))
		}
		if pos.SL > 0 {
			addStopTag(pos, pos.SL, lang.T("止损"))
		}
	}
	slices.SortStableFunc(tags, func(a, b tagSpan) int {
		return cmp.Compare(a.y, b.y)
	})
	bottom := cv.r.Y - tagH
	for i := range tags {
		tags[i].at = max(tags[i].y-tagH/2, bottom+tagH+2, cv.r.Y+4)
		bottom = tags[i].at
	}
	if over := bottom + tagH - (cv.r.Y + cv.r.H - 4); over > 0 && len(tags) > 0 {
		lift := min(over, tags[0].at-(cv.r.Y+4))
		for i := range tags {
			tags[i].at -= lift
		}
	}
	var out []ui.Rect
	for _, tg := range tags {
		if tg.y < cv.r.Y-tagH || tg.y > cv.r.Y+cv.r.H+tagH {
			continue
		}
		x := max(cv.r.X+8, cv.r.X+cv.r.W-tg.w-tagRight)
		out = append(out, ui.Rect{X: x, Y: tg.at, W: tg.w, H: tagH})
	}
	return out
}

func (a *application) chartRightOverlayRegions(cv canvas) []ui.Rect {
	regions := a.vpvrRightRegions(cv.r)
	regions = append(regions, a.paperOverlayRegions(cv)...)
	return regions
}

func chanBoxX(x func(int) float32, startIdx, lastIdx int) (x0, x1 float32) {
	x0 = x(startIdx)
	endIdx := max(lastIdx+chanBoxForwardBars, startIdx+chanBoxForwardBars)
	x1 = max(x(endIdx), x0+chanBoxMinWidth)
	return x0, x1
}

func layoutChanTagYs(tags []chanZoneTag, top, bottom float32) {
	if len(tags) == 0 {
		return
	}
	for i := range tags {
		half := tags[i].pillH / 2
		tags[i].drawY = min(max(tags[i].actualY, top+half), bottom-half)
	}
	for i := 1; i < len(tags); i++ {
		minY := tags[i-1].drawY + (tags[i-1].pillH+tags[i].pillH)/2 + chanTagGap
		if tags[i].drawY < minY {
			tags[i].drawY = minY
		}
	}
	last := len(tags) - 1
	if maxBottom := bottom - tags[last].pillH/2; tags[last].drawY > maxBottom {
		tags[last].drawY = maxBottom
		for i := last - 1; i >= 0; i-- {
			maxY := tags[i+1].drawY - (tags[i+1].pillH+tags[i].pillH)/2 - chanTagGap
			if tags[i].drawY > maxY {
				tags[i].drawY = maxY
			}
		}
	}
	if minTop := top + tags[0].pillH/2; tags[0].drawY < minTop {
		tags[0].drawY = minTop
	}
}

func formatChanR(r float64) string {
	if math.Abs(r-math.Round(r)) < 0.05 {
		return fmt.Sprintf("%.0f", math.Round(r))
	}
	return fmt.Sprintf("%.1f", r)
}

func formatChanEntryValue(low, high, trigger float64, format func(float64) string) string {
	if chanFinitePos(low) && chanFinitePos(high) {
		lo, hi := format(low), format(high)
		if lo != hi {
			return lo + "–" + hi
		}
		return lo
	}
	return format(trigger)
}

func newChanSetupVisual(header string, entry, entryLow, entryHigh, stop, target1, target2 float64, t1Est, t2Est bool, startIdx, lastIdx int, format func(float64) string, pal chanPalette) chanTradeVisual {
	vis := chanTradeVisual{
		header:    header,
		startIdx:  startIdx,
		lastIdx:   lastIdx,
		hasSetup:  true,
		entry:     entry,
		entryLow:  entryLow,
		entryHigh: entryHigh,
		stop:      stop,
		target1:   target1,
		target2:   target2,
		riskLabel: lang.T("风险 1R"),
	}
	if chanFinitePos(entry) && chanFinitePos(stop) && chanFinitePos(target2) {
		risk := math.Abs(entry - stop)
		reward := math.Abs(target2 - entry)
		if risk > 0 && reward > 0 {
			vis.rewardLabel = lang.F("收益 %sR", formatChanR(reward/risk))
		}
	}
	if chanFinitePos(target2) {
		prefix := "T2"
		if t2Est {
			prefix = lang.T("T2(估)")
		}
		vis.tags = append(vis.tags, chanZoneTag{text: prefix + " " + format(target2), price: target2, bg: pal.bull, fg: pal.t2Fg})
	}
	if chanFinitePos(target1) {
		prefix := "T1"
		if t1Est {
			prefix = lang.T("T1(估)")
		}
		vis.tags = append(vis.tags, chanZoneTag{text: prefix + " " + format(target1), price: target1, bg: pal.t1Bg, fg: pal.t1Fg})
	}
	if chanFinitePos(entry) {
		vis.tags = append(vis.tags, chanZoneTag{
			text:  lang.T("入场") + " " + formatChanEntryValue(entryLow, entryHigh, entry, format),
			price: entry,
			bg:    pal.entryBg,
			fg:    pal.entryFg,
		})
	}
	if chanFinitePos(stop) {
		vis.tags = append(vis.tags, chanZoneTag{text: lang.T("止损|标") + " " + format(stop), price: stop, bg: pal.bear, fg: pal.bearFg})
	}
	return vis
}

func chanPlanVisual(p chanPlan, startIdx, lastIdx int, format func(float64) string, bg mygostyle.Color) chanTradeVisual {
	pal := chanVisualPalette(bg)
	entry := p.Trigger
	if !chanFinitePos(entry) {
		entry = p.EntryLow
	}
	header := lang.T("缠论") + " · " + lang.T("做多")
	if !p.Long {
		header = lang.T("缠论") + " · " + lang.T("做空")
	}
	if status := map[string]string{"waiting": "未触发", "triggered": "已触发", "invalidated": "已失效", "target": "目标已到"}[p.Status]; status != "" {
		header += " · " + lang.T(status)
	}
	return newChanSetupVisual(header, entry, p.EntryLow, p.EntryHigh, p.Stop, p.Target1, p.Target2, false, false, startIdx, lastIdx, format, pal)
}

func chanForecastVisual(f chanForecast, side *chanForecastSide, snapshot chanForecastSnapshot, startIdx, lastIdx int, format func(float64) string, bg mygostyle.Color) chanTradeVisual {
	pal := chanVisualPalette(bg)
	if side != nil {
		entry := side.TriggerPrice
		if !chanFinitePos(entry) {
			entry = side.ZoneLow
		}
		header := lang.T("缠论") + " · " + chanForecastKindText(*side)
		if side.Side != f.Direction {
			header += " · " + lang.T("备选")
		}
		if status := chanForecastSnapshotStatus(snapshot.Status); status != "" {
			header += " · " + lang.T(status)
		}
		return newChanSetupVisual(
			header,
			entry,
			side.ZoneLow,
			side.ZoneHigh,
			side.InvalidationPrice,
			side.Targets[0].Price,
			side.Targets[1].Price,
			side.Targets[0].Estimated,
			side.Targets[1].Estimated,
			startIdx,
			lastIdx,
			format,
			pal,
		)
	}
	vis := chanTradeVisual{
		header:   lang.T("缠论") + " · " + lang.T("方向待明"),
		startIdx: startIdx,
		lastIdx:  lastIdx,
	}
	if f.Support != nil && chanFinitePos(f.Support.Price) {
		prefix := lang.T("支撑|标")
		if f.Support.Estimated {
			prefix = lang.T("支撑(估)")
		}
		vis.tags = append(vis.tags, chanZoneTag{text: prefix + " " + format(f.Support.Price), price: f.Support.Price, bg: pal.bull, fg: pal.t2Fg})
	}
	if f.Resistance != nil && chanFinitePos(f.Resistance.Price) {
		prefix := lang.T("阻力|标")
		if f.Resistance.Estimated {
			prefix = lang.T("阻力(估)")
		}
		vis.tags = append(vis.tags, chanZoneTag{text: prefix + " " + format(f.Resistance.Price), price: f.Resistance.Price, bg: pal.warn, fg: pal.warnFg})
	}
	if f.Support != nil && f.Resistance != nil && chanFinitePos(f.Support.Price) && chanFinitePos(f.Resistance.Price) && f.Resistance.Price > f.Support.Price {
		vis.refLow, vis.refHigh = f.Support.Price, f.Resistance.Price
	}
	return vis
}

func intersectChanRect(a, b ui.Rect) ui.Rect {
	x0, y0 := max(a.X, b.X), max(a.Y, b.Y)
	x1, y1 := min(a.X+a.W, b.X+b.W), min(a.Y+a.H, b.Y+b.H)
	return ui.Rect{X: x0, Y: y0, W: max(0, x1-x0), H: max(0, y1-y0)}
}

func drawChanPointerTag(p *ui.Painter, anchorX float32, tag chanZoneTag) {
	tipX := anchorX
	if math.Abs(float64(tag.drawY-tag.actualY)) > 1.5 {
		tipX = anchorX + chanTagLeader
		strokeLine(p, anchorX, tag.actualY, tipX, tag.drawY, 1, tag.bg, lineSolid)
	}
	var path ui.Path
	p.FillPath(
		path.MoveTo(tipX, tag.drawY).
			LineTo(tipX+chanTagTip, tag.drawY-4.5).
			LineTo(tipX+chanTagTip, tag.drawY+4.5).
			Close(),
		tag.bg,
	)
	pill := ui.Rect{
		X: tipX + chanTagTip - 1,
		Y: tag.drawY - tag.pillH/2,
		W: tag.pillW,
		H: tag.pillH,
	}
	p.Fill(pill, tag.bg, 4)
	label(p, pill.X+pill.W/2, tag.drawY, tag.sp, alignCenter)
}

func pineLabelRect(cv canvas, s *series, lb pine.Label) (ui.Rect, bool) {
	if lb.Style == pine.LabelNone {
		return ui.Rect{}, false
	}
	if _, filled := toColor(lb.Color); !filled {
		return ui.Rect{}, false
	}
	x := cv.x(lb.X)
	loc := lb.YLoc
	if !cv.main && loc != pine.LocAbsolute {
		loc = map[int]int{pine.LocAboveBar: pine.LocTop, pine.LocBelowBar: pine.LocBottom}[loc]
	}
	var y float32
	switch loc {
	case pine.LocAboveBar:
		y = cv.y(barHigh(s, lb.X)) - 4
	case pine.LocBelowBar:
		y = cv.y(barLow(s, lb.X)) + 4
	case pine.LocTop:
		y = cv.r.Y + 4
	case pine.LocBottom:
		y = cv.r.Y + cv.r.H - 4
	default:
		y = cv.y(lb.Y)
	}
	if math.IsNaN(float64(x)) || math.IsNaN(float64(y)) {
		return ui.Rect{}, false
	}
	fs := float32(lb.Size)
	if lb.Size <= 5 {
		fs = labelFont[max(lb.Size, 0)]
	}
	w, th := paintTextSize(cv.p, 0, span(lb.Text, fs, cv.k.text, 500))
	bw, bh := w+fs, th+fs*0.6
	const tip = float32(5)
	var r ui.Rect
	switch lb.Style {
	case pine.ShapeLabelDown:
		r = ui.Rect{X: x - bw/2, Y: y - tip - bh, W: bw, H: tip + bh}
	case pine.ShapeLabelUp:
		r = ui.Rect{X: x - bw/2, Y: y, W: bw, H: tip + bh}
	case pine.LabelLeft:
		r = ui.Rect{X: x, Y: y - bh/2, W: tip + bw, H: bh}
	case pine.LabelRight:
		r = ui.Rect{X: x - tip - bw, Y: y - bh/2, W: tip + bw, H: bh}
	case pine.LabelCenter:
		r = ui.Rect{X: x - bw/2, Y: y - bh/2, W: bw, H: bh}
	default:
		sz := shapeSizes[min(max(lb.Size, 0), len(shapeSizes)-1)]
		topY := y - sz/2
		if lb.Text != "" {
			topY = y - sz/2 - th - 2
		}
		width := max(sz, w)
		r = ui.Rect{X: x - width/2, Y: topY, W: width, H: (y + sz/2) - topY}
	}
	return r, r.W > 0 && r.H > 0
}

func (a *application) pineOverlayObstacleRects(cv canvas) []ui.Rect {
	var rects []ui.Rect
	for i := range a.indicators {
		ind := &a.indicators[i]
		if !a.indShown(ind) || ind.Kind == forkChanKind {
			continue
		}
		k, ok := kindOf(ind.Kind)
		if !ok || k.script == nil {
			continue
		}
		s := a.chartSeriesFor(ind)
		if s == nil || s.vm == nil || s.vm.Err != nil {
			continue
		}
		objs := s.drawingObjects()
		if !ind.itemHidden("boxes") {
			for _, b := range objs.boxes {
				if !onCandles(k.pane, b.Overlay) || b.Extend == pine.ExtendRight || b.Extend == pine.ExtendBoth {
					continue
				}
				lo, hi := min(b.Left, b.Right), max(b.Left, b.Right)
				if hi < cv.from-1 || lo > cv.to+50 {
					continue
				}
				bx0, bx1 := cv.x(lo), cv.x(hi)
				by0, by1 := cv.y(max(b.Top, b.Bottom)), cv.y(min(b.Top, b.Bottom))
				if math.IsNaN(float64(bx0)) || math.IsNaN(float64(bx1)) || math.IsNaN(float64(by0)) || math.IsNaN(float64(by1)) {
					continue
				}
				if bx1 <= bx0 || by1 <= by0 || bx1-bx0 > cv.r.W*0.75 {
					continue
				}
				_, bgOK := toColor(b.Bg)
				_, bcOK := toColor(b.Border)
				if !bgOK && (!bcOK || b.BorderWidth <= 0) {
					continue
				}
				rects = append(rects, ui.Rect{X: bx0, Y: by0, W: bx1 - bx0, H: by1 - by0})
			}
		}
		if !ind.itemHidden("labels") {
			for _, lb := range objs.labels {
				if !onCandles(k.pane, lb.Overlay) || lb.X < cv.from-50 || lb.X > cv.to+50 {
					continue
				}
				if r, ok := pineLabelRect(cv, s, lb); ok {
					rects = append(rects, r)
				}
			}
		}
	}
	return rects
}

func chanAvoidPineRects(x0, x1, top, bottom, tagFootprintW, maxSideW float32, obstacles []ui.Rect) (nx0, nx1 float32, shifted bool) {
	if len(obstacles) == 0 || bottom <= top {
		return x0, x1, false
	}
	vOverlaps := func(r ui.Rect) bool {
		return bottom+4 > r.Y && top-4 < r.Y+r.H
	}
	overlapsAny := false
	for _, r := range obstacles {
		if vOverlaps(r) && x0 < r.X+r.W+4 && x1+tagFootprintW > r.X-4 {
			overlapsAny = true
			break
		}
	}
	if !overlapsAny {
		return x0, x1, false
	}
	sideW := min(max(x1-x0, chanSideBoxMinWidth), max(chanSideBoxMinWidth, maxSideW))
	candX0 := x0
	for range len(obstacles) + 1 {
		moved := false
		for _, r := range obstacles {
			if !vOverlaps(r) {
				continue
			}
			if candX0 < r.X+r.W+chanObstacleGap && candX0+sideW+tagFootprintW > r.X-4 {
				if next := r.X + r.W + chanObstacleGap; next > candX0 {
					candX0 = next
					moved = true
				}
			}
		}
		if !moved {
			break
		}
	}
	return candX0, candX0 + sideW, true
}

func chanHeaderRect(x1, boxTop, boxBot, width, height float32, tags []chanZoneTag, plot ui.Rect, obstacles []ui.Rect) (ui.Rect, bool) {
	for _, tag := range tags {
		boxTop = min(boxTop, tag.drawY-tag.pillH/2)
		boxBot = max(boxBot, tag.drawY+tag.pillH/2)
	}
	for _, y := range []float32{boxTop - height - 4, boxBot + 4} {
		r := ui.Rect{X: x1 + chanTagTip - 1, Y: y, W: width, H: height}
		if y < plot.Y+2 || y+height > plot.Y+plot.H-2 {
			continue
		}
		clear := true
		for _, obstacle := range obstacles {
			if meets(r, obstacle) {
				clear = false
				break
			}
		}
		if clear {
			return r, true
		}
	}
	return ui.Rect{}, false
}

func (a *application) drawChanTradeVisual(cv canvas, vis chanTradeVisual) {
	x0, x1 := chanBoxX(cv.x, vis.startIdx, vis.lastIdx)
	if math.IsNaN(float64(x0)) || math.IsNaN(float64(x1)) {
		return
	}

	var visible []chanZoneTag
	var maxTagW float32
	for _, t := range vis.tags {
		actualY := cv.y(t.price)
		if math.IsNaN(float64(actualY)) || actualY < cv.r.Y || actualY > cv.r.Y+cv.r.H {
			continue
		}
		t.actualY = actualY
		t.sp = span(t.text, 11, t.fg, 500)
		tw, th := paintTextSize(cv.p, 0, t.sp)
		t.pillW, t.pillH = tw+12, th+6
		maxTagW = max(maxTagW, t.pillW)
		visible = append(visible, t)
	}

	var tagFootprintW float32
	if len(visible) > 0 {
		slices.SortStableFunc(visible, func(a, b chanZoneTag) int { return cmp.Compare(a.actualY, b.actualY) })
		layoutChanTagYs(visible, cv.r.Y+4, cv.r.Y+cv.r.H-4)
		tagFootprintW = chanTagTip + maxTagW
		for _, t := range visible {
			if math.Abs(float64(t.drawY-t.actualY)) > 1.5 {
				tagFootprintW += chanTagLeader
				break
			}
		}
	}

	pal := chanVisualPalette(cv.k.bg)
	hasBounds := false
	var boxTop, boxBot float32
	trackY := func(y float32) {
		if math.IsNaN(float64(y)) {
			return
		}
		if !hasBounds {
			boxTop, boxBot, hasBounds = y, y, true
			return
		}
		boxTop = min(boxTop, y)
		boxBot = max(boxBot, y)
	}
	if vis.hasSetup && chanFinitePos(vis.entry) {
		trackY(cv.y(vis.entry))
		if chanFinitePos(vis.target2) {
			trackY(cv.y(vis.target2))
		}
		if chanFinitePos(vis.target1) {
			trackY(cv.y(vis.target1))
		}
		if chanFinitePos(vis.stop) {
			trackY(cv.y(vis.stop))
		}
		if chanFinitePos(vis.entryLow) && chanFinitePos(vis.entryHigh) && vis.entryHigh > vis.entryLow {
			trackY(cv.y(vis.entryLow))
			trackY(cv.y(vis.entryHigh))
		}
	} else if vis.refHigh > vis.refLow {
		trackY(cv.y(vis.refHigh))
		trackY(cv.y(vis.refLow))
	} else {
		for _, t := range visible {
			trackY(t.actualY)
		}
	}

	var hSpan ui.Span
	var header ui.Rect
	hasHeader := false
	if vis.header != "" && hasBounds {
		hSpan = span(vis.header, 10.5, pal.entryFg, 600)
		hw, hh := paintTextSize(cv.p, 0, hSpan)
		header, hasHeader = chanHeaderRect(x1, boxTop, boxBot, hw+10, hh+4, visible, cv.r, a.chanHeaderObstacles())
		header.W, header.H = hw+10, hh+4
		tagFootprintW = max(tagFootprintW, chanTagTip-1+header.W)
	}

	groupTop, groupBot := boxTop, boxBot
	hasGroup := hasBounds
	expandGroupY := func(lo, hi float32) {
		if !hasGroup {
			groupTop, groupBot, hasGroup = lo, hi, true
			return
		}
		groupTop = min(groupTop, lo)
		groupBot = max(groupBot, hi)
	}
	if hasHeader {
		expandGroupY(header.Y, header.Y+header.H)
	}
	for _, t := range visible {
		expandGroupY(t.drawY-t.pillH/2, t.drawY+t.pillH/2)
	}
	if hasGroup {
		maxSideW := min(float32(chanSideBoxMaxWidth), max(float32(chanSideBoxMinWidth), float32(chanBoxForwardBars)*cv.sp))
		pineObstacles := a.pineOverlayObstacleRects(cv)
		for range len(pineObstacles) + 2 {
			if vis.header != "" && hasBounds {
				width, height := header.W, header.H
				header, hasHeader = chanHeaderRect(x1, boxTop, boxBot, width, height, visible, cv.r, a.chanHeaderObstacles())
				header.W, header.H = width, height
				if hasHeader {
					expandGroupY(header.Y, header.Y+header.H)
				}
			}
			nx0, nx1, shifted := chanAvoidPineRects(x0, x1, groupTop, groupBot, tagFootprintW, maxSideW, pineObstacles)
			x0, x1 = nx0, nx1
			if !shifted {
				break
			}
		}
	}
	if x0 > cv.r.X+cv.r.W || x1+tagFootprintW+4 < cv.r.X {
		return
	}

	visiblePlot := ui.Rect{
		X: max(x0, cv.r.X),
		Y: cv.r.Y,
		W: max(0, min(x1, cv.r.X+cv.r.W)-max(x0, cv.r.X)),
		H: cv.r.H,
	}
	rectBetween := func(ya, yb float32) ui.Rect {
		return ui.Rect{X: x0, Y: min(ya, yb), W: x1 - x0, H: float32(math.Abs(float64(yb - ya)))}
	}

	if vis.hasSetup && chanFinitePos(vis.entry) {
		yEntry := cv.y(vis.entry)

		if chanFinitePos(vis.target2) {
			yT2 := cv.y(vis.target2)
			rewardRect := rectBetween(yEntry, yT2)
			if rewardRect.H >= 1 {
				cv.p.Fill(rewardRect, pal.bull.Alpha(0.14), 0)
				strokeBox(cv.p, rewardRect, 1, pal.bull.Alpha(0.7), lineDashed)
			}
			visReward := intersectChanRect(rewardRect, visiblePlot)
			var rSpan ui.Span
			var rw, rh, rcx, rcy float32
			drawRewardText := false
			if vis.rewardLabel != "" {
				rSpan = span(vis.rewardLabel, 10.5, pal.bullInk, 500)
				rw, rh = paintTextSize(cv.p, 0, rSpan)
				if visReward.W >= rw+6 && visReward.H >= rh+4 {
					drawRewardText = true
					rcx, rcy = visReward.X+visReward.W/2, visReward.Y+visReward.H/2
				}
			}
			if chanFinitePos(vis.target1) {
				yT1 := cv.y(vis.target1)
				if yT1 > rewardRect.Y+1 && yT1 < rewardRect.Y+rewardRect.H-1 {
					midT1 := cv.mid(yT1)
					t1Col := pal.bull.Alpha(0.75)
					if drawRewardText && math.Abs(float64(midT1-rcy)) < float64(rh)*0.65 {
						if gapL := rcx - rw/2 - 4; gapL > x0 {
							dash(cv.p, x0, midT1, gapL, midT1, 1, t1Col, "dashed")
						}
						if gapR := rcx + rw/2 + 4; x1 > gapR {
							dash(cv.p, gapR, midT1, x1, midT1, 1, t1Col, "dashed")
						}
					} else {
						dash(cv.p, x0, midT1, x1, midT1, 1, t1Col, "dashed")
					}
				}
			}
			if drawRewardText {
				cv.p.Clip(visReward, 0, func() {
					label(cv.p, rcx, rcy, rSpan, alignCenter)
				})
			}
		}

		if chanFinitePos(vis.stop) {
			yStop := cv.y(vis.stop)
			riskRect := rectBetween(yEntry, yStop)
			if riskRect.H >= 1 {
				cv.p.Fill(riskRect, pal.bear.Alpha(0.15), 0)
				strokeBox(cv.p, riskRect, 1, pal.bear.Alpha(0.7), lineDashed)
			}
			visRisk := intersectChanRect(riskRect, visiblePlot)
			if vis.riskLabel != "" {
				kSpan := span(vis.riskLabel, 10.5, pal.bearInk, 500)
				kw, kh := paintTextSize(cv.p, 0, kSpan)
				if visRisk.W >= kw+6 && visRisk.H >= kh+4 {
					cv.p.Clip(visRisk, 0, func() {
						label(cv.p, visRisk.X+visRisk.W/2, visRisk.Y+visRisk.H/2, kSpan, alignCenter)
					})
				}
			}
		}

		if chanFinitePos(vis.entryLow) && chanFinitePos(vis.entryHigh) && vis.entryHigh > vis.entryLow {
			yEL, yEH := cv.y(vis.entryLow), cv.y(vis.entryHigh)
			if strip := rectBetween(yEH, yEL); strip.H >= 1 {
				cv.p.Fill(strip, pal.entryLine.Alpha(0.09), 0)
			}
		}
		midEntry := cv.mid(yEntry)
		strokeLine(cv.p, x0, midEntry, x1, midEntry, 1, pal.entryLine.Alpha(0.65), lineSolid)
	} else if vis.refHigh > vis.refLow {
		yTop, yBot := cv.y(vis.refHigh), cv.y(vis.refLow)
		box := rectBetween(yTop, yBot)
		if box.H >= 1 {
			cv.p.Fill(box, cv.k.muted.Alpha(0.07), 0)
		}
		dash(cv.p, x0, cv.mid(yTop), x1, cv.mid(yTop), 1, pal.warn.Alpha(0.75), "dashed")
		dash(cv.p, x0, cv.mid(yBot), x1, cv.mid(yBot), 1, pal.bull.Alpha(0.75), "dashed")
	} else {
		for _, t := range visible {
			dash(cv.p, x0, cv.mid(t.actualY), x1, cv.mid(t.actualY), 1, t.bg.Alpha(0.75), "dashed")
		}
	}

	if hasHeader {
		cv.p.Fill(header, pal.entryBg.Alpha(0.88), 3)
		label(cv.p, header.X+header.W/2, header.Y+header.H/2, hSpan, alignCenter)
	}

	for _, t := range visible {
		drawChanPointerTag(cv.p, x1, t)
	}
}

func (a *application) drawChanPlan(cv canvas, bars []market.Bar, startIdx int, p chanPlan) {
	if !chanPlanChartVisible(p) || len(bars) == 0 {
		return
	}
	format := func(v float64) string { return formatPrice(v, a.chartDecimals(v)) }
	vis := chanPlanVisual(p, startIdx, len(bars)-1, format, cv.k.bg)
	a.drawChanTradeVisual(cv, vis)
}

func (a *application) drawChanForecast(cv canvas, bars []market.Bar, startIdx int, f chanForecast, dataFresh bool, snapshot chanForecastSnapshot) {
	if !a.chanForecastChartVisible(f, dataFresh, snapshot) || len(bars) == 0 {
		return
	}
	format := func(v float64) string { return formatPrice(v, a.chartDecimals(v)) }
	var selected *chanForecastSide
	if side, ok := a.activeChanForecastSide(f); ok {
		selected = &side
	}
	vis := chanForecastVisual(f, selected, snapshot, startIdx, len(bars)-1, format, cv.k.bg)
	a.drawChanTradeVisual(cv, vis)
}
