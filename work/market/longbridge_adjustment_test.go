package market

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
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
