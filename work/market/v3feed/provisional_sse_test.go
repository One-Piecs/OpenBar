package v3feed

import(
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)
func TestPinnedHubProvisionalSSEContract(t *testing.T){
	path:=os.Getenv("HUB_SYNTHETIC_PROVISIONAL_SSE_OUT")
	if path==""{t.Skip("cross-repository fixture not supplied")}
	raw,e:=os.ReadFile(path);if e!=nil{t.Fatal(e)}
	var s ProvisionalState
	var ref Dataset
	active,revoked:=false,false
	e=parseProvisionalSSE(context.Background(),strings.NewReader(string(raw)),func(v ProvisionalEnvelope)error{
		if ref.Symbol==""{ref=v.Reference}
		if e:=s.Adopt(v,ref,time.UnixMilli(v.AsOf));e!=nil{return e}
		if v.Status=="active"&&len(v.Candles)>0{active=true;if v.Candles[0].Volume!="3"{t.Fatal(v)}}
		if v.Status=="revoked"{revoked=true}
		return nil
	})
	if !errors.Is(e,ErrProvisionalStreamEnded)||!active||!revoked||!s.blocked{t.Fatal(e,active,revoked)}
}
func TestProvisionalSSEGrammarAndExitRevocation(t *testing.T){
	d:=fixture();d.Basis="date-v1"
	now:=time.Now().UnixMilli()
	start:=now/60000*60000
	no:=false
	v:=ProvisionalEnvelope{Contract:ProvisionalContract,StreamID:strings.Repeat("a",32),Epoch:"1",Reference:d,Dataset:d,Status:"active",AsOf:now,Boundary:start,RetainedFrom:start,CoverageCertified:&no,ProviderVerified:&no,Candles:[]ProvisionalCandle{{OpenAt:start,Open:"100",High:"105",Low:"99",Close:"103",Volume:"10",KnownAt:now,ReceivedAt:now,LocalRevision:"1"}}}
	v.Dataset.Basis="trade-minute-v1:fixture"
	raw,e:=json.Marshal(v);if e!=nil{t.Fatal(e)}
	frame:=fmt.Sprintf("id: 1\nevent: provisional\ndata: %s\n\n",raw)
	for _,bad:=range []string{strings.Replace(frame,"id: 1","id: 2",1),strings.TrimSuffix(frame,"\n"),strings.Replace(frame,"event: provisional","event: quote",1),frame+frame}{
		if e=parseProvisionalSSE(context.Background(),strings.NewReader(bad),func(ProvisionalEnvelope)error{return nil});!errors.Is(e,ErrInvalid){t.Fatal(e)}
	}
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		if r.URL.Path!="/v3/provisional-minute/events"||r.URL.Query().Get("symbol")!=d.Symbol||r.Header.Get("Authorization")!="Bearer synthetic-contract-token"{t.Error(r.URL)}
		w.Header().Set("Content-Type","text/event-stream")
		_,_=fmt.Fprint(w,frame)
	}));defer srv.Close()
	c,e:=New(srv.URL,"synthetic-contract-token",1);if e!=nil{t.Fatal(e)};defer c.Close()
	var states []ProvisionalState
	e=c.WatchProvisionalSSE(context.Background(),d,func(s ProvisionalState){states=append(states,s)})
	if !errors.Is(e,ErrProvisionalStreamEnded)||len(states)!=2||!states[0].admitted||states[1].admitted{t.Fatal(e,len(states))}
}
