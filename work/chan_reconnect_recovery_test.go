package main

import (
	"testing"
	"time"

	"candle/lang"
	"candle/market"
	ui "github.com/egoist/mygo/ui"
)

func TestChanStaleReconnectClearsOnFreshRecoveredBar(t *testing.T) {
	a := testApp()
	a.symbol, a.interval = "BTCUSDT", "1m"
	a.err = ""
	a.loading = false
	minute := time.Now().UnixMilli() / 60_000 * 60_000

	a.stream = reconnecting
	a.bars = []market.Bar{{T: minute - 60_000, O: 100, H: 101, L: 99, C: 100, V: 1}}
	a.addBars([]market.Bar{{T: minute, O: 100, H: 102, L: 99, C: 101, V: 2}})

	if a.stream != subscribed {
		t.Fatalf("fresh recovered bar left stream=%d, want subscribed(%d)", a.stream, subscribed)
	}
	if !a.chanDataFresh() {
		t.Fatal("forecast panel still paused after authoritative recovery")
	}
	if got, _ := a.streamState(&ui.Theme{}, paletteFor(false)); got == lang.T("重连中") {
		t.Fatal("status still renders 重连中")
	}
}

func TestChanStaleReconnectClearsOnFormingCurrentMinute(t *testing.T) {
	a := testApp()
	a.symbol, a.interval = "BTCUSDT", "1m"
	a.stream = reconnecting
	now := time.Now().UnixMilli()
	minute := now / 60_000 * 60_000
	a.clock = now - time.Now().UnixMilli()
	a.bars = []market.Bar{{T: minute - 60_000, O: 100, H: 101, L: 99, C: 100, V: 1}}
	a.addBars([]market.Bar{{T: minute, O: 100, H: 102, L: 99, C: 101, V: 2}})
	if a.stream != subscribed {
		t.Fatalf("forming current minute left stream=%d", a.stream)
	}
}

func TestChanStaleReconnectKeptWhenBarStaleOrUncertain(t *testing.T) {
	minute := time.Now().UnixMilli() / 60_000 * 60_000
	tests := []struct {
		name  string
		setup func(a *application)
		barT  int64
	}{
		{"stale last bar", func(a *application) {}, minute - 10*60_000},
		{"feed error", func(a *application) { a.err = "boom" }, minute},
		{"still loading", func(a *application) { a.loading = true }, minute},
		{"recovery anchor", func(a *application) {
			a.share = &sharedFeed{}
			a.share.recoveryAt(nil).recoveryAnchor.Store(minute)
		}, minute},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			a := testApp()
			a.symbol, a.interval = "BTCUSDT", "1m"
			a.stream = reconnecting
			tc.setup(a)
			a.bars = []market.Bar{{T: tc.barT - 60_000, O: 100, H: 101, L: 99, C: 100, V: 1}}
			a.addBars([]market.Bar{{T: tc.barT, O: 100, H: 102, L: 99, C: 101, V: 2}})
			if a.stream != reconnecting {
				t.Fatalf("stream=%d, want reconnecting(%d)", a.stream, reconnecting)
			}
			if a.chanDataFresh() {
				t.Fatal("forecast marked fresh while feed not recovered")
			}
		})
	}
}

func TestChanStaleReconnectOffscreenStatusRecovers(t *testing.T) {
	a := testApp()
	a.symbol, a.interval = "BTCUSDT", "1m"
	minute := time.Now().UnixMilli() / 60_000 * 60_000
	a.bars = []market.Bar{{T: minute - 60_000, O: 100, H: 101, L: 99, C: 100, V: 1}}
	a.stream = reconnecting
	tt := newTester(a, false)
	_ = tt
	if got, _ := a.streamState(&ui.Theme{}, paletteFor(false)); got != lang.T("重连中") {
		t.Fatalf("precondition status=%q", got)
	}
	a.addBars([]market.Bar{{T: minute, O: 100, H: 102, L: 99, C: 101, V: 2}})
	tt.Frame()
	if got, _ := a.streamState(&ui.Theme{}, paletteFor(false)); got == lang.T("重连中") {
		t.Fatal("fresh recovered bar left reconnecting status")
	}
}
