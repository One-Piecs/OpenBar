package chanlun

import (
	"math"

	"candle/market"
)

const advancedMomentumWarmup = 35

func advancedFinite(x float64) bool { return !math.IsNaN(x) && !math.IsInf(x,0) }

// advancedHistogram computes the independent Advanced 12/26/9 MACD from
// original closed closes. Never reuse or change Legacy momentum. Weighted
// EMA updates avoid unnecessary intermediate multiplication overflow.
func advancedHistogram(bars []market.Bar) ([]float64,bool) {
	if len(bars)==0{return nil,false}
	h:=make([]float64,len(bars))
	fast,slow,dea:=bars[0].C,bars[0].C,0.0
	if !advancedFinite(fast)||fast<=0{return nil,false}
	for i:=1;i<len(bars);i++ {
		c:=bars[i].C
		if !advancedFinite(c)||c<=0{return nil,false}
		fast+=(c-fast)*(2.0/13.0)
		slow+=(c-slow)*(2.0/27.0)
		dif:=fast-slow
		dea+=(dif-dea)*(2.0/10.0)
		h[i]=2*(dif-dea)
		if !advancedFinite(h[i]){return nil,false}
	}
	return h,true
}

// advancedLegMetric is the endpoint-inclusive numeric primitive, separate
// from signal eligibility. Reference diagnostics may evaluate early or
// provisional legs; only advancedMomentumRatio admits signal evidence.
// No floor, display rounding, merged-tail extension or half-area mapping.
func advancedLegMetric(h []float64,l Leg,mode string)(float64,bool) {
	a,b:=l.From.Index,l.To.Index
	if a<0||b<=a||b>=len(h)||!Positive(l.From.Price)||!Positive(l.To.Price)||l.From.Price==l.To.Price{return 0,false}
	up:=advancedUp(l)
	var sum,peak,full float64
	for _,v:=range h[a:b+1] {
		if !advancedFinite(v){return 0,false}
		abs:=math.Abs(v)
		full+=abs
		if up&&v>0||!up&&v<0 {sum+=abs;peak=max(peak,abs)}
	}
	var value float64
	switch mode {
	case MomentumDirectionalArea:value=sum
	case MomentumPeak:value=peak
	case MomentumFullArea:value=full
	case MomentumSlope:value=math.Abs(l.To.Price-l.From.Price)/max(l.To.Price,l.From.Price)/float64(b-a+1)
	default:return 0,false
	}
	return value,advancedFinite(value)&&value>=0
}

// advancedMomentumRatio compares confirmed, non-overlapping same-direction
// legs within an admitted continuous block. A false result means null ratio;
// zero numerator is valid, zero or nonfinite denominator is not.
func advancedMomentumRatio(h []float64,in,out Leg,mode string)(float64,bool) {
	if len(h)<advancedMomentumWarmup||in.From.Index<advancedMomentumWarmup-1||out.From.Index<advancedMomentumWarmup-1||
		!advancedValidLeg(in,len(h))||!advancedValidLeg(out,len(h))||in.To.Index>out.From.Index||
		advancedUp(in)!=advancedUp(out){return 0,false}
	a,ok:=advancedLegMetric(h,in,mode)
	b,ok2:=advancedLegMetric(h,out,mode)
	if !ok||!ok2||a<=0{return 0,false}
	r:=b/a
	return r,advancedFinite(r)
}
