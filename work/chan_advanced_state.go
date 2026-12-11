package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"slices"

	"candle/chanlun"
	"candle/market"
)

// All coordinator state is UI-thread-owned. Only immutable job inputs
// leave the UI thread. Admission of actual market rows is M3-02; this
// constructor is not a provider seal or trading-calendar verifier.
type chanAdvancedScope struct {
	Cell *cell
	IndicatorID int64
	Generation, ReplayGeneration int
	Epoch *marketSourceEpoch
	Replay bool
	Symbol, Interval, Scope, Source, Session, Adjustment, Provenance string
	Cutoff int64
	// Peer-only identity. Primary requests leave these zero. Do not submit
	// peer requests to the primary chart coordinator.
	PeerCell *cell
	PeerEpoch *marketSourceEpoch
	PeerGeneration int
	LoadedAt int64
	LinkedCutoff int64 // requested common cutoff, even when LoadedAt clips it
	Offset int
	DegradedReason string
}
type chanAdvancedKey struct {
	Scope chanAdvancedScope
	Identity chanlun.AlgorithmIdentity
	Fingerprint string
	Count int
	First, Last, AsOf int64
}
type chanAdvancedRequest struct {
	key chanAdvancedKey
	bars []market.Bar
	at []int64
	config chanlun.AdvancedConfig
	runtime bool // actual chart admission; rederive its key before publishing
}

func chanAdvancedConfigForParams(p []float64)(chanlun.AdvancedConfig,bool){
	cfg:=chanlun.DefaultAdvancedConfig()
	if len(p)<chanParamCount||p[chanParamEngine]!=1{return cfg,false}
	if (p[chanParamZoneMode]!=0&&p[chanParamZoneMode]!=1)||
		(p[chanParamShowBSP]!=0&&p[chanParamShowBSP]!=1)||
		(p[chanParamShowCandidate]!=0&&p[chanParamShowCandidate]!=1)||
		!chanlun.ValidAdvancedDivergenceThreshold(p[chanParamDivergenceThreshold]){return cfg,false}
	cfg.Old=p[0]!=0
	if p[chanParamZoneMode]==1{cfg.ZoneMode=chanlun.ZoneOverSeg}
	switch p[chanParamMomentum]{
	case 0:cfg.Momentum=chanlun.MomentumDirectionalArea
	case 1:cfg.Momentum=chanlun.MomentumPeak
	case 2:cfg.Momentum=chanlun.MomentumFullArea
	case 3:cfg.Momentum=chanlun.MomentumSlope
	default:return cfg,false
	}
	cfg.DivergenceThreshold=p[chanParamDivergenceThreshold]
	return cfg,cfg.Validate()==nil
}

func newChanAdvancedRequest(scope chanAdvancedScope,bars []market.Bar,at []int64,cfg chanlun.AdvancedConfig)(*chanAdvancedRequest,error){
	id,e:=cfg.Identity();if e!=nil{return nil,e}
	if scope.Cell==nil||scope.Symbol==""||scope.Interval==""||scope.Provenance==""||
		scope.Cutoff<=0||scope.Offset<0||len(bars)==0||len(bars)!=len(at){return nil,errors.New("invalid Advanced request scope/input")}
	for i,b:=range bars{
		for _,v:=range [...]float64{b.O,b.H,b.L,b.C,b.V}{if math.IsNaN(v)||math.IsInf(v,0){return nil,errors.New("non-finite Advanced input")}}
		if b.T<=0||b.L<=0||b.O<b.L||b.C<b.L||b.H<max(b.O,b.C)||b.V<0||
			at[i]<=b.T||at[i]>scope.Cutoff||i>0&&(b.T<=bars[i-1].T||at[i]<=at[i-1]){
			return nil,errors.New("invalid or unclosed Advanced input")
		}
	}
	// Identical typed wire to the core InputFingerprint. Entire OHLCV,
	// including volume, plus all availability timestamps. Scope/config
	// are separate comparable fields of the full cache key.
	raw,e:=json.Marshal(struct{Bars []market.Bar;AvailableAt []int64}{bars,at})
	if e!=nil{return nil,e}
	digest:=sha256.Sum256(raw)
	key:=chanAdvancedKey{Scope:scope,Identity:id,Fingerprint:hex.EncodeToString(digest[:]),
		Count:len(bars),First:bars[0].T,Last:bars[len(bars)-1].T,AsOf:at[len(at)-1]}
	return &chanAdvancedRequest{key:key,bars:slices.Clone(bars),at:slices.Clone(at),config:cfg},nil
}

type chanAdvancedJob struct {
	request *chanAdvancedRequest
	serial uint64
	ctx context.Context
	cancel context.CancelFunc
}
type chanAdvancedPending struct {
	request *chanAdvancedRequest
	parent context.Context
	serial uint64
}
type chanAdvancedState struct {
	serial uint64
	desired chanAdvancedKey
	hasDesired bool
	request *chanAdvancedRequest // immutable current input, at most one
	active *chanAdvancedJob
	pending *chanAdvancedPending
	result *chanlun.AdvancedResult
	status,reason string
}

// Invalidation clears visible data immediately but keeps the active
// slot until its worker actually exits. Cancellation is cooperative
// around the pure non-cancellable core, not a second concurrent worker.
func(s *chanAdvancedState) invalidate(reason string){
	s.serial++
	s.hasDesired=false;s.desired=chanAdvancedKey{};s.request=nil
	s.pending=nil;s.result=nil;s.status="unavailable";s.reason=reason
	if s.active!=nil{s.active.cancel()}
}
func(s *chanAdvancedState) startNext()*chanAdvancedJob{
	if s.active!=nil||s.pending==nil{return nil}
	p:=s.pending;s.pending=nil
	if p.parent.Err()!=nil{s.invalidate("cancelled");return nil}
	ctx,cancel:=context.WithCancel(p.parent)
	j:=&chanAdvancedJob{request:p.request,serial:p.serial,ctx:ctx,cancel:cancel}
	s.active=j
	return j
}
// Same-key hits don't recalculate. Only the latest distinct desired
// input remains queued. A failed task can retry on the next valid offer.
func(s *chanAdvancedState) offer(parent context.Context,r *chanAdvancedRequest)*chanAdvancedJob{
	if parent==nil||parent.Err()!=nil||r==nil{s.invalidate("no trusted input");return nil}
	if s.hasDesired&&s.desired==r.key&&(s.status=="ready"||s.status=="degraded"||s.status=="loading"){
		return nil
	}
	s.serial++
	s.desired=r.key;s.hasDesired=true;s.request=r;s.result=nil;s.status="loading";s.reason=""
	if s.active!=nil{s.active.cancel()}
	s.pending=&chanAdvancedPending{request:r,parent:parent,serial:s.serial}
	return s.startNext()
}
func(s *chanAdvancedState) finish(j *chanAdvancedJob,r chanlun.AdvancedResult,err error,current bool)*chanAdvancedJob{
	// Duplicate or obsolete completions cannot clear another job's busy.
	if j==nil||s.active!=j{return nil}
	cancelled:=j.ctx.Err()!=nil
	j.cancel();s.active=nil
	if !current{s.invalidate("stale context");return nil}
	if s.hasDesired&&j.serial==s.serial&&j.request.key==s.desired{
		if cancelled{s.invalidate("cancelled")
		}else if err!=nil||r.Identity!=s.desired.Identity||r.InputFingerprint!=s.desired.Fingerprint||
			r.AsOf!=s.desired.AsOf||r.Status!="core_ready"{
			s.result=nil;s.status="error";s.reason="Advanced calculation failed or mismatched result"
		}else{
			s.result=&r;s.status="ready";s.reason=""
			if s.desired.Scope.DegradedReason!=""{s.status="degraded";s.reason=s.desired.Scope.DegradedReason}
		}
	}
	return s.startNext()
}

// Consumers must provide the CURRENT key. A valid-looking previous
// snapshot cannot be displayed on a changed cutoff or identity.
func(s *chanAdvancedState) visible(key chanAdvancedKey)(*chanlun.AdvancedResult,int,bool){
	if s==nil||!s.hasDesired||s.desired!=key||s.result==nil||(s.status!="ready"&&s.status!="degraded"){return nil,0,false}
	return s.result,key.Scope.Offset,true
}

// Application adapter. M3-02 will construct requests only from its
// verified closed continuous suffix, and invalidate on unavailable input.
// No caller is wired into Legacy sync or rendering in this first batch.
func(a *application) submitChanAdvanced(s *series,r *chanAdvancedRequest){
	if s==nil||s.chanSeriesState==nil{return}
	if r==nil{
		if s.advanced!=nil{s.advanced.invalidate("no trusted input")}
		return
	}
	// The work context is cell-owned; never borrow another cell's context.
	if a.cell != r.key.Scope.Cell {return}
	if !a.chanAdvancedContextCurrent(s,r.key){if s.advanced!=nil{s.advanced.invalidate("stale context")};return}
	if s.advanced==nil{s.advanced=&chanAdvancedState{}}
	if j:=s.advanced.offer(a.chanWorkContext(),r);j!=nil{a.runChanAdvanced(s,s.advanced,j)}
}
func(a *application) chanAdvancedContextCurrent(s *series,k chanAdvancedKey)bool{
	c:=k.Scope.Cell
	if c==nil||!slices.Contains(a.cells,c)||c.ctx!=nil&&c.ctx.Err()!=nil||
		c.gen!=k.Scope.Generation||c.analysisReplayGen!=k.Scope.ReplayGeneration||
		c.replay.active!=k.Scope.Replay||c.marketSource!=k.Scope.Epoch||
		// A source token is published before its seed is applied on the UI thread.
		c.share!=nil&&c.share.marketSource.Load()!=k.Scope.Epoch||
		c.marketSource!=nil&&!c.marketSource.endpointCurrent()||
		c.symbol!=k.Scope.Symbol||c.interval!=k.Scope.Interval||c.series[k.Scope.IndicatorID]!=s{return false}
	for i:=range c.indicators{
		ind:=&c.indicators[i]
		if ind.ID!=k.Scope.IndicatorID||ind.Kind!="chan"{continue}
		cfg,ok:=chanAdvancedConfigForParams(ind.Params);if !ok{return false}
		id,e:=cfg.Identity()
		return e==nil&&id==k.Identity
	}
	return false
}
func(a *application) runChanAdvanced(s *series,st *chanAdvancedState,j *chanAdvancedJob){
	r:=j.request
	a.spawn(func(){
		var result chanlun.AdvancedResult
		err:=j.ctx.Err()
		if err==nil{result,err=chanlun.AnalyzeAdvanced(r.bars,r.at,r.config)}
		a.post(func(){
			c:=r.key.Scope.Cell
			if !slices.Contains(a.cells,c){st.finish(j,chanlun.AdvancedResult{},context.Canceled,false);return}
			a.on(c,func(){
				// Validate desired context, not the stale active job key;
				// a legitimate pending generation must still get its turn.
				current:=st.hasDesired&&s.chanSeriesState!=nil&&s.advanced==st&&a.chanAdvancedContextCurrent(s,st.desired)
				if current && st.request != nil && st.request.runtime {
					req, _ := a.currentChanAdvancedRequest(st.desired.Scope.IndicatorID, st.request)
					current = req != nil && req.key == st.desired
				}
				if next:=st.finish(j,result,err,current);next!=nil{a.runChanAdvanced(s,st,next)}
			})
		})
	})
}
