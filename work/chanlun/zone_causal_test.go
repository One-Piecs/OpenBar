package chanlun

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"reflect"
	"testing"

	"candle/market"
)

// The first-seen oracle enumerates prefixes only in tests. A record key
// contains the exact semantic identity and stage evidence, not the claimed
// time; that is independently compared with the observed prefix index.
type m1Event struct {
	Kind,ZoneID,Key string
	Known int
	Actual int
}
type m1Oracle struct {
	seen map[string]int
	events []m1Event
	formed,extended,closed,exits int
}
func m1NewOracle()*m1Oracle{return &m1Oracle{seen:map[string]int{}}}
func (o *m1Oracle) record(t *testing.T,z ZoneMeta,kind string,evidence any,known,n int) {
	t.Helper()
	key:=stableAdvancedHash(struct{Kind,ID string;Evidence any}{kind,z.ID,evidence})
	if _,ok:=o.seen[key];ok{return}
	o.seen[key]=n-1
	o.events=append(o.events,m1Event{kind,z.ID,key,known,n-1})
	switch kind {case "seed":o.formed++;case "members":o.extended++;case "closed":o.closed++}
	// No exact historical confirmation claim is allowed when the same
	// evidence cannot be observed at the claimed prefix. Do not relax this
	// to just Known<=current prefix.
	if known!=n-1 {
		t.Errorf("zone %s %s claimed Known=%d first observed=%d",z.ID[:12],kind,known,n-1)
	}
}
func (o *m1Oracle) observe(t *testing.T,z ZoneMeta,n int) {
	t.Helper()
	seed:=struct{Owner string;Seed []string;ZD,ZG float64}{z.OwnerID,z.SeedIDs,z.ZD,z.ZG}
	o.record(t,z,"seed",seed,z.FormedKnown,n)
	if len(z.MemberIDs)>3 {
		// The current complete member sequence can first become observable
		// simultaneously with seed when owner confirmation is delayed.
		o.record(t,z,"members",struct{Members []string;DD,GG float64}{z.MemberIDs,z.DD,z.GG},z.UpdatedKnown,n)
	}
	if z.ClosedKnown!=nil {
		neighbor,exit:="",""
		if z.Neighbor!=nil {neighbor=z.Neighbor.ID}
		if z.Exit!=nil{exit=z.Exit.ID}
		key:=stableAdvancedHash(struct{State,Neighbor,Exit string;Members []string}{z.State,neighbor,exit,z.MemberIDs})
		// Count actual exits separately from closed_no_exit, with
		// per-event identity deduplication across prefixes.
		if z.Exit!=nil{
			k:="exit/"+z.ID+"/"+key
			if _,ok:=o.seen[k];!ok{o.seen[k]=n-1;o.exits++}
		}
		o.record(t,z,"closed",struct{State,Neighbor,Exit string;Members []string}{z.State,neighbor,exit,z.MemberIDs},*z.ClosedKnown,n)
	}
}

func m1OracleBars(kind string,n int)([]market.Bar,[]int64){
	b,a:=m1Bars(n)
	for i:=range b {
		var c float64
		switch kind{
		case "waves":continue
		case "trend_dense":c=100+float64(i)*.025+float64(12-int(math.Abs(float64(i%24-12))))*.9+float64(45-int(math.Abs(float64(i%90-45))))*.34
		case "flat":c=100
		case "reversals":c=130+10*math.Sin(float64(i)/6)+18*math.Sin(float64(i)/31)-float64(i)*.018
		default:panic("unknown oracle dataset")
		}
		b[i].O,b[i].C,b[i].H,b[i].L=c,c,c+.5,c-.5
	}
	return b,a
}

// Explicit raw OHLCV paths exercise the actual Fractals/Pens/Segments
// confirmation chain. No fabricated owner/pen fed into this raw oracle.
func m1DirectedBars(prices []float64)([]market.Bar,[]int64){
	const stride=8
	b,a:=m1Bars((len(prices)-1)*stride+1)
	for i:=range b{
		j:=min(i/stride,len(prices)-2)
		f:=float64(i-j*stride)/stride
		c:=prices[j]+(prices[j+1]-prices[j])*f
		b[i].O,b[i].C,b[i].H,b[i].L=c,c,c+.1,c-.1
	}
	return b,a
}

func TestChanAdvancedFirstVisibleEvidence(t *testing.T) {
	var report []struct{Name string;Old bool;Mode string;Prefixes int;Events []m1Event}
	count:=0
	coverage:=map[string][4]int{}
	for _,name:=range []string{"waves","trend_dense","flat","reversals","long-owner-up","long-owner-down"}{
		n:=420;if name=="flat"{n=48}
		var b []market.Bar
		var a []int64
		if name=="long-owner-up"||name=="long-owner-down"{
			prices:=[]float64{105,90,120,95,110,100,123,102,135,130,140,110,120,90,112,83,101,76,111,94}
			if name=="long-owner-down"{for i:=range prices{prices[i]=240-prices[i]}}
			b,a=m1DirectedBars(prices);n=len(b)
		}else{b,a=m1OracleBars(name,n)}
		for _,old:=range []bool{false,true}{
			for _,mode:=range []string{ZoneNormal,ZoneOverSeg}{
				cfg:=DefaultAdvancedConfig();cfg.Old=old;cfg.ZoneMode=mode
				o:=m1NewOracle()
				t.Run(fmt.Sprintf("%s/%t/%s",name,old,mode),func(t *testing.T){
					for k:=1;k<=n;k++{
						r,e:=AnalyzeAdvanced(b[:k],a[:k],cfg);if e!=nil{t.Fatal(e)}
						for _,z:=range r.Zones {o.observe(t,z,k)}
						count++
					}
					if name=="flat"&&len(o.events)!=0{t.Fatal("flat data generated zones")}
				})
				c:=coverage[mode];c[0]+=o.formed;c[1]+=o.extended;c[2]+=o.closed;c[3]+=o.exits;coverage[mode]=c
				report=append(report,struct{Name string;Old bool;Mode string;Prefixes int;Events []m1Event}{name,old,mode,n,o.events})
			}
		}
	}
	for _,mode:=range []string{ZoneNormal,ZoneOverSeg}{
		c:=coverage[mode]
		t.Logf("first-visible %s seed=%d member=%d closed=%d directional_exits=%d",mode,c[0],c[1],c[2],c[3])
		if c[0]==0||c[1]==0||c[2]==0||c[3]==0 {t.Errorf("missing causal event coverage: %s %v",mode,c)}
	}
	t.Logf("first-visible prefixes=%d",count)
	if path:=os.Getenv("CHAN_ADVANCED_CAUSAL_REPORT");path!=""{
		raw,e:=json.MarshalIndent(report,"","  ");if e!=nil{t.Fatal(e)}
		if e=os.WriteFile(path,raw,0644);e!=nil{t.Fatal(e)}
	}
}

func TestChanAdvancedOwnerRevisionAndNextBoundary(t *testing.T){
	b,p,s:=m1Structure([]float64{90,110,95,125,100,115,85},[]int{2,5})
	z:=m1Zones(t,b,p,s,ZoneOverSeg)
	if len(z)!=1{t.Fatal(z)}
	// Same seed with a different valid owner (the owner extends to pen 4)
	// must have a different ID. Do not inherit previous evidence.
	owner:=Leg{From:p[0].From,To:p[4].To,Span:chanExtent(p[:5]),Known:p[4].Known+1,Confirmed:true}
	revised:=m1Zones(t,b,p,[]Leg{owner},ZoneOverSeg)
	if len(revised)!=1||revised[0].ID==z[0].ID||!reflect.DeepEqual(revised[0].SeedIDs,z[0].SeedIDs){t.Fatal("owner revision not isolated")}
	// Before the next pen is confirmed, the overlapping neighbor is
	// pending even though its endpoint is above the core. Once the next
	// non-overlap is known, the extension decision is resolved and the
	// strict directional neighbor can be an exit, never a member.
	for _,mirror:=range []bool{false,true}{
		prices:=[]float64{80,110,95,125,100,130,120}
		if mirror{for i:=range prices{prices[i]=220-prices[i]}}
		b,p,s=m1Structure(prices,[]int{2,5})
		before:=m1Zones(t,b,p[:5],s[:1],ZoneOverSeg)
		if len(before)!=1||len(before[0].MemberIDs)!=3||before[0].State!="pending"||before[0].Exit!=nil||before[0].ClosedKnown!=nil{
			t.Fatalf("unconfirmed next boundary: %+v",before)
		}
		z=m1Zones(t,b,p,s,ZoneOverSeg)
		if len(z)!=1||z[0].ID!=before[0].ID||len(z[0].MemberIDs)!=3||
			z[0].State!="closed"||z[0].Exit==nil||z[0].Exit.From!=p[4].From.Index||
			z[0].ClosedKnown==nil||*z[0].ClosedKnown!=p[5].Known||
			z[0].GG!=before[0].GG||z[0].DD!=before[0].DD{
			t.Fatalf("resolved next boundary mirror=%t: %+v",mirror,z)
		}
	}
	// Neighbor non-overlap does not prove an exit if its direction is
	// toward the core but it never reaches it.
	b,p,s=m1Structure([]float64{80,110,90,125,85,89},[]int{2})
	z=m1Zones(t,b,p,s,ZoneOverSeg)
	if len(z)!=1||z[0].State!="closed_no_exit"||z[0].Exit!=nil||z[0].ClosedKnown==nil||*z[0].ClosedKnown!=p[4].Known{
		t.Fatalf("closed without directional exit: %+v",z)
	}
}

func TestChanAdvancedStructuralFirstVisibleEvidence(t *testing.T){
	for _,tc:=range []struct{mode string;prices []float64;ends []int;wantMembers int}{
		{ZoneNormal,[]float64{90,120,95,110,100,123,102,135,130,140},[]int{8},5},
		{ZoneOverSeg,[]float64{80,110,95,125,100,130,120},[]int{2,5},3},
	}{
		for _,mirror:=range []bool{false,true}{
			prices:=append([]float64(nil),tc.prices...)
			if mirror{for i:=range prices{prices[i]=240-prices[i]}}
			b,p,s:=m1Structure(prices,tc.ends)
			o:=m1NewOracle()
			var final []ZoneMeta
			for n:=1;n<=len(b);n++{
				var pp,ss []Leg
				for _,l:=range p{if l.Known<n{pp=append(pp,l)}}
				for _,l:=range s{if l.Known<n{ss=append(ss,l)}}
				final=m1Zones(t,b[:n],pp,ss,tc.mode)
				for _,z:=range final{o.observe(t,z,n)}
			}
			if len(final)!=1||len(final[0].MemberIDs)!=tc.wantMembers||final[0].Exit==nil||
				o.formed!=1||o.exits!=1||tc.mode==ZoneNormal&&o.extended!=1{
				t.Fatalf("structural timeline mode=%s mirror=%t events=%+v zones=%+v",tc.mode,mirror,o.events,final)
			}
			t.Logf("structural timeline %s mirror=%t seed=%d members=%d exits=%d",tc.mode,mirror,o.formed,o.extended,o.exits)
		}
	}
}
