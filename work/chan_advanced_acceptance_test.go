package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestChanAdvancedAcceptanceLegacyByteIsolation(t *testing.T) {
	a, c, s, e, workers, posts := advancedReplayFixture(t, "1m", 60_000)
	rows := fakeBars(150, 60_000)
	start := c.bars[0].T
	for i := range rows {
		rows[i].T = start + int64(i)*60_000
		rows[i].Session = "Intraday"
	}
	c.bars = rows
	fixed := rows[len(rows)-1].T + 75_000
	now := time.Now().UnixMilli()
	a.clock, e.lastVendorAt = fixed-now, now
	e.vendorClosed = marketVendorClosed{}
	e.vendorClosed.verify(rows, fixed, 60_000)

	a.file = filepath.Join(t.TempDir(), "settings.json")
	a.planStore.now = func() int64 { return fixed }
	ind := &c.indicators[0]
	ind.fix()
	ind.Params[chanParamEngine] = 0
	scope, source, basis := a.chanMarketIdentity()
	a.forecastStore.load(a.chanForecastSnapshotPath())

	for _, tc := range []struct{ side, rule string }{
		{"long", "close-above"},
		{"short", "close-below"},
	} {
		seed, _ := snapshotFixture(t, tc.side, tc.rule)
		f := seed.Forecast
		f.Direction = tc.side
		f.Context = chanForecastContext{
			Market: analysisMarketOf(c.symbol),
			Symbol: c.symbol, Interval: c.interval,
			Source: source, Adjustment: basis,
		}
		f.LastClosedTime = rows[len(rows)-1].T
		old := ind.Params[0] != 0
		snap, ok := newChanForecastSnapshot(f, tc.side, rows,
			old, a.chanRTH(), fixed, chanForecastSnapshot{})
		if !ok {
			t.Fatal("invalid fixed publication fixture")
		}
		snap.Scope = scope
		key := chanForecastSnapshotKey(c.symbol, c.interval,
			old, a.chanRTH(), tc.side, scope)
		if err := a.forecastStore.put(key, snap); err != nil {
			t.Fatal(err)
		}
	}

	settle := func() {
		t.Helper()
		for range 64 {
			if a.seriesFor(ind) != s {
				t.Fatal("series replaced")
			}
			if len(*workers) == 0 && len(*posts) == 0 {
				if !s.planReady || s.planBusy {
					t.Fatal("Legacy plan did not settle")
				}
				return
			}
			for len(*workers) > 0 {
				f := (*workers)[0]
				*workers = (*workers)[1:]
				f()
			}
			if len(*posts) > 0 {
				f := (*posts)[0]
				*posts = (*posts)[1:]
				f()
			}
		}
		t.Fatal("scheduler did not settle")
	}
	wire := func() []byte {
		t.Helper()
		b, err := json.Marshal([]any{
			s.structure, s.bias, s.divergenceSignals,
			s.forecastDraft, s.forecast, s.forecastSnapshot,
			s.forecastSnapshotKey, s.forecastHistory,
			s.forecastJournal, s.plans, s.calibration,
			s.planKey, s.directionBooks,
		})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	read := func(path string) []byte {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil || len(b) == 0 {
			t.Fatalf("missing live store %s: %v", path, err)
		}
		return b
	}

	settle()
	if len(s.forecastJournal) != 2 ||
		s.calibrationCache.Count != len(rows) ||
		s.forecastDraft.ModelVersion == "" {
		t.Fatal("vacuous Legacy baseline")
	}
	want := wire()
	pp, jp := a.chanPlansPath(), a.chanForecastSnapshotPath()
	plan, journal := read(pp), read(jp)
	legacy := slices.Clone(ind.Params[:chanLegacyParamCount])

	for i := range 30 {
		ind.Params[chanParamEngine] = float64((i + 1) % 2)
		ind.Params[chanParamMomentum] = float64(i % 4)
		ind.Params[chanParamLinkedTemplate] = float64(i % 4)
		settle()
		_, _, visible := a.visibleChanAdvancedKey(ind, s)
		if visible != (ind.Params[chanParamEngine] == 1) {
			t.Fatalf("wrong display mode at switch %d", i)
		}
		if !slices.Equal(legacy, ind.Params[:chanLegacyParamCount]) ||
			!bytes.Equal(want, wire()) {
			t.Fatalf("Legacy outputs changed at switch %d", i)
		}
		if !bytes.Equal(plan, read(pp)) || !bytes.Equal(journal, read(jp)) {
			t.Fatalf("live store bytes changed at switch %d", i)
		}
	}
}
