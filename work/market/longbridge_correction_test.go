package market

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func TestReconcileClosedUSMinuteRequiresExactHistoryBar(t *testing.T) {
	ts := time.Date(2026, 12, 7, 15, 0, 0, 0, time.UTC).Unix()
	match := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/kline/history" || r.URL.Query().Get("symbol") != "SOXL.US" || r.URL.Query().Get("period") != "1m" {
			t.Errorf("unexpected history request: %s", r.URL.String())
		}
		target := ts - 60
		if match {
			target = ts
		}
		fmt.Fprintf(w, `{"candles":[{"time":%d,"open":10,"high":12,"low":9,"close":11,"volume":100,"session":"Intraday"}]}`, target)
	}))
	defer srv.Close()
	h := Longbridge{Base: srv.URL, HTTP: srv.Client()}
	bar := Bar{T: ts * 1000, Session: "Intraday", Finality: FinalityProvisional}
	if _, err := h.reconcileClosedUSMinute(context.Background(), "US:SOXL", bar); err == nil {
		t.Fatal("accepted the wrong history candle")
	}
	match = true
	got, err := h.reconcileClosedUSMinute(context.Background(), "US:SOXL", bar)
	if err != nil || got.T != bar.T || got.C != 11 || got.Finality != FinalityConfirmed {
		t.Fatalf("correction = %+v, error = %v", got, err)
	}
}

func TestUSMinuteStreamCorrectsProvisionalBarFromHistory(t *testing.T) {
	ts := time.Now().Unix()/60*60 - 60
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/kline/history" {
			fmt.Fprintf(w, `{"candles":[{"time":%d,"open":10,"high":13,"low":9,"close":12,"volume":500,"session":"Intraday"}]}`, ts)
			return
		}
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer c.CloseNow()
		var request map[string]any
		if err := wsjson.Read(r.Context(), c, &request); err != nil {
			return
		}
		_ = wsjson.Write(r.Context(), c, map[string]any{"type": "candlestick", "isConfirmed": false, "candlestick": map[string]any{"time": ts, "open": 10, "high": 11, "low": 9, "close": 10.5, "volume": 100, "session": "Intraday"}})
		<-r.Context().Done()
	}))
	defer srv.Close()
	h := Longbridge{Base: srv.URL, HTTP: srv.Client()}
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	var got []Bar
	_ = h.hubStream(ctx, "US:SOXL", "1m", func(b Bar, closed bool, _ int64) {
		got = append(got, b)
		if closed {
			cancel()
		}
	})
	if len(got) != 2 || got[0].Finality != FinalityProvisional || got[1].Finality != FinalityConfirmed || got[1].C != 12 || got[1].V != 500 {
		t.Fatalf("provisional then corrected bars = %+v", got)
	}
}
