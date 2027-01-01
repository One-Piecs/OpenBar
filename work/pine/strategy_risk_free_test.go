package pine

import (
	"math"
	"strconv"
	"strings"
	"testing"

	"candle/market"
)

func TestStrategySharpeRiskFreeRate(t *testing.T) {
	const hour, day = int64(3_600_000), int64(86_400_000)
	for _, tc := range []struct {
		name     string
		interval int64
		open     func(int) int64
		perYear  float64
	}{
		{"hourly", hour, func(i int) int64 { return int64(i) * hour }, 365 * 24},
		{"weekdays", day, func(i int) int64 { return int64(i/5*7+i%5) * day }, 365 * 80.0 / 112},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bars := testBars(81)
			for i := range bars {
				bars[i].T = tc.open(i)
			}
			env := Env{IntervalMs: tc.interval}
			compile := func(arg string) *Script {
				t.Helper()
				src := strings.Replace(swingSrc, "default_qty_value = 10)", "default_qty_value = 10"+arg+")", 1)
				s, err := Compile(src)
				if err != nil {
					t.Fatal(err)
				}
				return s
			}
			run := func(s *Script, bars []market.Bar) *StrategyResult {
				t.Helper()
				m := s.Run(nil, bars, nil, 0, env)
				if m.Err != nil {
					t.Fatal(m.Err)
				}
				return m.Strategy
			}
			base := run(compile(""), bars)
			// Independently calculate the sample mean and standard deviation.
			equity := base.EquityCurve
			returns := make([]float64, len(equity)-1)
			var mean, variance float64
			for i := range returns {
				returns[i] = equity[i+1]/equity[i] - 1
				mean += returns[i]
			}
			mean /= float64(len(returns))
			for _, r := range returns {
				variance += (r - mean) * (r - mean)
			}
			std := math.Sqrt(variance / float64(len(returns)-1))
			if !(std > 0) {
				t.Fatal("fixture has no return variance")
			}
			for _, rate := range []float64{0, 2.5, -0.5} {
				arg := ", risk_free_rate = " + strconv.FormatFloat(rate, 'f', -1, 64)
				s := compile(arg)
				got := run(s, bars)
				want := (mean - rate/100/tc.perYear) / std * math.Sqrt(tc.perYear)
				if math.IsNaN(got.SharpeRatio) || math.Abs(got.SharpeRatio-want) > 1e-9 {
					t.Errorf("rate %g: Sharpe=%g, want %g", rate, got.SharpeRatio, want)
				}
				if rate == 0 && got.SharpeRatio != base.SharpeRatio {
					t.Error("explicit zero changed omitted-rate Sharpe")
				}
				if got.NetProfit != base.NetProfit || got.Equity != base.Equity || got.TotalTrades != base.TotalTrades {
					t.Error("rate changed trading results")
				}
				m := s.Run(nil, bars[:len(bars)-1], nil, 0, env)
				m = s.Run(m, bars, nil, len(bars)-2, env)
				if m.Err != nil || m.Strategy.SharpeRatio != got.SharpeRatio {
					t.Fatalf("rate %g: incremental Sharpe differs from full run (%v)", rate, m.Err)
				}
			}
		})
	}
}

func TestStrategyRiskFreeRateRejectsInvalid(t *testing.T) {
	for _, arg := range []string{`"bad"`, "close", "na", "1e309", "1e308*1e308", "true", "false", "#112233", "color.red"} {
		t.Run(arg, func(t *testing.T) {
			if _, err := Compile("strategy(\"Risk\", risk_free_rate=" + arg + ")\nplot(close)"); err == nil {
				t.Errorf("invalid risk_free_rate %s was accepted", arg)
			}
		})
	}
}
