package main

import (
	"fmt"
	"math"
	"strings"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"candle/lang"
	"candle/market"
)

func stockFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func stockFormatCompact(v float64, decimals int) string {
	if !stockFinite(v) {
		return "—"
	}
	sign := ""
	if v < 0 {
		sign = "-"
		v = -v
	}
	type unit struct {
		scale  float64
		suffix string
	}
	units := []unit{
		{1e12, " T"},
		{1e9, " B"},
		{1e6, " M"},
		{1e3, " K"},
	}
	for _, u := range units {
		if v >= u.scale {
			return fmt.Sprintf("%s%.*f%s", sign, decimals, v/u.scale, u.suffix)
		}
	}
	return fmt.Sprintf("%s%.*f", sign, decimals, v)
}

func shortDetailDateLabel(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 10 && s[4] == '-' && s[7] == '-' {
		m := strings.TrimPrefix(s[5:7], "0")
		d := strings.TrimPrefix(s[8:10], "0")
		return m + "-" + d
	}
	return s
}

func computeAxisRange(minV, maxV float64, includeZero bool) (float64, float64) {
	if !stockFinite(minV) || !stockFinite(maxV) {
		return 0, 1
	}
	if includeZero {
		if minV > 0 {
			minV = 0
		}
		if maxV < 0 {
			maxV = 0
		}
	}
	if maxV <= minV {
		pad := math.Abs(minV) * 0.2
		if pad < 1 {
			pad = 1
		}
		return minV - pad, maxV + pad
	}
	span := maxV - minV
	return minV, maxV + span*0.08
}

func drawRightAxisGrid(p *ui.Painter, plot ui.Rect, axisX float32, k palette, minV, maxV float64, ticks int, dotted bool, fmtTick func(float64) string) func(float64) float32 {
	if ticks < 2 {
		ticks = 4
	}
	yOf := func(v float64) float32 {
		if maxV <= minV {
			return plot.Y + plot.H
		}
		frac := (v - minV) / (maxV - minV)
		return plot.Y + plot.H - float32(frac)*plot.H
	}
	for i := 0; i <= ticks; i++ {
		val := minV + (maxV-minV)*float64(i)/float64(ticks)
		yy := yOf(val)
		if dotted {
			dash(p, plot.X, yy, plot.X+plot.W, yy, 1, k.grid, "2,3")
		} else {
			col := k.grid
			if math.Abs(val) < (maxV-minV)*1e-6 && minV < 0 {
				col = k.line
			}
			p.Line(plot.X, yy, plot.X+plot.W, yy, 1, col)
		}
		label(p, axisX, yy, span(fmtTick(val), 10, k.muted, 400), alignEnd)
	}
	return yOf
}

// fillRingSector draws an annular sector centered at (cx, cy) over [startRad, endRad].
func fillRingSector(p *ui.Painter, cx, cy, rInner, rOuter, startRad, endRad float32, c mygostyle.Color) {
	if rOuter <= rInner || endRad <= startRad {
		return
	}
	spanRad := float64(endRad - startRad)
	steps := max(8, int(math.Ceil(spanRad/0.09)))
	var path ui.Path
	for i := 0; i <= steps; i++ {
		a := float64(startRad) + spanRad*float64(i)/float64(steps)
		px := cx + rOuter*float32(math.Cos(a))
		py := cy + rOuter*float32(math.Sin(a))
		if i == 0 {
			path.MoveTo(px, py)
		} else {
			path.LineTo(px, py)
		}
	}
	for i := steps; i >= 0; i-- {
		a := float64(startRad) + spanRad*float64(i)/float64(steps)
		px := cx + rInner*float32(math.Cos(a))
		py := cy + rInner*float32(math.Sin(a))
		path.LineTo(px, py)
	}
	path.Close()
	p.FillPath(&path, c)
}

func drawVolumeCompareBar(p *ui.Painter, r ui.Rect, k palette, vol, avgVol float64) {
	if r.W <= 4 || r.H <= 2 {
		return
	}
	if !stockFinite(vol) || vol < 0 {
		vol = 0
	}
	if !stockFinite(avgVol) || avgVol < 0 {
		avgVol = 0
	}
	total := vol + avgVol
	if total <= 0 {
		p.Fill(r, k.chip, r.H/2)
		return
	}
	gap := float32(2)
	avail := r.W - gap
	if avail <= 4 {
		p.Fill(r, k.accent, r.H/2)
		return
	}
	frac := vol / total
	if frac < 0.08 {
		frac = 0.08
	} else if frac > 0.92 {
		frac = 0.92
	}
	leftW := avail * float32(frac)
	rightW := avail - leftW
	rad := r.H / 2
	p.Fill(ui.Rect{X: r.X, Y: r.Y, W: leftW, H: r.H}, k.accent, rad)
	p.Fill(ui.Rect{X: r.X + leftW + gap, Y: r.Y, W: rightW, H: r.H}, k.up, rad)
}

func drawEPSChart(p *ui.Painter, r ui.Rect, k palette, pts []market.StockEarningsItem) {
	if r.W <= 40 || r.H <= 40 || len(pts) == 0 {
		return
	}
	if len(pts) > 5 {
		pts = pts[len(pts)-5:]
	}
	minV, maxV := math.Inf(1), math.Inf(-1)
	for _, pt := range pts {
		if pt.Actual != nil && stockFinite(*pt.Actual) {
			minV = min(minV, *pt.Actual)
			maxV = max(maxV, *pt.Actual)
		}
		if pt.Estimate != nil && stockFinite(*pt.Estimate) {
			minV = min(minV, *pt.Estimate)
			maxV = max(maxV, *pt.Estimate)
		}
	}
	if math.IsInf(minV, 1) || math.IsInf(maxV, -1) {
		return
	}
	includeZero := minV >= 0
	minV, maxV = computeAxisRange(minV, maxV, includeZero)

	const axisW = float32(42)
	const padTop = float32(8)
	const padBot = float32(20)
	plot := ui.Rect{X: r.X + 4, Y: r.Y + padTop, W: max(20, r.W-axisW-8), H: max(20, r.H-padTop-padBot)}
	yOf := drawRightAxisGrid(p, plot, r.X+r.W-2, k, minV, maxV, 4, false, func(v float64) string {
		return fmt.Sprintf("%.2f", v)
	})

	colW := plot.W / float32(len(pts))
	for i, pt := range pts {
		cx := plot.X + (float32(i)+0.5)*colW
		if pt.Estimate != nil && stockFinite(*pt.Estimate) {
			var ring ui.Path
			ring.Circle(cx, yOf(*pt.Estimate), 5)
			p.StrokePath(&ring, 1.6, k.muted)
		}
		if pt.Actual != nil && stockFinite(*pt.Actual) {
			dotCol := k.up
			if pt.Estimate != nil && stockFinite(*pt.Estimate) && *pt.Actual < *pt.Estimate {
				dotCol = k.down
			}
			var dot ui.Path
			dot.Circle(cx, yOf(*pt.Actual), 5)
			p.FillPath(&dot, dotCol)
		}
		if pt.Label != "" {
			label(p, cx, r.Y+r.H-8, span(pt.Label, 10, k.muted, 400), alignCenter)
		}
	}
}

func drawDividendDonut(p *ui.Painter, r ui.Rect, k palette, payoutPct float64) {
	if r.W <= 30 || r.H <= 30 || !stockFinite(payoutPct) {
		return
	}
	cx := r.X + r.W/2
	cy := r.Y + r.H/2
	outerR := min(r.W, r.H) * 0.44
	if outerR < 18 {
		outerR = 18
	}
	innerR := outerR * 0.68

	clamped := math.Max(0, math.Min(100, payoutPct))
	start := float32(-math.Pi / 2)
	fullEnd := start + float32(2*math.Pi)
	sweep := float32(2 * math.Pi * clamped / 100)

	fillRingSector(p, cx, cy, innerR, outerR, start, fullEnd, k.muted.Alpha(0.28))
	ringCol := k.up
	if payoutPct > 100 {
		ringCol = k.amber
	}
	if sweep > 0.01 {
		fillRingSector(p, cx, cy, innerR, outerR, start, start+sweep, ringCol)
	}

	txt := fmt.Sprintf("%.2f%%", payoutPct)
	sp := span(txt, 14, ringCol, 700)
	label(p, cx, cy, sp, alignCenter)
}

func drawFinancialsChart(
	p *ui.Painter, r ui.Rect, k palette, mode int,
	income []market.StockIncomePoint,
	balance []market.StockBalancePoint,
	cashflow []market.StockCashFlowPoint,
) {
	if r.W <= 50 || r.H <= 40 {
		return
	}
	type barPair struct {
		label string
		a     *float64
		b     *float64
		line  *float64
	}
	var pairs []barPair
	colA, colB := k.accent, k.up
	switch mode {
	case 1:
		colA, colB = k.accent, k.down
		for _, pt := range balance {
			pairs = append(pairs, barPair{label: pt.Label, a: pt.Assets, b: pt.Liabilities, line: pt.DebtRatio})
		}
	case 2:
		colA, colB = k.accent, k.up
		for _, pt := range cashflow {
			pairs = append(pairs, barPair{label: pt.Label, a: pt.Operating, b: pt.FreeCF})
		}
	default:
		colA, colB = k.accent, k.up
		for _, pt := range income {
			pairs = append(pairs, barPair{label: pt.Label, a: pt.Revenue, b: pt.NetIncome, line: pt.NetMargin})
		}
	}
	if len(pairs) == 0 {
		return
	}
	if len(pairs) > 5 {
		pairs = pairs[len(pairs)-5:]
	}

	minV, maxV := math.Inf(1), math.Inf(-1)
	lMin, lMax := math.Inf(1), math.Inf(-1)
	for _, pt := range pairs {
		for _, v := range []*float64{pt.a, pt.b} {
			if v != nil && stockFinite(*v) {
				minV = min(minV, *v)
				maxV = max(maxV, *v)
			}
		}
		if pt.line != nil && stockFinite(*pt.line) {
			lMin = min(lMin, *pt.line)
			lMax = max(lMax, *pt.line)
		}
	}
	if math.IsInf(minV, 1) || math.IsInf(maxV, -1) {
		return
	}
	minV, maxV = computeAxisRange(minV, maxV, true)

	const axisW = float32(52)
	const padTop = float32(8)
	const padBot = float32(20)
	plot := ui.Rect{X: r.X + 4, Y: r.Y + padTop, W: max(24, r.W-axisW-8), H: max(20, r.H-padTop-padBot)}
	yOf := drawRightAxisGrid(p, plot, r.X+r.W-2, k, minV, maxV, 4, false, func(v float64) string {
		if math.Abs(v) < 1e-6 {
			return "0.00"
		}
		return stockFormatCompact(v, 2)
	})
	zeroY := yOf(0)

	colW := plot.W / float32(len(pairs))
	barW := min(float32(11), max(float32(4), colW*0.26))
	gap := float32(2)
	drawSingleBar := func(xCenter, val float64, c mygostyle.Color) {
		if !stockFinite(val) {
			return
		}
		yy := yOf(val)
		top := min(yy, zeroY)
		h := max(float32(1.5), float32(math.Abs(float64(yy-zeroY))))
		p.Fill(ui.Rect{X: float32(xCenter) - barW/2, Y: top, W: barW, H: h}, c, 2)
	}

	for i, pt := range pairs {
		cx := plot.X + (float32(i)+0.5)*colW
		hasA := pt.a != nil && stockFinite(*pt.a)
		hasB := pt.b != nil && stockFinite(*pt.b)
		switch {
		case hasA && hasB:
			drawSingleBar(float64(cx-(barW/2+gap/2)), *pt.a, colA)
			cB := colB
			if *pt.b < 0 && mode != 1 {
				cB = k.down
			}
			drawSingleBar(float64(cx+(barW/2+gap/2)), *pt.b, cB)
		case hasA:
			drawSingleBar(float64(cx), *pt.a, colA)
		case hasB:
			cB := colB
			if *pt.b < 0 && mode != 1 {
				cB = k.down
			}
			drawSingleBar(float64(cx), *pt.b, cB)
		}
		if pt.label != "" {
			label(p, cx, r.Y+r.H-8, span(pt.label, 10, k.muted, 400), alignCenter)
		}
	}

	if !math.IsInf(lMin, 1) && !math.IsInf(lMax, -1) {
		lSpan := lMax - lMin
		if lSpan < 1 {
			lSpan = 1
		}
		lMinPad := lMin - lSpan*0.2
		lMaxPad := lMax + lSpan*0.2
		var linePts [][2]float32
		for i, pt := range pairs {
			if pt.line == nil || !stockFinite(*pt.line) {
				continue
			}
			cx := plot.X + (float32(i)+0.5)*colW
			frac := (*pt.line - lMinPad) / (lMaxPad - lMinPad)
			yy := plot.Y + plot.H*0.75 - float32(frac)*(plot.H*0.60)
			linePts = append(linePts, [2]float32{cx, yy})
		}
		if len(linePts) >= 2 {
			p.StrokePolyline(linePts, 1.8, k.amber)
		}
		for _, pt := range linePts {
			var outer, inner ui.Path
			outer.Circle(pt[0], pt[1], 3.5)
			inner.Circle(pt[0], pt[1], 1.8)
			p.FillPath(&outer, k.amber)
			p.FillPath(&inner, k.bg)
		}
	}
}

func seasonalityColors(k palette) []mygostyle.Color {
	return []mygostyle.Color{k.accent, k.up, k.amber, k.muted.Alpha(0.75)}
}

func drawSeasonalityChart(p *ui.Painter, r ui.Rect, k palette, series []SeasonalitySeries) {
	if r.W <= 30 || r.H <= 40 || len(series) == 0 {
		return
	}
	minR, maxR := math.Inf(1), math.Inf(-1)
	hasAny := false
	for _, s := range series {
		for _, pt := range s.Points {
			if stockFinite(pt.ReturnPct) {
				minR = min(minR, pt.ReturnPct)
				maxR = max(maxR, pt.ReturnPct)
				hasAny = true
			}
		}
	}
	if !hasAny {
		return
	}
	minR, maxR = computeAxisRange(minR, maxR, true)

	const padTop = float32(6)
	const padBot = float32(20)
	plot := ui.Rect{X: r.X + 4, Y: r.Y + padTop, W: max(20, r.W-8), H: max(20, r.H-padTop-padBot)}

	yOf := func(ret float64) float32 {
		if maxR <= minR {
			return plot.Y + plot.H/2
		}
		frac := (ret - minR) / (maxR - minR)
		return plot.Y + plot.H - float32(frac)*plot.H
	}

	// Horizontal 0% reference line.
	p.Line(plot.X, yOf(0), plot.X+plot.W, yOf(0), 1, k.line)

	// Vertical month markers (Jan 1, May 1, Sep 1).
	markers := []struct {
		day   float32
		label string
	}{
		{1, lang.T("1月")},
		{121, lang.T("5月")},
		{244, lang.T("9月")},
	}
	for _, m := range markers {
		xx := plot.X + (m.day/366)*plot.W
		dash(p, xx, plot.Y, xx, plot.Y+plot.H, 1, k.grid, "3,3")
		label(p, xx, r.Y+r.H-8, span(m.label, 10, k.muted, 400), alignStart)
	}

	cols := seasonalityColors(k)
	// Draw older years first, newest year on top with thicker stroke and endpoint dot.
	for i := len(series) - 1; i >= 0; i-- {
		s := series[i]
		pts := make([][2]float32, 0, len(s.Points))
		for _, pt := range s.Points {
			if !stockFinite(pt.ReturnPct) {
				continue
			}
			d := max(1, min(366, pt.DayOfYear))
			xx := plot.X + float32(d-1)/365*plot.W
			pts = append(pts, [2]float32{xx, yOf(pt.ReturnPct)})
		}
		if len(pts) == 0 {
			continue
		}
		col := cols[i%len(cols)]
		w := float32(1.4)
		if i == 0 {
			w = 2.2
		}
		if len(pts) >= 2 {
			p.StrokePolyline(pts, w, col)
		}
		if i == 0 {
			last := pts[len(pts)-1]
			var dot ui.Path
			dot.Circle(last[0], last[1], 4)
			p.FillPath(&dot, col)
		}
	}
}

func drawGaugeChart(p *ui.Painter, r ui.Rect, k palette, score float64, verdict string, segCols [5]mygostyle.Color, verdictCol mygostyle.Color) {
	if r.W <= 40 || r.H <= 40 {
		return
	}
	if !stockFinite(score) {
		score = 0
	}
	score = math.Max(-1, math.Min(1, score))

	cx := r.X + r.W/2
	outerR := min(r.W*0.42, (r.H-26)*0.88)
	if outerR < 24 {
		outerR = 24
	}
	innerR := outerR - max(float32(6), outerR*0.14)
	cy := r.Y + outerR + 6

	const gap = float32(0.04)
	segSpan := (float32(math.Pi) - 4*gap) / 5
	for i := 0; i < 5; i++ {
		a0 := -float32(math.Pi) + float32(i)*(segSpan+gap)
		a1 := a0 + segSpan
		fillRingSector(p, cx, cy, innerR, outerR, a0, a1, segCols[i])
	}

	// Needle pointing to normalized [-1, +1] score.
	angle := -math.Pi + ((score+1)*0.5)*math.Pi
	cosA, sinA := float32(math.Cos(angle)), float32(math.Sin(angle))
	perpX, perpY := -sinA, cosA
	tipR := innerR - 4
	if tipR < 10 {
		tipR = 10
	}
	var needle ui.Path
	needle.MoveTo(cx+perpX*2.4, cy+perpY*2.4)
	needle.LineTo(cx+cosA*tipR, cy+sinA*tipR)
	needle.LineTo(cx-perpX*2.4, cy-perpY*2.4)
	needle.Close()
	p.FillPath(&needle, k.text)

	var pivot ui.Path
	pivot.Circle(cx, cy, 4)
	p.FillPath(&pivot, k.text)

	if verdict != "" {
		label(p, cx, cy+16, span(verdict, 15, verdictCol, 700), alignCenter)
	}
}

func drawOptionsBarChart(p *ui.Painter, r ui.Rect, k palette, rows []market.StockOptionExpiryRow, isOI bool) {
	if r.W <= 50 || r.H <= 40 || len(rows) == 0 {
		return
	}
	if len(rows) > 10 {
		rows = rows[:10]
	}
	maxV := 0.0
	for _, row := range rows {
		var cv, pv float64
		if isOI {
			cv, pv = float64(row.CallOpenInterest), float64(row.PutOpenInterest)
		} else {
			cv, pv = float64(row.CallVolume), float64(row.PutVolume)
		}
		maxV = max(maxV, max(cv, pv))
	}
	if maxV <= 0 {
		maxV = 1
	}
	_, maxAxis := computeAxisRange(0, maxV, true)

	const axisW = float32(46)
	const padTop = float32(8)
	const padBot = float32(20)
	plot := ui.Rect{X: r.X + 4, Y: r.Y + padTop, W: max(20, r.W-axisW-8), H: max(20, r.H-padTop-padBot)}
	yOf := drawRightAxisGrid(p, plot, r.X+r.W-2, k, 0, maxAxis, 3, true, func(v float64) string {
		if v <= 0 {
			return ""
		}
		return stockFormatCompact(v, 0)
	})
	baseY := yOf(0)

	colW := plot.W / float32(len(rows))
	barW := min(float32(7), max(float32(2.5), colW*0.30))
	gap := float32(1.5)
	for i, row := range rows {
		var cv, pv float64
		if isOI {
			cv, pv = float64(row.CallOpenInterest), float64(row.PutOpenInterest)
		} else {
			cv, pv = float64(row.CallVolume), float64(row.PutVolume)
		}
		cx := plot.X + (float32(i)+0.5)*colW
		if cv > 0 {
			cy := yOf(cv)
			p.Fill(ui.Rect{X: cx - barW - gap/2, Y: cy, W: barW, H: max(1.5, baseY-cy)}, k.accent, 1.5)
		}
		if pv > 0 {
			py := yOf(pv)
			p.Fill(ui.Rect{X: cx + gap/2, Y: py, W: barW, H: max(1.5, baseY-py)}, k.down, 1.5)
		}
	}

	// Show start and midpoint expiry labels cleanly without crowding.
	if rows[0].Expiry != "" {
		label(p, plot.X+0.5*colW, r.Y+r.H-8, span(shortDetailDateLabel(rows[0].Expiry), 10, k.muted, 400), alignStart)
	}
	if len(rows) >= 3 {
		mid := len(rows) / 2
		if rows[mid].Expiry != "" {
			mx := plot.X + (float32(mid)+0.5)*colW
			label(p, mx, r.Y+r.H-8, span(shortDetailDateLabel(rows[mid].Expiry), 10, k.muted, 400), alignCenter)
		}
	}
}
