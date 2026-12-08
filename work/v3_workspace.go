package main

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"candle/market/v3feed"
	"github.com/egoist/mygo/ui"
)

type v3WorkspaceView struct {
	frame v3NativeFrame
	index map[int64]int
	lo,hi float64
}

func newV3WorkspaceView(f v3NativeFrame)(*v3WorkspaceView,error){
	if f.Report.Version!=2||f.Report.Mode!="current_retrospective_geometry_only"||f.Report.BarCount!=len(f.Bars)||f.Report.Coverage!="unknown"{return nil,errV3NativeInput}
	v:=&v3WorkspaceView{frame:f,index:make(map[int64]int,len(f.Bars))}
	for i,b:=range f.Bars{
		v.index[b.T]=i
		if i==0{v.lo,v.hi=b.L,b.H}else{v.lo,v.hi=min(v.lo,b.L),max(v.hi,b.H)}
	}
	if v.lo==v.hi&&v.lo>0{v.lo,v.hi=v.lo*0.99,v.hi*1.01}
	return v,nil
}

type v3Workspace struct{
	mu sync.Mutex
	refresh func(context.Context,bool)(v3NativeFrame,error)
	notify func() // set once before first start; requests a UI redraw, no state mutation
	replace bool
	interval time.Duration
	autoBatches int
	busy,closed,stopping bool
	cancel context.CancelFunc
	done <-chan struct{}
	view *v3WorkspaceView
	status string
	completed,budget int
	// UI-thread only controls, not mutated by workers.
	page int
	chanVisible,waveVisible bool
	shown *v3WorkspaceView
}

func newV3Workspace(refresh func(context.Context,bool)(v3NativeFrame,error),replace bool,interval time.Duration,batches int)*v3Workspace{
	return &v3Workspace{refresh:refresh,replace:replace,interval:interval,autoBatches:batches,status:"Idle",chanVisible:true,waveVisible:true}
}

func (w *v3Workspace) changed(){
	w.mu.Lock()
	closed:=w.closed
	notify:=w.notify
	w.mu.Unlock()
	if !closed&&notify!=nil{notify()}
}

func (w *v3Workspace) start(n int)<-chan struct{}{
	w.mu.Lock()
	if w.closed||w.busy||n<1||n>120||(n>1&&(w.autoBatches<n||w.interval<5*time.Second||w.interval>time.Minute)){
		w.mu.Unlock();return nil
	}
	ctx,cancel:=context.WithCancel(context.Background())
	w.cancel=cancel
	w.busy,w.stopping=true,false
	w.view=nil
	w.status="Refreshing (analysis unavailable)"
	w.completed,w.budget=0,n
	replace:=w.replace
	w.replace=false // explicit replacement is consumed once, never auto-retried
	done:=make(chan struct{})
	w.done=done
	w.mu.Unlock()
	go func(){
		defer close(done)
		defer cancel()
		defer func(){
			w.mu.Lock()
			w.busy=false
			w.cancel=nil
			w.mu.Unlock()
			w.changed()
		}()
		for i:=0;i<n;i++{
			if ctx.Err()!=nil{return}
			w.mu.Lock()
			if w.closed||w.stopping{w.mu.Unlock();return}
			w.view=nil
			w.status="Refreshing (analysis unavailable)"
			w.mu.Unlock()
			w.changed()
			f,e:=w.refresh(ctx,replace&&i==0)
			var view *v3WorkspaceView
			if e==nil{view,e=newV3WorkspaceView(f)}
			w.mu.Lock()
			if w.closed||w.stopping||ctx.Err()!=nil{w.mu.Unlock();return}
			if e!=nil{
				w.status="Refresh failed; analysis unavailable"
				if errors.Is(e,v3feed.ErrResync){w.status="Resync required; reopen with explicit -replace"}
				w.mu.Unlock()
				return
			}
			w.view=view
			w.completed++
			w.status="Current batch geometry (not a freshness guarantee)"
			w.mu.Unlock()
			w.changed()
			if i+1<n{
				timer:=time.NewTimer(w.interval)
				select{
				case <-ctx.Done():timer.Stop();return
				case <-timer.C:
				}
			}
		}
	}()
	return done
}

func (w *v3Workspace) stop(){
	w.mu.Lock()
	w.stopping=true
	w.view=nil
	w.status="Stopped; analysis unavailable"
	if w.cancel!=nil{w.cancel()}
	w.mu.Unlock()
	w.changed()
}

func (w *v3Workspace) close(){
	w.mu.Lock()
	w.closed=true
	w.stopping=true
	w.view=nil
	if w.cancel!=nil{w.cancel()}
	w.mu.Unlock()
}

func (w *v3Workspace) render(c *ui.Context){
	w.mu.Lock()
	view,busy,status,completed,budget:=w.view,w.busy,w.status,w.completed,w.budget
	w.mu.Unlock()
	t:=c.Theme()
	if view!=w.shown{
		w.shown=view
		w.page=0
		if view!=nil{w.page=max(0,(len(view.frame.Bars)-1)/researchBarsPerPage)}
	}
	ui.Column(c).FillWidth().FillHeight().Padding(12).Gap(8).Children(func(){
		ui.Text(c,"V3 Research Workspace").FontSize(20).FontWeight(700)
		ui.Text(c,"Current retrospective geometry only; coverage/finality unknown; not a signal").FontSize(13).TextColor(t.TextMuted)
		ui.Text(c,status).FontSize(14)
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func(){
			if !busy{
				if ui.Button(c.Key("v3-refresh"),"Refresh once").Clicked(){w.start(1);c.Invalidate()}
				if w.autoBatches>0&&ui.Button(c.Key("v3-auto"),"Start bounded auto refresh").Clicked(){w.start(w.autoBatches);c.Invalidate()}
			}else if ui.Button(c.Key("v3-stop"),"Stop refresh").Clicked(){w.stop();c.Invalidate()}
			ui.Text(c,fmt.Sprintf("Batches: %d / %d",completed,budget)).FontSize(12)
		})
		if view==nil{return}
		// A click above may have invalidated the frame during this render.
		w.mu.Lock()
		stillCurrent:=w.view==view
		w.mu.Unlock()
		if !stillCurrent{return}
		r:=view.frame.Report
		bars:=view.frame.Bars
		ui.Text(c,fmt.Sprintf("%s · 1m · forward · generation %d",r.Dataset.Symbol,r.Identity.Analysis.Generation)).FontSize(15).FontWeight(600)
		ui.Text(c,"Basis: "+r.Identity.Basis).FontSize(11).SingleLine()
		ui.Text(c,"Input: "+r.Identity.InputSHA256).FontSize(11).SingleLine()
		ui.Text(c,"Evaluated UTC: "+time.UnixMilli(r.EvaluatedAt).UTC().Format(time.RFC3339)).FontSize(12)
		pine:="unavailable"
		if r.PineCurrent!=nil{pine="matched"}
		ui.Text(c,fmt.Sprintf("Chan pivots %d · pens %d · segments %d · Wave %s (%d) · Fusion %s · Pine %s",len(r.Pivots),len(r.Pens),len(r.Segments),r.WaveStatus,len(r.Wave),r.Fusion.Relation,pine)).FontSize(12)
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func(){
			if ui.Button(c.Key("v3-chan"),"Toggle Chan geometry").Clicked(){w.chanVisible=!w.chanVisible;c.Invalidate()}
			if ui.Button(c.Key("v3-wave"),"Toggle Wave pivots").Clicked(){w.waveVisible=!w.waveVisible;c.Invalidate()}
		})
		start,end:=w.page*researchBarsPerPage,min((w.page+1)*researchBarsPerPage,len(bars))
		layers:=researchPlotLayers{r.Pivots,r.Pens,r.Segments,r.PenZones,r.SegmentZones,r.Wave}
		chanVisible,waveVisible:=w.chanVisible,w.waveVisible
		ui.Box(c.Key("v3-plot")).FillWidth().Grow(1).MinHeight(0).Clip().Draw(func(p *ui.Painter,rect ui.Rect){
			drawResearchPlot(p,rect,paletteFor(t.Dark),start,end,bars,view.index,view.lo,view.hi,chanVisible,waveVisible,layers)
		})
		pages:=max(1,(len(bars)+researchBarsPerPage-1)/researchBarsPerPage)
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func(){
			if w.page>0&&ui.Button(c.Key("v3-prev"),"Previous page").Clicked(){w.page--;c.Invalidate()}
			ui.Text(c,fmt.Sprintf("%d / %d",w.page+1,pages)).FontSize(13)
			if w.page+1<pages&&ui.Button(c.Key("v3-next"),"Next page").Clicked(){w.page++;c.Invalidate()}
		})
		if start<end{ui.Text(c,fmt.Sprintf("%s — %s UTC",time.UnixMilli(bars[start].T).UTC().Format("2006-01-02 15:04"),time.UnixMilli(bars[end-1].T).UTC().Format("2006-01-02 15:04"))).FontSize(12)}
		ui.Text(c,"Observed bars only; gaps are not filled. Fixed interval and pinned factor record.").FontSize(12).TextColor(t.TextMuted)
	})
}

// Called after the UI event loop exits, never from an OnClosed callback.
// The owner lease must outlive the worker even if cancellation is delayed.
func(w *v3Workspace)wait(){
	w.mu.Lock()
	done:=w.done
	w.mu.Unlock()
	if done!=nil{<-done}
}
