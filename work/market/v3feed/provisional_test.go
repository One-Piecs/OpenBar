package v3feed

import(
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)
func TestPinnedHubProvisionalContract(t *testing.T){
	path:=os.Getenv("HUB_SYNTHETIC_PROVISIONAL_OUT")
	if path==""{t.Skip("cross-repository fixture not supplied")}
	raw,e:=os.ReadFile(path);if e!=nil{t.Fatal(e)}
	var rows []json.RawMessage
	if !decodeWire(raw,&rows)||len(rows)!=4{t.Fatal("fixture shape")}
	var state ProvisionalState
	var prior ProvisionalEnvelope
	for i,r:=range rows{
		var v ProvisionalEnvelope
		if !decodeWire(r,&v){t.Fatal("wire",i)}
		now:=time.UnixMilli(v.AsOf)
		if e=state.Adopt(v,v.Reference,now);e!=nil{t.Fatal(i,e)}
		if i==2{
			last:=observation(v.Boundary-60000,"1","1");last.Bar.Confirmed=nil;last.Bar.CloseAt=nil
			last.ReceivedAt=v.Boundary;last.Bar.Volume=10
			p:=Checkpoint{Dataset:v.Reference,Interval:Interval{v.Boundary-60000,v.AsOf},Cursor:token(v.Reference,1),Bars:[]Observation{last}}
			if c,ok:=state.Display(p,now);!ok||c.High!="105"||c.Volume!="7"{t.Fatal(c,ok)}
			next:=last;next.Bar.OpenAt=v.Boundary;next.ReceivedAt=v.Boundary+1;next.CommitID="2"
			p.Bars=append(p.Bars,next);p.Cursor=token(v.Reference,2)
			if _,ok:=state.Display(p,now);ok{t.Fatal("provisional overwrote history")}
			var fork ProvisionalState
			if e=fork.Adopt(prior,v.Reference,time.UnixMilli(prior.AsOf));e!=nil{t.Fatal(e)}
			bad:=v;bad.Candles=append([]ProvisionalCandle{},v.Candles...);bad.Candles[0].LocalRevision="1"
			if e=fork.Adopt(bad,v.Reference,now);e==nil||!fork.blocked{t.Fatal("revision conflict")}
		}
		prior=v
	}
	if !state.blocked{t.Fatal("revocation ignored")}
}
func TestProvisionalRejectsForeignAndUncertifiedShape(t *testing.T){
	d:=fixture();d.Basis="date-v1"
	start:=int64(1800000000000)
	no:=false
	v:=ProvisionalEnvelope{Contract:ProvisionalContract,StreamID:strings.Repeat("a",32),Epoch:"1",Reference:d,Dataset:d,Status:"active",AsOf:start+1000,Boundary:start,RetainedFrom:start,CoverageCertified:&no,ProviderVerified:&no,Candles:[]ProvisionalCandle{{OpenAt:start,Open:"100",High:"105",Low:"99",Close:"103",Volume:"10",KnownAt:start+1000,ReceivedAt:start+999,LocalRevision:"1"}}}
	v.Dataset.Basis="trade-minute-v1:fixture"
	now:=time.UnixMilli(v.AsOf)
	for _,change:=range []func(*ProvisionalEnvelope){
		func(x *ProvisionalEnvelope){x.ProviderVerified=nil},
		func(x *ProvisionalEnvelope){x.Reference.Scope="foreign"},
		func(x *ProvisionalEnvelope){x.Candles=nil},
		func(x *ProvisionalEnvelope){x.Status="waiting"},
		func(x *ProvisionalEnvelope){x.Candles[0].Volume="0"},
	}{
		x:=v;x.Candles=append([]ProvisionalCandle{},v.Candles...);change(&x)
		var s ProvisionalState
		if e:=s.Adopt(x,d,now);e==nil||!s.blocked{t.Fatal("malformed response accepted")}
	}
	var s ProvisionalState
	if e:=s.Adopt(v,d,now);e!=nil{t.Fatal(e)}
	v.StreamID=strings.Repeat("b",32)
	if e:=s.Adopt(v,d,now);e==nil||!s.blocked{t.Fatal("silent stream replacement")}
}
