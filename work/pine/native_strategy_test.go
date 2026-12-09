package pine

import (
	"testing"

	"candle/market"
)

func TestNativeEntryUsesCommonMatching(t *testing.T) {
	bars := []market.Bar{
		{T: 1000, O: 100, H: 101, L: 99, C: 100},
		{T: 2000, O: 101, H: 104, L: 99, C: 102},
		{T: 3000, O: 102, H: 110, L: 90, C: 103},
	}
	s := NewNativeBacktest("test", "test", StrategyConfig{InitialCapital: 10000, DefaultQtyType: "fixed", DefaultQtyValue: 1}, nil,
		func([]market.Bar, []float64, Env) []NativeEntry { return []NativeEntry{{Bar: 0, Side: 1, Stop: 95, Target: 108}} })
	res := s.Run(nil, bars, nil, 0, Env{Tick: 1, IntervalMs: 1000}).Strategy
	if len(res.Trades) != 1 || res.Trades[0].EntryBar != 1 || res.Trades[0].ExitBar != 2 || res.Trades[0].Exit != 95 {
		t.Fatalf("next-bar fill or stop-first matching failed: %+v", res.Trades)
	}
}
