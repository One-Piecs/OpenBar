package main

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"candle/market"
	"github.com/egoist/mygo/ui"
)

func v3WorkspaceFixture()v3NativeFrame{
	bars:=make([]market.Bar,60)
	for i:=range bars{bars[i]=market.Bar{T:int64(i+1)*60000,O:10,H:12,L:9,C:11,V:1}}
	return v3NativeFrame{Report:v3NativeReport{Version:2,Mode:"current_retrospective_geometry_only",Coverage:"unknown",BarCount:len(bars)},Bars:bars}
}

func waitV3Workspace(t *testing.T,done <-chan struct{}){
	t.Helper()
	if done==nil{t.Fatal("worker not started")}
	select{case <-done:case <-time.After(5*time.Second):t.Fatal("worker did not finish")}
}

func TestV3WorkspaceRefreshFailureClearsFrame(t *testing.T){
	var calls atomic.Int32
	w:=newV3Workspace(func(context.Context,bool)(v3NativeFrame,error){
		if calls.Add(1)==1{return v3WorkspaceFixture(),nil}
		return v3NativeFrame{},errors.New("synthetic failure")
	},false,5*time.Second,0)
	defer w.close()
	waitV3Workspace(t,w.start(1))
	if w.view==nil||w.completed!=1{t.Fatal("missing initial frame")}
	tt:=ui.NewTester(w.render,1120,800)
	tt.Frame();tt.Frame()
	if !tt.HasText("V3 Research Workspace")||!tt.HasText("2 / 2"){t.Fatal(tt.Texts())}
	click(t,tt,"Previous page")
	if !tt.HasText("1 / 2"){t.Fatal(tt.Texts())}
	waitV3Workspace(t,w.start(1))
	tt.Frame();tt.Frame()
	if w.view!=nil||tt.HasText("1 / 2")||!tt.HasText("Refresh failed; analysis unavailable"){t.Fatal(tt.Texts())}
}

func TestV3WorkspaceStopRejectsLateFrame(t *testing.T){
	entered,release:=make(chan struct{}),make(chan struct{})
	w:=newV3Workspace(func(ctx context.Context,replace bool)(v3NativeFrame,error){
		close(entered)
		<-release
		return v3WorkspaceFixture(),nil
	},true,5*time.Second,2)
	defer w.close()
	done:=w.start(2)
	select{case <-entered:case <-time.After(5*time.Second):t.Fatal("not entered")}
	if w.start(1)!=nil{t.Fatal("overlapping refresh")}
	w.stop()
	close(release)
	waitV3Workspace(t,done)
	if w.view!=nil||w.busy||w.completed!=0||w.replace{t.Fatal("cancelled worker published")}
	w.close()
	if w.start(1)!=nil{t.Fatal("closed window started work")}
}

func TestV3WorkspaceStopDuringAutoDelay(t *testing.T){
	var calls atomic.Int32
	published:=make(chan struct{},1)
	w:=newV3Workspace(func(context.Context,bool)(v3NativeFrame,error){
		calls.Add(1)
		return v3WorkspaceFixture(),nil
	},false,time.Minute,3)
	defer w.close()
	w.notify=func(){
		w.mu.Lock()
		ready:=w.view!=nil
		w.mu.Unlock()
		if ready{select{case published<-struct{}{}:default:}}
	}
	done:=w.start(3)
	select{case <-published:case <-time.After(5*time.Second):t.Fatal("no initial publication")}
	w.stop()
	waitV3Workspace(t,done)
	if calls.Load()!=1||w.view!=nil||w.completed!=1||w.busy{t.Fatal("auto delay not cancelled",calls.Load())}
}

func TestV3WorkspaceWaitsForCancelledOwnerWorker(t *testing.T){
	entered,release:=make(chan struct{}),make(chan struct{})
	w:=newV3Workspace(func(ctx context.Context,replace bool)(v3NativeFrame,error){
		close(entered)
		<-release
		return v3WorkspaceFixture(),nil
	},false,5*time.Second,0)
	done:=w.start(1)
	select{case <-entered:case <-time.After(5*time.Second):t.Fatal("not entered")}
	w.close()
	joined:=make(chan struct{})
	go func(){w.wait();close(joined)}()
	select{case <-joined:t.Fatal("owner worker released early");default:}
	close(release)
	waitV3Workspace(t,done)
	waitV3Workspace(t,joined)
	if w.view!=nil||w.busy{t.Fatal("late publication")}
}
