package v3feed

import(
	"testing"
	"time"
)

func TestRawQuotePreviewDoesNotNeedFactors(t *testing.T){
	d:=fixture();d.Basis="date-v1"
	start:=int64(1800000000000)
	o:=observation(start-60000,"1","1")
	o.Bar.Confirmed=nil;o.Bar.CloseAt=nil;o.ReceivedAt=start
	p:=Checkpoint{Dataset:d,Interval:Interval{start-60000,start+1},Cursor:token(d,1),Bars:[]Observation{o}}
	now:=time.UnixMilli(start+10000)
	b,e:=NewRawQuotePreviewBasis(p,now);if e!=nil{t.Fatal(e)}
	q:=QuoteMinutePreview{Symbol:d.Symbol,Minute:start,First:100,High:105,Low:98,Last:103,Samples:4,EventAt:start+9000,ReceivedAt:start+9500}
	v,ok:=b.Project(q,now)
	if !ok||v.Last!=103||v.High!=105||v.Low!=98||v.FactorPin!=""{t.Fatal(v,ok)}
	q.EventAt=start;q.ReceivedAt=start
	if _,ok=b.Project(q,now);ok{t.Fatal("older sample")}
	p.Bars[0].ReceivedAt=now.UnixMilli()+1
	if _,e=NewRawQuotePreviewBasis(p,now);e==nil{t.Fatal("future receipt")}
}
