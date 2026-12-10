package main

import (
	"math"
	"testing"

	"candle/market"
)

func TestChanValidationFrozenNextOpenAndCosts(t *testing.T){
	s,_:=snapshotFixture(t,"long","close-above")
	f:=s.Forecast
	f.StructureAsOf=2000
	bars:=[]market.Bar{{T:1000,O:100,H:101,L:99,C:100,V:1},{T:2000,O:100,H:103,L:99,C:102,V:1},{T:3000,O:102,H:111,L:101,C:108,V:1}}
	avail:=func(b market.Bar)int64{return b.T+1000}
	adj:=func(a,b market.Bar)bool{return b.T-a.T==1000}
	r:=chanValidateFrozen(bars,0,2,1,f,chanValidationCosts{5,3},avail,adj,false)
	entry,exit:=102*1.0003,110*.9997
	want:=(exit-entry-(entry+exit)*.0005)/(entry-98)
	if r.Status!="closed"||r.Condition!=1||r.Entry!=2||r.Exit!=2||math.Abs(r.NetR-want)>1e-10{t.Fatalf("%+v",r)}
	if got:=chanValidateFrozen(bars,0,1,1,f,chanValidationCosts{},avail,adj,false);got.Status!="no-next-bar"{t.Fatalf("crossed fold %+v",got)}
	bars[2].L=97
	if got:=chanValidateFrozen(bars,0,2,1,f,chanValidationCosts{},avail,adj,false);got.Status!="ambiguous-exit"{t.Fatalf("invented exit %+v",got)}
	bars[2].O=104
	if got:=chanValidateFrozen(bars,0,2,1,f,chanValidationCosts{},avail,adj,false);got.Status!="skipped-entry"{t.Fatalf("chased entry %+v",got)}
}
func TestChanValidationOverlapAndExport(t *testing.T){
	rows:=[]chanValidationOutcome{{Publication:1,Entry:3,Exit:6,Status:"closed",NetR:-1},{Publication:2,Entry:4,Exit:5,Status:"closed",NetR:9,Shadow:true},{Publication:7,Entry:8,Exit:-1,Status:"open"},{Publication:9,Entry:10,Exit:11,Status:"closed",NetR:2}}
	got:=chanValidationSinglePosition(rows,false)
	if got[1].Status!="overlap-rejected"||got[3].Status!="overlap-rejected"||summarizeChanValidation(got).Completed!=1||rows[1].NetR!=9{t.Fatalf("%+v",got)}
	shadow:=chanValidationSinglePosition(rows,true)
	if len(shadow)!=1||shadow[0].NetR!=9{t.Fatal("shadow not independent")}
	r:=chanValidationReport{Windows:[]chanValidationWindow{{Number:1,Baseline:got,Shadow:shadow}}}
	if sheets:=chanValidationSheets(r);len(sheets)!=3{t.Fatal("report incomplete")}else if data,err:=buildXLSX(sheets);err!=nil||len(data)==0{t.Fatalf("export %v",err)}
}
