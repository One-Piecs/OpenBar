package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"candle/market/v3feed"
	"github.com/egoist/mygo/ui"
)

func TestV3ReplayWorkspaceGapAndCancellation(t *testing.T){
	meta:=[]v3feed.JournalBoundary{{Sequence:1,Kind:"snapshot"},{Sequence:2,Kind:"resync_required",NeedsResync:true}}
	entered,release:=make(chan struct{}),make(chan struct{})
	w:=&v3ReplayWorkspace{timeline:meta,active:1,chanVisible:true,waveVisible:true}
	w.load=func(ctx context.Context,seq int)(*v3ReplayView,error){
		if seq==1{
			f:=v3WorkspaceFixture()
			f.Report.Mode="recorded_observation_geometry_only"
			close(entered)
			<-release
			return &v3ReplayView{report:v3ReplayReport{Sequence:1,Geometry:&f.Report},bars:f.Bars},nil
		}
		return &v3ReplayView{report:v3ReplayReport{Sequence:2,NeedsResync:true,Status:"resync_required"},comparison:"Observation discontinuity"},nil
	}
	defer w.close()
	done:=w.start(1)
	select{case <-entered:case <-time.After(5*time.Second):t.Fatal("worker not entered")}
	if w.start(2)!=nil{t.Fatal("overlap")}
	w.stop()
	close(release)
	waitV3Workspace(t,done)
	if w.view!=nil||w.busy{t.Fatal("late frame adopted")}
	waitV3Workspace(t,w.start(2))
	tt:=ui.NewTester(w.render,1120,800)
	tt.Frame();tt.Frame()
	if !tt.HasText("Resync gap: projection unavailable")||tt.HasText("Toggle Chan geometry"){t.Fatal(tt.Texts())}
	w.close()
	if w.start(1)!=nil{t.Fatal("closed workspace started")}
}

func TestV3ReplayComparisonBasisAndGap(t *testing.T){
	a:=v3ReplayReport{Sequence:1,JournalSHA256:"fixture",Geometry:&v3NativeReport{}}
	b:=v3ReplayReport{Sequence:2,JournalSHA256:"fixture",Geometry:&v3NativeReport{}}
	b.Geometry.Identity.Basis="different"
	if !strings.Contains(replayComparison(a,b),"Basis changed"){t.Fatal(replayComparison(a,b))}
	b.NeedsResync=true
	if !strings.Contains(replayComparison(a,b),"discontinuity"){t.Fatal(replayComparison(a,b))}
}

func TestV3ReplayWorkspaceNavigationAndFailedLoad(t *testing.T){
	meta:=[]v3feed.JournalBoundary{{Sequence:1,Kind:"snapshot"},{Sequence:2,Kind:"factor_selected"},{Sequence:3,Kind:"revision_page"}}
	w:=&v3ReplayWorkspace{timeline:meta,active:1,jump:"1",chanVisible:true,waveVisible:true}
	defer w.close()
	w.load=func(_ context.Context,seq int)(*v3ReplayView,error){
		if seq==3{return nil,errors.New("synthetic failure")}
		return &v3ReplayView{report:v3ReplayReport{Sequence:seq,Status:"projection_unavailable"}},nil
	}
	waitV3Workspace(t,w.start(1))
	tt:=ui.NewTester(w.render,1120,800)
	tt.Frame();tt.Frame()
	if !tt.HasText("Sequence 1 / 3 · snapshot · generation 0"){t.Fatal(tt.Texts())}
	click(t,tt,"Next step")
	// The asynchronous click may already have finished; acquire the mutex
	// to check only the selected sequence, never race a worker publication.
	w.mu.Lock()
	active:=w.active
	w.mu.Unlock()
	if active!=2{t.Fatal(active,tt.Texts())}
	deadline:=time.Now().Add(5*time.Second)
	for{
		w.mu.Lock()
		busy:=w.busy
		w.mu.Unlock()
		if !busy{break}
		if time.Now().After(deadline){t.Fatal("navigation did not finish")}
		time.Sleep(time.Millisecond)
	}
	tt.Frame();tt.Frame()
	if !tt.HasText("Sequence 2 / 3 · factor_selected · generation 0"){t.Fatal(tt.Texts())}
	waitV3Workspace(t,w.start(3))
	tt.Frame();tt.Frame()
	if w.view!=nil||!tt.HasText("Replay failed; geometry unavailable")||tt.HasText("Toggle Chan geometry"){t.Fatal(tt.Texts())}
	if w.start(4)!=nil||w.start(0)!=nil{t.Fatal("invalid sequence accepted")}
}
