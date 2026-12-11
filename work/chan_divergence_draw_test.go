package main

import (
	"testing"
	"candle/chanlun"
)

func TestChanDivergenceLabelsAndLegacyParams(t *testing.T) {
	for _, tc := range []struct{ top,trend bool; label string }{
		{true,false,"顶部力度减弱"},
		{false,false,"底部力度减弱"},
		{true,true,"顶背驰信号"},
		{false,true,"底背驰信号"},
	} {
		if got:=chanDivergenceLabel(chanlun.DivergenceSignal{Top:tc.top,Trend:tc.trend});got!=tc.label {t.Fatalf("label=%s want %s",got,tc.label)}
	}
	old:=[]float64{0,1,1,1,1,1,1,0}
	if !chanShowDivergence(old) {t.Fatal("old settings must default to showing divergence")}
	ind:=indicator{Kind:forkChanKind,Params:old}
	ind.fix()
	if len(ind.Params)!=10||ind.Params[7]!=0||!chanShowDivergence(ind.Params) {t.Fatalf("migration changed levels or default: %v",ind.Params)}
	ind.Params[8]=0
	if chanShowDivergence(ind.Params) {t.Fatal("toggle ignored")}
}
