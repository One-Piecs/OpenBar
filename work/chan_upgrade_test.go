package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"candle/market"
)

// The formal f007a136 release uses eight CHAN parameters and right docks.
// Exercise the real settings parser and writer, not just indicator.fix.
func TestChanUpgradeFromV017Settings(t *testing.T) {
	const legacy = `{"ChanPricePane":true,"ChanPriceW":312,"WavePane":true,"WavePaneW":320,"Charts":[{"Symbol":"BTCUSDT","Interval":"1h","Indicators":[{"ID":7,"Kind":"chan","Params":[1,0,1,0,1,0,1,0]}]}]}`
	s := parseSettings([]byte(legacy))
	check := func(s settings) {
		t.Helper()
		if !s.ChanPricePane || !s.WavePane || s.ChanPriceBottom || s.WavePaneBottom || s.ChanPriceW != 312 || s.WavePaneW != 320 {
			t.Fatal("legacy dock configuration changed")
		}
		if len(s.Charts) != 1 || len(s.Charts[0].Indicators) != 1 {
			t.Fatal("legacy indicator missing")
		}
		ind := s.Charts[0].Indicators[0]
		if ind.ID != 7 || ind.Kind != forkChanKind || !slices.Equal(ind.Params, []float64{1, 0, 1, 0, 1, 0, 1, 0, 1, 0}) {
			t.Fatalf("legacy indicator changed: %+v", ind)
		}
	}
	check(s)
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := saveSettings(path, s); err != nil {
		t.Fatal(err)
	}
	check(loadSettings(path))
}

func TestChanKindsInSavedSettings(t *testing.T) {
	const legacy = `{
		"Wave": {}, "FavKinds": ["chan"],
		"Indicators": [{"ID": 7, "Kind": "chan", "Params": [1]}],
		"Tabs": [{"Name": "Other", "Charts": [{"Indicators": [{"ID": 8, "Kind": "chan", "Params": [0]}]}]}, {}],
		"Tab": 1,
		"Templates": [{"Name": "Chan", "Indicators": [{"ID": 9, "Kind": "chan", "Params": [0]}]}],
		"Workspaces": [{"Name": "Chan", "Charts": [{"Indicators": [{"ID": 10, "Kind": "chan", "Params": [0]}]}]}],
		"Alerts": [{"id": 11, "symbol": "BTCUSDT", "indKind": "chan", "indParams": "0,1", "cond": "cond"}]
	}`
	s := parseSettings([]byte(legacy))
	for surface, got := range map[string]string{
		"active chart":   s.Charts[0].Indicators[0].Kind,
		"background tab": s.Tabs[0].Charts[0].Indicators[0].Kind,
		"template":       s.Templates[0].Indicators[0].Kind,
		"workspace":      s.Workspaces[0].Charts[0].Indicators[0].Kind,
		"favorite":       s.FavKinds[0],
		"alert":          s.Alerts[0].IndKind,
	} {
		if got != forkChanKind {
			t.Errorf("%s uses %q, want %q", surface, got, forkChanKind)
		}
	}

	const upstream = `{"FavKinds":["chan"],"Indicators":[{"ID":7,"Kind":"chan","Params":[4]}]}`
	u := parseSettings([]byte(upstream))
	if u.Charts[0].Indicators[0].Kind != "chan" || u.FavKinds[0] != "chan" {
		t.Fatal("upstream settings lost their Chan identity")
	}
	s.FavKinds = append(s.FavKinds, "chan")
	s.Charts[0].Indicators = append(s.Charts[0].Indicators, u.Charts[0].Indicators[0])
	s.Charts[0].Indicators[1].ID = 12
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := saveSettings(path, s); err != nil {
		t.Fatal(err)
	}
	got := loadSettings(path)
	if !slices.Equal(got.FavKinds, []string{forkChanKind, "chan"}) ||
		len(got.Charts[0].Indicators) != 2 ||
		got.Charts[0].Indicators[0].Kind != forkChanKind ||
		got.Charts[0].Indicators[1].Kind != "chan" {
		t.Fatalf("both Chan variants must survive reload: %+v, %v", got.Charts[0].Indicators, got.FavKinds)
	}
}

// Version-one files from the formal release contain neither publication
// audit nor event arrays nor direction books. No retrospective events
// may be fabricated when such a record is loaded or saved.
func TestChanUpgradeFromV017ForecastFile(t *testing.T) {
	s, bars := snapshotFixture(t, "long", "close-above")
	key := chanForecastSnapshotKey(s.Symbol, s.Interval, s.Old, s.RTH, s.Side)
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var record map[string]json.RawMessage
	if err = json.Unmarshal(raw, &record); err != nil {
		t.Fatal(err)
	}
	delete(record, "Audit")
	delete(record, "Events")
	ended := s
	ended.end("stop", s.Last.toMarketBar(), "invalidated")
	raw, err = json.Marshal(ended)
	if err != nil {
		t.Fatal(err)
	}
	var historical map[string]json.RawMessage
	if err = json.Unmarshal(raw, &historical); err != nil {
		t.Fatal(err)
	}
	delete(historical, "Audit")
	delete(historical, "Events")
	file := map[string]any{"version": 1, "entries": map[string]any{key: record}, "history": map[string]any{key: []any{historical}}}
	raw, err = json.Marshal(file)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "snapshots.json")
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	var store chanForecastSnapshotStore
	store.load(path)
	if store.loadErr != nil {
		t.Fatal(store.loadErr)
	}
	got := store.entries[key]
	if got.Audit != nil || len(got.Events) != 0 || len(store.directionBooks) != 0 || len(store.history[key]) != 1 ||
		!reflect.DeepEqual(got.selectedSide(), s.selectedSide()) || got.Status != s.Status || got.Through != s.Through {
		t.Fatal("legacy snapshot changed")
	}
	bars = append(bars, market.Bar{T: 2000, O: 100, H: 103, L: 99, C: 102, V: 1})
	if !got.resume(bars) || got.Status != "triggered" || len(got.Events) != 1 || got.Events[0].Kind != "condition-met" {
		t.Fatal("legacy snapshot cannot advance normally")
	}
	if err = store.put(key, got); err != nil {
		t.Fatal(err)
	}
	var restored chanForecastSnapshotStore
	restored.load(path)
	if restored.loadErr != nil {
		t.Fatal(restored.loadErr)
	}
	current := restored.entries[key]
	if current.Audit != nil || len(current.Events) != 1 || len(restored.history[key]) != 1 || len(restored.history[key][0].Events) != 0 {
		t.Fatal("new write fabricated legacy audit or lost history")
	}
}
