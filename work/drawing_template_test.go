package main

import (
	"path/filepath"
	"reflect"
	"testing"

	"candle/lang"
)

func TestDrawingTemplateMenu(t *testing.T) {
	a, tt := drawingWidthApp(t, true, "en")
	a.file = filepath.Join(t.TempDir(), "settings.json")
	click(t, tt, lang.T("画线设置"))
	click(t, tt, lang.T("向左延伸"))
	click(t, tt, lang.T("模板"))
	click(t, tt, lang.T("另存为…"))
	tt.Type("  Support  ")
	tt.Frame()
	shot(t, tt, "template-save-as")
	click(t, tt, lang.T("保存"))
	click(t, tt, lang.T("取消"))
	saved := loadSettings(a.file)
	if a.selected().ExtL || !saved.DrawTemplates["trend"]["Support"].ExtL || saved.DrawDefaults["trend"].ExtL {
		t.Fatal("saving a template committed the preview or failed to persist the named style")
	}
	click(t, tt, lang.T("画线设置"))
	click(t, tt, lang.T("模板"))
	click(t, tt, lang.F("套用模板 %s", "Support"))
	click(t, tt, lang.T("确认"))
	if !a.selected().ExtL || !a.newDrawing("trend", 7, 2).ExtL {
		t.Fatal("confirmation did not keep the applied style")
	}
	click(t, tt, lang.T("画线模板"))
	click(t, tt, lang.T("另存为…"))
	tt.Type("Support")
	tt.Frame()
	click(t, tt, lang.T("覆盖"))
	if len(a.set.DrawTemplates["trend"]) != 1 {
		t.Fatal("replacing a template made a duplicate")
	}
}

func TestDrawingTemplateScope(t *testing.T) {
	a := testApp()
	a.saveDrawingTemplate("  ", builtinDrawing("fib"))
	if len(a.set.DrawTemplates) != 0 {
		t.Fatal("accepted blank template name")
	}
	for _, tool := range drawTools {
		d := builtinDrawing(tool.kind)
		d.ID, d.Locked, d.Text = 1, true, "private"
		d.Pts = []point{{T: 10, P: 20}}
		d.Account, d.Risk, d.RiskAmt = 1000, 15, true
		a.saveDrawingTemplate("A", d)
	}
	for _, tool := range drawTools {
		d := a.set.DrawTemplates[tool.kind]["A"]
		if d.Kind != tool.kind || d.Text != "" || d.ID != 0 || d.Locked || d.Pts != nil || d.Account != 0 || d.Risk != 0 || d.RiskAmt {
			t.Errorf("unexpected template for %s: %+v", tool.kind, d)
		}
	}
}

// A template saved from a drawing only on 1h leaves one on 5m in sight.
func TestDrawingTemplateKeepsVisibility(t *testing.T) {
	a, tt := drawingWidthApp(t, true, "en")
	src := *a.selected()
	src.OnlyOn = "1h"
	a.saveDrawingTemplate("Hourly", src)
	a.interval, a.selected().OnlyOn, a.selected().Width = "5m", "5m", src.Width+1
	a.publishUI()
	tt.Frame()
	click(t, tt, lang.T("画线模板"))
	click(t, tt, lang.F("套用模板 %s", "Hourly"))
	if d := a.selected(); d == nil || d.Width != src.Width || !a.visible(d) {
		t.Fatalf("applied template hid the drawing: %+v", d)
	}
}

func TestDrawingTemplateFib(t *testing.T) {
	previous := lang.Shown()
	t.Cleanup(func() { lang.Set(previous) })
	lang.Set("en")
	a := testApp()
	a.file = filepath.Join(t.TempDir(), "settings.json")
	a.set.Magnet = false
	tt := newTester(a, true)
	defer tt.Close()
	clickTool(t, tt, lang.T("斐波那契回撤"))
	clickPlot(tt, a, 190, 430)
	clickPlot(tt, a, 620, 210)
	d := a.selected()
	if d == nil || d.Kind != "fib" {
		t.Fatal("no retracement")
	}
	base := cloneDrawing(*d)
	style := cloneDrawing(base)
	style.Levels[4].C = hx("#ff9800")
	style.Levels[2].Off = true
	style.Levels[5].V = 0.65
	style.HideOn = []string{"1m"}
	style.Style = lineDashed
	style.Pts[0].P++
	style.Locked, style.Text, style.Hidden, style.Behind = true, "source", true, true
	a.saveDrawingTemplate("Golden Zone", style)
	style.Levels[5].V = 0.7
	style.HideOn[0] = "5m"
	a.saveDrawingTemplate("Scalping", style)
	a.saveDrawingTemplate("Swing Trading", base)
	a.saveDrawingTemplate("Golden Zone", builtinDrawing("fib_ext"))
	a.saveDrawingTemplate("Extension only", builtinDrawing("fib_ext"))
	a.set.DrawTemplates = loadSettings(a.file).DrawTemplates
	click(t, tt, lang.T("画线设置"))
	click(t, tt, lang.T("模板"))
	if _, ok := tt.Find(lang.F("套用模板 %s", "Extension only")); ok {
		t.Fatal("extension template appeared on retracement")
	}
	shot(t, tt, "fib-templates")
	click(t, tt, lang.F("套用模板 %s", "Golden Zone"))
	got := a.selected()
	if got.Levels[5].V != 0.65 || got.Levels[4].C != hx("#ff9800") || !got.Levels[2].Off || got.HideOn[0] != "1m" || got.Style != lineDashed {
		t.Fatalf("missing style: %+v", got)
	}
	if got.ID != base.ID || !reflect.DeepEqual(got.Pts, base.Pts) || got.Text != base.Text || got.Locked || got.Hidden || got.Behind {
		t.Fatal("template changed drawing identity, anchors or state")
	}
	click(t, tt, lang.T("取消"))
	if !reflect.DeepEqual(*a.selected(), base) {
		t.Fatal("Cancel kept the preview")
	}
	click(t, tt, lang.T("画线模板"))
	shot(t, tt, "fib-toolbar")
	click(t, tt, lang.F("套用模板 %s", "Scalping"))
	if a.selected().Levels[5].V != 0.7 {
		t.Fatal("toolbar did not apply")
	}
	a.undoDrawings()
	tt.Frame()
	tt.Frame()
	if !reflect.DeepEqual(*a.selected(), base) {
		t.Fatal("undo lost original")
	}
	click(t, tt, lang.T("画线设置"))
	click(t, tt, lang.T("模板"))
	click(t, tt, lang.F("删除模板 %s", "Golden Zone"))
	click(t, tt, lang.T("确认"))
	saved := loadSettings(a.file)
	if len(saved.DrawTemplates["fib"]) != 2 || len(saved.DrawTemplates["fib_ext"]) != 2 || !reflect.DeepEqual(*a.selected(), base) {
		t.Fatal("delete applied a style or affected another tool")
	}
}
