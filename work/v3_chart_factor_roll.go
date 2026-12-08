package main

import (
	"context"
	"time"

	"candle/market"
	"candle/market/v3feed"
)

// With explicit rollover opt-in, minute charts check on each existing
// 30-second poll (at most 120 checks); native periods keep 12 checks.
// Both are read-only, never extrapolate factors or call the provider.
const v3FactorRollEveryPolls=10
func v3ShouldRollFactor(period string,poll int)bool{
	return poll>0&&(period=="1m"||poll%v3FactorRollEveryPolls==0)
}

func(s *v3ChartSession) rollFactor(ctx context.Context)([]market.Bar,bool,error){
	ctx,cancel:=context.WithTimeout(ctx,30*time.Second)
	defer cancel()
	d:=s.prior.Dataset
	raw,pin,e:=s.client.FetchFactorRecordForSession(ctx,d.Symbol,d.Period,d.Session)
	if e!=nil{return nil,false,e}
	if s.expectedPin!=""&&pin!=s.expectedPin{return nil,false,errV3ChartPin}
	i,changed,e:=v3feed.ResolveFactorSuccessor(s.factor,s.pin,raw,pin,d,s.days,time.Now())
	if e!=nil||!changed{return nil,false,e}
	// A discontinuous window requires an explicit reopen. Do not read
	// outside the new record or attach its factor to the old cursor.
	if i.Start>=s.prior.Interval.End{return nil,false,v3feed.ErrResync}
	next,e:=s.client.Load(ctx,d,i)
	if e!=nil{return nil,false,e}
	if e=v3feed.ValidateRollingSnapshot(s.prior,next);e!=nil{return nil,false,e}
	candidate:=*s
	candidate.prior,candidate.factor,candidate.pin=next,raw,pin
	bars,e:=candidate.bars(ctx,next)
	if e!=nil{return nil,false,e}
	if e=ctx.Err();e!=nil{return nil,false,e}
	// The session is owned by a single chart loader goroutine.
	// Publish only after the entire candidate has passed projection.
	*s=candidate
	return bars,true,nil
}
