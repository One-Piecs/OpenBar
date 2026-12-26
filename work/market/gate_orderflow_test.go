package market

import (
	"context"
	"io"
	"math"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func TestGateOrderFlowFields(t *testing.T) {
	const symbol = "GATE:TEST_USDT.P"
	client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		var body string
		switch r.URL.Path {
		case "/api/v4/futures/usdt/contracts/TEST_USDT":
			body = `{"quanto_multiplier":"0.01"}`
		case "/api/v4/futures/usdt/tickers":
			if r.Header.Get("X-Gate-Size-Decimal") != "1" {
				t.Error("missing decimal size header")
			}
			body = `[{"cur_time":1798267200000,"total_size":"501.5","quanto_multiplier":"0.01","mark_price":"100"}]`
		case "/api/v4/futures/usdt/contract_stats":
			if got := r.URL.Query().Get("to"); got != "1798267199" {
				t.Errorf("history end = %s", got)
			}
			body = `[{"time":1798267200,"open_interest":"500"},{"time":1798266900,"open_interest":400,"open_interest_usd":"400","long_taker_size":"30","short_taker_size":10}]`
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			body = "null"
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}, Request: r}, nil
	})}
	g := Gate{HTTP: client, Perp: true}
	ctx := context.Background()
	oi, err := g.OpenInterest(ctx, symbol)
	if err != nil || math.Abs(oi.OI-5.015) > 1e-9 || oi.T != 1798267200000 {
		t.Fatalf("ticker OI: %+v, %v", oi, err)
	}
	hist, err := g.OpenInterestHist(ctx, symbol, "5m", 1798267199999, 2)
	if err != nil || len(hist) != 1 || hist[0].OI != 4 || hist[0].TakerBuyShare == nil || *hist[0].TakerBuyShare != 0.75 {
		t.Fatalf("history: %+v, %v", hist, err)
	}

	fut := `[{"id":123,"create_time_ms":1798267694.505,"contract":"TEST_USDT","size":"-2.5","price":"100"},{"id":122,"create_time_us":1798267694000000,"contract":"TEST_USDT","size":1,"price":"100"}]`
	trades, err := gateTrades([]byte(fut), true, "TEST_USDT", 0.01)
	if err != nil || len(trades) != 2 || !trades[0].Buy || trades[1] != (Trade{ID: 123, T: 1798267694505, Price: 100, Qty: 0.025}) {
		t.Fatalf("trades: %+v, %v", trades, err)
	}
	spot := `{"id":"10","create_time_ms":"1798267694505.667","currency_pair":"TEST_USDT","side":"buy","amount":"0.20","price":"100"}`
	trades, err = gateTrades([]byte(spot), false, "TEST_USDT", 1)
	if err != nil || len(trades) != 1 || trades[0] != (Trade{ID: 10, T: 1798267694505, Price: 100, Qty: 0.20, Buy: true}) {
		t.Fatalf("spot stream: %+v, %v", trades, err)
	}
	orders := `[{"contract":"TEST_USDT","order_size":"-20","fill_price":"100","time":1798267694},{"contract":"TEST_USDT","order_size":"-20","fill_price":"100","time":1798267694},{"contract":"TEST_USDT","order_size":"10","fill_price":"101","time":1798267694}]`
	liq, err := gateForceOrders([]byte(orders), symbol, 0.01)
	if err != nil || len(liq) != 3 || !liq[0].Sell || liq[0].Qty != 0.20 || liq[0].ID == liq[1].ID || liq[2].Sell {
		t.Fatalf("liquidations: %+v, %v", liq, err)
	}
}

func TestGateTradesByTime(t *testing.T) {
	const start int64 = 1798267694000
	var queries []string
	mock := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		args := r.URL.Query()
		queries = append(queries, args.Get("from")+"/"+args.Get("to"))
		var body string
		switch args.Get("from") + "/" + args.Get("to") {
		case "1798267694/1798267696":
			// Force the window to split before counting it as complete.
			body = "[" + strings.Repeat("{},", tradePage-1) + "{}]"
		case "1798267694/1798267695":
			body = `[{"id":"10","create_time_ms":"1798267694505.1","currency_pair":"TEST_USDT","side":"buy","amount":"1","price":"100"},{"id":"11","create_time_ms":"1798267695000.0","currency_pair":"TEST_USDT","side":"sell","amount":"2","price":"100"}]`
		case "1798267695/1798267696":
			body = `[{"id":"11","create_time_ms":"1798267695000.0","currency_pair":"TEST_USDT","side":"sell","amount":"2","price":"100"}]`
		default:
			t.Errorf("unexpected interval %s", r.URL.RawQuery)
			body = "[]"
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}, Request: r}, nil
	})}
	rows, err := (Gate{HTTP: mock}).TradesByTime(context.Background(), "GATE:TEST_USDT", start, start+2000)
	if err != nil || len(rows) != 2 || rows[0].ID != 10 || rows[1].ID != 11 || len(queries) != 3 {
		t.Fatalf("trade window: %+v, queries %v, %v", rows, queries, err)
	}
}

func TestGateOrderFlowLive(t *testing.T) {
	if os.Getenv("CANDLE_LIVE") == "" {
		t.Skip("CANDLE_LIVE is not set")
	}
	client := &http.Client{Timeout: 10 * time.Second}
	for _, sym := range []string{"GATE:BTC_USDT", "GATE:BTC_USDT.P"} {
		t.Run(sym, func(t *testing.T) {
			g := Gate{HTTP: client, Perp: IsPerp(sym)}
			ctx, stop := context.WithTimeout(context.Background(), 20*time.Second)
			defer stop()
			before, err := g.tradePage(ctx, sym, 0, false)
			if err != nil || len(before) < 10 {
				t.Fatalf("trade history: %d, %v", len(before), err)
			}
			id := before[len(before)/2].ID
			left, err := g.TradesBefore(ctx, sym, id)
			if err != nil || len(left) < 10 || left[len(left)-1].ID >= id {
				t.Fatalf("trades before %d: %d, %v", id, len(left), err)
			}
			right, err := g.TradesFrom(ctx, sym, id)
			if err != nil || len(right) < 10 || right[0].ID != id {
				t.Fatalf("trades from %d: %d, %v", id, len(right), err)
			}
			if g.Perp {
				oi, err := g.OpenInterest(ctx, sym)
				if err != nil || oi.OI <= 0 {
					t.Fatalf("OI: %+v, %v", oi, err)
				}
				hist, err := g.OpenInterestHist(ctx, sym, "5m", 0, 289)
				if err != nil || len(hist) < 288 {
					t.Fatalf("24h OI: %d, %v", len(hist), err)
				}
				body, err := g.derivRequest(ctx, "/liq_orders?contract=BTC_USDT&limit=10")
				if err != nil {
					t.Fatal(err)
				}
				if _, err := gateForceOrders(body, sym, 0.0001); err != nil {
					t.Fatal(err)
				}
			}
			var streamed Trade
			err = g.StreamTrades(ctx, sym, func(v Trade) { streamed = v; stop() })
			if streamed.ID == 0 || streamed.Qty <= 0 {
				t.Fatalf("trade stream: %+v, %v", streamed, err)
			}
		})
	}
}
