package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"time"

	"candle/market"
	"candle/market/v3feed"
	"candle/research"
	"github.com/egoist/mygo/ui"
)

type v3ReplayView struct{
	report v3ReplayReport
	bars []market.Bar
	index map[int64]int
	lo,hi float64
	comparison string
}

func replayComparison(before,after v3ReplayReport)string{
	if before.Sequence+1!=after.Sequence||before.JournalSHA256!=after.JournalSHA256{return "Previous boundary unavailable"}
	if before.NeedsResync||after.NeedsResync||after.Kind=="snapshot"{return "Observation discontinuity; no cross-gap comparison"}
	if before.Geometry==nil||after.Geometry==nil{return "Projection unavailable on one boundary"}
	a,b:=before.Geometry,after.Geometry
	if a.Identity.Basis!=b.Identity.Basis{return "Basis changed; full recomputation; no price comparison"}
	if a.Identity.FactorRecordSHA256!=b.Identity.FactorRecordSHA256{return "Factor record changed; full recomputation; no price comparison"}
	if a.Identity.InputSHA256==b.Identity.InputSHA256{return "Exact analytical input unchanged"}
	changed:=!reflect.DeepEqual(a.Pivots,b.Pivots)||!reflect.DeepEqual(a.Pens,b.Pens)||!reflect.DeepEqual(a.Segments,b.Segments)||!reflect.DeepEqual(a.PenZones,b.PenZones)||!reflect.DeepEqual(a.SegmentZones,b.SegmentZones)||!reflect.DeepEqual(a.Wave,b.Wave)||a.WaveStatus!=b.WaveStatus||!reflect.DeepEqual(a.Fusion,b.Fusion)
	return fmt.Sprintf("Input revised; geometry changed: %t; pens %d → %d, segments %d → %d, Wave %d → %d; Fusion %s → %s",changed,len(a.Pens),len(b.Pens),len(a.Segments),len(b.Segments),len(a.Wave),len(b.Wave),a.Fusion.Relation,b.Fusion.Relation)
}

func newV3ReplayView(ctx context.Context,raw []byte,pin string,seq int,cfg researchStructureConfig,build string)(*v3ReplayView,error){
	r,bars,e:=replayV3Frame(ctx,raw,pin,seq,cfg,build)
	if e!=nil{return nil,e}
	v:=&v3ReplayView{report:r,bars:bars,index:make(map[int64]int,len(bars)),comparison:"Initial observation"}
	if r.Geometry!=nil{
		if r.Geometry.Mode!="recorded_observation_geometry_only"||r.Geometry.PineCurrent!=nil||len(bars)!=r.Geometry.BarCount{return nil,errV3NativeInput}
		for i,b:=range bars{
			v.index[b.T]=i
			if i==0{v.lo,v.hi=b.L,b.H}else{v.lo,v.hi=min(v.lo,b.L),max(v.hi,b.H)}
		}
		if v.lo==v.hi&&v.lo>0{v.lo,v.hi=v.lo*0.99,v.hi*1.01}
	}
	if r.Sequence>1{
		before,e:=replayV3Geometry(ctx,raw,pin,r.Sequence-1,cfg,build)
		if e!=nil{return nil,e}
		v.comparison=replayComparison(before,r)
	}
	return v,ctx.Err()
}

type v3ReplayWorkspace struct{
	mu sync.Mutex
	timeline []v3feed.JournalBoundary // immutable validated metadata
	load func(context.Context,int)(*v3ReplayView,error)
	notify func() // assigned before first start
	cancel context.CancelFunc
	busy,closed,stopped bool
	active int
	view *v3ReplayView
	status string
	// UI thread only
	shown *v3ReplayView
	page int
	jump string
	chanVisible,waveVisible bool
}

func openV3ReplayWorkspace(ctx context.Context,args []string,stderr io.Writer)(*v3ReplayWorkspace,int,error){
	fs:=flag.NewFlagSet("v3-replay-workspace",flag.ContinueOnError)
	fs.SetOutput(stderr)
	file:=fs.String("journal","","exact exported causal journal")
	pin:=fs.String("sha256","","independently trusted journal SHA-256")
	seq:=fs.Int("sequence",1,"initial logical sequence (0 = final)")
	var cfg researchStructureConfig
	fs.BoolVar(&cfg.ChanOld,"chan-old",false,"old Chan pen rule")
	fs.IntVar(&cfg.WaveATRLength,"wave-atr",14,"Wave ATR length")
	fs.IntVar(&cfg.WaveMinGap,"wave-gap",2,"Wave minimum gap")
	fs.Float64Var(&cfg.WaveFactor,"wave-factor",1.8,"Wave ATR multiplier")
	fs.BoolVar(&cfg.WaveLogScale,"wave-log",false,"Wave log price scale")
	if e:=fs.Parse(args);e!=nil{return nil,0,e}
	if fs.NArg()!=0||*file==""||len(*pin)!=64||*seq<0||!validResearchGeometryConfig(cfg){return nil,0,errV3NativeInput}
	raw,e:=readV3JournalInput(*file)
	if e!=nil{return nil,0,e}
	timeline,e:=v3feed.JournalTimeline(ctx,raw,*pin)
	if e!=nil{return nil,0,e}
	if *seq==0{*seq=len(timeline)}
	if *seq>len(timeline){return nil,0,errV3NativeInput}
	build,e:=research.BuildDigest()
	if e!=nil{return nil,0,e}
	// Capture one immutable byte slice, never reopen or follow the source file.
	w:=&v3ReplayWorkspace{timeline:timeline,chanVisible:true,waveVisible:true,status:"Idle",active:*seq,jump:strconv.Itoa(*seq)}
	w.load=func(ctx context.Context,n int)(*v3ReplayView,error){return newV3ReplayView(ctx,raw,*pin,n,cfg,build)}
	return w,*seq,nil
}

func(w *v3ReplayWorkspace)changed(){
	w.mu.Lock()
	closed,notify:=w.closed,w.notify
	w.mu.Unlock()
	if !closed&&notify!=nil{notify()}
}

func(w *v3ReplayWorkspace)start(seq int)<-chan struct{}{
	w.mu.Lock()
	if w.closed||w.busy||seq<1||seq>len(w.timeline){w.mu.Unlock();return nil}
	ctx,cancel:=context.WithCancel(context.Background())
	w.cancel=cancel
	w.busy,w.stopped=true,false
	w.active,w.view,w.status=seq,nil,"Recomputing recorded observation"
	w.mu.Unlock()
	done:=make(chan struct{})
	go func(){
		defer close(done)
		defer cancel()
		v,e:=w.load(ctx,seq)
		w.mu.Lock()
		w.busy,w.cancel=false,nil
		if !w.closed&&!w.stopped&&ctx.Err()==nil{
			if e!=nil||v==nil||v.report.Sequence!=seq{w.status="Replay failed; geometry unavailable"}else{w.view=v;w.status="Recorded observation recomputed"}
		}
		w.mu.Unlock()
		w.changed()
	}()
	return done
}

func(w *v3ReplayWorkspace)stop(){
	w.mu.Lock()
	w.stopped=true
	w.view=nil
	w.status="Replay stopped; geometry unavailable"
	if w.cancel!=nil{w.cancel()}
	w.mu.Unlock()
	w.changed()
}

func(w *v3ReplayWorkspace)close(){
	w.mu.Lock()
	w.closed,w.stopped=true,true
	w.view=nil
	if w.cancel!=nil{w.cancel()}
	w.mu.Unlock()
}

func(w *v3ReplayWorkspace)render(c *ui.Context){
	w.mu.Lock()
	v,busy,active,status:=w.view,w.busy,w.active,w.status
	w.mu.Unlock()
	t:=c.Theme()
	total:=len(w.timeline)
	if active<1||active>total{return}
	meta:=w.timeline[active-1]
	if w.shown!=v{
		w.shown=v
		w.page=0
		if v!=nil{w.page=max(0,(len(v.bars)-1)/researchBarsPerPage)}
	}
	ui.Column(c).FillWidth().FillHeight().Padding(12).Gap(8).Children(func(){
		ui.Text(c,"V3 Replay Workspace").FontSize(20).FontWeight(700)
		ui.Text(c,"Offline recorded observation geometry; not historical publication or a trading signal").FontSize(12).TextColor(t.TextMuted)
		ui.Text(c,fmt.Sprintf("Sequence %d / %d · %s · generation %d",active,total,meta.Kind,meta.Generation)).FontSize(15).FontWeight(600)
		ui.Text(c,"Observed UTC: "+time.UnixMilli(meta.ObservedAt).UTC().Format(time.RFC3339Nano)).FontSize(12)
		ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func(){
			move:=func(n int){if w.start(n)!=nil{w.jump=strconv.Itoa(n);c.Invalidate()}}
			if !busy{
				if active>1&&ui.Button(c.Key("replay-first"),"First").Clicked(){move(1)}
				if active>1&&ui.Button(c.Key("replay-back"),"Previous step").Clicked(){move(active-1)}
				if active<total&&ui.Button(c.Key("replay-next"),"Next step").Clicked(){move(active+1)}
				if active<total&&ui.Button(c.Key("replay-last"),"Last").Clicked(){move(total)}
				ui.TextInput(c.Key("replay-jump"),&w.jump).Width(70).MaxLength(3)
				if ui.Button(c.Key("replay-go"),"Go to sequence").Clicked(){
					n,e:=strconv.Atoi(strings.TrimSpace(w.jump))
					if e==nil&&n>=1&&n<=total{move(n)}else{w.jump=strconv.Itoa(active);c.Invalidate()}
				}
			}else if ui.Button(c.Key("replay-stop"),"Stop replay").Clicked(){w.stop();c.Invalidate()}
		})
		ui.Text(c,status).FontSize(12)
		if meta.NeedsResync{ui.Text(c,"Resync gap: projection unavailable").FontWeight(600)}
		if meta.More{ui.Text(c,"More revisions were pending at this boundary").FontSize(12).TextColor(t.TextMuted)}
		w.mu.Lock()
		stillCurrent:=w.view==v&&w.active==active
		w.mu.Unlock()
		if v==nil||!stillCurrent{return}
		r:=v.report
		ui.Text(c,fmt.Sprintf("%s · raw rows %d · %s",r.RawDataset.Symbol,r.RawBarCount,r.Status)).FontSize(13)
		ui.Text(c,"Journal: "+r.JournalSHA256).FontSize(11).SingleLine()
		ui.Text(c,v.comparison).FontSize(12)
		if r.Geometry==nil{return}
		g:=r.Geometry
		ui.Text(c,"Basis: "+g.Identity.Basis).FontSize(11).SingleLine()
		ui.Text(c,"Input: "+g.Identity.InputSHA256).FontSize(11).SingleLine()
		pine:="unavailable"
		if r.PineReplay!=nil{pine="matched"}
		ui.Text(c,fmt.Sprintf("Pivots %d · pens %d · segments %d · Wave %s (%d) · Fusion %s · Pine replay %s",len(g.Pivots),len(g.Pens),len(g.Segments),g.WaveStatus,len(g.Wave),g.Fusion.Relation,pine)).FontSize(12)
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func(){
			if ui.Button(c.Key("replay-chan"),"Toggle Chan geometry").Clicked(){w.chanVisible=!w.chanVisible;c.Invalidate()}
			if ui.Button(c.Key("replay-wave"),"Toggle Wave pivots").Clicked(){w.waveVisible=!w.waveVisible;c.Invalidate()}
		})
		bars:=v.bars
		start,end:=w.page*researchBarsPerPage,min((w.page+1)*researchBarsPerPage,len(bars))
		layers:=researchPlotLayers{g.Pivots,g.Pens,g.Segments,g.PenZones,g.SegmentZones,g.Wave}
		chanVisible,waveVisible:=w.chanVisible,w.waveVisible
		ui.Box(c.Key("replay-plot")).FillWidth().Grow(1).MinHeight(0).Clip().Draw(func(p *ui.Painter,r ui.Rect){
			drawResearchPlot(p,r,paletteFor(t.Dark),start,end,bars,v.index,v.lo,v.hi,chanVisible,waveVisible,layers)
		})
		pages:=max(1,(len(bars)+researchBarsPerPage-1)/researchBarsPerPage)
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func(){
			if w.page>0&&ui.Button(c.Key("replay-page-prev"),"Previous page").Clicked(){w.page--;c.Invalidate()}
			ui.Text(c,fmt.Sprintf("Page %d / %d",w.page+1,pages)).FontSize(12)
			if w.page+1<pages&&ui.Button(c.Key("replay-page-next"),"Next page").Clicked(){w.page++;c.Invalidate()}
		})
		if start<end{ui.Text(c,fmt.Sprintf("%s — %s UTC",time.UnixMilli(bars[start].T).UTC().Format("2006-01-02 15:04"),time.UnixMilli(bars[end-1].T).UTC().Format("2006-01-02 15:04"))).FontSize(12)}
		ui.Text(c,"Observed bars only; coverage and finality unknown.").FontSize(12).TextColor(t.TextMuted)
	})
}
