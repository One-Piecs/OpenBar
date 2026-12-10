package main

import (
	"testing"
	"candle/market"
)

func TestChanMinuteEvidence(t *testing.T){
	start:=int64(60000)
	rows:=[]market.Bar{{T:start,O:100,H:106,L:99,C:105,V:1},{T:start+60000,O:105,H:111,L:104,C:110,V:1},{T:start+120000,O:110,H:110,L:97,C:99,V:1}}
	parent:=market.Bar{T:start,O:100,H:111,L:97,C:99,V:3}
	check:=func(want string,b []market.Bar,p market.Bar){
		t.Helper()
		got:=resolveChanMinute(p,b,start,start+180000,true,98,110)
		if got.Status!=want{t.Fatalf("got %+v want %s",got,want)}
		if want=="minute"&&(got.Reason!="target"||got.At!=start+60000){t.Fatalf("incorrect order %+v",got)}
	}
	check("minute",rows,parent)
	check("incomplete-minutes",rows[:2],parent)
	p:=parent;p.H=112;check("inconsistent-ohlc",rows,p)
	dup:=append([]market.Bar(nil),rows...);dup[1].T=dup[0].T;check("incomplete-minutes",dup,parent)
	same:=append([]market.Bar(nil),rows...);same[0].H=111;same[0].L=97;check("same-minute",same,parent)
}
