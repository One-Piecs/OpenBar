package main

import (
	"compress/gzip"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"candle/market"
)

// Markets kept on disk are found by the search, read past the bars cache and
// replay together as any two markets do, their newest bars forming.
func TestHistoryMarketsReplay(t *testing.T) {
	a, _, _ := syncApp("2h")
	dir := t.TempDir()
	a.file = filepath.Join(dir, "settings.json")
	a.icons.dir = t.TempDir()                               // where the bars cache would be
	start := time.Date(2026, 11, 22, 23, 0, 0, 0, time.UTC) // 18:00 in New York
	for i, code := range []string{"NQ", "YM"} {
		if err := os.MkdirAll(filepath.Join(dir, "history", code), 0o755); err != nil {
			t.Fatal(err)
		}
		f, err := os.Create(filepath.Join(dir, "history", code, "2026-11.csv.gz"))
		if err != nil {
			t.Fatal(err)
		}
		z := gzip.NewWriter(f)
		for m := range 23 * 60 {
			p := 1000*(i+1) + m%200
			fmt.Fprintf(z, "%d,%d,%d,%d,%d,1\n", start.UnixMilli()+int64(m)*60_000, p, p+3, p-2, p+1)
		}
		if z.Close() != nil || f.Close() != nil {
			t.Fatal("not written")
		}
	}
	var found []string
	for _, hit := range a.foundFor("NQ").hits {
		found = append(found, hit.Symbol)
	}
	if !slices.Contains(found, "HIST:NQ") {
		t.Fatalf("the search finds %v", found)
	}
	if _, ok := a.barFeedFor("HIST:NQ", "5m").(market.History); !ok {
		t.Fatalf("read by %T", a.barFeedFor("HIST:NQ", "5m"))
	}
	if v, s := a.venue("HIST:NQ"), sectionOf("HIST:NQ"); v != "本地历史" || s != "futures" {
		t.Fatalf("venue %q, section %q", v, s)
	}

	nq, ym := a.cells[0], a.cells[1]
	for i, c := range []*cell{nq, ym} {
		sym, iv := []string{"HIST:NQ", "HIST:YM"}[i], []string{"5m", "4h"}[i]
		a.on(c, func() { a.open(sym, iv) })
		bars, err := a.history().Klines(t.Context(), sym, iv, 0, 1000)
		if err != nil {
			t.Fatal(err)
		}
		c.loading, c.atStart, c.stream, c.bars = false, true, live, bars
	}
	var jobs []func()
	a.spawn = func(f func()) { jobs = append(jobs, f) }
	answer := func() {
		for len(jobs) > 0 {
			f := jobs[0]
			jobs = jobs[1:]
			f()
		}
	}
	a.on(nq, func() { a.cutAt(60) }) // 23:00 in New York: an hour into YM's second bar
	answer()
	at := time.UnixMilli(a.replayMoment().at)
	last := ym.bars[len(ym.bars)-1]
	if want := start.Add(4 * time.Hour).UnixMilli(); last.T != want || last.V != float64(at.UnixMilli()-want)/60_000 {
		t.Fatalf("at %v YM's bar is %+v, want one from %d", at.UTC(), last, want)
	}
}

// historyOnce reads the files and ends a chart's stream, as tickFeed does.
type historyOnce struct {
	market.History
	stop func()
}

func (h historyOnce) Stream(context.Context, string, string, func(market.Bar, bool, int64)) error {
	h.stop()
	return nil
}

// historySwitched replays sym's hours up to at and switches the chart to iv,
// its first page read as a chart reads it.
func historySwitched(t *testing.T, a *application, sym, iv string, at time.Time) {
	t.Helper()
	a.open(sym, "1h")
	hours, err := a.history().Klines(t.Context(), sym, "1h", 0, 1_000_000)
	if err != nil {
		t.Fatal(err)
	}
	a.loading, a.atStart, a.stream, a.bars = false, true, live, hours
	a.cutAt(firstBarAt(hours, at.UnixMilli()) - 1)
	a.open(sym, iv)
	var pages []func()
	a.spawn = func(f func()) { pages = append(pages, f) }
	ctx, cancel := context.WithCancel(t.Context())
	a.feed(ctx, a.share, historyOnce{a.history(), cancel}, sym, iv, false)
	for ; len(pages) > 0; pages = pages[1:] {
		pages[0]()
	}
	clock := time.UnixMilli(a.replayMoment().at)
	if !a.replay.active || a.replay.restoring() || len(a.bars) == 0 || !clock.Equal(at) {
		t.Fatalf("%s in %s: active %v, waiting %v, %d bars, at %v, want %v", sym, iv, a.replay.active, a.replay.restoring(), len(a.bars), clock, at)
	}
	n, _ := market.ParseInterval(iv)
	if last := a.bars[len(a.bars)-1].T; last >= at.UnixMilli() || last < at.UnixMilli()-n.Ms() {
		t.Fatalf("%s in %s: the last bar opens %v, the replay is at %v", sym, iv, time.UnixMilli(last), at)
	}
}

// A replay two years back goes on in half days and days, which the first
// page does not reach back to.
func TestHistoryReplayKeepsInDays(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "history", "NQ"), 0o755); err != nil {
		t.Fatal(err)
	}
	end := time.Date(2026, 12, 24, 17, 0, 0, 0, newYork)
	for month := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC); month.Year() < 2027; month = month.AddDate(0, 1, 0) {
		f, err := os.Create(filepath.Join(dir, "history", "NQ", month.Format("2006-01")+".csv.gz"))
		if err != nil {
			t.Fatal(err)
		}
		z := gzip.NewWriter(f)
		for m := month; m.Before(month.AddDate(0, 1, 0)) && m.Before(end); m = m.Add(time.Hour) {
			if n := m.In(newYork); n.Hour() == 17 || n.Weekday() == time.Saturday || n.Weekday() == time.Sunday && n.Hour() < 17 || n.Weekday() == time.Friday && n.Hour() > 17 {
				continue
			}
			p := 1000 + m.Hour()
			fmt.Fprintf(z, "%d,%d,%d,%d,%d,1\n", m.UnixMilli(), p, p+3, p-2, p+1)
		}
		if z.Close() != nil || f.Close() != nil {
			t.Fatal("not written")
		}
	}
	for _, iv := range []string{"12h", "1d"} {
		a := testApp()
		a.set.DrawTools = false
		a.file, a.icons.dir = filepath.Join(dir, "settings.json"), t.TempDir()
		historySwitched(t, a, "HIST:NQ", iv, time.Date(2024, 10, 2, 11, 0, 0, 0, newYork))
	}
}

func TestHistoryConfiguredSessionApp(t *testing.T) {
	a := testApp()
	dir := t.TempDir()
	a.file = filepath.Join(dir, "settings.json")
	path := filepath.Join(dir, "history", "NIFTY")
	if err := os.MkdirAll(path, 0755); err != nil {
		t.Fatal(err)
	}
	meta := `{"version":1,"timezone":"Asia/Kolkata","session_open":"09:15","session_close":"15:30","currency":"INR","tick":0.05}`
	if err := os.WriteFile(filepath.Join(path, "instrument.json"), []byte(meta), 0600); err != nil {
		t.Fatal(err)
	}
	loc, err := time.LoadLocation("Asia/Kolkata")
	if err != nil {
		t.Fatal(err)
	}
	from := time.Date(2026, 12, 29, 9, 15, 0, 0, loc)
	f, err := os.Create(filepath.Join(path, "2026-12.csv"))
	if err != nil {
		t.Fatal(err)
	}
	for i := range 375 {
		fmt.Fprintf(f, "%d,100,102,99,101,1\n", from.UnixMilli()+int64(i)*60_000)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	a.symbol, a.interval = "HIST:NIFTY", "1h"
	a.bars, err = a.history().Klines(t.Context(), a.symbol, a.interval, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	if got := a.dayOf()(from.Add(3 * time.Hour).UnixMilli()); got != from.UnixMilli() {
		t.Fatalf("chart day %v", time.UnixMilli(got).In(loc))
	}
	env, _ := a.indEnvFor(a.symbol, "1h", true)
	if env.Tick != .05 || env.Loc.String() != "Asia/Kolkata" || env.DayOf(from.Add(time.Hour).UnixMilli()) != from.UnixMilli() {
		t.Fatalf("Pine metadata %+v", env)
	}
	in, ok := a.daySession(a.symbol)
	first, open, end, mins := dayWindowFor(a.symbol, from.UnixMilli(), in, ok)
	close := from.Add(375 * time.Minute).UnixMilli()
	if first != from.UnixMilli() || open != first || end != close || mins != 375 {
		t.Fatalf("intraday %d %d %d %d", first, open, end, mins)
	}
	last := a.bars[len(a.bars)-1]
	if got := a.barEnd(last.T); got != close {
		t.Fatalf("partial last hour end %v wanted %v", time.UnixMilli(got), time.UnixMilli(close))
	}
	if got := historyClosedAt(in, from.UnixMilli(), "1d", from.AddDate(0, 0, 1).UnixMilli()); got != close {
		t.Fatalf("daily close %v", time.UnixMilli(got))
	}
	m := replayMoment{at: close - 1, step: "1d", open: from.UnixMilli()}
	if m.closedFor(in, market.Bar{T: from.UnixMilli()}, from.AddDate(0, 0, 1).UnixMilli(), "1d") {
		t.Fatal("daily candle visible before close")
	}
	m.at = close
	if !m.closedFor(in, last, from.AddDate(0, 0, 1).UnixMilli(), "1h") {
		t.Fatal("last partial hour not visible at close")
	}
	a.loading, a.atStart, a.stream = false, true, live
	tt := newTester(a, true)
	a.cutAt(5)
	tt.Frame()
	if at, ok := a.nextStep(); !ok || at != close {
		t.Fatalf("last replay step ends at %v (%v)", time.UnixMilli(at), ok)
	}
	if !a.replayStep(1) {
		t.Fatal("unable to step final session bar")
	}
	tt.Frame()
	if at := a.replayMoment().at; at != close {
		t.Fatalf("replay clock %v want %v", time.UnixMilli(at), time.UnixMilli(close))
	}
	if p := a.replayPoint(); p.at != close || p.moment().at != close {
		t.Fatalf("carried replay loses session close: %+v", p.moment())
	}

}
