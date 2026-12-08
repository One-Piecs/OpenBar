package main

import (
	"testing"
	"time"

	"candle/pine"
)

func TestTradingContextDoesNotFollowDuplicatedTab(t *testing.T) {
	a := testApp()
	defer a.close()
	at := a.autoState()
	arm := func() {
		at.On = true
		at.Queue = []pine.StrategySignal{{Kind: "entry"}}
		at.SignalT = 123
		at.SignalSeen = map[string]bool{"old":true}
	}
	assertReset := func() {
		t.Helper()
		if at.On || len(at.Queue)!=0 || at.SignalT!=0 || len(at.SignalSeen)!=0 {
			t.Fatal("old trading context survived chart replacement")
		}
	}
	arm()
	a.newTab()
	assertReset()
	arm()
	a.showTab(0)
	assertReset()
	a.setLayout("2h")
	arm()
	a.setActive(1)
	assertReset()
	arm()
	a.replay.active = true
	a.pollAutoTrade()
	assertReset()
	a.set.AutoTrade.SignalHook = true
	a.set.AutoTrade.SignalWebhook = "http://127.0.0.1:1/local-only"
	at.SignalT = time.Now().UnixMilli()
	a.strategySignalHook()
	if at.SignalT!=0 { t.Fatal("replay retained signal cursor") }
}

func TestBundleTradingPolicyRemainsLocal(t *testing.T) {
	a := testApp()
	defer a.close()
	a.set.OrderConfirm = orderConfirmSettings{SkipClose:true}
	a.set.TradeNotify = notifySettings{On:true,Webhook:"local-notification"}
	a.set.AutoTrade = autoTradeSettings{IndID:7,SizeMode:"fixed",Amount:"0.01",SignalHook:true,SignalWebhook:"local-signal",MaxOrders:2}
	local := a.set
	exported := machineOwn(local, settings{})
	if exported.OrderConfirm != (orderConfirmSettings{}) ||
		exported.TradeNotify != (notifySettings{}) ||
		exported.AutoTrade != (autoTradeSettings{}) {
		t.Fatal("export contains local trading policy")
	}
	incoming := defaultSettings()
	incoming.OrderConfirm.SkipAll = true
	incoming.AutoTrade = autoTradeSettings{IndID:7,SizeMode:"fixed",Amount:"999",AllowShort:true,SignalHook:true,SignalWebhook:"foreign-signal"}
	incoming.TradeNotify.Webhook = "foreign-notify"
	at := a.autoState()
	at.On = true
	at.Queue = []pine.StrategySignal{{Kind:"entry"}}
	at.SignalT = 123
	if e:=a.takeBundle(configBundle{},incoming);e!=nil {t.Fatal(e)}
	want := local.AutoTrade
	want.IndID, want.SignalHook = 0,false
	if a.set.OrderConfirm!=local.OrderConfirm || a.set.TradeNotify!=local.TradeNotify || a.set.AutoTrade!=want {
		t.Fatal("import replaced local trade authorization or kept stale strategy identity")
	}
	if at.On || len(at.Queue)!=0 || at.SignalT!=0 {t.Fatal("import retained armed state")}
}
