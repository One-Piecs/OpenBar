package main

import (
	"candle/chanlun"
	"candle/market"
)

// chanPlan is a frozen model plan, updated only by subsequent closed bars.
type chanPlan struct {
	long                                                      bool
	entryLow, entryHigh, trigger, stop, target1, target2, atr float64
	generated, through                                        int64
	generatedIndex, anchorIndex                               int
	anchorTime                                                int64
	previousClose                                             float64
	evaluated                                                 int
	status                                                    string
}

// Value adapters preserve existing private plan fields and persistence format.
func enginePlan(p chanPlan) chanlun.Plan {
	return chanlun.Plan{
		Long: p.long,
		EntryLow: p.entryLow,
		EntryHigh: p.entryHigh,
		Trigger: p.trigger,
		Stop: p.stop,
		Target1: p.target1,
		Target2: p.target2,
		Atr: p.atr,
		Generated: p.generated,
		Through: p.through,
		GeneratedIndex: p.generatedIndex,
		AnchorIndex: p.anchorIndex,
		AnchorTime: p.anchorTime,
		PreviousClose: p.previousClose,
		Evaluated: p.evaluated,
		Status: p.status,
	}
}

func chartPlan(p chanlun.Plan) chanPlan {
	return chanPlan{
		long: p.Long,
		entryLow: p.EntryLow,
		entryHigh: p.EntryHigh,
		trigger: p.Trigger,
		stop: p.Stop,
		target1: p.Target1,
		target2: p.Target2,
		atr: p.Atr,
		generated: p.Generated,
		through: p.Through,
		generatedIndex: p.GeneratedIndex,
		anchorIndex: p.AnchorIndex,
		anchorTime: p.AnchorTime,
		previousClose: p.PreviousClose,
		evaluated: p.Evaluated,
		status: p.Status,
	}
}

func newChanPlan(bars []market.Bar, chart chanChart, long bool) chanPlan {
	return chartPlan(chanlun.NewPlan(bars, engineChart(chart), long))
}

func (p *chanPlan) advance(b market.Bar) {
	state := enginePlan(*p)
	state.Advance(b)
	*p = chartPlan(state)
}

func rebuildChanPlans(bars []market.Bar, old bool) [2]chanPlan {
	p := chanlun.RebuildPlans(bars, old)
	return [2]chanPlan{chartPlan(p[0]), chartPlan(p[1])}
}

func resumeChanPlans(bars []market.Bar, old bool, previous [2]chanPlan, last market.Bar, previousBars []market.Bar) ([2]chanPlan, bool) {
	p, ok := chanlun.ResumePlans(bars, old, [2]chanlun.Plan{enginePlan(previous[0]), enginePlan(previous[1])}, last, previousBars)
	return [2]chanPlan{chartPlan(p[0]), chartPlan(p[1])}, ok
}

// chanBarsHash detects corrections within the loaded history as well as appends.
// chanBarsHash is retained for existing callers and persisted hash compatibility.
func chanBarsHash(bars []market.Bar) uint64 { return analysisBarsHash(bars) }
