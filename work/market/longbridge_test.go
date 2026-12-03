package market

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

type hubFallback struct{ calls atomic.Int32 }

func (f *hubFallback) Klines(context.Context, string, string, int64, int) ([]Bar, error) {
	f.calls.Add(1)
	return []Bar{{T: 1, C: 42}}, nil
}
func (f *hubFallback) Stream(ctx context.Context, _ string, _ string, _ func(Bar, bool, int64)) error {
	<-ctx.Done()
	return ctx.Err()
}
func (f *hubFallback) Symbols(context.Context, ...string) ([]Symbol, error) { return nil, nil }
func (f *hubFallback) Watch(ctx context.Context, _ []string, _ func(Ticker)) error {
	<-ctx.Done()
	return ctx.Err()
}
func (f *hubFallback) Quotes(_ context.Context, ids []string) ([]Ticker, error) {
	f.calls.Add(1)
	var out []Ticker
	for _, id := range ids {
		out = append(out, Ticker{Symbol: id, Last: 42, Open: 40})
	}
	return out, nil
}

func TestLongbridgeSymbolsAndQuotes(t *testing.T) {
	for id, want := range map[string]string{"US:BRK-B": "BRK.B.US", "HKEX:00700": "700.HK", "HKEX:HSI": "HSI.HK", "SSE:000001": "000001.SH", "SZSE:000001": "000001.SZ"} {
		if got, ok := hubSymbol(id); !ok || got != want {
			t.Errorf("%s -> %s %v", id, got, ok)
		}
	}
	f := &hubFallback{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret" {
			t.Error("missing authentication")
		}
		fmt.Fprint(w, `{"quotes":[{"symbol":"AAPL.US","time":100,"lastDone":100,"prevClose":99,"overnightQuote":{"time":110,"lastDone":101}}]}`)
	}))
	defer srv.Close()
	h := Longbridge{Base: srv.URL, Token: "secret", HTTP: srv.Client(), Fallback: f}
	got, err := h.Quotes(t.Context(), []string{"US:AAPL", "US:MSFT"})
	if err != nil || len(got) != 2 || got[0].Last != 101 || got[0].Open != 99 || got[1].Symbol != "US:MSFT" || got[1].Last != 42 || f.calls.Load() != 1 {
		t.Fatalf("quotes=%+v calls=%d err=%v", got, f.calls.Load(), err)
	}
}

func TestLongbridgeCandlesAndFallback(t *testing.T) {
	f := &hubFallback{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("symbol") != "600519.SH" || r.URL.Query().Get("adjust") != "forward" {
			t.Errorf("unexpected query %s", r.URL.RawQuery)
		}
		fmt.Fprint(w, `{"candles":[{"time":1796227200,"open":10,"high":12,"low":9,"close":11,"volume":3}]}`)
	}))
	defer srv.Close()
	h := Longbridge{Base: srv.URL, HTTP: srv.Client(), Fallback: f}
	bars, err := h.Klines(t.Context(), "SSE:600519", "1d", 0, 1)
	want := time.Date(2026, 12, 3, 9, 30, 0, 0, shanghai).UnixMilli()
	if err != nil || len(bars) != 1 || bars[0].T != want || bars[0].V != 300 || f.calls.Load() != 0 {
		t.Fatalf("bars=%+v err=%v", bars, err)
	}
	srv.Close()
	bars, err = h.Klines(t.Context(), "SSE:600519", "1d", 0, 1)
	if err != nil || len(bars) != 1 || bars[0].C != 42 || f.calls.Load() != 1 {
		t.Fatalf("fallback=%+v err=%v", bars, err)
	}
}

func TestLongbridgeCandlestickStream(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		var request map[string]any
		if err = wsjson.Read(r.Context(), c, &request); err != nil {
			return
		}
		if request["symbol"] != "700.HK" {
			t.Errorf("request=%v", request)
		}
		_ = wsjson.Write(r.Context(), c, map[string]any{"type": "ack"})
		_ = wsjson.Write(r.Context(), c, map[string]any{"type": "candlestick", "candlestick": map[string]any{"time": 1796282940, "open": 10, "high": 12, "low": 9, "close": 11, "volume": 5}})
	}))
	defer srv.Close()
	h := Longbridge{Base: srv.URL, HTTP: srv.Client(), Fallback: &hubFallback{}}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second*3)
	defer cancel()
	var got Bar
	_ = h.hubStream(ctx, "HKEX:00700", "1m", func(b Bar, _ bool, _ int64) { got = b; cancel() })
	if got.C != 11 || got.V != 5 || got.T != 1796282940000 {
		t.Fatalf("bar=%+v", got)
	}
}

func TestLongbridgeHistoryBoundary(t *testing.T) {
	end := time.Date(2026, 12, 2, 9, 29, 59, 999000000, newYork).UnixMilli()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/history") || r.URL.Query().Get("forward") != "false" {
			t.Errorf("query %s", r.URL.String())
		}
		fmt.Fprint(w, `{"candles":[{"time":1796101200,"open":10,"high":12,"low":9,"close":11,"volume":3},{"time":1796187600,"open":11,"high":12,"low":9,"close":11,"volume":4}]}`)
	}))
	defer srv.Close()
	h := Longbridge{Base: srv.URL, HTTP: srv.Client(), Fallback: &hubFallback{}}
	bars, err := h.Klines(t.Context(), "US:AAPL", "1d", end, 5)
	if err != nil || len(bars) != 1 || bars[0].T > end {
		t.Fatalf("bars=%+v err=%v", bars, err)
	}
}

func TestLongbridgeLocal(t *testing.T) {
	if os.Getenv("OPENBAR_TEST_LOCAL_HUB") == "" {
		t.Skip("local hub test is opt-in")
	}
	f := &hubFallback{}
	h := NewLongbridge(f)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	for _, id := range []string{"US:AAPL", "SSE:600519", "HKEX:00700", "HKEX:HSI"} {
		t.Run(id, func(t *testing.T) {
			quotes, err := h.Quotes(ctx, []string{id})
			if err != nil || len(quotes) != 1 || f.calls.Load() != 0 {
				t.Fatalf("hub quote unavailable: %v", err)
			}
			bars, err := h.hubKlines(ctx, id, "1m", 0, 5)
			if err != nil || len(bars) == 0 {
				t.Fatalf("hub candles unavailable: %v", err)
			}
		})
	}
	streamCtx, stop := context.WithTimeout(ctx, 15*time.Second)
	defer stop()
	var received atomic.Bool
	streamErr := h.hubStream(streamCtx, "HKEX:00700", "1m", func(b Bar, _ bool, _ int64) {
		if b.C > 0 {
			received.Store(true)
			stop()
		}
	})
	if !received.Load() {
		t.Fatalf("no hub candlestick snapshot or update: %v", streamErr)
	}
	quoteCtx, stopQuote := context.WithTimeout(ctx, 15*time.Second)
	defer stopQuote()
	var quoteReceived atomic.Bool
	_ = h.watchOne(quoteCtx, "HKEX:00700", func(q Ticker) {
		if q.Last > 0 && q.Open > 0 {
			quoteReceived.Store(true)
			stopQuote()
		}
	})
	if !quoteReceived.Load() {
		t.Fatal("no hub quote snapshot or update")
	}
}

type retryFallback struct{ hubFallback }

func (f *retryFallback) Stream(context.Context, string, string, func(Bar, bool, int64)) error {
	f.calls.Add(1)
	return fmt.Errorf("fallback unavailable")
}

func TestLongbridgeStreamRecoversAfterFallback(t *testing.T) {
	var connections atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if connections.Add(1) == 1 {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		var request map[string]any
		if wsjson.Read(r.Context(), c, &request) != nil {
			return
		}
		_ = wsjson.Write(r.Context(), c, map[string]any{"type": "candlestick", "candlestick": map[string]any{"time": 1796282940, "open": 10, "high": 12, "low": 9, "close": 11, "volume": 5}})
	}))
	defer srv.Close()
	fallback := &retryFallback{}
	h := Longbridge{Base: srv.URL, HTTP: srv.Client(), Fallback: fallback}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var got Bar
	_ = h.Stream(ctx, "HKEX:00700", "1m", func(b Bar, _ bool, _ int64) { got = b; cancel() })
	if got.C != 11 || fallback.calls.Load() != 1 || connections.Load() < 2 {
		t.Fatalf("bar=%+v fallback=%d connections=%d", got, fallback.calls.Load(), connections.Load())
	}
}

func TestLongbridgeCustomIntraday(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("period") != "1m" {
			t.Errorf("period=%s", r.URL.Query().Get("period"))
		}
		start := time.Date(2026, 12, 3, 9, 30, 0, 0, shanghai).Unix()
		var candles []string
		for i := range 14 {
			candles = append(candles, fmt.Sprintf(`{"time":%d,"open":10,"high":12,"low":9,"close":11,"volume":1}`, start+int64(i)*60))
		}
		fmt.Fprintf(w, `{"candles":[%s]}`, strings.Join(candles, ","))
	}))
	defer srv.Close()
	fallback := &hubFallback{}
	h := Longbridge{Base: srv.URL, HTTP: srv.Client(), Fallback: fallback}
	bars, err := h.Klines(t.Context(), "SSE:600519", "7m", 0, 2)
	if err != nil || len(bars) != 2 || bars[0].V != 700 || bars[1].T-bars[0].T != 7*60_000 || fallback.calls.Load() != 0 {
		t.Fatalf("bars=%+v fallback=%d err=%v", bars, fallback.calls.Load(), err)
	}
}

func TestLongbridgeCandleSessions(t *testing.T) {
	for _, session := range []string{"Pre", "Intraday", "Post", "Overnight"} {
		c := hubCandle{Time: 1796282940, Open: 10, High: 12, Low: 9, Close: 11, Volume: 5, Session: session}
		in, _ := InstrumentOf("US:AAPL")
		if got := c.bar(in, "1m").Session; got != session {
			t.Errorf("session %s became %s", session, got)
		}
	}
	same := joinBar(Bar{Session: "Pre"}, Bar{Session: "Pre"})
	mixed := joinBar(Bar{Session: "Pre"}, Bar{Session: "Intraday"})
	if same.Session != "Pre" || mixed.Session != "" {
		t.Fatalf("grouped session same=%q mixed=%q", same.Session, mixed.Session)
	}
}

func TestLongbridgeConfigPrecedenceAndCheck(t *testing.T) {
	t.Setenv("OPENBAR_LONGBRIDGE_HUB_URL", "http://127.0.0.1:9999")
	t.Setenv("OPENBAR_LONGBRIDGE_HUB_TOKEN", "env-token")

	manual := NewLongbridgeWithConfig(nil, " 127.0.0.1:44130/ ", " manual-token ")
	if manual.Base != "http://127.0.0.1:44130" || manual.Token != "manual-token" {
		t.Fatalf("manual config=%+v", manual)
	}
	fallback := NewLongbridgeWithConfig(nil, "", "")
	if fallback.Base != "http://127.0.0.1:9999" || fallback.Token != "env-token" {
		t.Fatalf("env fallback config=%+v", fallback)
	}

	var ready atomic.Bool
	ready.Store(true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/meta" || r.URL.RawQuery != "" {
			http.Error(w, "bad path", http.StatusNotFound)
			return
		}
		if r.Header.Get("Authorization") != "Bearer manual-token" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if !ready.Load() {
			fmt.Fprint(w, `{"ready":false,"status":"auth_required","reason":"oauth required","packages":[]}`)
			return
		}
		fmt.Fprint(w, `{"ready":true,"status":"connected","authMode":"oauth","quoteLevel":"USZC:OpenAPI|USZC|Global|LV0;USAA:OpenAPI|USAA|Global|NBBO;USON:OpenAPI|USON|Global|LV1;HKAA:OpenAPI|HKAA|Mainland|LV2;SHAA:OpenAPI|SHAA|Mainland|LV1;SGBK:OpenAPI|SGBK|Global|Delay","packages":[{"key":"US_QBBO_OpenAPI","name":"LV1 实时行情","description":"纳斯达克实时行情","startAt":"2026-12-01T00:00:00Z","endAt":"2027-06-15T12:00:00Z"},{"key":"HK_L2_Mainland_all_platforms","name":"LV2 高级行情","description":"港股十档行情","startAt":"2026-12-01T00:00:00Z","endAt":"2027-06-15T12:00:00Z"},{"key":"CN_L1_ChinaMainland_EL","name":"LV1 实时行情","description":"A 股五档行情","startAt":"2026-12-01T00:00:00Z","endAt":"2027-06-15T12:00:00Z"}]}`)
	}))
	defer srv.Close()

	cfg := NewLongbridgeWithConfig(nil, srv.URL, "manual-token")
	if err := cfg.Check(t.Context()); err != nil {
		t.Fatalf("expected Check success, got %v", err)
	}
	meta, err := cfg.Meta(t.Context())
	if err != nil || !meta.Ready || len(meta.Packages) != 3 {
		t.Fatalf("meta=%+v err=%v", meta, err)
	}
	levels := meta.MarketLevels()
	want := []LongbridgeMarketSupport{
		{Market: "US", Level: "NBBO", Realtime: true, Supported: true},
		{Market: "US_OVERNIGHT", Level: "LV1", Realtime: true, Supported: true},
		{Market: "HK", Level: "LV2", Realtime: true, Supported: true},
		{Market: "CN", Level: "LV1", Realtime: true, Supported: true},
		{Market: "SG", Level: "Delay", Realtime: false, Supported: true},
	}
	if len(levels) != len(want) {
		t.Fatalf("levels=%+v, want %+v", levels, want)
	}
	for i := range want {
		if levels[i] != want[i] {
			t.Fatalf("level[%d]=%+v, want %+v", i, levels[i], want[i])
		}
	}
	if LongbridgePackageMarket("US_QBBO_OpenAPI") != "US" ||
		LongbridgePackageMarket("HK_L2_Mainland_all_platforms") != "HK" ||
		LongbridgePackageMarket("CN_L1_ChinaMainland_EL") != "CN" ||
		LongbridgePackageMarket("OTHER") != "" {
		t.Fatal("unexpected package market mapping")
	}

	if err := NewLongbridgeWithConfig(nil, srv.URL, "wrong").Check(t.Context()); err == nil {
		t.Fatal("expected Check failure on unauthorized token")
	}
	ready.Store(false)
	if err := cfg.Check(t.Context()); err == nil || !strings.Contains(err.Error(), "oauth required") {
		t.Fatalf("expected not-ready Check error, got %v", err)
	}
}
