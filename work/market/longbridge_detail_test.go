package market

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLongbridgeStockDetailSuccessAndSymbols(t *testing.T) {
	cases := []struct {
		id         string
		wantSymbol string
	}{
		{"US:AAPL", "AAPL.US"},
		{"US:BRK-B", "BRK.B.US"},
		{"HKEX:00700", "700.HK"},
		{"SSE:600519", "600519.SH"},
		{"SZSE:300750", "300750.SZ"},
	}
	for _, tc := range cases {
		var seenSymbol, seenLang, seenRefresh string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/v1/stock-detail" {
				http.NotFound(w, r)
				return
			}
			seenSymbol = r.URL.Query().Get("symbol")
			seenLang = r.URL.Query().Get("lang")
			seenRefresh = r.URL.Query().Get("refresh")
			fmt.Fprintf(w, `{
				"symbol": %q,
				"market": "US",
				"language": "zh-CN",
				"sources": ["longbridge"],
				"profile": {"name": "Test", "industry": "Tech"},
				"stats": {"marketCap": 1000000, "peTtm": 25.5}
			}`, seenSymbol)
		}))
		h := Longbridge{Base: srv.URL, Token: "tok", HTTP: srv.Client()}
		d, err := h.StockDetail(t.Context(), tc.id, "zh-CN", true)
		srv.Close()
		if err != nil {
			t.Fatalf("%s StockDetail: %v", tc.id, err)
		}
		if seenSymbol != tc.wantSymbol || seenLang != "zh-CN" || seenRefresh != "1" {
			t.Fatalf("%s query = (%q, %q, %q)", tc.id, seenSymbol, seenLang, seenRefresh)
		}
		if d.Profile == nil || d.Profile.Industry != "Tech" || d.Stats == nil || *d.Stats.PETTM != 25.5 || d.LegacyHubFallback {
			t.Fatalf("%s decoded = %+v", tc.id, d)
		}
	}
}

func TestLongbridgeStockDetailLegacyHubFallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/stock-detail":
			http.Error(w, "not found", http.StatusNotFound)
		case "/v1/static":
			fmt.Fprint(w, `{"items":[{"symbol":"AAPL.US","nameCn":"苹果","nameEn":"Apple","exchange":"NASD","currency":"USD","totalShares":14532182000,"circulatingShares":14507528391,"epsTtm":9.0,"dividendYield":1.08}]}`)
		case "/v1/calc-indexes":
			fmt.Fprint(w, `{"items":[{"symbol":"AAPL.US","totalMarketValue":4920000000000,"peTtmRatio":38.04,"pbRatio":43.9,"dividendRatioTtm":0.32}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	h := Longbridge{Base: srv.URL, Token: "tok", HTTP: srv.Client()}
	d, err := h.StockDetail(t.Context(), "US:AAPL", "zh-CN", false)
	if err != nil {
		t.Fatalf("legacy fallback: %v", err)
	}
	if !d.LegacyHubFallback {
		t.Fatalf("expected LegacyHubFallback=true")
	}
	if d.Profile == nil || d.Profile.Name != "苹果" || d.Profile.Currency != "USD" {
		t.Fatalf("profile = %+v", d.Profile)
	}
	if d.Stats == nil || *d.Stats.MarketCap != 4920000000000 || *d.Stats.PETTM != 38.04 || d.Stats.CirculatingShares != 14507528391 {
		t.Fatalf("stats = %+v", d.Stats)
	}
	if d.Stats.PayoutRatioTTM == nil || *d.Stats.PayoutRatioTTM < 11.9 || *d.Stats.PayoutRatioTTM > 12.1 {
		t.Fatalf("payoutRatio = %v", d.Stats.PayoutRatioTTM)
	}
}

func TestLongbridgeStockDetailUnsupported(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "not implemented", http.StatusNotImplemented)
	}))
	defer srv.Close()

	h := Longbridge{Base: srv.URL, Token: "tok", HTTP: srv.Client()}
	_, err := h.StockDetail(t.Context(), "US:AAPL", "en", false)
	if !errors.Is(err, ErrStockDetailUnsupported) {
		t.Fatalf("err = %v, want ErrStockDetailUnsupported", err)
	}
}
