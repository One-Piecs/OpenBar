package chanlun

import (
	"math"
	"reflect"
	"testing"
	"candle/market"
)

// Legal connected alternating pens with raw endpoint indices separated by
// five bars and confirmation after the endpoint. Segment owners use exact
// endpoint boundaries and the actual full member extent.
func m1Structure(prices []float64, ends []int)([]market.Bar,[]Leg,[]Leg) {
	n:=len(prices)*5+10
	bars:=make([]market.Bar,n)
	for i:=range bars {bars[i]=market.Bar{T:1704067200000+int64(i)*60000,O:100,H:101,L:99,C:100,V:100}}
	pens:=make([]Leg,len(prices)-1)
	for i:=range pens {
		a,b:=Point{i*5,prices[i]},Point{(i+1)*5,prices[i+1]}
		r:=Range{a,b};if a.Price>b.Price {r=Range{b,a}}
		pens[i]=Leg{From:a,To:b,Span:r,Known:b.Index+2,Confirmed:true}
	}
	var segs []Leg
	start:=0
	for _,end:=range ends{
		segs=append(segs,Leg{From:pens[start].From,To:pens[end].To,Span:chanExtent(pens[start:end+1]),Known:pens[end].Known+1,Confirmed:true})
		start=end+1
	}
	return bars,pens,segs
}
func m1Zones(t *testing.T,bars []market.Bar,pens,segs []Leg,mode string) []ZoneMeta {
	t.Helper()
	cfg:=DefaultAdvancedConfig();cfg.ZoneMode=mode
	id,e:=cfg.Identity();if e!=nil{t.Fatal(e)}
	return advancedCenters(pens,segs,bars,id,mode)
}
func TestChanAdvancedZoneNormal(t *testing.T) {
	b,p,s:=m1Structure([]float64{90,120,95,110,100,123,102,135,130,140},[]int{8})
	zs:=m1Zones(t,b,p,s,ZoneNormal)
	if len(zs)!=1 {t.Fatalf("zones=%+v",zs)}
	z:=zs[0]
	if z.ZD!=100||z.ZG!=110||z.DD!=95||z.GG!=123||len(z.MemberIDs)!=5||z.Enter==nil||z.Enter.From!=0||z.Exit==nil||z.Exit.From!=30||z.LastLeg.To!=30||z.State!="closed"||z.ClosedKnown==nil||*z.ClosedKnown<s[0].Known {
		t.Fatalf("normal: %+v",z)
	}
	// Members include the intervening same-direction pen. It can carry
	// a span extreme not present in the selected two opposite samples.
	b,p,s=m1Structure([]float64{80,115,90,110,95,120},[]int{4})
	p[2].Span.High=Point{14,112}
	zs=m1Zones(t,b,p,s,ZoneNormal)
	if len(zs)!=1||zs[0].GG!=115||zs[0].DD!=90||zs[0].ZD!=95||zs[0].ZG!=110 {t.Fatalf("all member bounds: %+v",zs)}
}
func TestChanAdvancedZoneBoundaries(t *testing.T) {
	b,p,s:=m1Structure([]float64{80,100,90,110,100,120},[]int{4})
	if got:=m1Zones(t,b,p,s,ZoneNormal);len(got)!=0 {t.Fatalf("touch formed: %+v",got)}
	b,p,s=m1Structure([]float64{90,110,95,125,100,115,85},[]int{2,5})
	if got:=m1Zones(t,b,p,s,ZoneNormal);len(got)!=0 {t.Fatalf("cross-owner normal: %+v",got)}
	s[0].Confirmed=false
	if got:=m1Zones(t,b,p,s,ZoneOverSeg);len(got)!=0 {t.Fatalf("unknown owner: %+v",got)}
	s[0].Confirmed=true
	p[2].Confirmed=false
	if got:=m1Zones(t,b,p,s,ZoneOverSeg);len(got)!=0 {t.Fatalf("bridged unconfirmed pen: %+v",got)}
	p[2].Confirmed=true
	p[2].From.Index++
	if got:=m1Zones(t,b,p,s,ZoneOverSeg);len(got)!=0 {t.Fatalf("bridged disconnected pen: %+v",got)}
}
func TestChanAdvancedZoneOverSeg(t *testing.T) {
	b,p,s:=m1Structure([]float64{90,110,95,125,100,115,85},[]int{2,5})
	zs:=m1Zones(t,b,p,s,ZoneOverSeg)
	if len(zs)!=1 {t.Fatalf("zones=%+v",zs)}
	z:=zs[0]
	if z.ZD!=100||z.ZG!=110||z.DD!=95||z.GG!=125||len(z.MemberIDs)!=4||z.LastLeg.To!=25||
		z.State!="pending"||z.Exit!=nil||z.ClosedKnown!=nil||z.UpdatedKnown!=p[5].Known {
		t.Fatalf("over_seg: %+v",z)
	}
	// Prefix with a known overlapping boundary but no next confirmed pen.
	// The owner is already confirmed; last pen unavailable for extension.
	prefix:=m1Zones(t,b,p[:5],s[:1],ZoneOverSeg)
	if len(prefix)!=1||len(prefix[0].MemberIDs)!=3||prefix[0].State!="pending"||prefix[0].ID!=z.ID||prefix[0].Exit!=nil {
		t.Fatalf("pending: %+v",prefix)
	}
	// Missing owner and wrong direction cannot seed.
	for i:=range s {s[i].Confirmed=false}
	if got:=m1Zones(t,b,p,s,ZoneOverSeg);len(got)!=0 {t.Fatalf("unowned seed: %+v",got)}
}
func TestChanAdvancedOwnerExactAndID(t *testing.T) {
	b,p,s:=m1Structure([]float64{80,115,90,110,95,120},[]int{4})
	z:=m1Zones(t,b,p,s,ZoneNormal)
	if len(z)!=1{t.Fatal(z)}
	// The same actual timestamps/prices in a shifted raw window retain ID.
	b2:=append([]market.Bar{{T:b[0].T-60000,O:100,H:101,L:99,C:100,V:100}},b...)
	shift:=func(l Leg) Leg {l.From.Index++;l.To.Index++;l.Span.Low.Index++;l.Span.High.Index++;l.Known++;return l}
	for i:=range p {p[i]=shift(p[i])};for i:=range s {s[i]=shift(s[i])}
	z2:=m1Zones(t,b2,p,s,ZoneNormal)
	if len(z2)!=1||z[0].ID!=z2[0].ID||z[0].FirstLeg.From+1!=z2[0].FirstLeg.From {t.Fatal("unstable identity")}
	// A mismatched endpoint and overlapping owners are both rejected.
	s[0].From.Price+=1
	if got:=m1Zones(t,b2,p,s,ZoneNormal);len(got)!=0 {t.Fatal("approximate owner accepted")}
	s[0].From.Price-=1
	if got:=m1Zones(t,b2,p,append(s,s[0]),ZoneNormal);len(got)!=0 {t.Fatal("ambiguous owner accepted")}
}
func m1Bars(n int) ([]market.Bar,[]int64) {
	b:=make([]market.Bar,n);a:=make([]int64,n)
	for i:=range b {
		c:=100+float64(i)*.03+9*math.Sin(float64(i)/7)+14*math.Sin(float64(i)/29)
		t:=1704067200000+int64(i)*60000
		b[i]=market.Bar{T:t,O:c,H:c+1,L:c-1,C:c,V:1000}
		a[i]=t+60000
	}
	return b,a
}
func TestChanAdvancedZoneProjectionAndPrefix(t *testing.T) {
	b,a:=m1Bars(420)
	for _,old:=range []bool{false,true}{
		for _,mode:=range []string{ZoneNormal,ZoneOverSeg}{
			cfg:=DefaultAdvancedConfig();cfg.Old=old;cfg.ZoneMode=mode
			full,e:=AnalyzeAdvanced(b,a,cfg);if e!=nil{t.Fatal(e)}
			legacy:=Analyze(b,old)
			if !reflect.DeepEqual(full.Chart.Pivots,legacy.Pivots)||!reflect.DeepEqual(full.Chart.Pens,legacy.Pens)||
				!reflect.DeepEqual(full.Chart.Segments,legacy.Segments)||!reflect.DeepEqual(full.Chart.SegmentZones,legacy.SegmentZones){t.Fatal("base projection changed")}
			if len(full.Chart.PenZones)!=len(full.Zones){t.Fatal("unexpected result contract")}
			for _,z:=range full.Chart.PenZones{if z.Candidate!=nil{t.Fatal("Advanced BSP leaked into Legacy Zone.Candidate")}}
			for _,p:=range full.BSPs{if p.Status=="confirmed"&&(p.ConfirmedIndex<p.KnownIndex||p.ConfirmedAt>full.AsOf){t.Fatal("invalid BSP time")}}
			seen:=map[string]ZoneMeta{}
			for n:=1;n<=len(b);n++{
				got,e:=AnalyzeAdvanced(b[:n],a[:n],cfg);if e!=nil{t.Fatal(e)}
				if got.AsOf!=a[n-1]{t.Fatal("wrong cutoff")}
				for i,z:=range got.Zones {
					p:=got.Chart.PenZones[i]
					if z.FormedKnown>=n||z.UpdatedKnown>=n||z.FormedKnown>z.UpdatedKnown||z.LastLeg.To>z.UpdatedKnown||
						z.ClosedKnown!=nil&&(*z.ClosedKnown>=n||*z.ClosedKnown<z.UpdatedKnown)||
						!(z.DD<=z.ZD&&z.ZD<z.ZG&&z.ZG<=z.GG)||p.First!=z.FirstLeg.From||p.Last!=z.LastLeg.To||p.Low!=z.ZD||p.High!=z.ZG||
						p.Broken!=(z.State=="closed"&&z.Exit!=nil){t.Fatalf("prefix %d invalid zone %+v",n,z)}
					if prev,ok:=seen[z.ID];ok&&(prev.ZD!=z.ZD||prev.ZG!=z.ZG||prev.OwnerID!=z.OwnerID){t.Fatal("identity reused across core or owner revision")}
					seen[z.ID]=z
				}
			}
			// Future mutation cannot affect a sliced prefix.
			n:=300
			before,_:=AnalyzeAdvanced(b[:n],a[:n],cfg)
			future:=append([]market.Bar(nil),b...)
			future[n].H+=300
			after,_:=AnalyzeAdvanced(future[:n],a[:n],cfg)
			if !reflect.DeepEqual(before,after){t.Fatal("future mutation")}
			// Repeated calls must not share mutable slices.
			again,_:=AnalyzeAdvanced(b,a,cfg)
			if !reflect.DeepEqual(full,again){t.Fatal("nondeterministic result")}
			if len(full.Zones)>0 {full.Zones[0].MemberIDs[0]="mutated";if again.Zones[0].MemberIDs[0]=="mutated"{t.Fatal("aliased results")}}
		}
	}
}
func TestChanAdvancedInputRejected(t *testing.T) {
	b,a:=m1Bars(80);cfg:=DefaultAdvancedConfig()
	if _,e:=AnalyzeAdvanced(b,a[:79],cfg);e==nil{t.Fatal("mismatch accepted")}
	for _,change:=range []func([]market.Bar,[]int64){
		func(x []market.Bar,y []int64){x[4].T=x[3].T},
		func(x []market.Bar,y []int64){x[4].V=math.Inf(1)},
		func(x []market.Bar,y []int64){x[4].O=math.NaN()},
		func(x []market.Bar,y []int64){x[4].L=x[4].H+1},
		func(x []market.Bar,y []int64){y[4]=x[4].T-1},
		func(x []market.Bar,y []int64){y[4]=y[3]},
	}{
		x:=append([]market.Bar(nil),b...);y:=append([]int64(nil),a...);change(x,y)
		if _,e:=AnalyzeAdvanced(x,y,cfg);e==nil{t.Fatal("invalid input accepted")}
	}
}
