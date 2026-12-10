package chanlun

import "candle/market"

// Scenario is a conditional geometry illustration, never a predicted
// timetable, trade signal, probability or an executable plan.
type Scenario struct {
	Side string
	Points [4]float64
	Boundary,Invalidation,Extension float64
	Outside,ReturnFirst bool
}

type ScenarioSet struct {
	Low,High float64
	Basis string
	Cases [3]Scenario
}

func ConditionalScenarios(bars []market.Bar,ch Chart) (ScenarioSet,bool){
	var out ScenarioSet
	if len(bars)==0{return out,false}
	for _,b:=range bars{if !BarValidOHLCV(b){return out,false}}
	price:=bars[len(bars)-1].C
	lo,hi:=price,price
	basis:="recent-range"
	for _,b:=range bars[max(0,len(bars)-20):]{lo=min(lo,b.L);hi=max(hi,b.H)}
	for i:=len(ch.Pens)-1;i>=0;i--{
		p:=ch.Pens[i]
		if p.Confirmed&&p.Known<len(bars)&&Positive(p.Span.Low.Price)&&p.Span.High.Price>p.Span.Low.Price{lo,hi=p.Span.Low.Price,p.Span.High.Price;basis="confirmed-pen";break}
	}
	if len(ch.SegmentZones)>0{
		z:=ch.SegmentZones[len(ch.SegmentZones)-1]
		if Positive(z.Low)&&z.High>z.Low&&z.Last<len(bars){lo,hi=z.Low,z.High;basis="segment-center"}
	}
	if !Positive(lo)||!Positive(hi)||hi<=lo{return out,false}
	var tr float64
	start:=max(0,len(bars)-14)
	for i:=start;i<len(bars);i++{
		b:=bars[i]
		prev:=b.O;if i>0{prev=bars[i-1].C}
		tr+=max(b.H-b.L,absScenario(b.H-prev),absScenario(b.L-prev))
	}
	r:=max(tr/float64(len(bars)-start),price*.005)
	span:=max(hi-lo,r*2)
	upTarget,downTarget:=max(hi,price)+span,max(price*.01,min(lo,price)-span)
	above,below:=price>hi,price<lo
	up:=Scenario{Side:"long",Boundary:hi,Invalidation:lo,Extension:upTarget,Outside:above,ReturnFirst:below,Points:[4]float64{price,hi+r*.6,hi,upTarget}}
	if above{up.Points=[4]float64{price,hi,max(price,hi+r*.6),upTarget}}
	down:=Scenario{Side:"short",Boundary:lo,Invalidation:hi,Extension:downTarget,Outside:below,ReturnFirst:above,Points:[4]float64{price,max(price*.01,lo-r*.6),lo,downTarget}}
	if below{down.Points=[4]float64{price,lo,max(price*.01,min(price,lo-r*.6)),downTarget}}
	mid:=lo+(hi-lo)/2
	rng:=Scenario{Side:"range",Boundary:lo,Invalidation:hi,Extension:mid,ReturnFirst:above||below,Points:[4]float64{price,hi,lo,mid}}
	if below{rng.Points=[4]float64{price,lo,hi,mid}}
	for _,s:=range []Scenario{up,down,rng}{for _,p:=range s.Points{if !Positive(p){return out,false}}}
	return ScenarioSet{lo,hi,basis,[3]Scenario{up,down,rng}},true
}

func absScenario(v float64)float64{if v<0{return -v};return v}
