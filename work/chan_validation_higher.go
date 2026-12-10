package main

import (
	"cmp"
	"slices"
	"candle/market"
	"candle/wave"
)

// Research input only. Native Hub history is pinned by the caller. The
// crypto fallback uses exact complete groups of the immutable primary bars.
type chanValidationHigherInput struct {
	Interval, Method string
	Rows []market.Bar
}

func deriveChanValidationHigher(bars []market.Bar,ctx chanForecastContext,interval string)[]market.Bar{
	if market.IsListed(ctx.Symbol)||wave.CalendarForSymbol(ctx.Symbol)!="24/7"||ctx.Source!=""{return nil}
	child,cok:=intervalOf(ctx.Interval)
	parent,pok:=intervalOf(interval)
	if !cok||!pok||child.ms<=0||parent.ms<=child.ms||parent.ms%child.ms!=0||interval=="1w"||interval=="1M"||ctx.Interval=="1w"||ctx.Interval=="1M"{return nil}
	ratio:=int(parent.ms/child.ms)
	if ratio>len(bars){return nil}
	var out []market.Bar
	for i:=0;i<len(bars);{
		start:=bars[i].T/parent.ms*parent.ms
		j:=i+1
		for j<len(bars)&&bars[j].T/parent.ms*parent.ms==start{j++}
		if j-i==ratio&&bars[i].T==start{
			b:=bars[i]
			valid:=true
			for k:=i;k<j;k++{
				x:=bars[k]
				if x.T!=start+int64(k-i)*child.ms||!chanBarValidOHLCV(x){valid=false;break}
				if k>i{b.H=max(b.H,x.H);b.L=min(b.L,x.L);b.C=x.C;b.V+=x.V}
			}
			if valid&&chanBarValidOHLCV(b){out=append(out,b)}
		}
		i=j
	}
	return out
}

// Compute only from bars whose closing timestamp is at or before the
// historical publication. Discard the run before a missing parent.
// Cache the structural vote when several child bars share a parent prefix.
func newChanValidationHigher(input chanValidationHigherInput,ctx chanForecastContext,session string,old bool)func(int64)chanHigher{
	expected:=chanHigherInterval(ctx.Market,ctx.Symbol,ctx.Interval)
	unavailable:=func(int64)chanHigher{return chanHigher{Interval:expected,Status:"unavailable"}}
	if expected==""||input.Interval!=expected||len(input.Rows)==0{return unavailable}
	type timed struct{bar market.Bar;close int64;valid bool}
	rows:=make([]timed,0,len(input.Rows))
	for i,b:=range input.Rows{
		if i>0&&b.T<=input.Rows[i-1].T{return unavailable}
		closeAt:=chanForecastAvailableAt(ctx.Symbol,session,ctx.Source,chanForecastBar{Bar:b},expected)
		valid:=chanBarValidOHLCV(b)&&closeAt>b.T
		if market.IsListed(ctx.Symbol){
			t,ok:=chanListedClose(ctx.Symbol,session,expected,b.T)
			valid=valid&&ctx.Source=="hub"&&ok&&closeAt==t
		}
		rows=append(rows,timed{b,closeAt,valid})
	}
	lastCount:=-1
	var cached chanHigher
	return func(asOf int64)chanHigher{
		result:=chanHigher{Interval:expected,Status:"insufficient"}
		end,_:=slices.BinarySearchFunc(rows,asOf,func(v timed,t int64)int{return cmp.Compare(v.bar.T,t)})
		for end>0&&rows[end-1].close>asOf{end--}
		if end!=lastCount{
			cached=result
			start:=0
			for i:=0;i<end;i++{
				if !rows[i].valid||rows[i].close>asOf{start=i+1;continue}
				if i>start&&!chanBreakoutAdjacent(ctx.Symbol,session,ctx.Source,expected,rows[i-1].bar,rows[i].bar){start=i}
			}
			bars:=make([]market.Bar,0,end-start)
			for _,row:=range rows[start:end]{bars=append(bars,row.bar)}
			cached.Bars=len(bars)
			if len(bars)>0{cached.AsOf=rows[end-1].close}
			if len(bars)>=35{
				b:=assessChan(bars,analyzeChan(bars,old))
				v:=b.Factors[0]+b.Factors[1]+b.Factors[2]
				if v>0{cached.Direction=1}else if v<0{cached.Direction=-1}
				cached.Status="ready"
			}
			lastCount=end
		}
		result=cached
		if result.Status=="ready"{
			stale:=false
			if market.IsListed(ctx.Symbol){stale=chanListedHigherStale(ctx.Symbol,session,expected,result.AsOf,asOf)}else{
				iv,ok:=intervalOf(expected)
				stale=!ok||result.AsOf>asOf||asOf-result.AsOf>2*iv.ms
			}
			if stale{result.Status="stale";result.Direction=0}
		}
		return result
	}
}

func chanValidationAnalysis(prefix []market.Bar,ctx chanForecastContext,old bool,higher chanHigher)chanForecastAnalysis{
	ch:=analyzeChan(prefix,old)
	last:=prefix[len(prefix)-1]
	input:=&chanSnapshotInput{Market:ctx.Market,Symbol:ctx.Symbol,Interval:ctx.Interval,Source:ctx.Source,Adjustment:ctx.Adjustment,HistoryHash:analysisBarsHash(prefix),Count:len(prefix),FirstTime:prefix[0].T,LastBar:last,HasLastBar:true}
	return chanForecastAnalysis{Chart:ch,Bias:assessChan(prefix,ch),LastClosedTime:last.T,RuleVersion:chanAnalysisRuleVersion,Input:input,Confluence:buildChanConfluenceSnapshot(prefix,ctx.Symbol,ctx.Interval,chanEvidence(prefix,ctx.Symbol,ctx.Interval),higher,input,ctx.AsOf)}
}
