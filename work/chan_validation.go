package main

import (
	"context"
	"cmp"
	"math"
	"slices"
	"time"

	"candle/market"
)

const chanValidationProtocol = "forecast-validation-local-2"
const chanValidationMaxBars = 2400

type chanValidationCosts struct { FeeBPS, SlipBPS float64 }
type chanValidationOutcome struct {
	Fold, Publication, Condition, Entry, Exit int
	Side, Status string
	Shadow bool
	EntryPrice, ExitPrice, NetPct, NetR float64
	Forecast chanForecastSide
	Minute chanMinuteEvidence
}
type chanValidationWindow struct {
	Number, Start, End int
	Neutral, Unavailable int
	HigherReady, HigherUnavailable int
	Baseline, Shadow []chanValidationOutcome
}
type chanValidationReport struct {
	Protocol, Model, Analysis, Parameters, Regime string
	Context chanForecastContext
	Session string
	Old bool
	Costs chanValidationCosts
	Count,Warmup int
	First,Last int64
	Hash uint64
	Status string
	InputIssue *chanValidationInputIssue
	HigherInterval,HigherMethod string
	HigherCount int
	HigherHash uint64
	Windows []chanValidationWindow
}
type chanValidationStats struct { Published,Completed,Wins int; MeanR,MeanPct float64 }

// A rejected input is diagnostic only; the original bars are never repaired,
// reordered, silently discarded or passed to the research simulator.
type chanValidationInputIssue struct {
	Reason string
	Row int // 1-based index in the validation window
	Bar market.Bar
	PreviousTime int64
}

func chanValidationInvalidInput(bars []market.Bar, available func(market.Bar) int64) *chanValidationInputIssue {
	// Preserve the original two-pass validation order and strictness.
	for i, b := range bars {
		reason := ""
		switch {
		case !chanBarValidOHLCV(b):
			reason = "invalid-ohlcv"
		case i > 0 && b.T == bars[i-1].T:
			reason = "duplicate-time"
		case i > 0 && b.T < bars[i-1].T:
			reason = "out-of-order"
		}
		if reason != "" {
			issue := &chanValidationInputIssue{Reason: reason, Row: i+1, Bar: b}
			if i > 0 { issue.PreviousTime = bars[i-1].T }
			return issue
		}
	}
	for i, b := range bars {
		if available(b) <= b.T {
			return &chanValidationInputIssue{Reason: "invalid-session-close", Row: i+1, Bar: b}
		}
	}
	return nil
}

// Research only. Reuse the production condition state machine, then
// deliberately separate confirmation from the next-bar hypothetical fill.
func chanValidateFrozen(bars []market.Bar,start,end,fold int,f chanForecast,cost chanValidationCosts,available func(market.Bar)int64,adjacent func(market.Bar,market.Bar)bool,cn bool, review ...func(market.Bar,bool,float64,float64)chanMinuteEvidence)chanValidationOutcome{
	p:=f.Long
	if f.Direction=="short"{p=f.Short}
	r:=chanValidationOutcome{Fold:fold,Publication:start,Condition:-1,Entry:-1,Exit:-1,Side:f.Direction,Status:"untriggered",Shadow:f.Regime.Status=="ready"&&f.Regime.State=="trend",Forecast:p}
	if !validChanForecastGeometry(p)||f.StructureAsOf!=available(bars[start])||f.StructureAsOf<=bars[start].T{r.Status="unavailable";return r}
	s:=chanForecastSnapshot{Side:f.Direction,Forecast:f,Status:"waiting",Created:f.StructureAsOf,Through:bars[start].T,PreviousClose:bars[start].C}
	for i:=start+1;i<=end;i++{
		if !adjacent(bars[i-1],bars[i]){r.Status="data-gap";return r}
		s.advance(bars[i])
		if s.terminal(){r.Status=s.Reason;return r}
		if s.Status=="triggered"{r.Condition=i;break}
	}
	if r.Condition<0{return r}
	if cn&&p.Side=="short"{r.Status="ineligible-short";return r}
	i:=r.Condition+1
	if i>end{r.Status="no-next-bar";return r}
	if !adjacent(bars[i-1],bars[i]){r.Status="data-gap";return r}
	if bars[i].T<available(bars[i-1]){r.Status="unavailable-entry";return r}
	sign:=1.0
	if p.Side=="short"{sign=-1}
	slip,fee:=cost.SlipBPS/10000,cost.FeeBPS/10000
	entry:=bars[i].O*(1+sign*slip)
	if entry<p.ZoneLow||entry>p.ZoneHigh{r.Status="skipped-entry";return r}
	r.Entry,r.EntryPrice,r.Status=i,entry,"open"
	// Shanghai local session dates; coarse weekly/monthly entry bars also
	// cannot establish T+1 eligibility. Do not credit an uncertain exit.
	cnDay:=func(ms int64)int64{return (ms+8*3600000)/86400000}
	for j:=i;j<=end;j++{
		b:=bars[j]
		if j>i&&!adjacent(bars[j-1],b){r.Status="data-gap";return r}
		stop:=sign*(b.L-p.InvalidationPrice)<=0
		target:=sign*(b.H-p.Targets[1].Price)>=0
		if sign<0{stop=b.H>=p.InvalidationPrice;target=b.L<=p.Targets[1].Price}
		if !stop&&!target{continue}
		if cn&&(cnDay(b.T)==cnDay(bars[i].T)||j==i&&(f.Context.Interval=="1w"||f.Context.Interval=="1M")){r.Status="restricted-exit";return r}
		r.Exit=j
		raw:=p.InvalidationPrice
		switch{
		case sign*(b.O-p.InvalidationPrice)<=0:raw=b.O
		case sign*(b.O-p.Targets[1].Price)>=0:raw=p.Targets[1].Price
		case stop&&target:
			if len(review)==0{r.Status="ambiguous-exit";return r}
			r.Minute=review[0](b,sign>0,p.InvalidationPrice,p.Targets[1].Price)
			if r.Minute.Status!="minute"{r.Status="ambiguous-exit";return r}
			raw=r.Minute.Price
		case target:raw=p.Targets[1].Price
		}
		exit:=raw*(1-sign*slip)
		net:=sign*(exit-entry)-(entry+exit)*fee
		r.ExitPrice,r.NetPct,r.NetR,r.Status=exit,100*net/entry,net/math.Abs(entry-p.InvalidationPrice),"closed"
		return r
	}
	return r
}

// Earliest entry, then earliest publication. No future-return selection.
// Unknown/open positions occupy the rest of the fold.
func chanValidationSinglePosition(rows []chanValidationOutcome,shadow bool)[]chanValidationOutcome{
	out:=make([]chanValidationOutcome,0,len(rows))
	for _,r:=range rows{if !shadow||r.Shadow{out=append(out,r)}}
	slices.SortStableFunc(out,func(a,b chanValidationOutcome)int{
		ai,bi:=a.Entry,b.Entry
		if ai<0{ai=math.MaxInt};if bi<0{bi=math.MaxInt}
		return cmp.Or(cmp.Compare(ai,bi),cmp.Compare(a.Publication,b.Publication))
	})
	busy:=-1
	for i,r:=range out{
		if r.Entry<0{continue}
		if r.Entry<=busy{
			r.Status="overlap-rejected";r.Minute=chanMinuteEvidence{};r.Entry,r.Exit=-1,-1;r.EntryPrice,r.ExitPrice,r.NetPct,r.NetR=0,0,0,0;out[i]=r;continue
		}
		busy=r.Exit
		if busy<0{busy=math.MaxInt}
	}
	slices.SortStableFunc(out,func(a,b chanValidationOutcome)int{return cmp.Compare(a.Publication,b.Publication)})
	return out
}

func summarizeChanValidation(rows []chanValidationOutcome)chanValidationStats{
	s:=chanValidationStats{Published:len(rows)}
	for _,r:=range rows{
		if r.Status!="closed"{continue}
		s.Completed++;s.MeanR+=r.NetR;s.MeanPct+=r.NetPct
		if r.NetR>0{s.Wins++}
	}
	if s.Completed>0{s.MeanR/=float64(s.Completed);s.MeanPct/=float64(s.Completed)}
	return s
}

func buildChanValidation(bars []market.Bar,ctx chanForecastContext,session string,old bool, review ...func(market.Bar,bool,float64,float64)chanMinuteEvidence)chanValidationReport{
	return buildChanValidationWithHigher(bars,ctx,session,old,chanValidationHigherInput{},review...)
}

func buildChanValidationWithHigher(bars []market.Bar,ctx chanForecastContext,session string,old bool,higherInput chanValidationHigherInput,review ...func(market.Bar,bool,float64,float64)chanMinuteEvidence)chanValidationReport{
	return buildChanValidationContext(context.Background(),bars,ctx,session,old,higherInput,review...)
}

func buildChanValidationContext(work context.Context,bars []market.Bar,ctx chanForecastContext,session string,old bool,higherInput chanValidationHigherInput,review ...func(market.Bar,bool,float64,float64)chanMinuteEvidence)chanValidationReport{
	r:=chanValidationReport{Protocol:chanValidationProtocol,Model:chanForecastModelVersion,Analysis:chanAnalysisRuleVersion,Parameters:chanForecastParamVersion,Context:ctx,Session:session,Old:old,Costs:chanValidationCosts{5,3},Count:len(bars),Status:"insufficient-history"}
	if work.Err()!=nil{r.Status="cancelled";return r}
	if len(bars)==0{return r}
	r.First,r.Last,r.Hash=bars[0].T,bars[len(bars)-1].T,chanBarsHash(bars)
	r.Warmup=max(60,len(bars)*40/100)
	if len(bars)-r.Warmup<30{return r}
	if market.IsListed(ctx.Symbol)&&ctx.Source!="hub"{r.Status="unverified-feed";return r}
	available:=func(b market.Bar)int64{
		if market.IsListed(ctx.Symbol){if t,ok:=chanListedClose(ctx.Symbol,session,ctx.Interval,b.T);ok{return t};return 0}
		return chanBarAvailableAt(chanForecastBar{Bar:b},ctx.Interval)
	}
	if issue := chanValidationInvalidInput(bars, available); issue != nil {
		r.Status, r.InputIssue = "invalid-input", issue
		return r
	}
	r.HigherInterval=chanHigherInterval(ctx.Market,ctx.Symbol,ctx.Interval)
	if higherInput.Interval!=r.HigherInterval{higherInput=chanValidationHigherInput{}}
	if len(higherInput.Rows)==0{
		if derived:=deriveChanValidationHigher(bars,ctx,r.HigherInterval);len(derived)>0{
			higherInput=chanValidationHigherInput{Interval:r.HigherInterval,Method:"complete-primary-aggregation",Rows:derived}
		}
	}
	r.HigherMethod=higherInput.Method
	if r.HigherMethod==""{r.HigherMethod="unavailable"}
	r.HigherCount=len(higherInput.Rows)
	if r.HigherCount>0{r.HigherHash=chanBarsHash(higherInput.Rows)}
	higherAt:=newChanValidationHigher(higherInput,ctx,session,old)
	adjacent:=func(a,b market.Bar)bool{return chanBreakoutAdjacent(ctx.Symbol,session,ctx.Source,ctx.Interval,a,b)}
	fbars:=make([]chanForecastBar,len(bars))
	for i,b:=range bars{fbars[i]=chanForecastBar{Bar:b}}
	n:=len(bars)-r.Warmup
	for fold:=0;fold<3;fold++{
		start,end:=r.Warmup+n*fold/3,r.Warmup+n*(fold+1)/3-1
		w:=chanValidationWindow{Number:fold+1,Start:start,End:end}
		var candidates []chanValidationOutcome
		for i:=start;i<=end;i++{
			if work.Err()!=nil{r.Status="cancelled";r.Windows=nil;return r}
			prefix:=bars[:i+1]
			c:=ctx;c.AsOf=available(bars[i])
			h:=higherAt(c.AsOf)
			if h.Status=="ready"{w.HigherReady++}else{w.HigherUnavailable++}
			f:=buildChanForecastWithClock(fbars[:i+1],chanValidationAnalysis(prefix,c,old,h),c,func(b chanForecastBar,_ string)int64{return available(b.Bar)})
			r.Regime=f.Regime.Version
			if f.Status!="ready"||f.Mode!="structure"{w.Unavailable++;continue}
			if f.Direction=="neutral"{w.Neutral++;continue}
			candidates=append(candidates,chanValidateFrozen(bars,i,end,fold+1,f,r.Costs,available,adjacent,ctx.Market=="cn",review...))
		}
		w.Baseline=chanValidationSinglePosition(candidates,false)
		w.Shadow=chanValidationSinglePosition(candidates,true)
		r.Windows=append(r.Windows,w)
	}
	if work.Err()!=nil{r.Status="cancelled";r.Windows=nil;return r}
	r.Status="unvalidated"
	return r
}

func chanValidationTimestamp(ms int64)string{return time.UnixMilli(ms).UTC().Format(time.RFC3339)}
