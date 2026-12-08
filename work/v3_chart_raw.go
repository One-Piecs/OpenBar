package main

import(
	"context"
	"errors"
	"math"
	"reflect"
	"slices"
	"strconv"
	"time"
	"candle/market"
	"candle/market/v3feed"
)

func rawMinuteWindow(days int,now time.Time)v3feed.Interval{
	end:=now.UnixMilli()
	return v3feed.Interval{Start:max(0,end-int64(days)*86400000),End:end}
}

func(s *v3ChartSession) rawBars(ctx context.Context,p v3feed.Checkpoint,now time.Time)([]market.Bar,error){
	if e:=v3feed.ValidateRawMinuteCheckpoint(p,now);e!=nil{return nil,e}
	bars:=make([]market.Bar,0,len(p.Bars))
	ends:=make([]int64,0,len(p.Bars))
	for _,o:=range p.Bars{
		b:=o.Bar
		var price [4]float64
		for i,v:=range []string{b.Open,b.High,b.Low,b.Close}{
			f,e:=strconv.ParseFloat(v,64);if e!=nil||f<=0||math.IsNaN(f)||math.IsInf(f,0){return nil,v3feed.ErrInvalid};price[i]=f
		}
		if b.Volume>9007199254740991{return nil,v3feed.ErrInvalid}
		finality:=uint8(market.FinalityUnknown)
		if b.Confirmed!=nil{if *b.Confirmed{finality=market.FinalityConfirmed}else{finality=market.FinalityProvisional}}
		bars=append(bars,market.Bar{T:b.OpenAt,O:price[0],H:price[1],L:price[2],C:price[3],V:float64(b.Volume),Finality:finality})
		// Only bucket geometry; no inference of provider close/finality.
		ends=append(ends,b.OpenAt+60000)
	}
	if s.interval!="1m"{
		var e error
		bars,e=aggregateV3ChartBars(bars,ends,s.interval,now.UnixMilli())
		if e!=nil{return nil,e}
	}
	if len(bars)==0{return nil,errors.New("Hub V3 has no cached raw rows for this chart")}
	return slices.Clone(bars[max(0,len(bars)-s.limit):]),ctx.Err()
}

// Incremental rollover is the default. The explicit full-window option
// uses the same rolling integrity checks. Neither path fetches providers.
func(s *v3ChartSession) rollRawMinute(ctx context.Context,now time.Time)([]market.Bar,bool,error){
	if !s.rawMinute{return nil,false,v3feed.ErrInvalid}
	i:=rawMinuteWindow(s.days,now)
	if i.End<=s.prior.Interval.End{return nil,false,v3feed.ErrResync}
	var next v3feed.Checkpoint
	var e error
	recovered:=false
	if s.incrementalRawRoll{
		next,e=s.client.RollRawMinute(ctx,s.prior,i)
		if v3feed.RawRollRecoverable(e)&&ctx.Err()==nil&&s.reserveRawRecovery(now){
			next,e=s.client.RecoverRawMinute(ctx,s.prior,i,e)
			recovered=e==nil
		}
	}else{next,e=s.client.Load(ctx,s.prior.Dataset,i)}
	if e!=nil{return nil,false,e}
	if e=v3feed.ValidateRollingSnapshot(s.prior,next);e!=nil{return nil,false,e}
	bars,e:=s.rawBars(ctx,next,time.Now())
	if e!=nil{return nil,false,e}
	if e=ctx.Err();e!=nil{return nil,false,e}
	s.prior=next
	if recovered{s.rawRecoverySuccesses++}
	return bars,true,nil
}

// A rollover may advance only the cursor/range. Do not invalidate analysis,
// replay or indicators unless the source rows or actual chart projection
// changed. Compare full raw observations (including receipt and finality),
// not just float OHLCV: equal displayed prices can hide a real revision.
// Call only after the ordinary rolling/revision validation has succeeded.
func v3RawRefreshUnchanged(before,after v3feed.Checkpoint,shown,next []market.Bar)bool{
	return before.Dataset==after.Dataset&&reflect.DeepEqual(before.Bars,after.Bars)&&slices.Equal(shown,next)
}

// Keep the latest accepted quote basis attached to the shared feed even
// when the displayed historical series did not need replacing.
func(a *application) refreshV3QuoteBasis(ctx context.Context,f *sharedFeed,b *v3feed.QuotePreviewBasis){
	a.post(func(){
		if ctx.Err()!=nil||a.feeds[f.key]!=f{return}
		f.v3QuoteBasis=b
	})
}

// Attempts, not successes, consume the finite per-session budget.
// Recovery shares the current poll context and its deadline.
func(s *v3ChartSession) reserveRawRecovery(now time.Time)bool{
	if s.rawRecoveryAttempts>=2||(!s.rawRecoveryLast.IsZero()&&now.Sub(s.rawRecoveryLast)<5*time.Minute){return false}
	s.rawRecoveryAttempts++
	s.rawRecoveryLast=now
	return true
}

func rawRollMode(value string)(bool,error){
	switch value{
	case "","1":return true,nil
	case "0":return false,nil
	default:return false,errors.New("OPENBAR_V3_INCREMENTAL_RAW_ROLL must be 0 or 1")
	}
}
