package market

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	lbhub "github.com/One-Piecs/longbridge-hub/v2/hub"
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
		if r.URL.Path == "/v1/kline" {
			fmt.Fprintf(w, `{"candles":[{"time":%d,"open":99,"high":100,"low":98,"close":99}]}`, time.Date(2026, 12, 3, 12, 0, 0, 0, newYork).Unix())
			return
		}
		fmt.Fprintf(w, `{"quotes":[{"symbol":"AAPL.US","time":%d,"lastDone":100,"prevClose":99,"overnightQuote":{"time":%d,"lastDone":101}}]}`, time.Date(2026, 12, 3, 16, 0, 0, 0, newYork).Unix(), time.Date(2026, 12, 3, 20, 0, 0, 0, newYork).Unix())
	}))
	defer srv.Close()
	h := Longbridge{Base: srv.URL, Token: "secret", HTTP: srv.Client(), Fallback: f}
	got, err := h.Quotes(t.Context(), []string{"US:AAPL", "US:MSFT"})
	if err != nil || len(got) != 2 || got[0].Last != 101 || got[0].Open != 99 || got[1].Symbol != "US:MSFT" || got[1].Last != 42 || f.calls.Load() != 1 {
		t.Fatalf("quotes=%+v calls=%d err=%v", got, f.calls.Load(), err)
	}
}

func TestLongbridgeUSPreviousCloseAcrossSessions(t *testing.T) {
	stamp := func(day, hour int) int64 {
		return time.Date(2026, 12, day, hour, 0, 0, 0, newYork).Unix()
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/kline":
			fmt.Fprintf(w, `{"candles":[{"time":%d,"open":42,"high":43,"low":41,"close":42.10},{"time":%d,"open":42,"high":48,"low":41,"close":47.62},{"time":%d,"open":40,"high":41,"low":37,"close":38}]}`, stamp(2, 12), stamp(3, 12), stamp(4, 12))
		case "/v1/quote":
			fmt.Fprintf(w, `{"quotes":[{"symbol":"SOXL.US","time":%d,"lastDone":47.62,"prevClose":42.10,"overnightQuote":{"time":%d,"lastDone":38.17}}]}`, stamp(3, 16), stamp(3, 20))
		case "/v1/stream":
			c, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer c.CloseNow()
			var req map[string]any
			if wsjson.Read(r.Context(), c, &req) != nil {
				return
			}
			_ = wsjson.Write(r.Context(), c, map[string]any{"type": "quote_snapshot", "data": map[string]any{"time": stamp(3, 16), "lastDone": 47.62, "prevClose": 42.10}})
			_ = wsjson.Write(r.Context(), c, map[string]any{"type": "quote", "data": map[string]any{"time": stamp(4, 10), "lastDone": 38.17, "tradeSession": "Intraday"}})
			<-r.Context().Done()
		}
	}))
	defer srv.Close()
	h := Longbridge{Base: srv.URL, HTTP: srv.Client(), Fallback: &hubFallback{}}
	if got := usQuoteDay(hubQuote{Time: stamp(4, 2), Session: "Overnight"}); got != "2026-12-04" {
		t.Fatalf("overnight quote after midnight has trading date %s", got)
	}
	quotes, err := h.Quotes(t.Context(), []string{"US:SOXL"})
	if err != nil || len(quotes) != 1 || quotes[0].Open != 47.62 || quotes[0].Last != 38.17 {
		t.Fatalf("overnight quote = %+v, err = %v", quotes, err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	var updates []Ticker
	_ = h.watchOne(ctx, "US:SOXL", func(q Ticker) {
		updates = append(updates, q)
		if len(updates) == 2 {
			cancel()
		}
	})
	if len(updates) != 2 || updates[0].Open != 42.10 || updates[1].Open != 47.62 || updates[1].Last != 38.17 {
		t.Fatalf("stream updates = %+v", updates)
	}
}

func TestLongbridgeUSUnknownPreviousClose(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/quote" {
			fmt.Fprintf(w, `{"quotes":[{"symbol":"SOXL.US","time":%d,"lastDone":38.17,"prevClose":42.10}]}`, time.Date(2026, 12, 4, 10, 0, 0, 0, newYork).Unix())
			return
		}
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	h := Longbridge{Base: srv.URL, HTTP: srv.Client(), Fallback: &hubFallback{}}
	quotes, err := h.Quotes(t.Context(), []string{"US:SOXL"})
	if err != nil || len(quotes) != 1 || quotes[0].Last != 38.17 || quotes[0].Open != 0 {
		t.Fatalf("quote with unavailable previous close = %+v, err = %v", quotes, err)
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

func TestLongbridgeLocalSOXLReference(t *testing.T) {
	if os.Getenv("OPENBAR_TEST_LOCAL_HUB") == "" {
		t.Skip("local hub test is opt-in")
	}
	h := NewLongbridge(&hubFallback{})
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	var response struct {
		Quotes []hubQuote `json:"quotes"`
	}
	if err := h.get(ctx, "/v1/quote", url.Values{"symbols": {"SOXL.US"}}, &response); err != nil || len(response.Quotes) != 1 {
		t.Fatalf("SOXL quote = %+v, err = %v", response.Quotes, err)
	}
	day := usQuoteDay(response.Quotes[0])
	bars, err := h.hubKlines(ctx, "US:SOXL", "1d", 0, 5)
	if err != nil {
		t.Fatal(err)
	}
	var want float64
	for _, b := range bars {
		if time.UnixMilli(b.T).In(newYork).Format("2006-01-02") < day {
			want = b.C
		}
	}
	got, err := h.Quotes(ctx, []string{"US:SOXL"})
	if err != nil || len(got) != 1 || want <= 0 || got[0].Open != want {
		t.Fatalf("SOXL trading date %s, previous close %v, quotes %+v, err %v", day, want, got, err)
	}
	streamCtx, stop := context.WithTimeout(ctx, 15*time.Second)
	defer stop()
	var streamed Ticker
	_ = h.watchOne(streamCtx, "US:SOXL", func(q Ticker) {
		streamed = q
		stop()
	})
	if streamed.Last <= 0 || streamed.Open != want {
		t.Fatalf("SOXL previous close %v, streamed quote %+v", want, streamed)
	}
	t.Logf("SOXL trading date %s, last %.2f, previous close %.2f, change %.2f%%", day, got[0].Last, got[0].Open, got[0].Change()*100)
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

type fakeHubUpstream struct {
	mu        sync.Mutex
	listeners lbhub.UpstreamListeners
	closed    atomic.Int32
}

func (f *fakeHubUpstream) Meta(context.Context) (lbhub.UpstreamMeta, error) {
	return lbhub.UpstreamMeta{
		Ready:      true,
		Status:     "connected",
		AuthMode:   "oauth",
		QuoteLevel: "USAA:OpenAPI|USAA|Global|NBBO;USON:OpenAPI|USON|Global|LV1;HKAA:OpenAPI|HKAA|Mainland|LV2;SHAA:OpenAPI|SHAA|Mainland|LV1",
		Packages: []lbhub.UpstreamPackageInfo{
			{
				Key:         "US_QBBO_OpenAPI",
				Name:        "纳斯达克 LV1",
				Description: "美股实时行情",
				StartAt:     "2026-12-01T00:00:00Z",
				EndAt:       "2027-06-15T12:00:00Z",
			},
		},
	}, nil
}

func (f *fakeHubUpstream) Quote(_ context.Context, symbols []string) ([]lbhub.NormalizedQuote, error) {
	out := make([]lbhub.NormalizedQuote, 0, len(symbols))
	for _, s := range symbols {
		last, prev := 205.5, 200.0
		out = append(out, lbhub.NormalizedQuote{
			Symbol:    s,
			Market:    lbhub.MarketUS,
			LastDone:  &last,
			PrevClose: &prev,
			Timestamp: "2026-12-03T15:00:00Z",
			Time:      1796282940,
		})
	}
	return out, nil
}

func (f *fakeHubUpstream) StaticInfo(context.Context, []string) ([]lbhub.NormalizedStaticInfo, error) {
	return nil, nil
}

func (f *fakeHubUpstream) Candlesticks(_ context.Context, _ string, period lbhub.PeriodKey, _ int, _ lbhub.AdjustMode, _ lbhub.SessionMode) ([]lbhub.NormalizedCandlestick, error) {
	if period == lbhub.Period1d {
		return []lbhub.NormalizedCandlestick{
			{Time: time.Date(2026, 12, 2, 12, 0, 0, 0, newYork).Unix(), Open: 200, High: 201, Low: 199, Close: 200},
		}, nil
	}
	return []lbhub.NormalizedCandlestick{
		{Time: 1796282940, Open: 200, High: 206, Low: 199, Close: 205, Volume: 1200, Session: lbhub.TradeSessionIntraday},
	}, nil
}

func (f *fakeHubUpstream) HistoryCandlesticksByDate(context.Context, string, lbhub.PeriodKey, lbhub.AdjustMode, string, string, lbhub.SessionMode) ([]lbhub.NormalizedCandlestick, error) {
	return nil, nil
}

func (f *fakeHubUpstream) HistoryCandlesticksByOffset(context.Context, string, lbhub.PeriodKey, lbhub.AdjustMode, bool, string, int, lbhub.SessionMode) ([]lbhub.NormalizedCandlestick, error) {
	return nil, nil
}

func (f *fakeHubUpstream) Depth(context.Context, string) (lbhub.NormalizedDepth, error) {
	return lbhub.NormalizedDepth{}, nil
}

func (f *fakeHubUpstream) Trades(context.Context, string, int) ([]lbhub.NormalizedTrade, error) {
	return nil, nil
}

func (f *fakeHubUpstream) Intraday(context.Context, string, lbhub.SessionMode) ([]lbhub.NormalizedIntradayLine, error) {
	return nil, nil
}

func (f *fakeHubUpstream) CalcIndexes(context.Context, []string, []lbhub.CalcIndexKey) ([]lbhub.NormalizedCalcIndex, error) {
	return nil, nil
}

func (f *fakeHubUpstream) TradingSession(context.Context) ([]lbhub.NormalizedTradingSession, error) {
	return nil, nil
}

func (f *fakeHubUpstream) TradingDays(context.Context, lbhub.MarketCode, string, string) (lbhub.NormalizedTradingDays, error) {
	return lbhub.NormalizedTradingDays{}, nil
}

func (f *fakeHubUpstream) Subscribe(context.Context, []string, []lbhub.SubscribeChannel) error {
	return nil
}

func (f *fakeHubUpstream) Unsubscribe(context.Context, []string, []lbhub.SubscribeChannel) error {
	return nil
}

func (f *fakeHubUpstream) SubscribeCandlesticks(_ context.Context, symbol string, period lbhub.PeriodKey, _ lbhub.SessionMode) ([]lbhub.NormalizedCandlestick, error) {
	return []lbhub.NormalizedCandlestick{
		{Time: 1796282940, Open: 200, High: 206, Low: 199, Close: 205, Volume: 1200, Session: lbhub.TradeSessionIntraday},
	}, nil
}

func (f *fakeHubUpstream) UnsubscribeCandlesticks(context.Context, string, lbhub.PeriodKey) error {
	return nil
}

func (f *fakeHubUpstream) SetListeners(listeners lbhub.UpstreamListeners) {
	f.mu.Lock()
	f.listeners = listeners
	f.mu.Unlock()
}

func (f *fakeHubUpstream) Close() error {
	f.closed.Add(1)
	return nil
}

func TestEmbeddedLongbridgeHubEndToEnd(t *testing.T) {
	fake := &fakeHubUpstream{}
	emb := NewEmbeddedLongbridgeHub("", "", "zh-CN")
	emb.upstreamFactory = func(lbhub.HubConfig) lbhub.UpstreamQuoteClient { return fake }
	defer emb.Close()

	resolver := NewLongbridgeResolver(LongbridgeResolverConfig{
		LocalURL:        "http://127.0.0.1:1",
		LocalTokenSet:   true,
		EmbeddedEnabled: true,
	}, emb)
	lb := NewLongbridgeWithResolver(&hubFallback{}, resolver)

	ep, err := lb.ResolveMeta(t.Context())
	if err != nil {
		t.Fatalf("ResolveMeta failed: %v", err)
	}
	if ep.Source != LongbridgeSourceEmbedded || !ep.Meta.Ready || len(ep.Meta.MarketLevels()) < 3 {
		t.Fatalf("unexpected embedded endpoint: %+v", ep)
	}
	if !emb.IsRunning() {
		t.Fatal("expected embedded hub running after ResolveMeta")
	}

	bars, err := lb.Klines(t.Context(), "US:AAPL", "1m", 0, 10)
	if err != nil || len(bars) != 1 || bars[0].C != 205 || bars[0].Session != "Intraday" {
		t.Fatalf("embedded Klines=%+v err=%v", bars, err)
	}
	ticks, err := lb.Quotes(t.Context(), []string{"US:AAPL"})
	if err != nil || len(ticks) != 1 || ticks[0].Last != 205.5 || ticks[0].Open != 200 {
		t.Fatalf("embedded Quotes=%+v err=%v", ticks, err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	gotBar := make(chan Bar, 1)
	done := make(chan error, 1)
	go func() {
		done <- lb.Stream(ctx, "US:AAPL", "1m", func(b Bar, _ bool, _ int64) {
			select {
			case gotBar <- b:
				cancel()
			default:
			}
		})
	}()
	select {
	case b := <-gotBar:
		if b.C != 205 {
			t.Fatalf("unexpected streamed bar: %+v", b)
		}
	case <-ctx.Done():
		t.Fatalf("timed out waiting for embedded stream snapshot")
	}
	<-done

	if err := emb.Close(); err != nil {
		t.Fatalf("Close error: %v", err)
	}
	if emb.IsRunning() || fake.closed.Load() == 0 {
		t.Fatalf("expected embedded hub stopped and upstream closed: running=%v closed=%d", emb.IsRunning(), fake.closed.Load())
	}
}

func TestLongbridgeThreeTierPriority(t *testing.T) {
	newMetaServer := func(expectedToken string, memberID int64) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/v1/meta" {
				http.Error(w, "not found", http.StatusNotFound)
				return
			}
			if r.Header.Get("Authorization") != "Bearer "+expectedToken {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			fmt.Fprintf(w, `{"ready":true,"status":"connected","authMode":"oauth","memberId":%d,"quoteLevel":"USAA:OpenAPI|USAA|Global|NBBO","packages":[]}`, memberID)
		}))
	}

	localSrv := newMetaServer("local-tok", 1)
	defer localSrv.Close()
	manualSrv := newMetaServer("manual-tok", 2)
	defer manualSrv.Close()

	fake := &fakeHubUpstream{}
	emb := NewEmbeddedLongbridgeHub("", "", "zh-CN")
	emb.upstreamFactory = func(lbhub.HubConfig) lbhub.UpstreamQuoteClient { return fake }
	defer emb.Close()

	resolver := NewLongbridgeResolver(LongbridgeResolverConfig{
		LocalURL:        localSrv.URL,
		LocalToken:      "local-tok",
		LocalTokenSet:   true,
		ManualURL:       manualSrv.URL,
		ManualToken:     "manual-tok",
		EmbeddedEnabled: true,
	}, emb)

	// Priority 1: Local wins over Manual and Embedded.
	ep, err := resolver.Resolve(t.Context())
	if err != nil || ep.Source != LongbridgeSourceLocal || ep.Base != localSrv.URL {
		t.Fatalf("step A: got ep=%+v err=%v", ep, err)
	}
	if emb.IsRunning() {
		t.Fatal("embedded hub should stay stopped when local is active")
	}

	// Priority 2: When Local fails, Manual wins over Embedded.
	localSrv.Close()
	resolver.ReportFailure(ep)
	ep, err = resolver.Resolve(t.Context())
	if err != nil || ep.Source != LongbridgeSourceManual || ep.Base != manualSrv.URL {
		t.Fatalf("step B: got ep=%+v err=%v", ep, err)
	}
	if emb.IsRunning() {
		t.Fatal("embedded hub should stay stopped when manual is active")
	}

	// Priority 3: When Manual also fails, Embedded starts and serves.
	manualSrv.Close()
	resolver.ReportFailure(ep)
	ep, err = resolver.Resolve(t.Context())
	if err != nil || ep.Source != LongbridgeSourceEmbedded || !emb.IsRunning() {
		t.Fatalf("step C: got ep=%+v err=%v running=%v", ep, err, emb.IsRunning())
	}

	// When Embedded is disabled and higher tiers fail, Resolve fails without starting Embedded.
	resolver.Configure(LongbridgeResolverConfig{
		LocalURL:        "http://127.0.0.1:1",
		LocalTokenSet:   true,
		ManualURL:       "http://127.0.0.1:1",
		ManualToken:     "manual-tok",
		EmbeddedEnabled: false,
	})
	if _, err := resolver.Resolve(t.Context()); err == nil {
		t.Fatal("step D: expected Resolve error when all tiers unavailable/disabled")
	}

	// Start Embedded again, then bring Local back up: Local must win and stop Embedded.
	resolver.Configure(LongbridgeResolverConfig{
		LocalURL:        "http://127.0.0.1:1",
		LocalTokenSet:   true,
		EmbeddedEnabled: true,
	})
	ep, err = resolver.Resolve(t.Context())
	if err != nil || ep.Source != LongbridgeSourceEmbedded || !emb.IsRunning() {
		t.Fatalf("step E1: got ep=%+v err=%v running=%v", ep, err, emb.IsRunning())
	}
	localSrv2 := newMetaServer("local-tok", 10)
	defer localSrv2.Close()
	resolver.Configure(LongbridgeResolverConfig{
		LocalURL:        localSrv2.URL,
		LocalToken:      "local-tok",
		LocalTokenSet:   true,
		EmbeddedEnabled: true,
	})
	ep, err = resolver.Resolve(t.Context())
	if err != nil || ep.Source != LongbridgeSourceLocal || ep.Base != localSrv2.URL {
		t.Fatalf("step E2: got ep=%+v err=%v", ep, err)
	}
	if emb.IsRunning() {
		t.Fatal("expected embedded hub stopped once higher-priority local service succeeded")
	}
}

func TestLongbridgeSnapshotInvalidatesPreviousClose(t *testing.T) {
	for _, id := range []string{"HKEX:00700", "SSE:600519", "US:SOXL"} {
		t.Run(id, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v1/kline" {
					fmt.Fprint(w, `{"candles":[{"time":1796299200,"open":90,"high":100,"low":90,"close":99}]}`)
					return
				}
				c, err := websocket.Accept(w, r, nil)
				if err != nil {
					return
				}
				defer c.CloseNow()
				var req map[string]any
				if wsjson.Read(r.Context(), c, &req) != nil {
					return
				}
				for _, msg := range []string{`{"type":"quote_snapshot","data":{"time":1796389200,"lastDone":100,"prevClose":99}}`, `{"type":"quote_snapshot","data":{"time":1796389201,"lastDone":101,"prevClose":null}}`, `{"type":"quote","data":{"time":1796389202,"lastDone":102}}`} {
					if c.Write(r.Context(), websocket.MessageText, []byte(msg)) != nil {
						return
					}
				}
				<-r.Context().Done()
			}))
			defer srv.Close()
			h := Longbridge{Base: srv.URL, HTTP: srv.Client(), Fallback: &hubFallback{}}
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			var updates []Ticker
			_ = h.watchOne(ctx, id, func(q Ticker) {
				updates = append(updates, q)
				if len(updates) == 3 {
					cancel()
				}
			})
			if len(updates) != 3 {
				t.Fatalf("updates = %+v", updates)
			}
			if id == "US:SOXL" {
				if updates[0].Open != 99 || updates[1].Open != 99 || updates[2].Open != 99 {
					t.Fatalf("US daily reference = %+v", updates)
				}
			} else if updates[0].Open != 99 || updates[1].Open != 0 || updates[2].Open != 0 {
				t.Fatalf("invalidated reference = %+v", updates)
			}
		})
	}
}

func TestLongbridgeUSSessionMode(t *testing.T) {
	var mu sync.Mutex
	var klineSessions []string
	var wsSessions []any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/kline", "/v1/kline/history":
			mu.Lock()
			klineSessions = append(klineSessions, r.URL.Path+" session="+r.URL.Query().Get("session"))
			mu.Unlock()
			fmt.Fprint(w, `{"candles":[{"time":1796299200,"open":100,"high":101,"low":99,"close":100.5,"volume":10,"session":"Intraday"}]}`)
		case "/v1/stream":
			c, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer c.CloseNow()
			var req map[string]any
			if wsjson.Read(r.Context(), c, &req) != nil {
				return
			}
			mu.Lock()
			wsSessions = append(wsSessions, req["session"])
			mu.Unlock()
			_ = wsjson.Write(r.Context(), c, map[string]any{
				"type": "candlesticks_snapshot",
				"candlesticks": []map[string]any{
					{"time": 1796299200, "open": 100, "high": 101, "low": 99, "close": 100.5, "volume": 10},
				},
			})
			<-r.Context().Done()
		}
	}))
	defer srv.Close()

	for _, mode := range []string{"intraday", "all"} {
		h := Longbridge{Base: srv.URL, HTTP: srv.Client(), Fallback: &hubFallback{}, Session: mode}
		if _, err := h.Klines(t.Context(), "US:AAPL", "15m", 0, 10); err != nil {
			t.Fatalf("%s latest klines: %v", mode, err)
		}
		if _, err := h.Klines(t.Context(), "US:AAPL", "15m", 1796300000000, 10); err != nil {
			t.Fatalf("%s history klines: %v", mode, err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		_ = h.hubStream(ctx, "US:AAPL", "15m", func(Bar, bool, int64) { cancel() })
		cancel()
	}

	h := Longbridge{Base: srv.URL, HTTP: srv.Client(), Fallback: &hubFallback{}, Session: "intraday"}
	if _, err := h.Klines(t.Context(), "US:AAPL", "1d", 0, 10); err != nil {
		t.Fatalf("daily klines: %v", err)
	}
	if _, err := h.Klines(t.Context(), "HKEX:00700", "15m", 0, 10); err != nil {
		t.Fatalf("hk intraday klines: %v", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	_ = h.hubStream(ctx, "HKEX:00700", "15m", func(Bar, bool, int64) { cancel() })
	cancel()

	wantKlines := []string{
		"/v1/kline session=intraday",
		"/v1/kline/history session=intraday",
		"/v1/kline session=all",
		"/v1/kline/history session=all",
		"/v1/kline session=",
		"/v1/kline session=",
	}
	mu.Lock()
	defer mu.Unlock()
	if len(klineSessions) != len(wantKlines) {
		t.Fatalf("kline requests = %v, want %v", klineSessions, wantKlines)
	}
	for i, want := range wantKlines {
		if klineSessions[i] != want {
			t.Fatalf("kline request %d = %q, want %q", i, klineSessions[i], want)
		}
	}
	if len(wsSessions) != 3 || wsSessions[0] != "intraday" || wsSessions[1] != "all" || wsSessions[2] != nil {
		t.Fatalf("ws session params = %v, want [intraday all <nil>]", wsSessions)
	}
}

type extTestFallback struct {
	hubFallback
	ext    ExtQuote
	extOK  bool
	extErr error
	called atomic.Int32
}

func (f *extTestFallback) Extended(context.Context, string) (ExtQuote, bool, error) {
	f.called.Add(1)
	return f.ext, f.extOK, f.extErr
}

func TestLongbridgeExtendedQuote(t *testing.T) {
	var body string
	var status int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if status != 0 && status != http.StatusOK {
			http.Error(w, "fail", status)
			return
		}
		fmt.Fprint(w, body)
	}))
	defer srv.Close()

	fb := &extTestFallback{ext: ExtQuote{Session: SessionPost, Price: 199, Base: 195, At: 5000}, extOK: true}
	h := Longbridge{Base: srv.URL, HTTP: srv.Client(), Fallback: fb}

	// 1. Non-US symbol returns ok=false without querying hub or fallback.
	if q, ok, err := h.Extended(t.Context(), "HKEX:00700"); err != nil || ok || q != (ExtQuote{}) {
		t.Fatalf("non-US extended = %+v ok=%v err=%v", q, ok, err)
	}

	// 2. Regular session newer or equal to all extended quotes -> ok=false.
	status = http.StatusOK
	body = `{"quotes":[{"symbol":"AAPL.US","time":1000,"lastDone":200,"prevClose":198,"preMarketQuote":{"time":900,"lastDone":199},"postMarketQuote":{"time":1000,"lastDone":201}}]}`
	if q, ok, err := h.Extended(t.Context(), "US:AAPL"); err != nil || ok || q != (ExtQuote{}) {
		t.Fatalf("regular session should yield ok=false, got %+v ok=%v err=%v", q, ok, err)
	}

	// 3. Selects pre, post, or overnight by newest timestamp > q.Time with Base = *q.Last.
	for _, tc := range []struct {
		name    string
		json    string
		session Session
		price   float64
		at      int64
	}{
		{
			name:    "pre",
			json:    `{"quotes":[{"symbol":"AAPL.US","time":1000,"lastDone":200,"prevClose":195,"preMarketQuote":{"time":1100,"lastDone":203.5}}]}`,
			session: SessionPre, price: 203.5, at: 1100_000,
		},
		{
			name:    "post",
			json:    `{"quotes":[{"symbol":"AAPL.US","time":1000,"lastDone":200,"prevClose":195,"preMarketQuote":{"time":900,"lastDone":199},"postMarketQuote":{"time":1200,"lastDone":204.25}}]}`,
			session: SessionPost, price: 204.25, at: 1200_000,
		},
		{
			name:    "overnight",
			json:    `{"quotes":[{"symbol":"AAPL.US","time":1000,"lastDone":200,"prevClose":195,"postMarketQuote":{"time":1200,"lastDone":204.25},"overnightQuote":{"time":1300,"lastDone":205.5}}]}`,
			session: SessionOvernight, price: 205.5, at: 1300_000,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body = tc.json
			q, ok, err := h.Extended(t.Context(), "US:AAPL")
			if err != nil || !ok || q.Session != tc.session || q.Price != tc.price || q.Base != 200 || q.At != tc.at {
				t.Fatalf("got %+v ok=%v err=%v", q, ok, err)
			}
		})
	}

	// 4. Falls back to Yahoo Extended on hub error.
	status = http.StatusBadGateway
	q, ok, err := h.Extended(t.Context(), "US:AAPL")
	if err != nil || !ok || q != fb.ext || fb.called.Load() != 1 {
		t.Fatalf("fallback got %+v ok=%v err=%v calls=%d", q, ok, err, fb.called.Load())
	}
}

func TestLongbridgeNews(t *testing.T) {
	t.Setenv("OPENBAR_LONGBRIDGE_HUB_URL", "http://127.0.0.1:1")
	t.Setenv("OPENBAR_LONGBRIDGE_HUB_TOKEN", "none")

	var localStatus atomic.Int32
	localStatus.Store(http.StatusOK)
	var seenSymbol, seenLang, seenRefresh string
	var manualHits atomic.Int32

	localSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/meta":
			if r.Header.Get("Authorization") != "Bearer local-tok" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			fmt.Fprint(w, `{"ready":true,"status":"connected","authMode":"oauth","packages":[]}`)
		case "/v1/news":
			if r.Header.Get("Authorization") != "Bearer local-tok" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			if st := int(localStatus.Load()); st != http.StatusOK {
				http.Error(w, "status", st)
				return
			}
			seenSymbol = r.URL.Query().Get("symbol")
			seenLang = r.URL.Query().Get("lang")
			seenRefresh = r.URL.Query().Get("refresh")
			fmt.Fprint(w, `{"items":[{"id":"101","title":"Headline","description":"Desc","url":"https://longbridge.cn/news/101","publishedAt":1796499905,"commentsCount":2,"likesCount":5,"sharesCount":1}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer localSrv.Close()

	manualSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		manualHits.Add(1)
		if r.URL.Path == "/v1/meta" {
			fmt.Fprint(w, `{"ready":true,"status":"connected"}`)
			return
		}
		http.NotFound(w, r)
	}))
	defer manualSrv.Close()

	resolver := NewLongbridgeResolver(LongbridgeResolverConfig{
		LocalURL:      localSrv.URL,
		LocalToken:    "local-tok",
		LocalTokenSet: true,
		ManualURL:     manualSrv.URL,
		ManualToken:   "manual-tok",
	}, nil)
	h := NewLongbridgeWithResolver(nil, resolver)

	// Non-hub symbol skips HTTP completely.
	items, err := h.News(t.Context(), "BTCUSDT", "zh-CN", false)
	if err != nil || items != nil || seenSymbol != "" {
		t.Fatalf("non-hub news = (%+v, %v), symbol=%q", items, err, seenSymbol)
	}

	// 200 decodes fields and forwards symbol, lang, refresh.
	items, err = h.News(t.Context(), "US:GOOGL", "zh-CN", true)
	if err != nil || len(items) != 1 {
		t.Fatalf("News = (%+v, %v)", items, err)
	}
	if seenSymbol != "GOOGL.US" || seenLang != "zh-CN" || seenRefresh != "1" {
		t.Fatalf("query = symbol:%q lang:%q refresh:%q", seenSymbol, seenLang, seenRefresh)
	}
	if items[0].ID != "101" || items[0].Title != "Headline" || items[0].PublishedAt != 1796499905 || items[0].LikesCount != 5 {
		t.Fatalf("decoded item = %+v", items[0])
	}

	// 404 and 501 return ErrNewsUnsupported without evicting healthy primary tier to manual.
	for _, code := range []int{http.StatusNotFound, http.StatusNotImplemented} {
		localStatus.Store(int32(code))
		_, err = h.News(t.Context(), "HKEX:00700", "en", false)
		if !errors.Is(err, ErrNewsUnsupported) {
			t.Fatalf("status %d err = %v, want ErrNewsUnsupported", code, err)
		}
		if manualHits.Load() != 0 {
			t.Fatalf("status %d triggered failover to manual tier (%d hits)", code, manualHits.Load())
		}
	}
}
