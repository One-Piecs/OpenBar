package market

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestLongbridgeHubKlinesPaginatesFromEndZero(t *testing.T) {
	base := time.Date(2018, 1, 2, 17, 0, 0, 0, time.UTC).Unix()
	candles := func(from, n int) string {
		var parts []string
		for i := from; i < from+n; i++ {
			parts = append(parts, fmt.Sprintf(`{"time":%d,"open":10,"high":11,"low":9,"close":10}`, base+int64(i)*86400))
		}
		return `{"candles":[` + strings.Join(parts, ",") + `]}`
	}
	var historyCalls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/kline":
			fmt.Fprint(w, candles(500, 1000))
		case "/v1/kline/history":
			historyCalls++
			fmt.Fprint(w, candles(0, 500))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	h := Longbridge{Base: srv.URL, Token: "secret", HTTP: srv.Client(), Fallback: &hubFallback{}}
	bars, err := h.hubKlines(t.Context(), "US:SOXS", "1d", 0, 1500)
	if err != nil {
		t.Fatal(err)
	}
	if len(bars) != 1500 || historyCalls != 1 {
		t.Fatalf("bars=%d historyCalls=%d, want 1500 bars via one history page", len(bars), historyCalls)
	}
	for i := 1; i < len(bars); i++ {
		if bars[i].T <= bars[i-1].T {
			t.Fatalf("bars not strictly ascending at %d", i)
		}
	}
}
