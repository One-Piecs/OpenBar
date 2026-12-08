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
	"sync/atomic"
	"testing"
	"time"
)

func TestJournalCausalBoundaries(t *testing.T){
	ctx:=context.Background()
	p,factor:=factorFixture()
	d,i:=p.Checkpoint.Dataset,p.Checkpoint.Interval
	first:=p.Checkpoint.Bars[0]
	revised:=clone(first)
	revised.Revision,revised.CommitID="2","8"
	revised.Bar.High="14"
	revised.ReceivedAt=310000
	var calls atomic.Int32
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,q *http.Request){
		switch calls.Add(1){
		case 1:
			_ = json.NewEncoder(w).Encode(snapshotPage{Dataset:d,Cursor:"s1"+token(d,7)[2:]+".7",EventCursor:token(d,7),Bars:[]Observation{first}})
		case 2:
			if q.URL.Query().Get("cursor")!=token(d,7){t.Error("bad resume")}
			_ = json.NewEncoder(w).Encode(eventPage{Dataset:d,Cursor:token(d,9),Events:[]event{{"8","bar.revised",revised},{"9","bar.observed",observation(180000,"1","9")}}})
		case 3:
			if q.URL.Query().Get("cursor")!=token(d,9){t.Error("bad resume")}
			w.WriteHeader(409)
		case 4:
			_ = json.NewEncoder(w).Encode(snapshotPage{Dataset:d,Cursor:"s1"+token(d,9)[2:]+".9",EventCursor:token(d,9),Bars:[]Observation{revised}})
		default:t.Error("unexpected request");w.WriteHeader(500)
		}
	}))
	defer srv.Close()
	c,e:=New(srv.URL,"synthetic-token-123",10)
	if e!=nil{t.Fatal(e)}
	defer c.Close()
	dir:=t.TempDir()
	at:=int64(300001)
	open:=func()*Journal{
		j,e:=OpenJournal(dir,d,i,10)
		if e!=nil{t.Fatal(e)}
		j.now=func()time.Time{return time.UnixMilli(at)}
		return j
	}
	j:=open()
	a,e:=j.CaptureHTTP(ctx,c,false)
	if e!=nil||a.Sequence!=1||a.Projection!=nil||a.State.Generation!=1{t.Fatal(a,e)}
	raw,pin:=factorBytes(t,factor)
	// Same millisecond, distinct local admission order.
	b,e:=j.SelectFactor(ctx,raw,pin)
	if e!=nil||b.Sequence!=2||b.ObservedAt!=a.ObservedAt||b.Projection==nil||b.Projection.Bars[0].Bar.High!="6"||b.Projection.Bars[0].KnownAt!=at{t.Fatal(b,e)}
	j=open()
	at=320000
	v,e:=j.CaptureHTTP(ctx,c,false)
	if e!=nil||v.Sequence!=3||v.State.Generation!=2||v.Projection==nil||v.Projection.Bars[0].Bar.High!="7"||v.State.Checkpoint.Cursor!=token(d,9){t.Fatal(v,e)}
	// Change only factor identity, not raw generation.
	factor.ID++
	factor.RegisteredAt=320000
	factor.Factors.KnownAt++
	factor.Factors.Bands[0].Factor="0.4"
	_,factor.Basis,e=normalizeFactors(factor.Factors)
	if e!=nil{t.Fatal(e)}
	newRaw,newPin:=factorBytes(t,factor)
	at++
	w,e:=j.SelectFactor(ctx,newRaw,newPin)
	if e!=nil||w.Sequence!=4||w.Projection==nil||w.Projection.Bars[0].Bar.High!="5.6"||w.State.Generation!=v.State.Generation{t.Fatal(w,e)}
	at++
	if _,e=j.CaptureHTTP(ctx,c,false);!errors.Is(e,ErrResync){t.Fatal(e)}
	j=open()
	if _,e=j.CaptureHTTP(ctx,c,false);!errors.Is(e,ErrResync)||calls.Load()!=3{t.Fatal(e,calls.Load())}
	at++
	last,e:=j.CaptureHTTP(ctx,c,true)
	if e!=nil||last.Sequence!=6||last.State.NeedsResync||last.Projection!=nil||last.State.Generation!=4{t.Fatal(last,e)}
	log,hash,e:=j.Export(ctx)
	if e!=nil{t.Fatal(e)}
	for _,tc:=range []struct{seq int;high string;gap bool}{{1,"",false},{2,"6",false},{3,"7",false},{4,"5.6",false},{5,"",true},{6,"",false}}{
		got,e:=ReplayJournal(ctx,log,hash,tc.seq)
		if e!=nil||got.Sequence!=tc.seq||got.State.NeedsResync!=tc.gap{t.Fatal(tc,got,e)}
		if tc.high==""{if got.Projection!=nil{t.Fatal("future factor leaked",tc)}}else if got.Projection==nil||got.Projection.Bars[0].Bar.High!=tc.high{t.Fatal(tc,got)}
	}
	if _,e=ReplayJournal(ctx,log,strings.Repeat("0",64),1);!errors.Is(e,ErrJournal){t.Fatal(e)}
	if _,e=OpenStore(dir,d,i,10);!errors.Is(e,ErrJournal){t.Fatal("mixed store",e)}
}

func TestJournalRejectsFailedCaptureAndClock(t *testing.T){
	ctx:=context.Background()
	p,factor:=factorFixture()
	d,i:=p.Checkpoint.Dataset,p.Checkpoint.Interval
	var calls atomic.Int32
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,q *http.Request){
		if calls.Add(1)==1{
			_ = json.NewEncoder(w).Encode(snapshotPage{Dataset:d,Cursor:"s1"+token(d,7)[2:]+".7",EventCursor:token(d,7),Bars:p.Checkpoint.Bars})
			return
		}
		// Future local receipt is rejected, not silently adopted.
		o:=observation(120000,"1","8")
		o.ReceivedAt=999999
		_ = json.NewEncoder(w).Encode(eventPage{Dataset:d,Cursor:token(d,8),Events:[]event{{"8","bar.observed",o}}})
	}))
	defer srv.Close()
	c,e:=New(srv.URL,"synthetic-token-123",10)
	if e!=nil{t.Fatal(e)}
	defer c.Close()
	dir:=t.TempDir()
	j,e:=OpenJournal(dir,d,i,10)
	if e!=nil{t.Fatal(e)}
	at:=int64(300001)
	j.now=func()time.Time{return time.UnixMilli(at)}
	if _,e=j.CaptureHTTP(ctx,c,false);e!=nil{t.Fatal(e)}
	before,pin,e:=j.Export(ctx)
	if e!=nil{t.Fatal(e)}
	if _,e=j.CaptureHTTP(ctx,c,false);!errors.Is(e,ErrJournal){t.Fatal(e)}
	raw,fp:=factorBytes(t,factor)
	at--
	if _,e=j.SelectFactor(ctx,raw,fp);!errors.Is(e,ErrJournal){t.Fatal(e)}
	at++
	cancelled,cancel:=context.WithCancel(ctx)
	cancel()
	if _,e=j.SelectFactor(cancelled,raw,fp);!errors.Is(e,context.Canceled){t.Fatal(e)}
	after,hash,e:=j.Export(ctx)
	if e!=nil||hash!=pin||string(before)!=string(after){t.Fatal("failed append modified journal",e)}
	if e=os.WriteFile(filepath.Join(dir,journalName),[]byte("{"),0600);e!=nil{t.Fatal(e)}
	if _,e=j.CaptureHTTP(ctx,c,true);!errors.Is(e,ErrJournal)||calls.Load()!=2{t.Fatal(e,calls.Load())}
}

func TestJournalCapacityAndFullTranscriptValidation(t *testing.T){
	ctx:=context.Background()
	p,_:=factorFixture()
	d:=journalData{Epoch:p.Epoch,Dataset:p.Checkpoint.Dataset,Interval:p.Checkpoint.Interval,MaxBars:10,Records:[]journalRecord{{Kind:"snapshot",ObservedAt:300001,Snapshot:&p.Checkpoint}}}
	encode:=func(d journalData)[]byte{
		body,e:=json.Marshal(d)
		if e!=nil{t.Fatal(e)}
		raw,e:=json.Marshal(journalEnvelope{1,digest(body),body})
		if e!=nil{t.Fatal(e)}
		return raw
	}
	dir:=t.TempDir()
	j,e:=OpenJournal(dir,d.Dataset,d.Interval,d.MaxBars)
	if e!=nil{t.Fatal(e)}
	page:=eventPage{Dataset:d.Dataset,Cursor:p.Checkpoint.Cursor,Events:[]event{}}
	for len(d.Records)<MaxJournalRecords{d.Records=append(d.Records,journalRecord{Kind:"revision_page",ObservedAt:300001,Page:&page})}
	raw:=encode(d)
	if e=os.WriteFile(j.path,raw,0600);e!=nil{t.Fatal(e)}
	c:=&Client{maxBars:10}
	if _,e=j.CaptureHTTP(ctx,c,false);!errors.Is(e,ErrLimit){t.Fatal(e)}
	d.Records[len(d.Records)-1].ObservedAt=300000
	raw=encode(d)
	if _,e=ReplayJournal(ctx,raw,digest(raw),1);!errors.Is(e,ErrJournal){t.Fatal("bad suffix accepted",e)}
	if v,e:=JournalTimeline(ctx,raw,digest(raw));!errors.Is(e,ErrJournal)||v!=nil{t.Fatal("bad timeline suffix accepted",v,e)}
}
