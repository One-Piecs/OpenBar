package v3feed

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"strconv"
	"testing"
	"time"

	"github.com/coder/websocket"
)

type fakeRevision struct {
	page eventPage
	receiveErr error
	onAck func(string) error
	closed bool
}
func (f *fakeRevision) receive(context.Context)(eventPage,error){return f.page,f.receiveErr}
func (f *fakeRevision) ack(_ context.Context,c string)error{return f.onAck(c)}
func (f *fakeRevision) close(){f.closed=true}

func wsFixture(t *testing.T)(*Store,*Client,State){
	t.Helper()
	d,want:=fixture(),Interval{0,120000}
	s,e:=OpenStore(t.TempDir(),d,want,5)
	if e!=nil{t.Fatal(e)}
	p:=State{Epoch:strings.Repeat("a",32),Generation:1,Checkpoint:Checkpoint{d,want,token(d,1),[]Observation{observation(60000,"1","1")}}}
	if e=s.save(context.Background(),p);e!=nil{t.Fatal(e)}
	return s,&Client{maxBars:5},p
}

func TestWSAckLossResumesCommittedCursor(t *testing.T){
	ctx:=context.Background()
	s,c,p:=wsFixture(t)
	d:=p.Checkpoint.Dataset
	calls:=0
	var peers []*fakeRevision
	dial:=func(_ context.Context,prior Checkpoint)(revisionConnection,error){
		calls++
		f:=&fakeRevision{}
		peers=append(peers,f)
		switch calls{
		case 1:
			if prior.Cursor!=token(d,1){t.Fatal(prior.Cursor)}
			f.page=eventPage{Dataset:d,Cursor:token(d,2),Events:[]event{{"2","bar.revised",observation(60000,"2","2")}}}
			f.onAck=func(cursor string)error{
				// Same-owner read under the already held mutex.
				v,ok,e:=s.load(ctx)
				if e!=nil||!ok||v.Checkpoint.Cursor!=cursor||v.Generation!=2{t.Fatal(v,e)}
				return errReconnect
			}
		case 2:
			if prior.Cursor!=token(d,2){t.Fatal("lost durable cursor",prior.Cursor)}
			f.page=eventPage{Dataset:d,Cursor:prior.Cursor,Events:[]event{}}
			f.onAck=func(cursor string)error{if cursor!=token(d,2){t.Fatal(cursor)};return nil}
		default:
			t.Fatal("too many sessions")
		}
		return f,nil
	}
	v,stats,e:=s.consumeWS(ctx,c,2,1,time.Millisecond,dial)
	if e!=nil||!v.Invalidated||v.State.Generation!=2||stats!=(WSStats{2,1,1}){t.Fatal(v,stats,e)}
	for _,f:=range peers{if !f.closed{t.Fatal("socket leaked")}}
}

func TestWSNoAckOnSaveFailure(t *testing.T){
	ctx:=context.Background()
	s,c,p:=wsFixture(t)
	d:=p.Checkpoint.Dataset
	calls,acks:=0,0
	dial:=func(_ context.Context,_ Checkpoint)(revisionConnection,error){
		calls++
		if e:=os.Rename(s.path,s.path+".backup");e!=nil{t.Fatal(e)}
		if e:=os.Mkdir(s.path,0700);e!=nil{t.Fatal(e)}
		return &fakeRevision{page:eventPage{Dataset:d,Cursor:token(d,2),Events:[]event{{"2","bar.revised",observation(60000,"2","2")}}},onAck:func(string)error{acks++;return nil}},nil
	}
	v,stats,e:=s.consumeWS(ctx,c,3,1,time.Millisecond,dial)
	if !errors.Is(e,ErrCheckpoint)||v.State.Generation!=0||calls!=1||acks!=0||stats.CommittedPages!=0{t.Fatal(v,stats,e,calls,acks)}
	if e=os.Remove(s.path);e!=nil{t.Fatal(e)}
	if e=os.Rename(s.path+".backup",s.path);e!=nil{t.Fatal(e)}
	got,ok,e:=s.Load(ctx)
	if e!=nil||!ok||got.Checkpoint.Cursor!=p.Checkpoint.Cursor{t.Fatal(got,e)}
}

func TestWSResyncAndPageLimit(t *testing.T){
	ctx:=context.Background()
	s,c,p:=wsFixture(t)
	d:=p.Checkpoint.Dataset
	events:=make([]event,wsPageLimit)
	for i:=range events{
		// out-of-range observations, with nonconsecutive event IDs
		n:=int64(i+2)*2
		events[i]=event{strconv.FormatInt(n,10),"bar.observed",observation(180000+int64(i),"1",strconv.FormatInt(n,10))}
	}
	page:=eventPage{Dataset:d,Cursor:token(d,int64(wsPageLimit+1)*2),Events:events,More:true}
	ack:=0
	dial:=func(context.Context,Checkpoint)(revisionConnection,error){
		return &fakeRevision{page:page,onAck:func(string)error{ack++;return nil}},nil
	}
	v,stats,e:=s.consumeWS(ctx,c,1,1,time.Millisecond,dial)
	if e!=nil||!v.More||v.Invalidated||v.State.Generation!=1||ack!=1||stats.CommittedPages!=1{t.Fatal(v,stats,e)}
	_,_,e=s.consumeWS(ctx,c,1,1,time.Millisecond,func(context.Context,Checkpoint)(revisionConnection,error){return nil,ErrResync})
	if !errors.Is(e,ErrResync){t.Fatal(e)}
	got,ok,e:=s.Load(ctx)
	if e!=nil||!ok||!got.NeedsResync||got.Generation!=2{t.Fatal(got,e)}
}

func TestWSRealProtocol(t *testing.T){
	s,_,p:=wsFixture(t)
	d:=p.Checkpoint.Dataset
	serverDone:=make(chan error,1)
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		if r.URL.Path!="/v3/revision-ws"||r.URL.Query().Get("limit")!=""||r.URL.Query().Get("cursor")!=p.Checkpoint.Cursor||
			r.Header.Get("Authorization")!="Bearer synthetic-token-123"||r.Header.Get("Origin")!=""{t.Error("wrong handshake")}
		conn,e:=websocket.Accept(w,r,&websocket.AcceptOptions{Subprotocols:[]string{revisionProtocol}})
		if e!=nil{serverDone<-e;return}
		defer conn.CloseNow()
		ctx,cancel:=context.WithTimeout(r.Context(),5*time.Second)
		defer cancel()
		page:=eventPage{Dataset:d,Cursor:token(d,2),Events:[]event{{"2","bar.revised",observation(60000,"2","2")}}}
		raw,e:=json.Marshal(revisionMessage{Type:"revisions",Page:&page})
		if e==nil{e=conn.Write(ctx,websocket.MessageText,raw)}
		if e!=nil{serverDone<-e;return}
		kind,raw,e:=conn.Read(ctx)
		if e!=nil{serverDone<-e;return}
		if kind!=websocket.MessageText||string(raw)!=page.Cursor{serverDone<-ErrInvalid;return}
		// Inspect disk rather than acquiring Store mutex from the server.
		raw,e=os.ReadFile(filepath.Join(filepath.Dir(s.path),checkpointName))
		var rec checkpointRecord
		var saved State
		if e!=nil||!decodeExact(raw,&rec)||!decodeExact(rec.Payload,&saved)||saved.Checkpoint.Cursor!=page.Cursor||saved.Generation!=2{serverDone<-ErrCheckpoint;return}
		serverDone<-nil
	}))
	defer srv.Close()
	c,e:=New(srv.URL,"synthetic-token-123",5)
	if e!=nil{t.Fatal(e)}
	defer c.Close()
	ctx,cancel:=context.WithTimeout(context.Background(),10*time.Second)
	defer cancel()
	v,stats,e:=s.ConsumeWS(ctx,c,1,1)
	if e!=nil||!v.Invalidated||stats.AcknowledgedPages!=1{t.Fatal(v,stats,e)}
	select{case e=<-serverDone:if e!=nil{t.Fatal(e)};case <-ctx.Done():t.Fatal(ctx.Err())}
}
