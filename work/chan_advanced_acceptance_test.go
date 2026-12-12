package main

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"candle/chanlun"
	"candle/market"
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

func TestChanAdvancedAcceptanceReplayJumpAndLiveStores(t *testing.T) {
	a, c, s, e, workers, posts := advancedReplayFixture(t, "1m", 60_000)
	rows := fakeBars(150, 60_000)
	start := c.bars[0].T
	at := make([]int64, len(rows))
	for i := range rows {
		rows[i].T = start + int64(i)*60_000
		rows[i].Session = "Intraday"
		at[i] = rows[i].T + 60_000
	}
	c.bars = slices.Clone(rows)
	fixed := at[len(at)-1] + 15_000
	now := time.Now().UnixMilli()
	a.clock, e.lastVendorAt = fixed-now, now
	e.vendorClosed = marketVendorClosed{}
	e.vendorClosed.verify(rows, fixed, 60_000)
	a.file = filepath.Join(t.TempDir(), "settings.json")
	a.planStore.now = func() int64 { return fixed }
	ind := &c.indicators[0]
	ind.fix()
	ind.Params[chanParamEngine] = 1
	cfg, ok := chanAdvancedConfigForParams(ind.Params)
	if !ok {
		t.Fatal("invalid Advanced config")
	}
	scope, source, basis := a.chanMarketIdentity()
	a.forecastStore.load(a.chanForecastSnapshotPath())
	for _, side := range []string{"long", "short"} {
		// The seed rule is side-specific: a short side with close-above is
		// rejected by validChanForecastGeometry, so the fixture cannot build.
		rule := "close-above"
		if side == "short" {
			rule = "close-below"
		}
		seed, _ := snapshotFixture(t, side, rule)
		f := seed.Forecast
		f.Direction = side
		f.Context = chanForecastContext{Market: analysisMarketOf(c.symbol),
			Symbol: c.symbol, Interval: c.interval, Source: source, Adjustment: basis}
		if side == "short" {
			f.Short.TriggerRule = "close-below"
		}
		f.LastClosedTime = rows[len(rows)-1].T
		old := ind.Params[0] != 0
		snap, valid := newChanForecastSnapshot(f, side, rows,
			old, a.chanRTH(), fixed, chanForecastSnapshot{})
		if !valid {
			t.Fatal("invalid live snapshot fixture")
		}
		snap.Scope = scope
		key := chanForecastSnapshotKey(c.symbol, c.interval, old, a.chanRTH(), side, scope)
		if err := a.forecastStore.put(key, snap); err != nil {
			t.Fatal(err)
		}
	}
	settle := func() {
		t.Helper()
		for range 64 {
			a.seriesFor(ind)
			if len(*workers) == 0 && len(*posts) == 0 {
				if !s.planReady || s.planBusy || s.planReplay != c.replay.active {
					t.Fatal("plan did not settle for current Replay mode")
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
	wire := func(v any) []byte {
		t.Helper()
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	read := func(path string) []byte {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil || len(b) == 0 {
			t.Fatalf("missing store %s: %v", path, err)
		}
		return b
	}
	settle()
	pp, jp := a.chanPlansPath(), a.chanForecastSnapshotPath()
	plan, journal := read(pp), read(jp)
	check := func(cut int) {
		t.Helper()
		if _, _, ok := a.visibleChanAdvancedKey(ind, s); ok {
			t.Fatalf("old result visible before sync at cursor %d", cut)
		}
		settle()
		got, key, ok := a.visibleChanAdvancedKey(ind, s)
		if !ok || !key.Scope.Replay || key.Count != cut+1 || key.AsOf != at[cut] {
			t.Fatalf("incorrect visible key at cursor %d", cut)
		}
		cold, err := chanlun.AnalyzeAdvanced(rows[:cut+1], at[:cut+1], cfg)
		if err != nil || !bytes.Equal(wire(got), wire(cold)) {
			t.Fatalf("cold prefix mismatch at cursor %d: %v", cut, err)
		}
		if s.planLast.T != rows[cut].T || s.forecastReplayThrough != rows[cut].T {
			t.Fatalf("Legacy Replay consumers not at cursor %d", cut)
		}
		if !bytes.Equal(plan, read(pp)) || !bytes.Equal(journal, read(jp)) {
			t.Fatalf("live store contaminated at cursor %d", cut)
		}
	}
	for range 2 {
		a.cutAt(80)
		check(80)
		if !a.replayStep(1) {
			t.Fatal("forward failed")
		}
		check(81)
		a.startPicking()
		a.cutAt(65)
		check(65)
		if !a.replayStep(1) {
			t.Fatal("forward after jump failed")
		}
		check(66)
		a.exitReplay()
		settle()
		if !bytes.Equal(plan, read(pp)) || !bytes.Equal(journal, read(jp)) {
			t.Fatal("live plan or forecast store changed after Replay exit")
		}
	}
}

// The linked queue is bounded: one active job per period, one latest pending,
// a cached key spawns nothing, and cancellation retires pending work plus the
// cache without ever resurrecting on later consumer ticks.
func TestChanAdvancedAcceptanceQueueAndFeedLifetime(t *testing.T) {
	for _, action := range []string{"cancel", "delete"} {
		t.Run(action, func(t *testing.T) {
			a, c, s, _, workers, posts := advancedLinkedRuntimeFixture(t, false)
			ind := &c.indicators[0]
			a.refreshChanAdvancedLinked(ind, s)
			if len(*workers) != 1 {
				t.Fatal("initial refresh must spawn exactly one worker")
			}
			slot := s.advancedLinked.slots["1m"]
			if slot == nil || slot.work.active == nil {
				t.Fatal("missing initial active slot")
			}
			for range 30 {
				a.refreshChanAdvancedLinked(ind, s)
			}
			if len(*workers) != 1 || slot.work.pending != nil {
				t.Fatal("same active key spawned duplicate work")
			}
			(*workers)[0]()
			(*posts)[0]()
			first := a.visibleChanAdvancedLinked(ind, s, "1m")
			if first.result == nil || slot.work.active != nil {
				t.Fatal("initial result did not settle")
			}
			for range 30 {
				a.refreshChanAdvancedLinked(ind, s)
			}
			if len(*workers) != 1 {
				t.Fatal("cached key spawned duplicate work")
			}

			a.cross.from, a.cross.t = c, c.bars[7].T
			a.refreshChanAdvancedLinked(ind, s)
			active := slot.work.active
			if len(*workers) != 2 || active == nil ||
				active.request.key == first.key {
				t.Fatal("distinct idle key must spawn exactly one worker")
			}
			(*workers)[1]() // Hold completed computation before the UI post.

			for i := range 30 {
				a.cross.t = c.bars[1].T + int64(i)*60_000
				a.refreshChanAdvancedLinked(ind, s)
				pending := slot.work.pending
				if len(*workers) != 2 || slot.work.active != active ||
					pending == nil ||
					pending.request.key.Scope.LinkedCutoff != a.cross.t {
					t.Fatalf("queue bound or latest pending violated at burst %d", i)
				}
				if a.visibleChanAdvancedLinked(ind, s, "1m").result != nil {
					t.Fatalf("obsolete result visible at burst %d", i)
				}
			}
			latest := slot.work.pending.request.key
			(*posts)[1]()
			if len(*workers) != 3 || slot.work.active == nil ||
				slot.work.active.request.key != latest ||
				slot.work.pending != nil || slot.work.result != nil {
				t.Fatal("completion must start only the latest pending job")
			}

			active = slot.work.active
			(*workers)[2]() // Delay another actual computation result.
			a.cross.t = c.bars[8].T
			a.refreshChanAdvancedLinked(ind, s)
			if len(*workers) != 3 || slot.work.active != active ||
				slot.work.pending == nil {
				t.Fatal("missing active and pending cancellation fixture")
			}
			id := ind.ID
			switch action {
			case "cancel":
				a.cancelChanWork()
			case "delete":
				a.opening = true
				a.deleteIndicator(id)
				if c.series[id] != nil {
					t.Fatal("deleted indicator retained its series")
				}
			}
			if active.ctx.Err() == nil || slot.work.pending != nil ||
				slot.work.result != nil || slot.work.hasDesired ||
				len(slot.cache) != 0 {
				t.Fatal("cancellation did not retire pending work and cache")
			}

			// Drain the delayed callback after cancellation.
			(*posts)[2]()
			if len(*workers) != 3 || len(*posts) != 3 ||
				slot.work.active != nil || slot.work.pending != nil ||
				slot.work.result != nil || slot.work.request != nil {
				t.Fatal("cancelled callback spawned work or retained a slot")
			}

			// Read-only consumer ticks, without a new explicit refresh.
			for tick := range 30 {
				if a.visibleChanAdvancedLinked(ind, s, "1m").result != nil {
					t.Fatalf("cancelled result resurrected at tick %d", tick)
				}
				if len(*workers) != 3 || len(*posts) != 3 {
					t.Fatalf("worker/post count grew at tick %d", tick)
				}
				if slot.work.active != nil || slot.work.pending != nil ||
					slot.work.result != nil || len(slot.cache) != 0 ||
					slot.latest != nil || slot.desiredSnapshot != nil {
					t.Fatalf("retired slot retained resources at tick %d", tick)
				}
			}
		})
	}
}

func TestChanAdvancedAcceptanceRecoveryAndPriceRepair(t *testing.T) {
	a, c, s, e, workers, posts := advancedReplayFixture(t, "1m", 60_000)
	rows := fakeBars(150, 60_000)
	start := c.bars[0].T
	for i := range rows {
		rows[i].T = start + int64(i)*60_000
		rows[i].Session = "Intraday"
	}
	c.bars = slices.Clone(rows)
	fixed := rows[149].T + 75_000
	now := time.Now().UnixMilli()
	a.clock, e.lastVendorAt = fixed-now, now
	e.vendorClosed.verify(rows, fixed, 60_000)
	f := c.share
	f.cells, f.recoverMarket = []*cell{c}, make(chan struct{}, 1)
	a.feeds[f.key] = f
	a.file = filepath.Join(t.TempDir(), "settings.json")
	a.planStore.now = func() int64 { return fixed }
	ind := &c.indicators[0]
	ind.fix()
	ind.Params[chanParamEngine] = 1
	scope, source, basis := a.chanMarketIdentity()
	a.forecastStore.load(a.chanForecastSnapshotPath())
	for _, tc := range []struct{ side, rule string }{{"long", "close-above"}, {"short", "close-below"}} {
		seed, _ := snapshotFixture(t, tc.side, tc.rule)
		draft := seed.Forecast
		draft.Direction, draft.LastClosedTime = tc.side, rows[149].T
		draft.Context = chanForecastContext{Market: analysisMarketOf(c.symbol),
			Symbol: c.symbol, Interval: c.interval, Source: source, Adjustment: basis}
		old := ind.Params[0] != 0
		snap, ok := newChanForecastSnapshot(draft, tc.side, rows, old, a.chanRTH(), fixed, chanForecastSnapshot{})
		if !ok {
			t.Fatal("invalid publication fixture")
		}
		snap.Scope = scope
		if err := a.forecastStore.put(chanForecastSnapshotKey(c.symbol, c.interval,
			old, a.chanRTH(), tc.side, scope), snap); err != nil {
			t.Fatal(err)
		}
	}
	drain := func() {
		t.Helper()
		for range 64 {
			if len(*workers)+len(*posts) == 0 {
				return
			}
			for len(*workers) > 0 {
				fn := (*workers)[0]
				*workers = (*workers)[1:]
				fn()
			}
			if len(*posts) > 0 {
				fn := (*posts)[0]
				*posts = (*posts)[1:]
				fn()
			}
		}
		t.Fatal("scheduler did not drain")
	}
	sync := func() { a.syncChanAdvanced(ind, s, a.chanClosedInput()); drain() }
	read := func(path string) []byte {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil || len(b) == 0 {
			t.Fatalf("missing store %s: %v", path, err)
		}
		return b
	}
	legacy := func() []byte {
		b, err := json.Marshal([]any{s.structure, s.bias, s.plans, s.calibration,
			s.forecastDraft, s.forecast, s.forecastJournal, s.planKey})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	a.seriesFor(ind)
	drain()
	a.seriesFor(ind)
	drain()
	before, key, ok := a.visibleChanAdvancedKey(ind, s)
	if !ok || key.Count != 150 || !s.planReady || len(s.forecastJournal) != 2 {
		t.Fatal("missing full live baseline")
	}
	want := legacy()
	pp, jp := a.chanPlansPath(), a.chanForecastSnapshotPath()
	plan, journal := read(pp), read(jp)
	missing := rows[70]
	c.bars = append(slices.Clone(rows[:70]), rows[71:]...)
	sync()
	_, gap, ok := a.visibleChanAdvancedKey(ind, s)
	if !ok || gap.Count != 79 || gap.Scope.Offset != 70 || gap.Scope.DegradedReason == "" {
		t.Fatal("gap was crossed or suffix bounds are wrong")
	}
	unavailable := func() {
		t.Helper()
		sync()
		if _, _, ok := a.visibleChanAdvancedKey(ind, s); ok {
			t.Fatal("untrusted result visible")
		}
	}
	c.stream = reconnecting
	notice := market.CandleIntegrityNotice{Times: []int64{missing.T}}
	e.integrity.note(notice)
	cut := e.integrity.version()
	for range 30 {
		f.requireMarketAnchor(missing.T)
	}
	if len(f.recoverMarket) != 1 {
		t.Fatal("recovery retry not coalesced")
	}
	unavailable()
	c.stream = live
	e.integrity.note(notice) // New notice after the old request started.
	a.applyHubHistoryCorrections(t.Context(), f, c.symbol, c.interval, rows[70:71])
	drain()
	if !slices.Equal(c.bars, rows) {
		t.Fatal("history repair did not restore rows")
	}
	e.recoveryAnchor.Store(0) // Simulate successful anchored-page completion.
	e.integrity.verify(rows, cut, fixed, 60_000)
	unavailable() // Old response cannot clear newer integrity evidence.
	e.integrity.verify(rows[:70], e.integrity.version(), fixed, 60_000)
	unavailable() // Unrelated page cannot clear the missing timestamp.
	e.vendorClosed.verify(rows, fixed, 60_000)
	e.integrity.verify(rows, e.integrity.version(), fixed, 60_000)
	sync()
	a.seriesFor(ind)
	drain()
	a.seriesFor(ind)
	drain()
	got, restored, ok := a.visibleChanAdvancedKey(ind, s)
	if !ok || restored != key || !reflect.DeepEqual(got, before) {
		t.Fatal("exact recovery differs from original visible result")
	}
	if !bytes.Equal(want, legacy()) || !bytes.Equal(plan, read(pp)) || !bytes.Equal(journal, read(jp)) {
		t.Fatal("exact recovery changed Legacy outputs or live stores")
	}
	revised := rows[70]
	revised.C += 0.25
	revised.H = max(revised.H, revised.C)
	a.applyHubHistoryCorrections(t.Context(), f, c.symbol, c.interval, []market.Bar{revised})
	drain()
	if _, _, ok := a.visibleChanAdvancedKey(ind, s); ok {
		t.Fatal("old price revision visible")
	}
	sync()
	_, repaired, ok := a.visibleChanAdvancedKey(ind, s)
	if !ok || repaired.Count != key.Count || repaired.Fingerprint == key.Fingerprint {
		t.Fatal("price correction did not produce a new trusted key")
	}
	c.marketSource = f.beginMarketSource(market.ChartHub, false)
	unavailable()
}

func TestChanAdvancedAcceptanceRawWitness(t *testing.T) {
	kinds := []string{"B1", "S1", "B2", "S2", "B3", "S3"}
	confirmed, candidates := map[string]int{}, map[string]int{}
	for _, mirror := range []bool{false, true} {
		a, c, s, e, workers, posts := advancedReplayFixture(t, "1m", 60_000)
		start := c.bars[0].T - 30*60_000
		const offset = 2
		rows := make([]market.Bar, 360)
		at := make([]int64, len(rows))
		// Exact M2 trend_dense + m2DenseRetest(false) price generator.
		for i := range rows {
			p := 100 + float64(i)*.025 +
				float64(12-int(math.Abs(float64(i%24-12))))*.9 +
				float64(45-int(math.Abs(float64(i%90-45))))*.34
			b := market.Bar{T: start + int64(i+offset)*60_000,
				O: p, C: p, H: p + .5, L: p - .5,
				V: 1000, Session: "Intraday"}
			if i > 108 && i < 132 {
				d := 4.0 * float64(min(i-108, 132-i)) / 12
				b.O += d
				b.C += d
				b.H += d
				b.L += d
			}
			if mirror {
				b.O, b.C, b.H, b.L = 250-b.O, 250-b.C, 250-b.L, 250-b.H
			}
			rows[i], at[i] = b, b.T+60_000
		}
		full := make([]market.Bar, offset+len(rows))
		for i := range offset {
			full[i] = rows[0]
			full[i].T = start + int64(i)*60_000
		}
		copy(full[offset:], rows)
		fixed := at[len(at)-1] + 15_000
		now := time.Now().UnixMilli()
		a.clock, e.lastVendorAt = fixed-now, now
		e.vendorClosed = marketVendorClosed{}
		e.vendorClosed.verify(rows, fixed, 60_000)
		ind := &c.indicators[0]
		ind.fix()
		ind.Params[0] = 0
		ind.Params[chanParamEngine] = 1
		ind.Params[chanParamZoneMode], ind.Params[chanParamMomentum] = 0, 0
		ind.Params[chanParamDivergenceThreshold] = chanlun.DefaultDivergenceThreshold
		cfg := chanlun.DefaultAdvancedConfig()
		for n := 3; n <= len(rows); n++ {
			cold, err := chanlun.AnalyzeAdvanced(rows[:n], at[:n], cfg)
			if err != nil {
				t.Fatal(err)
			}
			if len(cold.BSPs) == 0 {
				continue
			}
			c.bars = slices.Clone(full[:offset+n])
			w, q := len(*workers), len(*posts)
			a.syncChanAdvanced(ind, s, a.chanClosedInput())
			if len(*workers) != w+1 {
				t.Fatalf("missing worker at prefix %d", n)
			}
			(*workers)[w]()
			if len(*posts) != q+1 {
				t.Fatal("missing worker completion")
			}
			(*posts)[q]()
			got, key, ok := a.visibleChanAdvancedKey(ind, s)
			view := a.displayChanStructure(ind, s)
			if !ok || view.advanced != got || view.offset != offset ||
				view.count != n || key.Scope.Offset != offset ||
				key.AsOf != at[n-1] || !reflect.DeepEqual(*got, cold) {
				t.Fatalf("trusted core mismatch mirror=%t prefix=%d", mirror, n)
			}
			for _, flags := range [][2]float64{{0, 0}, {1, 0}, {0, 1}, {1, 1}} {
				ind.Params[chanParamShowBSP], ind.Params[chanParamShowCandidate] = flags[0], flags[1]
				want := 0
				for _, p := range cold.BSPs {
					if p.Status == "confirmed" && flags[0] == 1 ||
						p.Status == "candidate" && flags[1] == 1 {
						want++
					}
				}
				groups := chanAdvancedBSPGroups(view.advanced, c.bars, offset, ind.Params)
				count := 0
				for _, g := range groups {
					label := strings.Split(strings.Split(g.label(), " · ")[0], "/")
					for _, p := range g.points {
						count++
						isConfirmed := p.Status == "confirmed"
						if !slices.Contains(kinds, p.Type) || !slices.Contains(label, p.Type) ||
							g.buy != strings.HasPrefix(p.Type, "B") || g.confirmed != isConfirmed ||
							g.index != offset+p.EndIndex || g.index >= len(c.bars) ||
							c.bars[g.index].T != p.EndAt || p.KnownAt > key.AsOf ||
							p.ConfirmedAt > key.AsOf ||
							isConfirmed && flags[0] == 0 || !isConfirmed && flags[1] == 0 {
							t.Fatalf("invalid marker mapping/status: %+v", p)
						}
						if !slices.ContainsFunc(cold.BSPs, func(x chanlun.BSP) bool {
							return reflect.DeepEqual(x, p)
						}) {
							t.Fatal("marker not present in actual core output")
						}
						if flags == [2]float64{1, 1} {
							if isConfirmed {
								confirmed[p.Type]++
							} else {
								candidates[p.Type]++
							}
						}
					}
				}
				if count != want {
					t.Fatalf("flag isolation: %v got=%d want=%d", flags, count, want)
				}
			}
			for _, p := range got.BSPs {
				single := *got
				single.BSPs = []chanlun.BSP{p}
				// Remove the actual endpoint from the visible chart window.
				if len(chanAdvancedBSPGroups(&single, c.bars[:offset+p.EndIndex],
					offset, ind.Params)) != 0 {
					t.Fatal("out-of-bounds endpoint clamped")
				}
				single.AsOf = max(p.KnownAt, p.ConfirmedAt) - 1
				if len(chanAdvancedBSPGroups(&single, c.bars, offset, ind.Params)) != 0 {
					t.Fatal("marker visible before causal availability")
				}
			}
		}
	}
	t.Logf("actual confirmed kinds=%v candidate kinds=%v", confirmed, candidates)
	if len(confirmed) == 0 {
		t.Fatal("vacuous confirmed witness coverage")
	}
	for _, kind := range kinds {
		if confirmed[kind] == 0 {
			t.Logf("PENDING: missing confirmed raw witness %s", kind)
		}
		if candidates[kind] == 0 {
			t.Logf("PENDING: missing candidate raw witness %s", kind)
		}
	}
}
