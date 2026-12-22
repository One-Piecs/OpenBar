package main

import (
	"fmt"
	"testing"
	"time"

	"candle/market"
	"candle/pine"
)

func TestMASystemSettings(t *testing.T) {
	for _, kind := range []string{"ma_system", "strat_ma_system"} {
		t.Run(kind, func(t *testing.T) {
			a := withIndicators(kind)
			tt := newTester(a, true)
			a.openIndicator(a.indicators[0].ID)
			tt.Frame()
			tt.Frame()
			for _, label := range []string{"均线组合", "均线类型", "自定义快线"} {
				if !tt.HasText(label) {
					t.Fatalf("missing %q in %s settings: %v", label, kind, tt.Texts())
				}
			}
		})
	}
}

func TestMASystemSavedIndicatorAlert(t *testing.T) {
	a := testApp()
	a.bars = make([]market.Bar, 400)
	for i := range a.bars {
		a.bars[i] = market.Bar{T: int64(i+1) * 60000, O: 100, H: 101, L: 99, C: 100, V: 10}
	}
	a.addIndicator(kindOfMust(t, "ma_system"))
	ind := a.indicators[len(a.indicators)-1]
	a.openAlerts(0)
	a.pickAlertTarget(fmt.Sprintf("cond:%d:0", ind.ID))
	a.af.repeat = true
	a.submitAlert()
	if len(a.set.Alerts) != 1 {
		t.Fatalf("alert: %+v", a.set.Alerts)
	}
	// Old indicator alerts saved only the original parameters.
	a.set.Alerts[0].IndParams = encodeIndParams(ind.Params[:24])
	var messages []string
	a.notifyDesktop = func(_, body string) { messages = append(messages, body) }
	a.bars[399].C = 200
	a.bars[399].H = 201
	a.checkIndicatorAlerts(a.symbol, a.interval, a.bars, false)
	if len(messages) != 0 {
		t.Fatal("unconfirmed signal alerted")
	}
	a.checkIndicatorAlerts(a.symbol, a.interval, a.bars, true)
	a.checkIndicatorAlerts(a.symbol, a.interval, a.bars, true)
	if len(messages) != 1 {
		t.Fatalf("expected one confirmed alert, got %v", messages)
	}
}

func TestMASystemStartMarkerOnChart(t *testing.T) {
	a := testApp()
	a.bars = make([]market.Bar, 400)
	for i := range a.bars {
		a.bars[i] = market.Bar{T: int64(i+1) * 60000, O: 100, H: 101, L: 99, C: 100, V: 10}
	}
	a.bars[399].C = 200
	a.bars[399].H = 201
	a.addIndicator(kindOfMust(t, "ma_system"))
	tt := newTester(a, true)
	defer tt.Close()
	tt.Frame()
	entries := a.strategyEntries()
	if len(entries) != 1 || entries[0].kind.key != "ma_system" {
		t.Fatalf("combined system missing from strategy tester: %+v", entries)
	}
	s := a.seriesFor(&a.indicators[len(a.indicators)-1])
	if s == nil || s.vm == nil || s.vm.Err != nil {
		t.Fatalf("indicator did not run: %+v", s)
	}
	shape := kindOfMust(t, "ma_system").script.Shapes[0]
	if shape.Style != pine.ShapeLabelUp || shape.Text != "L" || shape.Size != 3 || shape.TextColor != 0xffffffff {
		t.Fatalf("unexpected long marker: %+v", shape)
	}
}

func TestMASystemMarkerSettingVisible(t *testing.T) {
	a := withIndicators("ma_system")
	tt := newTester(a, true)
	defer tt.Close()
	tt.Resize(1320, 650)
	a.openIndicator(a.indicators[0].ID)
	tt.Frame()
	tt.Frame()
	panel := findBounds(t, tt, "MA System 设置")
	tt.Wheel(testPoint(panel.X+panel.W/2, panel.Y+150), 0, 3000, false, 0)
	tt.Advance(time.Second)
	if !tt.HasText("标记显示") {
		t.Fatalf("marker setting not visible: %v", tt.Texts())
	}
}
