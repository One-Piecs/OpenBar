package wave

import (
	"crypto/sha256"
	"encoding/hex"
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
		Symbol         string                 `json:"symbol"`
		AssetType      string                 `json:"asset_type"`
		Timezone       string                 `json:"timezone"`
		HighestLevel   Degree                 `json:"highest_level"`
		Chain          string                 `json:"chain"`
		LatestDate     string                 `json:"latest_date"`
		LatestClose    float64                `json:"latest_close"`
		LatestForming  bool                   `json:"latest_is_forming"`
		EarliestDate   string                 `json:"earliest_date"`
		ETFOverlap     bool                   `json:"etf_overlap_used"`
		MinGap         int                    `json:"min_gap"`
		Factors        map[Degree]float64     `json:"factors"`
		Warning        string                 `json:"warning"`
		HourlyCoverage *HourlyCoverage        `json:"hourly_coverage"`
		Levels         map[Degree]goldenLevel `json:"levels"`
	} `json:"expected"`
}

type goldenLevel struct {
	Level         Degree          `json:"level"`
	Label         string          `json:"label"`
	Status        string          `json:"status"`
	Skipped       bool            `json:"skipped"`
	ClosedBars    int             `json:"closed_bars"`
	PivotCount    int             `json:"pivot_count"`
	Pivots        []Pivot         `json:"pivots"`
	ConfirmedPath []ChartPoint    `json:"confirmed_path"`
	PendingPath   []ChartPoint    `json:"pending_path"`
	WaveMarks     []WaveMark      `json:"wave_marks"`
	Structure     []string        `json:"structure"`
	Active        *ActiveWave     `json:"active"`
	Parent        *ParentContext  `json:"parent"`
	Constraints   []Boundary      `json:"constraints"`
	Breach        *BreachInfo     `json:"breach"`
	Scenarios     []Scenario      `json:"scenarios"`
	FutureDates   []string        `json:"future_dates"`
	FocusTime     string          `json:"focus_time"`
	ATR14         *float64        `json:"atr14"`
	Transition    string          `json:"transition"`
	Segments      []Segment       `json:"segments"`
	SubWaves      []SubWaveGroup  `json:"sub_waves"`
	ParentSkel    []SkeletonPiece `json:"parent_skeleton"`
	Coverage      *Coverage       `json:"coverage"`
	Fibonacci     *FibRuler       `json:"fibonacci"`
}

const goldenFloatTol = 1e-6

func assertNearFloat(t *testing.T, ctx string, got, want, tol float64) {
	t.Helper()
	if math.IsNaN(got) || math.IsInf(got, 0) || math.IsNaN(want) || math.IsInf(want, 0) {
		t.Fatalf("%s invalid float: got=%v want=%v", ctx, got, want)
	}
	if math.Abs(got-want) > tol {
		t.Fatalf("%s mismatch: got=%.8f want=%.8f (tol=%g)", ctx, got, want, tol)
	}
}

func assertBoundaryEqual(t *testing.T, ctx string, got, want Boundary) {
	t.Helper()
	assertNearFloat(t, ctx+".Price", got.Price, want.Price, goldenFloatTol)
	if got.Breach != want.Breach || got.Level != want.Level || got.Reason != want.Reason || got.EffectiveFrom != want.EffectiveFrom {
		t.Fatalf("%s mismatch got=(%q,%s,%q,%q) want=(%q,%s,%q,%q)",
			ctx, got.Breach, got.Level, got.Reason, got.EffectiveFrom,
			want.Breach, want.Level, want.Reason, want.EffectiveFrom)
	}
}

func assertChartPointsEqual(t *testing.T, ctx string, got, want []ChartPoint) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s len got=%d want=%d", ctx, len(got), len(want))
	}
	for i := range want {
		gp, wp := got[i], want[i]
		if gp.Time != wp.Time || gp.Date != wp.Date || gp.State != wp.State ||
			gp.AvailableSince != wp.AvailableSince || gp.SameBarOrder != wp.SameBarOrder || gp.SameBarCount != wp.SameBarCount {
			t.Fatalf("%s[%d] metadata mismatch got=%+v want=%+v", ctx, i, gp, wp)
		}
		assertNearFloat(t, ctx+".Value", gp.Value, wp.Value, goldenFloatTol)
	}
}

func assertSegmentsEqual(t *testing.T, ctx string, got, want []Segment) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s len got=%d want=%d", ctx, len(got), len(want))
	}
	for i := range want {
		gs, ws := got[i], want[i]
		if gs.ID != ws.ID || gs.ParentSegmentID != ws.ParentSegmentID || gs.Label != ws.Label ||
			gs.State != ws.State || gs.StartTime != ws.StartTime || gs.EndTime != ws.EndTime ||
			gs.Direction != ws.Direction || gs.AvailableSince != ws.AvailableSince ||
			gs.EndSource != ws.EndSource || gs.EndpointConfirmedAt != ws.EndpointConfirmedAt ||
			!slices.Equal(gs.ExpectedStructure, ws.ExpectedStructure) {
			t.Fatalf("%s[%d] mismatch got=%+v want=%+v", ctx, i, gs, ws)
		}
		assertNearFloat(t, ctx+".StartPrice", gs.StartPrice, ws.StartPrice, goldenFloatTol)
		assertNearFloat(t, ctx+".EndPrice", gs.EndPrice, ws.EndPrice, goldenFloatTol)
	}
}

func assertWaveMarksEqual(t *testing.T, ctx string, got, want []WaveMark) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s len got=%d want=%d", ctx, len(got), len(want))
	}
	for i := range want {
		gm, wm := got[i], want[i]
		if gm.Label != wm.Label || gm.Time != wm.Time || gm.Date != wm.Date ||
			gm.Kind != wm.Kind || gm.AvailableSince != wm.AvailableSince ||
			gm.SameBarOrder != wm.SameBarOrder || gm.SameBarCount != wm.SameBarCount {
			t.Fatalf("%s[%d] mismatch got=%+v want=%+v", ctx, i, gm, wm)
		}
		assertNearFloat(t, ctx+".Value", gm.Value, wm.Value, goldenFloatTol)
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

			if got.Symbol != fx.Expected.Symbol || got.AssetType != fx.Expected.AssetType || got.Timezone != fx.Expected.Timezone {
				t.Fatalf("identity mismatch got=(%q,%q,%q) want=(%q,%q,%q)",
					got.Symbol, got.AssetType, got.Timezone, fx.Expected.Symbol, fx.Expected.AssetType, fx.Expected.Timezone)
			}
			if got.HighestLevel != fx.Expected.HighestLevel {
				t.Fatalf("HighestLevel got=%q want=%q", got.HighestLevel, fx.Expected.HighestLevel)
			}
			if got.Chain != fx.Expected.Chain {
				t.Fatalf("Chain mismatch:\n  got = %q\n  want= %q", got.Chain, fx.Expected.Chain)
			}
			if got.LatestDate != fx.Expected.LatestDate || got.LatestIsForming != fx.Expected.LatestForming || got.EarliestDate != fx.Expected.EarliestDate {
				t.Fatalf("date header got=(%q,%v,%q) want=(%q,%v,%q)",
					got.LatestDate, got.LatestIsForming, got.EarliestDate,
					fx.Expected.LatestDate, fx.Expected.LatestForming, fx.Expected.EarliestDate)
			}
			assertNearFloat(t, "LatestClose", got.LatestClose, fx.Expected.LatestClose, goldenFloatTol)
			if got.ETFOverlapUsed != fx.Expected.ETFOverlap || got.MinGap != fx.Expected.MinGap || got.Warning != fx.Expected.Warning {
				t.Fatalf("config header got=(%v,%d,%q) want=(%v,%d,%q)",
					got.ETFOverlapUsed, got.MinGap, got.Warning, fx.Expected.ETFOverlap, fx.Expected.MinGap, fx.Expected.Warning)
			}
			// Check all WaveDesk standard degree factors (OpenBar adds 4 experimental intraday degrees).
			for deg, wf := range fx.Expected.Factors {
				assertNearFloat(t, "Factor."+string(deg), got.Factors[deg], wf, goldenFloatTol)
			}
			if (got.HourlyCoverage == nil) != (fx.Expected.HourlyCoverage == nil) {
				t.Fatalf("HourlyCoverage nilness got=%v want=%v", got.HourlyCoverage == nil, fx.Expected.HourlyCoverage == nil)
			}
			if fx.Expected.HourlyCoverage != nil {
				gc, ec := got.HourlyCoverage, fx.Expected.HourlyCoverage
				if gc.FirstDate != ec.FirstDate || gc.LastDate != ec.LastDate ||
					gc.DayStart != ec.DayStart || gc.DayEnd != ec.DayEnd || gc.Overnight != ec.Overnight ||
					!slices.Equal(gc.Sources, ec.Sources) {
					t.Fatalf("HourlyCoverage mismatch got=%+v want=%+v", gc, ec)
				}
			}

			for lvl, exp := range fx.Expected.Levels {
				row, ok := got.Levels[lvl]
				if !ok || row == nil {
					t.Fatalf("missing level %s in Go output", lvl)
				}
				pfx := string(lvl)
				if row.Level != exp.Level || row.Label != exp.Label || row.Skipped != exp.Skipped ||
					row.Status != exp.Status || row.ClosedBars != exp.ClosedBars || row.PivotCount != exp.PivotCount ||
					row.FocusTime != exp.FocusTime || row.Transition != exp.Transition ||
					!slices.Equal(row.Structure, exp.Structure) || !slices.Equal(row.FutureDates, exp.FutureDates) {
					t.Fatalf("%s scalar header mismatch got=(%s,%q,%v,%s,%d,%d,%q,%q,%v,%v) want=(%s,%q,%v,%s,%d,%d,%q,%q,%v,%v)",
						pfx, row.Level, row.Label, row.Skipped, row.Status, row.ClosedBars, row.PivotCount, row.FocusTime, row.Transition, row.Structure, row.FutureDates,
						exp.Level, exp.Label, exp.Skipped, exp.Status, exp.ClosedBars, exp.PivotCount, exp.FocusTime, exp.Transition, exp.Structure, exp.FutureDates)
				}
				if (row.ATR14 == nil) != (exp.ATR14 == nil) {
					t.Fatalf("%s ATR14 nilness got=%v want=%v", pfx, row.ATR14 == nil, exp.ATR14 == nil)
				}
				if exp.ATR14 != nil {
					assertNearFloat(t, pfx+".ATR14", *row.ATR14, *exp.ATR14, goldenFloatTol)
				}

				if len(row.Pivots) != len(exp.Pivots) {
					t.Fatalf("%s len(Pivots) got=%d want=%d", pfx, len(row.Pivots), len(exp.Pivots))
				}
				for i := range exp.Pivots {
					gp, ep := row.Pivots[i], exp.Pivots[i]
					if gp.Time != ep.Time || gp.Kind != ep.Kind || gp.ConfirmedAt != ep.ConfirmedAt || gp.AvailableSince != ep.AvailableSince {
						t.Fatalf("%s Pivot[%d] mismatch got=%+v want=%+v", pfx, i, gp, ep)
					}
					assertNearFloat(t, pfx+".Pivot.Price", gp.Price, ep.Price, goldenFloatTol)
				}

				assertChartPointsEqual(t, pfx+".ConfirmedPath", row.ConfirmedPath, exp.ConfirmedPath)
				assertChartPointsEqual(t, pfx+".PendingPath", row.PendingPath, exp.PendingPath)
				assertWaveMarksEqual(t, pfx+".WaveMarks", row.WaveMarks, exp.WaveMarks)

				if (row.Active == nil) != (exp.Active == nil) {
					t.Fatalf("%s Active nilness got=%v want=%v", pfx, row.Active == nil, exp.Active == nil)
				}
				if exp.Active != nil {
					ga, ea := row.Active, exp.Active
					if ga.Level != ea.Level || ga.Label != ea.Label || ga.Direction != ea.Direction || ga.Phase != ea.Phase ||
						ga.AnchorStartTime != ea.AnchorStartTime || ga.ChartTime != ea.ChartTime || ga.AvailableSince != ea.AvailableSince ||
						!slices.Equal(ga.ExpectedStructure, ea.ExpectedStructure) {
						t.Fatalf("%s Active mismatch got=%+v want=%+v", pfx, ga, ea)
					}
					assertNearFloat(t, pfx+".Active.AnchorStartPrice", ga.AnchorStartPrice, ea.AnchorStartPrice, goldenFloatTol)
					assertBoundaryEqual(t, pfx+".Active.Invalidation", ga.Invalidation, ea.Invalidation)
				}

				if (row.Parent == nil) != (exp.Parent == nil) {
					t.Fatalf("%s Parent nilness got=%v want=%v", pfx, row.Parent == nil, exp.Parent == nil)
				}
				if exp.Parent != nil {
					gp, ep := row.Parent, exp.Parent
					if gp.Level != ep.Level || gp.AnchorStartTime != ep.AnchorStartTime || gp.ChildAnchorTime != ep.ChildAnchorTime ||
						gp.ChartTime != ep.ChartTime || gp.Direction != ep.Direction || gp.AvailableSince != ep.AvailableSince ||
						!slices.Equal(gp.ExpectedStructure, ep.ExpectedStructure) {
						t.Fatalf("%s Parent mismatch got=%+v want=%+v", pfx, gp, ep)
					}
					assertNearFloat(t, pfx+".Parent.AnchorStartPrice", gp.AnchorStartPrice, ep.AnchorStartPrice, goldenFloatTol)
					assertBoundaryEqual(t, pfx+".Parent.Invalidation", gp.ParentInvalidation, ep.ParentInvalidation)
				}

				if len(row.Constraints) != len(exp.Constraints) {
					t.Fatalf("%s len(Constraints) got=%d want=%d", pfx, len(row.Constraints), len(exp.Constraints))
				}
				for i := range exp.Constraints {
					assertBoundaryEqual(t, pfx+".Constraint", row.Constraints[i], exp.Constraints[i])
				}

				if (row.Breach == nil) != (exp.Breach == nil) {
					t.Fatalf("%s Breach nilness got=%v want=%v", pfx, row.Breach == nil, exp.Breach == nil)
				}
				if exp.Breach != nil {
					assertBoundaryEqual(t, pfx+".Breach", row.Breach.Boundary, exp.Breach.Boundary)
					if row.Breach.Date != exp.Breach.Date {
						t.Fatalf("%s Breach.Date got=%q want=%q", pfx, row.Breach.Date, exp.Breach.Date)
					}
				}

				if (row.Fibonacci == nil) != (exp.Fibonacci == nil) {
					t.Fatalf("%s Fibonacci nilness got=%v want=%v", pfx, row.Fibonacci == nil, exp.Fibonacci == nil)
				}
				if exp.Fibonacci != nil {
					gf, ef := row.Fibonacci, exp.Fibonacci
					if gf.Direction != ef.Direction || gf.Source != ef.Source || gf.Confirmed != ef.Confirmed ||
						gf.AvailableSince != ef.AvailableSince ||
						gf.Start.Time != ef.Start.Time || gf.Start.ChartTime != ef.Start.ChartTime ||
						gf.End.Time != ef.End.Time || gf.End.ChartTime != ef.End.ChartTime ||
						gf.Position.State != ef.Position.State ||
						gf.PositionDesc != ef.PositionDesc || gf.AnchorDesc != ef.AnchorDesc ||
						len(gf.Levels) != len(ef.Levels) {
						t.Fatalf("%s Fib mismatch got=%+v want=%+v", pfx, gf, ef)
					}
					assertNearFloat(t, pfx+".Fib.StartPrice", gf.Start.Price, ef.Start.Price, goldenFloatTol)
					assertNearFloat(t, pfx+".Fib.EndPrice", gf.End.Price, ef.End.Price, goldenFloatTol)
					assertNearFloat(t, pfx+".Fib.CurrentPrice", gf.CurrentPrice, ef.CurrentPrice, goldenFloatTol)
					assertFibBoundEqual := func(name string, g, w *FibLevel) {
						if (g == nil) != (w == nil) {
							t.Fatalf("%s nilness got=%v want=%v", name, g == nil, w == nil)
						}
						if w != nil {
							assertNearFloat(t, name+".Ratio", g.Ratio, w.Ratio, goldenFloatTol)
							if g.Kind != w.Kind {
								t.Fatalf("%s.Kind got=%q want=%q", name, g.Kind, w.Kind)
							}
							assertNearFloat(t, name+".Price", g.Price, w.Price, goldenFloatTol)
						}
					}
					assertFibBoundEqual(pfx+".Fib.PosLower", gf.Position.Lower, ef.Position.Lower)
					assertFibBoundEqual(pfx+".Fib.PosUpper", gf.Position.Upper, ef.Position.Upper)
					for i := range ef.Levels {
						assertNearFloat(t, pfx+".Fib.Ratio", gf.Levels[i].Ratio, ef.Levels[i].Ratio, goldenFloatTol)
						if gf.Levels[i].Kind != ef.Levels[i].Kind {
							t.Fatalf("%s FibLevel[%d].Kind got=%q want=%q", pfx, i, gf.Levels[i].Kind, ef.Levels[i].Kind)
						}
						assertNearFloat(t, pfx+".Fib.Price", gf.Levels[i].Price, ef.Levels[i].Price, goldenFloatTol)
					}
					if gf.HasGoldenZone {
						var p382, p618 float64
						var has382, has618 bool
						for _, fl := range ef.Levels {
							if math.Abs(fl.Ratio-0.382) < 1e-4 {
								p382, has382 = fl.Price, true
							} else if math.Abs(fl.Ratio-0.618) < 1e-4 {
								p618, has618 = fl.Price, true
							}
						}
						if has382 && has618 {
							assertNearFloat(t, pfx+".GoldenZone[0]", gf.GoldenZone[0], min(p382, p618), goldenFloatTol)
							assertNearFloat(t, pfx+".GoldenZone[1]", gf.GoldenZone[1], max(p382, p618), goldenFloatTol)
						}
					}
				}

				if len(row.Scenarios) != len(exp.Scenarios) {
					t.Fatalf("%s len(Scenarios) got=%d want=%d", pfx, len(row.Scenarios), len(exp.Scenarios))
				}
				for i := range exp.Scenarios {
					gs, es := row.Scenarios[i], exp.Scenarios[i]
					if gs.ID != es.ID || gs.Name != es.Name || gs.Visible != es.Visible ||
						gs.Route != es.Route || gs.Trigger != es.Trigger || gs.ParentImpact != es.ParentImpact ||
						gs.ReferenceSource != es.ReferenceSource || gs.TargetClipped != es.TargetClipped {
						t.Fatalf("%s Scenario[%d] header got=%+v want=%+v", pfx, i, gs, es)
					}
					assertNearFloat(t, pfx+".Scenario.RefAmp", gs.ReferenceAmplitude, es.ReferenceAmplitude, goldenFloatTol)
					assertNearFloat(t, pfx+".Scenario.ObsExt", gs.ObservedExtreme, es.ObservedExtreme, goldenFloatTol)
					if len(gs.FibMultipliers) != len(es.FibMultipliers) {
						t.Fatalf("%s Scenario[%d] len(FibMultipliers) got=%d want=%d", pfx, i, len(gs.FibMultipliers), len(es.FibMultipliers))
					}
					for j := range es.FibMultipliers {
						assertNearFloat(t, pfx+".Scenario.FibMult", gs.FibMultipliers[j], es.FibMultipliers[j], goldenFloatTol)
					}
					if (gs.Invalidation == nil) != (es.Invalidation == nil) {
						t.Fatalf("%s Scenario[%d] Invalidation nilness got=%v want=%v", pfx, i, gs.Invalidation == nil, es.Invalidation == nil)
					}
					if es.Invalidation != nil {
						assertBoundaryEqual(t, pfx+".Scenario.Invalidation", *gs.Invalidation, *es.Invalidation)
					}
					if (gs.Targets == nil) != (es.Targets == nil) {
						t.Fatalf("%s Scenario[%d] Targets nilness got=%v want=%v", pfx, i, gs.Targets == nil, es.Targets == nil)
					}
					if es.Targets != nil {
						assertNearFloat(t, pfx+".Scenario.Target[0]", gs.Targets[0], es.Targets[0], goldenFloatTol)
						assertNearFloat(t, pfx+".Scenario.Target[1]", gs.Targets[1], es.Targets[1], goldenFloatTol)
					}
					if len(gs.Points) != len(es.Points) {
						t.Fatalf("%s Scenario[%d] len(Points) got=%d want=%d", pfx, i, len(gs.Points), len(es.Points))
					}
					for j := range es.Points {
						if gs.Points[j].Time != es.Points[j].Time {
							t.Fatalf("%s Scenario[%d] Point[%d].Time got=%q want=%q", pfx, i, j, gs.Points[j].Time, es.Points[j].Time)
						}
						assertNearFloat(t, pfx+".Scenario.Point", gs.Points[j].Value, es.Points[j].Value, goldenFloatTol)
					}
				}

				assertSegmentsEqual(t, pfx+".Segments", row.Segments, exp.Segments)

				if len(row.SubWaves) != len(exp.SubWaves) {
					t.Fatalf("%s len(SubWaves) got=%d want=%d", pfx, len(row.SubWaves), len(exp.SubWaves))
				}
				for i := range exp.SubWaves {
					gw, ew := row.SubWaves[i], exp.SubWaves[i]
					if gw.ParentSegmentID != ew.ParentSegmentID || gw.ParentLabel != ew.ParentLabel ||
						gw.StartTime != ew.StartTime || gw.EndTime != ew.EndTime ||
						gw.AvailableSince != ew.AvailableSince || gw.Status != ew.Status {
						t.Fatalf("%s SubWave[%d] header mismatch got=%+v want=%+v", pfx, i, gw, ew)
					}
					assertChartPointsEqual(t, pfx+".SubWave.Path", gw.Path, ew.Path)
					assertWaveMarksEqual(t, pfx+".SubWave.Marks", gw.Marks, ew.Marks)
					assertSegmentsEqual(t, pfx+".SubWave.Segments", gw.Segments, ew.Segments)
				}

				if len(row.ParentSkeleton) != len(exp.ParentSkel) {
					t.Fatalf("%s len(ParentSkeleton) got=%d want=%d", pfx, len(row.ParentSkeleton), len(exp.ParentSkel))
				}
				for i := range exp.ParentSkel {
					gk, ek := row.ParentSkeleton[i], exp.ParentSkel[i]
					if gk.SegmentID != ek.SegmentID || gk.State != ek.State {
						t.Fatalf("%s ParentSkeleton[%d] header mismatch got=%+v want=%+v", pfx, i, gk, ek)
					}
					assertChartPointsEqual(t, pfx+".ParentSkeleton.Path", gk.Path, ek.Path)
					if (gk.Mark == nil) != (ek.Mark == nil) {
						t.Fatalf("%s ParentSkeleton[%d].Mark nilness got=%v want=%v", pfx, i, gk.Mark == nil, ek.Mark == nil)
					}
					if ek.Mark != nil {
						if gk.Mark.Label != ek.Mark.Label || gk.Mark.Time != ek.Mark.Time ||
							gk.Mark.Date != ek.Mark.Date || gk.Mark.Kind != ek.Mark.Kind {
							t.Fatalf("%s ParentSkeleton[%d].Mark mismatch got=%+v want=%+v", pfx, i, gk.Mark, ek.Mark)
						}
						assertNearFloat(t, pfx+".ParentSkeleton.Mark.Value", gk.Mark.Value, ek.Mark.Value, goldenFloatTol)
					}
				}

				if (row.Coverage == nil) != (exp.Coverage == nil) {
					t.Fatalf("%s Coverage nilness got=%v want=%v", pfx, row.Coverage == nil, exp.Coverage == nil)
				}
				if exp.Coverage != nil {
					gc, ec := row.Coverage, exp.Coverage
					if gc.Counted != ec.Counted || gc.Technical != ec.Technical || gc.DisplayFrom != ec.DisplayFrom ||
						len(gc.Groups) != len(ec.Groups) {
						t.Fatalf("%s Coverage mismatch got=%+v want=%+v", pfx, gc, ec)
					}
					for k, v := range ec.Groups {
						if gc.Groups[k] != v {
							t.Fatalf("%s Coverage.Groups[%q] got=%d want=%d", pfx, k, gc.Groups[k], v)
						}
					}
				}
			}
		})
	}
}

func TestGoldenManifestIntegrity(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "MANIFEST.json"))
	if err != nil {
		t.Fatalf("read MANIFEST.json: %v", err)
	}
	var mf struct {
		SchemaVersion           int    `json:"schema_version"`
		WaveDeskReferenceCommit string `json:"wavedesk_reference_commit"`
		AlgorithmVersion        string `json:"algorithm_version"`
		CalendarVersion         string `json:"calendar_version"`
		Fixtures                []struct {
			File      string `json:"file"`
			SHA256    string `json:"sha256"`
			SizeBytes int64  `json:"size_bytes"`
		} `json:"fixtures"`
	}
	if err := json.Unmarshal(raw, &mf); err != nil {
		t.Fatalf("decode MANIFEST.json: %v", err)
	}
	if mf.SchemaVersion != 1 || mf.AlgorithmVersion != AlgorithmVersion || mf.CalendarVersion != CalendarVersion {
		t.Fatalf("manifest metadata drifted: schema=%d algo=%q cal=%q", mf.SchemaVersion, mf.AlgorithmVersion, mf.CalendarVersion)
	}
	files, err := filepath.Glob(filepath.Join("testdata", "golden_*.json"))
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(files)
	if len(mf.Fixtures) != len(files) {
		t.Fatalf("manifest entry count=%d want=%d golden files", len(mf.Fixtures), len(files))
	}
	for i, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(data)
		gotSHA := hex.EncodeToString(sum[:])
		ent := mf.Fixtures[i]
		if ent.File != filepath.Base(f) || ent.SHA256 != gotSHA || ent.SizeBytes != int64(len(data)) {
			t.Fatalf("manifest mismatch for %s: got=(%s,%d) manifest=(%s,%s,%d)",
				f, gotSHA, len(data), ent.File, ent.SHA256, ent.SizeBytes)
		}
	}
}
