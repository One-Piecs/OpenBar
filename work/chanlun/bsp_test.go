package chanlun

import (
	"math"
	"testing"
	"candle/market"
)

// Abstract connected structure + explicitly synthetic histogram evidence.
// Not an OHLCV-to-BSP end-to-end positive; those are required in M2-05.
func m2FirstFixture(t *testing.T,prices []float64,ends []int,mirror bool,offset int,ratio float64)([]market.Bar,[]int64,[]Leg,[]Leg,[]ZoneMeta,[]float64,AdvancedConfig){
	t.Helper()
	prices=append([]float64(nil),prices...)
	if mirror{for i:=range prices{prices[i]=260-prices[i]}}
	b,p,s:=m1Structure(prices,ends)
	if offset>0{
		prefix:=make([]market.Bar,offset)
		for i:=range prefix{prefix[i]=market.Bar{T:b[0].T-int64(offset-i)*60000,O:100,H:101,L:99,C:100,V:100}}
		b=append(prefix,b...)
		shift:=func(l *Leg){l.From.Index+=offset;l.To.Index+=offset;l.Span.Low.Index+=offset;l.Span.High.Index+=offset;l.Known+=offset}
		for i:=range p{shift(&p[i])};for i:=range s{shift(&s[i])}
	}
	a:=make([]int64,len(b));h:=make([]float64,len(b))
	for i,x:=range b{a[i]=x.T+60000}
	cfg:=DefaultAdvancedConfig();id,e:=cfg.Identity();if e!=nil{t.Fatal(e)}
	z:=advancedCenters(p,s,b,id,cfg.ZoneMode)
	if len(z)>0 {
		last:=z[len(z)-1]
		sign:=1.0;if mirror{sign=-1}
		if last.Enter!=nil {for j:=last.Enter.From;j<=last.Enter.To;j++{h[j]=100*sign}}
		if last.Exit!=nil {for j:=last.Exit.From;j<=last.Exit.To;j++{h[j]=100*ratio*sign}}
	}
	return b,a,p,s,z,h,cfg
}
func TestChanAdvancedFirstPointEligibility(t *testing.T){
	prices:=[]float64{90,120,95,110,100,123,102,135,130,140}
	for _,mirror:=range []bool{false,true}{
		for _,ratio:=range []float64{.7,.85,.86}{
			b,a,p,s,z,h,cfg:=m2FirstFixture(t,prices,[]int{6},mirror,40,ratio)
			got:=advancedB1Eligibility(b,a,p,s,z,h,cfg)
			if ratio>.85{if len(got)!=0{t.Fatal("weakness threshold ignored")};continue}
			if len(got)!=1{t.Fatalf("missing eligibility mirror=%t ratio=%g zones=%+v",mirror,ratio,z)}
			g:=got[0];want,side:="S1","sell";if mirror{want,side="B1","buy"}
			if g.Type!=want||g.Side!=side||g.Trend||g.OwnerID!=z[0].OwnerID||g.LegID!=z[0].Exit.ID||g.ZoneID!=z[0].ID||
				g.EndIndex!=p[6].To.Index||g.KnownIndex<s[0].Known||g.KnownAt!=a[g.KnownIndex]||
				g.Status!="candidate"||g.ConfirmedIndex!=-1||g.ConfirmedAt!=0||g.Ratio==nil||!m1PriceEqual(*g.Ratio,ratio)||
				len(g.EvidenceLegIDs)!=len(z[0].MemberIDs)+2{t.Fatalf("bad eligibility: %+v",g)}
			again:=advancedB1Eligibility(b,a,p,s,z,h,cfg)
			if len(again)!=1||again[0].ID!=g.ID{t.Fatal("unstable BSP identity")}
		}
	}
}

func TestChanAdvancedFirstPointRejectsInvalidStructure(t *testing.T){
	base:=[]float64{90,120,95,110,100,123,102,135,130,140}
	for _,mirror:=range []bool{false,true}{
		for _,reason:=range []string{"warmup","not-last","no-new-extreme","equal-extreme","pending","no-entry","disconnected","unknown-owner","zero-denominator","nonfinite"}{
			prices:=append([]float64(nil),base...);offset:=40;ends:=[]int{6}
			switch reason{
			case "warmup":offset=0
			case "not-last":ends=[]int{8}
			case "no-new-extreme":prices[7]=122;prices[8]=115
			case "equal-extreme":prices[7]=123;prices[8]=115
			}
			b,a,p,s,z,h,cfg:=m2FirstFixture(t,prices,ends,mirror,offset,.7)
			if len(z)==0{t.Fatalf("negative fixture lacks center %s",reason)}
			switch reason{
			case "pending":z[0].State="pending";z[0].ClosedKnown=nil
			case "no-entry":z[0].Enter=nil
			case "disconnected":p[3].From.Index++
			case "unknown-owner":s[0].Confirmed=false
			case "zero-denominator":for i:=range h{h[i]=0}
			case "nonfinite":h[z[0].Enter.From]=math.NaN()
			}
			if got:=advancedB1Eligibility(b,a,p,s,z,h,cfg);len(got)!=0{t.Fatalf("accepted %s mirror=%t: %+v",reason,mirror,got)}
		}
	}
}

func TestChanAdvancedFirstPointTrendDistinction(t *testing.T){
	prices:=[]float64{90,120,95,110,100,150,130,145,135,170}
	for _,mirror:=range []bool{false,true}{
		b,a,p,s,z,h,cfg:=m2FirstFixture(t,prices,[]int{8},mirror,40,.7)
		if len(z)!=2{t.Fatalf("expected two nonoverlapping centers: %+v",z)}
		got:=advancedB1Eligibility(b,a,p,s,z,h,cfg)
		if len(got)!=1||!got[0].Trend||got[0].ZoneID!=z[1].ID{t.Fatalf("trend eligibility %+v",got)}
		z[1].State="pending"
		if got=advancedB1Eligibility(b,a,p,s,z,h,cfg);len(got)!=0{t.Fatal("skipped latest invalid center")}
	}
}
