package main

import (
	"path/filepath"
	"testing"

	"candle/lang"
	"candle/market"
)

// Sina picked for the US stocks in the settings serves them alone, from the
// confirmation on and after a restart (#354).
func TestUSSourcePicker(t *testing.T) {
	lang.Set("")
	a := testApp()
	a.file = filepath.Join(t.TempDir(), "settings.json")
	a.open("US:AAPL", "1d")
	a.loading, a.bars = false, fakeBars(100, 86_400_000)
	a.set.StocksETH = true
	tt := newTester(a, true)
	defer tt.Close()
	tt.Resize(1320, 620)
	pick := func(label, button string) {
		click(t, tt, "图表设置")
		click(t, tt, "数据源")
		if picker, ok := selectAccess(tt, lang.T("美股数据源")); ok && (picker.Offscreen || picker.Bounds.H < 24) {
			box := picker.UnclippedBounds
			tt.Wheel(testPoint(box.X+box.W/2, box.Y-160), 0, 220, false, 0)
			tt.Frame()
		}
		selectComboOption(t, tt, "美股数据源", label)
		a.save()
		if _, ok := a.feedOf("US:AAPL").(market.Backup); ok != (a.usSource == market.USSina) || loadSettings(a.file).USSource != a.usSource {
			t.Fatal("the source changed before the confirmation")
		}
		click(t, tt, button)
	}
	gen := a.gen
	pick("新浪财经", "取消")
	if a.set.USSource != market.USAuto || a.gen != gen {
		t.Fatal("取消 kept the source")
	}
	pick("新浪财经", "确认")
	if a.gen == gen || a.share.key != "US:AAPL 1d eth sina" {
		t.Fatalf("the chart did not load again from Sina: %q", a.share.key)
	}
	for _, app := range []*application{a, testAppFrom(loadSettings(a.file))} {
		if b, ok := app.barFeed("US:AAPL").(market.Backup); !ok || !b.ETH {
			t.Fatalf("US:AAPL's bars come from %T", app.barFeed("US:AAPL"))
		}
		if _, ok := app.feedOf("CME:NQ").(market.Yahoo); !ok {
			t.Fatal("CME:NQ left Yahoo")
		}
		if source, _, _ := app.klineProfile("US:AAPL"); source != "Sina" {
			t.Fatalf("Sina's bars are kept with %s's", source)
		}
		if g := app.feedGroups([]string{"US:AAPL", "CME:NQ", "US:MU"}); len(g) != 2 {
			t.Fatalf("quotes asked together: %v", g)
		}
	}
	pick("自动", "确认")
	hub, ok := a.feedOf("US:AAPL").(market.Longbridge)
	if !ok || loadSettings(a.file).USSource != market.USAuto {
		t.Fatalf("自动 did not restore the Fork route: %T", a.feedOf("US:AAPL"))
	}
	if _, ok := hub.Fallback.(market.Yahoo); !ok {
		t.Fatalf("自动 fallback is %T, want Yahoo", hub.Fallback)
	}
}
