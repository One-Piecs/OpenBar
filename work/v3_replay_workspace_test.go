package main

import (
	"context"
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
