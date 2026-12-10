package chanlun

import (
	"testing"
	"candle/market"
)
func TestConditionalScenariosRetestBoundary(t *testing.T){
	for _,price:=range []float64{80,100,120}{
		bars:=[]market.Bar{{T:1,O:price,H:price+1,L:price-1,C:price,V:1}}
		ch:=Chart{SegmentZones:[]Zone{{Low:90,High:110,Last:0}}}
		got,ok:=ConditionalScenarios(bars,ch)
		if !ok||got.Basis!="segment-center"||got.Low!=90||got.High!=110{t.Fatalf("%+v",got)}
		u,d,r:=got.Cases[0],got.Cases[1],got.Cases[2]
		if u.ReturnFirst!=(price<90)||d.ReturnFirst!=(price>110)||r.ReturnFirst!=(price<90||price>110){t.Fatal("incorrect return requirement")}
		contains:=func(s Scenario,p float64)bool{for _,v:=range s.Points{if v==p{return true}};return false}
		if !contains(u,110)||!contains(d,90)||u.Extension<=110||d.Extension>=90{t.Fatal("inconsistent retest geometry")}
	}
}
