package wave

import (
	"math"
	"slices"
)

func priceDelta(a, b float64, logScale bool) float64 {
	if logScale && a > 0 && b > 0 {
		return math.Log(a) - math.Log(b)
	}
	return a - b
}

type extremeItem struct {
	swing   Swing
	index   int
	barTime string
	barMs   int64
}

func barExtreme(bar Bar, kind, index int) extremeItem {
	if kind == 1 {
		label := bar.HighOn
		if label == "" {
			label = bar.Label
		}
		evTime := bar.HighTime
		if evTime == 0 {
			evTime = bar.Time
		}
		return extremeItem{
			swing:   Swing{Time: label, EventTime: evTime, Price: bar.High, Kind: 1},
			index:   index,
			barTime: bar.Label,
			barMs:   bar.Time,
		}
	}
	label := bar.LowOn
	if label == "" {
		label = bar.Label
	}
	evTime := bar.LowTime
	if evTime == 0 {
		evTime = bar.Time
	}
	return extremeItem{
		swing:   Swing{Time: label, EventTime: evTime, Price: bar.Low, Kind: -1},
		index:   index,
		barTime: bar.Label,
		barMs:   bar.Time,
	}
}

func beyondExtreme(bars []Bar, point Swing, originIndex, confirmedIndex int) *extremeItem {
	if originIndex < 0 {
		originIndex = 0
	}
	if confirmedIndex >= len(bars) {
		confirmedIndex = len(bars) - 1
	}
	var best *extremeItem
	var bestScore float64
	for j := originIndex; j <= confirmedIndex; j++ {
		if bars[j].IsForming {
			continue
		}
		item := barExtreme(bars[j], -point.Kind, j)
		if item.swing.Time <= point.Time {
			continue
		}
		score := float64(-point.Kind) * item.swing.Price
		// Strict > matches Python's max(), keeping the earliest bar on ties.
		if best == nil || score > bestScore {
			copyItem := item
			best = &copyItem
			bestScore = score
		}
	}
	return best
}

func confirmedTimeForBar(bar Bar) int64 {
	if bar.CloseTime > 0 {
		return bar.CloseTime
	}
	return bar.Time
}

// Detect runs causal ATR reversal pivot detection on bars, matching WaveDesk's
// backend/pivots.py:detect. Confirmed pivots are prefix-invariant under future bar
// additions, and unclosed forming bars never confirm pivots.
func Detect(bars []Bar, factor float64, gap, atrLength int, seed *Pivot, atrByPeriod map[string]float64) Detection {
	return DetectWithScale(bars, factor, gap, atrLength, seed, atrByPeriod, false)
}

// DetectWithScale runs causal ATR reversal pivot detection in linear or log-price space.
func DetectWithScale(bars []Bar, factor float64, gap, atrLength int, seed *Pivot, atrByPeriod map[string]float64, logScale bool) Detection {
	if gap <= 0 {
		gap = 2
	}
	if atrLength <= 0 {
		atrLength = DefaultATRLength
	}
	atr := atrByPeriod
	if atr == nil {
		atr = WilderATRWithScale(bars, atrLength, logScale)
	}

	var pivots []Pivot
	search := 0
	if seed != nil {
		pivots = append(pivots, *seed)
		search = -seed.Kind
	}

	var candidate *extremeItem
	var lows, highs *extremeItem
	lastConfirmation := -gap
	var lastATR float64
	var hasATR bool

	for i, bar := range bars {
		if bar.IsForming {
			continue
		}
		scale, ok := atr[bar.PeriodEnd]
		if !ok || scale <= 0 {
			continue
		}
		lastATR = scale
		hasATR = true
		threshold := factor * scale

		if search == 0 {
			if lows == nil || bar.Low < lows.swing.Price {
				v := barExtreme(bar, -1, i)
				lows = &v
			}
			if highs == nil || bar.High > highs.swing.Price {
				v := barExtreme(bar, 1, i)
				highs = &v
			}
			up := i-lows.index >= gap && priceDelta(bar.High, lows.swing.Price, logScale) >= threshold
			down := i-highs.index >= gap && priceDelta(highs.swing.Price, bar.Low, logScale) >= threshold
			if up == down {
				continue
			}
			chosen := highs
			if up {
				chosen = lows
			}
			lastConfirmation = i
			cTime := confirmedTimeForBar(bar)
			pivots = append(pivots, Pivot{
				Time:           chosen.swing.Time,
				EventTime:      chosen.swing.EventTime,
				Price:          chosen.swing.Price,
				Kind:           chosen.swing.Kind,
				ConfirmedAt:    bar.Label,
				ConfirmedTime:  cTime,
				BarTime:        chosen.barTime,
				AvailableSince: bar.Label,
				AvailableTime:  cTime,
			})
			search = -chosen.swing.Kind
			candidate = beyondExtreme(bars, chosen.swing, chosen.index, i)
			continue
		}

		fresh := barExtreme(bar, search, i)
		lastPivot := pivots[len(pivots)-1]
		if fresh.swing.Time <= lastPivot.Time {
			continue
		}
		if candidate == nil || float64(search)*(fresh.swing.Price-candidate.swing.Price) > 0 {
			candidate = &fresh
			continue // Same-bar high/low ordering cannot confirm a reversal.
		}
		oppExtreme := bar.High
		if search > 0 {
			oppExtreme = bar.Low
		}
		if i > candidate.index && i-lastConfirmation >= gap &&
			float64(search)*priceDelta(candidate.swing.Price, oppExtreme, logScale) >= threshold &&
			float64(search)*(candidate.swing.Price-lastPivot.Price) > 0 {
			cTime := confirmedTimeForBar(bar)
			pivots = append(pivots, Pivot{
				Time:           candidate.swing.Time,
				EventTime:      candidate.swing.EventTime,
				Price:          candidate.swing.Price,
				Kind:           candidate.swing.Kind,
				ConfirmedAt:    bar.Label,
				ConfirmedTime:  cTime,
				BarTime:        candidate.barTime,
				AvailableSince: bar.Label,
				AvailableTime:  cTime,
			})
			lastConfirmation = i
			search = -search
			candidate = beyondExtreme(bars, candidate.swing, candidate.index, i)
		}
	}

	var pending *Swing
	if candidate != nil {
		p := candidate.swing
		pending = &p
	}
	if len(pivots) > 0 {
		lastPivot := pivots[len(pivots)-1]
		for _, bar := range bars {
			if !bar.IsForming {
				continue
			}
			probe := barExtreme(bar, search, 0).swing
			if probe.Time > lastPivot.Time &&
				float64(search)*(probe.Price-lastPivot.Price) > 0 &&
				(pending == nil || float64(search)*(probe.Price-pending.Price) > 0) {
				p := probe
				pending = &p
			}
		}
		if pending != nil && (pending.Time <= lastPivot.Time || float64(search)*(pending.Price-lastPivot.Price) <= 0) {
			pending = nil
		}
	}

	return Detection{
		Pivots:  pivots,
		Pending: pending,
		ATR:     lastATR,
		HasATR:  hasATR,
	}
}

// PivotDetector is an incremental, prefix-invariant state machine matching Detect.
type PivotDetector struct {
	factor           float64
	gap              int
	logScale         bool
	search           int
	pivots           []Pivot
	candidate        *extremeItem
	lows, highs      *extremeItem
	lastConfirmation int
	barIndex         int
	baseOffset       int
	window           []Bar
	lastATR          float64
	hasATR           bool
}

// NewPivotDetector initializes an incremental pivot detector.
func NewPivotDetector(factor float64, gap int, seed *Pivot) *PivotDetector {
	return NewPivotDetectorWithScale(factor, gap, seed, false)
}

// NewPivotDetectorWithScale initializes an incremental pivot detector in linear or log-price space.
func NewPivotDetectorWithScale(factor float64, gap int, seed *Pivot, logScale bool) *PivotDetector {
	if gap <= 0 {
		gap = 2
	}
	d := &PivotDetector{
		factor:           factor,
		gap:              gap,
		logScale:         logScale,
		lastConfirmation: -gap,
	}
	if seed != nil {
		d.pivots = []Pivot{*seed}
		d.search = -seed.Kind
	}
	return d
}

// Clone returns an independent deep copy of d suitable for incremental rollback/snapshotting.
func (d *PivotDetector) Clone() *PivotDetector {
	if d == nil {
		return nil
	}
	cp := *d
	cp.pivots = slices.Clone(d.pivots)
	cp.window = slices.Clone(d.window)
	if d.candidate != nil {
		v := *d.candidate
		cp.candidate = &v
	}
	if d.lows != nil {
		v := *d.lows
		cp.lows = &v
	}
	if d.highs != nil {
		v := *d.highs
		cp.highs = &v
	}
	return &cp
}

// StepClosed processes a single closed bar and returns true if a new pivot was confirmed.
func (d *PivotDetector) StepClosed(bar Bar, atr float64, hasATR bool) bool {
	if bar.IsForming {
		return false
	}
	i := d.barIndex
	d.barIndex++
	d.window = append(d.window, bar)

	if !hasATR || atr <= 0 {
		d.trimWindow()
		return false
	}
	d.lastATR = atr
	d.hasATR = true
	threshold := d.factor * atr

	if d.search == 0 {
		if d.lows == nil || bar.Low < d.lows.swing.Price {
			v := barExtreme(bar, -1, i)
			d.lows = &v
		}
		if d.highs == nil || bar.High > d.highs.swing.Price {
			v := barExtreme(bar, 1, i)
			d.highs = &v
		}
		up := i-d.lows.index >= d.gap && priceDelta(bar.High, d.lows.swing.Price, d.logScale) >= threshold
		down := i-d.highs.index >= d.gap && priceDelta(d.highs.swing.Price, bar.Low, d.logScale) >= threshold
		if up == down {
			d.trimWindow()
			return false
		}
		chosen := d.highs
		if up {
			chosen = d.lows
		}
		d.lastConfirmation = i
		cTime := confirmedTimeForBar(bar)
		d.pivots = append(d.pivots, Pivot{
			Time:           chosen.swing.Time,
			EventTime:      chosen.swing.EventTime,
			Price:          chosen.swing.Price,
			Kind:           chosen.swing.Kind,
			ConfirmedAt:    bar.Label,
			ConfirmedTime:  cTime,
			BarTime:        chosen.barTime,
			AvailableSince: bar.Label,
			AvailableTime:  cTime,
		})
		d.search = -chosen.swing.Kind
		d.candidate = d.windowBeyond(chosen.swing, chosen.index, i)
		d.lows, d.highs = nil, nil
		d.trimWindow()
		return true
	}

	fresh := barExtreme(bar, d.search, i)
	lastPivot := d.pivots[len(d.pivots)-1]
	if fresh.swing.Time <= lastPivot.Time {
		d.trimWindow()
		return false
	}
	if d.candidate == nil || float64(d.search)*(fresh.swing.Price-d.candidate.swing.Price) > 0 {
		d.candidate = &fresh
		d.trimWindow()
		return false
	}
	oppExtreme := bar.High
	if d.search > 0 {
		oppExtreme = bar.Low
	}
	if i > d.candidate.index && i-d.lastConfirmation >= d.gap &&
		float64(d.search)*priceDelta(d.candidate.swing.Price, oppExtreme, d.logScale) >= threshold &&
		float64(d.search)*(d.candidate.swing.Price-lastPivot.Price) > 0 {
		cTime := confirmedTimeForBar(bar)
		d.pivots = append(d.pivots, Pivot{
			Time:           d.candidate.swing.Time,
			EventTime:      d.candidate.swing.EventTime,
			Price:          d.candidate.swing.Price,
			Kind:           d.candidate.swing.Kind,
			ConfirmedAt:    bar.Label,
			ConfirmedTime:  cTime,
			BarTime:        d.candidate.barTime,
			AvailableSince: bar.Label,
			AvailableTime:  cTime,
		})
		d.lastConfirmation = i
		d.search = -d.search
		d.candidate = d.windowBeyond(d.candidate.swing, d.candidate.index, i)
		d.trimWindow()
		return true
	}
	d.trimWindow()
	return false
}

func (d *PivotDetector) windowBeyond(point Swing, originIdx, confirmedIdx int) *extremeItem {
	localStart := max(0, originIdx-d.baseOffset)
	localEnd := min(len(d.window)-1, confirmedIdx-d.baseOffset)
	var best *extremeItem
	var bestScore float64
	for k := localStart; k <= localEnd; k++ {
		if d.window[k].IsForming {
			continue
		}
		item := barExtreme(d.window[k], -point.Kind, d.baseOffset+k)
		if item.swing.Time <= point.Time {
			continue
		}
		score := float64(-point.Kind) * item.swing.Price
		if best == nil || score > bestScore {
			cp := item
			best = &cp
			bestScore = score
		}
	}
	return best
}

func (d *PivotDetector) trimWindow() {
	keepFrom := d.barIndex
	if d.search == 0 {
		if d.lows != nil && d.lows.index < keepFrom {
			keepFrom = d.lows.index
		}
		if d.highs != nil && d.highs.index < keepFrom {
			keepFrom = d.highs.index
		}
	} else if d.candidate != nil && d.candidate.index < keepFrom {
		keepFrom = d.candidate.index
	}
	if drop := keepFrom - d.baseOffset; drop > 0 && drop <= len(d.window) {
		d.window = slices.Delete(d.window, 0, drop)
		d.baseOffset += drop
	}
}

// Snapshot returns the current Detection including optional forming-bar pending extreme.
func (d *PivotDetector) Snapshot(forming ...Bar) Detection {
	var pending *Swing
	if d.candidate != nil {
		p := d.candidate.swing
		pending = &p
	}
	if len(d.pivots) > 0 {
		lastPivot := d.pivots[len(d.pivots)-1]
		for _, bar := range forming {
			if !bar.IsForming {
				continue
			}
			probe := barExtreme(bar, d.search, 0).swing
			if probe.Time > lastPivot.Time &&
				float64(d.search)*(probe.Price-lastPivot.Price) > 0 &&
				(pending == nil || float64(d.search)*(probe.Price-pending.Price) > 0) {
				p := probe
				pending = &p
			}
		}
		if pending != nil && (pending.Time <= lastPivot.Time || float64(d.search)*(pending.Price-lastPivot.Price) <= 0) {
			pending = nil
		}
	}
	return Detection{
		Pivots:  slices.Clone(d.pivots),
		Pending: pending,
		ATR:     d.lastATR,
		HasATR:  d.hasATR,
	}
}
