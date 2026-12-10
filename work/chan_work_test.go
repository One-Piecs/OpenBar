package main

import (
	"context"
	"testing"
)

func TestChanWorkFollowsCellAndReplayLifetime(t *testing.T) {
	a:=testApp()
	parent,cancel:=context.WithCancel(context.Background())
	defer cancel()
	a.ctx=parent
	first:=a.chanWorkContext()
	if first.Err()!=nil||a.chanWorkContext()!=first{t.Fatal("context not reused")}
	a.cancelChanWork()
	if first.Err()!=context.Canceled{t.Fatal("epoch did not cancel old work")}
	second:=a.chanWorkContext()
	if second==first||second.Err()!=nil{t.Fatal("new epoch not usable")}
	cancel()
	if second.Err()!=context.Canceled{t.Fatal("cell cancellation not propagated")}
	report:=buildChanValidationContext(second,nil,chanForecastContext{},"default",false,chanValidationHigherInput{})
	if report.Status!="cancelled"||len(report.Windows)!=0{t.Fatalf("cancelled validation returned a report: %+v",report)}
}
