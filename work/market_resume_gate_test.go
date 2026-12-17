package main

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"candle/market"
)

// Run the real reconciler against a controlled ChartFeed. Each vendor attempt
// blocks until explicitly released or canceled. Returning an error deliberately
// avoids the native UI event loop for dispatch-only cases. Successful replies
// can be delivered through a controlled application model callback.
type resumeGateCall struct {
	kind string
	count int
	anchor int64
	low bool
	release chan struct{}
	rows chan []market.Bar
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
	call := resumeGateCall{kind:kind, count:count, anchor:anchor, low:f.low, release:make(chan struct{}), rows:make(chan []market.Bar,1)}
	select {
	case f.calls <- call:
	case <-ctx.Done(): return nil, ctx.Err()
	}
	select {
	case <-call.release: return nil, errors.New("fixture vendor failure")
	case rows:=<-call.rows:return rows,nil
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
	return startResumeGateWorkerForApp(t,f,&application{})
}

func startResumeGateWorkerForApp(t *testing.T, f *sharedFeed, a *application) (resumeGateFeed,func()) {
	t.Helper()
	ctx,cancel:=context.WithCancel(t.Context())
	lb:=resumeGateFeed{calls:make(chan resumeGateCall,8)}
	done:=make(chan struct{})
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


// These fixtures exercise the actual UI-model application closure, not a
// reimplementation of its merge or integrity rules. All model mutation is
// on the test goroutine; the worker can only enqueue a closure.
func TestMarketResumeWorkerAppliesRecoveryEvidence(t *testing.T) {
	for _,name:=range []string{"exact-closed-gap","newer-integrity","newer-push","source-replaced","disjoint","canceled-before-apply"}{
		t.Run(name,func(t *testing.T){
			a:=testApp()
			a.set.HubOff=false
			a.open("US:AAPL","1m")
			a.set.Chart.Type="candle"
			f:=a.share
			// testApp uses the offline spawn policy. Give this test a
			// private mailbox and control just this recovery worker.
			f.recoverMarket=make(chan struct{},1)
			f.previewRecovery=make(chan struct{},1)
			epoch:=f.beginMarketSource(market.ChartHub)
			a.cell.marketSource=epoch
			a.feedPage=nil
			a.replay=replayState{}
			a.loading=false
			bar:=func(at int64,c float64)market.Bar{
				return market.Bar{T:at,O:100,H:110,L:90,C:c,V:20,Session:"Intraday"}
			}
			// All bars are well in the past; no wall-clock/session
			// boundary can change the exact closed-row verification.
			at:=time.Date(2026,12,9,15,0,0,0,time.UTC).UnixMilli()
			b0,b1,b2:=bar(at,100),bar(at+60_000,101),bar(at+120_000,102)
			before:=[]market.Bar{b0,b2}
			a.bars=slices.Clone(before)
			notice:=market.CandleIntegrityNotice{Times:[]int64{b1.T}}
			epoch.integrity.note(notice)
			queued:=make(chan func(),8)
			a.postModel=func(fn func()){queued<-fn}
			f.noteDemandRecovery(market.DemandResume)
			lb,stop:=startResumeGateWorkerForApp(t,f,a)
			call:=nextResumeGateCall(t,lb,"latest",1000,0)
			rows:=[]market.Bar{b0,b1,b2}
			if name=="disjoint"{rows=[]market.Bar{bar(at+600_000,104)}}
			call.rows<-rows
			var apply func()
			select{
			case apply=<-queued:
			case <-time.After(5*time.Second):t.Fatal("successful response did not reach UI mailbox")
			}
			if !epoch.integrity.uncertain()||!slices.Equal(a.bars,before){
				t.Fatal("network completion mutated UI or cleared integrity before apply")
			}
			switch name {
			case "newer-integrity":
				epoch.integrity.note(notice)
			case "newer-push":
				// Existing revision fence must reject this snapshot's
				// b1 even though the retained series now has that row.
				epoch.watermark.mark(b1.T)
				a.bars=[]market.Bar{b0,bar(b1.T,108),b2}
			case "source-replaced":
				f.beginMarketSource(market.ChartFallback)
				next:=f.beginMarketSource(market.ChartHub)
				a.cell.marketSource=next
				next.integrity.note(notice)
				next.recoveryAnchor.Store(b1.T)
			case "canceled-before-apply":
				stop()
			}
			apply()
			switch name{
			case "exact-closed-gap":
				if epoch.integrity.uncertain()||!slices.Equal(a.bars,rows){t.Fatal("exact closed gap not repaired",a.bars)}
			case "newer-integrity":
				if !epoch.integrity.uncertain()||!slices.Equal(a.bars,rows){t.Fatal("older cut cleared newer integrity notice or lost merge")}
			case "newer-push":
				want:=[]market.Bar{b0,bar(b1.T,108),b2}
				if !epoch.integrity.uncertain()||!slices.Equal(a.bars,want){t.Fatal("snapshot overwrote concurrent push or cleared unverified row",a.bars)}
			case "source-replaced":
				next:=f.marketSource.Load()
				if !epoch.integrity.uncertain()||!next.integrity.uncertain()||next.recoveryAnchor.Load()!=b1.T||!slices.Equal(a.bars,before){t.Fatal("retired generation mutated replacement")}
			case "disjoint":
				if !epoch.integrity.uncertain()||epoch.recoveryAnchor.Load()!=b2.T||!slices.Equal(a.bars,before){t.Fatal("disjoint response did not preserve repair evidence")}
			case "canceled-before-apply":
				if !epoch.integrity.uncertain()||!slices.Equal(a.bars,before){t.Fatal("canceled queued callback mutated model")}
			}
			stop()
		})
	}
}
