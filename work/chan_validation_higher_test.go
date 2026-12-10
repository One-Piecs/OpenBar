package main

import (
	"testing"
	"candle/market"
)

func TestChanValidationHigherCausalPrefix(t *testing.T){
	ctx:=chanForecastContext{Market:"crypto",Symbol:"BTCUSDT",Interval:"1m"}
	base:=int64(1800000000000)
	var bars []market.Bar
	for i:=0;i<200;i++{
		p:=100+float64(i%17)
		bars=append(bars,market.Bar{T:base+int64(i)*60000,O:p,H:p+1,L:p-1,C:p,V:2})
	}
	derived:=deriveChanValidationHigher(bars,ctx,"5m")
	if len(derived)!=40||derived[0].V!=10||derived[0].H!=105||derived[0].C!=104{t.Fatalf("aggregation %+v",derived[:min(1,len(derived))])}
	cut:=base+175*60000
	calc:=newChanValidationHigher(chanValidationHigherInput{Interval:"5m",Rows:derived},ctx,"default",false)
	prefix:=newChanValidationHigher(chanValidationHigherInput{Interval:"5m",Rows:derived[:35]},ctx,"default",false)
	h:=calc(cut)
	if h.Status!="ready"||h.Bars!=35||h.AsOf!=cut||h!=prefix(cut){t.Fatalf("future higher input %+v",h)}
	if h=calc(cut-1);h.Bars!=34||h.Status=="ready"{t.Fatalf("forming bar counted %+v",h)}
	gap:=append([]market.Bar(nil),derived[:20]...);gap=append(gap,derived[21:]...)
	if h:=newChanValidationHigher(chanValidationHigherInput{Interval:"5m",Rows:gap},ctx,"default",false)(cut);h.Status=="ready"{t.Fatalf("missing parent bridged %+v",h)}
	if h:=calc(cut+100*60000);h.Status!="stale"{t.Fatalf("stale higher counted %+v",h)}
	childGap:=append([]market.Bar(nil),bars[:2]...);childGap=append(childGap,bars[3:]...)
	if got:=deriveChanValidationHigher(childGap,ctx,"5m");len(got)!=39||got[0].T!=base+300000{t.Fatal("incomplete group not discarded")}
}
