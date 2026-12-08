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
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"candle/market/v3feed"
)

func TestV3ReplayNativeBoundaries(t *testing.T){
	ctx:=context.Background()
	d,i,rows,r:=nativeV3Fixture(t)
	key,_:=json.Marshal(d)
	token:=func(n string)string{return "e1."+strings.Repeat("a",32)+"."+v3TestDigest(key)+"."+n}
	var calls atomic.Int32
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,q *http.Request){
		switch calls.Add(1){
		case 1:
			_ = json.NewEncoder(w).Encode(map[string]any{"dataset":d,"cursor":"s1"+token("60")[2:]+".60","event_cursor":token("60"),"bars":rows})
		case 2:
			o:=rows[10]
			o.Bar.High="180"
			o.Revision,o.CommitID="2","61"
			_ = json.NewEncoder(w).Encode(map[string]any{"dataset":d,"cursor":token("61"),"events":[]any{map[string]any{"event_id":"61","type":"bar.revised","observation":o}}})
		case 3:w.WriteHeader(409)
		default:t.Error("unexpected network request");w.WriteHeader(500)
		}
	}))
	defer srv.Close()
	j,e:=v3feed.OpenJournal(t.TempDir(),d,i,100)
	if e!=nil{t.Fatal(e)}
	c,e:=v3feed.New(srv.URL,"synthetic-token-123",100)
	if e!=nil{t.Fatal(e)}
	defer c.Close()
	if _,e=j.CaptureHTTP(ctx,c,false);e!=nil{t.Fatal(e)}
	factor,pin:=v3TestFactors(t,r)
	if _,e=j.SelectFactor(ctx,factor,pin);e!=nil{t.Fatal(e)}
	if _,e=j.CaptureHTTP(ctx,c,false);e!=nil{t.Fatal(e)}
	if _,e=j.CaptureHTTP(ctx,c,false);!errors.Is(e,v3feed.ErrResync){t.Fatal(e)}
	raw,hash,e:=j.Export(ctx)
	if e!=nil{t.Fatal(e)}
	cfg:=researchStructureConfig{WaveATRLength:2,WaveMinGap:1,WaveFactor:0.5}
	run:=func(seq int)v3ReplayReport{
		t.Helper()
		v,e:=replayV3Geometry(ctx,raw,hash,seq,cfg,"fixture-build")
		if e!=nil{t.Fatal(e)}
		return v
	}
	a,b,x,gap:=run(1),run(2),run(3),run(4)
	if a.Geometry!=nil||a.PineReplay!=nil||gap.PineReplay!=nil||a.Status!="projection_unavailable"||gap.Geometry!=nil||gap.Status!="resync_required"{t.Fatal(a,gap)}
	if b.Geometry==nil||x.Geometry==nil||b.Geometry.PineCurrent!=nil||x.Geometry.PineCurrent!=nil||b.PineReplay==nil||x.PineReplay==nil||b.PineReplay.Sequence!=2||x.PineReplay.Sequence!=3||b.Geometry.Mode!="recorded_observation_geometry_only"||b.Geometry.Identity.InputSHA256==x.Geometry.Identity.InputSHA256||x.Generation!=b.Generation+1{t.Fatal(b,x)}
	archive,now:=researchGeometryFixture(t,false)
	want,e:=reportResearch(ctx,archive,now,cfg)
	if e!=nil||!reflect.DeepEqual(b.Geometry.Pens,want.Pens)||!reflect.DeepEqual(b.Geometry.Wave,want.Wave)||!reflect.DeepEqual(b.Geometry.Fusion,want.Fusion){t.Fatal(b,e)}
	if !reflect.DeepEqual(b,run(2)){t.Fatal("nondeterministic replay")}
	file:=filepath.Join(t.TempDir(),"journal.json")
	if e=os.WriteFile(file,raw,0600);e!=nil{t.Fatal(e)}
	timeline,e:=v3feed.JournalTimeline(ctx,raw,hash)
	if e!=nil||len(timeline)!=4||timeline[0].FactorPin!=""||timeline[1].FactorPin!=pin||!timeline[3].NeedsResync||timeline[3].FactorPin!=""{t.Fatal(timeline,e)}
	v,e:=newV3ReplayView(ctx,raw,hash,3,cfg,"fixture-build")
	if e!=nil||!reflect.DeepEqual(v.report,x)||v.bars[10].H!=180||!strings.Contains(v.comparison,"Input revised"){t.Fatal(v,e)}
	v,e=newV3ReplayView(ctx,raw,hash,2,cfg,"fixture-build")
	if e!=nil||!reflect.DeepEqual(v.report,b)||v.bars[10].H!=151{t.Fatal(v,e)}
	v,e=newV3ReplayView(ctx,raw,hash,4,cfg,"fixture-build")
	if e!=nil||v.report.Geometry!=nil||len(v.bars)!=0||!strings.Contains(v.comparison,"discontinuity"){t.Fatal(v,e)}
	var out,stderr bytes.Buffer
	args:=[]string{"-journal",file,"-sha256",hash,"-sequence","2","-wave-atr","2","-wave-gap","1","-wave-factor","0.5"}
	if e=runV3ResearchReplay(ctx,args,&out,&stderr);e!=nil{t.Fatal(e,stderr.String())}
	var got v3ReplayReport
	if e=json.Unmarshal(out.Bytes(),&got);e!=nil||got.Sequence!=2||got.Geometry==nil||got.Geometry.PineCurrent!=nil||calls.Load()!=3{t.Fatal(got,e)}
	out.Reset()
	w,seq,e:=openV3ReplayWorkspace(ctx,args,&stderr)
	if e!=nil||seq!=2||len(w.timeline)!=4{t.Fatal(w,seq,e)}
	defer w.close()
	// The loaded view owns the exact already-validated bytes, not a path.
	if e=os.Remove(file);e!=nil{t.Fatal(e)}
	frozen,e:=w.load(ctx,3)
	if e!=nil||frozen.report.Sequence!=3||frozen.bars[10].H!=180||frozen.report.JournalSHA256!=hash{t.Fatal(frozen,e)}
	if e=os.WriteFile(file,raw,0600);e!=nil{t.Fatal(e)}
	args[3]=strings.Repeat("0",64)
	if bad,_,e:=openV3ReplayWorkspace(ctx,args,&stderr);!errors.Is(e,v3feed.ErrJournal)||bad!=nil{t.Fatal("opened bad pin",e)}
	if e=runV3ResearchReplay(ctx,args,&out,&stderr);!errors.Is(e,v3feed.ErrJournal)||out.Len()!=0{t.Fatal(e)}
}
