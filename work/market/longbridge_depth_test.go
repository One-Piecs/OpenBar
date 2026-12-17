package market

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func TestLongbridgeDepthMarkets(t *testing.T) {
	for id, symbol := range map[string]string{
		"US:BRK-B": "BRK.B.US", "HKEX:00700": "700.HK",
		"SSE:600519": "600519.SH", "SZSE:000001": "000001.SZ",
	} {
		if got, ok := longbridgeDepthSymbol(id); !ok || got != symbol {
			t.Errorf("%s -> %q, supported=%v", id, got, ok)
		}
	}
	for _, id := range []string{"BTCUSDT", "HKEX:HSI", "SSE:000001", "US:.IXIC", "US:^DJI", "CME:NQ"} {
		if SupportsLongbridgeDepth(id) {
			t.Errorf("%s should not use Longbridge depth", id)
		}
	}
}

func TestLongbridgeDepthSnapshotPushAndGap(t *testing.T) {
	const symbol = "700.HK"
	const seed = `{"symbol":"700.HK","market":"HK","timestamp":"2026-12-18T02:00:00.100Z",
		"bids":[{"position":2,"price":299,"volume":7},{"position":1,"price":300,"volume":5},{"position":3,"price":null,"volume":40}],
		"asks":[{"position":1,"price":301,"volume":2},{"position":2,"price":302,"volume":0}]}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fixture" {
			t.Error("missing Hub authorization")
		}
		switch r.URL.Path {
		case "/v1/meta":
			fmt.Fprint(w, `{"ready":true,"quoteLevel":"HK:Delay"}`)
		case "/v1/depth":
			if r.URL.Query().Get("symbol") != symbol {
				t.Errorf("unexpected snapshot query: %s", r.URL.RawQuery)
			}
			fmt.Fprint(w, seed)
		case "/v1/stream":
			socket, err := websocket.Accept(w, r, nil)
			if err != nil {
				t.Error(err)
				return
			}
			defer socket.CloseNow()
			var request struct {
				Action   string
				Symbols  []string
				Channels []string
			}
			if err := wsjson.Read(r.Context(), socket, &request); err != nil {
				t.Error(err)
				return
			}
			if request.Action != "subscribe" || !slices.Equal(request.Symbols, []string{symbol}) || !slices.Equal(request.Channels, []string{"depth"}) {
				t.Errorf("unexpected subscription: %+v", request)
			}
			for _, frame := range []string{
				`{"type":"depth","symbol":"700.HK","data":{"symbol":"700.HK","timestamp":"2026-12-18T02:00:00.090Z","bids":[],"asks":[]}}`,
				`{"type":"depth","symbol":"9988.HK","data":{"symbol":"9988.HK","timestamp":"2026-12-18T02:00:00.110Z","bids":[],"asks":[]}}`,
				`{"type":"depth","symbol":"700.HK","data":{"symbol":"700.HK","timestamp":"2026-12-18T02:00:00.120Z","bids":[{"position":1,"price":300.2,"volume":8}],"asks":[]}}`,
				`{"type":"gap","code":"TRANSPORT_EPOCH_CHANGED"}`,
			} {
				if err := socket.Write(r.Context(), websocket.MessageText, []byte(frame)); err != nil {
					t.Error(err)
					return
				}
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	feed := NewLongbridgeWithResolver(nil, NewLongbridgeResolver(LongbridgeResolverConfig{
		LocalURL: server.URL, LocalToken: "fixture", LocalTokenSet: true,
	}, nil))
	feed.HTTP = server.Client()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	var updates []LongbridgeDepthUpdate
	err := feed.WatchDepth(ctx, "HKEX:00700", func(update LongbridgeDepthUpdate) { updates = append(updates, update) })
	if !errors.Is(err, errHubResync) {
		t.Fatalf("gap should require a fresh snapshot, got %v", err)
	}
	if len(updates) != 2 {
		debug, _ := json.Marshal(updates)
		t.Fatalf("expected snapshot and one push, got %s", debug)
	}
	snapshot, push := updates[0], updates[1]
	if snapshot.Pushed || !snapshot.Delayed || snapshot.Book.Symbol != "HKEX:00700" ||
		!slices.Equal(snapshot.Book.Bids, []DepthLevel{{Price: 300, Qty: 5, Total: 5}, {Price: 299, Qty: 7, Total: 12}}) ||
		!slices.Equal(snapshot.Book.Asks, []DepthLevel{{Price: 301, Qty: 2, Total: 2}}) {
		t.Fatalf("bad snapshot: %+v", snapshot)
	}
	if !push.Pushed || !push.Delayed || len(push.Book.Asks) != 0 ||
		!slices.Equal(push.Book.Bids, []DepthLevel{{Price: 300.2, Qty: 8, Total: 8}}) ||
		push.Book.UpdatedAt <= snapshot.Book.UpdatedAt {
		t.Fatalf("push should replace the book: %+v", push)
	}
}
