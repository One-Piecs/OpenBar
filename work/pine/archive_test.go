package pine

import (
	"math"
	"testing"
	"time"

	"candle/market"
	"candle/research"
)

func TestArchiveContextFailClosed(t *testing.T) {
	id := market.ResearchIdentity{Pin: market.ResearchFeedPin{Symbol: "US:AAPL", Scope: "fixture", Basis: "fixture"}, Start: 60000, End: 240000, AsOf: 250000, SavedAt: 300000, Coverage: "unknown"}
	bar := market.Bar{T: 180000, O: 10, H: 12, L: 9, C: 11, V: 1}
	a := research.Leg{From: research.Point{OpenAt: 60000, Price: 9}, To: research.Point{OpenAt: 180000, Price: 12}}
	b := research.Leg{From: research.Point{OpenAt: 120000, Price: 11}, To: research.Point{OpenAt: 180000, Price: 9}}
	if _, err := NewArchiveContext(id, bar, &a, &b, time.UnixMilli(299999)); err == nil {
		t.Fatal("future archive")
	}
	archive, err := NewArchiveContext(id, bar, &a, &b, time.UnixMilli(300000))
	if err != nil {
		t.Fatal(err)
	}
	a.To.Price = 1
	sc, err := Compile("//@version=6\nindicator(\"archive\")\nplot(research.mode() == \"archived_geometry\" ? 1 : 0)\nplot(chan.archive_direction())\nplot(wave.archive_direction())\nplot(fusion.archive_relation())\nplot(chan.archive_direction()[1])\nplot(wave.mode() == \"unavailable\" ? 1 : 0)")
	if err != nil {
		t.Fatal(err)
	}
	env := Env{Ticker: id.Pin.Symbol, Period: "1", IntervalMs: 60000, WaveMode: "unavailable", Archive: archive}
	bars := []market.Bar{bar}
	m := sc.Run(nil, bars, nil, 0, env)
	if m.Err != nil || m.Plots[0][0] != 1 || m.Plots[1][0] != 1 || m.Plots[2][0] != -1 || m.Plots[3][0] != -1 || !math.IsNaN(m.Plots[4][0]) || m.Plots[5][0] != 1 {
		t.Fatal(m.Err, m.Plots)
	}
	// Removing or replacing a context must also clear a reused machine.
	no := env
	no.Archive = nil
	m = sc.Run(m, bars, nil, 1, no)
	if m.Err != nil || m.Plots[0][0] != 0 || !math.IsNaN(m.Plots[1][0]) || !math.IsNaN(m.Plots[3][0]) {
		t.Fatal("stale context", m.Err, m.Plots)
	}
	m = sc.Run(nil, []market.Bar{{T: 120000, O: 9, H: 11, L: 8, C: 10, V: 1}, bar}, nil, 0, env)
	if m.Err != nil {
		t.Fatal(m.Err)
	}
	for i := 0; i < 2; i++ {
		if m.Plots[0][i] != 0 || !math.IsNaN(m.Plots[1][i]) || !math.IsNaN(m.Plots[3][i]) {
			t.Fatal("archive entered historical series", m.Plots)
		}
	}
	for _, e := range []Env{{Ticker: "US:MSFT", Period: "1", IntervalMs: 60000, WaveMode: "unavailable", Archive: archive}, {Ticker: id.Pin.Symbol, Period: "1", IntervalMs: 60000, WaveMode: "unavailable", LastClosed: true, Archive: archive}} {
		m = sc.Run(nil, bars, nil, 0, e)
		if m.Err != nil || m.Plots[0][0] != 0 || !math.IsNaN(m.Plots[1][0]) {
			t.Fatal(m.Err, m.Plots)
		}
	}
	bad := bar
	bad.C = 10
	m = sc.Run(nil, []market.Bar{bad}, nil, 0, env)
	if m.Err != nil || m.Plots[0][0] != 0 {
		t.Fatal("changed bar admitted", m.Err, m.Plots)
	}
	// A nested security machine must not see the archive.
	sub := &Machine{env: env, bars: bars, i: 0, parent: m}
	if archiveAt(sub) != nil {
		t.Fatal("archive leaked into security")
	}
}
