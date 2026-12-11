package chanlun

import (
	"math"
	"testing"

	"candle/market"
)

func m2Leg(a,b int,p,q float64)Leg{
	from,to:=Point{a,p},Point{b,q}
	r:=Range{from,to};if p>q{r=Range{to,from}}
	return Leg{From:from,To:to,Span:r,Known:b+1,Confirmed:true}
}

func TestChanAdvancedMomentumDefinitions(t *testing.T){
	h:=[]float64{100,-2,3,4,-1,100}
	up,down:=m2Leg(1,4,90,110),m2Leg(1,4,110,90)
	for _,tc:=range []struct{mode string;u,d float64}{
		{MomentumDirectionalArea,7,3},{MomentumPeak,4,2},{MomentumFullArea,10,10},
		{MomentumSlope,20.0/110/4,20.0/110/4},
	}{
		for _,x:=range []struct{l Leg;want float64}{{up,tc.u},{down,tc.d}}{
			got,ok:=advancedLegMetric(h,x.l,tc.mode)
			if !ok||!m1PriceEqual(got,x.want){t.Fatalf("%s got %v want %v",tc.mode,got,x.want)}
		}
	}
	for _,mode:=range []string{MomentumDirectionalArea,MomentumPeak}{
		if got,ok:=advancedLegMetric([]float64{-1,-2,-3},m2Leg(0,2,90,100),mode);!ok||got!=0{t.Fatal("unexpected floor")}
	}
	if _,ok:=advancedLegMetric(h,up,"area");ok{t.Fatal("half area accepted")}
	if _,ok:=advancedLegMetric(h,m2Leg(0,6,90,100),MomentumSlope);ok{t.Fatal("invalid endpoint")}
	h[3]=math.NaN()
	if _,ok:=advancedLegMetric(h,up,MomentumDirectionalArea);ok{t.Fatal("NaN accepted")}
}

func TestChanAdvancedMomentumWarmupRatio(t *testing.T){
	h:=make([]float64,80)
	i,x:=m2Leg(34,38,90,100),m2Leg(50,54,105,120)
	for j:=34;j<=38;j++{h[j]=20}
	for j:=50;j<=54;j++{h[j]=17}
	r,ok:=advancedMomentumRatio(h,i,x,MomentumDirectionalArea)
	if !ok||r!=.85{t.Fatalf("threshold equality %v %v",r,ok)}
	for _,tc:=range []struct{in,out Leg}{
		{m2Leg(33,38,90,100),x},{i,m2Leg(50,54,120,105)},
		{i,m2Leg(37,54,100,120)},
	}{
		if _,ok:=advancedMomentumRatio(h,tc.in,tc.out,MomentumDirectionalArea);ok{t.Fatal("invalid comparison")}
	}
	unconfirmed:=x;unconfirmed.Confirmed=false
	if _,ok:=advancedMomentumRatio(h,i,unconfirmed,MomentumDirectionalArea);ok{t.Fatal("unconfirmed comparison")}
	for j:=34;j<=38;j++{h[j]=0}
	if _,ok:=advancedMomentumRatio(h,i,x,MomentumDirectionalArea);ok{t.Fatal("zero denominator")}
	h[34]=math.Inf(1)
	if _,ok:=advancedMomentumRatio(h,i,x,MomentumFullArea);ok{t.Fatal("nonfinite denominator")}
	if _,ok:=advancedMomentumRatio(h[:34],i,x,MomentumDirectionalArea);ok{t.Fatal("short input")}
}

func TestChanAdvancedMACDInitializationAndPrefix(t *testing.T){
	b:=[]market.Bar{{C:100},{C:110},{C:105},{C:108}}
	h,ok:=advancedHistogram(b);if !ok||h[0]!=0{t.Fatal("initialization")}
	// First update independent exact rational formula.
	want:=2*(1-.2)*(10*2.0/13-10*2.0/27)
	if !m1PriceEqual(h[1],want){t.Fatalf("first H %v want %v",h[1],want)}
	for n:=1;n<=len(b);n++{
		p,ok:=advancedHistogram(b[:n]);if !ok{t.Fatal("prefix")}
		for i,v:=range p{if v!=h[i]{t.Fatal("future mutation")}}
	}
	flat:=make([]market.Bar,80);for i:=range flat{flat[i].C=123}
	f,ok:=advancedHistogram(flat);if !ok{t.Fatal("flat")}
	for _,x:=range f{if x!=0{t.Fatal("flat MACD")}}
	b[2].C=math.NaN()
	if _,ok:=advancedHistogram(b);ok{t.Fatal("nonfinite close")}
}
