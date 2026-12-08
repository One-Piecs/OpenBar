package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"candle/market/v3feed"
)

// The old HTTP request is deliberately held until the new refresh cancels
// it. No sleeps or reliance on scheduler order.
func TestV3NativeSupersedingRequest(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	d, interval, rows, factors := nativeV3Fixture(t)
	key, _ := json.Marshal(d)
	token := "e1." + strings.Repeat("a", 32) + "." + v3TestDigest(key) + ".60"
	entered := make(chan struct{})
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch calls.Add(1) {
		case 1:
			close(entered)
			select {
			case <-r.Context().Done():
			case <-ctx.Done():
			}
		case 2:
			if r.URL.Path != "/v3/snapshot" {
				t.Error("cancelled initial snapshot was adopted")
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"dataset": d, "cursor": "s1" + token[2:] + ".60", "event_cursor": token, "bars": rows})
		default:
			t.Error("unexpected network request")
			w.WriteHeader(500)
		}
	}))
	defer srv.Close()
	s, err := v3feed.OpenStore(t.TempDir(), d, interval, 100)
	if err != nil {
		t.Fatal(err)
	}
	client, err := v3feed.New(srv.URL, "synthetic-token-123", 100)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	c := &v3NativeController{store: s, client: client, build: strings.Repeat("b", 64)}
	raw, pin := v3TestFactors(t, factors)
	oldConfig := researchStructureConfig{WaveATRLength: 2, WaveMinGap: 1, WaveFactor: 0.5}
	newConfig := oldConfig
	newConfig.WaveFactor = 1.5
	oldDone := make(chan error, 1)
	go func() { oldDone <- c.refresh(ctx, raw, pin, oldConfig, false, 0, 0) }()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if err = c.refresh(ctx, raw, pin, newConfig, false, 0, 0); err != nil {
		t.Fatal(err)
	}
	select {
	case err = <-oldDone:
		if !errors.Is(err, context.Canceled) {
			t.Fatal("superseded request", err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	report, err := c.current(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var got v3NativeReport
	if err = json.Unmarshal(report, &got); err != nil || got.Config != newConfig || got.Identity.Analysis.Generation != 1 {
		t.Fatal(got, err)
	}
}
