package main

import (
	"encoding/json"
	"fmt"
	"image"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"candle/lang"
	"candle/market"
	"github.com/egoist/mygo/ui"
)

func sdFloat(v float64) *float64 { return &v }

func makeTestDailyCandles(baseClose float64, count int, endTime time.Time) []map[string]any {
	dates := make([]time.Time, 0, count)
	cur := time.Date(endTime.Year(), endTime.Month(), endTime.Day(), 15, 0, 0, 0, endTime.Location())
	for len(dates) < count {
		if cur.Weekday() != time.Saturday && cur.Weekday() != time.Sunday {
			dates = append(dates, cur)
		}
		cur = cur.AddDate(0, 0, -1)
	}
	out := make([]map[string]any, count)
	price := baseClose * 0.68
	for i := 0; i < count; i++ {
		d := dates[count-1-i]
		step := float64(i%7-3)*0.003 + 0.0004
		price = math.Max(1, price*(1+step))
		vol := 38_000_000 + float64(i%11)*1_200_000
		out[i] = map[string]any{
			"time":   d.Unix(),
			"open":   price * 0.995,
			"high":   price * 1.012,
			"low":    price * 0.988,
			"close":  price,
			"volume": vol,
		}
	}
	return out
}

func scrollDetailClick(t *testing.T, tt *ui.Tester, pt ui.Point, label string) {
	t.Helper()
	scrollDetailTo(tt, pt, label)
	click(t, tt, label)
}

func scrollDetailTo(tt *ui.Tester, pt ui.Point, label string) (ui.Point, bool) {
	for i := 0; i < 20; i++ {
		if r, ok := tt.Find(label); ok && r.H > 0 {
			if r.Y >= 380 && r.Y+r.H <= 775 {
				return r.Center(), true
			}
			dy := float32(200)
			if r.Y < 380 {
				dy = -200
			}
			tt.Scroll(pt, 0, dy)
			tt.Frame()
			continue
		}
		tt.Scroll(pt, 0, 200)
		tt.Frame()
	}
	return ui.Point{}, false
}

func sampleAAPLDetail(langCode string) market.StockDetail {
	isEn := langCode == "en"
	name := "苹果公司"
	sector := "电子科技"
	industry := "电信设备"
	addr := "美国加州库比蒂诺"
	desc := "Apple Inc. designs, manufactures, and markets smartphones, personal computers, tablets, wearables, and accessories worldwide with recurring services and hardware ecosystems across consumer and enterprise segments."
	if isEn {
		name = "Apple Inc."
		sector = "Electronic Technology"
		industry = "Telecommunications Equipment"
		addr = "Cupertino, CA, USA"
	}
	return market.StockDetail{
		Symbol:   "AAPL.US",
		Market:   "US",
		Language: langCode,
		Sources:  []string{"longbridge"},
		Profile: &market.StockProfileInfo{
			Name:        name,
			CompanyName: "Apple Inc.",
			Exchange:    "NASDAQ",
			Currency:    "USD",
			Sector:      sector,
			Industry:    industry,
			Website:     "https://www.apple.com",
			Employees:   167_000,
			Founded:     "1976",
			ListingDate: "1980-12-12",
			Address:     addr,
			Description: desc,
		},
		Stats: &market.StockKeyStats{
			MarketCap:         sdFloat(4.92e12),
			PETTM:             sdFloat(38.04),
			PB:                sdFloat(45.10),
			EPSTTM:            sdFloat(9.01),
			DividendYieldTTM:  sdFloat(0.32),
			DividendPerShare:  sdFloat(1.06),
			PayoutRatioTTM:    sdFloat(11.81),
			CirculatingShares: 14_510_000_000,
			TurnoverRate:      sdFloat(0.39),
			NextEarningsDate:  "2026-12-28",
		},
		Dividends: &market.StockDividendInfo{
			YieldTTM:       sdFloat(0.31),
			PayoutRatioTTM: sdFloat(11.81),
			LatestAmount:   sdFloat(0.27),
			Currency:       "USD",
			LastExDate:     "2026-11-12",
			LastPayDate:    "2026-11-16",
			History: []market.StockDividendHistory{
				{Desc: "Cash Div USD 0.27", Amount: sdFloat(0.27), Currency: "USD", ExDate: "2026-11-12", PaymentDate: "2026-11-16"},
				{Desc: "Cash Div USD 0.26", Amount: sdFloat(0.26), Currency: "USD", ExDate: "2026-08-10", PaymentDate: "2026-08-14"},
			},
		},
		Earnings: &market.StockEarningsInfo{
			NextDate: "2026-12-28",
			Points: []market.StockEarningsItem{
				{Label: "Q1 '26", FiscalYear: 2026, Actual: sdFloat(2.40), Estimate: sdFloat(2.35), Released: true},
				{Label: "Q2 '26", FiscalYear: 2026, Actual: sdFloat(1.98), Estimate: sdFloat(1.92), Released: true},
				{Label: "Q3 '26", FiscalYear: 2026, Actual: sdFloat(2.05), Estimate: sdFloat(1.99), Released: true},
				{Label: "Q4 '26", FiscalYear: 2026, Actual: sdFloat(2.12), Estimate: sdFloat(2.04), Released: true},
				{Label: "Q1 '27", FiscalYear: 2027, Estimate: sdFloat(2.90), Released: false},
			},
		},
		Financials: &market.StockFinancialsInfo{
			Currency: "USD",
			Annual: market.StockFinancialStatementSet{
				Income: []market.StockIncomePoint{
					{Label: "'23", Revenue: sdFloat(383e9), NetIncome: sdFloat(97e9), NetMargin: sdFloat(25.3)},
					{Label: "'24", Revenue: sdFloat(391e9), NetIncome: sdFloat(94e9), NetMargin: sdFloat(24.0)},
					{Label: "'25", Revenue: sdFloat(416e9), NetIncome: sdFloat(109e9), NetMargin: sdFloat(26.2)},
					{Label: "'26", Revenue: sdFloat(452e9), NetIncome: sdFloat(121e9), NetMargin: sdFloat(26.8)},
				},
				Balance: []market.StockBalancePoint{
					{Label: "'25", Assets: sdFloat(352e9), Liabilities: sdFloat(290e9), DebtRatio: sdFloat(82.4)},
					{Label: "'26", Assets: sdFloat(374e9), Liabilities: sdFloat(296e9), DebtRatio: sdFloat(79.1)},
				},
				CashFlow: []market.StockCashFlowPoint{
					{Label: "'25", Operating: sdFloat(118e9), FreeCF: sdFloat(108e9)},
					{Label: "'26", Operating: sdFloat(129e9), FreeCF: sdFloat(117e9)},
				},
			},
			Quarterly: market.StockFinancialStatementSet{
				Income: []market.StockIncomePoint{
					{Label: "Q3 '26", Revenue: sdFloat(101e9), NetIncome: sdFloat(26e9), NetMargin: sdFloat(25.7)},
					{Label: "Q4 '26", Revenue: sdFloat(112e9), NetIncome: sdFloat(30e9), NetMargin: sdFloat(26.8)},
				},
			},
		},
		Ratings: &market.StockAnalystRating{
			StrongBuy:  18,
			Buy:        14,
			Hold:       8,
			Under:      1,
			Sell:       1,
			Total:      42,
			Recommend:  "buy",
			TargetMean: sdFloat(349.60),
			TargetHigh: sdFloat(390.00),
			TargetLow:  sdFloat(260.00),
			Currency:   "USD",
		},
		Options: &market.StockOptionsSummary{
			TotalCallVolume:       620_000,
			TotalPutVolume:        485_000,
			TotalCallOpenInterest: 1_950_000,
			TotalPutOpenInterest:  1_420_000,
			PutCallVolumeRatio:    sdFloat(0.78),
			PutCallOIRatio:        sdFloat(0.73),
			ByExpiry: []market.StockOptionExpiryRow{
				{Expiry: "2026-12-14", CallVolume: 71_000, PutVolume: 64_000, CallOpenInterest: 180_000, PutOpenInterest: 150_000},
				{Expiry: "2026-12-21", CallVolume: 88_000, PutVolume: 155_000, CallOpenInterest: 360_000, PutOpenInterest: 280_000},
				{Expiry: "2026-12-28", CallVolume: 38_000, PutVolume: 41_000, CallOpenInterest: 590_000, PutOpenInterest: 450_000},
			},
		},
		Topics: []market.StockTopicItem{
			{ID: "t1", Title: "Apple Q1 outlook beats expectations", URL: "https://example.com/t1", PublishedAt: time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC).Unix(), LikesCount: 24, CommentsCount: 5},
			{ID: "t2", Title: "Services revenue growth overview", URL: "https://example.com/t2", PublishedAt: time.Date(2026, 12, 11, 8, 0, 0, 0, time.UTC).Unix(), LikesCount: 12, CommentsCount: 2},
		},
	}
}

func setupHubStockTestApp(t *testing.T, srv *httptest.Server, sym string) (*application, func()) {
	t.Helper()
	a := yahooApp(sym, "1d", 86_400_000)
	a.set.HubOff = false
	a.set.Watch = []string{sym}
	a.set.Chart.WatchDetailH = 520
	a.quotes[sym] = market.Ticker{Symbol: sym, Open: 335, Last: 338.65}
	a.hubResolver = market.NewLongbridgeResolver(market.LongbridgeResolverConfig{
		LocalURL:      srv.URL,
		LocalToken:    "tok",
		LocalTokenSet: true,
	}, nil)
	fixedNow := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	a.stockDetail.now = func() time.Time { return fixedNow }
	a.newsNow = func() time.Time { return fixedNow }

	var spawned, posted []func()
	a.spawn = func(f func()) { spawned = append(spawned, f) }
	a.post = func(f func()) { posted = append(posted, f) }

	return a, func() {
		for len(spawned) > 0 || len(posted) > 0 {
			for len(spawned) > 0 {
				f := spawned[0]
				spawned = spawned[1:]
				f()
			}
			for len(posted) > 0 {
				f := posted[0]
				posted = posted[1:]
				f()
			}
		}
	}
}

func countDistinctColorsInRegion(img *image.RGBA, x0, y0, x1, y1 int) int {
	b := img.Bounds()
	x0 = max(b.Min.X, min(b.Max.X, x0))
	y0 = max(b.Min.Y, min(b.Max.Y, y0))
	x1 = max(b.Min.X, min(b.Max.X, x1))
	y1 = max(b.Min.Y, min(b.Max.Y, y1))
	seen := make(map[uint32]struct{}, 64)
	for y := y0; y < y1; y += 2 {
		for x := x0; x < x1; x += 2 {
			c := img.RGBAAt(x, y)
			key := uint32(c.R)<<16 | uint32(c.G)<<8 | uint32(c.B)
			seen[key] = struct{}{}
			if len(seen) > 32 {
				return len(seen)
			}
		}
	}
	return len(seen)
}

func TestWatchStockDetailUSFull(t *testing.T) {
	lang.Set("")
	t.Cleanup(func() { lang.Set("") })

	fixedNow := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	aaplCandles := makeTestDailyCandles(338.65, 820, fixedNow)
	spyCandles := makeTestDailyCandles(590.0, 290, fixedNow)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/meta":
			fmt.Fprint(w, `{"ready":true,"status":"connected"}`)
		case "/v1/stock-detail":
			langCode := r.URL.Query().Get("lang")
			if langCode == "" {
				langCode = "zh-CN"
			}
			_ = json.NewEncoder(w).Encode(sampleAAPLDetail(langCode))
		case "/v1/news":
			fmt.Fprintf(w, `{"items":[{"id":"n1","title":"iPhone supply chain recovers ahead of schedule","url":"https://example.com/n1","publishedAt":%d}]}`,
				fixedNow.Add(-5*time.Hour).Unix())
		case "/v1/kline":
			sym := r.URL.Query().Get("symbol")
			candles := aaplCandles
			if strings.Contains(sym, "SPY") {
				candles = spyCandles
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"candles": candles, "fresh": true, "source": "upstream"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	a, drain := setupHubStockTestApp(t, srv, "US:AAPL")
	tt := newTester(a, true)
	drain()
	tt.Frame()
	tt.Frame()

	for _, want := range []string{
		"Apple Inc. · NASDAQ",
		"电子科技 · 电信设备",
		"成交量",
		"平均交易量 (30天)",
		"新闻",
		"关键统计",
		"下一份财报",
		"16天后",
		"4.92 T",
		"0.32%",
		"EPS",
		"股利",
		"11.81%",
		"财务",
		"损益表",
		"表现",
		"季节性",
		"2026",
		"2025",
		"技术指标",
		"分析师评级",
		"1年价格目标",
		"349.60",
		"按到期日划分的期权交易量",
		"到期日期权未平仓合约",
		"浏览社区帖子 (2) ›",
		"概览",
		"apple.com ↗",
	} {
		if !tt.HasText(want) {
			t.Fatalf("missing zh-CN detail text %q in %v", want, tt.Texts())
		}
	}

	// Verify painted pixels inside the visible detail panel container in dark mode.
	box, ok := tt.Find("关键统计")
	if !ok {
		t.Fatal("missing detail box anchor")
	}
	imgDark := tt.Image()
	scale := int(math.Round(float64(imgDark.Bounds().Dx()) / 1400))
	if scale < 1 {
		scale = 1
	}
	if n := countDistinctColorsInRegion(imgDark, int(box.X)*scale, int(box.Y)*scale-80, int(box.X+220)*scale, int(box.Y+40)*scale); n < 3 {
		t.Fatalf("expected non-uniform painted pixels in detail area, got %d distinct colors", n)
	}

	// Interactive Financials statement + period switches.
	scrollPt := testPoint(box.X+40, 520)
	p, visible := scrollDetailTo(tt, scrollPt, "资产负债表")
	if !visible {
		t.Fatal("could not scroll the balance sheet tab into view")
	}
	tt.Press(p, 0)
	q := a.quotes[a.symbol]
	q.Last = 340
	a.quotes[a.symbol] = q
	a.publishUI()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("(+2.82%)") {
		t.Fatal("analyst target upside did not update while the financial tab was pressed")
	}
	tt.Release(p)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("总资产") || !tt.HasText("资产负债率 %") {
		t.Fatalf("expected balance sheet legend, got %v", tt.Texts())
	}
	scrollDetailClick(t, tt, scrollPt, "现金流量表")
	if !tt.HasText("经营现金流") || !tt.HasText("自由现金流") {
		t.Fatalf("expected cash flow legend, got %v", tt.Texts())
	}
	scrollDetailClick(t, tt, scrollPt, "季度")
	if !tt.HasText("收入") {
		t.Fatalf("expected fallback to quarterly income statement, got %v", tt.Texts())
	}

	// Expand EPS -> Dividends -> Financials -> Ratings -> Topics -> Profile description.
	scrollDetailClick(t, tt, scrollPt, "更多信息")
	if !tt.HasText("2.40 / 2.35") {
		t.Fatalf("expected expanded EPS table")
	}
	scrollDetailClick(t, tt, scrollPt, "更多信息")
	if !tt.HasText("0.26 USD") {
		t.Fatalf("expected expanded dividend history in %v", tt.Texts())
	}
	scrollDetailClick(t, tt, scrollPt, "更多财务数据")
	if !tt.HasText("Q4 '26") {
		t.Fatalf("expected expanded quarterly label Q4 '26")
	}
	scrollDetailClick(t, tt, scrollPt, "查看预测")
	if !tt.HasText("共 42 位分析师") || !tt.HasText("390.00") {
		t.Fatalf("expected expanded analyst forecast details")
	}
	scrollDetailClick(t, tt, scrollPt, "浏览社区帖子 (2) ›")
	if !tt.HasText("Services revenue growth overview") {
		t.Fatalf("expected expanded community topic item")
	}
	scrollDetailClick(t, tt, scrollPt, "展开")
	if tt.HasText("展开") || !tt.HasText("收起") {
		t.Fatalf("expected expanded overview collapse toggle")
	}

	// Switch to Light mode + English language: ensure translations show cleanly and zero Han runes appear.
	tt.SetDark(false)
	lang.Set("en")
	a.publishUI()
	tt.Frame()
	drain()
	tt.Frame()
	tt.Frame()

	for _, want := range []string{
		"Key stats",
		"Dividends",
		"Financials",
		"Performance",
		"Seasonality",
		"Technicals",
		"Analyst ratings",
		"Profile",
	} {
		if !tt.HasText(want) {
			t.Fatalf("missing English detail text %q", want)
		}
	}
	for _, s := range tt.Texts() {
		if han(s) {
			t.Fatalf("English mode leaked Chinese text in detail view: %q", s)
		}
	}

	// Clicking "More events ›" navigates straight to the News tab and triggers /v1/news.
	scrollDetailClick(t, tt, scrollPt, "More events ›")
	drain()
	tt.Frame()
	tt.Frame()
	if a.detailTab != detailTabNews {
		t.Fatalf("detailTab = %v, want detailTabNews", a.detailTab)
	}
	if !tt.HasText("iPhone supply chain recovers ahead of schedule") {
		t.Fatalf("expected /v1/news item after clicking More events, got %v", tt.Texts())
	}
}

func TestWatchStockDetailHKAndCN(t *testing.T) {
	lang.Set("")
	t.Cleanup(func() { lang.Set("") })

	fixedNow := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	candles := makeTestDailyCandles(1500.0, 290, fixedNow)

	for _, tc := range []struct {
		sym    string
		detail market.StockDetail
		wants  []string
	}{
		{
			sym: "HKEX:00700",
			detail: market.StockDetail{
				Symbol:   "700.HK",
				Market:   "HK",
				Language: "zh-CN",
				Sources:  []string{"longbridge"},
				Profile: &market.StockProfileInfo{
					Name: "腾讯控股", Exchange: "SEHK", Currency: "HKD", Sector: "科技",
				},
				Stats: &market.StockKeyStats{
					MarketCap: sdFloat(3.8e12), PETTM: sdFloat(19.5), PB: sdFloat(3.9), EPSTTM: sdFloat(21.4), DividendPerShare: sdFloat(3.40),
				},
				Dividends: &market.StockDividendInfo{
					PayoutRatioTTM: sdFloat(15.89), LatestAmount: sdFloat(3.40), Currency: "HKD",
				},
			},
			wants: []string{"腾讯控股", "19.50", "3.40 HKD", "15.89%"},
		},
		{
			sym: "SSE:600519",
			detail: market.StockDetail{
				Symbol:   "600519.SH",
				Market:   "CN",
				Language: "zh-CN",
				Sources:  []string{"longbridge", "eastmoney"},
				Profile: &market.StockProfileInfo{
					Name: "贵州茅台", Exchange: "SSE", Currency: "CNY", Sector: "食品饮料",
				},
				Stats: &market.StockKeyStats{
					MarketCap: sdFloat(1.9e12), PETTM: sdFloat(22.1), PB: sdFloat(7.8), EPSTTM: sdFloat(68.2), NextEarningsDate: "2027-03-31",
				},
				Financials: &market.StockFinancialsInfo{
					Currency: "CNY",
					Annual: market.StockFinancialStatementSet{
						Income: []market.StockIncomePoint{{Label: "'25", Revenue: sdFloat(174e9), NetIncome: sdFloat(86e9)}},
					},
				},
				Ratings: &market.StockAnalystRating{StrongBuy: 20, Buy: 5, Total: 25, Recommend: "strong_buy", TargetMean: sdFloat(1820)},
			},
			wants: []string{"贵州茅台", "22.10", "7.80", "强烈买入", "1820.00"},
		},
	} {
		t.Run(tc.sym, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/v1/meta":
					fmt.Fprint(w, `{"ready":true,"status":"connected"}`)
				case "/v1/stock-detail":
					_ = json.NewEncoder(w).Encode(tc.detail)
				case "/v1/news":
					fmt.Fprint(w, `{"items":[]}`)
				case "/v1/kline":
					_ = json.NewEncoder(w).Encode(map[string]any{"candles": candles, "fresh": true, "source": "upstream"})
				default:
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer srv.Close()

			a, drain := setupHubStockTestApp(t, srv, tc.sym)
			tt := newTester(a, true)
			drain()
			tt.Frame()
			tt.Frame()

			for _, w := range tc.wants {
				if !tt.HasText(w) {
					t.Fatalf("%s missing text %q in %v", tc.sym, w, tt.Texts())
				}
			}
			if tt.HasText("按到期日划分的期权交易量") {
				t.Fatalf("%s unexpectedly showed US options section", tc.sym)
			}
		})
	}
}

func TestWatchStockDetailLegacyHubFallback(t *testing.T) {
	lang.Set("")
	t.Cleanup(func() { lang.Set("") })

	fixedNow := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	candles := makeTestDailyCandles(210.0, 290, fixedNow)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/meta":
			fmt.Fprint(w, `{"ready":true,"status":"connected"}`)
		case "/v1/stock-detail":
			w.WriteHeader(http.StatusNotFound)
		case "/v1/static":
			fmt.Fprint(w, `{"items":[{"symbol":"NVDA.US","nameCn":"英伟达","exchange":"NASDAQ","currency":"USD","totalShares":24500000000,"epsTtm":2.95,"dividendYield":0.04}]}`)
		case "/v1/calc-indexes":
			fmt.Fprint(w, `{"items":[{"symbol":"NVDA.US","totalMarketValue":3450000000000,"peTtmRatio":48.20,"pbRatio":35.10,"dividendRatioTtm":0.03}]}`)
		case "/v1/news":
			fmt.Fprint(w, `{"items":[]}`)
		case "/v1/kline":
			_ = json.NewEncoder(w).Encode(map[string]any{"candles": candles, "fresh": true, "source": "upstream"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	a, drain := setupHubStockTestApp(t, srv, "US:NVDA")
	tt := newTester(a, true)
	drain()
	tt.Frame()
	tt.Frame()

	for _, want := range []string{"英伟达", "48.20", "3.45 T", "表现", "技术指标", "基本面数据仅展示基础行情摘要（远端 Hub 暂未升级扩展接口）"} {
		if !tt.HasText(want) {
			t.Fatalf("legacy fallback missing %q in %v", want, tt.Texts())
		}
	}
}

func TestWatchStockDetailHiddenForCryptoAndIndex(t *testing.T) {
	for _, tc := range []struct {
		name  string
		build func() *application
	}{
		{
			name: "crypto",
			build: func() *application {
				a := testApp()
				a.set.HubOff = false
				return a
			},
		},
		{
			name: "future",
			build: func() *application {
				a := yahooApp("CME:NQ", "1d", 86_400_000)
				a.set.HubOff = false
				return a
			},
		},
		{
			name: "index",
			build: func() *application {
				a := yahooApp("SSE:000300", "1d", 86_400_000)
				a.set.HubOff = false
				return a
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var spawned atomic.Int32
			a := tc.build()
			a.set.Watch = []string{a.symbol}
			a.spawn = func(func()) { spawned.Add(1) }
			if a.stockDetailAvailable(a.symbol) {
				t.Fatalf("%s unexpectedly reported stockDetailAvailable=true", a.symbol)
			}
			tt := newTester(a, true)
			tt.Frame()
			tt.Frame()
			if tt.HasText("关键统计") || tt.HasText("分析师评级") {
				t.Fatalf("%s unexpectedly rendered stock detail sections", a.symbol)
			}
			beforeDirect := spawned.Load()
			a.askStockDetail(a.symbol, true)
			if spawned.Load() != beforeDirect {
				t.Fatalf("%s askStockDetail spawned %d tasks, want 0", a.symbol, spawned.Load()-beforeDirect)
			}
			if len(a.stockDetail.entries) != 0 {
				t.Fatalf("%s unexpectedly populated stockDetail.entries: %v", a.symbol, a.stockDetail.entries)
			}
			if tc.name != "crypto" && spawned.Load() != 0 {
				t.Fatalf("%s spawned %d background tasks, want 0", a.symbol, spawned.Load())
			}
		})
	}
}
