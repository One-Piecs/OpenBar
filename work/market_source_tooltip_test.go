package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"candle/lang"
	"candle/market"
)

func assertMarketStatusTip(t *testing.T, tt *ui.Tester, status, want string) {
	t.Helper()
	tt.MoveTo(testPoint(5, 5))
	tt.Frame()
	r, ok := tt.Find(status)
	if !ok {
		t.Fatalf("status %q absent", status)
	}
	tt.MoveTo(testPoint(r.X+r.W/2, r.Y+r.H/2))
	tt.Frame()
	tt.Advance(700 * time.Millisecond)
	tt.Frame()
	texts := tt.Texts()
	if !slices.Contains(texts, want) {
		for _, text := range texts {
			if strings.HasPrefix(text, lang.T("行情源")) {
				t.Logf("visible source: %q", text)
			}
		}
		t.Fatalf("status %q did not show tooltip %q", status, want)
	}
}

func TestMarketStatusTipForExplicitAShareSource(t *testing.T) {
	for _, source := range []market.AShareSource{market.AShareEastmoney, market.AShareTencent, market.AShareTDX} {
		t.Run(string(source), func(t *testing.T) {
			a := yahooApp("SSE:600795", "1m", 60_000)
			a.applyAShareSource(source)
			a.loading, a.stream = false, live
			tt := newTester(a, true)
			defer tt.Close()
			assertMarketStatusTip(t, tt, lang.T("实时"), lang.T("行情源")+": "+lang.T(source.Label()))
		})
	}
}

func TestMarketStatusTipForOtherChartRoutes(t *testing.T) {
	t.Run("direct A-share auto", func(t *testing.T) {
		a := yahooApp("SSE:600795", "1m", 60_000)
		a.set.HubOff = true
		tt := newTester(a, true)
		defer tt.Close()
		assertMarketStatusTip(t, tt, lang.T("实时"), lang.T("行情源")+": "+lang.T("自动"))
	})
	t.Run("Sina secondary", func(t *testing.T) {
		a := yahooApp("US:AAPL", "1m", 60_000)
		a.yahoo.Backup = market.Backup{}
		a.cell.marketSource = a.share.beginMarketSource(market.ChartSecondary)
		tt := newTester(a, true)
		defer tt.Close()
		assertMarketStatusTip(t, tt, lang.T("备用行情"), lang.T("行情源")+": Sina")
	})
}

func TestMarketStatusTipUpdatesAcrossFallbacks(t *testing.T) {
	a := yahooApp("SSE:600795", "1m", 60_000)
	tt := newTester(a, true)
	defer tt.Close()
	assertMarketStatusTip(t, tt, lang.T("实时"), lang.T("行情源待确认"))

	for _, step := range []struct {
		source           market.ChartSource
		status, provider string
	}{
		{market.ChartHub, "实时", "Longbridge Hub"},
		{market.ChartTDX, "备用行情", "通达信"},
		{market.ChartFallback, "备用行情", "东方财富"},
		{market.ChartSecondary, "备用行情", "腾讯"},
		{market.ChartHub, "实时", "Longbridge Hub"},
	} {
		a.cell.marketSource = a.share.beginMarketSource(step.source)
		a.publishUI()
		tt.Frame()
		assertMarketStatusTip(t, tt, lang.T(step.status), lang.T("行情源")+": "+lang.T(step.provider))
	}
}
