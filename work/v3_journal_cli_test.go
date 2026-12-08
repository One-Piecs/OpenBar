package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"candle/market/v3feed"
)

func TestV3JournalCLILifecycle(t *testing.T){
	ctx:=context.Background()
	d,i,rows,r:=nativeV3Fixture(t)
	key,_:=json.Marshal(d)
	cursor:="e1."+strings.Repeat("a",32)+"."+v3TestDigest(key)+".60"
	factor,pin:=v3TestFactors(t,r)
	var calls atomic.Int32
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,q *http.Request){
		calls.Add(1)
		if q.Header.Get("Authorization")!="Bearer synthetic-token-123"{t.Error("auth")}
		switch q.URL.Path{
		case "/v3/snapshot":
			_ = json.NewEncoder(w).Encode(map[string]any{"dataset":d,"cursor":"s1"+cursor[2:]+".60","event_cursor":cursor,"bars":rows})
		case "/v3/factors":
			w.Header().Set("X-Factor-SHA256",pin)
			_,_=w.Write(factor)
		case "/v3/revisions":
			if q.URL.Query().Get("cursor")!=cursor{t.Error(q.URL)}
			w.WriteHeader(409)
		default:t.Error(q.URL);w.WriteHeader(500)
		}
	}))
	defer srv.Close()
	dir:=t.TempDir()
	var out,stderr bytes.Buffer
	run:=func(token string,args ...string)error{
		out.Reset();stderr.Reset()
		return runV3Journal(ctx,append([]string{"-journal-dir",dir,"-hub",srv.URL},args...),token,&out,&stderr)
	}
	init:=[]string{"-symbol","AAPL.US","-scope",d.Scope,"-from-ms","60000","-to-ms","3660000","-max-bars","100"}
	if e:=run("synthetic-token-123",init...);e==nil||calls.Load()!=0{t.Fatal("missing permission",e)}
	if e:=run("synthetic-token-123",append(init,"-allow-persist")...);e!=nil{t.Fatal(e,stderr.String())}
	var a v3JournalStatus
	if e:=json.Unmarshal(out.Bytes(),&a);e!=nil||a.Sequence!=1||a.ProjectionAvailable||a.Interval!=i{t.Fatal(a,e)}
	if e:=run("synthetic-token-123","-allow-persist","-scope","other");e==nil||calls.Load()!=1{t.Fatal("identity mismatch",e)}
	if e:=run("synthetic-token-123","-action","factor","-allow-persist","-hub-factor");e!=nil{t.Fatal(e)}
	var b v3JournalStatus
	if e:=json.Unmarshal(out.Bytes(),&b);e!=nil||b.Sequence!=2||!b.ProjectionAvailable||calls.Load()!=2{t.Fatal(b,e)}
	if e:=run("","-action","inspect");e!=nil{t.Fatal(e)}
	if e:=json.Unmarshal(out.Bytes(),&a);e!=nil||a.JournalSHA256!=b.JournalSHA256||calls.Load()!=2{t.Fatal(a,e)}
	if e:=run("","-action","export");e!=nil{t.Fatal(e)}
	raw:=append([]byte(nil),out.Bytes()...)
	if v3TestDigest(raw)!=b.JournalSHA256||!strings.Contains(stderr.String(),b.JournalSHA256){t.Fatal("export digest")}
	f,e:=v3feed.ReplayJournal(ctx,raw,b.JournalSHA256,1)
	if e!=nil||f.Projection!=nil{t.Fatal(f,e)}
	if e:=run("synthetic-token-123","-allow-persist");!errors.Is(e,v3feed.ErrResync)||out.Len()!=0{t.Fatal(e)}
	if e:=run("","-action","inspect");e!=nil{t.Fatal(e)}
	if e:=json.Unmarshal(out.Bytes(),&a);e!=nil||a.Sequence!=3||!a.NeedsResync||a.ProjectionAvailable||calls.Load()!=3{t.Fatal(a,e)}
	if e:=run("synthetic-token-123","-allow-persist","-replace");e!=nil{t.Fatal(e)}
	if e:=json.Unmarshal(out.Bytes(),&a);e!=nil||a.Sequence!=4||a.NeedsResync||a.ProjectionAvailable{t.Fatal(a,e)}
	if _,e=os.Stat(filepath.Join(dir,"v3-checkpoint-v1.json"));!os.IsNotExist(e){t.Fatal("ordinary checkpoint created",e)}
}
