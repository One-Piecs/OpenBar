package main

import (
	"math"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"candle/lang"
)

func TestPositionLotSizing(t *testing.T) {
	lang.Set("en")
	t.Cleanup(func() { lang.Set("") })
	for _, kind := range []string{"long", "short"} {
		side := 1.0
		if kind == "short" {
			side = -1
		}
		d := drawing{Kind: kind, Account: 10000, Risk: 1, Pts: []point{{P: 1.1}, {P: 1.1 + side*0.004}, {P: 1.1 - side*0.002}, {P: 1.1}}}
		for _, v := range []float64{0, -1, math.Inf(1), math.NaN()} {
			d.UnitsPerLot = v
			if got := positionQuantity(&d, false); got != "50,000 units" {
				t.Fatalf("%s without lot size: %s", kind, got)
			}
		}
		d.UnitsPerLot = 100000
		if positionQuantity(&d, false) != "0.50 lots   ·   50,000 units" || positionQuantity(&d, true) != "0.50 lots" {
			t.Fatal(positionQuantity(&d, false))
		}
		d.RiskAmt, d.Risk = true, 50
		if got := positionQuantity(&d, true); got != "0.25 lots" {
			t.Fatal(got)
		}
		if styleOf(d).UnitsPerLot != 0 || templateStyle(d).UnitsPerLot != 0 {
			t.Fatal("lot size leaked into a reusable style")
		}
		d.Pts[2].P = d.Pts[0].P
		if positionQuantity(&d, true) != "—" {
			t.Fatal("zero stop distance")
		}
	}
}

func TestPositionLotEditor(t *testing.T) {
	for _, kind := range []string{"long", "short"} {
		a, tt := drawApp(t)
		a.file = filepath.Join(t.TempDir(), "drawings.json")
		a.tool = kind
		clickPlot(tt, a, 320, 300)
		id := drawings(a)[0].ID
		for _, keep := range []bool{false, true} {
			a.openDrawing(id)
			tt.Frame()
			tt.Frame()
			field, ok := tt.AccessByRole(ui.RoleTextField, "每手单位数")
			if !ok {
				t.Fatal("missing lot input")
			}
			tt.ClickAt(field.Bounds.Center())
			tt.Frame()
			for _, r := range "100000" {
				tt.Type(string(r))
				tt.Frame()
			}
			click(t, tt, "显示仓位数量")
			d := drawings(a)[0]
			if d.UnitsPerLot != 100000 || !d.ShowQty || !tt.HasText(positionQuantity(&d, false)) {
				t.Fatalf("preview: %g %v %s", d.UnitsPerLot, d.ShowQty, positionQuantity(&d, false))
			}
			if !keep {
				click(t, tt, "取消")
				if d := drawings(a)[0]; d.UnitsPerLot != 0 || d.ShowQty {
					t.Fatal("cancelled changes kept")
				}
				continue
			}
			click(t, tt, "确认")
			saved := loadSettings(a.file).Drawings[a.symbol][0]
			if saved.UnitsPerLot != 100000 || !saved.ShowQty {
				t.Fatal("failed to persist size")
			}
			if a.newDrawing(kind, 2, 4).UnitsPerLot != 0 {
				t.Fatal("copied manual conversion to another drawing")
			}
			press(tt, ui.Cmd, ui.KeyZ)
			if d := drawings(a)[0]; d.UnitsPerLot != 0 || d.ShowQty {
				t.Fatal("undo failed")
			}
		}
	}
}

func TestPositionInputDraft(t *testing.T) {
	a, tt := drawApp(t)
	a.tool = "long"
	clickPlot(tt, a, 320, 300)
	d := &drawings(a)[0]
	d.Pts[0].P, d.Pts[1].P, d.Pts[2].P = 100, 110, 95
	fixPosition(d)
	a.openDrawing(d.ID)
	tt.Frame()
	tt.Frame()
	entry := a.ptTimes[pointPriceKey(d, 0)]
	for _, v := range []string{"", "1", "10", "NaN", "Inf"} {
		*entry = v
		a.previewPosition(d)
		if a.positionInputError(d) == "" || d.Pts[0].P != 100 || d.Pts[2].P != 95 {
			t.Fatalf("invalid edit %q moved an anchor", v)
		}
	}
	*entry = "101"
	a.previewPosition(d)
	if d.Pts[0].P != 101 || d.Pts[3].P != 101 || d.Pts[1].P != 110 || d.Pts[2].P != 95 {
		t.Fatal(d.Pts)
	}
	lot := a.ptTimes["position-lot"]
	for _, v := range []string{"0", "-1", "Inf", "NaN", "invalid"} {
		*lot = v
		a.previewPosition(d)
		if a.positionInputError(d) == "" || d.UnitsPerLot != 0 {
			t.Fatalf("accepted invalid lot %q", v)
		}
	}
	*lot = ""
	a.previewPosition(d)
	if a.positionInputError(d) != "" || d.UnitsPerLot != 0 {
		t.Fatal("empty input should display units")
	}
}
