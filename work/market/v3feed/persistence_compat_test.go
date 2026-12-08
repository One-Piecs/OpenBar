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
	"sync/atomic"
	"testing"
	"time"
)

// These are the existing v1 envelopes, independently assembled from
// the published persistence structures rather than the new writer.
func TestV3PersistenceVersionCompatibility(t *testing.T) {
	ctx := context.Background()
	p, factor := factorFixture()
	d, interval := p.Checkpoint.Dataset, p.Checkpoint.Interval
	cpPayload, err := json.Marshal(p)
	if err != nil { t.Fatal(err) }
	cp := func(version int) []byte {
		raw, e := json.Marshal(struct {
			Version int `json:"version"`
			SHA256 string `json:"sha256"`
			Payload []byte `json:"payload"`
		}{version,digest(cpPayload),cpPayload})
		if e != nil { t.Fatal(e) }
		return raw
	}
	rawFactor, pin := factorBytes(t,factor)
	journalPayload, err := json.Marshal(journalData{
		Epoch:p.Epoch, Dataset:d, Interval:interval, MaxBars:10,
		Records:[]journalRecord{
			{Kind:"snapshot",ObservedAt:300001,Snapshot:&p.Checkpoint},
			{Kind:"factor_selected",ObservedAt:300001,Factor:rawFactor,Pin:pin},
		},
	})
	if err != nil { t.Fatal(err) }
	journal := func(version int) []byte {
		raw,e := json.Marshal(struct {
			Version int `json:"version"`
			SHA256 string `json:"sha256"`
			Payload json.RawMessage `json:"payload"`
		}{version,digest(journalPayload),journalPayload})
		if e != nil { t.Fatal(e) }
		return raw
	}
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request) {
		calls.Add(1)
		w.WriteHeader(500)
	}))
	defer srv.Close()
	c,err := New(srv.URL,"synthetic-token-123",10)
	if err != nil { t.Fatal(err) }
	defer c.Close()

	for _,version := range []int{1,0,2,99} {
		t.Run("checkpoint/"+itoaVersion(version),func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir,checkpointName)
			before := cp(version)
			if e := os.WriteFile(path,before,0600); e != nil { t.Fatal(e) }
			s,e := OpenStore(dir,d,interval,10)
			if e != nil { t.Fatal(e) }
			got,ok,e := s.Load(ctx)
			if version==1 {
				if e!=nil||!ok||!reflect.DeepEqual(got,p) { t.Fatal(got,e) }
			} else {
				if !errors.Is(e,ErrCheckpoint)||ok { t.Fatal("unknown version loaded",got,e) }
				if _,e=s.Step(ctx,c,true); !errors.Is(e,ErrCheckpoint) { t.Fatal("replacement bypassed version",e) }
			}
			after,e := os.ReadFile(path)
			if e!=nil||string(before)!=string(after)||calls.Load()!=0 { t.Fatal("persistence modified or network called",e) }
		})
		t.Run("journal/"+itoaVersion(version),func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir,journalName)
			before := journal(version)
			if e:=os.WriteFile(path,before,0600);e!=nil{t.Fatal(e)}
			spec,f,raw,hash,e:=ReadJournalSnapshot(ctx,dir)
			if version==1 {
				if e!=nil||spec.Dataset!=d||f.Sequence!=2||f.Projection==nil||hash!=digest(before)||string(raw)!=string(before){t.Fatal(f,e)}
				if _,e=os.Stat(filepath.Join(dir,ownerLockName));!errors.Is(e,os.ErrNotExist){t.Fatal("read-only inspection created a lock",e)}
			}else{
				if !errors.Is(e,ErrJournal)||raw!=nil||hash!=""{t.Fatal("unknown journal version loaded",e)}
				if _,e=ReplayJournal(ctx,before,digest(before),1);!errors.Is(e,ErrJournal){t.Fatal(e)}
				j,e:=OpenJournal(dir,d,interval,10)
				if e!=nil{t.Fatal(e)}
				if _,e=j.CaptureHTTP(ctx,c,true);!errors.Is(e,ErrJournal){t.Fatal("replacement bypassed version",e)}
				if _,_,e=ResumeJournal(ctx,dir);!errors.Is(e,ErrJournal){t.Fatal(e)}
			}
			after,e:=os.ReadFile(path)
			if e!=nil||string(before)!=string(after)||calls.Load()!=0{t.Fatal("persistence modified or network called",e)}
		})
	}
}

func itoaVersion(n int) string {
	switch n {case 0:return "zero";case 1:return "v1";case 2:return "v2";default:return "future"}
}

// A factor record pinned for a different scope cannot become a migration
// shortcut even when all other fields and the digest are valid.
func TestV3MigrationDoesNotWidenIdentity(t *testing.T){
	p,f:=factorFixture()
	raw,pin:=factorBytes(t,f)
	d:=p.Checkpoint.Dataset
	d.Scope="different"
	if e:=ValidateForwardRecord(raw,pin,d,p.Checkpoint.Interval,time.UnixMilli(300001));!errors.Is(e,ErrFactors){t.Fatal(e)}
}
