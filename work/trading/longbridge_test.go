package trading

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestLongbridgeConfigValidation(t *testing.T) {
	validAPI := Config{
		Exchange:   Longbridge,
		Market:     Stock,
		Demo:       true,
		APIKey:     "app-key",
		Secret:     "app-secret",
		Passphrase: "access-token",
	}
	if err := validAPI.Validate(); err != nil {
		t.Fatalf("valid apikey config rejected: %v", err)
	}
	validOAuth := Config{
		Exchange:      Longbridge,
		Market:        Stock,
		Demo:          true,
		AuthMode:      "oauth",
		Region:        "cn",
		OAuthClientID: "client-123",
	}
	if err := validOAuth.Validate(); err != nil {
		t.Fatalf("valid oauth config rejected: %v", err)
	}

	cases := []struct {
		name string
		cfg  Config
	}{
		{
			name: "live disallowed",
			cfg:  Config{Exchange: Longbridge, Market: Stock, Demo: false, APIKey: "k", Secret: "s", Passphrase: "t"},
		},
		{
			name: "spot rejected",
			cfg:  Config{Exchange: Longbridge, Market: Spot, Demo: true, APIKey: "k", Secret: "s", Passphrase: "t"},
		},
		{
			name: "perpetual rejected",
			cfg:  Config{Exchange: Longbridge, Market: Perpetual, Demo: true, APIKey: "k", Secret: "s", Passphrase: "t"},
		},
		{
			name: "missing access token",
			cfg:  Config{Exchange: Longbridge, Market: Stock, Demo: true, APIKey: "k", Secret: "s"},
		},
		{
			name: "us prefixed app key rejected",
			cfg:  Config{Exchange: Longbridge, Market: Stock, Demo: true, APIKey: "us_key", Secret: "s", Passphrase: "t"},
		},
		{
			name: "us prefixed bearer token rejected",
			cfg:  Config{Exchange: Longbridge, Market: Stock, Demo: true, APIKey: "ap_k", Secret: "s", Passphrase: "Bearer US_token"},
		},
		{
			name: "oauth missing client id",
			cfg:  Config{Exchange: Longbridge, Market: Stock, Demo: true, AuthMode: "oauth"},
		},
		{
			name: "bad region",
			cfg:  Config{Exchange: Longbridge, Market: Stock, Demo: true, Region: "us", APIKey: "k", Secret: "s", Passphrase: "t"},
		},
		{
			name: "bitget account mode rejected on longbridge",
			cfg:  Config{Exchange: Longbridge, Market: Stock, Demo: true, AccountMode: "unified", APIKey: "k", Secret: "s", Passphrase: "t"},
		},
		{
			name: "longbridge fields rejected on binance",
			cfg:  Config{Exchange: Binance, Market: Spot, AuthMode: "oauth", APIKey: "k", Secret: "s"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.cfg.Validate(); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}
}

func TestLongbridgeSymbolAndOrderValidation(t *testing.T) {
	c, err := NewClient(Config{
		Exchange:   Longbridge,
		Market:     Stock,
		Demo:       true,
		APIKey:     "ap_key",
		Secret:     "ap_secret",
		Passphrase: "ap_token",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, sym := range []string{"AAPL.US", "BRK.B.US", "700.HK", "09988.HK", "600519.SH", "000001.SZ"} {
		if err := c.validateSymbol(sym); err != nil {
			t.Fatalf("symbol %q rejected: %v", sym, err)
		}
	}
	for _, bad := range []string{"BTCUSDT", "7203.T", "aapl.us", "US:AAPL", "AAPL"} {
		if err := c.validateSymbol(bad); err == nil {
			t.Fatalf("bad symbol %q accepted", bad)
		}
	}
	for _, bad := range []OrderRequest{
		{Symbol: "AAPL.US", Side: "buy", Type: "market", Amount: "1.5"},
		{Symbol: "AAPL.US", Side: "buy", Type: "market", Amount: "0"},
		{Symbol: "AAPL.US", Side: "buy", Type: "market", Amount: "10", MarginMode: "cross"},
		{Symbol: "AAPL.US", Side: "buy", Type: "market", Amount: "10", PositionSide: "long"},
		{Symbol: "AAPL.US", Side: "buy", Type: "market", Amount: "10", QuantityUnit: "quote"},
	} {
		if err := c.validateOrder(bad); err == nil {
			t.Fatalf("bad order %+v accepted", bad)
		}
	}
	if err := c.validateOrder(OrderRequest{Symbol: "AAPL.US", Side: "sell", Type: "market", Amount: "5", PositionSide: "net", ReduceOnly: true}); err != nil {
		t.Fatalf("valid close order rejected: %v", err)
	}
}

func TestLongbridgeConfigPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "trading", "accounts.json")
	in := []Config{
		{
			ID: "lb-api", Name: "Longbridge Paper API", Default: true,
			Exchange: Longbridge, Market: Stock, Demo: true,
			Region: "cn", APIKey: "ap_k", Secret: "ap_s", Passphrase: "ap_t",
		},
		{
			ID: "lb-oauth", Name: "Longbridge Paper OAuth",
			Exchange: Longbridge, Market: Stock, Demo: true,
			AuthMode: "oauth", OAuthClientID: "oauth-cid-1",
		},
	}
	if err := SaveConfigs(path, in, nil); err != nil {
		t.Fatal(err)
	}
	out, err := LoadConfigs(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 2 || out[0] != in[0] || out[1] != in[1] {
		t.Fatalf("round-trip mismatch:\ngot:  %+v\nwant: %+v", out, in)
	}
}

func verifyLongbridgeAPISig(t *testing.T, r *http.Request, body []byte, secret string) {
	t.Helper()
	if r.Header.Get("x-papertrading") != "true" {
		t.Fatalf("missing x-papertrading header: %q", r.Header.Get("x-papertrading"))
	}
	if r.Header.Get("x-dc-region") != "ap" {
		t.Fatalf("x-dc-region = %q, want ap", r.Header.Get("x-dc-region"))
	}
	sigHdr := r.Header.Get("x-api-signature")
	if !strings.HasPrefix(sigHdr, "HMAC-SHA256 ") {
		t.Fatalf("unexpected x-api-signature header: %q", sigHdr)
	}
	parts := strings.Split(strings.TrimPrefix(sigHdr, "HMAC-SHA256 "), ",")
	var signedHeaders []string
	var gotSig string
	for _, p := range parts {
		k, v, _ := strings.Cut(strings.TrimSpace(p), "=")
		switch strings.TrimSpace(k) {
		case "SignedHeaders":
			signedHeaders = strings.Split(strings.TrimSpace(v), ";")
		case "Signature":
			gotSig = strings.TrimSpace(v)
		}
	}
	var hdrs strings.Builder
	for _, h := range signedHeaders {
		lk := strings.ToLower(strings.TrimSpace(h))
		hdrs.WriteString(lk)
		hdrs.WriteByte(':')
		hdrs.WriteString(strings.TrimSpace(r.Header.Get(lk)))
		hdrs.WriteByte('\n')
	}
	plain := strings.ToUpper(r.Method) + "|" + r.URL.Path + "|" + r.URL.RawQuery + "|" + hdrs.String() + "|" + strings.Join(signedHeaders, ";") + "|"
	if len(body) > 0 {
		bHash := sha1.Sum(body)
		plain += hex.EncodeToString(bHash[:])
	}
	pHash := sha1.Sum([]byte(plain))
	msg := "HMAC-SHA256|" + hex.EncodeToString(pHash[:])
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(msg))
	wantSig := hex.EncodeToString(mac.Sum(nil))
	if gotSig != wantSig {
		t.Fatalf("signature mismatch: got %s want %s (plain=%q)", gotSig, wantSig, plain)
	}
}

func lbJSONResponse(status int, payload string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(payload)),
	}
}

func TestLongbridgeClientAPISigningAndOperations(t *testing.T) {
	cnClient, err := NewClient(Config{
		Exchange: Longbridge, Market: Stock, Demo: true, Region: "cn",
		APIKey: "ap_key", Secret: "ap_secret", Passphrase: "ap_token",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if cnClient.host != "https://openapi.longbridge.cn" {
		t.Fatalf("CN host = %q", cnClient.host)
	}

	var calls []string
	var lastPlace map[string]any
	var lastProtect map[string]any
	c, err := NewClient(Config{
		Exchange: Longbridge, Market: Stock, Demo: true,
		APIKey: "ap_key", Secret: "ap_secret", Passphrase: "ap_token",
	}, &http.Client{Transport: wireTransport(func(r *http.Request) (*http.Response, error) {
		var body []byte
		if r.Body != nil {
			body, _ = io.ReadAll(r.Body)
			r.Body = io.NopCloser(strings.NewReader(string(body)))
		}
		verifyLongbridgeAPISig(t, r, body, "ap_secret")
		calls = append(calls, r.Method+" "+r.URL.RequestURI())
		switch r.Method + " " + r.URL.Path {
		case "GET /v1/asset/account":
			return lbJSONResponse(200, `{"code":0,"data":{"list":[{"currency":"USD","total_cash":"10000","net_assets":"15000","cash_infos":[{"currency":"HKD","available_cash":"20000","frozen_cash":"1000"},{"currency":"USD","available_cash":"8000","frozen_cash":"2000"}]},{"currency":"SGD","total_cash":"0","net_assets":"0"}]}}`), nil
		case "GET /v1/asset/stock":
			return lbJSONResponse(200, `{"code":0,"data":{"list":[{"account_channel":"lb_paper","stock_info":[{"symbol":"AAPL.US","quantity":"10","available_quantity":"10","cost_price":"145.50"}]}]}}`), nil
		case "GET /v1/trade/order/today":
			return lbJSONResponse(200, `{"code":0,"data":{"orders":[{"order_id":"ord-1","symbol":"AAPL.US","side":"Buy","order_type":"LO","quantity":"10","executed_quantity":"10","price":"150","executed_price":"150","status":"FilledStatus","submmited_at":"1733475845","remark":"obabc123","attached_orders":[{"order_id":"att-sl-1","attached_type_display":"StopLoss","trigger_price":"140","quantity":"10","status":"NewStatus","submitted_at":"1733475845"},{"order_id":"att-tp-1","attached_type_display":"ProfitTaker","trigger_price":"180","quantity":"10","status":"NotReported","submitted_at":"1733475845"}]},{"order_id":"ord-open","symbol":"AAPL.US","side":"Sell","order_type":"MIT","quantity":"5","trigger_price":"135","status":"NewStatus","submitted_at":"1733475846","remark":"sl:obprot1"}]}}`), nil
		case "GET /v1/trade/order/history":
			return lbJSONResponse(200, `{"code":0,"data":{"orders":[{"order_id":"ord-hist","symbol":"AAPL.US","side":"Buy","order_type":"MO","quantity":"5","executed_quantity":"5","executed_price":"140","status":"FilledStatus","updated_at":"1733389445","remark":"obhist1"},{"order_id":"ord-1","symbol":"AAPL.US","side":"Buy","order_type":"LO","quantity":"10","executed_quantity":"0","status":"NewStatus","updated_at":"1733475800"}]}}`), nil
		case "POST /v1/trade/order":
			var m map[string]any
			_ = json.Unmarshal(body, &m)
			if m["order_type"] == "MIT" {
				lastProtect = m
				return lbJSONResponse(200, `{"code":0,"data":{"order_id":"mit-1"}}`), nil
			}
			lastPlace = m
			return lbJSONResponse(200, `{"code":0,"data":{"order_id":"sub-1"}}`), nil
		case "DELETE /v1/trade/order":
			return lbJSONResponse(200, `{"code":0,"data":{}}`), nil
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
			return nil, nil
		}
	})})
	if err != nil {
		t.Fatal(err)
	}
	c.now = func() time.Time { return time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC) }
	ctx := context.Background()

	balances, err := c.Balances(ctx)
	if err != nil {
		t.Fatal(err)
	}
	wantBalances := []Balance{
		{Asset: "USD", Free: "8000", Locked: "2000", Total: "10000"},
		{Asset: "HKD", Free: "20000", Locked: "1000", Total: "21000"},
	}
	if !slices.Equal(balances, wantBalances) {
		t.Fatalf("balances = %+v, want %+v", balances, wantBalances)
	}

	positions, err := c.Positions(ctx, "")
	if err != nil || len(positions) != 1 || positions[0].Symbol != "AAPL.US" || positions[0].Amount != "10" || positions[0].Leverage != "1" {
		t.Fatalf("positions = %+v, err = %v", positions, err)
	}

	openOrders, err := c.Orders(ctx, "AAPL.US", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(openOrders) != 3 {
		t.Fatalf("open orders = %+v, want 3 (2 attached + 1 MIT)", openOrders)
	}
	if !openOrders[0].Attached || openOrders[0].StopLoss != "140" || openOrders[1].TakeProfit != "180" || openOrders[2].ClientID != "obprot1" || openOrders[2].StopLoss != "135" {
		t.Fatalf("unexpected parsed open orders: %+v", openOrders)
	}

	hist, err := c.Orders(ctx, "AAPL.US", true)
	if err != nil {
		t.Fatal(err)
	}
	if len(hist) != 3 {
		t.Fatalf("history len = %d, want 3 merged orders: %+v", len(hist), hist)
	}
	// ord-1 in today (filled) overrides ord-1 in history (new), and Unix sec converts to ms.
	var ord1 Order
	for _, o := range hist {
		if o.ID == "ord-1" {
			ord1 = o
		}
	}
	if ord1.Status != "filled" || ord1.ClientID != "obabc123" || ord1.Time != "1733475845000" {
		t.Fatalf("merged today/history order = %+v", ord1)
	}

	entryRes, err := c.PlaceEntry(ctx, OrderRequest{Symbol: "AAPL.US", Side: "buy", Type: "limit", Amount: "5", Price: "155", ClientID: "obentry1"}, "145", "175")
	if err != nil {
		t.Fatal(err)
	}
	if entryRes.Pending || entryRes.Order.ID != "sub-1" || lastPlace["outside_rth"] != "RTH_ONLY" {
		t.Fatalf("PlaceEntry = %+v, body = %+v", entryRes, lastPlace)
	}
	att, _ := lastPlace["attached_params"].(map[string]any)
	if att == nil || att["attached_order_type"] != "BRACKET" || att["stop_loss_price"] != "145" || att["profit_taker_price"] != "175" {
		t.Fatalf("attached_params = %+v", lastPlace["attached_params"])
	}

	if _, err := c.PlaceEntry(ctx, OrderRequest{Symbol: "AAPL.US", Side: "sell", Type: "market", Amount: "5"}, "145", ""); err == nil {
		t.Fatal("expected error attaching protection on stock sell")
	}

	// HK and A-share orders omit OutsideRTH.
	for _, ord := range []OrderRequest{
		{Symbol: "700.HK", Side: "buy", Type: "market", Amount: "100", ClientID: "obhk1"},
		{Symbol: "600519.SH", Side: "buy", Type: "market", Amount: "100", ClientID: "obsh1"},
	} {
		if _, err := c.Place(ctx, ord); err != nil {
			t.Fatal(err)
		}
		if _, ok := lastPlace["outside_rth"]; ok {
			t.Fatalf("expected outside_rth omitted on %s order: %+v", ord.Symbol, lastPlace)
		}
	}

	// Protect without MarkPrice succeeds and submits MIT sell with sl:/tp: remarks.
	prot, err := c.Protect(ctx, Position{Symbol: "AAPL.US", Side: "long", Amount: "10", PositionSide: "net"}, "140", "175")
	if err != nil || len(prot) != 2 || lastProtect["order_type"] != "MIT" || !strings.HasPrefix(lastProtect["remark"].(string), "tp:") {
		t.Fatalf("Protect = %+v err = %v body = %+v", prot, err, lastProtect)
	}

	// Close works.
	if closed, err := c.Close(ctx, Position{Symbol: "AAPL.US", Side: "long", Amount: "5", PositionSide: "net"}); err != nil || closed.ID != "sub-1" {
		t.Fatalf("Close = %+v err = %v", closed, err)
	}

	// Cancel normal & attached orders.
	if err := c.Cancel(ctx, Order{Symbol: "AAPL.US", ID: "att-sl-1", Attached: true}); err != nil {
		t.Fatal(err)
	}
	lastCall := calls[len(calls)-1]
	if !strings.Contains(lastCall, "DELETE /v1/trade/order?") || !strings.Contains(lastCall, "is_attached=true") {
		t.Fatalf("attached cancel call = %q", lastCall)
	}

	// HTTP 5xx and transport error on writes yield UnknownOutcome.
	errClient, _ := NewClient(Config{
		Exchange: Longbridge, Market: Stock, Demo: true,
		APIKey: "ap_k", Secret: "ap_s", Passphrase: "ap_t",
	}, &http.Client{Transport: wireTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method == "POST" {
			return lbJSONResponse(503, `{"code":503,"message":"unavailable"}`), nil
		}
		return nil, errors.New("dial timeout")
	})})
	_, placeErr := errClient.Place(ctx, OrderRequest{Symbol: "AAPL.US", Side: "buy", Type: "market", Amount: "1", ClientID: "obunk1"})
	var unk *UnknownOutcome
	if !errors.As(placeErr, &unk) || unk.ClientID != "obunk1" {
		t.Fatalf("503 write err = %v, want UnknownOutcome", placeErr)
	}
	cancelErr := errClient.Cancel(ctx, Order{Symbol: "AAPL.US", ID: "ord-9", ClientID: "obcan1"})
	if !errors.As(cancelErr, &unk) || unk.ClientID != "obcan1" {
		t.Fatalf("network cancel err = %v, want UnknownOutcome", cancelErr)
	}
}

func TestLongbridgeOAuthLifecycleOffline(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	var issueToken atomic.Value
	issueToken.Store("us_oauth_access_token")
	var revokeCount atomic.Int32
	var authHeaderSeen atomic.Value

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth2/register":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"client_id":"lb-test-cid"}`))
		case "/oauth2/authorize":
			q := r.URL.Query()
			redirectURI := q.Get("redirect_uri") + "?code=auth-code-1&state=" + url.QueryEscape(q.Get("state"))
			http.Redirect(w, r, redirectURI, http.StatusFound)
		case "/oauth2/token":
			tok := issueToken.Load().(string)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  tok,
				"refresh_token": "refresh-tok-1",
				"token_type":    "Bearer",
				"expires_in":    7200,
			})
		case "/oauth2/revoke":
			revokeCount.Add(1)
			w.WriteHeader(http.StatusOK)
		case "/v1/asset/account":
			if r.Header.Get("x-papertrading") != "true" || r.Header.Get("x-dc-region") != "ap" {
				t.Fatalf("bad headers: %+v", r.Header)
			}
			if r.Header.Get("x-api-signature") != "" {
				t.Fatalf("unexpected HMAC signature header on OAuth request: %q", r.Header.Get("x-api-signature"))
			}
			authHeaderSeen.Store(r.Header.Get("authorization"))
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"code":0,"data":{"list":[{"currency":"USD","total_cash":"5000","cash_infos":[{"currency":"USD","available_cash":"5000","frozen_cash":"0"}]}]}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	httpClient := &http.Client{Timeout: 5 * time.Second}
	triggerBrowserCallback := func(authURL string) {
		go func() {
			_, _ = httpClient.Get(authURL)
		}()
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// 1. US OAuth token must be rejected and revoked immediately.
	if _, err := AuthorizeLongbridgeOAuth(ctx, LongbridgeOAuthOptions{
		BaseURL:      srv.URL,
		CallbackPort: 0,
		HTTP:         httpClient,
		OnOpenURL:    triggerBrowserCallback,
	}); err == nil || !strings.Contains(err.Error(), "US accounts") {
		t.Fatalf("US OAuth token error = %v", err)
	}
	if revokeCount.Load() != 1 || HasLongbridgeOAuthToken("lb-test-cid") {
		t.Fatalf("US OAuth token was not revoked/cleared: revoke=%d hasToken=%v", revokeCount.Load(), HasLongbridgeOAuthToken("lb-test-cid"))
	}

	// 2. AP OAuth token succeeds and persists under isolated HOME.
	issueToken.Store("ap_oauth_access_token")
	clientID, err := AuthorizeLongbridgeOAuth(ctx, LongbridgeOAuthOptions{
		BaseURL:      srv.URL,
		CallbackPort: 0,
		HTTP:         httpClient,
		OnOpenURL:    triggerBrowserCallback,
	})
	if err != nil || clientID != "lb-test-cid" {
		t.Fatalf("AP OAuth failed: id=%q err=%v", clientID, err)
	}
	if !HasLongbridgeOAuthToken(clientID) {
		t.Fatal("missing persisted OAuth token file")
	}

	// 3. Evict cache and confirm non-interactive reload + trading request works.
	evictLongbridgeOAuth(clientID)
	cli, err := NewClient(Config{
		Exchange: Longbridge, Market: Stock, Demo: true,
		AuthMode: "oauth", OAuthClientID: clientID,
	}, httpClient)
	if err != nil {
		t.Fatal(err)
	}
	cli.host = srv.URL
	bs, err := cli.Balances(ctx)
	if err != nil || len(bs) != 1 || bs[0].Asset != "USD" || bs[0].Free != "5000" {
		t.Fatalf("OAuth Balances = %+v err = %v", bs, err)
	}
	if got, _ := authHeaderSeen.Load().(string); got != "Bearer ap_oauth_access_token" {
		t.Fatalf("Authorization header = %q", got)
	}

	// Switching endpoint keeps persisted token reusable and updates single cache entry.
	oCN, err := loadLongbridgeOAuth(ctx, "https://openapi.longbridge.cn", clientID, httpClient)
	if err != nil {
		t.Fatalf("loadLongbridgeOAuth across endpoint switch failed: %v", err)
	}
	tok, err := oCN.AccessToken(ctx)
	if err != nil || tok != "ap_oauth_access_token" {
		t.Fatalf("switched endpoint AccessToken = (%q, %v)", tok, err)
	}
	lbOAuthMu.Lock()
	cachedAfterSwitch, hasCached := lbOAuthCache[clientID]
	lbOAuthMu.Unlock()
	if !hasCached || cachedAfterSwitch.baseURL != "https://openapi.longbridge.cn" {
		t.Fatalf("unexpected OAuth cache after endpoint switch: has=%v entry=%+v", hasCached, cachedAfterSwitch)
	}

	// 4. Logout revokes and deletes local token; subsequent non-interactive load fails fast.
	if err := LogoutLongbridgeOAuth(ctx, LongbridgeOAuthOptions{
		BaseURL:  srv.URL,
		ClientID: clientID,
		HTTP:     httpClient,
	}); err != nil {
		t.Fatal(err)
	}
	if HasLongbridgeOAuthToken(clientID) {
		t.Fatal("token file survived logout")
	}
	lbOAuthMu.Lock()
	_, cacheExists := lbOAuthCache[clientID]
	lbOAuthMu.Unlock()
	if cacheExists {
		t.Fatal("OAuth cache entry survived logout")
	}
	if _, err := cli.Balances(ctx); err == nil {
		t.Fatal("expected error after OAuth logout")
	}
	// Avoid reading unused os import warning check if any.
	_ = os.ErrNotExist
}
