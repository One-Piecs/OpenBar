package main

import "testing"

func TestAccumProBuiltinSettings(t *testing.T) {
	a := withIndicators("accum_pro")
	tt := newTester(a, true)
	defer tt.Close()
	a.openIndicator(a.indicators[0].ID)
	tt.Frame()
	tt.Frame()
	for _, label := range []string{"低点检测周期", "吸货平滑周期", "风险周期"} {
		if !tt.HasText(label) {
			t.Fatalf("missing %q: %v", label, tt.Texts())
		}
	}
	k := kindOfMust(t, "accum_pro")
	if !k.script.IsStrategy || !k.script.HasAlertCall {
		t.Fatal("expected strategy and script alerts")
	}
}
