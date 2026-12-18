package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/egoist/mygo/ui"

	"candle/market"
)

func TestLongbridgeOrderBookPanel(t *testing.T) {
	publish := make(chan struct{})
	disconnect := make(chan struct{})
	publishTrades := make(chan struct{})
	var hongKongSnapshots atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/meta":
			fmt.Fprint(w, `{"ready":true,"quoteLevel":"HK:LV2;SH:Delay"}`)
		case "/v1/trades":
			if r.URL.Query().Get("symbol") == "600519.SH" {
				fmt.Fprint(w, `{"symbol":"600519.SH","market":"CN","trades":[{"time":1797559200,"price":999.5,"volume":10}]}`)
				return
			}
			if r.URL.Query().Get("symbol") != "700.HK" || r.URL.Query().Get("count") != "50" {
				t.Errorf("unexpected trades query: %s", r.URL.RawQuery)
			}
			fmt.Fprint(w, `{"symbol":"700.HK","market":"HK","trades":[{"time":1797559200,"price":10.805,"volume":20,"direction":"Neutral"}]}`)
		case "/v1/depth":
			switch symbol := r.URL.Query().Get("symbol"); symbol {
			case "700.HK":
				if hongKongSnapshots.Add(1) > 1 {
					fmt.Fprint(w, `{"symbol":"700.HK","market":"HK","timestamp":"2026-12-18T02:00:01.000Z",
						"bids":[{"position":1,"price":310,"volume":50}],"asks":[{"position":1,"price":311,"volume":20}]}`)
					return
				}
				fmt.Fprint(w, `{"symbol":"700.HK","market":"HK","timestamp":"2026-12-18T02:00:00.100Z",
					"bids":[{"position":1,"price":300,"volume":50},{"position":2,"price":299,"volume":40}],
					"asks":[{"position":1,"price":301,"volume":20},{"position":2,"price":302,"volume":30}]}`)
			case "600519.SH":
				fmt.Fprint(w, `{"symbol":"600519.SH","market":"CN","timestamp":"2026-12-18T02:00:00.100Z","bids":[],"asks":[]}`)
			default:
				t.Errorf("unexpected symbol: %q", symbol)
				http.NotFound(w, r)
			}
		case "/v1/stream":
			socket, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer socket.CloseNow()
			var request struct{ Symbols, Channels []string }
			if wsjson.Read(r.Context(), socket, &request) != nil || len(request.Symbols) != 1 {
				return
			}
			if request.Symbols[0] != "700.HK" {
				_, _, _ = socket.Read(r.Context())
				return
			}
			if len(request.Channels) == 1 && request.Channels[0] == "trades" {
				select {
				case <-publishTrades:
				case <-t.Context().Done():
					return
				}
				frame := `{"type":"trades","symbol":"700.HK","trades":[
					{"time":1797559200,"price":10.805,"volume":20,"direction":"Neutral"},
					{"time":1797559201,"price":10.81,"volume":10,"direction":"Up"},
					{"time":1797559201,"price":10.81,"volume":10,"direction":"Up"}]}`
				if socket.Write(r.Context(), websocket.MessageText, []byte(frame)) == nil {
					_, _, _ = socket.Read(r.Context())
				}
				return
			}
			if hongKongSnapshots.Load() > 1 {
				_, _, _ = socket.Read(r.Context())
				return
			}
			select {
			case <-publish:
			case <-t.Context().Done():
				return
			}
			frame := `{"type":"depth","symbol":"700.HK","data":{"symbol":"700.HK","market":"HK","timestamp":"2026-12-18T02:00:00.100Z",
				"bids":[{"position":1,"price":300,"volume":15}],"asks":[{"position":1,"price":301,"volume":20}]}}`
			if socket.Write(r.Context(), websocket.MessageText, []byte(frame)) != nil {
				return
			}
			select {
			case <-disconnect:
			case <-t.Context().Done():
			}
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)

	a := testApp()
	a.set.HubOff = false
	a.hubResolver = market.NewLongbridgeResolver(market.LongbridgeResolverConfig{LocalURL: server.URL, LocalTokenSet: true}, nil)
	a.open("HKEX:00700", "1h")
	a.addTab(tabSettings{Charts: []chartSettings{{Symbol: "SSE:600519", Interval: "1h"}}})
	a.showTab(0)
	tt := newTester(a, true)
	click(t, tt, "工具")

	posts := make(chan func(), 32)
	var workers sync.WaitGroup
	a.post = func(apply func()) { posts <- apply }
	startBookWorker := func() {
		started := false
		a.spawn = func(run func()) {
			if a.ob.Loading && !started {
				started = true
				workers.Go(run)
			}
		}
	}
	t.Cleanup(func() {
		a.stopOrderBook()
		workers.Wait()
	})
	awaitText := func(want string) {
		t.Helper()
		timeout := time.After(5 * time.Second)
		for !tt.HasText(want) {
			select {
			case apply := <-posts:
				apply()
				tt.Frame()
			case <-timeout:
				t.Fatalf("missing %q in %v", want, tt.Texts())
			}
		}
	}

	startBookWorker()
	click(t, tt, "盘口深度")
	awaitText("299.00")
	if !tt.HasText("长桥盘口快照") || !tt.HasText("302.00") {
		t.Fatalf("missing additional levels in %v", tt.Texts())
	}
	awaitText("10.805")
	if !tt.HasText("216.10") || !tt.HasText("最近 1 笔") || !tt.HasText("HKD") || !tt.HasText("299.00") {
		t.Fatalf("depth and trade snapshots should appear together: %v", tt.Texts())
	}

	divider := func() ui.Rect {
		t.Helper()
		r, ok := tt.Find("拖动调整买卖盘与逐笔成交的高度")
		depth, depthOK := tt.Find("买卖盘")
		trades, tradesOK := tt.Find("逐笔成交")
		if !ok || !depthOK || !tradesOK || depth.Y+depth.H > r.Y || r.Y+r.H > trades.Y {
			t.Fatalf("expected depth, divider and trades in order: depth=%+v divider=%+v trades=%+v", depth, r, trades)
		}
		return r
	}
	a.openSynced("HKEX:00700", "5m")
	tt.Frame()
	before := divider()
	point := testPoint(before.X+before.W/2, before.Y+before.H/2)
	tt.Press(point, 0)
	close(publish)
	awaitText("长桥盘口推送")
	if tt.HasText("299.00") || tt.HasText("302.00") || !tt.HasText("300.00") {
		t.Fatalf("one-level push did not replace the snapshot: %v", tt.Texts())
	}
	close(publishTrades)
	awaitText("最近 3 笔")
	if !tt.HasText("108.10") || !tt.HasText("长桥逐笔成交推送") || !tt.HasText("300.00") {
		t.Fatalf("expected both feed updates during drag: %v", tt.Texts())
	}
	point.Y += 76
	tt.MoveTo(point)
	tt.Frame()
	tt.Release(point)
	tt.Frame()
	after := divider()
	if after.Y < before.Y+70 || a.current().OrderBookSplit <= defaultBookSplit {
		t.Fatalf("divider did not move with the drag: y %.1f -> %.1f, ratio %.3f", before.Y, after.Y, a.current().OrderBookSplit)
	}
	shot(t, tt, "stock-orderbook-split")

	close(disconnect)
	awaitText("长桥盘口重连中…")
	if !tt.HasText("300.00") || !tt.HasText("长桥逐笔成交推送") {
		t.Fatal("depth reconnect should retain the last book and leave trades streaming")
	}
	awaitText("310.00")
	if !tt.HasText("长桥盘口快照") || tt.HasText("300.00") {
		t.Fatalf("reconnect should replace the old book with a new snapshot: %v", tt.Texts())
	}

	switchTab := func(i int) {
		t.Helper()
		startBookWorker()
		click(t, tt, "显示标签 "+a.tabLabel(i))
		if a.set.Tab != i || a.ob.Symbol != a.activeCell().symbol {
			t.Fatalf("tab %d shows %q but order book still follows %q", i, a.activeCell().symbol, a.ob.Symbol)
		}
	}
	switchTab(1)
	if tt.HasText("10.805") || tt.HasText("310.00") {
		t.Fatal("old stock data remained visible while switching stock tabs")
	}
	awaitText("999.5")
	awaitText("暂无盘口数据")
	if !tt.HasText("长桥逐笔成交 · 延迟行情") {
		t.Fatalf("trades should display delay status: %v", tt.Texts())
	}
	if !tt.HasText("长桥盘口 · 延迟行情") || tt.HasText("310.00") {
		t.Fatalf("new symbol should show a delayed empty book: %v", tt.Texts())
	}
	if r := divider(); r.Y != after.Y {
		t.Fatalf("switching stock tabs should keep the split: %.1f -> %.1f", after.Y, r.Y)
	}
	switchTab(0)
	awaitText("10.805")
	awaitText("310.00")

	tt.Resize(1320, 420)
	tt.Frame()
	compact := divider()
	row := func(label string) ui.Rect {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing row %q in %v", label, tt.Texts())
		}
		return r
	}
	depthPrice := a.commaPrice(a.symbol, 310)
	depthRow := row(depthPrice)
	tradeRow := row("10.805")
	tt.Scroll(testPoint(compact.X+40, compact.Y-50), 0, 280)
	depthScrolled := row(depthPrice)
	tradeUnmoved := row("10.805")
	if depthScrolled.Y >= depthRow.Y || tradeUnmoved.Y != tradeRow.Y {
		t.Fatalf("upper scroll: depth y %.1f -> %.1f, trade y %.1f -> %.1f", depthRow.Y, depthScrolled.Y, tradeRow.Y, tradeUnmoved.Y)
	}
	tt.Scroll(testPoint(compact.X+40, compact.Y+52), 0, 280)
	tradeScrolled := row("10.805")
	depthUnmoved := row(depthPrice)
	if tradeScrolled.Y >= tradeRow.Y || depthUnmoved.Y != depthScrolled.Y {
		t.Fatalf("lower scroll: trade y %.1f -> %.1f, depth y %.1f -> %.1f", tradeRow.Y, tradeScrolled.Y, depthScrolled.Y, depthUnmoved.Y)
	}

	a.set.HubOff = true
	a.syncHubConfig()
	a.publishUI()
	tt.Frame()
	if !tt.HasText("请启用长桥 Hub 以查看股票盘口") || a.ob.stop != nil {
		t.Fatalf("disabled Hub should close the stock subscription: %v", tt.Texts())
	}
}
