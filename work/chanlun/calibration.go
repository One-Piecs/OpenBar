package chanlun

import (
	"slices"
	"candle/market"
)

type Calibration struct{ Up, Flat, Down, Samples int }

// Samples are disjoint historical prefixes, matched using the same three
// structural factors as trend-workbench.
func Calibrate(bars []market.Bar, old bool, current Bias) Calibration {
	var result Calibration
	const horizon = 12
	for i := 59; i+horizon < len(bars); i += horizon {
		prefix := bars[:i+1]
		state := Assess(prefix, Analyze(prefix, old)).State
		distance := 0
		for j, v := range state {
			d := v - current.State[j]
			if d < 0 {
				d = -d
			}
			distance += d
		}
		if distance > 1 || bars[i].C <= 0 {
			continue
		}
		change := bars[i+horizon].C/bars[i].C - 1
		if change > .002 {
			result.Up++
		} else if change < -.002 {
			result.Down++
		} else {
			result.Flat++
		}
		result.Samples++
	}
	return result
}


// CalibrationCache records completed sample states independently of the
// current bias. Only an exact unchanged prefix can reuse observations.
// Value semantics allow a worker to extend a copy before publishing it.
type CalibrationCache struct {
	Count int
	Old bool
	next int
	groups [27]Calibration
}

// CalibrateAppend uses the same sample grid, threshold, and distance as
// Calibrate. previousBars must be the immutable input of previous.
func CalibrateAppend(bars []market.Bar, old bool, current Bias, previous CalibrationCache, previousBars []market.Bar) (Calibration, CalibrationCache) {
	cache:=previous
	if cache.Count!=len(previousBars)||cache.Count>len(bars)||cache.Old!=old||cache.next<59||!slices.Equal(previousBars,bars[:min(len(bars),len(previousBars))]){
		cache=CalibrationCache{Old:old,next:59}
	}
	const horizon=12
	for i:=cache.next;i+horizon<len(bars);i+=horizon{
		prefix:=bars[:i+1]
		state:=Assess(prefix,Analyze(prefix,old)).State
		cache.next=i+horizon
		if bars[i].C<=0{continue}
		idx:=(state[0]+1)*9+(state[1]+1)*3+state[2]+1
		g:=&cache.groups[idx]
		change:=bars[i+horizon].C/bars[i].C-1
		if change>.002{g.Up++}else if change < -.002{g.Down++}else{g.Flat++}
		g.Samples++
	}
	cache.Count=len(bars)
	var result Calibration
	for i,g:=range cache.groups{
		state:=[3]int{i/9-1,i/3%3-1,i%3-1}
		distance:=0
		for j,v:=range state{d:=v-current.State[j];if d<0{d=-d};distance+=d}
		if distance<=1{result.Up+=g.Up;result.Down+=g.Down;result.Flat+=g.Flat;result.Samples+=g.Samples}
	}
	return result,cache
}
