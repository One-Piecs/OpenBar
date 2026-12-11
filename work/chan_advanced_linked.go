package main

import (
	"slices"
	"sort"
	"time"

	"candle/chanlun"
	"candle/market"
)

const chanAdvancedPeerLimit = 800

// An immutable, manually captured peer window, separate from Legacy linked
// state and primary series. No live worker or history read is started here.
type chanAdvancedPeerSnapshot struct {
	scope chanAdvancedScope
	bars []market.Bar
	at []int64
}

// Use the primary's proven AsOf, not a future close or a wall-clock label.
// The crosshair opening time is deliberately a conservative upper bound.
func chanAdvancedLinkedCutoff(primary *chanAdvancedRequest, crosshair int64) int64 {
	if primary == nil || !primary.runtime { return 0 }
	cut := min(primary.key.AsOf, primary.key.Scope.Cutoff)
	if crosshair > 0 { cut = min(cut,crosshair) }
	return cut
}

func (a *application) currentChanAdvancedLinkedCutoff(primary *chanAdvancedRequest) int64 {
	if primary == nil { return 0 }
	var cross int64
	if a.cross.from != nil && a.cross.from.symbol == primary.key.Scope.Symbol {
		cross = a.cross.t
	}
	return chanAdvancedLinkedCutoff(primary,cross)
}

// Current period is not a second peer observation. Reuse the primary
// request verbatim at its current cutoff; a past crosshair gets an
// independent historical prefix, never a current result relabelled as past.
func chanAdvancedCurrentLinkedRequest(primary *chanAdvancedRequest, cutoff int64) (*chanAdvancedRequest,string) {
	if primary == nil || cutoff <= 0 { return nil,"no trusted current cutoff" }
	cut := chanAdvancedLinkedCutoff(primary,cutoff)
	n := sort.Search(len(primary.at),func(i int)bool{return primary.at[i]>cut})
	if n < 3 { return nil,"insufficient historical prefix" }
	if n==len(primary.at) && cut==primary.key.AsOf { return primary,"" }
	scope := primary.key.Scope
	scope.Cutoff = cut
	r,err := newChanAdvancedRequest(scope,primary.bars[:n],primary.at[:n],primary.config)
	if err!=nil { return nil,err.Error() }
	return r,""
}

func chanAdvancedPeerHealthy(peer *cell, f *sharedFeed, e *marketSourceEpoch, now int64) bool {
	return peer!=nil && f!=nil && e!=nil && peer.share==f && peer.marketSource==e &&
		f.marketSource.Load()==e && e.source==market.ChartHub && e.endpointCurrent() &&
		e.vendorOHLCV && !e.vendorSeedPending.Load() && e.lastVendorAt>0 &&
		!peer.loading && peer.err=="" && peer.stream!=reconnecting && !peer.replay.active &&
		(peer.ctx==nil||peer.ctx.Err()==nil) &&
		e.recoveryAnchor.Load()==0 && !e.integrity.uncertain() &&
		!e.candles.overdue(now) && !e.vendorStale(now)
}

// Capture the already-loaded shared-feed window with its actual origin
// token. existingBarsSnapshot returns rows only and cannot attest each
// row's exact seal or bind the selected peer to that proof. Reuse the same
// existing feed/cell registry, without calling any data provider.
func (a *application) captureChanAdvancedPeer(primary *chanAdvancedRequest, period string) (*chanAdvancedPeerSnapshot,string) {
	if primary==nil || !primary.runtime || primary.key.Scope.Cell!=a.cell {
		return nil,"no current primary request"
	}
	current,_:=a.currentChanAdvancedRequest(primary.key.Scope.IndicatorID,primary)
	if current==nil || current.key!=primary.key { return nil,"primary changed" }
	p:=primary.key.Scope
	if period==p.Interval || !slices.Contains(chanAdvancedLinkedPeriods[:],period) {
		return nil,"unsupported peer period"
	}
	iv,ok:=market.ParseInterval(period)
	if !ok||!iv.Intraday()||p.Epoch==nil||p.Epoch.endpoint==nil||
		marketAnalysisAdjustment(a,p.Symbol,period)!=p.Adjustment {
		return nil,"unverified peer source or adjustment"
	}
	cut:=a.currentChanAdvancedLinkedCutoff(primary)
	if cut<=0 { return nil,"no trusted linked cutoff" }
	f:=a.feeds[a.feedKey(p.Symbol,period)]
	if f==nil { return nil,"no loaded peer feed" }
	now:=time.Now().UnixMilli()
	for _,peer:=range f.cells {
		if peer==nil||peer.symbol!=p.Symbol||peer.interval!=period {continue}
		e:=peer.marketSource
		if !chanAdvancedPeerHealthy(peer,f,e,now)||e.endpoint==nil||!p.Epoch.endpoint.Same(e.endpoint) {continue}
		scope:=p
		scope.Interval=period
		scope.PeerCell,scope.PeerEpoch,scope.PeerGeneration=peer,e,peer.gen
		scope.Provenance="vendor-exact-seal/linked-snapshot"
		scope.LoadedAt=min(cut,min(now+a.clock,e.lastVendorAt+a.clock)-15_000)
		scope.Cutoff=scope.LoadedAt
		b,at,offset,why:=chanAdvancedVerifiedSuffix(scope,peer.bars,scope.LoadedAt,e.vendorClosed.MatchesSealed)
		if len(b)==0 {continue}
		if trim:=max(0,len(b)-chanAdvancedPeerLimit);trim>0 {
			b,at,offset=b[trim:],at[trim:],offset+trim
			if why=="" {why="peer window limited"}
		}
		scope.Offset,scope.DegradedReason=offset,why
		return &chanAdvancedPeerSnapshot{scope:scope,bars:slices.Clone(b),at:slices.Clone(at)},""
	}
	return nil,"no trusted sealed peer window"
}

// A snapshot never ages into a newer closed candle. Its own LoadedAt
// and the current common cutoff both participate in the row key. The
// caller must label a loaded historical window stale when cutoff advances.
func (s *chanAdvancedPeerSnapshot) request(cutoff int64, cfg chanlun.AdvancedConfig) (*chanAdvancedRequest,bool,string) {
	if s==nil||cutoff<=0||s.scope.LoadedAt<=0 {return nil,false,"no loaded peer snapshot"}
	scope:=s.scope
	scope.Cutoff=min(cutoff,scope.LoadedAt)
	stale:=cutoff>scope.LoadedAt
	n:=sort.Search(len(s.at),func(i int)bool{return s.at[i]>scope.Cutoff})
	if n<3 {return nil,stale,"insufficient historical peer prefix"}
	r,err:=newChanAdvancedRequest(scope,s.bars[:n],s.at[:n],cfg)
	if err!=nil {return nil,stale,err.Error()}
	return r,stale,""
}

// Check the selected peer origin and immutable admitted rows again before
// future cache publication/display. A repair, insertion, source transition
// or destroyed peer invalidates its old row; a future append alone does not.
func (a *application) chanAdvancedPeerSnapshotCurrent(s *chanAdvancedPeerSnapshot, primary *chanAdvancedRequest) bool {
	if s==nil||primary==nil||!primary.runtime||a.cell!=primary.key.Scope.Cell {return false}
	p,q:=primary.key.Scope,s.scope
	if p.Cell!=q.Cell||p.IndicatorID!=q.IndicatorID||p.Generation!=q.Generation||
		p.ReplayGeneration!=q.ReplayGeneration||p.Replay!=q.Replay||p.Epoch!=q.Epoch||
		p.Symbol!=q.Symbol||p.Scope!=q.Scope||p.Source!=q.Source||p.Session!=q.Session||
		p.Adjustment!=q.Adjustment||p.Epoch==nil||p.Epoch.endpoint==nil {return false}
	peer,e:=q.PeerCell,q.PeerEpoch
	f:=a.feeds[a.feedKey(p.Symbol,q.Interval)]
	if !chanAdvancedPeerHealthy(peer,f,e,time.Now().UnixMilli())||
		!slices.Contains(f.cells,peer)||peer.gen!=q.PeerGeneration||
		peer.symbol!=q.Symbol||peer.interval!=q.Interval||
		e.endpoint==nil||!p.Epoch.endpoint.Same(e.endpoint)||
		marketAnalysisAdjustment(a,p.Symbol,q.Interval)!=q.Adjustment {return false}
	b,at,offset,why:=chanAdvancedVerifiedSuffix(q,peer.bars,q.LoadedAt,e.vendorClosed.MatchesSealed)
	if trim:=max(0,len(b)-chanAdvancedPeerLimit);trim>0 {
		b,at,offset=b[trim:],at[trim:],offset+trim
		if why=="" {why="peer window limited"}
	}
	return offset==q.Offset&&why==q.DegradedReason&&slices.Equal(b,s.bars)&&slices.Equal(at,s.at)
}
