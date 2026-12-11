package main

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"candle/chanlun"
	"candle/market"
)

func TestChanAdvancedLinkedCutoffAndPeerSnapshot(t *testing.T) {
	a,c,_,e,workers,_:=advancedReplayFixture(t,"5m",300_000)
	// Tests use a shared in-memory endpoint token, not live attestation.
	endpoint:=&market.ChartEndpointScope{}
	e.endpoint=endpoint
	ind:=&c.indicators[0]
	primary,why:=a.currentChanAdvancedRequest(ind.ID,nil)
	if primary==nil {t.Fatalf("primary: %s",why)}
	cut:=primary.key.AsOf
	if got:=chanAdvancedLinkedCutoff(primary,cut+60_000);got!=cut {t.Fatal("future cutoff")}
	if r,_:=chanAdvancedCurrentLinkedRequest(primary,cut);r!=primary {t.Fatal("current row duplicated")}
	if r,_:=chanAdvancedCurrentLinkedRequest(primary,primary.at[3]);r==nil||r.key.Count!=4||r.key.AsOf!=primary.at[3] {t.Fatal("historical primary prefix")}
	if r,_:=chanAdvancedCurrentLinkedRequest(primary,primary.at[1]);r!=nil {t.Fatal("insufficient prefix")}
	peer:=&cell{}
	peer.symbol,peer.interval=c.symbol,"1m"
	peer.bars=advancedListedRows(t)
	peer.stream=live
	f:=&sharedFeed{key:a.feedKey(peer.symbol,peer.interval),cells:[]*cell{peer}}
	peer.share=f
	a.feeds[f.key]=f
	pe:=f.beginMarketSource(market.ChartHub,true)
	pe.endpoint=endpoint
	pe.lastVendorAt=time.Now().UnixMilli()
	peer.marketSource=pe
	// Only first eight minute bars are sealed; ninth is forming at read.
	loaded:=peer.bars[8].T
	pe.vendorClosed.verify(peer.bars,loaded+15_000,60_000)
	// Clamp the common cutoff to the peer's actual modeled read boundary.
	a.cross.from,a.cross.t=c,loaded
	snap,why:=a.captureChanAdvancedPeer(primary,"1m")
	if snap==nil {t.Fatalf("peer unavailable: %s",why)}
	if snap.scope.LoadedAt!=loaded||len(snap.bars)!=8||snap.scope.PeerEpoch!=pe {t.Fatal("snapshot identity or forming row")}
	if !a.chanAdvancedPeerSnapshotCurrent(snap,primary) {t.Fatal("fresh peer rejected")}
	r,stale,why:=snap.request(loaded+60_000,primary.config)
	if r==nil||!stale||r.key.AsOf!=loaded||r.key.Scope.LoadedAt!=loaded||r.key.Count!=8 {t.Fatalf("LoadedAt leaked: %v %s",r,why)}
	h,_,why:=snap.request(peer.bars[4].T,primary.config)
	if h==nil||h.key.Count!=4||h.key==r.key {t.Fatalf("historical peer: %s",why)}
	// A future sealed correction/append cannot age the loaded window.
	peer.bars[8].V++
	pe.vendorClosed.correct(peer.bars[8:])
	if !a.chanAdvancedPeerSnapshotCurrent(snap,primary) {t.Fatal("future mutation contaminated snapshot")}
	again,_,_:=snap.request(loaded+60_000,primary.config)
	if again==nil||again.key!=r.key {t.Fatal("immutable window aged")}
	// An actual admitted revision must invalidate the previous key.
	peer.bars[1].V++
	pe.vendorClosed.correct(peer.bars[1:2])
	if a.chanAdvancedPeerSnapshotCurrent(snap,primary) {t.Fatal("old peer repair accepted")}
	fresh,why:=a.captureChanAdvancedPeer(primary,"1m")
	if fresh==nil {t.Fatalf("repaired peer: %s",why)}
	revised,_,_:=fresh.request(loaded,primary.config)
	if revised==nil||revised.key.Fingerprint==r.key.Fingerprint||snap.bars[1]==fresh.bars[1] {t.Fatal("peer volume fingerprint failed")}
	f.marketSource.Store(&marketSourceEpoch{})
	if a.chanAdvancedPeerSnapshotCurrent(fresh,primary) {t.Fatal("peer epoch switched")}
	if got,_:=a.captureChanAdvancedPeer(primary,"1m");got!=nil {t.Fatal("unapplied epoch admitted")}
	if len(*workers)!=0 {t.Fatal("snapshot preparation started worker or read")}
}

func TestChanAdvancedPeerSnapshotClippingAndBound(t *testing.T) {
	// Exercise the pure capture contract without pretending to have a
	// connected data provider. Different LoadedAt is a different row key.
	p,rows,at,cfg:=advancedStateFixture(t)
	s:=&chanAdvancedPeerSnapshot{scope:p,bars:slices.Clone(rows),at:slices.Clone(at)}
	s.scope.LoadedAt=at[2]
	first,stale,why:=s.request(at[2],cfg)
	if first==nil||stale {t.Fatalf("exact snapshot: %s",why)}
	second,stale,why:=s.request(at[2]+1,cfg)
	if second==nil||!stale||second.key!=first.key {t.Fatalf("stale snapshot aged: %s",why)}
	s.scope.LoadedAt++
	third,_,_:=s.request(at[2],cfg)
	if third==nil||third.key==first.key {t.Fatal("LoadedAt omitted from identity")}
}

// Offline actual application admission/refresh/consumer path. Fake
// scheduler deliberately separates compute from UI post; no data feed
// methods or network are invoked. A shared endpoint token is a fixture.
func advancedLinkedRuntimeFixture(t *testing.T, both bool) (*application,*cell,*series,*cell,*[]func(),*[]func()) {
	t.Helper()
	a,c,s,e,workers,posts:=advancedReplayFixture(t,"5m",300_000)
	endpoint:=&market.ChartEndpointScope{}
	e.endpoint=endpoint
	add:=func(period string,ms int64,n int)*cell{
		peer:=&cell{}
		peer.symbol,peer.interval,peer.stream=c.symbol,period,live
		peer.bars=make([]market.Bar,n)
		for i:=range peer.bars {
			b:=c.bars[0]; b.T+=int64(i)*ms;b.V+=float64(i);peer.bars[i]=b
		}
		f:=&sharedFeed{key:a.feedKey(peer.symbol,period),cells:[]*cell{peer}}
		peer.share=f;a.feeds[f.key]=f
		pe:=f.beginMarketSource(market.ChartHub,true)
		pe.endpoint=endpoint;pe.lastVendorAt=e.lastVendorAt;peer.marketSource=pe
		pe.vendorClosed.verify(peer.bars,c.bars[8].T+300_000+15_000,ms)
		a.cells=append(a.cells,peer)
		return peer
	}
	peer:=add("1m",60_000,46)
	if both {add("15m",900_000,4)
	} else {
		// No current-period or other loaded peer in this template.
		p:=append(slices.Clone(c.indicators[0].Params),3,13,9,0)
		c.indicators[0].Params=p
	}
	return a,c,s,peer,workers,posts
}

func TestChanAdvancedLinkedRuntimeIndependentAndCached(t *testing.T) {
	a,c,s,_,workers,posts:=advancedLinkedRuntimeFixture(t,true)
	ind:=&c.indicators[0]
	a.syncChanAdvanced(ind,s,a.chanClosedInput())
	if len(*workers)!=1 {t.Fatal("primary worker")}
	if got:=a.visibleChanAdvancedLinked(ind,s,"1m");got.result!=nil||len(*workers)!=1 {t.Fatal("consumer scheduled peer")}
	a.refreshChanAdvancedLinked(ind,s)
	if len(*workers)!=3 {t.Fatalf("expected primary and two peers, got %d",len(*workers))}
	a.refreshChanAdvancedLinked(ind,s)
	if len(*workers)!=3 {t.Fatal("duplicate refresh")}
	// Finish peers before primary; they cannot cancel or block it.
	(*workers)[1]();(*workers)[2]();(*posts)[0]();(*posts)[1]()
	one:=a.visibleChanAdvancedLinked(ind,s,"1m")
	fifteen:=a.visibleChanAdvancedLinked(ind,s,"15m")
	if one.result==nil||fifteen.result==nil||one.key.Scope.Interval!="1m"||fifteen.key.Scope.Interval!="15m" {t.Fatal("independent peer results")}
	if got:=a.visibleChanAdvancedLinked(ind,s,"5m");got.result!=nil||got.status!="loading" {t.Fatal("primary loading replaced")}
	(*workers)[0]();(*posts)[2]()
	primary,_,ok:=a.visibleChanAdvanced(ind,s)
	if got:=a.visibleChanAdvancedLinked(ind,s,"5m");!ok||got.result!=primary {t.Fatal("primary result not reused")}
	// Backward crosshair: no implicit computation, no later row visible.
	a.cross.from,a.cross.t=c,c.bars[5].T+300_000
	if got:=a.visibleChanAdvancedLinked(ind,s,"1m");got.result!=nil||len(*workers)!=3 {t.Fatal("later peer shown or implicit compute")}
	a.refreshChanAdvancedLinked(ind,s)
	// 15m now has only two closed bars; current 5m historical prefix and
	// 1m are the two new independent jobs.
	if len(*workers)!=5 {t.Fatalf("historical refresh: %d",len(*workers))}
	(*workers)[3]();(*workers)[4]();(*posts)[3]();(*posts)[4]()
	past:=a.visibleChanAdvancedLinked(ind,s,"1m")
	historical:=a.visibleChanAdvancedLinked(ind,s,"5m")
	if past.result==nil||historical.result==nil||historical.result==primary||past.key.AsOf>a.cross.t||historical.key.AsOf>a.cross.t {t.Fatal("historical cutoff")}
	req:=a.chanAdvancedLinkedPrimary(s,ind.ID)
	raw,why:=chanAdvancedCurrentLinkedRequest(req,a.cross.t)
	if raw==nil {t.Fatal(why)}
	cold,err:=chanlun.AnalyzeAdvanced(raw.bars,raw.at,raw.config)
	if err!=nil||!reflect.DeepEqual(*historical.result,cold) {t.Fatal("historical primary differs from cold prefix")}
	a.cross.t=0
	if got:=a.visibleChanAdvancedLinked(ind,s,"1m");got.result!=one.result||got.key!=one.key {t.Fatal("full cutoff cache miss")}
	if got:=a.visibleChanAdvancedLinked(ind,s,"5m");got.result!=primary {t.Fatal("current row not reused")}
	a.cross.t=c.bars[5].T+300_000
	if got:=a.visibleChanAdvancedLinked(ind,s,"1m");got.result!=past.result||got.key!=past.key {t.Fatal("past cutoff cache miss")}
	a.refreshChanAdvancedLinked(ind,s)
	if len(*workers)!=5 {t.Fatal("cache hit spawned")}
}

func TestChanAdvancedLinkedRuntimeCoalescingAndEviction(t *testing.T) {
	a,c,s,_,workers,posts:=advancedLinkedRuntimeFixture(t,false)
	ind:=&c.indicators[0]
	a.refreshChanAdvancedLinked(ind,s)
	if len(*workers)!=1 {t.Fatal("one loaded peer expected")}
	(*workers)[0]() // completed compute, delayed UI post
	a.cross.from=c
	for i:=0;i<30;i++ {
		a.cross.t=c.bars[3].T+int64(i%3)*60_000
		a.refreshChanAdvancedLinked(ind,s)
	}
	lastCut:=a.cross.t
	if len(*workers)!=1 {t.Fatal("queued work grew")}
	(*posts)[0]()
	if len(*workers)!=2||a.visibleChanAdvancedLinked(ind,s,"1m").result!=nil {t.Fatal("obsolete completion published or latest not started")}
	(*workers)[1]();(*posts)[1]()
	got:=a.visibleChanAdvancedLinked(ind,s,"1m")
	if got.result==nil||got.key.Scope.LinkedCutoff!=lastCut||got.key.AsOf>lastCut {t.Fatal("latest pending lost")}
	// Four further distinct completed cutoffs evict the oldest entry.
	for i:=0;i<4;i++ {
		a.cross.t=c.bars[4].T+int64(i)*60_000
		n,m:=len(*workers),len(*posts)
		a.refreshChanAdvancedLinked(ind,s)
		if len(*workers)!=n+1 {t.Fatal("distinct key not scheduled")}
		(*workers)[n]();(*posts)[m]()
		if a.visibleChanAdvancedLinked(ind,s,"1m").result==nil {t.Fatal("missing completed row")}
	}
	n:=len(*workers)
	a.cross.t=lastCut
	if a.visibleChanAdvancedLinked(ind,s,"1m").result!=nil||len(*workers)!=n {t.Fatal("evicted row retained or scheduled by read")}
	a.refreshChanAdvancedLinked(ind,s)
	if len(*workers)!=n+1 {t.Fatal("evicted key failed to recompute")}
}

func TestChanAdvancedLinkedRuntimeLateInvalidation(t *testing.T) {
	for _,name:=range []string{"template","peer epoch","primary epoch","peer revision","peer removed","peer endpoint","cell cancel","indicator delete","Replay enter","Replay exit","algorithm","Legacy","cell removed"} {
		t.Run(name,func(t *testing.T){
			a,c,s,peer,workers,posts:=advancedLinkedRuntimeFixture(t,false)
			ind:=&c.indicators[0]
			if name=="Replay exit" {
				c.replay=replayState{active:true,full:slices.Clone(c.bars),cut:7}
				c.bars=slices.Clone(c.bars[:8])
			}
			a.refreshChanAdvancedLinked(ind,s)
			if len(*workers)!=1 {t.Fatal("initial peer worker")}
			(*workers)[0]()
			id:=ind.ID
			switch name {
			case "template":ind.Params[chanParamLinkedTemplate]=1
			case "peer epoch":peer.share.marketSource.Store(&marketSourceEpoch{})
			case "primary epoch":c.share.marketSource.Store(&marketSourceEpoch{})
			case "peer revision":peer.bars[1].V++;peer.marketSource.vendorClosed.correct(peer.bars[1:2])
			case "peer removed":delete(a.feeds,peer.share.key)
			case "peer endpoint":peer.marketSource.endpoint=&market.ChartEndpointScope{}
			case "cell cancel":a.cancelChanWork()
			case "indicator delete":a.opening=true;a.deleteIndicator(id)
			case "Replay enter":a.cutAt(5)
			case "Replay exit":a.exitReplay()
			case "algorithm":ind.Params[chanParamMomentum]=1
			case "Legacy":ind.Params[chanParamEngine]=0
			case "cell removed":a.cells=[]*cell{peer};a.active=0;a.cell=peer
			}
			// UI reads and delayed post are the real consumption boundary.
			if a.visibleChanAdvancedLinked(ind,s,"1m").result!=nil {t.Fatal("stale row before callback")}
			(*posts)[0]()
			if a.visibleChanAdvancedLinked(ind,s,"1m").result!=nil||len(*workers)!=1 {t.Fatal("old result resurrected")}
		})
	}
}

func TestChanAdvancedLinkedRuntimeRepairAndSnapshotReuse(t *testing.T) {
	a,c,s,peer,workers,posts:=advancedLinkedRuntimeFixture(t,false)
	ind:=&c.indicators[0]
	a.cross.from,a.cross.t=c,c.bars[4].T
	a.refreshChanAdvancedLinked(ind,s)
	(*workers)[0]();(*posts)[0]()
	old:=a.visibleChanAdvancedLinked(ind,s,"1m")
	if old.result==nil {t.Fatal("initial row")}
	// Move beyond initial LoadedAt; manually capture a wider sealed window.
	a.cross.t=0
	if a.visibleChanAdvancedLinked(ind,s,"1m").result!=nil {t.Fatal("different common cutoff showed previous result")}
	a.refreshChanAdvancedLinked(ind,s)
	(*workers)[1]();(*posts)[1]()
	fresh:=a.visibleChanAdvancedLinked(ind,s,"1m")
	if fresh.result==nil||fresh.key.Scope.LoadedAt<=old.key.Scope.LoadedAt {t.Fatal("refresh did not widen snapshot")}
	a.cross.t=c.bars[4].T
	if got:=a.visibleChanAdvancedLinked(ind,s,"1m");got.result!=old.result||got.key!=old.key {t.Fatal("old exact cache lost after wider capture")}
	peer.bars[1].V++
	peer.marketSource.vendorClosed.correct(peer.bars[1:2])
	if a.visibleChanAdvancedLinked(ind,s,"1m").result!=nil {t.Fatal("revised cached peer visible")}
	a.refreshChanAdvancedLinked(ind,s)
	if len(*workers)!=3 {t.Fatal("repair did not request calculation")}
	(*workers)[2]();(*posts)[2]()
	got:=a.visibleChanAdvancedLinked(ind,s,"1m")
	if got.result==nil||got.key.Fingerprint==old.key.Fingerprint {t.Fatal("repaired result missing")}
}

func TestChanAdvancedLinkedRuntimeReplayCutoffCache(t *testing.T) {
	a,c,s,_,workers,posts:=advancedLinkedRuntimeFixture(t,false)
	ind:=&c.indicators[0]
	a.cutAt(6)
	a.refreshChanAdvancedLinked(ind,s)
	if len(*workers)!=1 {t.Fatal("Replay refresh")}
	(*workers)[0]();(*posts)[0]()
	before:=a.visibleChanAdvancedLinked(ind,s,"1m")
	if before.result==nil||!before.key.Scope.Replay {t.Fatal("Replay row")}
	if !a.replayStep(1) {t.Fatal("Replay forward")}
	if a.visibleChanAdvancedLinked(ind,s,"1m").result!=nil||len(*workers)!=1 {t.Fatal("old cursor displayed or automatic work")}
	a.refreshChanAdvancedLinked(ind,s)
	(*workers)[1]();(*posts)[1]()
	after:=a.visibleChanAdvancedLinked(ind,s,"1m")
	if after.result==nil||after.key==before.key||after.key.AsOf<=before.key.AsOf {t.Fatal("forward row")}
	if !a.replayStep(-1) {t.Fatal("Replay backward")}
	if got:=a.visibleChanAdvancedLinked(ind,s,"1m");got.result!=before.result||got.key!=before.key {t.Fatal("Replay cache miss")}
	a.refreshChanAdvancedLinked(ind,s)
	if len(*workers)!=2 {t.Fatal("Replay cache hit spawned")}
	a.exitReplay()
	if a.visibleChanAdvancedLinked(ind,s,"1m").result!=nil {t.Fatal("Replay cache leaked live")}
}

func TestChanAdvancedLinkedRuntimeStaleCursorIdentity(t *testing.T) {
	a,c,s,peer,workers,posts:=advancedLinkedRuntimeFixture(t,false)
	ind:=&c.indicators[0]
	// A lagging but still healthy peer has a lower proven LoadedAt.
	peer.marketSource.lastVendorAt-=60_000
	a.refreshChanAdvancedLinked(ind,s)
	if len(*workers)!=1 {t.Fatal("lagging peer refresh")}
	(*workers)[0]();(*posts)[0]()
	first:=a.visibleChanAdvancedLinked(ind,s,"1m")
	if first.result==nil||!first.stale||first.key.Scope.LoadedAt>=first.key.Scope.LinkedCutoff||
		first.key.AsOf>first.key.Scope.LoadedAt {t.Fatal("stale peer unlabeled or future bar")}
	a.cross.from,a.cross.t=c,first.key.Scope.LinkedCutoff-30_000
	if a.visibleChanAdvancedLinked(ind,s,"1m").result!=nil {t.Fatal("different stale cursor reused wrong key")}
	a.refreshChanAdvancedLinked(ind,s)
	if len(*workers)!=2 {t.Fatal("distinct common cutoff not scheduled")}
	(*workers)[1]();(*posts)[1]()
	second:=a.visibleChanAdvancedLinked(ind,s,"1m")
	if second.result==nil||!second.stale||second.key==first.key||second.key.Fingerprint!=first.key.Fingerprint||
		second.key.Scope.Cutoff!=first.key.Scope.Cutoff||second.key.AsOf!=first.key.AsOf {t.Fatal("clipped cutoff identity")}
	a.cross.t=0
	if got:=a.visibleChanAdvancedLinked(ind,s,"1m");got.key!=first.key||got.result!=first.result {t.Fatal("stale exact cache lost")}
	a.refreshChanAdvancedLinked(ind,s)
	if len(*workers)!=2 {t.Fatal("stale same full key spawned again")}
}

func TestChanAdvancedLinkedRuntimeTemplateABA(t *testing.T) {
	a,c,s,_,workers,posts:=advancedLinkedRuntimeFixture(t,false)
	ind:=&c.indicators[0]
	a.refreshChanAdvancedLinked(ind,s)
	(*workers)[0]()
	for i:=0;i<30;i++ {
		ind.Params[chanParamLinkedTemplate]=1
		if a.visibleChanAdvancedLinked(ind,s,"1m").result!=nil {t.Fatal("removed period visible")}
		a.refreshChanAdvancedLinked(ind,s)
		ind.Params[chanParamLinkedTemplate]=3
		a.refreshChanAdvancedLinked(ind,s)
	}
	if len(*workers)!=1 {t.Fatal("template ABA created concurrent same-period jobs")}
	(*posts)[0]()
	if len(*workers)!=2||a.visibleChanAdvancedLinked(ind,s,"1m").result!=nil {t.Fatal("old callback stole latest pending")}
	(*workers)[1]();(*posts)[1]()
	if a.visibleChanAdvancedLinked(ind,s,"1m").result==nil {t.Fatal("latest template did not finish")}
	ind.Params[chanParamLinkedTemplate]=1
	if a.visibleChanAdvancedLinked(ind,s,"1m").result!=nil {t.Fatal("removed cache visible")}
	ind.Params[chanParamLinkedTemplate]=3
	if a.visibleChanAdvancedLinked(ind,s,"1m").result!=nil {t.Fatal("old template cache resurrected")}
	a.refreshChanAdvancedLinked(ind,s)
	if len(*workers)!=3 {t.Fatal("new template not refreshed")}
}
