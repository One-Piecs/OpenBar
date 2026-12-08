package v3feed

import (
	"testing"
	"time"
)

func TestQuotePreviewBasisCoverageAndAuthority(t *testing.T){
	p,r:=factorFixture()
	start:=int64(1800000000000)
	p.Checkpoint.Interval=Interval{start-60000,start+10000}
	o:=observation(start-60000,"1","7")
	o.Bar.Confirmed=nil;o.Bar.CloseAt=nil;o.ReceivedAt=start
	p.Checkpoint.Bars=[]Observation{o}
	r.Factors.Interval=p.Checkpoint.Interval
	r.Factors.Bands=[]FactorBand{{Interval{start-60000,start},"0.5"},{Interval{start,start+10000},"1"}}
	r.Factors.KnownAt=start+10000;r.RegisteredAt=start+11000
	_,basis,e:=normalizeFactors(r.Factors);if e!=nil{t.Fatal(e)};r.Basis=basis
	raw,pin:=factorBytes(t,r)
	now:=time.UnixMilli(start+12000)
	b,e:=NewQuotePreviewBasis(p.Checkpoint,raw,pin,now);if e!=nil{t.Fatal(e)}
	q:=QuoteMinutePreview{Symbol:"AAPL.US",Minute:start,First:100,High:105,Low:98,Last:103,Samples:4,EventAt:start+9000,ReceivedAt:start+9500}
	v,ok:=b.Project(q,now)
	if !ok||v.High!=105||v.Low!=98||v.Last!=103||v.FactorPin!=pin{t.Fatal(v,ok)}
	bad:=q;bad.EventAt=start+10000;bad.ReceivedAt=start+11000
	if _,ok=b.Project(bad,now);ok{t.Fatal("factor extrapolated")}
	bad=q;bad.Symbol="MSFT.US"
	if _,ok=b.Project(bad,now);ok{t.Fatal("foreign quote")}
	bad=q;bad.EventAt=start;bad.ReceivedAt=start
	if _,ok=b.Project(bad,now);ok{t.Fatal("older than reference")}
	bad=q;bad.Minute=start+60000;bad.EventAt=start+61000;bad.ReceivedAt=start+61100
	if _,ok=b.Project(bad,time.UnixMilli(start+61200));ok{t.Fatal("gap")}
	if _,e=NewQuotePreviewBasis(p.Checkpoint,raw,"bad",now);e==nil{t.Fatal("unverified pin")}
	p.Checkpoint.Dataset.Scope="foreign"
	if _,e=NewQuotePreviewBasis(p.Checkpoint,raw,pin,now);e==nil{t.Fatal("foreign scope")}
}
