package main

import (
	"fmt"
	"image"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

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
	tt.Frame()
	tt.Frame()
	img := tt.Image()
	scale := float32(img.Bounds().Dx()) / 1320
	at := func(i int) [3]int {
		x, y := int(barX(a, i)*scale), int((chartTop(a)+6)*scale)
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
	a.ext["US:AAPL"] = extState{q: market.ExtQuote{Session: market.SessionPre, Price: last * 1.002, Base: last}, ok: true, asked: time.Now()}
	tt := newTester(a, true)
	if !tt.HasText("盘前") || !tt.HasText("+0.20%") {
		t.Fatalf("no pre-market line in the detail: %v", tt.Texts())
	}
	if !axisHas(tt, a, preColor) {
		t.Fatal("no pre-market price on the price axis")
	}
	shot(t, tt, "stock-ext-rth")

	a.set.StocksETH = true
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
	tt.Frame()
	if !tt.HasText("夜盘") || !tt.HasText("+0.30%") {
		t.Fatalf("no overnight line in the detail: %v", tt.Texts())
	}
	if !axisHas(tt, a, overnightColor) {
		t.Fatal("no overnight price on the price axis")
	}
	a.set.StocksETH = true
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
		fmt.Fprint(w, `{"chart":{"result":[{"meta":{"regularMarketPrice":200,"tradingPeriods":{"pre":[[{"start":1000,"end":2000}]]}},"timestamp":[1500],"indicators":{"quote":[{"close":[201.5]}]}}]}}`)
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
	if q, ok := a.extQuote("US:AAPL"); !ok || q.Session != market.SessionPre || q.Price != 201.5 || q.Base != 200 {
		t.Fatalf("yahoo fallback extended = %+v ok=%v", q, ok)
	}
	if yahooHits.Load() != 1 {
		t.Fatalf("yahoo hits = %d, want 1", yahooHits.Load())
	}
}

// axisHas is whether the price axis right of the chart has a label of col.
func axisHas(tt *ui.Tester, a *application, col ui.Color) bool {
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
