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
	formed,extended,closed int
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

func TestChanAdvancedFirstVisibleEvidence(t *testing.T) {
	var report []struct{Name string;Old bool;Mode string;Prefixes int;Events []m1Event}
	count:=0
	coverage:=map[string][3]int{}
	for _,name:=range []string{"waves","trend_dense","flat","reversals"}{
		n:=420;if name=="flat"{n=48}
		b,a:=m1OracleBars(name,n)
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
				c:=coverage[mode];c[0]+=o.formed;c[1]+=o.extended;c[2]+=o.closed;coverage[mode]=c
				report=append(report,struct{Name string;Old bool;Mode string;Prefixes int;Events []m1Event}{name,old,mode,n,o.events})
			}
		}
	}
	for _,mode:=range []string{ZoneNormal,ZoneOverSeg}{
		c:=coverage[mode]
		t.Logf("first-visible %s seed=%d member=%d closed=%d",mode,c[0],c[1],c[2])
		if c[0]==0||c[1]==0||c[2]==0 {t.Errorf("missing causal event coverage: %s %v",mode,c)}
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
	// A non-overlapping next pen cannot be used to admit the overlapping
	// neighbor. The neighbor remains pending, not a confirmed exit.
	b,p,s=m1Structure([]float64{80,110,95,125,100,130,120},[]int{2,5})
	z=m1Zones(t,b,p,s,ZoneOverSeg)
	if len(z)!=1||len(z[0].MemberIDs)!=3||z[0].State!="pending"||z[0].Exit!=nil||z[0].ClosedKnown!=nil {t.Fatalf("next boundary: %+v",z)}
}
