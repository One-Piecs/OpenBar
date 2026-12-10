package main

import(
	"path/filepath"
	"testing"
	"candle/market"
)

func TestChanDirectionForwardProtocol(t *testing.T){
	var bars []market.Bar
	for i:=0;i<27;i++{
		p:=100+float64(i)
		bars=append(bars,market.Bar{T:int64(i+1)*60000,O:p,H:p+2,L:p-1,C:p+1,V:1})
	}
	adj:=func(a,b market.Bar)bool{return b.T-a.T==60000}
	anchor:=bars[12]
	f:=chanForecast{ModelVersion:"test",AnalysisVersion:"a",ParamVersion:"p",Status:"ready",Direction:"long",LastClosedTime:anchor.T,LastClosedPrice:anchor.C,StructureAsOf:anchor.T+60000,AsOf:anchor.T+60000}
	f.Regime.Version="r"
	b:=chanDirectionBook{Feed:"BTC",Version:chanDirectionVersion(f)}
	// Publication happened within the next bar: its extremes are excluded.
	now:=anchor.T+90000
	b,changed:=advanceChanDirection(b,bars[:13],adj,&f,now)
	if !changed||b.Seen!=1||b.Pending[0].Baseline!="long"{t.Fatalf("freeze %+v",b)}
	original:=b
	b,changed=advanceChanDirection(b,bars[:25],adj,&f,now)
	if changed||b.Matured!=0{t.Fatal("early settlement or duplicate anchor")}
	b,changed=advanceChanDirection(b,bars[:26],adj,nil,now)
	if !changed||b.Matured!=1||b.Hits!=1||b.Pairs!=1||b.BaselineHits!=1||b.SeparatePairs!=1||!b.valid(b.key()){t.Fatalf("settlement %+v",b)}
	if len(original.Pending)!=1{t.Fatal("mutated prior book")}
	path:=filepath.Join(t.TempDir(),"snapshots.json")
	var store,restored chanForecastSnapshotStore
	store.load(path)
	store.directionBooks[b.key()]=b
	if err:=store.save();err!=nil{t.Fatal(err)}
	restored.load(path)
	if restored.directionBooks[b.key()].Hits!=1{t.Fatal("lost persisted book")}
	gapped:=append([]market.Bar(nil),bars...)
	gapped[15].T+=1
	b,_=advanceChanDirection(original,gapped,adj,nil,now)
	if b.Gap!=1||b.Calls!=0{t.Fatalf("gap counted as outcome %+v",b)}
	corrected:=append([]market.Bar(nil),bars...)
	corrected[12].C+=.5
	b,_=advanceChanDirection(original,corrected,adj,nil,now)
	if b.Gap!=1||b.Calls!=0{t.Fatal("corrected anchor settled")}
	neutral:=original
	neutral.Pending=append([]chanDirectionObservation(nil),original.Pending...)
	neutral.Pending[0].Prediction="neutral"
	b,_=advanceChanDirection(neutral,bars,adj,nil,now)
	if b.Abstained!=1||b.Calls!=0||b.Pairs!=0{t.Fatal("neutral counted as directional call")}
}
