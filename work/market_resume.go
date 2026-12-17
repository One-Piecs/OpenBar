package main

import (
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"candle/market"
)

const(
	resumeFocus uint8=1<<iota
	resumeShow
	resumeRestore
)

// A candidate requires matching observed loss/gain pairs, not a timeout.
// Any additional loss or unpaired gain retires the earlier episode. The
// UI consumer must also observe the same current native event and foreground.
type marketResumeEvent struct{
	episode,sequence uint64
	at time.Time
	observeOnly bool
}
type marketResumeWindow struct{
	mu sync.Mutex
	sequence,episode uint64
	losses uint8
}
func(w *marketResumeWindow)loss(bit uint8){
	w.mu.Lock()
	defer w.mu.Unlock()
	w.sequence++
	w.episode=w.sequence
	w.losses|=bit
}
func(w *marketResumeWindow)gain(bit uint8)marketResumeEvent{
	w.mu.Lock()
	defer w.mu.Unlock()
	w.sequence++
	if w.losses&bit==0{
		w.episode=0
		w.losses=0
		return marketResumeEvent{}
	}
	w.losses &^=bit
	return marketResumeEvent{episode:w.episode,sequence:w.sequence,at:time.Now()}
}
func(w *marketResumeWindow)current(event marketResumeEvent)bool{
	w.mu.Lock()
	defer w.mu.Unlock()
	return event.episode!=0&&event.episode==w.episode&&event.sequence==w.sequence
}

type marketResumeTicket struct{
	event marketResumeEvent
	watch uint64
}
type marketResumeProof struct{
	ticket marketResumeTicket
	version,watermark,integrity uint64
	cells []*cell
}
type marketResumeEpoch struct{
	active atomic.Bool // false until an observed paired resume exists
	intent atomic.Pointer[marketResumeTicket]
	version atomic.Uint64
	proof marketResumeProof // UI thread only
}

// Recheck health including not-yet-overdue evidence, not just connection
// status. Reject uncertainty even when a recent page happened to succeed.
func(e *marketSourceEpoch)resumeClean(now int64)bool{
	return e!=nil&&e.source==market.ChartHub&&e.endpointCurrent()&&
		!e.vendorSeedPending.Load()&&e.recoveryAnchor.Load()==0&&
		!e.integrity.uncertain()&&e.candles.PendingCount()==0&&
		!e.candles.overdue(now)&&!e.vendorStale(now)
}
func(a *application)recordMarketResumeProof(f *sharedFeed,e *marketSourceEpoch,ticket marketResumeTicket,version,watermark,integrity uint64,rows []market.Bar){
	if ticket.event.episode==0||ticket.watch!=a.marketSync.watchEpoch||len(rows)!=1000||
		f.marketSource.Load()!=e||e.resume.version.Load()!=version||
		e.watermark.version()!=watermark||e.integrity.version()!=integrity||
		len(f.recoverMarket)!=0||len(f.cells)==0||!e.resumeClean(time.Now().UnixMilli()){
		return
	}
	verified:=true
	a.each(f,func(){
		if a.cell.marketSource!=e||a.loading||marketRecoveryChanges(a.live(),rows){verified=false}
	})
	if verified{
		e.resume.proof=marketResumeProof{ticket:ticket,version:version,watermark:watermark,integrity:integrity,cells:slices.Clone(f.cells)}
	}
}

// An age limit is only an additional rejection criterion, never evidence
// of identical episodes. Do not reuse a delayed native callback indefinitely.
const marketResumeMaxAge = 10*time.Second
func marketResumeWithinAge(first,second,now time.Time)bool{
	return !first.IsZero()&&!second.IsZero()&&!second.Before(first)&&!now.Before(second)&&now.Sub(first)<=marketResumeMaxAge
}

// Called on the UI thread. An ordinary event (zero episode) or any
// failed/missing/retired proof uses exactly the old hard recovery mailbox.
func(a *application)queueMarketResume(f *sharedFeed,event marketResumeEvent)bool{
	e:=f.marketSource.Load()
	if e!=nil&&e.source==market.ChartHub{
		ticket:=marketResumeTicket{event:event,watch:a.marketSync.watchEpoch}
		p:=e.resume.proof
		if event.episode!=0{
			e.resume.active.Store(true)
			market.NoteDemandResumeEvaluated()
		}
		if event.episode!=0&&p.ticket.event.episode==event.episode&&p.ticket.event.sequence<event.sequence&&
			marketResumeWithinAge(p.ticket.event.at,event.at,time.Now())&&
			p.ticket.watch==ticket.watch&&p.version==e.resume.version.Load()&&
			p.watermark==e.watermark.version()&&p.integrity==e.integrity.version()&&
			len(f.recoverMarket)==0&&len(f.cells)>0&&slices.Equal(p.cells,f.cells)&&
			f.marketDiagnostic.Load()==nil&&e.resumeClean(time.Now().UnixMilli()){
			// Source/cell changes cannot inherit a previous proof.
			same:=true
			for _,c:=range f.cells{if c.marketSource!=e||c.loading{same=false}}
			if same&&p.version==e.resume.version.Load()&&f.marketSource.Load()==e{
				market.NoteDemandResumeCandidate()
				if !event.observeOnly{
					market.NoteDemandResumeSuppressed()
					return false
				}
				// Shadow evidence must never alter queue admission.
			}
		}
		if event.episode!=0{e.resume.intent.Store(&ticket)}else if e.resume.active.Load(){e.resume.intent.Store(nil)}
	}
	f.noteDemandRecovery(market.DemandResume)
	return true
}
