package main

import (
	"testing"
	"slices"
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
	ind:=indicator{Kind:"chan",Params:old}
	ind.fix()
	if len(ind.Params)!=chanParamStorageCount||!slices.Equal(ind.Params[:chanLegacyParamCount],[]float64{0,1,1,1,1,1,1,0,1,0})||ind.Params[7]!=0||!chanShowDivergence(ind.Params) {t.Fatalf("migration changed levels or default: %v",ind.Params)}
	if !slices.Equal(ind.Params[chanLegacyParamCount:chanParamCount],[]float64{0,0,0,0.85,1,0}) {t.Fatalf("Advanced defaults changed: %v",ind.Params)}
	if !slices.Equal(ind.Params[chanParamCount:],[]float64{0,5,3,0}) {t.Fatalf("linked template defaults changed: %v",ind.Params)}
	ind.Params[8]=0
	if chanShowDivergence(ind.Params) {t.Fatal("toggle ignored")}
}
