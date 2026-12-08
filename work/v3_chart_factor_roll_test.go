package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"candle/market/v3feed"
)

func TestV3FactorRolloverAtomic(t *testing.T){
	d,i,rows,r:=nativeV3Fixture(t)
	raw,pin:=v3TestFactors(t,r)
	newRec:=r
	newRec.ID=2
	newRec.Factors.Interval.End+=60000
	newRec.Factors.KnownAt=newRec.Factors.Interval.End+1000
	newRec.RegisteredAt=newRec.Factors.KnownAt+1000
	newRec.Factors.Bands=[]v3feed.FactorBand{
		{Interval:v3feed.Interval{Start:i.Start,End:i.Start+1800000},Factor:"0.5"},
		{Interval:v3feed.Interval{Start:i.Start+1800000,End:newRec.Factors.Interval.End},Factor:"1"},
	}
	raw2,pin2:=v3TestFactors(t,newRec)
	foreign:=newRec;foreign.Factors.Raw.Scope="foreign"
	raw3,pin3:=v3TestFactors(t,foreign)
	nextRows:=append([]v3feed.Observation(nil),rows...)
	o:=rows[len(rows)-1]
	o.Bar.OpenAt=i.End
	end:=i.End+60000
	o.Bar.CloseAt=&end;o.ReceivedAt=end+1;o.CommitID="61"
	nextRows=append(nextRows,o)
	key,_:=json.Marshal(d)
	cursor:=func(db,n string)string{return "e1."+strings.Repeat(db,32)+"."+v3TestDigest(key)+"."+n}
	var phase atomic.Int32
	var factors,snapshots atomic.Int32
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,q *http.Request){
		switch q.URL.Path{
		case "/v3/factors":
			factors.Add(1)
			switch phase.Load(){
			case 0,6:w.Header().Set("X-Factor-SHA256",pin);_,_=w.Write(raw)
			case 5:w.Header().Set("X-Factor-SHA256",pin3);_,_=w.Write(raw3)
			default:w.Header().Set("X-Factor-SHA256",pin2);_,_=w.Write(raw2)
			}
		case "/v3/snapshot":
			snapshots.Add(1)
			p:=phase.Load()
			if p==1{w.WriteHeader(503);return}
			db,n,v:="a","60",rows
			if p!=0{
				if q.URL.Query().Get("to")!="3720000"{t.Error("new range not requested",q.URL)}
				n,v="61",nextRows
				if p==2{db="b"}
				if p==3{v=nextRows[1:]}
			}
			_=json.NewEncoder(w).Encode(map[string]any{"dataset":d,"cursor":"s1"+cursor(db,n)[2:]+"."+n,"event_cursor":cursor(db,n),"bars":v})
		default:t.Error("unexpected endpoint",q.URL);w.WriteHeader(500)
		}
	}))
	defer srv.Close()
	ctx:=context.Background()
	v:=v3ChartFeed{intradayAdjustment:"forward",base:srv.URL,token:"synthetic-token-123"}
	s,e:=v.open(ctx,"US:AAPL","1m",0,1000)
	if e!=nil{t.Fatal(e)}
	defer s.client.Close()
	before,e:=s.bars(ctx,s.prior)
	if e!=nil||before[0].H!=101{t.Fatal(e,before)}
	if b,changed,e:=s.rollFactor(ctx);e!=nil||changed||b!=nil||snapshots.Load()!=1{t.Fatal(e,changed)}
	for _,p:=range []int32{1,2,3,5}{
		phase.Store(p)
		if b,changed,e:=s.rollFactor(ctx);e==nil||changed||b!=nil||s.pin!=pin||s.prior.Interval!=i||s.prior.Cursor!=cursor("a","60"){t.Fatal(p,e,changed,s.pin)}
	}
	phase.Store(4)
	s.expectedPin=pin
	if _,changed,e:=s.rollFactor(ctx);e!=errV3ChartPin||changed||s.pin!=pin{t.Fatal("explicit pin not enforced",e)}
	s.expectedPin=""
	after,changed,e:=s.rollFactor(ctx)
	if e!=nil||!changed||len(after)!=61||after[0].H!=50.5||before[0].H!=101||s.pin!=pin2||s.prior.Interval!=newRec.Factors.Interval||s.prior.Cursor!=cursor("a","61"){t.Fatal(e,changed,len(after),s.prior.Interval)}
	if _,changed,e=s.rollFactor(ctx);e!=nil||changed{t.Fatal(e,changed)}
	count:=snapshots.Load()
	phase.Store(6)
	if _,changed,e=s.rollFactor(ctx);e==nil||changed||s.pin!=pin2||snapshots.Load()!=count{t.Fatal("rollback admitted",e,changed)}
}
