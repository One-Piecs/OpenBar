package chanlun

import (
	"encoding/json"
	"os"
	"testing"
	"candle/market"
)

func TestChanLatestReferenceParity(t *testing.T){
	path:=os.Getenv("CHAN_REFERENCE_FIXTURE")
	if path==""{t.Skip("set CHAN_REFERENCE_FIXTURE to pinned trend-workbench output")}
	type pivot struct{Point [2]float64;Known int;Top bool}
	type leg struct{From,To [2]float64;Known int;Confirmed bool}
	type zone struct{First,Last int;Low,High float64;Broken bool}
	type fixture struct{Name string;Old bool;Bars []market.Bar;Pivots []pivot;Pens,Segments []leg;Zones,PenZones []zone}
	var tests []fixture
	raw,err:=os.ReadFile(path);if err!=nil{t.Fatal(err)}
	if err=json.Unmarshal(raw,&tests);err!=nil{t.Fatal(err)}
	if len(tests)!=20{t.Fatalf("incomplete reference set: %d",len(tests))}
	for _,tc:=range tests{
		t.Run(tc.Name,func(t *testing.T){
			ch:=Analyze(tc.Bars,tc.Old)
			pt:=func(p Point)[2]float64{return [2]float64{float64(p.Index),p.Price}}
			if len(ch.Pivots)!=len(tc.Pivots){t.Errorf("pivots count %d != %d",len(ch.Pivots),len(tc.Pivots))}
			for i,x:=range ch.Pivots[:min(len(ch.Pivots),len(tc.Pivots))]{if got:=(pivot{pt(x.Point),x.Known,x.Top});got!=tc.Pivots[i]{t.Errorf("pivot %d: %+v != %+v",i,got,tc.Pivots[i]);break}}
			checkLegs:=func(name string,got []Leg,want []leg){
				if len(got)!=len(want){t.Errorf("%s count %d != %d",name,len(got),len(want))}
				for i,x:=range got[:min(len(got),len(want))]{if actual:=(leg{pt(x.From),pt(x.To),x.Known,x.Confirmed});actual!=want[i]{t.Errorf("%s %d: %+v != %+v",name,i,actual,want[i]);break}}
			}
			checkZones:=func(name string,got []Zone,want []zone){
				if len(got)!=len(want){t.Errorf("%s count %d != %d",name,len(got),len(want))}
				for i,x:=range got[:min(len(got),len(want))]{if actual:=(zone{x.First,x.Last,x.Low,x.High,x.Broken});actual!=want[i]{t.Errorf("%s %d: %+v != %+v",name,i,actual,want[i]);break}}
			}
			checkLegs("pens",ch.Pens,tc.Pens);checkLegs("segments",ch.Segments,tc.Segments)
			checkZones("segment zones",ch.SegmentZones,tc.Zones);checkZones("pen zones",ch.PenZones,tc.PenZones)
		})
	}
}
