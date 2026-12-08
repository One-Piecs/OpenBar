package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"candle/market"
)

func TestChanPlanLifecycle(t *testing.T) {
	p := chanPlan{long: true, trigger: 100, entryLow: 100, entryHigh: 101, stop: 95, target1: 109, target2: 115, through: 1, previousClose: 99, status: "waiting"}
	p.advance(market.Bar{T: 1, C: 100, H: 101, L: 99})
	if p.status != "waiting" {
		t.Fatal("creation bar changed plan")
	}
	p.advance(market.Bar{T: 2, C: 100.5, H: 101, L: 99})
	if p.status != "triggered" {
		t.Fatalf("expected trigger: %+v", p)
	}
	p.advance(market.Bar{T: 3, C: 104, H: 116, L: 94})
	if p.status != "invalidated" {
		t.Fatalf("ambiguous stop and target: %+v", p)
	}
	p.advance(market.Bar{T: 4, C: 110, H: 120, L: 110})
	if p.status != "invalidated" {
		t.Fatal("terminal status changed")
	}
}
func TestChanPlanExpiryAndTargets(t *testing.T) {
	p := chanPlan{long: false, trigger: 100, entryLow: 99, entryHigh: 100, stop: 105, target1: 91, target2: 85, through: 1, previousClose: 101, status: "waiting"}
	p.advance(market.Bar{T: 2, C: 99.5, H: 101, L: 99})
	if p.status != "triggered" {
		t.Fatalf("short trigger %+v", p)
	}
	p.advance(market.Bar{T: 3, C: 90, H: 99, L: 84})
	if p.status != "target" {
		t.Fatalf("target %+v", p)
	}
	q := chanPlan{long: true, trigger: 100, entryLow: 100, entryHigh: 101, stop: 90, target1: 120, target2: 130, through: 1, previousClose: 95, status: "waiting"}
	for i := 2; i <= 13; i++ {
		q.advance(market.Bar{T: int64(i), C: 95, H: 96, L: 94})
	}
	if q.status != "invalidated" || q.evaluated != 12 {
		t.Fatalf("expiry %+v", q)
	}
}

func TestChanPlansRebuild(t *testing.T) {
	bars := fakeBars(300, 60000)
	plans := rebuildChanPlans(bars, false)
	for _, p := range plans {
		if p.status == "" || p.generated > bars[len(bars)-1].T || p.stop <= 0 || p.target1 <= 0 || p.target2 <= 0 {
			t.Fatalf("plan %+v", p)
		}
	}
	if plans[0].entryLow <= plans[0].stop || plans[1].entryHigh >= plans[1].stop {
		t.Fatalf("invalid levels %+v", plans)
	}
}

func TestChanPlansResumeRollingWindow(t *testing.T) {
	bars := fakeBars(80, 60000)
	original := rebuildChanPlans(bars[:60], false)
	next, ok := resumeChanPlans(bars[10:70], false, original, bars[59], bars[:60])
	if !ok {
		t.Fatal("overlapping history should resume")
	}
	for _, p := range next {
		if p.through != bars[69].T {
			t.Fatalf("last evaluated time %+v", p)
		}
	}
	changed := append([]market.Bar(nil), bars[10:70]...)
	changed[25].C += 1
	if _, ok := resumeChanPlans(changed, false, original, bars[59], bars[:60]); ok {
		t.Fatal("accepted corrected overlap")
	}
	if _, ok := resumeChanPlans(bars[61:70], false, original, bars[59], bars[:60]); ok {
		t.Fatal("accepted missing checkpoint")
	}
}

func TestChanPlanControlsVisible(t *testing.T) {
	a := withIndicators("chan")
	a.bars = fakeBars(100, 60000)
	ind := &a.indicators[0]
	s := a.seriesFor(ind)
	s.planReady = true
	s.plans[0] = chanPlan{long: true, entryLow: 100, entryHigh: 101, trigger: 100, stop: 95, target1: 110, target2: 115, status: "waiting"}
	tt := newTester(a, true)
	tt.Frame()
	if _, ok := tt.Find("预判"); !ok {
		t.Fatal("forecast mode control missing")
	}
	if _, ok := tt.Find("计划"); !ok {
		t.Fatal("plan mode control missing")
	}
	a.chanShowPlan = true
	tt.Frame()
	tt.Frame()
	if _, ok := tt.Find("做多"); !ok {
		t.Fatal("long control missing")
	}
	if _, ok := tt.Find("做空"); !ok {
		t.Fatal("short control missing")
	}
}

type planOfflineTransport struct{}

func (planOfflineTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("offline test")
}

func newPlanTestApp(settingsFile, sym, iv string) *application {
	return newPlanTestAppWithBasis(settingsFile,sym,iv,true)
}

func newPlanTestAppWithBasis(settingsFile,sym,iv string,legacy bool)*application{
	bin := market.Binance{HTTP: &http.Client{Transport: planOfflineTransport{}}}
	cfg:=defaultSettings()
	cfg.HubOff,cfg.HubV2=false,legacy
	a := newApplication(cfg, settingsFile, bin, func(f func()) { f() })
	a.spawn = func(func()) {}
	a.open(sym, iv)
	k, _ := kindOf("chan")
	a.addIndicator(k)
	a.loading, a.atStart, a.stream = false, true, live
	a.spawn = func(f func()) { f() }
	return a
}

func closedTestBars(n int, ivMs int64) []market.Bar {
	bars := fakeBars(n, ivMs)
	shift := int64(200) * ivMs
	for i := range bars {
		bars[i].T -= shift
	}
	return bars
}

func TestChanPlanPersistenceAcrossRestart(t *testing.T) {
	dir := t.TempDir()
	settingsFile := filepath.Join(dir, "settings.json")
	planFile := filepath.Join(dir, "chan_plans.json")

	// Deterministic historical bars with US Session tags preserved across disk round-trip.
	bars := closedTestBars(150, 3_600_000)
	for i := range bars {
		if i%3 == 0 {
			bars[i].Session = "regular"
		}
	}
	bars[75].Session = "regular"
	bars[79].Session = "regular"

	// 1. Save natural plans on bars[:80] from one app instance and resume in a fresh instance.
	a1 := newPlanTestApp(settingsFile, "US:AAPL", "1h")
	a1.bars = slices.Clone(bars[:80])
	s1 := a1.seriesFor(&a1.indicators[0])
	if !s1.planReady {
		t.Fatal("expected initial plans ready")
	}
	if _, err := os.Stat(planFile); err != nil {
		t.Fatalf("expected persisted plan file: %v", err)
	}
	entry, ok := a1.planStore.get(planFile, "US:AAPL", "1h", false, false)
	if !ok || entry.Last.S != "regular" || len(entry.Tail) != chanPlanTailBars {
		t.Fatalf("unexpected saved entry: ok=%v last=%+v tail=%d", ok, entry.Last, len(entry.Tail))
	}

	wantResumed, ok := resumeChanPlans(bars[10:90], false, s1.plans, bars[79], bars[:80])
	if !ok {
		t.Fatal("expected helper resumeChanPlans to succeed")
	}
	a2 := newPlanTestApp(settingsFile, "US:AAPL", "1h")
	a2.bars = slices.Clone(bars[10:90])
	s2 := a2.seriesFor(&a2.indicators[0])
	if !s2.planReady {
		t.Fatal("expected restarted app plans ready")
	}
	for side := range 2 {
		if s2.plans[side].generated != wantResumed[side].generated ||
			s2.plans[side].through != wantResumed[side].through ||
			s2.plans[side].status != wantResumed[side].status ||
			s2.plans[side].entryLow != wantResumed[side].entryLow ||
			s2.plans[side].stop != wantResumed[side].stop ||
			s2.plans[side].target2 != wantResumed[side].target2 {
			t.Fatalf("side %d mismatch across restart: got %+v want %+v", side, s2.plans[side], wantResumed[side])
		}
	}

	// 2. Custom frozen waiting plan distinct from cold rebuild: restart advances status while preserving levels.
	customSettings := filepath.Join(t.TempDir(), "settings.json")
	customBars := make([]market.Bar, 70)
	baseT := bars[0].T
	for i := range customBars {
		customBars[i] = market.Bar{
			T: baseT + int64(i)*3_600_000,
			O: 100, H: 100.5, L: 99.5, C: 100, V: 500,
			Session: "regular",
		}
	}
	// Bar 60 triggers the waiting long plan cleanly without touching stop/targets through bar 69.
	customBars[60] = market.Bar{T: baseT + 60*3_600_000, O: 100, H: 103, L: 99.8, C: 102, V: 700, Session: "regular"}

	frozen := [2]chanPlan{
		{
			long:          true,
			entryLow:      101,
			entryHigh:     104,
			trigger:       101,
			stop:          88,
			target1:       118,
			target2:       130,
			atr:           2,
			generated:     customBars[55].T,
			through:       customBars[59].T,
			anchorTime:    customBars[50].T,
			previousClose: customBars[59].C,
			evaluated:     1,
			status:        "waiting",
		},
		{
			long:          false,
			entryLow:      96,
			entryHigh:     98,
			trigger:       98,
			stop:          112,
			target1:       84,
			target2:       74,
			atr:           2,
			generated:     customBars[55].T,
			through:       customBars[59].T,
			anchorTime:    customBars[50].T,
			previousClose: customBars[59].C,
			evaluated:     1,
			status:        "waiting",
		},
	}
	cold := rebuildChanPlans(customBars[10:70], false)
	if cold[0].entryLow == frozen[0].entryLow && cold[0].stop == frozen[0].stop {
		t.Fatal("test setup expected custom plan levels distinct from cold rebuild")
	}

	var writer chanPlanStore
	customPlanFile := filepath.Join(filepath.Dir(customSettings), "chan_plans.json")
	if err := writer.put(customPlanFile, "US:AAPL", "1h", false, false, frozen, customBars[:60]); err != nil {
		t.Fatalf("put custom frozen plan: %v", err)
	}

	restarted := newPlanTestApp(customSettings, "US:AAPL", "1h")
	restarted.bars = slices.Clone(customBars[10:70])
	sr := restarted.seriesFor(&restarted.indicators[0])
	if !sr.planReady {
		t.Fatal("expected restarted app to resume custom plan")
	}
	if sr.plans[0].status != "triggered" ||
		sr.plans[0].entryLow != frozen[0].entryLow ||
		sr.plans[0].stop != frozen[0].stop ||
		sr.plans[0].target1 != frozen[0].target1 ||
		sr.plans[0].target2 != frozen[0].target2 ||
		sr.plans[0].through != customBars[69].T {
		t.Fatalf("long frozen plan not preserved/advanced cleanly: %+v", sr.plans[0])
	}
	updated, ok := restarted.planStore.get(customPlanFile, "US:AAPL", "1h", false, false)
	if !ok || updated.Plans[0].Status != "triggered" || updated.Plans[0].Through != customBars[69].T {
		t.Fatalf("expected advanced checkpoint saved back to disk: ok=%v entry=%+v", ok, updated)
	}
}

func TestChanPlanPersistenceInvalidationAndFallback(t *testing.T) {
	dir := t.TempDir()
	settingsFile := filepath.Join(dir, "settings.json")
	planFile := filepath.Join(dir, "chan_plans.json")
	bars := closedTestBars(160, 3_600_000)
	for i := range bars {
		bars[i].Session = "regular"
	}

	// Custom frozen waiting plan saved on bars[:60] with distinct levels.
	frozen := rebuildChanPlans(bars[:60], false)
	frozen[0].stop = frozen[0].entryLow * 0.5
	frozen[0].target1 = frozen[0].entryHigh * 1.5
	frozen[0].target2 = frozen[0].entryHigh * 1.8

	var writer chanPlanStore
	if err := writer.put(planFile, "US:AAPL", "1h", false, false, frozen, bars[:60]); err != nil {
		t.Fatalf("put frozen plan: %v", err)
	}

	// 1. Overlapping Session revision forces rebuild instead of resuming stale snapshot.
	revised := slices.Clone(bars[10:75])
	revised[35].Session = "post" // bar index 45 in original tail changed Session
	a1 := newPlanTestApp(settingsFile, "US:AAPL", "1h")
	a1.bars = revised
	s1 := a1.seriesFor(&a1.indicators[0])
	want1 := rebuildChanPlans(revised, false)
	if s1.plans[0].stop == frozen[0].stop || s1.plans[0].stop != want1[0].stop {
		t.Fatalf("expected fallback rebuild on overlap revision: got %+v want %+v", s1.plans[0], want1[0])
	}

	// 2. Overlapping price revision also forces rebuild.
	if err := writer.put(planFile, "US:AAPL", "1h", false, false, frozen, bars[:60]); err != nil {
		t.Fatalf("re-put frozen plan: %v", err)
	}
	priceChanged := slices.Clone(bars[10:75])
	priceChanged[20].C += 25
	a2 := newPlanTestApp(settingsFile, "US:AAPL", "1h")
	a2.bars = priceChanged
	s2 := a2.seriesFor(&a2.indicators[0])
	want2 := rebuildChanPlans(priceChanged, false)
	if s2.plans[0].stop == frozen[0].stop || s2.plans[0].stop != want2[0].stop {
		t.Fatalf("expected fallback rebuild on price revision: got %+v want %+v", s2.plans[0], want2[0])
	}

	// 3. Checkpoint scrolled off loaded window (starts at bars[65] > bars[59]) cleanly rebuilds.
	if err := writer.put(planFile, "US:AAPL", "1h", false, false, frozen, bars[:60]); err != nil {
		t.Fatalf("re-put frozen plan for off-window test: %v", err)
	}
	a3 := newPlanTestApp(settingsFile, "US:AAPL", "1h")
	a3.bars = slices.Clone(bars[65:130])
	s3 := a3.seriesFor(&a3.indicators[0])
	want3 := rebuildChanPlans(bars[65:130], false)
	if !s3.planReady || s3.plans[0].stop != want3[0].stop {
		t.Fatalf("expected rebuild when checkpoint rolled off window: got %+v want %+v", s3.plans[0], want3[0])
	}
	reloaded, ok := a3.planStore.get(planFile, "US:AAPL", "1h", false, false)
	if !ok || reloaded.Last.T != bars[129].T {
		t.Fatalf("expected store updated after rebuild: ok=%v last=%+v", ok, reloaded.Last)
	}
}

func TestChanPlanPersistenceReplayAndKeyIsolation(t *testing.T) {
	dir := t.TempDir()
	settingsFile := filepath.Join(dir, "settings.json")
	planFile := filepath.Join(dir, "chan_plans.json")
	bars := closedTestBars(120, 3_600_000)

	a := newPlanTestApp(settingsFile, "US:AAPL", "1h")
	a.bars = slices.Clone(bars[:80])
	sLive := a.seriesFor(&a.indicators[0])
	if !sLive.planReady {
		t.Fatal("expected initial live plan ready")
	}
	livePlans := sLive.plans
	beforeReplay, err := os.ReadFile(planFile)
	if err != nil {
		t.Fatalf("read plan file: %v", err)
	}

	// Entering Replay computes cut plans in memory without clobbering chan_plans.json.
	a.replay.active = true
	a.bars = slices.Clone(bars[:40])
	sReplay := a.seriesFor(&a.indicators[0])
	if !sReplay.planReady || sReplay.planLast.T != bars[39].T {
		t.Fatalf("expected replay plan at bar 39, got ready=%v last=%d", sReplay.planReady, sReplay.planLast.T)
	}
	duringReplay, err := os.ReadFile(planFile)
	if err != nil {
		t.Fatalf("read plan file during replay: %v", err)
	}
	if !bytes.Equal(beforeReplay, duringReplay) {
		t.Fatal("replay modified persisted chan_plans.json")
	}

	// Exiting Replay with newer bars resumes the pre-replay checkpoint rather than rebuilding from replay cut.
	wantAfterReplay, ok := resumeChanPlans(bars[:85], false, livePlans, bars[79], bars[:80])
	if !ok {
		t.Fatal("expected post-replay resume")
	}
	a.replay.active = false
	a.bars = slices.Clone(bars[:85])
	sAfter := a.seriesFor(&a.indicators[0])
	if !sAfter.planReady || sAfter.plans[0].generated != wantAfterReplay[0].generated || sAfter.plans[0].through != bars[84].T {
		t.Fatalf("post-replay mismatch: got %+v want %+v", sAfter.plans[0], wantAfterReplay[0])
	}

	// old=false vs old=true and CME:NQ rth=false vs rth=true keys coexist independently across restarts.
	aNew := newPlanTestApp(settingsFile, "CME:NQ", "1h")
	aNew.set.FuturesRTH = false
	aNew.indicators[0].Params[0] = 0
	aNew.bars = slices.Clone(bars[:80])
	_ = aNew.seriesFor(&aNew.indicators[0])

	aOld := newPlanTestApp(settingsFile, "CME:NQ", "1h")
	aOld.set.FuturesRTH = false
	aOld.indicators[0].Params[0] = 1
	aOld.bars = slices.Clone(bars[:80])
	_ = aOld.seriesFor(&aOld.indicators[0])

	aRTH := newPlanTestApp(settingsFile, "CME:NQ", "1h")
	aRTH.set.FuturesRTH = true
	aRTH.indicators[0].Params[0] = 0
	aRTH.bars = slices.Clone(bars[:80])
	_ = aRTH.seriesFor(&aRTH.indicators[0])

	aUSRTH := newPlanTestApp(settingsFile, "US:AAPL", "1h")
	aUSRTH.set.StocksETH = false
	aUSRTH.indicators[0].Params[0] = 0
	aUSRTH.bars = slices.Clone(bars[:80])
	_ = aUSRTH.seriesFor(&aUSRTH.indicators[0])

	var reader chanPlanStore
	for _, tc := range []struct {
		sym, iv  string
		old, rth bool
	}{
		{"US:AAPL", "1h", false, true},
		{"US:AAPL", "1h", false, false},
		{"CME:NQ", "1h", false, false},
		{"CME:NQ", "1h", true, false},
		{"CME:NQ", "1h", false, true},
	} {
		if _, ok := reader.get(planFile, tc.sym, tc.iv, tc.old, tc.rth); !ok {
			t.Fatalf("missing isolated key %+v", tc)
		}
	}
}

func TestChanPlanStoreCorruptionPruningAndOrdering(t *testing.T) {
	dir := t.TempDir()
	planFile := filepath.Join(dir, "chan_plans.json")

	// 1. Corrupt JSON and wrong version load cleanly as empty.
	if err := os.WriteFile(planFile, []byte("{broken json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if entries := loadChanPlanEntries(planFile); len(entries) != 0 {
		t.Fatalf("expected empty entries for corrupt JSON, got %d", len(entries))
	}
	if err := os.WriteFile(planFile, []byte(`{"version":999,"entries":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if entries := loadChanPlanEntries(planFile); len(entries) != 0 {
		t.Fatalf("expected empty entries for mismatched version, got %d", len(entries))
	}

	// 2. Partial corruption preserves valid entries and drops malformed entries.
	bars := closedTestBars(150, 3_600_000)
	plans := rebuildChanPlans(bars[:80], false)
	validEntry := savedChanPlanEntry{
		Symbol:    "BTCUSDT",
		Interval:  "1h",
		UpdatedAt: 100,
		Last:      savedBarFrom(bars[79]),
		Tail:      []savedChanBar{savedBarFrom(bars[78]), savedBarFrom(bars[79])},
		Plans:     [2]savedChanPlan{savedPlanFrom(plans[0]), savedPlanFrom(plans[1])},
	}
	badEntry := validEntry
	badEntry.Symbol = "ETHUSDT"
	badEntry.Plans[0].Stop = badEntry.Plans[0].EntryHigh + 1 // invalid long stop above entry
	raw, err := json.Marshal(savedChanPlanFile{
		Version: chanPlanStoreVersion,
		Entries: map[string]savedChanPlanEntry{
			chanPlanStoreKey("BTCUSDT", "1h", false, false): validEntry,
			chanPlanStoreKey("ETHUSDT", "1h", false, false): badEntry,
			"MISMATCH|1h|new|eth":                           validEntry,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(planFile, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	loaded := loadChanPlanEntries(planFile)
	if len(loaded) != 1 {
		t.Fatalf("expected 1 valid entry kept, got %d", len(loaded))
	}
	if _, ok := loaded[chanPlanStoreKey("BTCUSDT", "1h", false, false)]; !ok {
		t.Fatal("valid entry dropped during partial corruption load")
	}

	// 3. No-op put with same plans + tail skips rewriting file, and stale put does not overwrite newer checkpoint.
	cleanFile := filepath.Join(t.TempDir(), "chan_plans.json")
	var clock int64 = 1000
	store := chanPlanStore{now: func() int64 {
		clock += 10
		return clock
	}}
	if err := store.put(cleanFile, "BTCUSDT", "1h", false, false, plans, bars[:80]); err != nil {
		t.Fatal(err)
	}
	info1, err := os.Stat(cleanFile)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(15 * time.Millisecond)
	if err := store.put(cleanFile, "BTCUSDT", "1h", false, false, plans, bars[:80]); err != nil {
		t.Fatal(err)
	}
	info2, err := os.Stat(cleanFile)
	if err != nil {
		t.Fatal(err)
	}
	if !info1.ModTime().Equal(info2.ModTime()) {
		t.Fatalf("identical state caused redundant disk write: %v vs %v", info1.ModTime(), info2.ModTime())
	}

	newerPlans := rebuildChanPlans(bars[:85], false)
	if err := store.put(cleanFile, "BTCUSDT", "1h", false, false, newerPlans, bars[:85]); err != nil {
		t.Fatal(err)
	}
	// Stale earlier bar must not overwrite bar 84 checkpoint.
	if err := store.put(cleanFile, "BTCUSDT", "1h", false, false, plans, bars[:80]); err != nil {
		t.Fatal(err)
	}
	got, ok := store.get(cleanFile, "BTCUSDT", "1h", false, false)
	if !ok || got.Last.T != bars[84].T {
		t.Fatalf("stale put overwrote newer checkpoint: ok=%v got.Last.T=%d want=%d", ok, got.Last.T, bars[84].T)
	}

	// 4. Pruning caps entries at chanPlanMaxEntries keeping newest UpdatedAt.
	pruneFile := filepath.Join(t.TempDir(), "chan_plans.json")
	var ts int64
	pruneStore := chanPlanStore{now: func() int64 {
		ts++
		return ts
	}}
	for i := range chanPlanMaxEntries + 10 {
		sym := fmt.Sprintf("SYM%03dUSDT", i)
		if err := pruneStore.put(pruneFile, sym, "1h", false, false, plans, bars[:80]); err != nil {
			t.Fatal(err)
		}
	}
	reloaded := loadChanPlanEntries(pruneFile)
	if len(reloaded) != chanPlanMaxEntries {
		t.Fatalf("expected %d entries after pruning, got %d", chanPlanMaxEntries, len(reloaded))
	}
	for i := range 10 {
		sym := fmt.Sprintf("SYM%03dUSDT", i)
		if _, ok := reloaded[chanPlanStoreKey(sym, "1h", false, false)]; ok {
			t.Fatalf("oldest entry %s should have been pruned", sym)
		}
	}
	if _, ok := reloaded[chanPlanStoreKey(fmt.Sprintf("SYM%03dUSDT", chanPlanMaxEntries+9), "1h", false, false)]; !ok {
		t.Fatal("newest entry unexpectedly pruned")
	}

	// 5. Empty a.file writes nothing to disk.
	aNoFile := newPlanTestApp("", "US:AAPL", "1h")
	aNoFile.bars = slices.Clone(bars[:80])
	_ = aNoFile.seriesFor(&aNoFile.indicators[0])
	if aNoFile.chanPlansPath() != "" {
		t.Fatalf("expected empty chanPlansPath, got %q", aNoFile.chanPlansPath())
	}
}

func TestV3ChanPlanDoesNotReuseLegacyFile(t *testing.T){
	t.Setenv("OPENBAR_V3_INTRADAY_ADJUSTMENT","")
	dir:=t.TempDir()
	path:=filepath.Join(dir,"chan_plans.json")
	bars:=closedTestBars(100,3600000)
	var writer chanPlanStore
	if e:=writer.put(path,"US:AAPL","1h",false,false,rebuildChanPlans(bars[:80],false),bars[:80]);e!=nil{t.Fatal(e)}
	before,e:=os.ReadFile(path);if e!=nil{t.Fatal(e)}
	a:=newPlanTestAppWithBasis(filepath.Join(dir,"settings.json"),"US:AAPL","1h",false)
	if !a.v3SnapshotChart(){t.Fatal("V3 fixture not active")}
	a.bars=slices.Clone(bars[10:90])
	result:=a.seriesFor(&a.indicators[0])
	if !result.planReady{t.Fatal("local plan unavailable")}
	after,e:=os.ReadFile(path);if e!=nil||!bytes.Equal(before,after){t.Fatal("legacy plan overwritten",e)}
	if a.planStore.loadedPath!=""{t.Fatal("legacy plan was read")}
}
