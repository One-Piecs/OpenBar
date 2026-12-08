package v3feed

import (
	"context"
	"encoding/json"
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
		switch calls.Add(1){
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
}
