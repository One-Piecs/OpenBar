package v3feed

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"sync"
	"testing"
	"time"
)

type rawRollWireResponse struct{
	Path string `json:"path"`
	Body string `json:"body"`
	HandlerNS int64 `json:"handler_ns"`
	Status int `json:"status"`
}
type rawRollWireFixture struct{
	Dataset Dataset `json:"dataset"`
	Prior,Next Interval
	Seed,Preconsume,Tail,Drain,Full,After,ExpiredTail,ExpiredDrain,Recovery []rawRollWireResponse
}

func TestPinnedHubRawRollWireContract(t *testing.T){
	path:=os.Getenv("HUB_SYNTHETIC_RAW_ROLL_OUT")
	if path==""{t.Skip("cross-repository fixture not supplied")}
	raw,e:=os.ReadFile(path)
	if e!=nil{t.Fatal(e)}
	var v rawRollWireFixture
	if e=json.Unmarshal(raw,&v);e!=nil||!v.Dataset.valid()||len(v.Seed)!=4||len(v.Preconsume)!=1||len(v.Tail)!=1||len(v.Drain)!=1||len(v.Full)!=4||len(v.After)!=1||len(v.ExpiredTail)!=1||len(v.ExpiredDrain)!=1||len(v.Recovery)!=4{t.Fatal("fixture shape",e)}
	// Replay exact Hub-generated response bytes and assert the real
	// consumer makes precisely the recorded authenticated requests.
	queue:=append([]rawRollWireResponse{},v.Seed...)
	for _,group:=range [][]rawRollWireResponse{v.Preconsume,v.Tail,v.Drain,v.Full,v.After,v.ExpiredTail,v.ExpiredDrain,v.Recovery}{queue=append(queue,group...)}
	var mu sync.Mutex
	calls,bodyBytes:=0,0
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		mu.Lock();defer mu.Unlock()
		if calls>=len(queue){t.Error("unexpected request",r.URL);w.WriteHeader(500);return}
		want:=queue[calls]
		calls++
		if r.Method!="GET"||r.Header.Get("Authorization")!="Bearer synthetic-contract-token"||r.URL.RequestURI()!=want.Path{
			t.Errorf("request %d: got %s want %s",calls,r.URL,want.Path);w.WriteHeader(500);return
		}
		bodyBytes+=len(want.Body)
		w.Header().Set("Content-Type","application/json")
		if want.Status!=200&&want.Status!=409{t.Error("invalid recorded status",want.Status);w.WriteHeader(500);return}
		w.WriteHeader(want.Status)
		_,_=w.Write([]byte(want.Body))
	}));defer srv.Close()
	c,e:=New(srv.URL,"synthetic-contract-token",10000)
	if e!=nil{t.Fatal(e)}
	defer c.Close()
	ctx,cancel:=context.WithTimeout(context.Background(),30*time.Second);defer cancel()
	p,e:=c.Load(ctx,v.Dataset,v.Prior)
	if e!=nil||len(p.Bars)!=1024{t.Fatal("seed",e,len(p.Bars))}
	u,e:=c.Poll(ctx,p)
	if e!=nil||u.Invalidate||u.More||u.Checkpoint.Cursor==p.Cursor||!reflect.DeepEqual(u.Checkpoint.Bars,p.Bars){t.Fatal("outside event",e)}
	prior:=u.Checkpoint
	stats:=func()(int,int){mu.Lock();defer mu.Unlock();return calls,bodyBytes}
	startCalls,startBytes:=stats()
	begin:=time.Now()
	delta,e:=c.RollRawMinute(ctx,prior,v.Next)
	deltaNS:=time.Since(begin).Nanoseconds()
	endCalls,endBytes:=stats()
	if e!=nil{t.Fatal("incremental",e)}
	dq,db:=endCalls-startCalls,endBytes-startBytes
	startCalls,startBytes=stats()
	begin=time.Now()
	full,e:=c.Load(ctx,v.Dataset,v.Next)
	fullNS:=time.Since(begin).Nanoseconds()
	endCalls,endBytes=stats()
	if e!=nil{t.Fatal("full",e)}
	fq,fb:=endCalls-startCalls,endBytes-startBytes
	if !reflect.DeepEqual(delta,full)||len(delta.Bars)!=1024||delta.Bars[0].Bar.OpenAt!=v.Next.Start||delta.Bars[len(delta.Bars)-1].Bar.OpenAt!=v.Next.End-60000{t.Fatal("incremental and full checkpoint differ")}
	found:=false
	for _,o:=range delta.Bars{
		if o.Bar.OpenAt==100*60000{
			found=o.Bar.High=="108"&&o.Revision=="2"&&o.Bar.Confirmed!=nil&&*o.Bar.Confirmed
		}
		if o.Bar.Open!="100.123456789012345678"{t.Fatal("decimal changed",o.Bar.Open)}
	}
	if !found{t.Fatal("overlap correction missing")}
	if dq!=2||fq!=4||db>=fb{t.Fatal("unexpected payload cost",dq,db,fq,fb)}
	u,e=c.Poll(ctx,delta)
	if e!=nil||!u.Invalidate||u.More||u.Checkpoint.Cursor==delta.Cursor||u.Checkpoint.Bars[len(delta.Bars)-1].Bar.High!="120"||delta.Bars[len(delta.Bars)-1].Bar.High!="110"{t.Fatal("post-pin revision lost",e)}
	// A real pruned cursor fails closed. Only an explicit full Load can
	// recover after retention; do not compare against a synthesized cursor.
	out,failure:=c.RollRawMinute(ctx,prior,v.Next)
	if !errors.Is(failure,ErrResync)||!RawRollRecoverable(failure)||out.Bars!=nil||prior.Cursor==delta.Cursor{t.Fatal("expired cursor",out,failure)}
	recovery,e:=c.RecoverRawMinute(ctx,prior,v.Next,failure)
	if e!=nil||!reflect.DeepEqual(recovery,u.Checkpoint){t.Fatal("full recovery mismatch",e)}
	if n,_:=stats();n!=len(queue){t.Fatal("unused transcript",n,len(queue))}
	sumNS:=func(groups ...[]rawRollWireResponse)int64{
		var sum int64
		for _,g:=range groups{for _,r:=range g{sum+=r.HandlerNS}}
		return sum
	}
	t.Logf("raw_roll_parity=true rows=%d full_requests=%d full_bytes=%d full_handler_ns=%d full_replay_ns=%d delta_requests=%d delta_bytes=%d delta_handler_ns=%d delta_replay_ns=%d",len(full.Bars),fq,fb,sumNS(v.Full),fullNS,dq,db,sumNS(v.Tail,v.Drain),deltaNS)
}
