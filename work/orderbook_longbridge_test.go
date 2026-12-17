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
	a.openSynced("HKEX:00700", "5m")
	close(publish)
	awaitText("长桥盘口推送")
	if tt.HasText("299.00") || tt.HasText("302.00") || !tt.HasText("300.00") {
		t.Fatalf("one-level push did not replace the snapshot: %v", tt.Texts())
	}
	close(disconnect)
	awaitText("长桥盘口重连中…")
	if !tt.HasText("300.00") {
		t.Fatal("disconnect should retain the last book with a reconnect status")
	}
	awaitText("310.00")
	if !tt.HasText("长桥盘口快照") || tt.HasText("300.00") {
		t.Fatalf("reconnect should replace the old book with a new snapshot: %v", tt.Texts())
	}

	startBookWorker()
	click(t, tt, "逐笔成交")
	awaitText("10.805")
	if !tt.HasText("216.10") || !tt.HasText("最近 1 笔") || !tt.HasText("HKD") || tt.HasText("310.00") {
		t.Fatalf("trade snapshot missing price, turnover or count: %v", tt.Texts())
	}
	close(publishTrades)
	awaitText("最近 3 笔")
	if !tt.HasText("108.10") || !tt.HasText("长桥逐笔成交推送") {
		t.Fatalf("trade push missing amount or stream status: %v", tt.Texts())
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
	if tt.HasText("10.805") {
		t.Fatal("old trades remained visible while switching stock tabs")
	}
	awaitText("999.5")
	if !tt.HasText("长桥逐笔成交 · 延迟行情") {
		t.Fatalf("new stock should keep the trades page and use its delay status: %v", tt.Texts())
	}
	switchTab(0)
	awaitText("10.805")
	startBookWorker()
	click(t, tt, "买卖盘")
	awaitText("310.00")

	switchTab(1)
	if tt.HasText("310.00") {
		t.Fatal("old depth remained visible while switching stock tabs")
	}
	awaitText("暂无盘口数据")
	if !tt.HasText("长桥盘口 · 延迟行情") || tt.HasText("310.00") {
		t.Fatalf("new symbol should show a delayed empty book: %v", tt.Texts())
	}

	a.set.HubOff = true
	a.syncHubConfig()
	a.publishUI()
	tt.Frame()
	if !tt.HasText("请启用长桥 Hub 以查看股票盘口") || a.ob.stop != nil {
		t.Fatalf("disabled Hub should close the stock subscription: %v", tt.Texts())
	}
}
