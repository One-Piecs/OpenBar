package main

import (
	"context"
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

const chanAdvancedLinkedCacheLimit = 4

// The owner excludes the moving cutoff and prefix, which belong to each
// row key. A template/config/source/lifetime change invalidates all rows.
type chanAdvancedLinkedOwner struct {
	scope chanAdvancedScope
	identity chanlun.AlgorithmIdentity
	periods [3]string
	template float64
}

type chanAdvancedLinkedEntry struct {
	key chanAdvancedKey
	snapshot *chanAdvancedPeerSnapshot // nil for historical primary
	result *chanlun.AdvancedResult
}

type chanAdvancedLinkedSlot struct {
	work chanAdvancedState
	latest, desiredSnapshot *chanAdvancedPeerSnapshot
	cache []chanAdvancedLinkedEntry
}

type chanAdvancedLinkedState struct {
	owner chanAdvancedLinkedOwner
	valid bool
	primary *chanAdvancedRequest
	slots map[string]*chanAdvancedLinkedSlot
}

// Only existing slots are invalidated. Retain the active slot until its
// actual worker exits, even across rapid template A/B/A or cell reuse.
func (slot *chanAdvancedLinkedSlot) invalidate(reason string) {
	slot.work.invalidate(reason)
	slot.latest, slot.desiredSnapshot = nil, nil
	slot.cache = nil
}

func (s *chanAdvancedLinkedState) invalidate(reason string) {
	s.valid=false
	s.primary=nil
	for period, slot := range s.slots {
		slot.invalidate(reason)
		if slot.work.active==nil { delete(s.slots,period) }
	}
}

func (a *application) chanAdvancedLinkedContext(s *series, id int64, primary *chanAdvancedRequest) (chanAdvancedLinkedOwner,int64,bool) {
	if s==nil || s.chanSeriesState==nil || primary==nil || !primary.runtime ||
		primary.key.Scope.Cell!=a.cell || primary.key.Scope.IndicatorID!=id ||
		!a.chanAdvancedContextCurrent(s,primary.key) {
		return chanAdvancedLinkedOwner{},0,false
	}
	for i:=range a.indicators {
		ind:=&a.indicators[i]
		if ind.ID!=id||ind.Kind!="chan" {continue}
		periods,ok:=chanAdvancedLinkedTemplate(ind.Params)
		if !ok {return chanAdvancedLinkedOwner{},0,false}
		var template float64
		if len(ind.Params)>chanParamLinkedTemplate {template=ind.Params[chanParamLinkedTemplate]}
		scope:=primary.key.Scope
		scope.Cutoff,scope.Offset,scope.DegradedReason=0,0,""
		return chanAdvancedLinkedOwner{scope:scope,identity:primary.key.Identity,periods:periods,template:template},
			a.currentChanAdvancedLinkedCutoff(primary),true
	}
	return chanAdvancedLinkedOwner{},0,false
}

// The same historical prefix can be shortened/extended without clearing
// its cache. Corrections, prepend/truncation and changed availability
// invalidate historical-primary entries rather than reusing old results.
func chanAdvancedLinkedPrefixCompatible(a,b *chanAdvancedRequest) bool {
	if a==nil||b==nil {return true}
	n:=min(len(a.bars),len(b.bars))
	return a.key.Scope.Offset==b.key.Scope.Offset && slices.Equal(a.bars[:n],b.bars[:n]) && slices.Equal(a.at[:n],b.at[:n])
}

func chanAdvancedLinkedRequest(primary *chanAdvancedRequest, period string, cut int64, snap *chanAdvancedPeerSnapshot) (*chanAdvancedRequest,bool,string) {
	if primary==nil||cut<=0 {return nil,false,"no trusted linked cutoff"}
	if period==primary.key.Scope.Interval {
		r,why:=chanAdvancedCurrentLinkedRequest(primary,cut)
		return r,false,why
	}
	r,stale,why:=snap.request(cut,primary.config)
	if r!=nil {
		// The common cursor is distinct from the effective clipped cutoff.
		// This modifies only the newly allocated request, never the snapshot
		// or primary. Two stale observations at different cursors are distinct.
		r.key.Scope.LinkedCutoff=cut
	}
	return r,stale,why
}

// Full-key cache, FIFO eviction. The immutable snapshot used for each
// cached observation remains available for exact historical cutoff hits.
// At most four entries, one latest snapshot and one desired snapshot.
func (slot *chanAdvancedLinkedSlot) remember(r *chanAdvancedRequest, result *chanlun.AdvancedResult) {
	if r==nil||result==nil {return}
	for _, entry:=range slot.cache {if entry.key==r.key {return}}
	slot.cache=append(slot.cache,chanAdvancedLinkedEntry{r.key,slot.desiredSnapshot,result})
	if len(slot.cache)>chanAdvancedLinkedCacheLimit {
		copy(slot.cache,slot.cache[1:])
		slot.cache[len(slot.cache)-1]=chanAdvancedLinkedEntry{}
		slot.cache=slot.cache[:chanAdvancedLinkedCacheLimit]
	}
}

func (slot *chanAdvancedLinkedSlot) cached(primary *chanAdvancedRequest, period string, cut int64) (*chanAdvancedLinkedEntry,bool) {
	for i:=len(slot.cache)-1;i>=0;i-- {
		entry:=&slot.cache[i]
		// Cheap cursor check before hashing an actual candidate; the
		// cache match below still requires the entire chanAdvancedKey.
		cursor:=entry.key.Scope.LinkedCutoff
		if period==primary.key.Scope.Interval {cursor=entry.key.Scope.Cutoff}
		if cursor!=cut {continue}
		r,stale,_:=chanAdvancedLinkedRequest(primary,period,cut,entry.snapshot)
		if r!=nil&&r.key==entry.key {return entry,stale}
	}
	return nil,false
}

// No capture, spawn, fetch, or calculation in reconciliation. The existing
// primary sync, explicit refresh, display and completion boundaries all
// use this guard. Keep valid past-cutoff cache entries when only time moves.
func (a *application) reconcileChanAdvancedLinked(s *series, id int64, primary *chanAdvancedRequest) (int64,bool) {
	ls:=s.advancedLinked
	owner,cut,ok:=a.chanAdvancedLinkedContext(s,id,primary)
	if !ok||cut<=0 {
		ls.invalidate("linked context unavailable")
		return 0,false
	}
	if !ls.valid||ls.owner!=owner {
		ls.invalidate("linked identity changed")
		ls.owner,ls.valid=owner,true
	}
	for period,slot:=range ls.slots {
		if !slices.Contains(owner.periods[:],period) {
			slot.invalidate("template changed")
			if slot.work.active==nil {delete(ls.slots,period)}
			continue
		}
		if period==owner.scope.Interval {
			if !chanAdvancedLinkedPrefixCompatible(ls.primary,primary) {slot.invalidate("primary history revised")}
		} else {
			// Validate each distinct origin/window once, including older
			// cache entries retained across a successful manual refresh.
			seen:=map[*chanAdvancedPeerSnapshot]bool{}
			valid:=func(snap *chanAdvancedPeerSnapshot)bool{
				if snap==nil||seen[snap] {return true}
				seen[snap]=true
				return a.chanAdvancedPeerSnapshotCurrent(snap,primary)
			}
			current:=valid(slot.latest)&&valid(slot.desiredSnapshot)
			for _,entry:=range slot.cache {
				if !current||!valid(entry.snapshot) {current=false;break}
			}
			if !current {slot.invalidate("peer history or source changed")}
		}
		if slot.work.hasDesired {
			// For a peer, unchanged owner + exact snapshot revalidation
			// + identical common cutoff prove its request is unchanged.
			// Avoid rebuilding and hashing all peer requests in primary sync.
			current:=slot.work.desired.Scope.LinkedCutoff==cut
			if period==owner.scope.Interval {
				r,_,_:=chanAdvancedLinkedRequest(primary,period,cut,nil)
				current=r!=nil&&r!=primary&&r.key==slot.work.desired
			}
			if !current {
				slot.work.invalidate("linked cutoff changed")
				slot.desiredSnapshot=nil
			}
		}
	}
	ls.primary=primary
	return cut,true
}

func (a *application) chanAdvancedLinkedPrimary(s *series,id int64) *chanAdvancedRequest {
	if s==nil||s.chanSeriesState==nil||a.cell==nil {return nil}
	var previous *chanAdvancedRequest
	if s.advanced!=nil {previous=s.advanced.request}
	r,_:=a.currentChanAdvancedRequest(id,previous)
	if r==nil||!a.chanAdvancedContextCurrent(s,r.key) {return nil}
	return r
}

// Sole peer-analysis admission point, for the future explicit Refresh
// action. No render/primary sync calls this function. The historical
// current-period row is also explicitly requested here. No REST/WS.
func (a *application) refreshChanAdvancedLinked(ind *indicator,s *series) {
	if ind==nil||s==nil||s.chanSeriesState==nil {return}
	primary:=a.chanAdvancedLinkedPrimary(s,ind.ID)
	_,_,ok:=a.chanAdvancedLinkedContext(s,ind.ID,primary)
	if !ok {
		if s.advancedLinked!=nil {s.advancedLinked.invalidate("linked context unavailable")}
		return
	}
	if s.advancedLinked==nil {
		s.advancedLinked=&chanAdvancedLinkedState{slots:make(map[string]*chanAdvancedLinkedSlot)}
	}
	ls:=s.advancedLinked
	cut,ok:=a.reconcileChanAdvancedLinked(s,ind.ID,primary)
	if !ok {return}
	// Do not acquire/replace the primary chanWorkContext from this path.
	// The existing cancelChanWork/deleteIndicator hooks cancel both owners.
	parent:=a.ctx
	if parent==nil {parent=context.Background()}
	for _,period:=range ls.owner.periods {
		if period==primary.key.Scope.Interval&&cut==primary.key.AsOf {continue}
		slot:=ls.slots[period]
		if slot==nil {slot=&chanAdvancedLinkedSlot{};ls.slots[period]=slot}
		entry,stale:=slot.cached(primary,period,cut)
		if entry!=nil&&!stale {
			// Exact, current cache hit: no task, including no pending task.
			if slot.work.hasDesired&&slot.work.desired!=entry.key {slot.work.invalidate("cached cutoff");slot.desiredSnapshot=nil}
			continue
		}
		snap:=slot.latest
		if period!=primary.key.Scope.Interval&&(snap==nil||cut>snap.scope.LoadedAt) {
			fresh,why:=a.captureChanAdvancedPeer(primary,period)
			if fresh!=nil {snap=fresh;slot.latest=fresh
			} else if snap==nil {slot.work.invalidate(why);continue}
			// A failed newer capture can keep a current old snapshot,
			// explicitly stale, never extrapolated to the new cutoff.
		}
		r,_,why:=chanAdvancedLinkedRequest(primary,period,cut,snap)
		if r==nil {slot.work.invalidate(why);slot.desiredSnapshot=nil;continue}
		if r==primary {continue}
		hit:=false
		for _, cached:=range slot.cache {if cached.key==r.key {hit=true;break}}
		if hit {
			if slot.work.hasDesired&&slot.work.desired!=r.key {slot.work.invalidate("cached cutoff");slot.desiredSnapshot=nil}
			continue
		}
		slot.desiredSnapshot=snap
		if job:=slot.work.offer(parent,r);job!=nil {a.runChanAdvancedLinked(s,ls,period,slot,job)}
	}
}

func (a *application) runChanAdvancedLinked(s *series, ls *chanAdvancedLinkedState, period string, slot *chanAdvancedLinkedSlot, job *chanAdvancedJob) {
	r:=job.request
	a.spawn(func(){
		var result chanlun.AdvancedResult
		err:=job.ctx.Err()
		if err==nil {result,err=chanlun.AnalyzeAdvanced(r.bars,r.at,r.config)}
		a.post(func(){
			if slot.work.active!=job {return}
			c:=r.key.Scope.Cell
			if !slices.Contains(a.cells,c)||s.chanSeriesState==nil||s.advancedLinked!=ls {
				slot.invalidate("linked owner removed")
				slot.work.finish(job,chanlun.AdvancedResult{},context.Canceled,false)
				return
			}
			a.on(c,func(){
				primary:=a.chanAdvancedLinkedPrimary(s,r.key.Scope.IndicatorID)
				cut,ok:=a.reconcileChanAdvancedLinked(s,r.key.Scope.IndicatorID,primary)
				// Reconciliation checks all origin snapshots. Rederive the
				// desired (possibly pending) complete key before publishing,
				// not merely the active job's key or its last candle.
				current:=ok&&ls.slots[period]==slot&&slot.work.hasDesired
				if current {
					req,_,_:=chanAdvancedLinkedRequest(primary,period,cut,slot.desiredSnapshot)
					current=req!=nil&&req!=primary&&req.key==slot.work.desired
				}
				next:=slot.work.finish(job,result,err,current)
				if accepted,_,ok:=slot.work.visible(r.key);ok&&job.serial==slot.work.serial {
					slot.remember(r,accepted)
				}
				if next!=nil {a.runChanAdvancedLinked(s,ls,period,slot,next)
				} else if !ls.valid||!slices.Contains(ls.owner.periods[:],period) {
					if ls.slots[period]==slot {delete(ls.slots,period)}
				}
			})
		})
	})
}

// Read-only in the scheduling sense: never captures or starts work.
// Revalidation may invalidate stale state, including cached results.
// The UI can display key.AsOf, LoadedAt, status and reason without guessing.
type chanAdvancedLinkedView struct {
	key chanAdvancedKey
	result *chanlun.AdvancedResult
	status,reason string
	stale bool
}

func (a *application) visibleChanAdvancedLinked(ind *indicator,s *series,period string) chanAdvancedLinkedView {
	unavailable:=chanAdvancedLinkedView{status:"unavailable",reason:"manual refresh required"}
	if ind==nil||s==nil||s.chanSeriesState==nil {return unavailable}
	primary:=a.chanAdvancedLinkedPrimary(s,ind.ID)
	owner,cut,ok:=a.chanAdvancedLinkedContext(s,ind.ID,primary)
	ls:=s.advancedLinked
	if ls!=nil {cut,ok=a.reconcileChanAdvancedLinked(s,ind.ID,primary)}
	if !ok||!slices.Contains(owner.periods[:],period)||cut<=0 {unavailable.reason="linked context unavailable";return unavailable}
	if period==primary.key.Scope.Interval&&cut==primary.key.AsOf {
		r,_,ready:=a.visibleChanAdvanced(ind,s)
		if ready {
			status:="ready"
			if primary.key.Scope.DegradedReason!="" {status="degraded"}
			return chanAdvancedLinkedView{key:primary.key,result:r,status:status,reason:primary.key.Scope.DegradedReason}
		}
		if s.advanced!=nil&&s.advanced.hasDesired&&s.advanced.desired==primary.key {
			return chanAdvancedLinkedView{key:primary.key,status:s.advanced.status,reason:s.advanced.reason}
		}
		return unavailable
	}
	if ls==nil {return unavailable}
	slot:=ls.slots[period]
	if slot==nil {return unavailable}
	// A pending refresh on a newer snapshot wins over an old cached row.
	if slot.work.hasDesired {
		r,stale,_:=chanAdvancedLinkedRequest(primary,period,cut,slot.desiredSnapshot)
		if r!=nil&&r.key==slot.work.desired {
			result,_,_:=slot.work.visible(r.key)
			return chanAdvancedLinkedView{key:r.key,result:result,status:slot.work.status,reason:slot.work.reason,stale:stale}
		}
	}
	if entry,stale:=slot.cached(primary,period,cut);entry!=nil {
		status:="ready"
		if entry.key.Scope.DegradedReason!="" {status="degraded"}
		return chanAdvancedLinkedView{key:entry.key,result:entry.result,status:status,reason:entry.key.Scope.DegradedReason,stale:stale}
	}
	if slot.work.reason!="" {unavailable.reason=slot.work.reason}
	return unavailable
}
