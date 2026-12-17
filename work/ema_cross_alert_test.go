package main

import (
	"candle/lang"
	"candle/market"
	"fmt"
	"strings"
	"testing"
)

func TestEMACrossConfirmedAlerts(t *testing.T) {
	for _, tc := range []struct {
		name    string
		cross   float64
		item    int
		message string
	}{
		{"golden", 200, 0, "EMA Golden Cross"}, {"death", 1, 1, "EMA Death Cross"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := testApp()
			bars := make([]market.Bar, 40)
			for i := range bars {
				bars[i] = market.Bar{T: int64(i+1) * 60000, O: 100, H: 100, L: 100, C: 100, V: 1}
			}
			a.bars = bars
			a.addIndicator(kindOfMust(t, "strat_ma_cross"))
			ind := a.indicators[len(a.indicators)-1]
			a.openAlerts(0)
			target := fmt.Sprintf("cond:%d:%d", ind.ID, tc.item)
			found := false
			for _, opt := range a.alertTargets(a.symbol) {
				if opt.key == target {
					found = true
				}
			}
			if !found {
				t.Fatal("condition absent from alert options")
			}
			a.pickAlertTarget(target)
			if !strings.Contains(a.af.note, tc.message) {
				t.Fatalf("message: %q", a.af.note)
			}
			a.af.repeat = true
			a.submitAlert()
			if len(a.set.Alerts) != 1 || a.set.Alerts[0].IndItem != tc.item {
				t.Fatalf("alert: %+v", a.set.Alerts)
			}
			var messages []string
			a.notifyDesktop = func(_, body string) { messages = append(messages, body) }
			bars[len(bars)-1].C = tc.cross
			a.checkIndicatorAlerts(a.symbol, a.interval, bars, false)
			if len(messages) != 0 {
				t.Fatal("fired on open bar")
			}
			bars[len(bars)-1].C = 100
			a.checkIndicatorAlerts(a.symbol, a.interval, bars, true)
			if len(messages) != 0 {
				t.Fatal("fired on vanished cross")
			}
			bars[len(bars)-1].C = tc.cross
			a.checkIndicatorAlerts(a.symbol, a.interval, bars, true)
			a.checkIndicatorAlerts(a.symbol, a.interval, bars, true)
			if len(messages) != 1 || !strings.Contains(messages[0], tc.message) || strings.Contains(messages[0], "{{") {
				t.Fatalf("notifications: %q", messages)
			}
		})
	}
}

func TestEMACrossAlertDialogLanguages(t *testing.T) {
	for _, tc := range []struct{ language, price, golden, death, create string }{
		{"", "最新价", "EMA Cross · 金叉", "EMA Cross · 死叉", "创建警报"},
		{"en", "Last price", "EMA Cross · Bull cross", "EMA Cross · Bear cross", "Create alert"},
	} {
		t.Run(tc.language, func(t *testing.T) {
			lang.Set(tc.language)
			defer lang.Set("")
			a := testApp()
			a.addIndicator(kindOfMust(t, "strat_ma_cross"))
			tt := newTester(a, true)
			a.openAlerts(0)
			tt.Frame()
			click(t, tt, tc.price)
			tt.Frame()
			if !tt.HasText(tc.golden) || !tt.HasText(tc.death) {
				t.Fatalf("missing options: %q", tt.Texts())
			}
			click(t, tt, tc.golden)
			click(t, tt, tc.create)
			if len(a.set.Alerts) != 1 || a.set.Alerts[0].IndItem != 0 {
				t.Fatalf("saved: %+v", a.set.Alerts)
			}
		})
	}
}

func TestEMACrossAlertBackgroundSymbol(t *testing.T) {
	a := testApp()
	bars := make([]market.Bar, 40)
	for i := range bars {
		bars[i] = market.Bar{T: int64(i+1) * 60000, O: 100, H: 100, L: 100, C: 100, V: 1}
	}
	a.bars = bars
	sym, iv := a.symbol, a.interval
	a.addIndicator(kindOfMust(t, "strat_ma_cross"))
	ind := a.indicators[len(a.indicators)-1]
	a.openAlerts(0)
	a.pickAlertTarget(fmt.Sprintf("cond:%d:0", ind.ID))
	a.submitAlert()
	if len(a.set.Alerts) != 1 {
		t.Fatal("alert not saved")
	}
	a.symbol = "OTHER"
	var notices int
	a.notifyDesktop = func(_, _ string) { notices++ }
	bars[len(bars)-1].C = 200
	a.checkIndicatorAlerts(sym, iv, bars, false)
	if notices != 0 {
		t.Fatal("background open bar fired")
	}
	a.checkIndicatorAlerts(sym, iv, bars, true)
	if notices != 1 {
		t.Fatalf("background close notifications: %d", notices)
	}
}

func TestEMACrossAlertModeSwitch(t *testing.T) {
	a := testApp()
	a.addIndicator(kindOfMust(t, "strat_ma_cross"))
	tt := newTester(a, true)
	a.openIndicatorAlert(a.indicators[len(a.indicators)-1].ID)
	tt.Frame()
	click(t, tt, "每次")
	if !a.af.repeat {
		t.Fatal("every was not selected")
	}
	tt.Frame()
	click(t, tt, "仅一次")
	if a.af.repeat {
		t.Fatal("once was not selected")
	}
}

func TestAlertDialogChoicesAndMessages(t *testing.T) {
	a := testApp()
	a.addIndicator(kindOfMust(t, "strat_ma_cross"))
	ind := a.indicators[len(a.indicators)-1]
	tt := newTester(a, true)
	a.openAlerts(0)
	tt.Frame()
	for _, choice := range []struct{ label, value string }{{"上穿", "up"}, {"下穿", "down"}, {"穿过", "cross"}} {
		click(t, tt, choice.label)
		if a.af.cond != choice.value {
			t.Fatalf("%s: %s", choice.label, a.af.cond)
		}
	}
	golden := fmt.Sprintf("cond:%d:0", ind.ID)
	death := fmt.Sprintf("cond:%d:1", ind.ID)
	a.pickAlertTarget(golden)
	a.pickAlertTarget(death)
	if !strings.Contains(a.af.note, "EMA Death Cross") {
		t.Fatalf("wrong default: %q", a.af.note)
	}
	a.af.note = "my message"
	a.pickAlertTarget(golden)
	if a.af.note != "my message" {
		t.Fatalf("custom message changed: %q", a.af.note)
	}
}
