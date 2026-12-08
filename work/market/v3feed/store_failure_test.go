package v3feed

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
)

func TestPublishGuardAndFailedCommit(t *testing.T) {
	ctx := context.Background()
	d, want := fixture(), Interval{0, 120000}
	dir := t.TempDir()
	s, err := OpenStore(dir, d, want, 5)
	if err != nil { t.Fatal(err) }
	p := State{Epoch: strings.Repeat("a",32), Generation:1, Checkpoint:Checkpoint{d,want,token(d,1),[]Observation{observation(60000,"1","1")}}}
	if err = s.save(ctx,p); err != nil { t.Fatal(err) }
	id, _ := p.AnalysisIdentity()
	published := 0
	publish := func() error { published++; return nil }
	if err = s.PublishIfCurrent(ctx,id,publish); !errors.Is(err,ErrStaleAnalysis) || published != 0 { t.Fatal(err,published) }
	path := filepath.Join(dir,checkpointName)
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request) {
		switch requests.Add(1) {
		case 1:
			_ = json.NewEncoder(w).Encode(eventPage{Dataset:d,Cursor:token(d,1),Events:[]event{}})
		case 2:
			// The old slot is temporarily replaced with a directory after the
			// consumer loads it, forcing save to fail on any supported OS.
			if e:=os.Rename(path,path+".backup");e!=nil {t.Error(e);w.WriteHeader(500);return}
			if e:=os.Mkdir(path,0700);e!=nil {t.Error(e);w.WriteHeader(500);return}
			_ = json.NewEncoder(w).Encode(eventPage{Dataset:d,Cursor:token(d,2),Events:[]event{{"2","bar.revised",observation(60000,"2","2")}}})
		case 3:
			if r.URL.Query().Get("cursor")!=token(d,1) {t.Error("failed cursor was adopted")}
			_ = json.NewEncoder(w).Encode(eventPage{Dataset:d,Cursor:token(d,2),Events:[]event{{"2","bar.revised",observation(60000,"2","2")}}})
		default:
			t.Error("unexpected request")
			w.WriteHeader(500)
		}
	}))
	defer srv.Close()
	c,err:=New(srv.URL,"synthetic-token-123",5)
	if err!=nil {t.Fatal(err)}
	defer c.Close()
	if _,err=s.Step(ctx,c,false);err!=nil {t.Fatal(err)}
	if err=s.PublishIfCurrent(ctx,id,publish);err!=nil || published!=1 {t.Fatal(err,published)}
	result,err:=s.Step(ctx,c,false)
	if !errors.Is(err,ErrCheckpoint) || result.State.Generation!=0 {t.Fatal(result,err)}
	if err=os.Remove(path);err!=nil {t.Fatal(err)}
	if err=os.Rename(path+".backup",path);err!=nil {t.Fatal(err)}
	if err=s.PublishIfCurrent(ctx,id,publish);!errors.Is(err,ErrStaleAnalysis)||published!=1 {t.Fatal(err,published)}
	got,ok,err:=s.Load(ctx)
	if err!=nil||!ok||!reflect.DeepEqual(got,p) {t.Fatal(got,err)}
	fresh,err:=s.Step(ctx,c,false)
	if err!=nil||!fresh.Invalidated||fresh.State.Generation!=2 {t.Fatal(fresh,err)}
	if err=s.PublishIfCurrent(ctx,id,publish);!errors.Is(err,ErrStaleAnalysis)||published!=1 {t.Fatal(err,published)}
	next,ok:=fresh.State.AnalysisIdentity()
	if !ok {t.Fatal("missing identity")}
	if err=s.PublishIfCurrent(ctx,next,publish);err!=nil||published!=2 {t.Fatal(err,published)}
}

func TestGenerationOverflow(t *testing.T) {
	ctx:=context.Background()
	d,want:=fixture(),Interval{0,120000}
	s,err:=OpenStore(t.TempDir(),d,want,5)
	if err!=nil {t.Fatal(err)}
	p:=State{Epoch:strings.Repeat("a",32),Generation:math.MaxUint64,Checkpoint:Checkpoint{d,want,token(d,1),[]Observation{observation(60000,"1","1")}}}
	if err=s.save(ctx,p);err!=nil {t.Fatal(err)}
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		_ = json.NewEncoder(w).Encode(eventPage{Dataset:d,Cursor:token(d,2),Events:[]event{{"2","bar.revised",observation(60000,"2","2")}}})
	}))
	defer srv.Close()
	c,err:=New(srv.URL,"synthetic-token-123",5)
	if err!=nil {t.Fatal(err)}
	defer c.Close()
	if out,e:=s.Step(ctx,c,false);!errors.Is(e,ErrGeneration)||out.State.Generation!=0 {t.Fatal(out,e)}
	got,ok,err:=s.Load(ctx)
	if err!=nil||!ok||!reflect.DeepEqual(got,p) {t.Fatal(got,err)}
}
