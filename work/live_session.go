package main

import (
	"context"
	"os"
	"sync"
	"time"
)

// Provider authorization remains in the caller. These are local attempt
// limits, not upstream quotas. Each transport owns a separate budget.
type liveSessionPolicy struct {
	lifetimeStarts int
	hourlyStarts int
	sessions int
	cooldown time.Duration
	retryPause time.Duration
	waitForSlot bool
	units int // requested symbols; zero means one
}

func liveRenewalEnabled() bool { return os.Getenv("OPENBAR_ALLOW_LIVE_RENEWAL")=="1" }

func quoteSessionPolicy(renew bool) liveSessionPolicy {
	p:=liveSessionPolicy{lifetimeStarts:4,sessions:2,cooldown:time.Minute,retryPause:time.Minute,waitForSlot:true}
	if renew {p.lifetimeStarts=0;p.hourlyStarts=12;p.sessions=32}
	return p
}
func yahooSessionPolicy(renew bool) liveSessionPolicy {
	p:=liveSessionPolicy{lifetimeStarts:4,sessions:1}
	if renew {p.lifetimeStarts=0;p.hourlyStarts=12;p.sessions=32;p.cooldown=time.Minute;p.retryPause=time.Minute}
	return p
}
func provisionalSessionPolicy() liveSessionPolicy {
	return liveSessionPolicy{lifetimeStarts:4,sessions:1}
}

type liveSessionBudget struct {
	mu sync.Mutex
	starts int
	recent []time.Time
	last time.Time
	active bool
	epoch uint64
}

// Every attempted connection consumes a slot, even if dialing fails.
// A release belongs to exactly one epoch; duplicate/stale release cannot
// free another connection. The rolling history is bounded by the largest
// allowed hourly budget. Reject clock regression rather than reset quota.
func(b *liveSessionBudget) reserve(now time.Time,p liveSessionPolicy)(func(),time.Duration,bool){
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.last.IsZero()&&now.Before(b.last){return nil,0,true}
	units:=max(p.units,1)
	if units>4||p.lifetimeStarts>0&&units>p.lifetimeStarts-b.starts{return nil,0,true}
	cut:=now.Add(-time.Hour)
	i:=0
	for i<len(b.recent)&&!b.recent[i].After(cut){i++}
	b.recent=append(b.recent[:0],b.recent[i:]...)
	if p.hourlyStarts>0&&units>p.hourlyStarts-len(b.recent){return nil,0,true}
	if b.active{return nil,time.Second,false}
	if !b.last.IsZero()&&now.Sub(b.last)<p.cooldown{return nil,p.cooldown-now.Sub(b.last),false}
	b.starts+=units
	b.last=now
	for i:=0;i<units;i++{b.recent=append(b.recent,now)}
	b.active=true
	b.epoch++
	id:=b.epoch
	return func(){
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.active&&b.epoch==id{b.active=false}
	},0,false
}

func waitLiveSession(ctx context.Context,d time.Duration)bool{
	t:=time.NewTimer(d)
	defer t.Stop()
	select{case <-ctx.Done():return false;case <-t.C:return ctx.Err()==nil}
}

// Sessions are strictly serial. The callback returns true only for an
// explicitly classified renewable end. Never retry malformed data, auth
// failure or cancellation here. No silent provider fallback.
type liveSessionEnd uint8
const(
	liveStop liveSessionEnd=iota
	liveRenew
	liveInterrupted
)
func liveRetryDelay(base time.Duration,consecutive int)time.Duration{
	if consecutive<1{return base}
	return min(base*time.Duration(1<<min(consecutive-1,2)),4*time.Minute)
}
func runLiveSessions(ctx context.Context,b *liveSessionBudget,p liveSessionPolicy,watch func()bool){
	runLiveSessionsClassified(ctx,b,p,func()liveSessionEnd{if watch(){return liveRenew};return liveStop})
}
func runLiveSessionsClassified(ctx context.Context,b *liveSessionBudget,p liveSessionPolicy,watch func()liveSessionEnd){
	consecutive:=0
	for n:=0;n<p.sessions;n++{
		var release func()
		for {
			if ctx.Err()!=nil{return}
			r,wait,terminal:=b.reserve(time.Now(),p)
			if r!=nil{release=r;break}
			if terminal||!p.waitForSlot||!waitLiveSession(ctx,wait){return}
		}
		end:=func()liveSessionEnd{defer release();if ctx.Err()!=nil{return liveStop};return watch()}()
		if end==liveStop||n+1==p.sessions{return}
		if end==liveInterrupted{consecutive++}else{consecutive=0}
		if !waitLiveSession(ctx,liveRetryDelay(p.retryPause,consecutive)){return}
	}
}
