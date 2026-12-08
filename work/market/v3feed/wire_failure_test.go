package v3feed

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestWireStrictJSON(t *testing.T){
	for _,s:=range []string{
		`{"type":"a","type":"b"}`,
		`{"type":"a","TYPE":"b"}`,
		`{"type":"a","t\u0079pe":"b"}`,
		`{"page":{"cursor":"a","CURSOR":"b"}}`,
		`{"k":1,"\u212a":2}`,
		`{}{}`,
		`{"type":"a"} trailing`,
		strings.Repeat("[",34)+"0"+strings.Repeat("]",34),
		string([]byte{'{','"','x','"',':','"',255,'"','}'}),
	}{
		var out any
		if decodeWire([]byte(s),&out){t.Fatal("accepted ambiguous JSON",s)}
	}
	var out revisionMessage
	if !decodeWire([]byte(`{"type":"error","error":"resync_required"}`),&out)||out.Error!="resync_required"{t.Fatal(out)}
}

func TestHTTPMalformedResponseLeavesCheckpoint(t *testing.T){
	ctx:=context.Background()
	for _,name:=range []string{"duplicate","unknown","trailing","oversized","header","status"}{
		t.Run(name,func(t *testing.T){
			s,_,prior:=wsFixture(t)
			d:=prior.Checkpoint.Dataset
			valid,_:=json.Marshal(eventPage{Dataset:d,Cursor:token(d,2),Events:[]event{{"2","bar.revised",observation(60000,"2","2")}}})
			srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
				switch name{
				case "duplicate":_,_=w.Write([]byte(strings.TrimSuffix(string(valid),"}")+`,"CURSOR":"bad"}`))
				case "unknown":_,_=w.Write([]byte(strings.TrimSuffix(string(valid),"}")+`,"unknown":true}`))
				case "trailing":_,_=w.Write(append(valid,[]byte("{}")...))
				case "oversized":_,_=w.Write([]byte(strings.Repeat(" ",maxBody+1)))
				case "header":w.Header().Set("X-Large",strings.Repeat("x",70<<10));_,_=w.Write(valid)
				case "status":w.WriteHeader(503)
				}
			}))
			defer srv.Close()
			c,e:=New(srv.URL,"synthetic-token-123",5)
			if e!=nil{t.Fatal(e)}
			defer c.Close()
			s.ready=true
			v,e:=s.Step(ctx,c,false)
			if e==nil||v.State.Generation!=0||s.ready{t.Fatal(v,e)}
			got,ok,e:=s.Load(ctx)
			if e!=nil||!ok||!reflect.DeepEqual(prior,got){t.Fatal(got,e)}
		})
	}
}

func TestWSMalformedProtocolNoCommit(t *testing.T){
	for _,name:=range []string{"wrong_subprotocol","binary","duplicate","unknown_type","invalid_ack","overlimit_page"}{
		t.Run(name,func(t *testing.T){
			j,_,prior:=journalWSFixture(t)
			d:=prior.Checkpoint.Dataset
			before,pin,e:=j.Export(context.Background())
			if e!=nil{t.Fatal(e)}
			acks:=make(chan bool,1)
			srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
				protocol:=revisionProtocol
				if name=="wrong_subprotocol"{protocol="unsupported"}
				conn,e:=websocket.Accept(w,r,&websocket.AcceptOptions{Subprotocols:[]string{protocol}})
				if e!=nil{acks<-false;return}
				defer conn.CloseNow()
				ctx,cancel:=context.WithTimeout(r.Context(),3*time.Second)
				defer cancel()
				p:=eventPage{Dataset:d,Cursor:prior.Checkpoint.Cursor,Events:[]event{}}
				raw,_:=json.Marshal(revisionMessage{Type:"revisions",Page:&p})
				kind:=websocket.MessageText
				switch name{
				case "binary":kind=websocket.MessageBinary
				case "duplicate":raw=[]byte(strings.TrimSuffix(string(raw),"}")+`,"TYPE":"error"}`)
				case "unknown_type":raw=[]byte(`{"type":"other"}`)
				case "invalid_ack":raw=[]byte(`{"type":"error","error":"invalid_ack"}`)
				case "overlimit_page":
					for i:=0;i<wsPageLimit+1;i++{p.Events=append(p.Events,event{"8","bar.observed",observation(180000,"1","8")})}
					raw,_=json.Marshal(revisionMessage{Type:"revisions",Page:&p})
				}
				if e=conn.Write(ctx,kind,raw);e!=nil{acks<-false;return}
				_,_,e=conn.Read(ctx)
				acks<-e==nil
			}))
			defer srv.Close()
			c,e:=New(srv.URL,"synthetic-token-123",10)
			if e!=nil{t.Fatal(e)}
			defer c.Close()
			ctx,cancel:=context.WithTimeout(context.Background(),6*time.Second)
			defer cancel()
			v,stats,e:=j.CaptureWS(ctx,c,1,1)
			if !errors.Is(e,ErrInvalid)||v.Sequence!=0||stats.CommittedRecords!=0||stats.AcknowledgedPages!=0{t.Fatal(v,stats,e)}
			select{case ack:=<-acks:if ack{t.Fatal("invalid message ACKed")};case <-ctx.Done():t.Fatal(ctx.Err())}
			after,hash,e:=j.Export(ctx)
			if e!=nil||hash!=pin||string(after)!=string(before){t.Fatal("invalid message changed journal",e)}
		})
	}
}
