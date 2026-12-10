package main

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"candle/market"
)

const chanDirectionProtocol = "direction-forward-12-v1"
const chanDirectionHorizon = 12
const chanDirectionMaxBooks = 128

type chanDirectionObservation struct {
	Anchor savedChanBar
	Published int64
	Prediction,Baseline string
}

type chanDirectionBook struct {
	Feed,Version string
	LastAnchor int64
	Pending []chanDirectionObservation
	Seen,Matured,Gap,Abstained,Calls,Hits,Pairs,PairedHits,BaselineHits int
	SeparateThrough int64
	SeparatePairs,WinsOnly,LossesOnly int
}

func(b chanDirectionBook) key()string{return b.Feed+"|"+b.Version}
func validDirection(d string)bool{return d=="long"||d=="short"||d=="neutral"}
func(b chanDirectionBook)valid(key string)bool{
	if key!=b.key()||b.Feed==""||b.Version==""||b.LastAnchor<=0||len(b.Pending)>64{return false}
	for _,n:=range []int{b.Seen,b.Matured,b.Gap,b.Abstained,b.Calls,b.Hits,b.Pairs,b.PairedHits,b.BaselineHits,b.SeparatePairs,b.WinsOnly,b.LossesOnly}{if n<0{return false}}
	if b.Seen!=b.Matured+b.Gap+len(b.Pending)||b.Matured!=b.Abstained+b.Calls||b.Hits>b.Calls||b.Pairs>b.Calls||b.PairedHits>b.Pairs||b.BaselineHits>b.Pairs||b.SeparatePairs>b.Pairs||b.WinsOnly+b.LossesOnly>b.SeparatePairs{return false}
	var last int64
	for _,r:=range b.Pending{
		if r.Anchor.T<=last||r.Anchor.T>b.LastAnchor||r.Published<=r.Anchor.T||!chanBarValidOHLCV(r.Anchor.toMarketBar())||!validDirection(r.Prediction)||(r.Baseline!=""&&!validDirection(r.Baseline)){return false}
		last=r.Anchor.T
	}
	return true
}

func chanDirectionOf(end,start float64)string{
	if end>start{return "long"}
	if end<start{return "short"}
	return "neutral"
}

func chanDirectionVersion(f chanForecast)string{
	if f.ModelVersion==""||f.AnalysisVersion==""||f.ParamVersion==""||f.Regime.Version==""{return ""}
	return strings.Join([]string{chanDirectionProtocol,f.ModelVersion,f.AnalysisVersion,f.ParamVersion,f.Regime.Version}," / ")
}

// Settle solely from completed candles starting after publication. An
// observation that lost its anchor or continuity is never a hit or miss.
func settleChanDirection(r chanDirectionObservation,bars []market.Bar,adjacent func(market.Bar,market.Bar)bool)(status,outcome string,first,end int64){
	at,ok:=slices.BinarySearchFunc(bars,r.Anchor.T,func(b market.Bar,t int64)int{return cmp.Compare(b.T,t)})
	if !ok{
		if len(bars)>0&&bars[len(bars)-1].T>=r.Anchor.T{return "gap","",0,0}
		return
	}
	if savedBarFrom(bars[at])!=r.Anchor{return "gap","",0,0}
	begin:=-1
	for i:=at+1;i<len(bars);i++{
		if !chanBarValidOHLCV(bars[i])||!adjacent(bars[i-1],bars[i]){return "gap","",0,0}
		if begin<0&&bars[i].T>=r.Published{begin=i}
		if begin>=0&&i-begin+1==chanDirectionHorizon{return "matured",chanDirectionOf(bars[i].C,bars[begin].O),bars[begin].T,bars[i].T}
	}
	return
}

// Pure replacement. Every anchor is published once per feed/model; pending
// observations do not depend on which trade plan is displayed or triggered.
func advanceChanDirection(b chanDirectionBook,bars []market.Bar,adjacent func(market.Bar,market.Bar)bool,f *chanForecast,now int64)(chanDirectionBook,bool){
	if len(bars)==0{return b,false}
	changed:=false
	pending:=make([]chanDirectionObservation,0,len(b.Pending)+1)
	for _,r:=range b.Pending{
		status,outcome,first,end:=settleChanDirection(r,bars,adjacent)
		if status==""{pending=append(pending,r);continue}
		changed=true
		if status=="gap"{b.Gap++;continue}
		b.Matured++
		if r.Prediction=="neutral"{b.Abstained++;continue}
		b.Calls++
		hit:=r.Prediction==outcome
		if hit{b.Hits++}
		if r.Baseline==""||r.Baseline=="neutral"{continue}
		baseHit:=r.Baseline==outcome
		b.Pairs++
		if hit{b.PairedHits++}
		if baseHit{b.BaselineHits++}
		if first<=b.SeparateThrough{continue}
		b.SeparateThrough=end
		b.SeparatePairs++
		if hit&&!baseHit{b.WinsOnly++}
		if !hit&&baseHit{b.LossesOnly++}
	}
	last:=bars[len(bars)-1]
	if f!=nil&&f.Status=="ready"&&validDirection(f.Direction)&&chanDirectionVersion(*f)==b.Version&&f.LastClosedTime==last.T&&f.LastClosedPrice==last.C&&f.StructureAsOf>last.T&&f.StructureAsOf<=now&&f.AsOf<=now&&last.T>b.LastAnchor&&len(pending)<64{
		r:=chanDirectionObservation{Anchor:savedBarFrom(last),Published:now,Prediction:f.Direction}
		if len(bars)>chanDirectionHorizon{
			tail:=bars[len(bars)-chanDirectionHorizon-1:]
			intact:=true
			for i,v:=range tail{if !chanBarValidOHLCV(v)||i>0&&!adjacent(tail[i-1],v){intact=false;break}}
			if intact{r.Baseline=chanDirectionOf(last.C,tail[0].C)}
		}
		pending=append(pending,r)
		b.LastAnchor=last.T
		b.Seen++
		changed=true
	}
	if changed{b.Pending=pending}
	return b,changed
}

func(a *application)syncChanDirection(s *series,bars []market.Bar,old bool,scope string,fresh bool){
	store:=&a.forecastStore
	if store.loadErr!=nil{return}
	f:=s.forecastDraft
	session:=analysisSessionTag(a,a.symbol)
	feed:=fmt.Sprintf("%s|%s|%s|%s|%s",chanPlanStoreKey(a.symbol,a.interval,old,a.chanRTH(),scope),session,f.Context.Market,f.Context.Source,f.Context.Adjustment)
	version:=chanDirectionVersion(f)
	source:=f.Context.Source
	trusted:=source=="hub"||(!market.IsListed(a.symbol)&&source=="")
	// Crypto uses its native exchange identity; no vote for unverified listed
	// fallback routes. Replay never writes the live score book.
	if !trusted{return}
	if fresh&&len(bars)>0&&f.Context.Symbol==a.symbol&&f.Context.Interval==a.interval{
		_,actualSource,basis:=a.chanMarketIdentity()
		trusted=actualSource==source&&basis==f.Context.Adjustment
		now:=chanForecastSnapshotNow()+a.clock
		last:=bars[len(bars)-1]
		closeAt:=chanForecastAvailableAt(a.symbol,session,source,chanForecastBar{Bar:last},a.interval)
		if source=="hub"&&market.IsListed(a.symbol){
			verified,ok:=chanListedClose(a.symbol,session,a.interval,last.T)
			trusted=trusted&&ok&&verified==closeAt
		}
		inputKey:=fmt.Sprintf("%s|%s|%d|%x|%s",feed,version,last.T,analysisBarsHash(bars),f.Status)
		if trusted&&closeAt<=now&&f.StructureAsOf==closeAt&&inputKey!=s.directionInputKey{
			s.directionInputKey=inputKey
			valid:=true
			for i,v:=range bars{if !chanBarValidOHLCV(v)||i>0&&v.T<=bars[i-1].T{valid=false;break}}
			if valid{
				adj:=func(x,y market.Bar)bool{return chanBreakoutAdjacent(a.symbol,session,source,a.interval,x,y)}
				next:=maps.Clone(store.directionBooks)
				if next==nil{next=map[string]chanDirectionBook{}}
				currentKey:=feed+"|"+version
				if version!=""{
					if _,ok:=next[currentKey];!ok&&len(next)<chanDirectionMaxBooks{next[currentKey]=chanDirectionBook{Feed:feed,Version:version}}
				}
				changed:=false
				for key,b:=range next{
					if b.Feed!=feed{continue}
					var draft *chanForecast
					if key==currentKey{draft=&f}
					if updated,ok:=advanceChanDirection(b,bars,adj,draft,now);ok&&updated.valid(key){next[key]=updated;changed=true}
					if next[key].Seen==0{delete(next,key)}
				}
				if changed{
					before:=store.directionBooks
					store.directionBooks=next
					if err:=store.save();err!=nil{store.directionBooks=before;s.directionErr=err.Error()}else{s.directionErr=""}
				}
			}
		}
	}
	for _,b:=range store.directionBooks{if b.Feed==feed{s.directionBooks=append(s.directionBooks,b)}}
	slices.SortFunc(s.directionBooks,func(a,b chanDirectionBook)int{return strings.Compare(a.Version,b.Version)})
}
