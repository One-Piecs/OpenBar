package main

import (
	"cmp"
	"fmt"
	"math"
	"slices"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"candle/lang"
	"candle/wave"
)

type wavePalette struct {
	wave       mygostyle.Color
	subwave    mygostyle.Color
	technical  mygostyle.Color
	pending    mygostyle.Color
	fib        mygostyle.Color
	goldenFill mygostyle.Color
	parent     mygostyle.Color
	boundLocal mygostyle.Color
	boundSuper mygostyle.Color
	breach     mygostyle.Color
	scenNormal mygostyle.Color
	scenAlt    mygostyle.Color
	scenBreak  mygostyle.Color
}

func wavePaletteFor(k palette, opacity float32) wavePalette {
	op := min(max(opacity, 0.2), 1.0)
	return wavePalette{
		wave:       k.text.Alpha(0.72 * op),
		subwave:    mygostyle.Hex("#2962ff").Alpha(op),
		technical:  k.muted.Alpha(0.45 * op),
		pending:    mygostyle.Hex("#2962ff").Alpha(0.75 * op),
		fib:        mygostyle.Hex("#d97706").Alpha(0.85 * op),
		goldenFill: mygostyle.Hex("#f59e0b").Alpha(0.08 * op),
		parent:     mygostyle.Hex("#7e57c2").Alpha(0.55 * op),
		boundLocal: mygostyle.Hex("#ef5350").Alpha(0.85 * op),
		boundSuper: mygostyle.Hex("#f59e0b").Alpha(0.90 * op),
		breach:     mygostyle.Hex("#dc2626").Alpha(0.95 * op),
		scenNormal: mygostyle.Hex("#2962ff").Alpha(0.90 * op),
		scenAlt:    mygostyle.Hex("#f59e0b").Alpha(0.90 * op),
		scenBreak:  mygostyle.Hex("#ef5350").Alpha(0.90 * op),
	}
}

func rectsOverlap(a, b ui.Rect, padX, padY float32) bool {
	return a.X < b.X+b.W+padX && a.X+a.W+padX > b.X && a.Y < b.Y+b.H+padY && a.Y+a.H+padY > b.Y
}

func wavePointX(cv canvas, row *wave.LevelResult, pt wave.ChartPoint) (float32, bool) {
	if pt.EventTime > 0 && cv.timeX != nil {
		return cv.timeX(pt.EventTime), true
	}
	if row != nil {
		for _, b := range row.Bars {
			if b.Label == pt.Time || b.Label == pt.Date {
				if cv.timeX != nil {
					return cv.timeX(b.Time), true
				}
			}
		}
	}
	return 0, false
}

// drawWave renders Elliott Wave skeleton, subwaves, pivot marks, pending legs,
// defense boundaries, conditional scenario trajectories, and optional Auto Fibonacci.
func (a *application) drawWave(cv canvas, ind *indicator, s *series) {
	res, ok := a.displayWaveResult(s)
	if !ok || waveReferenceOnly(s, res) {
		return
	}
	deg := a.selectedWaveDegree(res)
	row := res.Levels[deg]
	if row == nil || len(row.Bars) == 0 {
		return
	}
	ind.fix()
	showParent := len(ind.Params) <= 3 || ind.Params[3] != 0
	showSub := len(ind.Params) <= 4 || ind.Params[4] != 0
	showPending := len(ind.Params) <= 5 || ind.Params[5] != 0
	showFib := len(ind.Params) <= 6 || ind.Params[6] != 0
	showScen := len(ind.Params) <= 7 || ind.Params[7] != 0
	showBounds := len(ind.Params) <= 8 || ind.Params[8] != 0
	width := float32(1.6)
	if len(ind.Params) > 10 && ind.Params[10] >= 0.8 {
		width = float32(ind.Params[10])
	}
	opacity := float32(0.85)
	if len(ind.Params) > 11 && ind.Params[11] >= 20 {
		opacity = float32(ind.Params[11]) / 100.0
	}
	wp := wavePaletteFor(cv.k, opacity)
	if _, hasChan := a.findVisibleChanSeries(); hasChan {
		wp.subwave = mygostyle.Hex("#14b8a6").Alpha(opacity)
		wp.pending = mygostyle.Hex("#14b8a6").Alpha(0.75 * opacity)
	}
	priceFmt := func(v float64) string { return formatPrice(v, a.chartDecimals(v)) }

	var occupied []ui.Rect
	if a.legendBox.W > 0 && a.legendBox.H > 0 {
		occupied = append(occupied, ui.Rect{
			X: cv.r.X + a.legendBox.X,
			Y: cv.r.Y + a.legendBox.Y,
			W: a.legendBox.W,
			H: a.legendBox.H,
		})
	}
	// Avoid overlapping top-right floating chart/drawing/Chan toolbars inside canvas bounds.
	occupied = append(occupied, ui.Rect{X: max(cv.r.X, cv.r.X+cv.r.W-340), Y: cv.r.Y, W: 340, H: 46})
	occupied = append(occupied, a.chartRightOverlayRegions(cv)...)

	renko := a.set.Chart.Type == "renko"
	if !renko {
		if showParent && len(row.ParentSkeleton) > 0 {
			a.drawWaveSkeleton(cv, row, wp, width, &occupied)
		}
		if showSub {
			a.drawWaveSubwaves(cv, row, wp, width, &occupied)
		}
		if showPending && len(row.PendingPath) >= 2 {
			x0, ok0 := wavePointX(cv, row, row.PendingPath[0])
			x1, ok1 := wavePointX(cv, row, row.PendingPath[1])
			if ok0 && ok1 {
				strokeLine(cv.p, x0, cv.y(row.PendingPath[0].Value), x1, cv.y(row.PendingPath[1].Value), max(1.2, width*0.9), wp.pending, lineDashed)
				var path ui.Path
				cv.p.StrokePath(path.Circle(x1, cv.y(row.PendingPath[1].Value), 3.4), 1.3, wp.pending)
			}
		}
		if showScen && len(row.Scenarios) > 0 {
			a.drawWaveScenarios(cv, row, wp, width, priceFmt, &occupied)
		}
	}

	if showFib && row.Fibonacci != nil {
		a.drawWaveFibRuler(cv, row, row.Fibonacci, wp, true, true, true, priceFmt, &occupied)
	}
	if showBounds && len(row.Constraints) > 0 {
		a.drawWaveBounds(cv, row, wp, priceFmt, &occupied)
	}
}

// drawAutoFib draws the standalone Auto Fibonacci indicator independently of Wave.
func (a *application) drawAutoFib(cv canvas, ind *indicator, s *series) {
	res, ok := a.displayWaveResult(s)
	if !ok || waveReferenceOnly(s, res) {
		return
	}
	deg := a.selectedWaveDegree(res)
	row := res.Levels[deg]
	if row == nil || row.Fibonacci == nil {
		return
	}
	ind.fix()
	showGolden := len(ind.Params) <= 2 || ind.Params[2] != 0
	showExt := len(ind.Params) <= 3 || ind.Params[3] != 0
	showLabels := len(ind.Params) <= 4 || ind.Params[4] != 0
	wp := wavePaletteFor(cv.k, 0.9)
	priceFmt := func(v float64) string { return formatPrice(v, a.chartDecimals(v)) }
	occupied := a.chartRightOverlayRegions(cv)
	a.drawWaveFibRuler(cv, row, row.Fibonacci, wp, showGolden, showExt, showLabels, priceFmt, &occupied)
}

func (a *application) drawWaveSkeleton(cv canvas, row *wave.LevelResult, wp wavePalette, width float32, occupied *[]ui.Rect) {
	for _, piece := range row.ParentSkeleton {
		if len(piece.Path) < 2 {
			continue
		}
		x0, ok0 := wavePointX(cv, row, piece.Path[0])
		x1, ok1 := wavePointX(cv, row, piece.Path[1])
		if !ok0 || !ok1 || max(x0, x1) < cv.r.X || min(x0, x1) > cv.r.X+cv.r.W {
			continue
		}
		strokeLine(cv.p, x0, cv.y(piece.Path[0].Value), x1, cv.y(piece.Path[1].Value), max(2.2, width*1.6), wp.parent, lineDashed)
		if piece.Mark != nil && piece.Mark.Label != "" {
			mx, okm := wavePointX(cv, row, piece.Mark.ChartPoint)
			if !okm || mx < cv.r.X+4 || mx > cv.r.X+cv.r.W-4 {
				continue
			}
			my := cv.y(piece.Mark.Value)
			sp := span(piece.Mark.Label, 11.5, wp.parent, 700)
			tw, th := paintTextSize(cv.p, 0, sp)
			boxW, boxH := tw+10, th+6
			dy := float32(-28)
			if piece.Mark.Kind < 0 {
				dy = 12
			}
			rect := ui.Rect{X: mx - boxW/2, Y: my + dy, W: boxW, H: boxH}
			if rect.Y < cv.r.Y+2 || rect.Y+rect.H > cv.r.Y+cv.r.H-2 {
				continue
			}
			conflict := false
			for _, o := range *occupied {
				if rectsOverlap(rect, o, 4, 3) {
					conflict = true
					break
				}
			}
			if conflict {
				continue
			}
			*occupied = append(*occupied, rect)
			cv.p.Fill(rect, cv.k.bg.Alpha(0.86), 4)
			cv.p.Border(rect, wp.parent, 1, 4)
			cv.p.RichText(rect.X+5, rect.Y+3, 0, sp)
		}
	}
}

func (a *application) drawWaveSubwaves(cv canvas, row *wave.LevelResult, wp wavePalette, width float32, occupied *[]ui.Rect) {
	drawSegments := func(pts []wave.ChartPoint, col mygostyle.Color, w float32) {
		for i := 1; i < len(pts); i++ {
			x0, ok0 := wavePointX(cv, row, pts[i-1])
			x1, ok1 := wavePointX(cv, row, pts[i])
			if !ok0 || !ok1 || max(x0, x1) < cv.r.X || min(x0, x1) > cv.r.X+cv.r.W {
				continue
			}
			strokeLine(cv.p, x0, cv.y(pts[i-1].Value), x1, cv.y(pts[i].Value), w, col, lineSolid)
		}
	}

	if len(row.SubWaves) > 0 {
		for _, grp := range row.SubWaves {
			for i := 1; i < len(grp.Path); i++ {
				x0, ok0 := wavePointX(cv, row, grp.Path[i-1])
				x1, ok1 := wavePointX(cv, row, grp.Path[i])
				if !ok0 || !ok1 || max(x0, x1) < cv.r.X || min(x0, x1) > cv.r.X+cv.r.W {
					continue
				}
				col, w := wp.technical, max(1.0, width*0.7)
				if grp.Path[i].State == "counted" {
					col, w = wp.subwave, width
				}
				strokeLine(cv.p, x0, cv.y(grp.Path[i-1].Value), x1, cv.y(grp.Path[i].Value), w, col, lineSolid)
			}
		}
	} else if len(row.ConfirmedPath) > 1 {
		drawSegments(row.ConfirmedPath, wp.subwave, width)
	}

	marks := slices.Clone(row.WaveMarks)
	if len(row.SubWaves) > 0 {
		var subMarks []wave.WaveMark
		seen := make(map[string]bool, len(marks))
		for _, m := range marks {
			seen[m.Time+"|"+m.Label] = true
		}
		for _, grp := range row.SubWaves {
			for _, m := range grp.Marks {
				if m.Label == "" {
					continue
				}
				k := m.Time + "|" + m.Label
				if !seen[k] {
					seen[k] = true
					subMarks = append(subMarks, m)
				}
			}
		}
		if len(subMarks) > 0 && len(marks) == 0 {
			marks = subMarks
		} else if len(subMarks) > 0 {
			marks = append(marks, subMarks...)
		}
	}
	for _, m := range marks {
		mx, ok := wavePointX(cv, row, m.ChartPoint)
		if !ok || mx < cv.r.X+2 || mx > cv.r.X+cv.r.W-2 {
			continue
		}
		my := cv.y(m.Value)
		if my < cv.r.Y || my > cv.r.Y+cv.r.H {
			continue
		}
		var dot ui.Path
		cv.p.FillPath(dot.Circle(mx, my, 2.8), wp.subwave)

		sp := span(m.Label, 11, wp.subwave, 700)
		tw, th := paintTextSize(cv.p, 0, sp)
		padW, padH := tw+6, th+2
		dirSign := float32(1)
		if m.Kind < 0 {
			dirSign = -1
		}
		offsets := [][2]float32{
			{0, 14}, {11, 14}, {-11, 14}, {16, 0}, {-16, 0}, {0, -14}, {12, -14}, {-12, -14},
		}
		for _, off := range offsets {
			lx := max(cv.r.X+4, min(mx+off[0]-tw/2, cv.r.X+cv.r.W-tw-4))
			ly := max(cv.r.Y+4, min(my-dirSign*off[1]-th/2, cv.r.Y+cv.r.H-th-4))
			cand := ui.Rect{X: lx - 3, Y: ly - 1, W: padW, H: padH}
			hit := false
			for _, o := range *occupied {
				if rectsOverlap(cand, o, 2, 2) {
					hit = true
					break
				}
			}
			if !hit {
				*occupied = append(*occupied, cand)
				cv.p.Fill(cand, cv.k.bg.Alpha(0.84), 3)
				cv.p.RichText(lx, ly, 0, sp)
				break
			}
		}
	}
}

func (a *application) drawWaveScenarios(cv canvas, row *wave.LevelResult, wp wavePalette, width float32, priceFmt func(float64) string, occupied *[]ui.Rect) {
	disp, _ := a.displayBars()
	n := len(disp)
	if n == 0 || len(row.FutureDates) == 0 || cv.xf == nil {
		return
	}
	rightEdgeIdx := float32(n-1) + max(float32(3), a.view.offset)
	step := max(float32(0.45), min(float32(1.4), (rightEdgeIdx-float32(n-1))/11.5))

	colors := [3]mygostyle.Color{wp.scenNormal, wp.scenAlt, wp.scenBreak}
	dateSlot := make(map[string]int, len(row.FutureDates))
	for i, d := range row.FutureDates {
		dateSlot[d] = i
	}

	for i, sc := range row.Scenarios {
		if i >= 3 || a.waveScenarioHidden[i] || !sc.Visible || len(sc.Points) < 2 {
			continue
		}
		col := colors[i]
		prevX := cv.x(n - 1)
		prevY := cv.y(sc.Points[0].Value)
		for _, pt := range sc.Points[1:] {
			slot := 1
			if sIdx, ok := dateSlot[pt.Time]; ok {
				slot = sIdx + 1
			}
			nx := cv.xf(float32(n-1) + float32(slot)*step)
			ny := cv.y(pt.Value)
			strokeLine(cv.p, prevX, prevY, nx, ny, max(1.3, width*0.9), col, lineDashed)
			prevX, prevY = nx, ny
		}
		if sc.Targets != nil && prevX >= cv.r.X && prevX <= cv.r.X+cv.r.W-4 {
			endPrice := sc.Points[len(sc.Points)-1].Value
			tagText := fmt.Sprintf("S%d %s", i+1, priceFmt(endPrice))
			sp := span(tagText, 10, col, 600)
			tw, th := paintTextSize(cv.p, 0, sp)
			boxW, boxH := tw+6, th+4
			minY := cv.r.Y + 48
			boxX := min(prevX+4, cv.r.X+cv.r.W-boxW-4)
			boxY := max(minY, min(prevY-boxH/2, cv.r.Y+cv.r.H-boxH-4))
			rect := ui.Rect{X: boxX, Y: boxY, W: boxW, H: boxH}
			hit := false
			for _, o := range *occupied {
				if rectsOverlap(rect, o, 2, 2) {
					hit = true
					break
				}
			}
			if hit {
				for _, dy := range []float32{boxH + 4, -(boxH + 4), (boxH + 4) * 2} {
					cand := ui.Rect{X: boxX, Y: max(minY, min(boxY+dy, cv.r.Y+cv.r.H-boxH-4)), W: boxW, H: boxH}
					collide := false
					for _, o := range *occupied {
						if rectsOverlap(cand, o, 2, 2) {
							collide = true
							break
						}
					}
					if !collide {
						rect = cand
						hit = false
						break
					}
				}
			}
			if !hit {
				*occupied = append(*occupied, rect)
				cv.p.Fill(rect, cv.k.bg.Alpha(0.88), 3)
				cv.p.Border(rect, col.Alpha(0.75), 1, 3)
				cv.p.RichText(rect.X+3, rect.Y+2, 0, sp)
			}
		}
	}
}

func (a *application) drawWaveFibRuler(
	cv canvas,
	row *wave.LevelResult,
	ruler *wave.FibRuler,
	wp wavePalette,
	showGolden, showExt, showLabels bool,
	priceFmt func(float64) string,
	occupied *[]ui.Rect,
) {
	if ruler == nil || len(ruler.Levels) == 0 {
		return
	}
	left := cv.r.X + 4
	if sx, ok := wavePointX(cv, row, wave.ChartPoint{Time: ruler.Start.ChartTime, Date: ruler.Start.Time}); ok {
		left = max(cv.r.X+4, min(sx, cv.r.X+cv.r.W-40))
	}
	right := cv.r.X + cv.r.W - 4
	if right <= left+10 {
		return
	}
	labelRight := right
	if _, hasChan := a.findVisibleChanSeries(); hasChan && right-148 > left+90 {
		labelRight = right - 148 // stagger inward away from Chan plan price cards on the right edge
	}

	if showGolden && ruler.HasGoldenZone {
		yTop := cv.y(ruler.GoldenZone[1])
		yBot := cv.y(ruler.GoldenZone[0])
		if yBot > yTop && yBot >= cv.r.Y && yTop <= cv.r.Y+cv.r.H {
			clippedTop := max(cv.r.Y, yTop)
			clippedBot := min(cv.r.Y+cv.r.H, yBot)
			if clippedBot > clippedTop {
				cv.p.Fill(ui.Rect{X: left, Y: clippedTop, W: right - left, H: clippedBot - clippedTop}, wp.goldenFill, 0)
			}
		}
	}

	type fibLabelItem struct {
		ratio float64
		price float64
		y     float32
		key   bool
	}
	var toLabel []fibLabelItem

	for _, lvl := range ruler.Levels {
		if lvl.Price <= 0 || (!showExt && lvl.Kind == "extension") {
			continue
		}
		ly := cv.y(lvl.Price)
		if ly < cv.r.Y || ly > cv.r.Y+cv.r.H {
			continue
		}
		isKey := lvl.Kind == "retracement" && lvl.Ratio >= 0.382-1e-6 && lvl.Ratio <= 0.618+1e-6
		style := lineDashed
		col := wp.fib.Alpha(0.32)
		if isKey {
			style = lineSolid
			col = wp.fib.Alpha(0.55)
		}
		strokeLine(cv.p, left, ly, right, ly, 1, col, style)
		if showLabels {
			toLabel = append(toLabel, fibLabelItem{ratio: lvl.Ratio, price: lvl.Price, y: ly, key: isKey})
		}
	}

	if !showLabels || len(toLabel) == 0 {
		return
	}
	slices.SortStableFunc(toLabel, func(x, y fibLabelItem) int {
		if x.key != y.key {
			if x.key {
				return -1
			}
			return 1
		}
		return cmp.Compare(x.y, y.y)
	})
	for _, item := range toLabel {
		txt := fmt.Sprintf("Fib %.3f · %s", item.ratio, priceFmt(item.price))
		sp := span(txt, 10, wp.fib, 500)
		tw, th := paintTextSize(cv.p, 0, sp)
		w, h := tw+10, th+4
		lx := labelRight - w
		if lx < left+8 {
			continue
		}
		placed := false
		for _, off := range []float32{0, -18, 18, -36, 36, -54, 54} {
			cy := item.y + off
			rect := ui.Rect{X: lx, Y: cy - h/2, W: w, H: h}
			if rect.Y < cv.r.Y+2 || rect.Y+rect.H > cv.r.Y+cv.r.H-2 {
				continue
			}
			hit := false
			for _, o := range *occupied {
				if rectsOverlap(rect, o, 2, 2) {
					hit = true
					break
				}
			}
			if !hit {
				*occupied = append(*occupied, rect)
				cv.p.Fill(rect, cv.k.bg.Alpha(0.90), 3)
				cv.p.RichText(rect.X+5, rect.Y+2, 0, sp)
				if math.Abs(float64(cy-item.y)) > 2 {
					strokeLine(cv.p, lx-8, item.y, lx, cy, 1, wp.fib.Alpha(0.45), lineSolid)
				}
				placed = true
				break
			}
		}
		_ = placed
	}
}

func (a *application) drawWaveBounds(cv canvas, row *wave.LevelResult, wp wavePalette, priceFmt func(float64) string, occupied *[]ui.Rect) {
	if len(row.Constraints) == 0 {
		return
	}
	type bGroup struct {
		price     float64
		inherited bool
		breached  bool
	}
	seen := map[string]*bGroup{}
	var ordered []*bGroup
	for _, b := range row.Constraints {
		key := priceFmt(b.Price)
		g, ok := seen[key]
		if !ok {
			g = &bGroup{price: b.Price}
			seen[key] = g
			ordered = append(ordered, g)
		}
		if b.Level != row.Level {
			g.inherited = true
		}
		if row.Breach != nil && math.Abs(row.Breach.Price-b.Price) < 1e-6 {
			g.breached = true
		}
	}
	for _, g := range ordered {
		by := cv.y(g.price)
		if by < cv.r.Y || by > cv.r.Y+cv.r.H {
			continue
		}
		col := wp.boundLocal
		tagPrefix := lang.T("波浪防守")
		if g.inherited {
			col = wp.boundSuper
			tagPrefix = lang.T("父级防守")
		}
		if g.breached {
			col = wp.breach
			tagPrefix = lang.T("防守失效")
		}
		strokeLine(cv.p, cv.r.X+2, by, cv.r.X+cv.r.W-2, by, 1.2, col, lineDashed)

		txt := fmt.Sprintf("%s %s", tagPrefix, priceFmt(g.price))
		sp := span(txt, 10.5, col, 600)
		tw, th := paintTextSize(cv.p, 0, sp)
		w, h := tw+10, th+4
		rect := ui.Rect{X: cv.r.X + 8, Y: by - h/2, W: w, H: h}
		if rect.Y >= cv.r.Y+2 && rect.Y+rect.H <= cv.r.Y+cv.r.H-2 {
			hit := false
			for _, o := range *occupied {
				if rectsOverlap(rect, o, 2, 2) {
					hit = true
					break
				}
			}
			if !hit {
				*occupied = append(*occupied, rect)
				cv.p.Fill(rect, cv.k.bg.Alpha(0.92), 3)
				cv.p.Border(rect, col, 1, 3)
				cv.p.RichText(rect.X+5, rect.Y+2, 0, sp)
			}
		}
	}
}
