package main

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"candle/market"
	"candle/wave"
)

func TestWaveSnapshotPersistenceTargetInvalidationAndRevision(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	a := testAppFrom(defaultSettings())
	a.file = path
	defer a.close()
	wk, _ := kindOf("wave")
	a.addIndicator(wk)
	ind := a.findIndicatorByKind("wave")

	bars := fakeBars(220, 3_600_000)
	// Align bars so bar[219] closed 3h ago, and set a.clock so snapshot is created right after bar[219] closes.
	shift := time.Now().Add(-4*time.Hour).UnixMilli() - bars[len(bars)-1].T
	for i := range bars {
		bars[i].T += shift
	}
	a.clock = bars[len(bars)-1].T + 3_600_000 + 1000 - time.Now().UnixMilli()
	a.bars = bars
	s := a.seriesFor(ind)
	if s.wave == nil || s.wave.snapshot == nil {
		t.Fatal("expected live wave snapshot created on closed bars")
	}
	snap1 := *s.wave.snapshot
	if snap1.Status != "active" {
		t.Fatalf("expected active initial snapshot, got %s", snap1.Status)
	}

	// Simulate application restart: new application loading from the same settings path at current time.
	b := testAppFrom(defaultSettings())
	b.file = path
	defer b.close()
	b.addIndicator(wk)
	indB := b.findIndicatorByKind("wave")
	b.bars = append([]market.Bar(nil), bars...)

	// Append a closed bar that opened AFTER snap1.AsOf and explicitly breaches the frozen defense price.
	nextBar := bars[len(bars)-1]
	nextBar.T += 3_600_000 + 2000 // opens strictly after snap1.AsOf, closed >2h ago
	nextBar.T = (nextBar.T / 3_600_000) * 3_600_000
	if nextBar.T < snap1.AsOf {
		nextBar.T += 3_600_000
	}
	if snap1.DefenseBreach == "below" {
		nextBar.L = snap1.DefensePrice * 0.9
		nextBar.C = snap1.DefensePrice * 0.92
	} else {
		nextBar.H = snap1.DefensePrice * 1.1
		nextBar.C = snap1.DefensePrice * 1.08
	}
	b.bars = append(b.bars, nextBar)
	sb := b.seriesFor(indB)
	if sb.wave == nil || sb.wave.snapshot == nil {
		t.Fatal("expected snapshot restored and advanced after restart")
	}
	// Either invalidated or immediately rolled into a fresh snapshot with 1 archived history item!
	if sb.wave.snapshot.Status != "invalidated" && len(sb.wave.snapshotHist) == 0 {
		t.Fatalf("expected breach tracked as invalidated or archived history, got status=%s hist=%d",
			sb.wave.snapshot.Status, len(sb.wave.snapshotHist))
	}
	if len(sb.wave.snapshotHist) > 0 && sb.wave.snapshotHist[0].Status != "invalidated" {
		t.Fatalf("expected archived snapshot invalidated, got %s", sb.wave.snapshotHist[0].Status)
	}

	// Historical bar revision detection: mutate an earlier bar inside Tail and verify "revised" status.
	store := waveSnapshotStore{}
	store.load(filepath.Join(dir, "wave_snapshots.json"))
	mutBars := append([]market.Bar(nil), bars...)
	mutBars[len(mutBars)-5].C += 123.45
	testSnap := snap1
	testSnap.Status = "active"
	testSnap.EndedAt = 0
	testSnap.EndReason = ""
	if !testSnap.resume(mutBars, 3_600_000) || testSnap.Status != "revised" || testSnap.EndReason != "history-changed" {
		t.Fatalf("expected history-changed revision detection, got status=%s reason=%s", testSnap.Status, testSnap.EndReason)
	}
}

func TestWaveReplayIsolationAndRewindReset(t *testing.T) {
	dir := t.TempDir()
	a := testAppFrom(defaultSettings())
	a.file = filepath.Join(dir, "settings.json")
	wk, _ := kindOf("wave")
	a.addIndicator(wk)
	ind := a.findIndicatorByKind("wave")

	bars := fakeBars(220, 3_600_000)
	shift := time.Now().Add(-4*time.Hour).UnixMilli() - bars[len(bars)-1].T
	for i := range bars {
		bars[i].T += shift
	}
	a.bars = bars
	sLive := a.seriesFor(ind)
	if sLive.wave == nil || sLive.wave.snapshot == nil {
		t.Fatal("expected live snapshot")
	}
	liveSnapBefore := *sLive.wave.snapshot

	// Enter replay at cut=150; live snapshot store must NOT change.
	a.cutAt(150)
	sReplay := a.seriesFor(ind)
	if !sReplay.wave.usedReplay || sReplay.wave.snapshot == nil {
		t.Fatalf("expected isolated replay snapshot, usedReplay=%v snap=%+v", sReplay.wave.usedReplay, sReplay.wave.snapshot)
	}
	if sReplay.wave.snapshot.AsOf != bars[150].T+3_600_000 {
		t.Fatalf("replay snapshot AsOf mismatch: got %d want %d", sReplay.wave.snapshot.AsOf, bars[150].T+3_600_000)
	}

	// Step forward 5 bars, verify snapshot advances cleanly; then step backward (rewind) and verify reset.
	for i := 0; i < 5; i++ {
		if !a.replayStep(1) {
			t.Fatal("expected replayStep(1) to advance")
		}
		_ = a.seriesFor(ind)
	}
	if !a.replayStep(-3) {
		t.Fatal("expected replayStep(-3) to rewind")
	}
	sRewound := a.seriesFor(ind)
	if sRewound.wave.snapshot == nil || sRewound.wave.replayThru != bars[152].T {
		t.Fatalf("rewind did not reset replayThru to bar 152: thru=%d want=%d", sRewound.wave.replayThru, bars[152].T)
	}

	// Exit replay and verify live store remained completely untouched.
	a.exitReplay()
	store := waveSnapshotStore{}
	store.load(filepath.Join(dir, "wave_snapshots.json"))
	if got, ok := store.entries[sLive.wave.snapshotKey]; !ok || got.AsOf != liveSnapBefore.AsOf {
		t.Fatalf("replay leaked into persisted live snapshot store: ok=%v got=%+v", ok, got)
	}
}

func TestWaveFormingBarExclusionAndStoreCap(t *testing.T) {
	a := testApp()
	wk, _ := kindOf("wave")
	a.addIndicator(wk)
	ind := a.findIndicatorByKind("wave")

	// Set last bar open time to "now" (forming unclosed candle).
	nowHour := time.Now().UnixMilli() / 3_600_000 * 3_600_000
	bars := fakeBars(180, 3_600_000)
	shift := nowHour - bars[len(bars)-1].T
	for i := range bars {
		bars[i].T += shift
	}
	a.bars = append([]market.Bar(nil), bars...)
	s1 := a.seriesFor(ind)
	res1, _ := a.activeWaveResult(s1)

	// Extreme spike on unclosed forming bar must not change closed wave chain or snapshot AsOf.
	a.bars[len(a.bars)-1].H *= 3.0
	a.bars[len(a.bars)-1].L *= 0.2
	a.bars[len(a.bars)-1].C *= 2.5
	s2 := a.seriesFor(ind)
	res2, _ := a.activeWaveResult(s2)
	if res1.Chain != res2.Chain || res1.LatestDate != res2.LatestDate {
		t.Fatalf("unclosed forming bar altered closed wave result: (%s,%s) vs (%s,%s)",
			res1.Chain, res1.LatestDate, res2.Chain, res2.LatestDate)
	}

	// Verify bounded eviction at waveSnapshotMaxEntries (128).
	store := waveSnapshotStore{}
	for i := 0; i < waveSnapshotMaxEntries+20; i++ {
		key := fmt.Sprintf("SYM%d|crypto|1h|default|none|hash", i)
		snap := waveSnapshot{
			Symbol:       fmt.Sprintf("SYM%d", i),
			Timeframe:    "1h",
			ConfigHash:   "hash",
			AsOf:         int64(i + 1),
			Through:      int64(i + 1),
			Direction:    1,
			Phase:        "3",
			Status:       "active",
			DefensePrice: 100,
			Degree:       wave.Degree1H,
			Tail:         []savedChanBar{{T: int64(i + 1), O: 100, H: 101, L: 99, C: 100, V: 10}},
		}
		_ = store.put(key, snap, nil)
	}
	if len(store.entries) != waveSnapshotMaxEntries {
		t.Fatalf("expected bounded snapshot store size %d, got %d", waveSnapshotMaxEntries, len(store.entries))
	}
}
