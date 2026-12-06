package wave

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

type goldenFixture struct {
	Name  string `json:"name"`
	Input struct {
		Symbol          string   `json:"symbol"`
		AssetType       string   `json:"asset_type"`
		Calendar        string   `json:"calendar"`
		ExtendedHourly  bool     `json:"extended_hourly"`
		ObservedAt      string   `json:"observed_at"`
		HourlyObserved  string   `json:"hourly_observed_at"`
		AsOf            string   `json:"as_of"`
		Preset          string   `json:"preset"`
		AllowETFOverlap bool     `json:"allow_etf_overlap"`
		Daily           []RawBar `json:"daily"`
		Hourly          []RawBar `json:"hourly"`
	} `json:"input"`
	Expected struct {
		HighestLevel Degree                 `json:"highest_level"`
		Chain        string                 `json:"chain"`
		LatestDate   string                 `json:"latest_date"`
		LatestClose  float64                `json:"latest_close"`
		EarliestDate string                 `json:"earliest_date"`
		ETFOverlap   bool                   `json:"etf_overlap_used"`
		Levels       map[Degree]goldenLevel `json:"levels"`
	} `json:"expected"`
}

type goldenLevel struct {
	Level      Degree  `json:"level"`
	Status     string  `json:"status"`
	Skipped    bool    `json:"skipped"`
	ClosedBars int     `json:"closed_bars"`
	PivotCount int     `json:"pivot_count"`
	Pivots     []Pivot `json:"pivots"`
	WaveMarks  []struct {
		Label string  `json:"label"`
		Time  string  `json:"time"`
		Value float64 `json:"value"`
		Kind  int     `json:"kind"`
	} `json:"wave_marks"`
	Structure []string        `json:"structure"`
	Active    *ActiveWave     `json:"active"`
	Parent    *ParentContext  `json:"parent"`
	Breach    *BreachInfo     `json:"breach"`
	Scenarios []Scenario      `json:"scenarios"`
	Fibonacci *FibRuler       `json:"fibonacci"`
	SubWaves  []SubWaveGroup  `json:"sub_waves"`
	ParentSkel []SkeletonPiece `json:"parent_skeleton"`
}

func assertNearFloat(t *testing.T, ctx string, got, want, tol float64) {
	t.Helper()
	if math.Abs(got-want) > tol {
		t.Fatalf("%s mismatch: got=%.6f want=%.6f (tol=%g)", ctx, got, want, tol)
	}
}

func TestGoldenParity(t *testing.T) {
	files, err := filepath.Glob("testdata/golden_*.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) < 8 {
		t.Fatalf("expected at least 8 golden fixtures in testdata/, got %d", len(files))
	}
	slices.Sort(files)

	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var fx goldenFixture
		if err := json.Unmarshal(raw, &fx); err != nil {
			t.Fatalf("%s decode: %v", file, err)
		}

		t.Run(fx.Name, func(t *testing.T) {
			obs, err := time.Parse(time.RFC3339, fx.Input.ObservedAt)
			if err != nil {
				t.Fatal(err)
			}
			hObs, err := time.Parse(time.RFC3339, fx.Input.HourlyObserved)
			if err != nil {
				hObs = obs
			}
			asOf, err := time.Parse(time.RFC3339, fx.Input.AsOf)
			if err != nil {
				t.Fatal(err)
			}

			cfg := ConfigForPreset(Preset(fx.Input.Preset))
			cfg.AllowETFOverlap = fx.Input.AllowETFOverlap

			got, err := Analyze(AnalysisInput{
				Symbol:           fx.Input.Symbol,
				AssetType:        fx.Input.AssetType,
				Calendar:         fx.Input.Calendar,
				ExtendedHourly:   fx.Input.ExtendedHourly,
				ObservedAt:       obs,
				HourlyObservedAt: hObs,
				AsOf:             asOf,
				Daily:            fx.Input.Daily,
				Hourly:           fx.Input.Hourly,
			}, cfg)
			if err != nil {
				t.Fatalf("Analyze failed: %v", err)
			}

			if got.HighestLevel != fx.Expected.HighestLevel {
				t.Fatalf("HighestLevel got=%q want=%q", got.HighestLevel, fx.Expected.HighestLevel)
			}
			if got.Chain != fx.Expected.Chain {
				t.Fatalf("Chain mismatch:\n  got = %q\n  want= %q", got.Chain, fx.Expected.Chain)
			}
			if got.LatestDate != fx.Expected.LatestDate {
				t.Fatalf("LatestDate got=%q want=%q", got.LatestDate, fx.Expected.LatestDate)
			}
			assertNearFloat(t, "LatestClose", got.LatestClose, fx.Expected.LatestClose, 1e-4)
			if got.EarliestDate != fx.Expected.EarliestDate {
				t.Fatalf("EarliestDate got=%q want=%q", got.EarliestDate, fx.Expected.EarliestDate)
			}
			if got.ETFOverlapUsed != fx.Expected.ETFOverlap {
				t.Fatalf("ETFOverlapUsed got=%v want=%v", got.ETFOverlapUsed, fx.Expected.ETFOverlap)
			}

			for lvl, exp := range fx.Expected.Levels {
				row, ok := got.Levels[lvl]
				if !ok || row == nil {
					t.Fatalf("missing level %s in Go output", lvl)
				}
				pfx := string(lvl)
				if row.Skipped != exp.Skipped {
					t.Fatalf("%s Skipped got=%v want=%v", pfx, row.Skipped, exp.Skipped)
				}
				if row.Status != exp.Status {
					t.Fatalf("%s Status got=%q want=%q (msg=%q)", pfx, row.Status, exp.Status, row.Message)
				}
				if row.ClosedBars != exp.ClosedBars {
					t.Fatalf("%s ClosedBars got=%d want=%d", pfx, row.ClosedBars, exp.ClosedBars)
				}
				if row.PivotCount != exp.PivotCount {
					t.Fatalf("%s PivotCount got=%d want=%d", pfx, row.PivotCount, exp.PivotCount)
				}
				if len(row.Pivots) != len(exp.Pivots) {
					t.Fatalf("%s len(Pivots) got=%d want=%d", pfx, len(row.Pivots), len(exp.Pivots))
				}
				for i := range exp.Pivots {
					gp, ep := row.Pivots[i], exp.Pivots[i]
					if gp.Time != ep.Time || gp.Kind != ep.Kind || gp.ConfirmedAt != ep.ConfirmedAt || gp.AvailableSince != ep.AvailableSince {
						t.Fatalf("%s Pivot[%d] mismatch got=%+v want=%+v", pfx, i, gp, ep)
					}
					assertNearFloat(t, pfx+" Pivot Price", gp.Price, ep.Price, 1e-4)
				}

				if len(row.WaveMarks) != len(exp.WaveMarks) {
					t.Fatalf("%s len(WaveMarks) got=%d want=%d", pfx, len(row.WaveMarks), len(exp.WaveMarks))
				}
				for i := range exp.WaveMarks {
					gm, em := row.WaveMarks[i], exp.WaveMarks[i]
					if gm.Label != em.Label || gm.Time != em.Time || gm.Kind != em.Kind {
						t.Fatalf("%s WaveMark[%d] mismatch got=%+v want=%+v", pfx, i, gm, em)
					}
					assertNearFloat(t, pfx+" WaveMark Value", gm.Value, em.Value, 1e-4)
				}

				if (row.Active == nil) != (exp.Active == nil) {
					t.Fatalf("%s Active nilness got=%v want=%v", pfx, row.Active == nil, exp.Active == nil)
				}
				if exp.Active != nil {
					ga, ea := row.Active, exp.Active
					if ga.Label != ea.Label || ga.Direction != ea.Direction || ga.AnchorStartTime != ea.AnchorStartTime || ga.AvailableSince != ea.AvailableSince {
						t.Fatalf("%s Active mismatch got=%+v want=%+v", pfx, ga, ea)
					}
					assertNearFloat(t, pfx+" Active AnchorPrice", ga.AnchorStartPrice, ea.AnchorStartPrice, 1e-4)
					assertNearFloat(t, pfx+" Active Invalidation", ga.Invalidation.Price, ea.Invalidation.Price, 1e-4)
					if ga.Invalidation.Breach != ea.Invalidation.Breach {
						t.Fatalf("%s Invalidation.Breach got=%q want=%q", pfx, ga.Invalidation.Breach, ea.Invalidation.Breach)
					}
				}

				if (row.Fibonacci == nil) != (exp.Fibonacci == nil) {
					t.Fatalf("%s Fibonacci nilness got=%v want=%v", pfx, row.Fibonacci == nil, exp.Fibonacci == nil)
				}
				if exp.Fibonacci != nil {
					gf, ef := row.Fibonacci, exp.Fibonacci
					if gf.Direction != ef.Direction || gf.Confirmed != ef.Confirmed ||
						gf.Start.Time != ef.Start.Time || gf.End.Time != ef.End.Time ||
						gf.Position.State != ef.Position.State || len(gf.Levels) != len(ef.Levels) {
						t.Fatalf("%s Fib mismatch got=%+v want=%+v", pfx, gf, ef)
					}
					for i := range ef.Levels {
						assertNearFloat(t, pfx+" FibLevel", gf.Levels[i].Price, ef.Levels[i].Price, 1e-4)
					}
					if gf.HasGoldenZone {
						var p382, p618 float64
						var has382, has618 bool
						for _, lvl := range ef.Levels {
							if math.Abs(lvl.Ratio-0.382) < 1e-4 {
								p382, has382 = lvl.Price, true
							} else if math.Abs(lvl.Ratio-0.618) < 1e-4 {
								p618, has618 = lvl.Price, true
							}
						}
						if has382 && has618 {
							assertNearFloat(t, pfx+" GoldenZone[0]", gf.GoldenZone[0], min(p382, p618), 1e-4)
							assertNearFloat(t, pfx+" GoldenZone[1]", gf.GoldenZone[1], max(p382, p618), 1e-4)
						}
					}
				}

				if len(row.Scenarios) != len(exp.Scenarios) {
					t.Fatalf("%s len(Scenarios) got=%d want=%d", pfx, len(row.Scenarios), len(exp.Scenarios))
				}
				for i := range exp.Scenarios {
					gs, es := row.Scenarios[i], exp.Scenarios[i]
					if gs.ID != es.ID || gs.Visible != es.Visible || gs.Route != es.Route {
						t.Fatalf("%s Scenario[%d] header got=(%d,%v,%s) want=(%d,%v,%s)",
							pfx, i, gs.ID, gs.Visible, gs.Route, es.ID, es.Visible, es.Route)
					}
					if (gs.Targets == nil) != (es.Targets == nil) {
						t.Fatalf("%s Scenario[%d] Targets nilness got=%v want=%v", pfx, i, gs.Targets == nil, es.Targets == nil)
					}
					if es.Targets != nil {
						assertNearFloat(t, pfx+" Scenario Target[0]", gs.Targets[0], es.Targets[0], 1e-2)
						assertNearFloat(t, pfx+" Scenario Target[1]", gs.Targets[1], es.Targets[1], 1e-2)
					}
					if len(gs.Points) != len(es.Points) {
						t.Fatalf("%s Scenario[%d] len(Points) got=%d want=%d", pfx, i, len(gs.Points), len(es.Points))
					}
					for j := range es.Points {
						if gs.Points[j].Time != es.Points[j].Time {
							t.Fatalf("%s Scenario[%d] Point[%d].Time got=%q want=%q", pfx, i, j, gs.Points[j].Time, es.Points[j].Time)
						}
						assertNearFloat(t, pfx+" Scenario Point Value", gs.Points[j].Value, es.Points[j].Value, 1e-2)
					}
				}

				if len(row.SubWaves) != len(exp.SubWaves) {
					t.Fatalf("%s len(SubWaves) got=%d want=%d", pfx, len(row.SubWaves), len(exp.SubWaves))
				}
				if len(row.ParentSkeleton) != len(exp.ParentSkel) {
					t.Fatalf("%s len(ParentSkeleton) got=%d want=%d", pfx, len(row.ParentSkeleton), len(exp.ParentSkel))
				}
			}
		})
	}
}
