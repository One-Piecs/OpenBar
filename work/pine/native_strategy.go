package pine

import "candle/market"

// NativeEntry is a model signal confirmed at the close of Bar. The common
// strategy engine places the market order and frozen protective bracket.
type NativeEntry struct {
	Bar          int
	Side         int
	Stop, Target float64
}

func NewNativeBacktest(title, short string, cfg StrategyConfig, inputs []Input, entries func([]market.Bar, []float64, Env) []NativeEntry) *Script {
	return &Script{Title: title, Short: short, Overlay: true, Precision: -1, IsStrategy: true,
		BacktestOnly: true, Strategy: cfg, Inputs: inputs, nativeEntries: entries}
}

func (s *Script) runNativeEntries(bars []market.Bar, inputs []float64, env Env) *Machine {
	m := &Machine{s: s, bars: bars, n: len(bars), env: env}
	m.setInputs(s, inputs)
	st := newStrategyState(s.Strategy, len(bars))
	m.strat = st
	tick := m.tick()
	signals := s.nativeEntries(bars, m.inputs, env)
	next := 0
	for i, bar := range bars {
		st.beforeBar(i, bar, tick)
		for next < len(signals) && signals[next].Bar <= i {
			sig := signals[next]
			next++
			if sig.Bar != i || st.posSide != 0 || len(st.pending) != 0 || !validPrice(sig.Stop) || !validPrice(sig.Target) {
				continue
			}
			if sig.Side == 1 && !(sig.Stop < bar.C && bar.C < sig.Target) ||
				sig.Side == -1 && !(sig.Target < bar.C && bar.C < sig.Stop) ||
				sig.Side != 1 && sig.Side != -1 {
				continue
			}
			id := "Chan Long"
			if sig.Side < 0 {
				id = "Chan Short"
			}
			st.queueEntry(id, sig.Side, nan, nan, nan, "", i)
			st.registerExit(exitOrder{id: id + " exit", fromEntry: id, stop: sig.Stop, limit: sig.Target,
				qty: nan, qtyPct: nan, profit: nan, loss: nan, trailPrice: nan, trailPoints: nan, trailOffset: nan, placedBar: i})
		}
		st.afterBar(i, bar, tick)
	}
	m.Strategy = st.finalize(bars, env, nil, 0)
	return m
}
