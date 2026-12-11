package market

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestMarketHubAdjustmentContract(t *testing.T) {
	for _, adjust := range []string{"forward", "none"} {
		t.Run(adjust, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if got := r.URL.Query().Get("adjust"); got != adjust {
					t.Errorf("adjust=%q want=%q", got, adjust)
				}
				fmt.Fprint(w, `{"candles":[{"time":1796227200,"open":10,"high":12,"low":9,"close":11,"volume":3}]}`)
			}))
			defer srv.Close()
			h := Longbridge{Base: srv.URL, HTTP: srv.Client(), Fallback: &hubFallback{}, Adjust: adjust}
			for _, end := range []int64{0, 1796300000000} {
				bars, err := h.Klines(t.Context(), "SSE:600519", "1d", end, 1)
				if err != nil || len(bars) != 1 || bars[0].C != 11 { t.Fatalf("bars=%+v err=%v", bars, err) }
			}
		})
	}
}

func TestMarketHubFreshQuoteRejectsCache(t *testing.T) {
	for _, tc := range []struct{
		name string
		body string
		ok bool
	}{
		{"fresh", `{"quotes":[{"symbol":"700.HK","lastDone":11,"prevClose":10,"time":1796282940}],"fresh":true,"cacheHitCount":0,"streamHitCount":0}`, true},
		{"cached", `{"quotes":[{"symbol":"700.HK","lastDone":11,"time":1796282940}],"cacheHitCount":0,"streamHitCount":1}`, false},
		{"legacy", `{"quotes":[{"symbol":"700.HK","lastDone":11,"time":1796282940}],"cacheHitCount":0,"streamHitCount":0}`, false},
	}{
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Query().Get("fresh") != "1" { t.Error("fresh query missing") }
				fmt.Fprint(w, tc.body)
			}))
			defer srv.Close()
			h := Longbridge{Base:srv.URL, HTTP:srv.Client(), Fallback:&hubFallback{}}
			quotes, err := h.FreshQuotes(t.Context(), []string{"HKEX:00700"})
			if tc.ok {
				if err != nil || len(quotes) != 1 || quotes[0].ExchangeTime != 1796282940000 { t.Fatalf("quotes=%+v err=%v", quotes, err) }
			} else if err == nil || len(quotes) != 0 {
				t.Fatalf("unverified snapshot accepted: %+v, %v", quotes, err)
			}
		})
	}
}

func TestMarketHubFreshKlineContract(t *testing.T) {
	for _, fresh := range []bool{true, false} {
		t.Run(fmt.Sprint(fresh), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Query().Get("fresh") != "1" || r.URL.Query().Get("adjust") != "none" {
					t.Errorf("unexpected query: %s", r.URL.RawQuery)
				}
				fmt.Fprintf(w, `{"fresh":%t,"source":"upstream","candles":[{"time":1796227200,"open":10,"high":12,"low":9,"close":11,"volume":3}]}`, fresh)
			}))
			defer srv.Close()
			fb := &hubFallback{}
			h := Longbridge{Base:srv.URL, HTTP:srv.Client(), Fallback:fb, Adjust:"none"}
			bars, err := h.FreshKlines(t.Context(), "SSE:600519", "1d", 1)
			if fresh && (err != nil || len(bars) != 1) || !fresh && err == nil {
				t.Fatalf("fresh=%v bars=%+v err=%v", fresh, bars, err)
			}
			if fb.calls.Load() != 0 {
				t.Fatal("recovery used fallback")
			}
		})
	}
}

func TestMarketOvernightBridgeMaintenanceWindow(t *testing.T) {
	if isUSOvernightLiveWindow(time.Date(2026, 12, 6, 20, 30, 0, 0, newYork)) {
		t.Fatal("overnight bridge active during maintenance")
	}
	if !isUSOvernightLiveWindow(time.Date(2026, 12, 6, 21, 0, 0, 0, newYork)) {
		t.Fatal("overnight bridge inactive at 23/5 open")
	}
}
