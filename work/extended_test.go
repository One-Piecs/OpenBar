package main

import (
	"context"
	"fmt"
	"image"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"candle/lang"
	"candle/market"
)

// usDayBars are 15-minute bars of a US stock over days, 4:00 to 20:00 New
// York time, as Yahoo has them with the extended hours: none of those hours'
// bars has volume.
func usDayBars(days int) []market.Bar {
	ny, _ := time.LoadLocation("America/New_York")
	var out []market.Bar
	for d := range days {
		day := time.Date(2026, 12, 1+d, 4, 0, 0, 0, ny)
		for i := range 64 {
			t := day.Add(time.Duration(i) * 15 * time.Minute).UnixMilli()
			p := 100 + 2*math.Sin(float64(len(out))/7)
			b := market.Bar{T: t, O: p, H: p + 0.4, L: p - 0.4, C: p + 0.1}
			if market.USSession(t) == market.SessionRegular {
				b.V = 1000
			}
			out = append(out, b)
		}
	}
	return out
}

// A US stock's chart chooses its hours as a future's does: ETH by default,
// RTH hides the pre-market and the after-hours and persists across restarts.
func TestStockSessionButtons(t *testing.T) {
	a := yahooApp("US:AAPL", "15m", 900_000)
	a.file = filepath.Join(t.TempDir(), "settings.json")
	a.spawn = func(func()) {}
	tt := newTester(a, true)
	if !tt.HasText("ETH") || !tt.HasText("RTH") {
		t.Fatal("no ETH and RTH buttons on a US stock's chart")
	}
	if !a.set.StocksETH {
		t.Fatal("US stocks should default to ETH")
	}
	if lb, ok := a.barFeed("US:AAPL").(market.Longbridge); !ok || lb.Session != "all" {
		t.Fatalf("the bars come from %+v", a.barFeed("US:AAPL"))
	} else if y, ok := lb.Fallback.(market.Yahoo); !ok || !y.ETH || y.RTH {
		t.Fatalf("the fallback comes from %+v", lb.Fallback)
	}
	a.set.HubOff = true
	if y, ok := a.barFeed("US:AAPL").(market.Yahoo); !ok || !y.ETH || y.RTH {
		t.Fatalf("with HubOff the bars come from %+v", a.barFeed("US:AAPL"))
	}
	a.set.HubOff = false
	if !strings.HasSuffix(a.feedKey("US:AAPL", "15m"), " eth") || strings.HasSuffix(a.feedKey("CME:NQ", "15m"), " eth") {
		t.Fatal("feeds with and without the extended hours are not told apart")
	}

	a.loading, a.bars = false, usDayBars(2)
	a.view.offset = a.home()
	a.cell.repaintData()
	a.publishUI()
	tt.Frame()
	tt.Frame()
	img := tt.Image()
	scale := float32(img.Bounds().Dx()) / 1320
	at := func(i int) [3]int {
		x, y := int(barX(a, i)*scale), int((chartTop(a)+2)*scale)
		r, g, b, _ := img.At(x, y).RGBA()
		return [3]int{int(r >> 8), int(g >> 8), int(b >> 8)}
	}
	day := 64
	pre, reg, post := at(day+4), at(day+30), at(day+56) // 5:00, 11:30, 18:00
	if pre == reg || post == reg || pre == post {
		t.Fatalf("pre-market %v, regular %v, after-hours %v: not shaded apart", pre, reg, post)
	}
	if pre[0]-pre[2] <= reg[0]-reg[2] || post[2]-post[0] <= reg[2]-reg[0] {
		t.Fatalf("pre-market %v not warmer, after-hours %v not bluer than regular %v", pre, post, reg)
	}
	shot(t, tt, "stock-eth")

	gen := a.gen
	click(t, tt, "RTH")
	if a.set.StocksETH || a.gen == gen || !a.loading {
		t.Fatalf("RTH chosen: setting %v, reloaded %v", a.set.StocksETH, a.gen != gen)
	}
	if lb, ok := a.barFeed("US:AAPL").(market.Longbridge); !ok || lb.Session != "intraday" {
		t.Fatalf("RTH's bars come from %+v", a.barFeed("US:AAPL"))
	} else if y, ok := lb.Fallback.(market.Yahoo); !ok || y.ETH {
		t.Fatalf("RTH's fallback bars still come with extended hours: %+v", lb.Fallback)
	}
	a.set.HubOff = true
	if y := a.barFeed("US:AAPL").(market.Yahoo); y.ETH {
		t.Fatal("with HubOff RTH's bars still come with the extended hours")
	}
	a.set.HubOff = false
	if loadSettings(a.file).StocksETH {
		t.Fatal("RTH choice was not persisted")
	}
	if !parseSettings([]byte("{}")).StocksETH {
		t.Fatal("legacy settings without StocksETH should default to ETH")
	}

	gen = a.gen
	click(t, tt, "ETH")
	if !a.set.StocksETH || a.gen == gen || !a.loading {
		t.Fatalf("ETH chosen: setting %v, reloaded %v", a.set.StocksETH, a.gen != gen)
	}
	if lb, ok := a.barFeed("US:AAPL").(market.Longbridge); !ok || lb.Session != "all" {
		t.Fatalf("ETH's bars come from %+v", a.barFeed("US:AAPL"))
	} else if y, ok := lb.Fallback.(market.Yahoo); !ok || !y.ETH || y.RTH {
		t.Fatalf("ETH's fallback bars missing extended hours: %+v", lb.Fallback)
	}
	if !loadSettings(a.file).StocksETH {
		t.Fatal("ETH choice was not persisted")
	}
}

// With RTH the pre-market, after-hours or overnight price is a dashed line
// labeled on the price axis, and the market's detail tells it and its move;
// with ETH the candles show it, so no line.
func TestExtendedPrice(t *testing.T) {
	a := yahooApp("US:AAPL", "15m", 900_000)
	a.spawn = func(func()) {}
	a.set.Chart.WatchDetail = true
	a.set.StocksETH = false
	last := a.bars[len(a.bars)-1].C
	a.ext["US:AAPL"] = extState{q: market.ExtQuote{Session: market.SessionPre, Price: last * 1.002, Base: last, At: time.Now().UnixMilli()}, asked: time.Now()}
	tt := newTester(a, true)
	if !tt.HasText("盘前") || !tt.HasText("+0.20%") {
		t.Fatalf("no pre-market line in the detail: %v", tt.Texts())
	}
	if !axisHas(tt, a, preColor) {
		t.Fatal("no pre-market price on the price axis")
	}
	shot(t, tt, "stock-ext-rth")

	a.set.StocksETH = true
	a.cell.repaintData()
	a.publishUI()
	tt.Frame()
	if axisHas(tt, a, preColor) {
		t.Fatal("a pre-market line over candles that show the pre-market")
	}
	if !tt.HasText("盘前") {
		t.Fatal("the detail lost the pre-market price")
	}

	// Overnight quote from Longbridge Hub also shows in detail and on the RTH axis.
	a.set.StocksETH = false
	a.ext["US:AAPL"] = extState{q: market.ExtQuote{Session: market.SessionOvernight, Price: last * 1.003, Base: last}, ok: true, asked: time.Now()}
	a.cell.repaintData()
	a.publishUI()
	tt.Frame()
	if !tt.HasText("夜盘") || !tt.HasText("+0.30%") {
		t.Fatalf("no overnight line in the detail: %v", tt.Texts())
	}
	if !axisHas(tt, a, overnightColor) {
		t.Fatal("no overnight price on the price axis")
	}
	a.set.StocksETH = true
	a.cell.repaintData()
	a.publishUI()
	tt.Frame()
	if axisHas(tt, a, overnightColor) {
		t.Fatal("an overnight line over candles that show extended hours")
	}
	if !tt.HasText("夜盘") {
		t.Fatal("the detail lost the overnight price")
	}

	// During the regular hours there is none.
	a.ext["US:AAPL"] = extState{asked: time.Now()}
	a.set.StocksETH = false
	a.cell.repaintData()
	a.publishUI()
	tt.Frame()
	if tt.HasText("盘前") || tt.HasText("盘后") || tt.HasText("夜盘") || axisHas(tt, a, preColor) || axisHas(tt, a, overnightColor) {
		t.Fatal("an extended-hours price during the regular session")
	}
}

func TestAskExtendedRoutesViaLongbridgeHub(t *testing.T) {
	t.Setenv("OPENBAR_LONGBRIDGE_HUB_URL", "http://127.0.0.1:1")
	t.Setenv("OPENBAR_LONGBRIDGE_HUB_TOKEN", "none")

	var hubHits, yahooHits atomic.Int32
	hubSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer hub-tok" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/v1/meta":
			fmt.Fprint(w, `{"ready":true,"status":"connected"}`)
		case "/v1/quote":
			hubHits.Add(1)
			fmt.Fprint(w, `{"quotes":[{"symbol":"AAPL.US","time":1000,"lastDone":200,"prevClose":195,"overnightQuote":{"time":1200,"lastDone":205.5}}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer hubSrv.Close()

	yahooSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		yahooHits.Add(1)
		new(extFeed).ServeHTTP(w, r)
	}))
	defer yahooSrv.Close()

	a := yahooApp("US:AAPL", "15m", 900_000)
	a.set.HubURL, a.set.HubToken = hubSrv.URL, "hub-tok"
	a.set.HubEmbeddedOff = true
	a.syncHubConfig()
	a.yahoo.Base = yahooSrv.URL
	a.yahoo.HTTP = yahooSrv.Client()
	a.spawn = func(f func()) { f() }

	a.askExtended("US:AAPL")
	if q, ok := a.extQuote("US:AAPL"); !ok || q.Session != market.SessionOvernight || q.Price != 205.5 || q.Base != 200 {
		t.Fatalf("hub extended = %+v ok=%v", q, ok)
	}
	if hubHits.Load() != 1 || yahooHits.Load() != 0 {
		t.Fatalf("hits hub=%d yahoo=%d, want 1 and 0", hubHits.Load(), yahooHits.Load())
	}

	delete(a.ext, "US:AAPL")
	a.set.HubOff = true
	a.askExtended("US:AAPL")
	if q, ok := a.extQuote("US:AAPL"); !ok || q.Session != market.SessionPre || q.Price != 102.01 || q.Base != 100 {
		t.Fatalf("yahoo fallback extended = %+v ok=%v", q, ok)
	}
	if yahooHits.Load() != 1 {
		t.Fatalf("yahoo hits = %d, want 1", yahooHits.Load())
	}
}

// axisHas is whether the price axis right of the chart has a label of col.
func axisHas(tt *ui.Tester, a *application, col s.Color) bool {
	img := tt.Image()
	scale := float32(img.Bounds().Dx()) / 1320
	x := int((chartLeft(a) + a.plotW + axisW/2) * scale)
	r := image.Rect(x-4, int(chartTop(a)*scale), x+4, int((chartTop(a)+a.plotH)*scale))
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if colorNear(img.At(x, y), col) {
				return true
			}
		}
	}
	return false
}

type fakeExtQuoteFeed struct {
	watchFn func(context.Context, []string, func(market.Ticker)) error
}

func (f *fakeExtQuoteFeed) Klines(context.Context, string, string, int64, int) ([]market.Bar, error) {
	return nil, nil
}
func (f *fakeExtQuoteFeed) Stream(ctx context.Context, _ string, _ string, _ func(market.Bar, bool, int64)) error {
	<-ctx.Done()
	return ctx.Err()
}
func (f *fakeExtQuoteFeed) Symbols(context.Context, ...string) ([]market.Symbol, error) {
	return nil, nil
}
func (f *fakeExtQuoteFeed) Watch(ctx context.Context, syms []string, fn func(market.Ticker)) error {
	if f.watchFn != nil {
		return f.watchFn(ctx, syms, fn)
	}
	<-ctx.Done()
	return ctx.Err()
}

func TestLiveOvernightQuoteUpdatesChartHeaderDetailAndExt(t *testing.T) {
	ny, _ := time.LoadLocation("America/New_York")
	prevDelay := followFlushDelay
	followFlushDelay = 5 * time.Millisecond
	t.Cleanup(func() { followFlushDelay = prevDelay })

	a := yahooApp("US:SOXL", "1m", 60_000)
	a.set.Watch = []string{"US:SOXL"}
	a.set.Chart.WatchDetail = true
	a.set.StocksETH = true
	a.infos["US:SOXL"] = market.Symbol{Name: "US:SOXL", Base: "SOXL", Quote: "USD", Tick: 0.01}

	t2105 := time.Date(2026, 12, 6, 21, 5, 0, 0, ny).UnixMilli()
	a.bars = []market.Bar{
		{T: t2105 - 60_000, O: 38.24, H: 38.29, L: 38.10, C: 38.20, V: 66641, Session: "Overnight"},
		{T: t2105, O: 38.20, H: 38.20, L: 38.20, C: 38.20, V: 100, Session: "Overnight"},
	}
	a.quotes["US:SOXL"] = market.Ticker{Symbol: "US:SOXL", Open: 38.20, Last: 38.20}
	a.ext["US:SOXL"] = extState{
		q:     market.ExtQuote{Session: market.SessionOvernight, Price: 38.20, Base: 38.20},
		ok:    true,
		asked: time.Now(),
	}

	tt := newTester(a, true)
	delivered := make(chan struct{}, 1)
	a.post = func(f func()) {
		f()
		select {
		case delivered <- struct{}{}:
		default:
		}
	}

	feed := &fakeExtQuoteFeed{
		watchFn: func(ctx context.Context, syms []string, fn func(market.Ticker)) error {
			fn(market.Ticker{
				Symbol:   "US:SOXL",
				Open:     38.20,
				Last:     38.45,
				Ext:      &market.ExtQuote{Session: market.SessionOvernight, Price: 38.45, Base: 38.20, At: t2105 + 15_000},
				ExtKnown: true,
			})
			<-ctx.Done()
			return ctx.Err()
		},
	}

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		a.follow(ctx, feed, []string{"US:SOXL"})
		close(done)
	}()

	select {
	case <-delivered:
	case <-time.After(2 * time.Second):
		cancel()
		<-done
		t.Fatal("timed out waiting for live extended quote batch")
	}
	cancel()
	<-done

	if got := a.ext["US:SOXL"]; !got.ok || got.q.Session != market.SessionOvernight || got.q.Price != 38.45 {
		t.Fatalf("a.ext[US:SOXL] = %+v, want Overnight 38.45", got)
	}
	// When live Overnight candle bar advances in sync, headline + detail show the updated price and % move.
	a.bars[len(a.bars)-1].C = 38.45
	a.cell.repaintData()
	a.publishUI()
	tt.Frame()
	tt.Frame()
	if !tt.HasText("38.45") || !tt.HasText("+0.65%") {
		t.Fatalf("updated overnight price/move missing from UI: %v", tt.Texts())
	}

	// quotedSymbols includes active chart symbol when outside watchlist, and syncWatchQuotes avoids redundant restarts.
	var stopped atomic.Int32
	a.stopWatch = func() { stopped.Add(1) }
	a.watchedQuoted = slices.Clone(a.quotedSymbols())
	a.open("US:SOXL", "5m")
	if stopped.Load() != 0 {
		t.Fatalf("switching interval on already-watched symbol restarted watchQuotes (%d)", stopped.Load())
	}

	a.open("US:NVDA", "1m")
	if !slices.Contains(a.quotedSymbols(), "US:NVDA") {
		t.Fatalf("quotedSymbols() = %v, missing active non-watchlist symbol US:NVDA", a.quotedSymbols())
	}
	if stopped.Load() != 1 || !slices.Contains(a.watchedQuoted, "US:NVDA") {
		t.Fatalf("opening non-watchlist symbol did not sync watchQuotes: stopped=%d watched=%v", stopped.Load(), a.watchedQuoted)
	}
}
func TestWatchDetailDistinguishesRegularAndExtendedPrices(t *testing.T) {
	a := testApp()
	a.symbol, a.interval = "US:SOXS", "1m"
	a.set.Chart.WatchDetail = true
	a.set.Chart.WatchDetailH = 330
	ext := market.ExtQuote{Session: market.SessionPost, Base: 54.81, RegularPrevClose: 47.62, Price: 55.84}
	a.applyMarketQuoteEvents(map[string]market.Ticker{a.symbol: {
		Symbol: a.symbol, Last: ext.Price, Open: 47.62, HubSession: "Post", ExchangeTime: 1, Ext: &ext, ExtKnown: true,
	}}, nil)
	tt := newTester(a, false)
	for _, value := range []string{"54.81", "+7.19  +15.10%", "盘后", "55.84", "+1.03  +1.88%", "47.62"} {
		if !tt.HasText(value) {
			t.Errorf("missing %q in watch detail", value)
		}
	}
	night := market.ExtQuote{Session: market.SessionOvernight, Base: 54.81, RegularPrevClose: 47.62, Price: 57.98}
	a.applyMarketQuoteEvents(map[string]market.Ticker{a.symbol: {
		Symbol: a.symbol, Last: night.Price, Open: 54.81, HubSession: "Overnight", ExchangeTime: 2, Ext: &night, ExtKnown: true,
	}}, nil)
	tt.Frame()
	for _, value := range []string{"54.81", "+7.19  +15.10%", "夜盘", "57.98", "+3.17  +5.78%"} {
		if !tt.HasText(value) {
			t.Errorf("missing %q after the overnight quote", value)
		}
	}
	shot(t, tt, "watch-detail-overnight-price")
}

// In the regular session a US stock's detail says the market is open, not that
// its prices are live (#258); the top bar still tells of the feed. Outside the
// session, while reconnecting and for a market that never closes, the detail
// says how the prices come, as before.
func TestDetailSaysMarketOpen(t *testing.T) {
	lang.Set("en")
	t.Cleanup(func() { lang.Set("") })
	noon := time.Date(2026, 12, 29, 17, 0, 0, 0, time.UTC) // in New York
	for _, c := range []struct {
		name, sym string
		at        time.Time
		stream    int
		want      string
		lives     int // the top bar's Live, and the detail's
	}{
		{"open", "US:SPY", noon, live, "Market open", 1},
		{"night", "US:SPY", noon.Add(12 * time.Hour), live, "Live", 2},
		{"Christmas", "US:SPY", noon.AddDate(0, 0, -4), live, "Live", 2},
		{"reconnecting", "US:SPY", noon, reconnecting, "Reconnecting", 0},
		{"crypto", "BTCUSDT", noon, live, "Live", 2},
	} {
		a := yahooApp(c.sym, "15m", 900_000)
		a.spawn = func(func()) {}
		a.set.Chart.WatchDetail = true
		a.stream = c.stream
		a.clock = time.Until(c.at).Milliseconds()
		tt := newTester(a, true)
		lives := 0
		for _, s := range tt.Texts() {
			if s == "Live" {
				lives++
			}
		}
		if !tt.HasText(c.want) || lives != c.lives || c.want != "Market open" && tt.HasText("Market open") {
			t.Errorf("%s: %d Live, want %d and %q in %v", c.name, lives, c.lives, c.want, tt.Texts())
		}
		if c.name == "open" {
			shot(t, tt, "detail-market-open")
		}
	}
}
