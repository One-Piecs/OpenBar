package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"
)

func TestDrawingCreationIntervalDefault(t *testing.T) {
	a := savedApp(t)
	a.set.DrawDefaults = map[string]drawing{"hline": {Kind: "hline", Width: 2, HideOn: []string{"5m"}}}
	tt := newTester(a, false)
	drawLine := func(y float32) int64 {
		t.Helper()
		clickTool(t, tt, "水平线")
		clickPlot(tt, a, 300, y)
		return drawings(a)[len(drawings(a))-1].ID
	}
	oldID := drawLine(250)
	openSettings(t, tt, "图表")
	click(t, tt, "新画线默认仅在创建周期显示")
	click(t, tt, "取消")
	if a.set.Chart.DrawOnlyCreationInterval {
		t.Fatal("cancel kept the new drawing default")
	}
	openSettings(t, tt, "图表")
	click(t, tt, "新画线默认仅在创建周期显示")
	click(t, tt, "确认")
	if !loadSettings(a.file).Chart.DrawOnlyCreationInterval {
		t.Fatal("new drawing visibility default was not saved")
	}

	hourID := drawLine(300)
	hour := a.drawingByID(hourID)
	if hour.OnlyOn != "1h" || hiddenOn(hour, "1h") || !hiddenOn(hour, "5m") || !hiddenOn(hour, "7m") {
		t.Fatalf("hourly drawing is not restricted to 1h: %+v", hour)
	}
	// A previously unknown custom timeframe must not reveal that line.
	a.set.CustomIntervals = append(a.set.CustomIntervals, "7m")
	if !hiddenOn(hour, "7m") {
		t.Fatal("creation restriction leaked into a newly added timeframe")
	}
	// Remembering a line's color or width must not replace the saved custom
	// visibility with the automatically selected creation interval.
	hour.Width = 3
	a.saveDrawingStyle(hour)
	if def := a.set.DrawDefaults["hline"]; def.OnlyOn != "" || !slices.Equal(def.HideOn, []string{"5m"}) || def.Width != 3 {
		t.Fatalf("remembered style overwrote custom visibility: %+v", def)
	}

	// Switch the cell's interval and supply deterministic candles, as its feed
	// would. New drawings use this chart's current interval, not the first one.
	a.interval, a.bars = "5m", fakeBars(600, 300_000)
	a.publishUI()
	a.cell.repaintData()
	tt.Frame()
	tt.Frame()
	fiveID := drawLine(350)
	if d := a.drawingByID(fiveID); d.OnlyOn != "5m" || hiddenOn(d, "5m") || !hiddenOn(d, "1h") {
		t.Fatalf("five-minute drawing has wrong visibility: %+v", d)
	}
	if d := a.drawingByID(oldID); d.OnlyOn != "" || !hiddenOn(d, "5m") || hiddenOn(d, "2h") {
		t.Fatalf("an existing drawing's visibility changed: %+v", d)
	}
	if d := a.drawingByID(hourID); !a.set.Chart.DrawOnlyCreationInterval || a.visible(d) {
		t.Fatal("hourly drawing is visible on the five-minute chart")
	}
	saved := testAppFrom(loadSettings(a.file))
	if d := saved.drawingByID(fiveID); d == nil || d.OnlyOn != "5m" || hiddenOn(d, "5m") {
		t.Fatalf("saved drawing lost its restriction: %+v", d)
	}

	openSettings(t, tt, "图表")
	click(t, tt, "新画线默认仅在创建周期显示")
	click(t, tt, "确认")
	if d := a.newDrawing("hline", 99, 1); d.OnlyOn != "" || !hiddenOn(&d, "5m") || hiddenOn(&d, "1h") {
		t.Fatalf("disabling the option did not restore saved custom visibility: %+v", d)
	}
	if !a.visible(a.drawingByID(fiveID)) || a.visible(a.drawingByID(hourID)) {
		t.Fatal("disabling the default changed existing creation-specific drawings")
	}

	a.openDrawing(fiveID)
	tt.Frame()
	tt.Frame()
	click(t, tt, "可见性")
	click(t, tt, "1小时 显示")
	click(t, tt, "确认")
	d := a.drawingByID(fiveID)
	if d.OnlyOn != "" || hiddenOn(d, "5m") || hiddenOn(d, "1h") || !hiddenOn(d, "2h") || !hiddenOn(d, "7m") {
		t.Fatalf("per-drawing custom edit did not override creation visibility: %+v", d)
	}
	if d := a.drawingByID(hourID); d.OnlyOn != "1h" || !hiddenOn(d, "5m") {
		t.Fatalf("custom edit changed another drawing: %+v", d)
	}
}

func TestDrawingCreationIntervalAPIStyle(t *testing.T) {
	a := testApp()
	a.set.Chart.DrawOnlyCreationInterval = true
	// Older or hand-edited settings may store a style without Kind. The
	// key remains the tool's identity when an API caller edits its default.
	a.set.DrawDefaults = map[string]drawing{"hline": {HideOn: []string{"5m"}}}
	if def := a.drawingDefault("hline"); def.Kind != "hline" {
		t.Fatalf("tool default lost its kind: %+v", def)
	}
	d := a.newDrawing("hline", 1, 1)
	if got := canonicalDrawing(d).Style["onlyOn"]; got != "1h" {
		t.Fatalf("API drawing style onlyOn = %v, want 1h", got)
	}
	schema := drawingStyleSchema()
	for _, raw := range []string{`{"onlyOn":"7m"}`, `{"onlyOn":""}`} {
		if err := validateDrawingStyle(json.RawMessage(raw), schema, "style"); err != nil {
			t.Errorf("valid visibility %s: %v", raw, err)
		}
	}
	if err := validateDrawingStyle(json.RawMessage(`{"onlyOn":"invalid"}`), schema, "style"); err == nil {
		t.Fatal("invalid onlyOn interval was accepted")
	}
	defaults := a.drawingDefaultStyle("hline")
	if _, ok := defaults["onlyOn"]; ok {
		t.Fatal("chart-specific policy leaked into the tool-default schema")
	}
	hideOn, err := json.Marshal(defaults["hideOn"])
	if err != nil || string(hideOn) != `["5m"]` {
		t.Fatalf("API default visibility was replaced: %s, %v", hideOn, err)
	}
}

// Explicit API visibility takes priority over the creation default. In
// particular a legacy caller adding hideOn for the active interval must not
// accidentally create a line hidden everywhere.
func TestDrawingCreationIntervalAPIOverrides(t *testing.T) {
	a, _, onMain, base := drawingTestApp(t)
	onMain(func() { a.set.Chart.DrawOnlyCreationInterval = true })
	create := func(style string) apiDrawingResult {
		t.Helper()
		var out apiDrawingResult
		raw := `{"kind":"hline","points":[{"price":80000}],"style":` + style + `}`
		if err := drawingOperationCall(t, base, "HTTP", "drawing_create", raw, &out); err != "" {
			t.Fatal(err)
		}
		return out
	}
	assertVisible := func(id int64, only string, hour, five, four bool) {
		t.Helper()
		onMain(func() {
			d := a.drawingByID(id)
			if d == nil || d.OnlyOn != only || !hiddenOn(d, "1h") != hour || !hiddenOn(d, "5m") != five || !hiddenOn(d, "4h") != four {
				t.Errorf("unexpected visibility for %d: %+v", id, d)
			}
		})
	}

	automatic := create(`{}`)
	assertVisible(automatic.ID, "1h", true, false, false)
	assertVisible(create(`{"hideOn":["1h"]}`).ID, "", false, true, true)
	assertVisible(create(`{"hideOn":[]}`).ID, "", true, true, true)
	assertVisible(create(`{"onlyOn":"4h","hideOn":["5m"]}`).ID, "4h", false, false, true)

	update := func(style string) {
		t.Helper()
		var out apiDrawingOperationResult
		raw := fmt.Sprintf(`{"id":%d,"style":%s}`, automatic.ID, style)
		if err := drawingOperationCall(t, base, "HTTP", "drawing_update", raw, &out); err != "" {
			t.Fatal(err)
		}
	}
	update(`{"width":3}`)
	assertVisible(automatic.ID, "1h", true, false, false)
	update(`{"hideOn":["1h"]}`)
	assertVisible(automatic.ID, "", false, true, true)
	update(`{"onlyOn":"1h"}`)
	assertVisible(automatic.ID, "1h", true, false, false)
}
