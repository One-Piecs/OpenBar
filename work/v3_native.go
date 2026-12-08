package main

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strconv"
	"sync"

	"candle/market"
	"candle/market/v3feed"
	"candle/research"
	"candle/wave"
)

var errV3NativeInput = errors.New("invalid V3 native analysis input")

// Native V3 geometry is a current, retrospective preview of the complete
// admitted range. It is not an archive identity or historical signal replay.
type v3NativeReport struct {
	Version int `json:"version"`
	Mode string `json:"mode"`
	Identity v3feed.ProjectionIdentity `json:"identity"`
	Dataset v3feed.Dataset `json:"dataset"`
	Interval v3feed.Interval `json:"interval"`
	EvaluatedAt int64 `json:"evaluated_at"`
	Coverage string `json:"coverage"`
	FactorOrigin string `json:"factor_origin,omitempty"`
	Config researchStructureConfig `json:"config"`
	Build string `json:"build_sha256"`
	WaveAlgorithm string `json:"wave_algorithm"`
	BarCount int `json:"bar_count"`
	Pivots []researchReportPivot `json:"chan_pivots"`
	Pens []researchReportLeg `json:"chan_pens"`
	Segments []researchReportLeg `json:"chan_segments"`
	PenZones []researchReportZone `json:"chan_pen_zones"`
	SegmentZones []researchReportZone `json:"chan_segment_zones"`
	Wave []researchWavePoint `json:"wave_pivots"`
	WaveStatus string `json:"wave_status"`
	Fusion research.Comparison `json:"fusion"`
	PineCurrent *v3PineDiagnostic `json:"pine_current"`
}

func v3NativeBars(p v3feed.ForwardProjection)([]market.Bar,[]int64,error){
	if p.Dataset.Adjustment!="forward" || p.Dataset.Basis!=p.Identity.Basis || p.Coverage!="unknown" ||
		p.AsOf<=0 || p.Interval.Start<0 || p.Interval.End<=p.Interval.Start || len(p.Bars)>10000 || p.Bars==nil {
		return nil,nil,errV3NativeInput
	}
	bars:=make([]market.Bar,0,len(p.Bars))
	closeAt:=make([]int64,0,len(p.Bars))
	var prev int64
	for _,row:=range p.Bars{
		b:=row.Bar
		if b.OpenAt<=prev || b.OpenAt<p.Interval.Start || b.OpenAt>=p.Interval.End ||
			b.OpenAt!=row.Raw.Bar.OpenAt || b.Volume!=row.Raw.Bar.Volume || b.Volume<0 || b.Volume>9007199254740991 ||
			b.Confirmed!=nil || row.KnownAt<row.Raw.ReceivedAt || row.KnownAt>p.AsOf {
			return nil,nil,errV3NativeInput
		}
		var price [4]float64
		for i,s:=range []string{b.Open,b.High,b.Low,b.Close}{
			f,e:=strconv.ParseFloat(s,64)
			if e!=nil || f<=0 || math.IsInf(f,0) || math.IsNaN(f){return nil,nil,errV3NativeInput}
			price[i]=f
		}
		if price[1]<max(price[0],price[3]) || price[2]>min(price[0],price[3]){return nil,nil,errV3NativeInput}
		end:=int64(0)
		if b.CloseAt!=nil{
			end=*b.CloseAt
			if end<=b.OpenAt{return nil,nil,errV3NativeInput}
		}
		bars=append(bars,market.Bar{T:b.OpenAt,O:price[0],H:price[1],L:price[2],C:price[3],V:float64(b.Volume),Finality:market.FinalityUnknown})
		closeAt=append(closeAt,end)
		prev=b.OpenAt
	}
	return bars,closeAt,nil
}

func computeV3Native(ctx context.Context,p v3feed.ForwardProjection,cfg researchStructureConfig,build string)(v3NativeReport,error){
	out,e:=computeV3Geometry(ctx,p,cfg,build)
	if e!=nil{return v3NativeReport{},e}
	bars,_,e:=v3NativeBars(p)
	if e!=nil{return v3NativeReport{},e}
	if e=attachV3Fusion(ctx,&out,bars);e!=nil{return v3NativeReport{},e}
	return out,ctx.Err()
}

// computeV3Geometry does not instantiate any Pine research context.
func computeV3Geometry(ctx context.Context,p v3feed.ForwardProjection,cfg researchStructureConfig,build string)(v3NativeReport,error){
	if p.Dataset.Period!="1m"||p.Dataset.Session!="regular"||!v3feed.IsResearchSymbol(p.Dataset.Symbol){return v3NativeReport{},errV3NativeInput}
	bars,ends,e:=v3NativeBars(p)
	if e!=nil{return v3NativeReport{},e}
	ch,w,status,e:=nativeResearchGeometry(ctx,bars,ends,p.AsOf,cfg)
	if e!=nil{return v3NativeReport{},e}
	out:=v3NativeReport{Version:2,Mode:"current_retrospective_geometry_only",Identity:p.Identity,Dataset:p.Dataset,Interval:p.Interval,
		EvaluatedAt:p.AsOf,Coverage:p.Coverage,Config:cfg,Build:build,WaveAlgorithm:wave.AlgorithmVersion,BarCount:len(bars),
		Pivots:[]researchReportPivot{},Pens:[]researchReportLeg{},Segments:[]researchReportLeg{},PenZones:[]researchReportZone{},
		SegmentZones:[]researchReportZone{},Wave:append([]researchWavePoint{},w...),WaveStatus:status}
	point:=func(x chanPoint)(researchReportPoint,bool){
		if x.i<0 || x.i>=len(bars){return researchReportPoint{},false}
		return researchReportPoint{bars[x.i].T,x.price},true
	}
	for _,v:=range ch.pivots{
		x,ok:=point(v.chanPoint)
		if !ok{return v3NativeReport{},errV3NativeInput}
		out.Pivots=append(out.Pivots,researchReportPivot{x,v.top})
	}
	legs:=func(dst *[]researchReportLeg,src []chanLeg)bool{
		for _,v:=range src{
			a,aOK:=point(v.from);b,bOK:=point(v.to)
			if !aOK||!bOK{return false}
			*dst=append(*dst,researchReportLeg{a,b})
		}
		return true
	}
	zones:=func(dst *[]researchReportZone,src []chanZone)bool{
		for _,v:=range src{
			if v.first<0||v.last<v.first||v.last>=len(bars){return false}
			*dst=append(*dst,researchReportZone{bars[v.first].T,bars[v.last].T,v.low,v.high})
		}
		return true
	}
	if !legs(&out.Pens,ch.pens)||!legs(&out.Segments,ch.segments)||!zones(&out.PenZones,ch.penZones)||!zones(&out.SegmentZones,ch.segmentZones){return v3NativeReport{},errV3NativeInput}
	return out,ctx.Err()
}

type v3NativeJob struct {
	cancel context.CancelFunc
}

// v3NativeController exclusively owns its Store's consumption and factor
// selection. Callers explicitly schedule batches; no background goroutine.
// New requests cancel previous work and serialize consumption. Current
// returns only copied JSON under both the projection and request guards.
type v3NativeController struct {
	store *v3feed.Store
	client *v3feed.Client
	build string
	factorOrigin string // fixed by session before refresh
	op sync.Mutex
	mu sync.Mutex
	job *v3NativeJob
	identity v3feed.ProjectionIdentity
	report []byte
	bars []market.Bar
}

func newV3NativeController(store *v3feed.Store,client *v3feed.Client)(*v3NativeController,error){
	if store==nil||client==nil{return nil,errV3NativeInput}
	build,e:=research.BuildDigest()
	if e!=nil{return nil,e}
	return &v3NativeController{store:store,client:client,build:build},nil
}

// refresh consumes one HTTP Step or bounded WS batch, selects a pinned
// factor record, rebuilds native geometry and atomically adopts the report.
// A successful batch always rebuilds, including unchanged inputs.
func (c *v3NativeController) refresh(ctx context.Context,factor []byte,pin string,cfg researchStructureConfig,replace bool,wsSessions,wsPages int)error{
	ctx,cancel:=context.WithCancel(ctx)
	defer cancel()
	job:=&v3NativeJob{cancel}
	c.mu.Lock()
	if c.job!=nil{c.job.cancel()}
	c.job=job
	c.report=nil
	c.bars=nil
	c.mu.Unlock()
	c.op.Lock()
	defer c.op.Unlock()
	if e:=ctx.Err();e!=nil{return e}
	if !validResearchGeometryConfig(cfg)||len(factor)==0||len(factor)>v3feed.MaxFactorRecordBytes||
		(wsSessions==0)!=(wsPages==0)||(replace&&wsSessions!=0){return errV3NativeInput}
	var e error
	if wsSessions==0{
		_,e=c.store.Step(ctx,c.client,replace)
	}else{
		_,_,e=c.store.ConsumeWS(ctx,c.client,wsSessions,wsPages)
	}
	if e!=nil{return e}
	p,e:=c.store.SelectForward(ctx,factor,pin)
	if e!=nil{return e}
	out,e:=computeV3Native(ctx,p,cfg,c.build)
	if e!=nil{return e}
	out.FactorOrigin=c.factorOrigin
	bars,_,e:=v3NativeBars(p)
	if e!=nil{return e}
	raw,e:=json.Marshal(out)
	if e!=nil{return e}
	if len(raw)>=maxResearchReportBytes{return errV3NativeInput}
	return c.store.PublishForwardIfCurrent(ctx,p.Identity,func()error{
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.job!=job{return v3feed.ErrStaleAnalysis}
		if e:=ctx.Err();e!=nil{return e}
		c.identity=p.Identity
		c.report=raw
		c.bars=bars
		return nil
	})
}

type v3NativeFrame struct {
	Report v3NativeReport
	Bars []market.Bar
}

func (c *v3NativeController) current(ctx context.Context)([]byte,error){
	raw,_,e:=c.currentBytesAndBars(ctx)
	return raw,e
}

// Both snapshots come from one guarded publication, never separate reads of
// the report and the latest checkpoint.
func (c *v3NativeController) currentBytesAndBars(ctx context.Context)([]byte,[]market.Bar,error){
	c.mu.Lock()
	job,key:=c.job,c.identity
	c.mu.Unlock()
	var raw []byte
	var bars []market.Bar
	e:=c.store.PublishForwardIfCurrent(ctx,key,func()error{
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.job!=job||len(c.report)==0{return v3feed.ErrStaleAnalysis}
		if e:=ctx.Err();e!=nil{return e}
		raw=append([]byte(nil),c.report...)
		bars=append([]market.Bar{},c.bars...)
		return nil
	})
	return raw,bars,e
}

func (c *v3NativeController) currentFrame(ctx context.Context)(v3NativeFrame,error){
	raw,bars,e:=c.currentBytesAndBars(ctx)
	if e!=nil{return v3NativeFrame{},e}
	var report v3NativeReport
	if e=json.Unmarshal(raw,&report);e!=nil{return v3NativeFrame{},e}
	if report.BarCount!=len(bars){return v3NativeFrame{},errV3NativeInput}
	return v3NativeFrame{report,bars},ctx.Err()
}
