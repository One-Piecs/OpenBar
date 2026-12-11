package market

import "testing"

func TestMarketChartFeedOptionalPolicy(t *testing.T) {
	var original Feed = Longbridge{Session: "all"}
	chart, ok := original.(ChartFeed)
	if !ok {
		t.Fatal("Longbridge must expose pinned chart capability")
	}
	strict := chart.WithChartVendorOHLCV(chart.UseVendorOHLCV("US:AAPL", "1m"))
	low := strict.WithChartLowPriority(true)
	if chart.ChartVendorOHLCV() || !strict.ChartVendorOHLCV() || !low.ChartVendorOHLCV() {
		t.Fatal("chart policy leaked into the shared feed")
	}
	if strict.(Longbridge).LowPriority || !low.(Longbridge).LowPriority {
		t.Fatal("request priority leaked into the chart feed")
	}
	for _, tc := range []struct{ symbol, interval, want string }{
		{"US:AAPL", "1m", "none"},
		{"US:AAPL", "1d", "forward"},
		{"HKEX:00700", "1m", "forward"},
	} {
		if got := chart.ChartAdjustment(tc.symbol, tc.interval); got != tc.want {
			t.Fatalf("%s %s basis=%q want=%q", tc.symbol, tc.interval, got, tc.want)
		}
	}
	if got := (Longbridge{Adjust: "none"}).ChartAdjustment("HKEX:00700", "1d"); got != "none" {
		t.Fatal("explicit adjustment must win")
	}
	for _, f := range []Feed{Binance{}, Yahoo{}, Eastmoney{}, Perp{}} {
		if _, ok := f.(ChartFeed); ok {
			t.Fatalf("ordinary provider unexpectedly implements chart capability: %T", f)
		}
		if _, ok := f.(RecoveringQuoteFeed); ok {
			t.Fatalf("ordinary provider unexpectedly implements recovery capability: %T", f)
		}
	}
}
