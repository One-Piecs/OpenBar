package chanlun

import (
	"reflect"
	"testing"

	"candle/market"
)

type bspFixture struct{
	bars []market.Bar
	at []int64
	pens,segments []Leg
	zones []ZoneMeta
	cfg AdvancedConfig
	anchor BSP
}

// Only this abstract structure fixture constructs an attested anchor.
// It deliberately does NOT assert production historical confirmation.
func m2FollowFixture(t *testing.T,prices []float64,ends []int,mirror bool)bspFixture{
	t.Helper()
	b,a,p,s,z,h,cfg:=m2FirstFixture(t,prices,ends,mirror,40,.7)
	if len(z)==0||len(s)==0{t.Fatal("missing anchor zone")}
	for i:=range h{h[i]=0}
	sign:=1.0;if mirror{sign=-1}
	if z[0].Enter==nil||z[0].Exit==nil{t.Fatal("missing entry/exit")}
	for j:=z[0].Enter.From;j<=z[0].Enter.To;j++{h[j]=100*sign}
	for j:=z[0].Exit.From;j<=z[0].Exit.To;j++{h[j]=70*sign}
	candidates:=advancedB1Eligibility(b,a,p,s[:1],z[:1],h,cfg)
	if len(candidates)!=1{t.Fatalf("anchor eligibility %+v",candidates)}
	anchor:=candidates[0]
	anchor.Status="confirmed";anchor.ConfirmedIndex=anchor.KnownIndex;anchor.ConfirmedAt=anchor.KnownAt
	return bspFixture{b,a,p,s,z,cfg,anchor}
}
func (f bspFixture) follow()[]BSP{return advancedFollowEligibility(f.bars,f.at,f.pens,f.zones,[]BSP{f.anchor},f.cfg)}
func m2Select(points []BSP,kind,variant string)[]BSP{
	var out []BSP
	for _,p:=range points{if p.Type==kind&&p.Variant==variant{out=append(out,p)}}
	return out
}
func TestChanAdvancedSecondPoint(t *testing.T){
	for _,mirror:=range []bool{false,true}{
		kind:="S2";if mirror{kind="B2"}
		f:=m2FollowFixture(t,[]float64{90,120,95,110,100,123,102,135,115,125,105,120},[]int{6},mirror)
		got:=m2Select(f.follow(),kind,"")
		if len(got)!=1{t.Fatalf("second point mirror=%t %+v",mirror,got)}
		q:=got[0]
		if q.RelatedBSP!=f.anchor.ID||q.ZoneID!=f.anchor.ZoneID||q.EndIndex!=f.pens[8].To.Index||
			q.Ratio==nil||*q.Ratio!=.5||q.RatioKind!="retrace_ratio"||q.ConfirmedIndex!=-1||
			q.Status!="candidate"||q.KnownIndex!=max(f.anchor.ConfirmedIndex,f.pens[8].Known){t.Fatalf("bad second: %+v",q)}
		for _,bad:=range []string{"candidate-anchor","absent-anchor","revised-anchor","missing-rebound","unconfirmed-retest","span-crosses","zero-rebound","missing-zone"}{
			g:=f;g.pens=append([]Leg(nil),f.pens...);g.zones=append([]ZoneMeta(nil),f.zones...)
			switch bad{
			case "candidate-anchor":g.anchor.Status="candidate"
			case "absent-anchor":g.anchor=BSP{}
			case "revised-anchor":g.anchor.ZoneZG+=1
			case "missing-rebound":g.pens[7].Confirmed=false
			case "unconfirmed-retest":g.pens[8].Confirmed=false
			case "span-crosses":
				if mirror{g.pens[8].Span.Low.Price=g.anchor.Price}else{g.pens[8].Span.High.Price=g.anchor.Price}
			case "zero-rebound":g.pens[7].To.Price=g.pens[7].From.Price
			case "missing-zone":g.zones=nil
			}
			if got=m2Select(g.follow(),kind,"");len(got)!=0{t.Fatalf("accepted %s %+v",bad,got)}
		}
		// First retrace reaches anchor. Later valid retrace must not
		// rescue the first failed structure.
		g:=m2FollowFixture(t,[]float64{90,120,95,110,100,123,102,135,115,135,105,120},[]int{6},mirror)
		if len(m2Select(g.follow(),kind,""))!=0{t.Fatal("anchor touch accepted or skipped")}
		// Below anchor on endpoint but retrace ratio above fixed .9999.
		g=m2FollowFixture(t,[]float64{90,120,95,110,100,123,102,135,115,134.999,105,120},[]int{6},mirror)
		if len(m2Select(g.follow(),kind,""))!=0{t.Fatal("retrace cap ignored")}
	}
}
func TestChanAdvancedThirdPoint3b(t *testing.T){
	for _,mirror:=range []bool{false,true}{
		kind:="S3";if mirror{kind="B3"}
		f:=m2FollowFixture(t,[]float64{90,120,95,110,100,123,102,135,95,100,90,98},[]int{6},mirror)
		got:=m2Select(f.follow(),kind,"3b")
		if len(got)!=1{t.Fatalf("3b mirror=%t %+v zones=%+v",mirror,got,f.zones)}
		q:=got[0]
		if q.ZoneID!=f.anchor.ZoneID||q.RelatedBSP!=f.anchor.ID||q.EndIndex!=f.pens[8].To.Index||
			q.Ratio!=nil||q.ConfirmedAt!=0||q.ConfirmedIndex!=-1||q.Status!="candidate"{t.Fatalf("bad 3b %+v",q)}
		second:="S2";if mirror{second="B2"}
		p:=m2Select(f.follow(),second,"")
		if len(p)!=1||p[0].EndIndex!=q.EndIndex||p[0].ID==q.ID{t.Fatal("same-endpoint distinct types lost")}
		// The first retest returns 0.01 inside. A later clean one
		// is deliberately present; skipping the first is forbidden.
		g:=m2FollowFixture(t,[]float64{90,120,95,110,100,123,102,135,95,100.01,90,98},[]int{6},mirror)
		if len(m2Select(g.follow(),kind,"3b"))!=0{t.Fatal("failed first retest bypassed")}
		g=f;g.zones=append([]ZoneMeta(nil),f.zones...);g.zones[0].SeedIDs=[]string{"changed"}
		if len(m2Select(g.follow(),kind,"3b"))!=0{t.Fatal("revised seed accepted")}
		g=f;g.pens=append([]Leg(nil),f.pens...);g.pens[8].Confirmed=false
		if len(m2Select(g.follow(),kind,"3b"))!=0{t.Fatal("unconfirmed retest")}
	}
}
func TestChanAdvancedThirdPoint3a(t *testing.T){
	for _,mirror:=range []bool{false,true}{
		kind:="S3";if mirror{kind="B3"}
		f:=m2FollowFixture(t,[]float64{90,120,95,110,100,123,102,135,110,125,115,122,105,115,95,108},[]int{6,11},mirror)
		if len(f.zones)!=2{t.Fatalf("3a fixture centers=%+v",f.zones)}
		got:=m2Select(f.follow(),kind,"3a")
		if len(got)!=1||got[0].ZoneID!=f.zones[1].ID||got[0].ZoneID==f.anchor.ZoneID||
			got[0].EndIndex!=f.pens[12].To.Index||got[0].KnownIndex<*f.zones[1].ClosedKnown{
			t.Fatalf("3a mirror=%t %+v zones=%+v",mirror,got,f.zones)
		}
		if again:=m2Select(f.follow(),kind,"3a");!reflect.DeepEqual(again,got){t.Fatal("nondeterministic 3a")}
		g:=m2FollowFixture(t,[]float64{90,120,95,110,100,123,102,135,110,125,115,122,105,115.01,95,108},[]int{6,11},mirror)
		if len(m2Select(g.follow(),kind,"3a"))!=0{t.Fatal("3a first retest returned to core")}
		g=f;g.zones=append([]ZoneMeta(nil),f.zones...);g.zones[1].State="pending";g.zones[1].ClosedKnown=nil
		if len(m2Select(g.follow(),kind,"3a"))!=0{t.Fatal("pending center produced 3a")}
	}
}
func TestChanAdvancedFollowTieBreak(t *testing.T){
	z:=[]ZoneMeta{{ID:"old",FirstLeg:LegRef{From:10}},{ID:"new",FirstLeg:LegRef{From:20}}}
	p:=[]BSP{{ID:"a",Type:"B3",LegID:"end",ZoneID:"old",KnownIndex:20},
		{ID:"c",Type:"B3",LegID:"end",ZoneID:"new",KnownIndex:30},
		{ID:"b",Type:"B3",LegID:"end",ZoneID:"new",KnownIndex:30},
		{ID:"d",Type:"B2",LegID:"end",ZoneID:"old",KnownIndex:25}}
	got:=advancedChooseFollow(p,z)
	if len(got)!=2||got[0].ID!="b"||got[1].ID!="d"{t.Fatal(got)}
}
