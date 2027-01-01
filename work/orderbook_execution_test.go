package main

import (
	"context"
	"testing"

	"candle/lang"
	"candle/market"
	"github.com/egoist/mygo/ui"
)

func TestOrderBookExecutionDialog(t *testing.T) {
	lang.Set("en")
	t.Cleanup(func() { lang.Set("") })
	a := orderBookMockApp(func(_ context.Context, sym string, _ int) (market.OrderBook, error) {
		return market.OrderBook{
			Symbol: sym, UpdatedAt: 1700000000000,
			Bids: []market.DepthLevel{{Price: 99, Qty: 1, Total: 1}, {Price: 98, Qty: 2, Total: 3}},
			Asks: []market.DepthLevel{{Price: 101, Qty: 1, Total: 1}, {Price: 103, Qty: 2, Total: 3}},
		}, nil
	})
	tt := newTester(a, true)
	click(t, tt, "Tools")
	click(t, tt, "Order book")
	click(t, tt, "Estimate execution…")
	if !a.execution.Open || !a.modalOpen() {
		t.Fatal("execution dialog not modal")
	}
	want := func(text string) {
		t.Helper()
		if !tt.HasText(text) {
			t.Errorf("missing %q: %v", text, tt.Texts())
		}
	}
	want("BTC/USDT · Snapshot 2023-11-14 22:13:20 UTC")
	want("Fill VWAP 101")
	want("Fill VWAP 99")
	want("Visible fill 1 / 1")

	typeQty := func(v string) {
		t.Helper()
		f, ok := tt.AccessByRole(ui.RoleTextField, "Base asset quantity")
		if !ok {
			t.Fatal("no quantity control")
		}
		tt.ClickAt(testPoint(f.Bounds.X+f.Bounds.W/2, f.Bounds.Y+f.Bounds.H/2))
		tt.Frame()
		press(tt, ui.Cmd, ui.KeyA)
		tt.Type(v)
		tt.Frame()
		tt.Frame()
	}
	typeQty("5")
	want("Insufficient visible depth; partial fill only")
	want("Visible fill 3 / 5")
	want("Fill VWAP 102.3333333")
	// Mutating the incoming book must not change this frozen estimate.
	a.ob.Book.Asks[0].Price = 105
	a.ob.Book.UpdatedAt++
	a.publishUI()
	tt.Frame()
	tt.Frame()
	want("Fill VWAP 102.3333333")
	if a.execution.Book.Asks[0].Price != 101 {
		t.Fatal("snapshot aliases live book")
	}
	typeQty("NaN")
	want("Enter a finite quantity greater than zero")
	if tt.HasText("Fill VWAP 102.3333333") {
		t.Fatal("stale estimate shown for invalid input")
	}
	for _, txt := range tt.Texts() {
		if han(txt) {
			t.Errorf("English execution dialog showed Chinese: %q", txt)
		}
	}
	click(t, tt, "Close execution estimate")
	if a.execution.Open || a.modalOpen() {
		t.Fatal("closing execution estimate left modal open")
	}
	// Failed refresh must not start an estimate from a stale book.
	a.ob.Err = "timeout"
	a.openExecutionEstimate()
	if a.execution.Open {
		t.Fatal("opened stale failed book")
	}
}
