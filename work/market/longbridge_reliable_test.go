package market

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

const reliableFeatures = `"epoch","scoped_sequence","revision","observed_at","gap","session_filter","snapshot_watermark","recovery_state"`

func reliableCapabilities() string {
	return `{"type":"capabilities","protocol":"reliable-v1","connectionId":"c","streamEpoch":"e","sequence":"1","sequenceScope":"connection","features":[` + reliableFeatures + `]}`
}

func TestReliableFrameValidation(t *testing.T) {
	for _, tc := range []struct{ name, frame string }{
		{"sequence gap", `{"type":"quote","connectionId":"c","streamEpoch":"e","sequence":"3"}`},
		{"epoch change", `{"type":"quote","connectionId":"c","streamEpoch":"other","sequence":"2"}`},
		{"gap", `{"type":"gap","connectionId":"c","streamEpoch":"e","sequence":"2"}`},
		{"inline gap", `{"type":"candlestick","connectionId":"c","streamEpoch":"e","sequence":"2","gap":{"reason":"overflow"}}`},
		{"unknown frame", `{"type":"other","connectionId":"c","streamEpoch":"e","sequence":"2"}`},
		{"watermark mismatch", `{"type":"candlesticks_snapshot","connectionId":"c","streamEpoch":"e","sequence":"2","watermark":"1"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var s hubReliableState
			if err := s.accept([]byte(reliableCapabilities())); err != nil {
				t.Fatal(err)
			}
			if err := s.accept([]byte(tc.frame)); !errors.Is(err, ErrHubStreamUncertain) {
				t.Fatalf("got %v", err)
			}
		})
	}
	var s hubReliableState
	if err := s.accept([]byte(strings.Replace(reliableCapabilities(), `"gap",`, "", 1))); !errors.Is(err, ErrHubStreamUncertain) {
		t.Fatalf("missing capability: %v", err)
	}
}

func TestReliableCandlestickSnapshotAndGap(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("protocol") != "reliable-v1" {
			t.Error("missing reliable protocol")
			return
		}
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer c.CloseNow()
		if err := c.Write(r.Context(), websocket.MessageText, []byte(reliableCapabilities())); err != nil {
			t.Error(err)
			return
		}
		var req map[string]any
		if err := wsjson.Read(r.Context(), c, &req); err != nil {
			t.Error(err)
			return
		}
		frames := []string{
			`{"type":"ack","connectionId":"c","streamEpoch":"e","sequence":"2"}`,
			`{"type":"candlesticks_snapshot","connectionId":"c","streamEpoch":"e","sequence":"3","watermark":"3","candlesticks":[{"candlestick":{"time":1700000000,"open":10,"high":12,"low":9,"close":11,"volume":1},"isConfirmed":true,"finalKnown":true},{"candlestick":{"time":1700000060,"open":11,"high":13,"low":10,"close":12,"volume":2},"isConfirmed":false,"finalKnown":false}]}`,
			`{"type":"gap","connectionId":"c","streamEpoch":"e","sequence":"4"}`,
		}
		for _, frame := range frames {
			if err := c.Write(r.Context(), websocket.MessageText, []byte(frame)); err != nil {
				return
			}
		}
	}))
	defer srv.Close()
	h := Longbridge{Base: srv.URL, HTTP: srv.Client(), Reliable: true}
	var bars []Bar
	err := h.hubStream(context.Background(), "HKEX:00700", "1m", func(b Bar, _ bool, _ int64) { bars = append(bars, b) })
	if !errors.Is(err, ErrHubStreamUncertain) {
		t.Fatalf("gap error = %v", err)
	}
	if len(bars) != 2 || bars[0].Finality != 2 || bars[1].Finality != 1 {
		t.Fatal(fmt.Sprintf("unexpected snapshot: %+v", bars))
	}
}

func TestLongbridgeReliableOptIn(t *testing.T) {
	for _, tc := range []struct {
		value string
		want  bool
	}{{"", false}, {"1", true}, {"0", false}} {
		t.Setenv("OPENBAR_HUB_RELIABLE", tc.value)
		if got := NewLongbridgeWithConfig(nil, "", "").Reliable; got != tc.want {
			t.Fatalf("config constructor: value %q: got %v", tc.value, got)
		}
		if got := NewLongbridgeWithResolver(nil, nil).Reliable; got != tc.want {
			t.Fatalf("resolver constructor: value %q: got %v", tc.value, got)
		}
	}
}

func TestLongbridgeReliableLocalSOXL(t *testing.T) {
	if os.Getenv("CANDLE_LIVE") != "1" || os.Getenv("OPENBAR_TEST_LOCAL_HUB") != "1" {
		t.Skip("local Hub live test is opt-in")
	}
	t.Setenv("OPENBAR_HUB_RELIABLE", "1")
	h := NewLongbridge(&hubFallback{})
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	count := 0
	err := h.hubStream(ctx, "US:SOXL", "1m", func(b Bar, _ bool, _ int64) {
		if b.C > 0 {
			count++
			t.Logf("SOXL 1m price=%.4f finality=%d", b.C, b.Finality)
		}
	})
	if ctx.Err() == nil {
		t.Fatalf("stream stopped before deadline after %d bars: %v", count, err)
	}
	if count < 2 {
		t.Fatalf("expected snapshot and live updates, got %d: %v", count, err)
	}
}
