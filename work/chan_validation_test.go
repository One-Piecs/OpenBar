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

func TestChanValidationRejectsMaintenanceWindowWithDiagnostic(t *testing.T) {
	start := chanTimeFixture(t, "2026-12-10T00:53:00Z")
	bars := make([]market.Bar, 1004)
	for i := range bars {
		bars[i] = market.Bar{T:start+int64(i)*60000,O:100,H:101,L:99,C:100,V:1}
	}
	ctx := chanForecastContext{Market:"us",Symbol:"US:AVGO",Interval:"1m",Source:"hub",Adjustment:"none"}
	r := buildChanValidation(bars,ctx,"eth",false)
	if r.Status != "invalid-input" || r.InputIssue == nil || r.InputIssue.Reason != "invalid-session-close" ||
		r.InputIssue.Row != 8 || r.InputIssue.Bar.T != chanTimeFixture(t,"2026-12-10T01:00:00Z") || len(r.Windows) != 0 {
		t.Fatalf("unexpected diagnostic: %+v / %+v",r,r.InputIssue)
	}
	if data,err := buildXLSX(chanValidationSheets(r)); err != nil || len(data)==0 { t.Fatalf("diagnostic export: %v",err) }
	// Removing the synthetic maintenance bars here is a test fixture only;
	// production continues to reject the original input.
	eligible := append(append([]market.Bar(nil),bars[:7]...),bars[67:]...)
	if issue:=chanValidationInvalidInput(eligible,func(b market.Bar)int64{v,_:=chanListedClose(ctx.Symbol,"eth",ctx.Interval,b.T);return v});issue!=nil { t.Fatalf("eligible rows rejected: %+v",issue) }
}

func TestChanValidationInputDiagnosticReasons(t *testing.T) {
	first := market.Bar{T:60000,O:100,H:101,L:99,C:100,V:1}
	second := first; second.T += 60000
	avail := func(b market.Bar) int64 {return b.T+60000}
	for _,tc := range []struct{name string; mutate func(*market.Bar); want string}{
		{"invalid",func(b *market.Bar){b.H=math.NaN()},"invalid-ohlcv"},
		{"duplicate",func(b *market.Bar){b.T=first.T},"duplicate-time"},
		{"out of order",func(b *market.Bar){b.T=first.T-1000},"out-of-order"},
	} {
		t.Run(tc.name,func(t *testing.T){
			b:=second;tc.mutate(&b)
			issue:=chanValidationInvalidInput([]market.Bar{first,b},avail)
			if issue==nil||issue.Row!=2||issue.Reason!=tc.want||issue.PreviousTime!=first.T{t.Fatalf("diagnostic %+v",issue)}
		})
	}
	if issue:=chanValidationInvalidInput([]market.Bar{first,second},avail);issue!=nil{t.Fatalf("valid input rejected: %+v",issue)}
}

func TestChanValidationViewSummaryWeighted(t *testing.T){
	windows:=[]chanValidationWindow{
		{HigherReady:240,Baseline:[]chanValidationOutcome{{Status:"closed",NetR:1,NetPct:2},{Status:"closed",NetR:3,NetPct:4}},Shadow:[]chanValidationOutcome{{Status:"open"}}},
		{HigherReady:239,HigherUnavailable:1,Baseline:[]chanValidationOutcome{{Status:"closed",NetR:-1,NetPct:-3},{Status:"open"}},Shadow:[]chanValidationOutcome{{Status:"closed",NetR:-2,NetPct:-1}}},
	}
	b,s,r,u:=chanValidationViewSummary(windows)
	if b.Published!=4||b.Completed!=3||b.Wins!=2||b.MeanR!=1||b.MeanPct!=1||s.Published!=2||s.Completed!=1||s.MeanR!=-2||r!=479||u!=1{t.Fatalf("bad summary: %+v %+v %d %d",b,s,r,u)}
}
