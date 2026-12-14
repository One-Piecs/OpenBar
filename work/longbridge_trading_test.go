package main

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode"

	"candle/lang"
	"candle/market"
	"candle/pine"
	"candle/trading"
)

type lbToolbarFakeAPI struct {
	fakeTradingAPI
	sent    []string
	places  []trading.OrderRequest
	SL, TP  string
	cancels []trading.Order
	closed  []trading.Position
}

func (f *lbToolbarFakeAPI) PlaceEntry(_ context.Context, r trading.OrderRequest, sl, tp string) (trading.EntryResult, error) {
	f.places = append(f.places, r)
	f.SL, f.TP = sl, tp
	f.sent = append(f.sent, "entry "+r.Side+" "+r.Amount+" sl="+sl+" tp="+tp)
	return trading.EntryResult{Order: trading.Order{ID: "lb-entry-1", ClientID: r.ClientID, Symbol: r.Symbol, Side: r.Side, Type: r.Type, Amount: r.Amount, Price: r.Price, StopLoss: sl, TakeProfit: tp}}, nil
}

func (f *lbToolbarFakeAPI) Cancel(_ context.Context, o trading.Order) error {
	f.cancels = append(f.cancels, o)
	f.sent = append(f.sent, "cancel "+o.ID)
	var kept []trading.Order
	for _, existing := range f.orders {
		if existing.ID != o.ID {
			kept = append(kept, existing)
		}
	}
	f.orders = kept
	return nil
}

func (f *lbToolbarFakeAPI) Close(_ context.Context, p trading.Position) (trading.Order, error) {
	f.closed = append(f.closed, p)
	f.sent = append(f.sent, "close "+p.Symbol)
	f.positions = nil
	return trading.Order{ID: "lb-close-1", Symbol: p.Symbol, Side: "sell", Type: "market", Amount: p.Amount, Status: "new"}, nil
}

func (f *lbToolbarFakeAPI) ReplaceProtection(context.Context, trading.Position, []trading.Order, string, string) ([]trading.Order, error) {
	return nil, nil
}

func (f *lbToolbarFakeAPI) ProtectWithClientIDs(context.Context, trading.Position, string, string, string, string) ([]trading.Order, error) {
	return nil, nil
}

func openOfflineChart(a *application, symbol, interval string, closePx float64) {
	prev := a.spawn
	a.spawn = func(func()) {}
	a.open(symbol, interval)
	a.spawn = prev
	a.loading, a.bars, a.atStart, a.stream = false, fakeBars(50, 3_600_000), true, live
	for i := range a.bars {
		a.bars[i].C = closePx
	}
	a.quotes[symbol] = market.Ticker{Symbol: symbol, Last: closePx}
}

func TestLongbridgeExchangeDialogConfigAndOAuth(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	a := testApp()
	a.spawn = func(fn func()) { fn() }
	var logoutCalls int
	a.trading.lbOAuth.authorizeFn = func(_ context.Context, opts trading.LongbridgeOAuthOptions) (string, error) {
		const cid = "lb-cid-1"
		tokPath, err := trading.LongbridgeOAuthTokenPath(cid)
		if err != nil {
			return "", err
		}
		if err := os.MkdirAll(filepath.Dir(tokPath), 0o700); err != nil {
			return "", err
		}
		if err := os.WriteFile(tokPath, []byte(`{"access_token":"ap_tok","expires_at":4102444800}`), 0o600); err != nil {
			return "", err
		}
		if opts.OnOpenURL != nil {
			opts.OnOpenURL("https://openapi.longbridge.com/oauth2/authorize?client_id=" + cid)
		}
		return cid, nil
	}
	a.trading.lbOAuth.logoutFn = func(_ context.Context, opts trading.LongbridgeOAuthOptions) error {
		logoutCalls++
		if tokPath, err := trading.LongbridgeOAuthTokenPath(opts.ClientID); err == nil {
			if rmErr := os.Remove(tokPath); rmErr != nil && !os.IsNotExist(rmErr) {
				return rmErr
			}
		}
		return nil
	}

	tt := newTester(a, true)
	hasText := func(want string) bool {
		for _, txt := range tt.Texts() {
			if txt == want {
				return true
			}
		}
		return false
	}
	click(t, tt, "工具")
	click(t, tt, "交易所 API")

	// Select Longbridge; Market must lock to Stock and Demo to true.
	click(t, tt, "Longbridge")
	tt.Frame()
	if a.trading.Config.Exchange != trading.Longbridge || a.trading.Config.Market != trading.Stock || !a.trading.Config.Demo {
		t.Fatalf("unexpected Longbridge default config: %+v", a.trading.Config)
	}
	if a.trading.Symbol != "AAPL.US" {
		t.Fatalf("default symbol = %q, want AAPL.US", a.trading.Symbol)
	}

	// Reject us_ key on save.
	a.trading.Config.APIKey = "us_live_key"
	a.trading.Config.Secret = "sec"
	a.trading.Config.Passphrase = "tok"
	click(t, tt, "保存账户配置")
	tt.Frame()
	if len(a.trading.Profiles) != 0 || !strings.Contains(a.trading.Message, "US accounts") {
		t.Fatalf("expected us_ key rejection, profiles=%d msg=%q", len(a.trading.Profiles), a.trading.Message)
	}

	// Switch to OAuth mode, authorize, verify saved profile, then logout.
	click(t, tt, "OAuth 登录")
	tt.Frame()
	click(t, tt, "登录长桥 OAuth")
	tt.Frame()
	if a.trading.Config.OAuthClientID != "lb-cid-1" || a.trading.Config.LongbridgeAuthMode() != "oauth" {
		t.Fatalf("OAuth login did not populate config: %+v", a.trading.Config)
	}
	if len(a.trading.Profiles) != 1 {
		t.Fatalf("OAuth login did not persist profile: %+v", a.trading.Profiles)
	}
	if !hasText("已授权") || hasText("未授权") {
		t.Fatalf("expected authorized UI status after OAuth login, texts=%v", tt.Texts())
	}

	// Switching endpoint between global and CN must preserve OAuth authorization status.
	click(t, tt, "中国大陆")
	tt.Frame()
	if a.trading.Config.Region != "cn" || a.trading.Config.OAuthClientID != "lb-cid-1" || !trading.HasLongbridgeOAuthToken("lb-cid-1") {
		t.Fatalf("switching region broke OAuth state: %+v hasToken=%v", a.trading.Config, trading.HasLongbridgeOAuthToken("lb-cid-1"))
	}
	if !hasText("已授权") || hasText("未授权") {
		t.Fatalf("expected authorized UI status after switching to CN, texts=%v", tt.Texts())
	}
	click(t, tt, "保存账户配置")
	tt.Frame()
	if len(a.trading.Profiles) != 1 || a.trading.Profiles[0].Region != "cn" || a.trading.Profiles[0].OAuthClientID != "lb-cid-1" {
		t.Fatalf("saving switched region did not preserve OAuth profile: %+v", a.trading.Profiles)
	}
	click(t, tt, "国际")
	tt.Frame()
	if a.trading.Config.Region != "" || a.trading.Config.OAuthClientID != "lb-cid-1" || !hasText("已授权") || hasText("未授权") {
		t.Fatalf("switching back to global lost OAuth authorization: %+v texts=%v", a.trading.Config, tt.Texts())
	}

	// Switching away to Binance must reset Market away from Stock, and switching back must re-select the saved OAuth profile.
	click(t, tt, "Binance")
	tt.Frame()
	if a.trading.Config.Exchange != trading.Binance || a.trading.Config.Market != trading.Spot {
		t.Fatalf("switching away from Longbridge kept invalid market: %+v", a.trading.Config)
	}
	click(t, tt, "Longbridge")
	tt.Frame()
	if a.trading.Config.LongbridgeAuthMode() != "oauth" || a.trading.Config.OAuthClientID != "lb-cid-1" || a.trading.Config.Region != "cn" || !hasText("已授权") {
		t.Fatalf("switching back to Longbridge did not restore saved OAuth profile: %+v texts=%v", a.trading.Config, tt.Texts())
	}

	click(t, tt, "退出 OAuth 授权")
	tt.Frame()
	if logoutCalls != 1 || trading.HasLongbridgeOAuthToken("lb-cid-1") || !hasText("未授权") {
		t.Fatalf("logout failed: calls=%d hasToken=%v texts=%v", logoutCalls, trading.HasLongbridgeOAuthToken("lb-cid-1"), tt.Texts())
	}
}

func TestLongbridgeManualToolbarUSAndHK(t *testing.T) {
	a := testApp()
	a.spawn = func(fn func()) { fn() }
	a.realTrade.schedule = func(context.Context, func()) {}
	f := &lbToolbarFakeAPI{
		fakeTradingAPI: fakeTradingAPI{
			balances: []trading.Balance{
				{Asset: "USD", Free: "1000", Total: "1000"},
				{Asset: "HKD", Free: "20000", Total: "20000"},
				{Asset: "CNH", Free: "50000", Total: "50000"},
			},
			positions: []trading.Position{
				{Symbol: "AAPL.US", Side: "long", Amount: "4", EntryPrice: "140", PositionSide: "net", Leverage: "1"},
			},
			orders: []trading.Order{
				{ID: "att-sl-1", Symbol: "AAPL.US", Side: "sell", Type: "stop_loss", Amount: "4", TriggerPrice: "130", StopLoss: "130", PositionSide: "net", ReduceOnly: true, Algo: true, Attached: true, Status: "new"},
			},
		},
	}
	a.trading.makeClient = func(trading.Config, *http.Client) (tradingAPI, error) { return f, nil }
	cfg := trading.Config{
		ID: "lb-api", Name: "Longbridge 模拟", Default: true,
		Exchange: trading.Longbridge, Market: trading.Stock, Demo: true,
		APIKey: "ap_k", Secret: "ap_s", Passphrase: "ap_t",
	}
	a.trading.Profiles = []trading.Config{cfg}

	// Open US:AAPL chart with closing price 150.
	openOfflineChart(a, "US:AAPL", "1h", 150)

	tt := newTester(a, true)
	a.toggleRealTrading()
	tt.Frame()
	tt.Frame()

	s := &a.realTrade
	if s.Symbol != "AAPL.US" || s.MappingErr != "" {
		t.Fatalf("US symbol mapping = %q err=%q", s.Symbol, s.MappingErr)
	}
	if got := a.realLeverageText(); got != "1x" {
		t.Fatalf("leverage text = %q, want 1x", got)
	}
	// Enriched mark price & PnL from live US:AAPL quote (150 - 140) * 4 = 40.
	if len(s.Positions) != 1 || s.Positions[0].MarkPrice != "150" || s.Positions[0].UnrealizedPnL != "40.00" {
		t.Fatalf("enriched position = %+v", s.Positions)
	}
	// 50% of 1000 USD at 150 = 3.333 -> floored to 3 whole shares!
	amt, note := a.realOrderAmount("buy", "")
	if amt != "3" || !strings.Contains(note, "USD") {
		t.Fatalf("percent stock sizing = (%q, %q)", amt, note)
	}

	// Manual entry with SL/TP preset submits whole shares and stops.
	s.SL, s.TP = "135", "180"
	a.set.OrderConfirm.SkipAll = true
	click(t, tt, "买入")
	tt.Frame()
	if len(f.places) != 1 || f.places[0].Symbol != "AAPL.US" || f.places[0].Amount != "3" || f.SL != "135" || f.TP != "180" {
		t.Fatalf("entry submission = places:%+v sl:%q tp:%q", f.places, f.SL, f.TP)
	}

	// Close on Longbridge cancels open protective order BEFORE closing the stock position.
	f.positions = []trading.Position{{Symbol: "AAPL.US", Side: "long", Amount: "4", EntryPrice: "140", MarkPrice: "150", PositionSide: "net", Leverage: "1"}}
	s.Positions = f.positions
	s.Orders = f.orders
	s.Updated = time.Now()
	a.reviewRealPositionUI("close", s.Positions[0])
	tt.Frame()
	if len(f.sent) < 3 || f.sent[len(f.sent)-2] != "cancel att-sl-1" || f.sent[len(f.sent)-1] != "close AAPL.US" {
		t.Fatalf("expected cancel before close, got sequence: %v", f.sent)
	}

	// Switch to HK stock HKEX:00700 -> maps to 700.HK and formats HK$.
	openOfflineChart(a, "HKEX:00700", "1h", 400)
	a.syncRealIdentity()
	a.refreshRealTrading(false)
	tt.Frame()
	if s.Symbol != "700.HK" || a.realQuote() != "HKD" || a.realMoneyShort() != "HK$20,000" {
		t.Fatalf("HK mapping/currency = sym:%q quote:%q short:%q", s.Symbol, a.realQuote(), a.realMoneyShort())
	}

	// Switch to A-share SSE:600519 -> maps to 600519.SH and formats ¥.
	openOfflineChart(a, "SSE:600519", "1h", 1500)
	a.syncRealIdentity()
	a.refreshRealTrading(false)
	tt.Frame()
	if s.Symbol != "600519.SH" || a.realQuote() != "CNH" || a.realMoneyShort() != "¥50,000" {
		t.Fatalf("CN mapping/currency = sym:%q quote:%q short:%q", s.Symbol, a.realQuote(), a.realMoneyShort())
	}

	// Non-stock / index charts must reject clearly.
	for _, badChart := range []string{"BTCUSDT", "US:^GSPC"} {
		openOfflineChart(a, badChart, "1h", 100)
		a.syncRealIdentity()
		if s.MappingErr == "" {
			t.Fatalf("expected mapping error for %q", badChart)
		}
	}
}

func TestLongbridgeStrategyAutoTrading(t *testing.T) {
	a := testApp()
	a.spawn = func(fn func()) { fn() }
	a.realTrade.schedule = func(context.Context, func()) {}
	f := &lbToolbarFakeAPI{
		fakeTradingAPI: fakeTradingAPI{
			balances: []trading.Balance{{Asset: "USD", Free: "1000", Total: "1000"}},
		},
	}
	a.trading.makeClient = func(trading.Config, *http.Client) (tradingAPI, error) { return f, nil }

	cfg := trading.Config{
		ID: "lb-auto", Name: "Longbridge Auto", Default: true,
		Exchange: trading.Longbridge, Market: trading.Stock, Demo: true,
		APIKey: "ap_k", Secret: "ap_s", Passphrase: "ap_t",
	}
	a.trading.Profiles = []trading.Config{cfg}
	openOfflineChart(a, "US:NVDA", "1h", 100)
	a.addIndicator(kindOfMust(t, "strat_ma_cross"))
	a.set.AutoTrade.IndID = a.indicators[0].ID
	a.set.AutoTrade.SizeMode = "percent"
	a.set.AutoTrade.SizePct = 0.5
	a.set.AutoTrade.AllowShort = true

	// Open real trading toolbar and arm auto trade on US:NVDA.
	a.toggleRealTrading()
	a.realTrade.Balances = f.balances
	a.realTrade.Updated = time.Now()
	st := a.autoAccountStateFor(cfg)
	st.Balances = f.balances
	st.Updated = time.Now()

	a.armAutoTrade()
	at := a.autoState()
	if !at.On || at.Error != "" || at.Native != "NVDA.US" {
		t.Fatalf("armAutoTrade failed: on=%v err=%q native=%q", at.On, at.Error, at.Native)
	}

	// Short signal rejected cleanly even when AllowShort=true.
	a.autoEntry(at, pine.StrategySignal{Time: 1000, Kind: "entry", ID: "S1", Side: -1, Price: 100})
	if len(f.places) != 0 || !strings.Contains(at.Error, "做空") {
		t.Fatalf("short entry should be rejected on stock account: places=%d err=%q", len(f.places), at.Error)
	}

	// Long entry sizes 50% of 1000 USD at price 100 -> 5 whole shares.
	a.autoEntry(at, pine.StrategySignal{Time: 2000, Kind: "entry", ID: "L1", Side: 1, Price: 100, SL: 90, TP: 120})
	if len(f.places) != 1 || f.places[0].Symbol != "NVDA.US" || f.places[0].Amount != "5" || f.SL != "90" || f.TP != "120" {
		t.Fatalf("auto long entry = places:%+v sl:%q tp:%q err=%q", f.places, f.SL, f.TP, at.Error)
	}

	// Exit cancels old protection order before closing NVDA.US position.
	st.Positions = []trading.Position{{Symbol: "NVDA.US", Side: "long", Amount: "5", EntryPrice: "100", MarkPrice: "105", PositionSide: "net", Leverage: "1"}}
	st.Orders = []trading.Order{{ID: "att-nvda-sl", Symbol: "NVDA.US", Side: "sell", Type: "stop_loss", Amount: "5", TriggerPrice: "90", StopLoss: "90", PositionSide: "net", ReduceOnly: true, Algo: true, Attached: true}}
	a.autoExit(at, pine.StrategySignal{Time: 3000, Kind: "exit", ID: "Exit", Side: 1, Price: 105})
	if len(f.closed) != 1 || len(f.cancels) != 1 || f.cancels[0].ID != "att-nvda-sl" {
		t.Fatalf("auto exit = closed:%+v cancels:%+v err=%q", f.closed, f.cancels, at.Error)
	}

	// Uncertain write halts run and autoReconcileHalted clears halt via ClientID from Longbridge Remark.
	at.Halted = true
	at.HaltClientID = "obrecon123"
	at.HaltConfig = cfg
	at.HaltSymbol = "NVDA.US"
	at.HaltChecked = time.Time{}
	f.orders = []trading.Order{{ID: "lb-ord-recon", ClientID: "obrecon123", Symbol: "NVDA.US", Side: "buy", Amount: "5", Status: "filled"}}
	a.autoReconcileHalted()
	if at.Halted {
		t.Fatalf("expected halt cleared after Longbridge order reconciliation, err=%q", at.Error)
	}
}

func TestLongbridgeEnglishUIHasNoChinese(t *testing.T) {
	lang.Set("en")
	t.Cleanup(func() { lang.Set("") })

	a := testApp()
	a.spawn = func(fn func()) { fn() }
	a.realTrade.schedule = func(context.Context, func()) {}
	tt := newTester(a, true)

	assertNoHan := func(where string) {
		t.Helper()
		tt.Frame()
		tt.Frame()
		for _, text := range tt.Texts() {
			for _, r := range text {
				if unicode.Is(unicode.Han, r) {
					t.Errorf("%s contains Chinese text %q", where, text)
					break
				}
			}
		}
	}

	// 1. Exchange API dialog with Longbridge API Key + OAuth modes.
	a.openTrading()
	tt.Frame()
	click(t, tt, "Longbridge")
	assertNoHan("longbridge apikey dialog")
	click(t, tt, lang.T("OAuth 登录"))
	assertNoHan("longbridge oauth dialog")
	a.closeTrading()
	tt.Frame()

	// 2. Floating toolbar, chart overlays, report dialog, and auto-trading dialog.
	cfg := trading.Config{
		ID: "lb-en", Name: "LB Paper", Default: true,
		Exchange: trading.Longbridge, Market: trading.Stock, Demo: true,
		APIKey: "ap_k", Secret: "ap_s", Passphrase: "ap_t",
	}
	a.trading.Profiles = []trading.Config{cfg}
	openOfflineChart(a, "US:AAPL", "1h", 150)
	a.addIndicator(kindOfMust(t, "strat_ma_cross"))
	s := &a.realTrade
	s.On = true
	id, err := a.realIdentity()
	if err != nil {
		t.Fatal(err)
	}
	a.bindRealIdentity(id)
	s.Kind, s.SizeMode, s.SizePct = "market", "percent", 0.5
	s.Updated = time.Now()
	s.Balances = []trading.Balance{{Asset: "USD", Total: "10000", Free: "10000"}}
	s.Positions = []trading.Position{{Symbol: "AAPL.US", Side: "long", Amount: "10", EntryPrice: "145", MarkPrice: "150", UnrealizedPnL: "50", PositionSide: "net", Leverage: "1"}}
	s.Orders = []trading.Order{{ID: "att-1", Symbol: "AAPL.US", Side: "sell", Type: "stop_loss", Amount: "10", TriggerPrice: "135", StopLoss: "135", PositionSide: "net", ReduceOnly: true, Algo: true, Attached: true, Status: "new"}}
	assertNoHan("longbridge live bar")

	s.ReportOpen = true
	assertNoHan("longbridge report")
	s.ReportOpen = false

	a.set.AutoTrade.IndID = a.indicators[0].ID
	a.autoState().Dialog = true
	assertNoHan("longbridge auto dialog")
}
