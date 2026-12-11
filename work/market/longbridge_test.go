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

func TestLongbridgeFiltersUS235MaintenanceFlatBars(t *testing.T) {
	et := func(y int, m time.Month, d, h, min int) int64 {
		return time.Date(y, m, d, h, min, 0, 0, newYork).Unix()
	}

	// 1. Sun 2026-12-06 20:00-20:59 ET flat V=0 bars are dropped across kline/history/stream; 21:00+ kept; Blue Ocean V>0 kept; pre-cutover kept.
	sun2000 := et(2026, 12, 6, 20, 0)
	sun2030 := et(2026, 12, 6, 20, 30)
	sun2100 := et(2026, 12, 6, 21, 0)
	thu2000 := et(2026, 12, 3, 20, 0)
	fri1945 := et(2026, 12, 4, 19, 45)
	fri2015 := et(2026, 12, 4, 20, 15)

	var srvMode atomic.Int32
	var historyCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/kline":
			sym := r.URL.Query().Get("symbol")
			period := r.URL.Query().Get("period")
			switch srvMode.Load() {
			case 0: // SOXL 1m/5m/15m/1h mixed pre+pause+open
				fmt.Fprintf(w, `{"candles":[
					{"time":%d,"open":48.46,"high":48.46,"low":48.46,"close":48.46,"volume":0,"session":"Overnight"},
					{"time":%d,"open":36.20,"high":36.30,"low":36.10,"close":36.11,"volume":548313,"session":"Post"},
					{"time":%d,"open":36.11,"high":36.11,"low":36.11,"close":36.11,"volume":0,"session":"Overnight"},
					{"time":%d,"open":36.11,"high":36.11,"low":36.11,"close":36.11,"volume":0,"session":"Overnight"},
					{"time":%d,"open":36.11,"high":36.11,"low":36.11,"close":36.11,"volume":0,"session":"Overnight"},
					{"time":%d,"open":36.18,"high":38.81,"low":35.61,"close":38.11,"volume":2973113,"session":"Overnight"}
				]}`, thu2000, fri1945, fri2015, sun2000, sun2030, sun2100)
			case 1: // Tail poll during 20:00-20:59 ET where every newest bar is flat V=0
				fmt.Fprintf(w, `{"candles":[
					{"time":%d,"open":36.11,"high":36.11,"low":36.11,"close":36.11,"volume":0,"session":"Overnight"},
					{"time":%d,"open":36.11,"high":36.11,"low":36.11,"close":36.11,"volume":0,"session":"Overnight"}
				]}`, sun2000, sun2030)
			case 2: // NVDA active Blue Ocean ATS V>0 at Sun 20:00 ET and SOXL 4h at Sun 20:00 ET
				if period == "4h" && sym == "SOXL.US" {
					fmt.Fprintf(w, `{"candles":[{"time":%d,"open":36.18,"high":38.81,"low":35.61,"close":37.99,"volume":3720823,"session":"Overnight"}]}`, sun2000)
					return
				}
				fmt.Fprintf(w, `{"candles":[
					{"time":%d,"open":138.0,"high":138.68,"low":135.51,"close":137.21,"volume":38685,"session":"Overnight"},
					{"time":%d,"open":137.5,"high":138.0,"low":137.4,"close":137.9,"volume":8950,"session":"Overnight"}
				]}`, sun2000, sun2100)
			case 3: // Full-page filtered backfill
				var parts []string
				// 10 flat maintenance bars inside requested limit=10
				for i := range 10 {
					parts = append(parts, fmt.Sprintf(`{"time":%d,"open":36.11,"high":36.11,"low":36.11,"close":36.11,"volume":0,"session":"Overnight"}`, sun2000+int64(i)*60))
				}
				fmt.Fprintf(w, `{"candles":[%s]}`, strings.Join(parts, ","))
			}
		case "/v1/kline/history":
			historyCalls.Add(1)
			if srvMode.Load() == 3 {
				fmt.Fprintf(w, `{"candles":[{"time":%d,"open":36.2,"high":36.3,"low":36.1,"close":36.11,"volume":1000,"session":"Post"}]}`, fri1945)
				return
			}
			fmt.Fprintf(w, `{"candles":[
				{"time":%d,"open":36.11,"high":36.11,"low":36.11,"close":36.11,"volume":0,"session":"Overnight"},
				{"time":%d,"open":36.18,"high":38.81,"low":35.61,"close":38.11,"volume":2973113,"session":"Overnight"}
			]}`, sun2000, sun2100)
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
			_ = wsjson.Write(r.Context(), c, map[string]any{
				"type": "candlesticks_snapshot",
				"candlesticks": []map[string]any{
					{"time": sun2030, "open": 36.11, "high": 36.11, "low": 36.11, "close": 36.11, "volume": 0, "session": "Overnight"},
				},
			})
			_ = wsjson.Write(r.Context(), c, map[string]any{
				"type":        "candlestick",
				"candlestick": map[string]any{"time": sun2030 + 60, "open": 36.11, "high": 36.11, "low": 36.11, "close": 36.11, "volume": 0, "session": "Overnight"},
			})
			_ = wsjson.Write(r.Context(), c, map[string]any{
				"type":        "candlestick",
				"isConfirmed": true,
				"candlestick": map[string]any{"time": sun2100, "open": 36.18, "high": 38.81, "low": 35.61, "close": 38.11, "volume": 2973113, "session": "Overnight"},
			})
			<-r.Context().Done()
		}
	}))
	defer srv.Close()

	fb := &hubFallback{}
	h := Longbridge{Base: srv.URL, HTTP: srv.Client(), Fallback: fb, Session: "all"}

	for _, iv := range []string{"1m", "5m", "15m", "1h"} {
		bars, err := h.Klines(t.Context(), "US:SOXL", iv, 0, 20)
		if err != nil {
			t.Fatalf("interval %s klines err: %v", iv, err)
		}
		if len(bars) != 3 || bars[0].T != thu2000*1000 || bars[1].T != fri1945*1000 || bars[2].T != sun2100*1000 {
			t.Fatalf("interval %s filtered bars = %+v, want [thu2000, fri1945, sun2100]", iv, bars)
		}
	}

	// History path also drops Sun 20:00 maintenance flat bar.
	histBars, err := h.Klines(t.Context(), "US:SOXL", "1m", sun2100*1000+1000, 20)
	if err != nil || len(histBars) != 1 || histBars[0].T != sun2100*1000 {
		t.Fatalf("history filtered bars = %+v err=%v", histBars, err)
	}

	// Stream filters flat maintenance snapshot & tick, delivers 21:00 bar.
	sctx, scancel := context.WithTimeout(t.Context(), 2*time.Second)
	var streamed []Bar
	_ = h.hubStream(sctx, "US:SOXL", "1m", func(b Bar, _ bool, _ int64) {
		streamed = append(streamed, b)
		if b.T == sun2100*1000 {
			scancel()
		}
	})
	scancel()
	if len(streamed) != 1 || streamed[0].T != sun2100*1000 {
		t.Fatalf("streamed bars = %+v, want only sun2100", streamed)
	}

	// Mode 1: tail poll with only flat maintenance bars returns empty slice without Yahoo fallback or history refetch.
	srvMode.Store(1)
	historyBefore := historyCalls.Load()
	tailBars, err := h.Klines(t.Context(), "US:SOXL", "1m", 0, 3)
	if err != nil || len(tailBars) != 0 || fb.calls.Load() != 0 || historyCalls.Load() != historyBefore {
		t.Fatalf("tail poll = (%+v, %v) fb=%d histDelta=%d", tailBars, err, fb.calls.Load(), historyCalls.Load()-historyBefore)
	}

	// Mode 2: Blue Ocean V>0 during 20:00-20:59 ET and SOXL 4h with V>0 are preserved.
	srvMode.Store(2)
	nvdaBars, err := h.Klines(t.Context(), "US:NVDA", "1m", 0, 10)
	if err != nil || len(nvdaBars) != 2 || nvdaBars[0].T != sun2000*1000 {
		t.Fatalf("NVDA Blue Ocean V>0 bars = %+v err=%v", nvdaBars, err)
	}
	soxl4h, err := h.Klines(t.Context(), "US:SOXL", "4h", 0, 10)
	if err != nil || len(soxl4h) != 1 || soxl4h[0].V == 0 {
		t.Fatalf("SOXL 4h active overnight bar = %+v err=%v", soxl4h, err)
	}

	// Mode 3: page completely filtered when limit=10 triggers bounded history backfill.
	srvMode.Store(3)
	backfillBars, err := h.Klines(t.Context(), "US:SOXL", "1m", 0, 10)
	if err != nil || len(backfillBars) != 1 || backfillBars[0].T != fri1945*1000 {
		t.Fatalf("backfill bars = %+v err=%v", backfillBars, err)
	}
}

func TestLongbridgeUSOvernightLiveBridge(t *testing.T) {
	prevNow := hubNow
	prevStart := hubOvernightStartDelay
	prevPoll := hubOvernightPollOverride
	prevRoll := hubOvernightRolloverWait
	t.Cleanup(func() {
		hubNow = prevNow
		hubOvernightStartDelay = prevStart
		hubOvernightPollOverride = prevPoll
		hubOvernightRolloverWait = prevRoll
	})

	t2053 := time.Date(2026, 12, 6, 20, 53, 0, 0, newYork).Unix()
	t2104 := time.Date(2026, 12, 6, 21, 4, 0, 0, newYork).Unix()
	t2105 := time.Date(2026, 12, 6, 21, 5, 0, 0, newYork).Unix()
	t2106 := time.Date(2026, 12, 6, 21, 6, 0, 0, newYork).Unix()

	var nowSec atomic.Int64
	nowSec.Store(t2105 + 10)
	hubNow = func() time.Time { return time.Unix(nowSec.Load(), 0) }
	hubOvernightStartDelay = 5 * time.Millisecond
	hubOvernightPollOverride = 35 * time.Millisecond
	hubOvernightRolloverWait = 20 * time.Millisecond

	var stage atomic.Int32
	quoteSubReady := make(chan struct{})
	sendFirstTick := make(chan struct{})
	sendSecondTick := make(chan struct{})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/kline":
			if stage.Load() == 0 {
				fmt.Fprintf(w, `{"candles":[
					{"time":%d,"open":38.24,"high":38.29,"low":38.10,"close":38.10,"volume":66641,"session":"Overnight"},
					{"time":%d,"open":38.10,"high":38.13,"low":37.81,"close":37.93,"volume":34799,"session":"Overnight"}
				]}`, t2104, t2105)
				return
			}
			fmt.Fprintf(w, `{"candles":[
				{"time":%d,"open":38.10,"high":38.13,"low":37.80,"close":37.95,"volume":38000,"session":"Overnight"},
				{"time":%d,"open":37.96,"high":38.05,"low":37.94,"close":38.02,"volume":1200,"session":"Overnight"}
			]}`, t2105, t2106)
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
			if req["action"] == "subscribe_candlesticks" {
				// Emit frozen pre-21:00 flat maintenance snapshot and ZERO live candlestick pushes (hub quarantines Overnight).
				_ = wsjson.Write(r.Context(), c, map[string]any{
					"type": "candlesticks_snapshot",
					"candlesticks": []map[string]any{
						{"time": t2053, "open": 36.11, "high": 36.11, "low": 36.11, "close": 36.11, "volume": 0, "session": "Overnight"},
					},
				})
				<-r.Context().Done()
				return
			}
			if req["action"] == "subscribe" {
				close(quoteSubReady)
				select {
				case <-sendFirstTick:
				case <-r.Context().Done():
					return
				}
				// Live 21:05:25 Overnight quote tick arrives after initial 21:05 bar is seeded.
				nowSec.Store(t2105 + 25)
				_ = wsjson.Write(r.Context(), c, map[string]any{
					"type": "quote",
					"data": map[string]any{
						"symbol": "SOXL.US", "lastDone": 38.25, "time": t2105 + 25,
						"volume": 2000200, "currentVolume": 200, "tradeSession": "Overnight",
					},
				})
				select {
				case <-sendSecondTick:
				case <-r.Context().Done():
					return
				}
				nowSec.Store(t2106 + 2)
				_ = wsjson.Write(r.Context(), c, map[string]any{
					"type": "quote",
					"data": map[string]any{
						"symbol": "SOXL.US", "lastDone": 38.00, "time": t2106 + 1,
						"volume": 2000350, "currentVolume": 150, "tradeSession": "Overnight",
					},
				})
				<-r.Context().Done()
			}
		}
	}))
	defer srv.Close()

	h := Longbridge{Base: srv.URL, HTTP: srv.Client(), Fallback: &hubFallback{}, Session: "all"}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	type ev struct {
		b      Bar
		closed bool
	}
	evCh := make(chan ev, 256)
	errCh := make(chan error, 1)
	go func() {
		errCh <- h.hubStream(ctx, "US:SOXL", "1m", func(b Bar, closed bool, _ int64) {
			select {
			case evCh <- ev{b: b, closed: closed}:
			case <-ctx.Done():
			}
		})
	}()

	waitFor := func(desc string, pred func(ev) bool) ev {
		t.Helper()
		for {
			select {
			case e := <-evCh:
				if e.b.T == t2053*1000 {
					t.Fatalf("stale 20:53 flat bar leaked into stream: %+v", e)
				}
				if pred(e) {
					return e
				}
			case err := <-errCh:
				t.Fatalf("stream ended prematurely while waiting for %s: %v", desc, err)
			case <-ctx.Done():
				t.Fatalf("timed out waiting for %s", desc)
			}
		}
	}

	// Wait for initial seeded 21:05 bar before releasing first live quote tick.
	waitFor("initial seeded 21:05 bar", func(e ev) bool {
		return e.b.T == t2105*1000 && !e.closed && e.b.C == 37.93 && e.b.V == 34799
	})
	close(sendFirstTick)

	// Wait until quote bridge updates 21:05 bar with 38.25 & +200 volume -> V=34999.
	waitFor("21:05 live quote update", func(e ev) bool {
		return e.b.T == t2105*1000 && !e.closed && e.b.C == 38.25 && e.b.H == 38.25 && e.b.V == 34999
	})

	// Advance to stage 1 and trigger 21:06:01 rollover tick.
	<-quoteSubReady
	stage.Store(1)
	close(sendSecondTick)

	var closed2105, reconciled2106 bool
	for !(closed2105 && reconciled2106) {
		e := waitFor("21:05 finalized + 21:06 reconciled", func(e ev) bool {
			return (e.b.T == t2105*1000 && e.closed && e.b.V == 38000) ||
				(e.b.T == t2106*1000 && !e.closed && e.b.O == 37.96 && e.b.H == 38.05)
		})
		if e.b.T == t2105*1000 && e.closed {
			closed2105 = true
		}
		if e.b.T == t2106*1000 && !e.closed && e.b.O == 37.96 {
			reconciled2106 = true
		}
	}

	cancel()
	<-errCh
}

func TestLongbridgeWatchStreamsExtendedQuote(t *testing.T) {
	friDay := time.Date(2026, 12, 4, 0, 0, 0, 0, newYork).Unix()
	friClose := time.Date(2026, 12, 4, 16, 0, 0, 0, newYork).Unix()
	sun2105 := time.Date(2026, 12, 6, 21, 5, 0, 0, newYork).Unix()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/kline":
			fmt.Fprintf(w, `{"candles":[{"time":%d,"open":99,"high":103,"low":98,"close":100,"volume":10000}]}`, friDay)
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
			// A regular quote and a subsequent post-market quote establish the reference.
			_ = wsjson.Write(r.Context(), c, map[string]any{
				"type": "quote_snapshot",
				"data": map[string]any{"symbol": "SOXL.US", "lastDone": 102, "time": friClose},
			})
			_ = wsjson.Write(r.Context(), c, map[string]any{
				"type": "quote",
				"data": map[string]any{"symbol": "SOXL.US", "lastDone": 102.8, "time": friClose + 300, "tradeSession": "Post"},
			})
			// A later overnight snapshot advances the price watermark.
			_ = wsjson.Write(r.Context(), c, map[string]any{
				"type": "quote_snapshot",
				"data": map[string]any{
					"symbol": "SOXL.US", "lastDone": 102, "time": friClose,
					"overnightQuote": map[string]any{"lastDone": 103.5, "time": sun2105},
				},
			})
			// A delayed post-market push must not overwrite the overnight snapshot.
			_ = wsjson.Write(r.Context(), c, map[string]any{
				"type": "quote",
				"data": map[string]any{"symbol": "SOXL.US", "lastDone": 102.8, "time": friClose + 300, "tradeSession": "Post"},
			})
			// 3. Overnight live push
			_ = wsjson.Write(r.Context(), c, map[string]any{
				"type": "quote",
				"data": map[string]any{"symbol": "SOXL.US", "lastDone": 104.25, "time": sun2105 + 60, "tradeSession": "Overnight"},
			})
			// 4. Intraday live push clears Ext while keeping ExtKnown=true
			_ = wsjson.Write(r.Context(), c, map[string]any{
				"type": "quote",
				"data": map[string]any{"symbol": "SOXL.US", "lastDone": 105, "time": sun2105 + 45000, "tradeSession": "Intraday"},
			})
			<-r.Context().Done()
		}
	}))
	defer srv.Close()

	h := Longbridge{Base: srv.URL, HTTP: srv.Client(), Fallback: &hubFallback{}}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()

	gotCh := make(chan Ticker, 8)
	done := make(chan error, 1)
	go func() {
		done <- h.watchOne(ctx, "US:SOXL", func(tk Ticker) {
			gotCh <- tk
		})
	}()

	var got []Ticker
	for len(got) < 5 {
		select {
		case tk := <-gotCh:
			got = append(got, tk)
		case <-ctx.Done():
			t.Fatalf("timed out after %d tickers: %+v", len(got), got)
		}
	}
	cancel()
	<-done

	if got[0].Last != 102 {
		t.Fatalf("regular snapshot = %+v", got[0])
	}
	if !got[1].ExtKnown || got[1].Ext == nil || got[1].Ext.Session != SessionPost || got[1].Ext.Price != 102.8 || got[1].Ext.Base != 102 {
		t.Fatalf("ticker[1] Post = %+v ext=%+v", got[1], got[1].Ext)
	}
	if !got[2].ExtKnown || got[2].Ext == nil || got[2].Ext.Session != SessionOvernight || got[2].Ext.Price != 103.5 || got[2].Ext.Base != 102 || got[2].Open != 100 {
		t.Fatalf("ticker[2] snapshot = %+v ext=%+v", got[2], got[2].Ext)
	}
	if !got[3].ExtKnown || got[3].Ext == nil || got[3].Ext.Session != SessionOvernight || got[3].Ext.Price != 104.25 || got[3].Ext.Base != 102 {
		t.Fatalf("ticker[3] Overnight = %+v ext=%+v", got[3], got[3].Ext)
	}
	if !got[4].ExtKnown || got[4].Ext != nil || got[4].Last != 105 {
		t.Fatalf("ticker[4] Intraday = %+v ext=%+v", got[4], got[4].Ext)
	}
}

func TestLongbridgeUSOvernightPollPreservesQuoteWithinCacheWindow(t *testing.T) {
	prevNow := hubNow
	prevStart := hubOvernightStartDelay
	prevPoll := hubOvernightPollOverride
	prevRoll := hubOvernightRolloverWait
	t.Cleanup(func() {
		hubNow = prevNow
		hubOvernightStartDelay = prevStart
		hubOvernightPollOverride = prevPoll
		hubOvernightRolloverWait = prevRoll
	})

	t2105 := time.Date(2026, 12, 6, 21, 5, 0, 0, newYork).Unix()
	var nowSec atomic.Int64
	nowSec.Store(t2105 + 10)
	hubNow = func() time.Time { return time.Unix(nowSec.Load(), 0) }
	hubOvernightStartDelay = 5 * time.Millisecond
	hubOvernightPollOverride = 25 * time.Millisecond
	hubOvernightRolloverWait = 20 * time.Millisecond

	var klineStage atomic.Int32
	sendFirstTick := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/kline":
			switch klineStage.Load() {
			case 0:
				fmt.Fprintf(w, `{"candles":[{"time":%d,"open":38.10,"high":38.13,"low":37.81,"close":37.90,"volume":34799,"session":"Overnight"}]}`, t2105)
			case 1:
				// Stale cached close 37.85, lower Low 37.80 to prove this poll reconciled OHLC without rolling C back.
				fmt.Fprintf(w, `{"candles":[{"time":%d,"open":38.10,"high":38.15,"low":37.80,"close":37.85,"volume":34900,"session":"Overnight"}]}`, t2105)
			default:
				fmt.Fprintf(w, `{"candles":[{"time":%d,"open":38.10,"high":38.15,"low":37.79,"close":37.95,"volume":35100,"session":"Overnight"}]}`, t2105)
			}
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
			if req["action"] == "subscribe_candlesticks" {
				_ = wsjson.Write(r.Context(), c, map[string]any{"type": "candlesticks_snapshot", "candlesticks": []any{}})
				<-r.Context().Done()
				return
			}
			if req["action"] == "subscribe" {
				select {
				case <-sendFirstTick:
				case <-r.Context().Done():
					return
				}
				nowSec.Store(t2105 + 20)
				_ = wsjson.Write(r.Context(), c, map[string]any{
					"type": "quote",
					"data": map[string]any{
						"symbol": "SOXL.US", "lastDone": 38.25, "time": t2105 + 20,
						"volume": 2000200, "currentVolume": 200, "tradeSession": "Overnight",
					},
				})
				<-r.Context().Done()
			}
		}
	}))
	defer srv.Close()

	h := Longbridge{Base: srv.URL, HTTP: srv.Client(), Fallback: &hubFallback{}, Session: "all"}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	evCh := make(chan Bar, 256)
	errCh := make(chan error, 1)
	go func() {
		errCh <- h.hubStream(ctx, "US:SOXL", "1m", func(b Bar, _ bool, _ int64) {
			select {
			case evCh <- b:
			case <-ctx.Done():
			}
		})
	}()

	waitBar := func(desc string, pred func(Bar) bool) Bar {
		t.Helper()
		for {
			select {
			case b := <-evCh:
				if pred(b) {
					return b
				}
			case err := <-errCh:
				t.Fatalf("stream exited early while waiting for %s: %v", desc, err)
			case <-ctx.Done():
				t.Fatalf("timed out waiting for %s", desc)
			}
		}
	}

	// Wait for initial seeded 21:05 bar before releasing live quote tick.
	waitBar("initial seeded 21:05 bar", func(b Bar) bool { return b.T == t2105*1000 && b.C == 37.90 && b.V == 34799 })
	close(sendFirstTick)

	// Wait for live quote 38.25 (at t2105+20).
	waitBar("live quote 38.25", func(b Bar) bool { return b.T == t2105*1000 && b.C == 38.25 })

	// Advance 2s (within 4s 1m cache window) and trigger stage 1 stale kline close 37.85 with L=37.80.
	nowSec.Store(t2105 + 22)
	klineStage.Store(1)
	within := waitBar("stage-1 poll L=37.80", func(b Bar) bool { return b.T == t2105*1000 && b.L == 37.80 })
	if within.C != 38.25 || within.H != 38.25 || within.V != 34999 {
		t.Fatalf("poll within cache window overwrote fresher quote: got %+v, want C=38.25 H=38.25 V=34999", within)
	}

	// Advance past 4s cache window (26 - 20 = 6 > 4): stage 2 authoritative kline must reconcile C & V.
	nowSec.Store(t2105 + 26)
	klineStage.Store(2)
	after := waitBar("stage-2 poll L=37.79", func(b Bar) bool { return b.T == t2105*1000 && b.L == 37.79 })
	if after.C != 37.95 || after.V != 35100 {
		t.Fatalf("poll after cache window did not reconcile close/volume: got %+v, want C=37.95 V=35100", after)
	}

	cancel()
	<-errCh
}

func TestMarketETHPrePostQuoteBridge(t *testing.T) {
	for _, tc := range []struct {
		name string
		hour int
	}{
		{"Pre", 8},
		{"Post", 17},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prevNow, prevStart := hubNow, hubOvernightStartDelay
			t.Cleanup(func() { hubNow, hubOvernightStartDelay = prevNow, prevStart })
			sec := time.Date(2026, 12, 9, tc.hour, 5, 0, 0, newYork).Unix()
			hubNow = func() time.Time { return time.Unix(sec+20, 0) }
			hubOvernightStartDelay = time.Millisecond
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v1/kline":
					fmt.Fprintf(w, `{"candles":[{"time":%d,"open":100,"high":102,"low":99,"close":101,"volume":20,"session":%q}]}`, sec, tc.name)
				case "/v1/stream":
					c, err := websocket.Accept(w, r, nil)
					if err != nil { return }
					defer c.CloseNow()
					var req map[string]any
					if wsjson.Read(r.Context(), c, &req) != nil { return }
					if req["action"] == "subscribe_candlesticks" {
						if req["session"] != "all" { t.Error("ETH candle subscription missing all session") }
						_ = wsjson.Write(r.Context(), c, map[string]any{"type":"candlesticks_snapshot","candlesticks":[]any{}})
					} else {
						_ = wsjson.Write(r.Context(), c, map[string]any{
							"type":"quote","data":map[string]any{"symbol":"AAPL.US","lastDone":103,"time":sec+20,"currentVolume":5,"tradeSession":tc.name},
						})
					}
					<-r.Context().Done()
				}
			}))
			defer srv.Close()
			h := Longbridge{Base:srv.URL, HTTP:srv.Client(), Fallback:&hubFallback{}, Session:"all"}
			ctx,cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			got := make(chan Bar, 32)
			done := make(chan error,1)
			go func() { done <- h.hubStream(ctx,"US:AAPL","1m",func(b Bar, _ bool, _ int64) {
				select { case got <- b: case <-ctx.Done(): }
			}) }()
			defer func(){ cancel(); <-done }()
			for {
				select {
				case b := <-got:
					if b.C == 103 {
						if b.T != sec*1000 || b.H != 103 || b.V != 20 || b.Session != tc.name {
							t.Fatalf("provisional ETH bar=%+v", b)
						}
						return
					}
				case <-ctx.Done():
					t.Fatal("ETH chart did not update from quote while native stream was silent")
				}
			}
		})
	}
}

func TestMarketRegularAndExtendedQuoteReferencesRemainSeparate(t *testing.T) {
	ptr:=func(x float64)*float64{return &x}
	stamp:=func(day,hour int)int64{return time.Date(2026,12,day,hour,0,0,0,newYork).Unix()}
	regular:=hubQuote{Time:stamp(10,16),Last:ptr(54.81),Prev:ptr(47.62)}
	regular.Overnight=&hubQuote{Time:stamp(10,21),Last:ptr(57.98)}
	snapshot,ok:=regular.ticker("US:SOXS")
	if !ok||snapshot.Last!=57.98||snapshot.RegularLast!=54.81||snapshot.RegularPrev!=47.62{t.Fatalf("snapshot=%+v",snapshot)}
	var s hubWatchQuoteState
	reference:=func(day string)float64{if day=="2026-12-11"{return 54.81};return 47.62}
	q,ok:=s.accept("US:SOXS","quote_snapshot",regular,reference)
	if !ok||q.Open!=54.81||q.RegularLast!=54.81||q.RegularPrev!=47.62||q.Ext==nil||q.Ext.Base!=54.81{t.Fatalf("overnight snapshot=%+v",q)}
	for _,session:=range []string{"Overnight","Pre"}{
		at:=stamp(11,2);if session=="Pre"{at=stamp(11,8)}
		q,ok=s.accept("US:SOXS","quote",hubQuote{Time:at,Last:ptr(58),Prev:ptr(54.81),Session:session},reference)
		if !ok||q.Last!=58||q.Open!=54.81||q.RegularLast!=54.81||q.RegularPrev!=47.62||q.Ext==nil||q.Ext.Base!=54.81{t.Fatalf("%s=%+v",session,q)}
	}
	q,ok=s.accept("US:SOXS","quote",hubQuote{Time:stamp(11,10),Last:ptr(59),Session:"Intraday"},reference)
	if !ok||q.RegularLast!=59||q.RegularPrev!=54.81||q.Ext!=nil{t.Fatalf("new regular day=%+v",q)}
	s.reset()
	q,ok=s.accept("US:SOXS","quote_snapshot",hubQuote{Time:stamp(11,21),Last:ptr(60),Session:"Overnight"},reference)
	if !ok||q.RegularLast!=0||q.RegularPrev!=0{t.Fatalf("extended-only snapshot invented RTH: %+v",q)}
}
