package main

import (
	"errors"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"

	"candle/market"
	"candle/pine"
)

func chanExportSource(t *testing.T) string {
	t.Helper()
	src, err := os.ReadFile("../exports/chan.pine")
	if err != nil {
		t.Fatal(err)
	}
	return string(src)
}

func runChanExport(t *testing.T, src string, bars []market.Bar, old, closed bool) *pine.Machine {
	t.Helper()
	s, err := pine.Compile(src)
	if err != nil {
		if e, ok := errors.AsType[*pine.Error](err); ok {
			t.Fatalf("Pine line %d: %s", pine.Line(src, e.Start), e.Msg)
		}
		t.Fatal(err)
	}
	for _, warning := range s.Warnings {
		t.Errorf("Pine line %d: %s", pine.Line(src, warning.Start), warning.Msg)
	}
	inputs := make([]float64, len(s.Inputs))
	for i, input := range s.Inputs {
		inputs[i] = input.Def
	}
	if old {
		inputs[0] = 1
	}
	m := s.Run(nil, bars, inputs, 0, pine.Env{LastClosed: closed, IntervalMs: 60000, Period: "1"})
	if m.Err != nil {
		t.Fatalf("Pine runtime: %v", m.Err)
	}
	return m
}

const chanExportDiagnostics = `
f_pivot_checksum(array<ChanPivot> fs) =>
    float total = 0
    if fs.size() > 0
        for j = 0 to fs.size() - 1
            f = fs.get(j)
            total += (j + 1) * (f.point.i + f.point.price * 3 + f.known * 7 + f.merged * 11 + (f.top ? 13 : 0))
    total
f_known_checksum(array<ChanLeg> legs) =>
    float total = 0
    if legs.size() > 0
        for j = 0 to legs.size() - 1
            leg = legs.get(j)
            total += (j + 1) * (leg.known * 7 + leg.span.low.price * 3 + leg.span.high.price * 5 + (leg.confirmed ? 11 : 0))
    total
plot(pivots.size(), "pivots", display = display.none)
plot(pens.size(), "pens", display = display.none)
plot(segments.size(), "segments", display = display.none)
plot(penZones.size(), "penZones", display = display.none)
plot(segmentZones.size(), "segmentZones", display = display.none)
plot(f_pivot_checksum(pivots), "pivot checksum", display = display.none)
plot(f_known_checksum(pens), "pen checksum", display = display.none)
plot(f_known_checksum(segments), "segment checksum", display = display.none)
`

// Compare the exported script's calculation and actual drawing objects with
// the native indicator, including confirmation timing and rolling windows.
func TestChanPineExportMatchesNative(t *testing.T) {
	src := chanExportSource(t) + chanExportDiagnostics
	seed := uint32(42)
	next := func() int { seed = seed*1664525 + 1013904223; return int(seed >> 8) }
	bars := make([]market.Bar, 2600)
	price := 3000.
	for i := range bars {
		open := price
		price += float64(next()%31 - 15)
		bars[i] = market.Bar{
			T: int64(i+1) * 60000, O: open, C: price,
			H: max(open, price) + float64(next()%7),
			L: min(open, price) - float64(next()%7), V: 100,
		}
	}
	for _, tc := range []struct {
		name   string
		n      int
		old    bool
		closed bool
	}{
		{"empty-closed-history", 1, false, false},
		{"short", 25, false, true},
		{"new", 2400, false, true},
		{"old", 2400, true, true},
		{"rolling", 2600, false, true},
		{"forming", 2400, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			history := slices.Clone(bars[:tc.n])
			last := len(history)
			if !tc.closed {
				last--
				// A wildly changing live candle must not affect the structures.
				history[last].H *= 2
				history[last].L /= 2
			}
			first := max(0, last-2400)
			want := analyzeChan(history[first:last], tc.old)
			m := runChanExport(t, src, history, tc.old, tc.closed)
			counts := []int{len(want.pivots), len(want.pens), len(want.segments), len(want.penZones), len(want.segmentZones)}
			for j, count := range counts {
				if got := m.Plots[j][len(history)-1]; got != float64(count) {
					t.Errorf("count %d = %v, want %d", j, got, count)
				}
			}
			var pivotSum float64
			for j, p := range want.pivots {
				top := 0
				if p.top {
					top = 13
				}
				pivotSum += float64(j+1) * (float64(p.i) + p.price*3 + float64(p.known*7+p.merged*11+top))
			}
			checksums := []float64{pivotSum}
			for _, legs := range [][]chanLeg{want.pens, want.segments} {
				var total float64
				for j, l := range legs {
					confirmed := 0
					if l.confirmed {
						confirmed = 11
					}
					total += float64(j+1) * (float64(l.known*7) + l.span.low.price*3 + l.span.high.price*5 + float64(confirmed))
				}
				checksums = append(checksums, total)
			}
			for j, want := range checksums {
				if got := m.Plots[j+5][len(history)-1]; math.Abs(got-want) > 1e-7 {
					t.Errorf("checksum %d = %.10f, want %.10f", j, got, want)
				}
			}
			wantLegs := append(slices.Clone(want.pens[max(0, len(want.pens)-200):]), want.segments[max(0, len(want.segments)-80):]...)
			gotLines := m.Lines()
			if len(gotLines) != len(wantLegs) {
				t.Fatalf("drawn lines %d, want %d", len(gotLines), len(wantLegs))
			}
			for j, l := range wantLegs {
				got := gotLines[j]
				if got.X1 != l.from.i+first || got.X2 != l.to.i+first || got.Y1 != l.from.price || got.Y2 != l.to.price ||
					(got.Style == pine.LineSolid) != l.confirmed {
					t.Errorf("line %d: %+v, want %+v (offset %d)", j, got, l, first)
				}
			}
			wantZones := append(slices.Clone(want.penZones[max(0, len(want.penZones)-60):]), want.segmentZones[max(0, len(want.segmentZones)-60):]...)
			gotBoxes := m.Boxes()
			if len(gotBoxes) != len(wantZones) {
				t.Fatalf("drawn boxes %d, want %d", len(gotBoxes), len(wantZones))
			}
			for j, z := range wantZones {
				got := gotBoxes[j]
				if got.Left != z.first+first || got.Right != z.last+first || got.Top != z.high || got.Bottom != z.low ||
					(got.BorderStyle == pine.LineDashed) != z.broken {
					t.Errorf("box %d: %+v, want %+v", j, got, z)
				}
			}
		})
	}
}

// These fixtures exercise both feature-sequence segment reversals and a
// center's third-buy retest without relying on chance in the OHLC fixture.
func TestChanPineExportStructuralFixtures(t *testing.T) {
	src, _, ok := strings.Cut(chanExportSource(t), "// The bounded closed-bar window")
	if !ok {
		t.Fatal("missing script calculation boundary")
	}
	for _, values := range [][]float64{
		{10, 20, 15, 25, 18, 23, 14},
		{10, 18, 14, 25, 21, 23, 19, 22, 16, 20, 17, 24},
		{1, 30, 10, 25, 15, 40, 30, 50, 35},
	} {
		t.Run(fmt.Sprint(values), func(t *testing.T) {
			legs := chanTestLegs(values...)
			var harness strings.Builder
			harness.WriteString(src)
			harness.WriteString("\nvar fixture = array.new<ChanLeg>()\n")
			for _, l := range legs {
				fmt.Fprintf(&harness, "fixture.push(ChanLeg.new(ChanPoint.new(%d, %v), ChanPoint.new(%d, %v), ChanRange.new(ChanPoint.new(%d, %v), ChanPoint.new(%d, %v)), %d, true))\n",
					l.from.i, l.from.price, l.to.i, l.to.price, l.span.low.i, l.span.low.price, l.span.high.i, l.span.high.price, l.known)
			}
			harness.WriteString("segs = f_segments(fixture, 100)\nzs = f_zones(fixture)\nplot(segs.size())\nplot(zs.size())\n")
			wantSegments, wantZones := chanSegments(legs), chanZones(legs)
			want := []float64{float64(len(wantSegments)), float64(len(wantZones))}
			for i, s := range wantSegments {
				fmt.Fprintf(&harness, "plot(segs.get(%d).last.i)\nplot(segs.get(%d).known)\n", i, i)
				want = append(want, float64(s.to.i), float64(s.known))
			}
			for i, z := range wantZones {
				fmt.Fprintf(&harness, "plot(zs.get(%d).candidateI)\n", i)
				candidate := -1
				if z.candidate != nil {
					candidate = z.candidate.i
				}
				want = append(want, float64(candidate))
			}
			m := runChanExport(t, harness.String(), []market.Bar{{T: 60000, O: 10, H: 11, L: 9, C: 10}}, false, true)
			for j, w := range want {
				if got := m.Plots[j][0]; got != w {
					t.Errorf("plot %d = %v, want %v", j, got, w)
				}
			}
		})
	}
}
