package v3feed

import (
	"context"
	"encoding/json"
	"reflect"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"
)

// The CI file is produced by the pinned Hub's real SQLite and HTTP handlers.
// No locally manufactured wire response or real provider is involved.
func TestPinnedHubWireContract(t *testing.T){
	path:=os.Getenv("HUB_SYNTHETIC_CONTRACT_OUT")
	if path==""{t.Skip("cross-repository contract job only")}
	raw,e:=os.ReadFile(path)
	if e!=nil{t.Fatal(e)}
	var f struct{
		Factor string `json:"factor"`
		SHA256 string `json:"factor_sha256"`
		Snapshot string `json:"snapshot"`
		Revision string `json:"revision"`
		Basis string `json:"basis"`
	}
	if e=json.Unmarshal(raw,&f);e!=nil{t.Fatal(e)}
	var initial snapshotPage
	if e=json.Unmarshal([]byte(f.Snapshot),&initial);e!=nil{t.Fatal(e)}
	var calls atomic.Int32
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		if r.Header.Get("Authorization")!="Bearer synthetic-contract-token"{t.Error("missing auth")}
		switch (calls.Add(1)-1)%3+1{
		case 1:
			if r.URL.Path!="/v3/factors"||r.URL.Query().Get("symbol")!="AAPL.US"{t.Error(r.URL)}
			w.Header().Set("X-Factor-SHA256",f.SHA256)
			_,_=w.Write([]byte(f.Factor))
		case 2:
			if r.URL.Path!="/v3/snapshot"||r.URL.Query().Get("from")!="60000"||r.URL.Query().Get("to")!="3660000"{t.Error(r.URL)}
			_,_=w.Write([]byte(f.Snapshot))
		case 3:
			if r.URL.Path!="/v3/revisions"||r.URL.Query().Get("cursor")!=initial.EventCursor{t.Error(r.URL)}
			_,_=w.Write([]byte(f.Revision))
		default:t.Error("extra request");w.WriteHeader(500)
		}
	}))
	defer srv.Close()
	ctx:=context.Background()
	c,e:=New(srv.URL,"synthetic-contract-token",100)
	if e!=nil{t.Fatal(e)}
	defer c.Close()
	factors,pin,e:=c.FetchFactorRecord(ctx,"AAPL.US")
	if e!=nil||pin!=f.SHA256{t.Fatal(e)}
	d,i,e:=ResolveForwardInput(factors,pin,Dataset{Symbol:"AAPL.US",Period:"1m",Session:"regular",Adjustment:"none",Source:"longbridge",Basis:"date-v1"},nil,nil,time.Now())
	if e!=nil||d.Scope!="cross-repo-fixture"{t.Fatal(d,e)}
	dir:=t.TempDir()
	s,e:=OpenStore(dir,d,i,100)
	if e!=nil{t.Fatal(e)}
	if _,e=s.Step(ctx,c,false);e!=nil{t.Fatal(e)}
	a,e:=s.SelectForward(ctx,factors,pin)
	if e!=nil||a.Identity.Basis!=f.Basis||len(a.Bars)!=60||a.Bars[10].Bar.High!="75.5"||a.Bars[20].Bar.High!="101"{t.Fatal(a,e)}
	s,e=OpenStore(dir,d,i,100)
	if e!=nil{t.Fatal(e)}
	if _,e=s.Step(ctx,c,false);e!=nil{t.Fatal(e)}
	b,e:=s.SelectForward(ctx,factors,pin)
	if e!=nil||b.Identity.Analysis.Generation!=a.Identity.Analysis.Generation+1||b.Identity.InputSHA256==a.Identity.InputSHA256||b.Bars[10].Bar.High!="90"||calls.Load()!=3{t.Fatal(b,e)}

	// Independently capture the exact same real Hub wire transcript.
	// Fetching the factor is not local admission; snapshot-only replay
	// must remain unavailable until a separate selection record.
	factor2,pin2,e:=c.FetchFactorRecord(ctx,"AAPL.US")
	if e!=nil||pin2!=pin||string(factor2)!=string(factors){t.Fatal(e)}
	jdir:=t.TempDir()
	owner,e:=AcquireOwner(jdir)
	if e!=nil{t.Fatal(e)}
	defer owner.Release()
	j,e:=OpenJournal(jdir,d,i,100)
	if e!=nil{t.Fatal(e)}
	first,e:=j.CaptureHTTP(ctx,c,false)
	if e!=nil||first.Sequence!=1||first.Projection!=nil{t.Fatal(first,e)}
	admitted,e:=j.SelectFactor(ctx,factor2,pin2)
	if e!=nil||admitted.Sequence!=2||admitted.Projection==nil||admitted.Projection.Identity.InputSHA256!=a.Identity.InputSHA256||admitted.Projection.Bars[10].Bar.High!="75.5"{t.Fatal(admitted,e)}
	// Release/reacquire the production lease and resume a validated journal.
	if e=owner.Release();e!=nil{t.Fatal(e)}
	owner2,e:=AcquireOwner(jdir)
	if e!=nil{t.Fatal(e)}
	defer owner2.Release()
	j,spec,e:=ResumeJournal(ctx,jdir)
	if e!=nil||spec.Dataset!=d||spec.Interval!=i||spec.MaxBars!=100{t.Fatal(spec,e)}
	revised,e:=j.CaptureHTTP(ctx,c,false)
	if e!=nil||revised.Sequence!=3||revised.Projection==nil||revised.State.Generation!=2||revised.Projection.Identity.InputSHA256!=b.Identity.InputSHA256||revised.Projection.Bars[10].Bar.High!="90"||calls.Load()!=6{t.Fatal(revised,e)}
	rawJournal,jpin,e:=j.Export(ctx)
	if e!=nil{t.Fatal(e)}
	original,e:=ReplayJournal(ctx,rawJournal,jpin,1)
	if e!=nil||original.Projection!=nil{t.Fatal(original,e)}
	old,e:=ReplayJournal(ctx,rawJournal,jpin,2)
	if e!=nil||!reflect.DeepEqual(old,admitted){t.Fatal("admitted boundary changed",e)}
	last,e:=ReplayJournal(ctx,rawJournal,jpin,3)
	if e!=nil||!reflect.DeepEqual(last,revised){t.Fatal("revised boundary changed",e)}
	meta,e:=JournalTimeline(ctx,rawJournal,jpin)
	if e!=nil||len(meta)!=3||meta[0].FactorPin!=""||meta[1].FactorPin!=pin||meta[2].Generation!=2{t.Fatal(meta,e)}
	_,snapshot,exact,fp,e:=ReadJournalSnapshot(ctx,jdir)
	if e!=nil||fp!=jpin||string(exact)!=string(rawJournal)||!reflect.DeepEqual(snapshot,last){t.Fatal("read-only export mismatch",e)}
}

