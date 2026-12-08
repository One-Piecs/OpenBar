package v3feed

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func TestStoreResumeGenerationAndResync(t *testing.T) {
	ctx := context.Background()
	d, want := fixture(), Interval{0, 120000}
	const id int64 = 9007199254740993
	first := observation(60000, "1", strconv.FormatInt(id, 10))
	revised := observation(60000, "2", strconv.FormatInt(id+1, 10))
	revised.Bar.Close = "10.500000000000000001"
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch calls.Add(1) {
		case 1:
			if r.URL.Path != "/v3/snapshot" {
				t.Error("expected initial snapshot")
			}
			ec := token(d, id)
			_ = json.NewEncoder(w).Encode(snapshotPage{Dataset: d, Cursor: "s1"+ec[2:]+"."+strconv.FormatInt(id,10), EventCursor: ec, Bars: []Observation{first}})
		case 2:
			if q.Get("cursor") != token(d,id) {
				t.Error("resume cursor lost")
			}
			_ = json.NewEncoder(w).Encode(eventPage{Dataset:d, Cursor:token(d,id+1), Events:[]event{{strconv.FormatInt(id+1,10),"bar.revised",revised}}})
		case 3:
			if q.Get("cursor") != token(d,id+1) {
				t.Error("wrong revised cursor")
			}
			out := observation(180000,"1",strconv.FormatInt(id+2,10))
			_ = json.NewEncoder(w).Encode(eventPage{Dataset:d,Cursor:token(d,id+2),Events:[]event{{strconv.FormatInt(id+2,10),"bar.observed",out}}})
		case 4:
			_ = json.NewEncoder(w).Encode(eventPage{Dataset:d,Cursor:token(d,id+2),Events:[]event{}})
		case 5:
			w.WriteHeader(409)
		case 6:
			if r.URL.Path != "/v3/snapshot" || q.Get("cursor") != "" {
				t.Error("expected explicit fresh snapshot")
			}
			ec := strings.Replace(token(d,id+3), strings.Repeat("a",32), strings.Repeat("b",32),1)
			_ = json.NewEncoder(w).Encode(snapshotPage{Dataset:d,Cursor:"s1"+ec[2:]+"."+strconv.FormatInt(id+1,10),EventCursor:ec,Bars:[]Observation{revised}})
		default:
			t.Error("unexpected request")
			w.WriteHeader(500)
		}
	}))
	defer srv.Close()
	c, err := New(srv.URL,"synthetic-token-123",5)
	if err != nil { t.Fatal(err) }
	defer c.Close()
	dir := t.TempDir()
	open := func() *Store {
		s,e := OpenStore(dir,d,want,5)
		if e != nil { t.Fatal(e) }
		return s
	}
	s := open()
	if _,ok,e:=s.Load(ctx);e!=nil || ok {t.Fatal(ok,e)}
	a,e:=s.Step(ctx,c,false)
	if e!=nil || !a.Invalidated || a.State.Generation!=1 {t.Fatal(a,e)}
	if a.State.Checkpoint.Bars[0].Bar.Volume!=9007199254740993 {t.Fatal("volume rounded")}
	key,ok:=a.State.AnalysisIdentity()
	if !ok {t.Fatal("missing generation")}
	a.State.Checkpoint.Bars[0].Bar.Close="999"
	s=open()
	saved,ok,e:=s.Load(ctx)
	if e!=nil || !ok || saved.Checkpoint.Bars[0].Bar.Close!="10" {t.Fatal(saved,e)}
	b,e:=s.Step(ctx,c,false)
	if e!=nil || !b.Invalidated || b.State.Generation!=2 || b.State.Epoch!=key.Epoch ||
		b.State.Checkpoint.Bars[0].Bar.Close!=revised.Bar.Close {t.Fatal(b,e)}
	v,e:=s.Step(ctx,c,false)
	if e!=nil || v.Invalidated || v.State.Generation!=2 || v.State.Checkpoint.Cursor!=token(d,id+2) {t.Fatal(v,e)}
	raw,e:=os.ReadFile(filepath.Join(dir,checkpointName))
	if e!=nil {t.Fatal(e)}
	v,e=s.Step(ctx,c,false)
	if e!=nil || v.Invalidated || v.State.Generation!=2 {t.Fatal(v,e)}
	after,e:=os.ReadFile(filepath.Join(dir,checkpointName))
	if e!=nil || string(raw)!=string(after) {t.Fatal("empty page changed record",e)}
	if _,e=s.Step(ctx,c,false);!errors.Is(e,ErrResync) {t.Fatal(e)}
	s=open()
	saved,ok,e=s.Load(ctx)
	if e!=nil || !ok || !saved.NeedsResync || saved.Generation!=3 || saved.Checkpoint.Cursor!=token(d,id+2) {t.Fatal(saved,e)}
	if _,ok=saved.AnalysisIdentity();ok {t.Fatal("stale analysis allowed")}
	if _,e=s.Step(ctx,c,false);!errors.Is(e,ErrResync) || calls.Load()!=5 {t.Fatal(e,calls.Load())}
	fresh,e:=s.Step(ctx,c,true)
	if e!=nil || fresh.State.NeedsResync || fresh.State.Generation!=4 || !fresh.Invalidated || fresh.State.Epoch!=key.Epoch {t.Fatal(fresh,e)}
	if fresh.State.Checkpoint.Cursor==saved.Checkpoint.Cursor {t.Fatal("old database cursor retained")}
}

func TestStoreCorruptionIdentityAndCancellation(t *testing.T) {
	ctx:=context.Background()
	d,want:=fixture(),Interval{0,120000}
	dir:=t.TempDir()
	s,e:=OpenStore(dir,d,want,2)
	if e!=nil {t.Fatal(e)}
	state:=State{Epoch:strings.Repeat("c",32),Generation:1,Checkpoint:Checkpoint{d,want,token(d,5),[]Observation{observation(60000,"1","5")}}}
	if e=s.save(ctx,state);e!=nil {t.Fatal(e)}
	got,ok,e:=s.Load(ctx)
	if e!=nil || !ok || !reflect.DeepEqual(state,got) {t.Fatal(got,e)}
	other:=d
	other.Basis="different"
	wrong,e:=OpenStore(dir,other,want,2)
	if e!=nil {t.Fatal(e)}
	if _,_,e=wrong.Load(ctx);!errors.Is(e,ErrCheckpoint) {t.Fatal(e)}
	canceled,cancel:=context.WithCancel(ctx)
	cancel()
	next:=state
	next.Generation++
	if e=s.save(canceled,next);!errors.Is(e,context.Canceled) {t.Fatal(e)}
	got,ok,e=s.Load(ctx)
	if e!=nil || !ok || !reflect.DeepEqual(state,got) {t.Fatal(got,e)}
	path:=filepath.Join(dir,checkpointName)
	if e=os.WriteFile(path,[]byte("{"),0600);e!=nil {t.Fatal(e)}
	if _,ok,e=s.Load(ctx);!errors.Is(e,ErrCheckpoint)||ok {t.Fatal(ok,e)}
	// Explicit replacement is not permission to overwrite corrupt evidence.
	var requests atomic.Int32
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){requests.Add(1);w.WriteHeader(500)}))
	defer srv.Close()
	c,e:=New(srv.URL,"synthetic-token-123",2)
	if e!=nil {t.Fatal(e)}
	defer c.Close()
	if _,e=s.Step(ctx,c,true);!errors.Is(e,ErrCheckpoint)||requests.Load()!=0 {t.Fatal(e,requests.Load())}
}

func TestStoreSerializesConsumers(t *testing.T) {
	ctx:=context.Background()
	d,want:=fixture(),Interval{0,120000}
	s,e:=OpenStore(t.TempDir(),d,want,5)
	if e!=nil {t.Fatal(e)}
	state:=State{Epoch:strings.Repeat("d",32),Generation:1,Checkpoint:Checkpoint{d,want,token(d,1),[]Observation{observation(60000,"1","1")}}}
	if e=s.save(ctx,state);e!=nil {t.Fatal(e)}
	var calls atomic.Int64
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		id:=calls.Add(1)+1
		if r.URL.Query().Get("cursor")!=token(d,id-1){t.Error("concurrent stale cursor")}
		n:=strconv.FormatInt(id,10)
		_ = json.NewEncoder(w).Encode(eventPage{Dataset:d,Cursor:token(d,id),Events:[]event{{n,"bar.revised",observation(60000,n,n)}}})
	}))
	defer srv.Close()
	c,e:=New(srv.URL,"synthetic-token-123",5)
	if e!=nil {t.Fatal(e)}
	defer c.Close()
	var wg sync.WaitGroup
	for i:=0;i<8;i++ {
		wg.Add(1)
		go func(){defer wg.Done();if _,err:=s.Step(ctx,c,false);err!=nil{t.Error(err)}}()
	}
	wg.Wait()
	got,ok,e:=s.Load(ctx)
	if e!=nil || !ok || got.Generation!=9 || got.Checkpoint.Cursor!=token(d,9) || got.Checkpoint.Bars[0].Revision!="9" {t.Fatal(got,e)}
}
