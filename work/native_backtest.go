package main

import (
	"fmt"
	"slices"

	"candle/market"
	"candle/pine"
)

// The request is keyed by the entire closed input, parameters, and chart
// generation. A repaint or a forming tick must never start a new scan.
func (a *application) syncNativeBacktest(ind *indicator, k *indKind, s *series, bars []market.Bar, env pine.Env, envKey string) {
	params := k.inputs(ind.Params, ind.Times)
	key := fmt.Sprintf("%d|%d|%s|%s|%s|%v|%x|%s", a.gen, a.analysisReplayGen, a.symbol, a.interval, k.key, params, chanBarsHash(bars), envKey)
	if s.nativeKey != key {
		s.nativeKey = key
		s.nativeDone = ""
		s.vm = nil
		s.out = nil
	}
	if s.nativeDone == key || s.nativeBusy || len(bars) == 0 {
		return
	}
	s.nativeBusy = true
	cell, id, script := a.cell, ind.ID, k.script
	generation, replayGeneration := a.gen, a.analysisReplayGen
	input, params := slices.Clone(bars), slices.Clone(params)
	env.LastClosed = true
	a.spawn(func() {
		vm := script.Run(nil, input, params, 0, env)
		a.post(func() {
			a.on(cell, func() {
				s.nativeBusy = false
				if cell.gen != generation || cell.analysisReplayGen != replayGeneration || cell.series[id] != s || s.nativeKey != key {
					return
				}
				s.vm, s.nativeDone = vm, key
			})
		})
	})
}
