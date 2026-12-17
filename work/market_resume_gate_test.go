package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"candle/market"
)

// Run the real reconciler against a controlled ChartFeed. Each vendor attempt
// blocks until explicitly released or canceled. Returning an error deliberately
// avoids the native UI event loop; these tests cover dispatch, not UI apply.
type resumeGateCall struct {
	kind string
	count int
	anchor int64
	low bool
	release chan struct{}
}
type resumeGateFeed struct {
	market.ChartFeed
	calls chan resumeGateCall
	low bool
}

func (f resumeGateFeed) WithChartLowPriority(low bool) market.ChartFeed {
	f.low = low
	return f
}
func (f resumeGateFeed) pull(ctx context.Context, kind string, count int, anchor int64) ([]market.Bar, error) {
	call := resumeGateCall{kind:kind, count:count, anchor:anchor, low:f.low, release:make(chan struct{})}
	select {
	case f.calls <- call:
	case <-ctx.Done(): return nil, ctx.Err()
	}
	select {
	case <-call.release: return nil, errors.New("fixture vendor failure")
	case <-ctx.Done(): return nil, ctx.Err()
	}
}
func (f resumeGateFeed) FreshKlines(ctx context.Context, _, _ string, count int) ([]market.Bar, error) {
	return f.pull(ctx,"latest",count,0)
}
func (f resumeGateFeed) FreshKlinesTo(ctx context.Context, _, _ string, anchor int64) ([]market.Bar, error) {
	return f.pull(ctx,"anchor",0,anchor)
}
func (f resumeGateFeed) FreshChartSeed(ctx context.Context, _, _ string, count int) ([]market.Bar, error) {
	return f.pull(ctx,"seed",count,0)
}

func startResumeGateWorker(t *testing.T, f *sharedFeed) (resumeGateFeed,func()) {
	t.Helper()
	ctx,cancel:=context.WithCancel(t.Context())
	lb:=resumeGateFeed{calls:make(chan resumeGateCall,8)}
	done:=make(chan struct{})
	a:=&application{}
	go func(){defer close(done);a.reconcileMarketBars(ctx,f,lb,"US:AAPL","1m")}()
	stop:=func(){
		cancel()
		select {
		case <-done:
		case <-time.After(5*time.Second):t.Error("reconciler did not exit after cancellation")
		}
	}
	t.Cleanup(stop)
	return lb,stop
}
func nextResumeGateCall(t *testing.T, lb resumeGateFeed, kind string, count int, anchor int64) resumeGateCall {
	t.Helper()
	select {
	case call:=<-lb.calls:
		if call.kind!=kind||call.count!=count||call.anchor!=anchor||call.low {
			t.Fatalf("unexpected vendor attempt: kind=%s count=%d anchor=%d low=%v",call.kind,call.count,call.anchor,call.low)
		}
		return call
	case <-time.After(5*time.Second):
		t.Fatal("missing vendor attempt")
	}
	return resumeGateCall{}
}
func newResumeGateSharedFeed() *sharedFeed {
	return &sharedFeed{recoverMarket:make(chan struct{},1),previewRecovery:make(chan struct{},1)}
}

func TestMarketResumeWorkerPreservesNewHardRepair(t *testing.T) {
	f:=newResumeGateSharedFeed()
	epoch:=f.beginMarketSource(market.ChartHub)
	// Multiple notices before dispatch are already merged by the existing
	// mailbox; a later loss/repair after dispatch must not disappear.
	f.noteDemandRecovery(market.DemandResume)
	f.noteDemandRecovery(market.DemandResume)
	lb,stop:=startResumeGateWorker(t,f)
	first:=nextResumeGateCall(t,lb,"latest",1000,0)
	f.noteDemandRecovery(market.DemandRepair)
	f.requireMarketAnchorAt(epoch,60_000)
	close(first.release)
	second:=nextResumeGateCall(t,lb,"anchor",0,60_000)
	// Cancel with a vendor call in flight. A failed request may not erase
	// the evidence demanding the next actual repair.
	stop()
	if epoch.recoveryAnchor.Load()!=60_000{t.Fatal("failed/canceled recovery erased anchor")}
	select {case <-lb.calls:t.Fatal("unexpected extra attempt");default:}
	_ = second
}

func TestMarketResumeWorkerPreservesDistinctPostDispatchIntent(t *testing.T) {
	f:=newResumeGateSharedFeed()
	f.beginMarketSource(market.ChartHub)
	f.noteDemandRecovery(market.DemandResume)
	lb,stop:=startResumeGateWorker(t,f)
	first:=nextResumeGateCall(t,lb,"latest",1000,0)
	f.noteDemandRecovery(market.DemandResume)
	close(first.release)
	// The first failed; a second notification admitted after dispatch
	// cannot be acknowledged by the first request.
	nextResumeGateCall(t,lb,"latest",1000,0)
	stop()
	select {case <-lb.calls:t.Fatal("unexpected extra attempt");default:}
}

func TestMarketResumeWorkerPendingSeedNotReplacedByFullRecovery(t *testing.T) {
	f:=newResumeGateSharedFeed()
	epoch:=f.beginMarketSource(market.ChartHub,true,true)
	f.noteDemandRecovery(market.DemandResume)
	lb,stop:=startResumeGateWorker(t,f)
	nextResumeGateCall(t,lb,"seed",200,0)
	stop()
	if !epoch.vendorSeedPending.Load(){t.Fatal("canceled seed falsely marked verified")}
}

func TestMarketResumeWorkerFallbackDoesNotCallHubFresh(t *testing.T) {
	for _,source:=range []market.ChartSource{market.ChartFallback,market.ChartSecondary}{
		f:=newResumeGateSharedFeed()
		f.beginMarketSource(source)
		f.noteDemandRecovery(market.DemandResume)
		f.previewRecovery<-struct{}{}
		lb,stop:=startResumeGateWorker(t,f)
		// Hold the fallback generation constant, drain both existing
		// mailboxes, then join before checking recorded vendor attempts.
		deadline:=time.NewTimer(5*time.Second)
		tick:=time.NewTicker(time.Millisecond)
		for len(f.recoverMarket)>0||len(f.previewRecovery)>0{
			select{
			case <-lb.calls:tick.Stop();deadline.Stop();t.Fatal("fallback called Hub Fresh")
			case <-deadline.C:tick.Stop();t.Fatal("fallback mailbox did not drain")
			case <-tick.C:
			}
		}
		tick.Stop();deadline.Stop()
		stop()
		select {case <-lb.calls:t.Fatal("fallback called Hub Fresh");default:}
	}
}

func TestMarketResumeWorkerPreviewRemainsIndependent(t *testing.T) {
	f:=newResumeGateSharedFeed()
	f.beginMarketSource(market.ChartHub)
	f.noteDemandRecovery(market.DemandResume)
	lb,stop:=startResumeGateWorker(t,f)
	first:=nextResumeGateCall(t,lb,"latest",1000,0)
	f.previewRecovery<-struct{}{}
	close(first.release)
	nextResumeGateCall(t,lb,"latest",5,0)
	stop()
}
