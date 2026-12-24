package market

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

func TestAShareChartSourceOrderByAdjustment(t *testing.T) {
	tdx := []ChartSource{ChartHub, ChartTDX, ChartFallback, ChartSecondary}
	ordinary := []ChartSource{ChartHub, ChartFallback, ChartSecondary}
	for _, tc := range []struct {
		symbol, period, adjust string
		manual                 AShareSource
		order                  []ChartSource
		basis                  string
	}{
		{"SSE:600795", "1m", "forward", AShareAuto, tdx, "none"},
		{"SZSE:000001", "3h", "forward", AShareAuto, tdx, "none"},
		{"SSE:600795", "1d", "none", AShareAuto, tdx, "none"},
		{"SSE:600795", "2d", "none", AShareAuto, tdx, "none"},
		{"SSE:600795", "1d", "forward", AShareAuto, ordinary, "forward"},
		{"SSE:000001", "1d", "forward", AShareAuto, tdx, "none"},
		{"HKEX:00700", "1m", "none", AShareAuto, ordinary, "none"},
		{"SSE:600795", "1m", "none", AShareEastmoney, ordinary, "none"},
	} {
		h := Longbridge{Adjust: tc.adjust, Fallback: Eastmoney{TDX: "fake", AShareSource: tc.manual}}
		if got := h.ChartSourceOrder(tc.symbol, tc.period); !slices.Equal(got, tc.order) {
			t.Fatalf("%s %s %s %s: order %v, want %v", tc.symbol, tc.period, tc.adjust, tc.manual, got, tc.order)
		}
		if got := h.ChartAdjustment(tc.symbol, tc.period); got != tc.basis {
			t.Fatalf("%s %s %s %s: adjustment %q, want %q", tc.symbol, tc.period, tc.adjust, tc.manual, got, tc.basis)
		}
	}
}

func TestAShareChartSeedAndPinnedHistorySelectOneProvider(t *testing.T) {
	const symbol = "SSE:600795"
	in, _ := InstrumentOf(symbol)
	tdxRows := tdxTestRows(3)
	address, _ := newTDXTestHistory(t, in, tdxRows)
	var hubUp atomic.Bool
	hubUp.Store(true)
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !hubUp.Load() {
			http.Error(w, "hub offline", http.StatusServiceUnavailable)
			return
		}
		if got := r.URL.Query().Get("adjust"); got != "none" {
			t.Errorf("hub requested adjustment %q", got)
		}
		fmt.Fprintf(w, `{"candles":[{"time":%d,"open":10,"high":12,"low":9,"close":11,"volume":3}]}`, tdxRows[2].T/1000)
	}))
	t.Cleanup(hub.Close)
	f, _ := tdxFallbackHTTPFeed(t, "both")
	f.TDX = address
	h := Longbridge{Base: hub.URL, HTTP: hub.Client(), Fallback: f, Adjust: "forward"}
	rows, source, err := h.ChartSeed(t.Context(), symbol, "1m")
	if err != nil || source != ChartHub || len(rows) != 1 || rows[0].C != 11 {
		t.Fatalf("healthy Hub seed = %v from %v, %v", rows, source, err)
	}
	hubUp.Store(false)
	rows, source, err = h.ChartSeed(t.Context(), symbol, "1m")
	if err != nil || source != ChartTDX || !slices.Equal(rows, tdxRows) {
		t.Fatalf("TDX seed = %v from %v, %v", rows, source, err)
	}
	rows, err = h.ChartKlinesAt(t.Context(), symbol, "1m", tdxRows[1].T, 3, ChartTDX)
	if err != nil || !slices.Equal(rows, tdxRows[:2]) {
		t.Fatalf("pinned TDX page = %v, %v", rows, err)
	}
	rows, err = h.Klines(t.Context(), symbol, "1m", tdxRows[1].T, 3)
	if err != nil || !slices.Equal(rows, tdxRows[:2]) {
		t.Fatalf("unbound historical query = %v, %v", rows, err)
	}
	rows, err = h.ChartKlinesAt(t.Context(), symbol, "1m", tdxRows[2].T, 3, ChartFallback)
	if err != nil || !slices.Equal(rows, tdxRows[2:]) {
		t.Fatalf("Eastmoney spliced other providers into page = %v, %v", rows, err)
	}
	f.TDX = tdxFallbackRefusedAddress(t)
	for _, tc := range []struct {
		available string
		want      ChartSource
	}{
		{"both", ChartFallback},
		{"tencent", ChartSecondary},
	} {
		httpFallback, wantRows := tdxFallbackHTTPFeed(t, tc.available)
		httpFallback.TDX = f.TDX
		h.Fallback = httpFallback
		rows, source, err = h.ChartSeed(t.Context(), symbol, "1m")
		want := wantRows[len(wantRows)-1:]
		if err != nil || source != tc.want || !slices.Equal(rows, want) {
			t.Fatalf("%s: seed = %v from %v, %v, want %v from %v", tc.available, rows, source, err, want, tc.want)
		}
	}
}

func TestAShareChartFailedTDXReplacesSeedBeforeEastmoneyLive(t *testing.T) {
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "hub offline", http.StatusServiceUnavailable)
	}))
	t.Cleanup(hub.Close)
	f, _ := tdxFallbackHTTPFeed(t, "both")
	f.TDX = tdxFallbackRefusedAddress(t)
	h := Longbridge{Base: hub.URL, HTTP: hub.Client(), Fallback: f}
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	switched, delivered := false, false
	_ = h.StreamChart(ctx, "SSE:600795", "1m", ChartTDX, ChartStreamHooks{
		SwitchEpoch: func(source ChartSource, rows []Bar, verified bool, endpoint *ChartEndpointScope) {
			if source != ChartFallback || len(rows) != 1 || !verified || endpoint != nil {
				t.Fatalf("invalid replacement source=%v rows=%v verified=%v endpoint=%v", source, rows, verified, endpoint)
			}
			switched = true
		},
		Bar: func(source ChartSource, _ Bar, _ bool, _ int64) {
			if !switched || source != ChartFallback {
				t.Fatalf("received %v before its replacement seed", source)
			}
			delivered = true
			cancel()
		},
	})
	if !delivered {
		t.Fatal("did not receive Eastmoney live after TDX failure")
	}
}

func TestAShareChartRecoveryProbesHigherAndSkipsFailedSources(t *testing.T) {
	order := []ChartSource{ChartHub, ChartTDX, ChartFallback, ChartSecondary}
	failed := make(map[ChartSource]bool)
	same := func(current ChartSource, healthy bool, want ...ChartSource) {
		t.Helper()
		if got := aShareRecoverySources(order, current, healthy, failed); !slices.Equal(got, want) {
			t.Fatalf("recovery from %v, healthy=%t: got %v, want %v", current, healthy, got, want)
		}
	}
	same(ChartTDX, false, ChartHub, ChartFallback, ChartSecondary)
	same(ChartFallback, false, ChartHub, ChartSecondary)
	same(ChartSecondary, true, ChartHub, ChartTDX, ChartFallback)
	same(ChartFallback, false, ChartHub, ChartTDX, ChartSecondary)
}
