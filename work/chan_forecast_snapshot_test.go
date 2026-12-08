package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"candle/market"
)

func snapshotFixture(t *testing.T, side, rule string) (chanForecastSnapshot, []market.Bar) {
	t.Helper()
	bars := []market.Bar{{T: 1000, O: 100, H: 101, L: 99, C: 100, V: 1}}
	f := chanForecast{Status: "ready", Direction: "long", Context: chanForecastContext{Symbol: "BTCUSDT", Interval: "1m"}, LastClosedTime: 1000}
	f.Long = chanForecastSide{Side: "long", Status: "ready", TriggerRule: "close-above", ZoneLow: 101, ZoneHigh: 103, TriggerPrice: 102, InvalidationPrice: 98, Targets: [2]chanForecastLevel{{Price: 105}, {Price: 110}}}
	f.Short = chanForecastSide{Side: "short", Status: "ready", TriggerRule: "close-below", ZoneLow: 97, ZoneHigh: 99, TriggerPrice: 98, InvalidationPrice: 102, Targets: [2]chanForecastLevel{{Price: 95}, {Price: 90}}}
	if side == "long" {
		f.Long.TriggerRule = rule
	} else {
		f.Short.TriggerRule = rule
	}
	s, ok := newChanForecastSnapshot(f, side, bars, false, false, 1500, chanForecastSnapshot{})
	if !ok {
		t.Fatal("failed to create snapshot")
	}
	return s, bars
}

func TestForecastSnapshotIgnoresPrePublicationBarExtremes(t *testing.T) {
	s, bars := snapshotFixture(t, "long", "close-above")
	s.Created = 2500
	prePublication := market.Bar{T: 2000, O: 100, H: 111, L: 97, C: 101, V: 1}
	bars = append(bars, prePublication)
	if !s.resume(bars) || s.Status != "waiting" || s.Evaluated != 0 || s.PreviousClose != 101 || s.Through != 2000 {
		t.Fatalf("pre-publication bar affected state: %+v", s)
	}
	path := filepath.Join(t.TempDir(), "snapshots.json")
	key := chanForecastSnapshotKey(s.Symbol, s.Interval, s.Old, s.RTH, s.Side)
	var store chanForecastSnapshotStore
	store.load(path)
	if err := store.put(key, s); err != nil {
		t.Fatal(err)
	}
	var restored chanForecastSnapshotStore
	restored.load(path)
	s = restored.entries[key]
	next := market.Bar{T: 3000, O: 101, H: 103, L: 100, C: 102, V: 1}
	bars = append(bars, next)
	if !s.resume(bars) || s.Status != "triggered" || s.Evaluated != 1 {
		t.Fatalf("post-publication bar did not trigger: %+v", s)
	}
}

func TestForecastSnapshotReplayUsesHistoricalCreationTime(t *testing.T) {
	a := testApp()
	a.symbol, a.interval = "BTCUSDT", "1m"
	a.replay.active = true
	snap, bars := snapshotFixture(t, "long", "close-above")
	s := &series{forecastDraft: snap.Forecast}
	a.syncChanForecastSnapshot(s, bars, false)
	if s.forecastSnapshot.Created != 61000 {
		t.Fatalf("unexpected replay publication time %d", s.forecastSnapshot.Created)
	}
	bars = append(bars, market.Bar{T: 61000, O: 100, H: 103, L: 99, C: 102, V: 1})
	a.syncChanForecastSnapshot(s, bars, false)
	if s.forecastSnapshot.Status != "triggered" {
		t.Fatalf("replay did not advance: %+v", s.forecastSnapshot)
	}
}

func TestForecastSnapshotAdvanceAndAmbiguity(t *testing.T) {
	tests := []struct {
		name, side, rule string
		bar              market.Bar
		status, reason   string
	}{
		{"long trigger", "long", "close-above", market.Bar{T: 2000, O: 100, H: 103, L: 99, C: 102, V: 1}, "triggered", ""},
		{"short trigger", "short", "close-below", market.Bar{T: 2000, O: 100, H: 101, L: 97, C: 98, V: 1}, "triggered", ""},
		{"breakout below stop before entry", "long", "close-above", market.Bar{T: 2000, O: 100, H: 101, L: 97, C: 99, V: 1}, "waiting", ""},
		{"entry and stop", "long", "close-above", market.Bar{T: 2000, O: 100, H: 103, L: 97, C: 102, V: 1}, "invalidated", "entry-stop-same-bar"},
		{"entry and first target", "long", "close-above", market.Bar{T: 2000, O: 100, H: 106, L: 99, C: 102, V: 1}, "invalidated", "entry-target-same-bar"},
		{"missed", "long", "close-above", market.Bar{T: 2000, O: 100, H: 104, L: 99, C: 104, V: 1}, "invalidated", "entry-missed"},
		{"long retest", "long", "touch-then-close-above", market.Bar{T: 2000, O: 100, H: 103, L: 99, C: 102, V: 1}, "triggered", ""},
		{"short retest", "short", "touch-then-close-below", market.Bar{T: 2000, O: 100, H: 101, L: 97, C: 98, V: 1}, "triggered", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s, bars := snapshotFixture(t, tc.side, tc.rule)
			initial := s.selectedSide()
			s.resume(append(bars, tc.bar))
			if s.Status != tc.status || s.Reason != tc.reason {
				t.Fatalf("got %s %s", s.Status, s.Reason)
			}
			if got := s.selectedSide(); got.ZoneLow != initial.ZoneLow || got.ZoneHigh != initial.ZoneHigh || got.InvalidationPrice != initial.InvalidationPrice {
				t.Fatal("frozen prices changed")
			}
		})
	}
}

func TestForecastSnapshotPersistenceAndHistory(t *testing.T) {
	s, bars := snapshotFixture(t, "long", "close-above")
	path := filepath.Join(t.TempDir(), "snapshots.json")
	key := chanForecastSnapshotKey(s.Symbol, s.Interval, false, false, s.Side)
	var store chanForecastSnapshotStore
	store.load(path)
	if err := store.put(key, s); err != nil {
		t.Fatal(err)
	}
	var restored chanForecastSnapshotStore
	restored.load(path)
	got, ok := restored.entries[key]
	if !ok {
		t.Fatal("snapshot missing after restart")
	}
	bars = append(bars, market.Bar{T: 2000, O: 100, H: 103, L: 99, C: 102, V: 1}, market.Bar{T: 3000, O: 102, H: 106, L: 101, C: 105, V: 1}, market.Bar{T: 4000, O: 105, H: 111, L: 104, C: 110, V: 1})
	if !got.resume(bars) || got.Status != "target" || got.Ended != 4000 || !got.FirstTarget {
		t.Fatalf("incorrect replay: %+v", got)
	}
	if err := restored.put(key, got); err != nil {
		t.Fatal(err)
	}
	var again chanForecastSnapshotStore
	again.load(path)
	if again.entries[key].Status != "target" {
		t.Fatal("terminal state not preserved")
	}
	changed, _ := snapshotFixture(t, "long", "close-above")
	corrected := append([]market.Bar(nil), bars...)
	corrected[0].C = 100.5
	changed.resume(corrected)
	if changed.Reason != "history-changed" {
		t.Fatalf("correction: %s", changed.Reason)
	}
	missing, _ := snapshotFixture(t, "long", "close-above")
	missing.resume(bars[1:])
	if missing.Reason != "history-unavailable" {
		t.Fatalf("gap: %s", missing.Reason)
	}
}

func TestForecastSnapshotRestoreTerminalAndReplayIsolation(t *testing.T) {
	a := testApp()
	a.symbol, a.interval = "BTCUSDT", "1m"
	snap, bars := snapshotFixture(t, "long", "close-above")
	snap.end("stop", bars[0], "invalidated")
	a.forecastStore.load("")
	key := chanForecastSnapshotKey(a.symbol, a.interval, false, a.rth(), "long")
	if err := a.forecastStore.put(key, snap); err != nil {
		t.Fatal(err)
	}
	s := &series{forecastDraft: snap.Forecast}
	a.syncChanForecastSnapshot(s, bars, false)
	if s.forecastSnapshot.Status != "waiting" || s.forecastSnapshot.PreviousReason != "stop" || len(s.forecastHistory) != 1 {
		t.Fatalf("terminal state was not archived and renewed: %+v", s.forecastSnapshot)
	}
	a.syncChanForecastSnapshot(s, bars, false)
	if len(s.forecastHistory) != 1 {
		t.Fatal("duplicate history after another refresh")
	}
	a.replay.active = true
	a.syncChanForecastSnapshot(s, bars, false)
	if s.forecastSnapshot.Status != "waiting" {
		t.Fatalf("replay inherited live state: %+v", s.forecastSnapshot)
	}
	if a.forecastStore.entries[key].Status != "waiting" || len(a.forecastStore.history[key]) != 1 {
		t.Fatal("replay modified live state")
	}
	a.replay.active = false
	a.syncChanForecastSnapshot(s, bars, false)
	if s.forecastSnapshot.Status != "waiting" || len(s.forecastHistory) != 1 {
		t.Fatal("live state not restored after replay")
	}
}

func TestForecastSnapshotCorruptionDoesNotOverwrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "snapshots.json")
	const invalid = `{"version":1,"entries":`
	if err := os.WriteFile(path, []byte(invalid), 0o600); err != nil {
		t.Fatal(err)
	}
	var store chanForecastSnapshotStore
	store.load(path)
	s, _ := snapshotFixture(t, "long", "close-above")
	if err := store.put(chanForecastSnapshotKey(s.Symbol, s.Interval, false, false, s.Side), s); err == nil {
		t.Fatal("expected corrupt store to reject writes")
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != invalid {
		t.Fatalf("corrupt store was overwritten: %q, %v", data, err)
	}
}

func TestForecastSnapshotIgnoresChangingDraft(t *testing.T) {
	a := testApp()
	a.symbol, a.interval = "BTCUSDT", "1m"
	snap, bars := snapshotFixture(t, "long", "close-above")
	s := &series{forecastDraft: snap.Forecast}
	a.syncChanForecastSnapshot(s, bars, false)
	first := s.forecastSnapshot.selectedSide()
	s.forecastDraft.Long.ZoneLow = 120
	s.forecastDraft.Long.ZoneHigh = 122
	a.syncChanForecastSnapshot(s, bars, false)
	got := s.forecastSnapshot.selectedSide()
	if got.ZoneLow != first.ZoneLow || got.ZoneHigh != first.ZoneHigh || got.InvalidationPrice != first.InvalidationPrice {
		t.Fatalf("draft changed frozen setup: before=%+v after=%+v", first, got)
	}
}

func TestForecastSnapshotAutoRenewAndPersistHistory(t *testing.T) {
	a := testApp()
	a.symbol, a.interval = "BTCUSDT", "1m"
	a.file = filepath.Join(t.TempDir(), "settings.json")
	snap, bars := snapshotFixture(t, "long", "close-above")
	key := chanForecastSnapshotKey(a.symbol, a.interval, false, a.rth(), "long")
	a.forecastStore.load(a.chanForecastSnapshotPath())
	if err := a.forecastStore.put(key, snap); err != nil {
		t.Fatal(err)
	}
	bars = append(bars,
		market.Bar{T: 2000, O: 100, H: 103, L: 99, C: 102, V: 1},
		market.Bar{T: 3000, O: 102, H: 111, L: 101, C: 110, V: 1},
	)
	draft := snap.Forecast
	draft.LastClosedTime = 3000
	draft.Long.ZoneLow, draft.Long.ZoneHigh, draft.Long.TriggerPrice = 111, 113, 112
	draft.Long.InvalidationPrice, draft.Long.Targets[0].Price, draft.Long.Targets[1].Price = 108, 115, 120
	s := &series{forecastDraft: draft}
	a.syncChanForecastSnapshot(s, bars, false)
	if s.forecastSnapshot.Status != "waiting" || s.forecastSnapshot.selectedSide().ZoneLow != 111 ||
		len(s.forecastHistory) != 1 || s.forecastHistory[0].Reason != "target" || s.forecastHistory[0].Ended != 3000 {
		t.Fatalf("incorrect automatic renewal: snapshot=%+v history=%+v", s.forecastSnapshot, s.forecastHistory)
	}
	a.syncChanForecastSnapshot(s, bars, false)
	if len(s.forecastHistory) != 1 {
		t.Fatal("same setup archived twice")
	}
	var restored chanForecastSnapshotStore
	restored.load(a.chanForecastSnapshotPath())
	if restored.loadErr != nil || len(restored.history[key]) != 1 || restored.entries[key].selectedSide().ZoneLow != 111 {
		t.Fatalf("renewal was not persisted: %+v", restored)
	}
}

func TestForecastSnapshotRenewalWaitsForValidDraftAndFreshData(t *testing.T) {
	a := testApp()
	a.symbol, a.interval = "BTCUSDT", "1m"
	snap, bars := snapshotFixture(t, "long", "close-above")
	snap.end("stop", bars[0], "invalidated")
	key := chanForecastSnapshotKey(a.symbol, a.interval, false, a.rth(), "long")
	a.forecastStore.load("")
	if err := a.forecastStore.put(key, snap); err != nil {
		t.Fatal(err)
	}
	s := &series{forecastDraft: snap.Forecast}
	s.forecastDraft.Direction = "neutral"
	a.syncChanForecastSnapshot(s, bars, false)
	checkArchived := func(stage string) {
		t.Helper()
		if s.forecastSnapshotKey != "" || len(a.forecastStore.entries) != 0 || len(s.forecastHistory) != 1 || !s.forecastHistory[0].terminal() || s.forecastHistory[0].Reason != "stop" {
			t.Fatalf("%s: terminal setup must be archived once, without renewal", stage)
		}
	}
	checkArchived("neutral draft")
	s.forecastDraft.Direction = "long"
	s.forecastDraft.Long.Status = "insufficient"
	a.syncChanForecastSnapshot(s, bars, false)
	checkArchived("unavailable selected side")
	s.forecastDraft.Long.Status = "ready"
	s.forecastDraft.LastClosedTime = 999
	a.syncChanForecastSnapshot(s, bars, false)
	checkArchived("stale draft")
	s.forecastDraft.LastClosedTime = bars[0].T
	a.err = "offline"
	a.syncChanForecastSnapshot(s, bars, false)
	checkArchived("disconnected")
	a.err = ""
	a.syncChanForecastSnapshot(s, bars, false)
	if s.forecastSnapshot.Status != "waiting" || s.forecastSnapshotKey != key || len(s.forecastHistory) != 1 || s.forecastSnapshot.PreviousReason != "stop" {
		t.Fatal("did not renew when valid data returned")
	}
}

func TestForecastSnapshotHistoryGapAutoRenews(t *testing.T) {
	a := testApp()
	a.symbol, a.interval = "BTCUSDT", "1m"
	snap, bars := snapshotFixture(t, "long", "close-above")
	snap.end("history-unavailable", bars[0], "invalidated")
	key := chanForecastSnapshotKey(a.symbol, a.interval, false, a.rth(), "long")
	a.forecastStore.load("")
	if err := a.forecastStore.put(key, snap); err != nil {
		t.Fatal(err)
	}
	s := &series{forecastDraft: snap.Forecast}
	a.loading = true
	a.syncChanForecastSnapshot(s, bars, false)
	if s.forecastSnapshotKey != "" || len(s.forecastHistory) != 1 || len(a.forecastStore.entries) != 0 {
		t.Fatal("invalidated setup remained active while waiting for fresh data")
	}
	a.loading = false
	a.syncChanForecastSnapshot(s, bars, false)
	if s.forecastSnapshot.terminal() || len(s.forecastHistory) != 1 || s.forecastHistory[0].Reason != "history-unavailable" {
		t.Fatal("valid fresh draft did not automatically replace the invalidated setup")
	}
}

func TestForecastSnapshotHistoryBoundedAndIsolated(t *testing.T) {
	snap, _ := snapshotFixture(t, "long", "close-above")
	snap.end("stop", snap.Last.toMarketBar(), "invalidated")
	var history []chanForecastSnapshot
	for i := range chanForecastHistoryLimit + 3 {
		item := snap
		item.Created += int64(i)
		history = appendChanForecastHistory(history, item)
	}
	if len(history) != chanForecastHistoryLimit || history[0].Created != snap.Created+3 {
		t.Fatalf("history limit not enforced: %+v", history)
	}
	path := filepath.Join(t.TempDir(), "snapshots.json")
	var store chanForecastSnapshotStore
	store.load(path)
	key := chanForecastSnapshotKey(snap.Symbol, snap.Interval, false, false, "long")
	other := chanForecastSnapshotKey(snap.Symbol, snap.Interval, false, false, "short")
	next, _ := snapshotFixture(t, "long", "close-above")
	store.history[key] = history
	if err := store.put(key, next); err != nil {
		t.Fatal(err)
	}
	var restored chanForecastSnapshotStore
	restored.load(path)
	if restored.loadErr != nil || len(restored.history[key]) != chanForecastHistoryLimit || len(restored.history[other]) != 0 {
		t.Fatalf("history persistence or side isolation failed: %v", restored.loadErr)
	}
}

func TestForecastSnapshotHistoryInDetailPanel(t *testing.T) {
	a := withIndicators("chan")
	a.interval = "1m"
	a.bars = fakeBars(120, 60_000)
	ind := &a.indicators[0]
	s := a.seriesFor(ind)
	fixture, _ := snapshotFixture(t, "long", "close-above")
	f := fixture.Forecast
	f.Context.Symbol, f.Context.Interval = a.symbol, a.interval
	bars, _ := splitChanBars(a.bars, a.interval, time.Now().UnixMilli()+a.clock, false)
	f.LastClosedTime = bars[len(bars)-1].T
	snap, ok := newChanForecastSnapshot(f, "long", bars, ind.Params[0] != 0, a.rth(), time.Now().UnixMilli(), chanForecastSnapshot{})
	if !ok {
		t.Fatal("invalid panel snapshot")
	}
	ended := snap
	ended.end("stop", bars[len(bars)-1], "invalidated")
	key := chanForecastSnapshotKey(a.symbol, a.interval, ind.Params[0] != 0, a.rth(), "long")
	a.forecastStore.load("")
	if err := a.forecastStore.replace(key, snap, &ended); err != nil {
		t.Fatal(err)
	}
	s.forecastDraft = f
	s.forecastHistoryOpen = true
	a.chanForecastPick, a.chanForecastGen = 1, a.gen
	tt := newTester(a, true)
	click(t, tt, "缠论")
	if !tt.HasText("当前方案（价位已冻结）") || !tt.HasText("方案历史（1）") {
		t.Fatalf("missing snapshot labels: %v", tt.Texts())
	}
	if !tt.HasText("生成 " + time.UnixMilli(ended.Created).In(a.set.Chart.loc()).Format("01-02 15:04") + " · 已失效 · 触及止损") {
		t.Fatalf("missing history details: %v", tt.Texts())
	}
	if tt.HasText("确认后生成新方案") || tt.HasText("历史数据异常，请确认后继续") {
		t.Fatalf("manual confirmation remains in the snapshot panel: %v", tt.Texts())
	}
}

func TestForecastSnapshotInvalidatedSetupRemovedFromDetailPanel(t *testing.T) {
	a := withIndicators("chan")
	a.interval = "1m"
	a.bars = fakeBars(120, 60_000)
	a.loading = true
	ind := &a.indicators[0]
	s := a.seriesFor(ind)
	fixture, _ := snapshotFixture(t, "long", "close-above")
	f := fixture.Forecast
	f.Context.Symbol, f.Context.Interval = a.symbol, a.interval
	bars, _ := splitChanBars(a.bars, a.interval, time.Now().UnixMilli()+a.clock, false)
	f.LastClosedTime = bars[len(bars)-1].T
	snap, ok := newChanForecastSnapshot(f, "long", bars, ind.Params[0] != 0, a.rth(), time.Now().UnixMilli(), chanForecastSnapshot{})
	if !ok {
		t.Fatal("invalid panel snapshot")
	}
	snap.end("history-unavailable", bars[len(bars)-1], "invalidated")
	key := chanForecastSnapshotKey(a.symbol, a.interval, ind.Params[0] != 0, a.rth(), "long")
	a.forecastStore.load("")
	if err := a.forecastStore.put(key, snap); err != nil {
		t.Fatal(err)
	}
	s.forecastDraft = f
	s.forecastHistoryOpen = true
	a.syncChanForecastSnapshot(s, bars, false)
	tt := newTester(a, true)
	click(t, tt, "缠论")
	if tt.HasText("当前方案（价位已冻结）") {
		t.Fatalf("invalidated setup is still visible: %v", tt.Texts())
	}
	if !tt.HasText("方案历史（1）") || !tt.HasText("历史K线断档，无法继续跟踪") {
		t.Fatalf("invalidated setup was not retained as history: %v", tt.Texts())
	}
}
