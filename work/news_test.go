package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"candle/lang"
	"candle/market"
)

func TestFormatNewsTime(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	now := time.Date(2026, 12, 6, 17, 0, 0, 0, loc)

	lang.Set("")
	t.Cleanup(func() { lang.Set("") })

	casesZh := []struct {
		ts   int64
		want string
	}{
		{0, ""},
		{-10, ""},
		{now.Add(-20 * time.Second).Unix(), "刚刚"},
		{now.Add(-15 * time.Minute).Unix(), "15 分钟前"},
		{now.Add(-2 * time.Hour).Unix(), "2 小时前"},
		{time.Date(2026, 12, 5, 14, 32, 0, 0, loc).Unix(), "昨日 14:32"},
		{time.Date(2026, 11, 20, 9, 5, 0, 0, loc).Unix(), "11/20 09:05"},
		{time.Date(2025, 12, 31, 23, 0, 0, 0, loc).Unix(), "2025/12/31"},
	}
	for _, tc := range casesZh {
		if got := formatNewsTime(tc.ts, now); got != tc.want {
			t.Errorf("zh formatNewsTime(%d) = %q, want %q", tc.ts, got, tc.want)
		}
	}

	lang.Set("en")
	casesEn := []struct {
		ts   int64
		want string
	}{
		{now.Add(-10 * time.Second).Unix(), "Just now"},
		{now.Add(-5 * time.Minute).Unix(), "5 min ago"},
		{now.Add(-3 * time.Hour).Unix(), "3 hr ago"},
		{time.Date(2026, 12, 5, 14, 32, 0, 0, loc).Unix(), "Yesterday 14:32"},
	}
	for _, tc := range casesEn {
		if got := formatNewsTime(tc.ts, now); got != tc.want {
			t.Errorf("en formatNewsTime(%d) = %q, want %q", tc.ts, got, tc.want)
		}
	}
}

func TestWatchDetailNewsTab(t *testing.T) {
	t.Setenv("OPENBAR_LONGBRIDGE_HUB_URL", "http://127.0.0.1:1")
	t.Setenv("OPENBAR_LONGBRIDGE_HUB_TOKEN", "none")

	// Non-hub symbol (BTCUSDT) must not show the 资讯 tab.
	aCrypto := testApp()
	aCrypto.set.Chart.WatchDetail = true
	ttCrypto := newTester(aCrypto, true)
	if ttCrypto.HasText("资讯") {
		t.Fatal("BTCUSDT detail unexpectedly showed news tab")
	}

	loc := time.FixedZone("CST", 8*3600)
	now := time.Date(2026, 12, 6, 17, 0, 0, 0, loc)
	tsTwoHours := now.Add(-2 * time.Hour).Unix()
	tsYesterday := time.Date(2026, 12, 5, 14, 32, 0, 0, loc).Unix()

	var newsHits atomic.Int32
	var newsStatus atomic.Int32
	newsStatus.Store(http.StatusOK)
	var lastLang, lastRefresh, lastSym string

	hubSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer hub-tok" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/v1/meta":
			fmt.Fprint(w, `{"ready":true,"status":"connected","authMode":"oauth","packages":[]}`)
		case "/v1/news":
			n := newsHits.Add(1)
			lastSym = r.URL.Query().Get("symbol")
			lastLang = r.URL.Query().Get("lang")
			lastRefresh = r.URL.Query().Get("refresh")
			if st := int(newsStatus.Load()); st != http.StatusOK {
				http.Error(w, "status", st)
				return
			}
			if lastLang == "en" {
				fmt.Fprintf(w, `{"items":[{"id":"201","title":"AI Advances in Quantum Security","description":"Summary text","url":"https://longbridge.cn/news/201","publishedAt":%d}]}`, tsTwoHours)
				return
			}
			if n >= 2 {
				fmt.Fprintf(w, `{"items":[{"id":"102","title":"谷歌刷新后最新头条","description":"刷新摘要","url":"https://longbridge.cn/news/102","publishedAt":%d}]}`, tsTwoHours)
				return
			}
			fmt.Fprintf(w, `{"items":[{"id":"101","title":"GPU 与 TPU，做对了什么？","description":"深度解析","url":"https://longbridge.cn/news/101","publishedAt":%d},{"id":"100","title":"昨日谷歌要闻回顾","description":"昨日要点","url":"https://longbridge.cn/news/100","publishedAt":%d}]}`, tsTwoHours, tsYesterday)
		default:
			http.NotFound(w, r)
		}
	}))
	defer hubSrv.Close()

	var openedURL string
	a := yahooApp("US:GOOGL", "15m", 900_000)
	a.set.HubURL, a.set.HubToken = hubSrv.URL, "hub-tok"
	a.set.HubEmbeddedOff = true
	a.syncHubConfig()
	a.spawn = func(f func()) { f() }
	a.set.Chart.WatchDetail = true
	a.set.Chart.WatchDetailH = 360
	a.newsNow = func() time.Time { return now }
	a.openExternal = func(u string) error {
		openedURL = u
		return nil
	}
	last := a.bars[len(a.bars)-1].C
	a.quotes["US:GOOGL"] = market.Ticker{Symbol: "US:GOOGL", Last: last, Open: last * 0.99}

	lang.Set("")
	t.Cleanup(func() { lang.Set("") })

	tt := newTester(a, true)

	// 1. Default tab is 行情: tabs are visible, stats are visible, and zero /v1/news calls fired.
	if !tt.HasText("行情") || !tt.HasText("资讯") {
		t.Fatalf("missing quote/news tabs: %v", tt.Texts())
	}
	if newsHits.Load() != 0 {
		t.Fatalf("lazy load violated: got %d news requests while on quote tab", newsHits.Load())
	}
	if !tt.HasText("昨收") {
		t.Fatalf("expected quote stats on 行情 tab: %v", tt.Texts())
	}

	// 2. Click 资讯: fetches zh-CN news, renders titles & relative times, hides quote stats.
	click(t, tt, "资讯")
	if newsHits.Load() != 1 || lastSym != "GOOGL.US" || lastLang != "zh-CN" || lastRefresh != "" {
		t.Fatalf("news fetch = hits:%d sym:%q lang:%q refresh:%q", newsHits.Load(), lastSym, lastLang, lastRefresh)
	}
	if !tt.HasText("GPU 与 TPU，做对了什么？") || !tt.HasText("2 小时前") || !tt.HasText("昨日 14:32") {
		t.Fatalf("news items/times missing: %v", tt.Texts())
	}
	if tt.HasText("昨收") {
		t.Fatal("quote stats still visible on news tab")
	}

	// 3. Clicking a news item opens its localized URL externally.
	click(t, tt, "GPU 与 TPU，做对了什么？")
	if openedURL != "https://longbridge.cn/zh-CN/news/101" {
		t.Fatalf("openedURL = %q, want https://longbridge.cn/zh-CN/news/101", openedURL)
	}

	// 4. Refresh button sends refresh=1 and updates list.
	click(t, tt, "刷新资讯")
	if newsHits.Load() != 2 || lastRefresh != "1" {
		t.Fatalf("refresh = hits:%d lastRefresh:%q", newsHits.Load(), lastRefresh)
	}
	if !tt.HasText("谷歌刷新后最新头条") {
		t.Fatalf("refreshed headline missing: %v", tt.Texts())
	}

	// 5. Switching back to 行情 shows stats again with no extra /v1/news fetch.
	click(t, tt, "行情")
	if !tt.HasText("昨收") || newsHits.Load() != 2 {
		t.Fatalf("quote tab restore failed: hits=%d texts=%v", newsHits.Load(), tt.Texts())
	}

	// 6. English mode: fetches lang=en and shows zero Chinese characters.
	lang.Set("en")
	tt.Frame()
	tt.Frame()
	click(t, tt, "News")
	if lastLang != "en" || !tt.HasText("AI Advances in Quantum Security") || !tt.HasText("2 hr ago") {
		t.Fatalf("EN news failed: lang=%q texts=%v", lastLang, tt.Texts())
	}
	for _, s := range tt.Texts() {
		if han(s) {
			t.Errorf("EN news tab showed Chinese: %q", s)
		}
	}
	click(t, tt, "AI Advances in Quantum Security")
	if openedURL != "https://longbridge.cn/en/news/201" {
		t.Fatalf("EN openedURL = %q, want https://longbridge.cn/en/news/201", openedURL)
	}

	// 7. Hub returning 404 renders friendly upgrade prompt without breaking hub resolver.
	newsStatus.Store(http.StatusNotFound)
	clear(a.news)
	click(t, tt, "Refresh news")
	if !tt.HasText("Current Longbridge Hub version does not support news; please upgrade Hub") {
		t.Fatalf("missing unsupported hub message: %v", tt.Texts())
	}
}

func TestLocalizeNewsURL(t *testing.T) {
	cases := []struct {
		raw  string
		lang string
		want string
	}{
		{"https://longbridge.cn/news/307841392", "zh-CN", "https://longbridge.cn/zh-CN/news/307841392"},
		{"https://longbridge.cn/news/307841392", "en", "https://longbridge.cn/en/news/307841392"},
		{"https://longbridge.com/en/news/307841392?foo=bar", "zh-CN", "https://longbridge.com/zh-CN/news/307841392?foo=bar"},
		{"https://longbridge.cn/zh-CN/news/307841392", "en", "https://longbridge.cn/en/news/307841392"},
		{"https://longportapp.com/hk/en/news/307841392", "zh-HK", "https://longportapp.com/hk/zh-HK/news/307841392"},
		{"https://longbridge.cn/topics/45589272", "zh-CN", "https://longbridge.cn/zh-CN/topics/45589272"},
		{"https://example.com/news/307841392", "zh-CN", "https://example.com/news/307841392"},
		{"javascript:alert(1)", "zh-CN", ""},
	}
	for _, tc := range cases {
		if got := localizeNewsURL(tc.raw, tc.lang); got != tc.want {
			t.Errorf("localizeNewsURL(%q, %q) = %q, want %q", tc.raw, tc.lang, got, tc.want)
		}
	}
}

func TestWatchDetailQuoteStatsAboveChan(t *testing.T) {
	t.Setenv("OPENBAR_LONGBRIDGE_HUB_URL", "http://127.0.0.1:1")
	t.Setenv("OPENBAR_LONGBRIDGE_HUB_TOKEN", "none")

	a := yahooApp("US:GOOGL", "15m", 900_000)
	k, _ := kindOf("chan")
	a.addIndicator(k)
	last := a.bars[len(a.bars)-1].C
	a.quotes["US:GOOGL"] = market.Ticker{Symbol: "US:GOOGL", Last: last, Open: last * 0.99}
	a.set.Chart.WatchDetail = true
	a.set.Chart.WatchDetailH = 420

	lang.Set("")
	t.Cleanup(func() { lang.Set("") })

	tt := newTester(a, false)
	tabR, ok := tt.Find("行情")
	if !ok {
		t.Fatalf("missing 行情 tab: %v", tt.Texts())
	}
	statsR, ok := tt.Find("昨收")
	if !ok {
		t.Fatalf("missing 昨收 stat: %v", tt.Texts())
	}
	if !tt.HasText("15分成交量") {
		t.Fatalf("missing interval volume stat: %v", tt.Texts())
	}
	chanR, ok := tt.Find("缠论")
	if !ok {
		t.Fatalf("missing 缠论 header: %v", tt.Texts())
	}
	if _, ok := tt.Find("预判"); !ok {
		t.Fatalf("missing 预判 switch: %v", tt.Texts())
	}
	if _, ok := tt.Find("计划"); !ok {
		t.Fatalf("missing 计划 switch: %v", tt.Texts())
	}
	outlookR, ok := tt.Find("后续走势预判")
	if !ok {
		t.Fatalf("missing 后续走势预判 card: %v", tt.Texts())
	}
	if !(tabR.Y < statsR.Y && statsR.Y < chanR.Y && chanR.Y < outlookR.Y) {
		t.Fatalf("unexpected vertical order: tab=%+v stats=%+v chan=%+v outlook=%+v", tabR, statsR, chanR, outlookR)
	}
}
