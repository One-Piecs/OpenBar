package main

import (
	"path/filepath"
	"testing"

	"candle/market"
)

func TestChanForecastJournalPersistenceAndAudit(t *testing.T){
	s,bars:=snapshotFixture(t,"long","close-above")
	s.Forecast.ModelVersion="test-model"
	initial:=*s.Audit
	bars=append(bars,market.Bar{T:2000,O:100,H:103,L:99,C:102,V:1})
	s.resume(bars)
	if len(s.Events)!=1||s.Events[0].Kind!="condition-met"{t.Fatalf("missing trigger %+v",s.Events)}
	triggered:=s
	bars=append(bars,market.Bar{T:3000,O:102,H:106,L:101,C:104,V:1},market.Bar{T:4000,O:104,H:107,L:103,C:106,V:1})
	s.resume(bars)
	if len(s.Events)!=2||s.Events[1].Kind!="target1"||len(triggered.Events)!=1{t.Fatal("first target duplicate or mutation")}
	bars=append(bars,market.Bar{T:5000,O:106,H:111,L:97,C:100,V:1})
	s.resume(bars)
	if len(s.Events)!=3||s.Events[2].Reason!="stop-target-same-bar"||s.Events[2].Bar!=savedBarFrom(bars[len(bars)-1]){t.Fatalf("missing observed parent %+v",s.Events)}
	if *s.Audit!=initial||s.InputCount==initial.Count{t.Fatal("publication fingerprint rewritten")}
	path:=filepath.Join(t.TempDir(),"journal.json")
	key:=chanForecastSnapshotKey(s.Symbol,s.Interval,s.Old,s.RTH,s.Side)
	var store,restored chanForecastSnapshotStore
	store.load(path)
	if err:=store.put(key,s);err!=nil{t.Fatal(err)}
	restored.load(path)
	got:=restored.entries[key]
	if restored.loadErr!=nil||len(got.Events)!=3||*got.Audit!=initial{t.Fatalf("journal roundtrip %+v",got)}
	legacy:=s
	legacy.Audit=nil
	legacy.Events=nil
	legacy.Created++
	groups:=chanForecastCohorts([]chanForecastSnapshot{s,s,legacy})
	if len(groups)!=2{t.Fatalf("legacy mixed with current %+v",groups)}
	for _,g:=range groups{
		if g.Records!=1||g.Terminal!=1||g.Ambiguous!=1{t.Fatalf("duplicate or incorrect counts %+v",g)}
		if g.Partial==1&&(g.Triggered!=0||g.Target1!=0){t.Fatal("invented old events")}
		if g.Partial==0&&(g.Triggered!=1||g.Target1!=1){t.Fatal("lost recorded events")}
	}
}
