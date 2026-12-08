package main

import (
	"context"
	"testing"
	"time"
)

func TestLiveBudgetSeparateLeaseAndLifetime(t *testing.T){
	var b liveSessionBudget
	now:=time.Unix(1800000000,0)
	p:=quoteSessionPolicy(false)
	first,_,_:=b.reserve(now,p)
	if first==nil{t.Fatal("first")}
	if r,_,terminal:=b.reserve(now.Add(time.Minute),p);r!=nil||terminal{t.Fatal("concurrent")}
	first()
	if r,wait,terminal:=b.reserve(now.Add(30*time.Second),p);r!=nil||wait!=30*time.Second||terminal{t.Fatal("cooldown",wait)}
	second,_,_:=b.reserve(now.Add(time.Minute),p)
	if second==nil{t.Fatal("second")}
	first()
	if r,_,_:=b.reserve(now.Add(2*time.Minute),p);r!=nil{t.Fatal("old release freed new lease")}
	second()
	for i:=2;i<4;i++{
		r,_,_:=b.reserve(now.Add(time.Duration(i)*time.Minute),p)
		if r==nil{t.Fatal(i)}
		r()
	}
	if r,_,terminal:=b.reserve(now.Add(2*time.Hour),p);r!=nil||!terminal{t.Fatal("default lifetime budget reset")}
}
func TestLiveRenewalRollingHourlyBudget(t *testing.T){
	var b liveSessionBudget
	now:=time.Unix(1800000000,0)
	p:=quoteSessionPolicy(true)
	for i:=0;i<12;i++{
		r,_,_:=b.reserve(now.Add(time.Duration(i)*time.Minute),p)
		if r==nil{t.Fatal(i)}
		r()
	}
	if r,_,terminal:=b.reserve(now.Add(12*time.Minute),p);r!=nil||!terminal{t.Fatal("hourly cap")}
	if r,_,terminal:=b.reserve(now,p);r!=nil||!terminal{t.Fatal("clock regression")}
	r,_,_:=b.reserve(now.Add(time.Hour),p)
	if r==nil{t.Fatal("rolling hour did not expire")}
	r()
	if len(b.recent)!=12{t.Fatal(len(b.recent))}
	if r,_,terminal:=b.reserve(now.Add(time.Hour+time.Minute),quoteSessionPolicy(false));r!=nil||!terminal{t.Fatal("legacy limit bypassed")}
}
func TestLiveSessionSerialRenewalAndTerminal(t *testing.T){
	var b liveSessionBudget
	p:=liveSessionPolicy{lifetimeStarts:4,sessions:3,retryPause:time.Millisecond}
	calls:=0
	runLiveSessions(context.Background(),&b,p,func()bool{
		calls++
		if !b.active{t.Fatal("missing lease")}
		return calls<2
	})
	if calls!=2||b.active||b.starts!=2{t.Fatal(calls,b.starts)}
	ctx,cancel:=context.WithCancel(context.Background())
	runLiveSessions(ctx,&b,p,func()bool{calls++;cancel();return true})
	if calls!=3||b.active{t.Fatal("cancel restarted",calls)}
	runLiveSessions(ctx,&b,p,func()bool{t.Fatal("canceled admitted");return false})
}
func TestLiveSessionPolicyKeepsExplicitRenewalSeparate(t *testing.T){
	t.Setenv("OPENBAR_ALLOW_LIVE_RENEWAL","")
	if liveRenewalEnabled()||quoteSessionPolicy(false).lifetimeStarts!=4||yahooSessionPolicy(false).sessions!=1{t.Fatal("default budget changed")}
	t.Setenv("OPENBAR_ALLOW_LIVE_RENEWAL","1")
	if !liveRenewalEnabled()||quoteSessionPolicy(true).hourlyStarts!=12||yahooSessionPolicy(true).sessions!=32||provisionalSessionPolicy().lifetimeStarts!=4{t.Fatal("policy")}
}
