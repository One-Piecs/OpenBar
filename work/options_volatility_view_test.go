package main

import (
	"context"
	"testing"
	"time"

	"candle/lang"
	"candle/market"
)

func TestVolatilityPanel(t *testing.T) {
	lang.Set("en")
	t.Cleanup(func() { lang.Set("") })
	now := time.Now().UTC().Truncate(time.Minute)
	var quotes []market.Option
	for _, d := range []int{30, 90} {
		exp := now.Add(time.Duration(d) * 24 * time.Hour)
		for _, o := range []struct {
			strike, iv float64
			call       bool
		}{{60000, .55, false}, {80000, .45, true}, {100000, .4, true}} {
			quotes = append(quotes, market.Option{Expiry: exp, Strike: o.strike, IV: o.iv, Call: o.call, Underlying: 80000, Index: 80000, OI: 100})
		}
	}
	calls := 0
	a := gexMockApp(func(context.Context, string) ([]market.Option, error) { calls++; return quotes, nil })
	tt := newTester(a, true)
	click(t, tt, "Tools")
	click(t, tt, "Options gamma (GEX)")
	click(t, tt, "Implied volatility")
	tt.Frame()
	for _, want := range []string{"Volatility smile", "Term structure", "ATM IV", "25Δ RR"} {
		if !tt.HasText(want) {
			t.Errorf("volatility panel missing %q from %v", want, tt.Texts())
		}
	}
	if calls != 1 {
		t.Errorf("switch tab fetched %d times, want 1", calls)
	}
	far := quotes[3].Expiry
	click(t, tt, far.Format("2006-01-02 15:04"))
	tt.Frame()
	if !a.gex.volExpiry.Equal(far) {
		t.Errorf("selected %v, want %v", a.gex.volExpiry, far)
	}
	if calls != 1 {
		t.Errorf("select expiry fetched %d times, want 1", calls)
	}
	for _, s := range tt.Texts() {
		if han(s) {
			t.Errorf("English panel showed Chinese: %q", s)
		}
	}
	shot(t, tt, "options-volatility-en")
	click(t, tt, "GEX")
	if a.gex.volTab {
		t.Error("did not return to GEX")
	}
}
