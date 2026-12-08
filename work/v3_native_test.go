package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"candle/market/v3feed"
)

func nativeV3Fixture(t *testing.T)(v3feed.Dataset,v3feed.Interval,[]v3feed.Observation,v3feed.FactorRecord){
	t.Helper()
	d:=v3feed.Dataset{Symbol:"AAPL.US",Period:"1m",Session:"regular",Adjustment:"none",Source:"longbridge",Scope:"fixture",Basis:"date-v1"}
	i:=v3feed.Interval{Start:60000,End:3660000}
	rows:=make([]v3feed.Observation,60)
	for k:=range rows{
		at:=i.Start+int64(k)*60000
		end:=at+60000
		p:=100+min(k%20,20-k%20)*5
		rows[k]=v3feed.Observation{Bar:v3feed.Bar{OpenAt:at,CloseAt:&end,Open:strconv.Itoa(p),High:strconv.Itoa(p+1),Low:strconv.Itoa(p-1),Close:strconv.Itoa(p),Volume:1},ReceivedAt:end+1,Revision:"1",CommitID:strconv.Itoa(k+1)}
	}
	f:=v3feed.FactorSet{Raw:d,Interval:i,KnownAt:i.End+1000,Source:"synthetic",Evidence:"fixture",Bands:[]v3feed.FactorBand{{Interval:i,Factor:"1"}}}
	return d,i,rows,v3feed.FactorRecord{ID:1,RegisteredAt:i.End+2000,Factors:f}
}

func v3TestDigest(b []byte)string{h:=sha256.Sum256(b);return hex.EncodeToString(h[:])}
func v3TestFactors(t *testing.T,r v3feed.FactorRecord)([]byte,string){
	t.Helper()
	raw,e:=json.Marshal(r.Factors)
	if e!=nil{t.Fatal(e)}
	r.Basis="forward-factor-v1:"+v3TestDigest(raw)
	raw,e=json.Marshal(r)
	if e!=nil{t.Fatal(e)}
	return raw,v3TestDigest(raw)
}

func TestV3NativeControllerRebuild(t *testing.T){
	ctx:=context.Background()
	d,i,rows,r:=nativeV3Fixture(t)
	key,_:=json.Marshal(d)
	token:=func(n string)string{return "e1."+strings.Repeat("a",32)+"."+v3TestDigest(key)+"."+n}
	var calls atomic.Int32
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,q *http.Request){
		var payload any
		switch calls.Add(1){
		case 1:
			payload=map[string]any{"dataset":d,"cursor":"s1"+token("60")[2:]+".60","event_cursor":token("60"),"bars":rows}
		case 2:
			o:=rows[10]
			o.Bar.High="180"
			o.Revision,o.CommitID="2","61"
			payload=map[string]any{"dataset":d,"cursor":token("61"),"events":[]any{map[string]any{"event_id":"61","type":"bar.revised","observation":o}},"more":false}
		case 3:
			payload=map[string]any{"dataset":d,"cursor":token("61"),"events":[]any{},"more":false}
		default:
			t.Error("unexpected request");w.WriteHeader(500);return
		}
		_ = json.NewEncoder(w).Encode(payload)
	}))
	defer srv.Close()
	s,e:=v3feed.OpenStore(t.TempDir(),d,i,100)
	if e!=nil{t.Fatal(e)}
	client,e:=v3feed.New(srv.URL,"synthetic-token-123",100)
	if e!=nil{t.Fatal(e)}
	defer client.Close()
	c:=&v3NativeController{store:s,client:client,build:strings.Repeat("b",64)}
	cfg:=researchStructureConfig{WaveATRLength:2,WaveMinGap:1,WaveFactor:0.5}
	factor,pin:=v3TestFactors(t,r)
	if e=c.refresh(ctx,factor,pin,cfg,false,0,0);e!=nil{t.Fatal(e)}
	raw,e:=c.current(ctx)
	if e!=nil{t.Fatal(e)}
	var a,b v3NativeReport
	if e=json.Unmarshal(raw,&a);e!=nil{t.Fatal(e)}
	archive,now:=researchGeometryFixture(t,false)
	want,e:=reportResearch(ctx,archive,now,cfg)
	if e!=nil||!reflect.DeepEqual(a.Pens,want.Pens)||!reflect.DeepEqual(a.Wave,want.Wave)||len(a.Pivots)==0||a.Mode!="current_retrospective_geometry_only"||a.PineCurrent==nil||!reflect.DeepEqual(a.Fusion,want.Fusion){t.Fatal(a,e)}
	frame,e:=c.currentFrame(ctx)
	if e!=nil||!reflect.DeepEqual(frame.Report,a)||len(frame.Bars)!=60||frame.Bars[10].H!=151{t.Fatal(frame,e)}
	frame.Bars[10].H=999
	copyFrame,e:=c.currentFrame(ctx)
	if e!=nil||copyFrame.Bars[10].H!=151{t.Fatal("frame alias",e)}
	raw[0]=0
	again,e:=c.current(ctx)
	if e!=nil||again[0]!='{'{t.Fatal(e)}
	if e=c.refresh(ctx,factor,pin,cfg,false,0,0);e!=nil{t.Fatal(e)}
	raw,e=c.current(ctx)
	if e!=nil{t.Fatal(e)}
	if e=json.Unmarshal(raw,&b);e!=nil||b.Identity.Analysis.Generation!=a.Identity.Analysis.Generation+1||b.Identity.InputSHA256==a.Identity.InputSHA256{t.Fatal(b,e)}
	revisedFrame,e:=c.currentFrame(ctx)
	if e!=nil||!reflect.DeepEqual(revisedFrame.Report,b)||revisedFrame.Bars[10].H!=180{t.Fatal("mixed generation frame",revisedFrame,e)}
	r.ID++
	r.Factors.KnownAt++
	r.RegisteredAt++
	factor,pin=v3TestFactors(t,r)
	if e=c.refresh(ctx,factor,pin,cfg,false,0,0);e!=nil{t.Fatal(e)}
	raw,e=c.current(ctx)
	if e!=nil{t.Fatal(e)}
	var changed v3NativeReport
	if e=json.Unmarshal(raw,&changed);e!=nil||changed.Identity.Basis==b.Identity.Basis||changed.Identity.Analysis!=b.Identity.Analysis{t.Fatal(changed,e)}
	cancelled,cancel:=context.WithCancel(ctx)
	cancel()
	if e=c.refresh(cancelled,factor,pin,cfg,false,0,0);!errors.Is(e,context.Canceled){t.Fatal(e)}
	if _,e=c.current(ctx);!errors.Is(e,v3feed.ErrStaleAnalysis){t.Fatal(e)}
}

func TestV3NativeBoundaryAndVolume(t *testing.T){
	d,i,rows,_:=nativeV3Fixture(t)
	d.Adjustment,d.Basis="forward","forward-factor-v1:"+strings.Repeat("a",64)
	p:=v3feed.ForwardProjection{Identity:v3feed.ProjectionIdentity{Analysis:v3feed.AnalysisIdentity{Epoch:strings.Repeat("a",32),Generation:1},Basis:d.Basis,FactorRecordSHA256:strings.Repeat("b",64),InputSHA256:strings.Repeat("c",64)},Dataset:d,Interval:i,AsOf:i.End+2000,Coverage:"unknown",Bars:[]v3feed.ProjectedBar{}}
	for _,o:=range rows{p.Bars=append(p.Bars,v3feed.ProjectedBar{Bar:o.Bar,Raw:o,Factor:"1",KnownAt:o.ReceivedAt})}
	p.Bars[len(p.Bars)-1].Bar.CloseAt=nil
	cfg:=researchStructureConfig{WaveATRLength:2,WaveMinGap:1,WaveFactor:0.5}
	v,e:=computeV3Native(context.Background(),p,cfg,"fixture")
	if e!=nil||v.WaveStatus!="missing_close_boundary"||len(v.Wave)!=0||len(v.Pivots)==0||v.PineCurrent==nil||v.PineCurrent.WaveDirection!=nil||v.Fusion.Code!=nil{t.Fatal(v,e)}
	p.Bars[0].Bar.Volume=9007199254740993
	p.Bars[0].Raw.Bar.Volume=p.Bars[0].Bar.Volume
	if _,e=computeV3Native(context.Background(),p,cfg,"fixture");!errors.Is(e,errV3NativeInput){t.Fatal(e)}
}
