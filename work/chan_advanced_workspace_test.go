package main

import (
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"candle/chanlun"
	"candle/lang"
	"github.com/egoist/mygo/ui"
)

// The actual dock/tab integration uses the standard offline testApp
// harness. No new work is needed to change the view.
func TestChanAdvancedWorkspaceNativePagesAndMode(t *testing.T){
	a:=withIndicators("chan")
	a.file=filepath.Join(t.TempDir(),"settings.json")
	a.set.Chart.WatchDetail=false
	tt:=newTester(a,true)
	openChanPriceDock(t,tt,a,"价位")
	ind:=a.findIndicatorByKind("chan")
	legacy:=slices.Clone(ind.Params[:chanLegacyParamCount])
	s:=a.seriesFor(ind)
	saved:=s.chanSeriesState
	for _,tc:=range []struct{tab,label string;page chanWorkspacePage}{
		{"结构","旧结构评分及情景 · Legacy",chanWorkspaceStructure},
		{"跟踪","跟踪模型：Legacy",chanWorkspaceTracking},
		{"研究","验证与校准：Legacy",chanWorkspaceResearch},
		{"总览","预判/计划/评分 · Legacy",chanWorkspaceOverview},
	}{
		click(t,tt,tc.tab)
		if a.chanWorkspacePage!=tc.page||!tt.HasText(tc.label)||s.chanSeriesState!=saved{t.Fatalf("page %s or original state missing",tc.tab)}
	}
	click(t,tt,"结构")
	click(t,tt,"Advanced")
	if ind.Params[chanParamEngine]!=1||!slices.Equal(legacy,ind.Params[:chanLegacyParamCount])||!tt.HasText("CHAN结构回退Legacy")||tt.HasText("CHAN高级中枢"){
		t.Fatal("Advanced unavailable did not retain Legacy source")
	}
	click(t,tt,"CHAN高级参数")
	if !tt.HasText("CHAN背驰阈值")||!tt.HasText("CHAN显示候选"){t.Fatal("Advanced disclosure unavailable")}
	click(t,tt,"Legacy")
	if ind.Params[chanParamEngine]!=0||!slices.Equal(legacy,ind.Params[:chanLegacyParamCount])||tt.HasText("CHAN高级中枢"){t.Fatal("Legacy selection changed original settings")}
	if a.chanWorkspacePage!=chanWorkspaceStructure||!a.set.ChanPricePane||s.chanSeriesState!=saved{t.Fatal("mode reset dock")}
}

// Render the actual structure content in the minimum-width existing
// card layout. The owner is built from testApp and an exact-seal fixture;
// the fake scheduler executes only explicitly selected analysis jobs.
func advancedWorkspaceTester(a *application,ind *indicator,s *series,width,height float32)*ui.Tester{
	k:=palette{bg:ui.Hex("#101010"),field:ui.Hex("#202020"),line:ui.Hex("#505050"),text:ui.Hex("#eeeeee"),accent:ui.Hex("#4285df")}
	tt:=ui.NewTester(func(c *ui.Context){
		ui.Column(c).FillWidth().Padding(10).Gap(8).Children(func(){
			a.watchChanAdvancedWorkspace(c,nil,k,ind,s)
		})
	},width,height)
	tt.SetScale(1.5)
	tt.Frame()
	tt.Frame()
	return tt
}

func TestChanAdvancedWorkspaceManualRefresh(t *testing.T){
	a,c,s,peer,workers,posts:=advancedLinkedRuntimeFixture(t,true)
	ind:=&c.indicators[0]
	ind.fix()
	a.syncChanAdvanced(ind,s,a.chanClosedInput())
	if len(*workers)!=1{t.Fatal("primary worker")}
	(*workers)[0]();(*posts)[0]()
	tt:=advancedWorkspaceTester(a,ind,s,320,1400)
	if len(*workers)!=1||!tt.HasText("CHAN刷新高级联动"){t.Fatal("opening workspace scheduled work or missing button")}
	click(t,tt,"CHAN刷新高级联动")
	if len(*workers)!=3||!tt.HasText("CHAN高级联动计算中")||tt.HasText("CHAN刷新高级联动"){t.Fatal("manual refresh or busy state")}
	for range 5{tt.Frame()}
	if len(*workers)!=3{t.Fatal("render enqueued duplicate refresh")}
	(*workers)[1]();(*workers)[2]();(*posts)[1]();(*posts)[2]()
	tt.Frame();tt.Frame()
	if !tt.HasText("CHAN刷新高级联动"){t.Fatal("refresh did not become available")}
	row:=a.visibleChanAdvancedLinked(ind,s,"1m")
	if row.result==nil||!tt.HasText(lang.F("CHAN数据截至：%s",chanAdvancedWorkspaceTime(row.key.AsOf))){t.Fatal("peer AsOf not shown")}
	click(t,tt,"CHAN刷新高级联动")
	click(t,tt,"CHAN刷新高级联动")
	if len(*workers)!=3{t.Fatal("repeated cached clicks spawned peer workers")}
	peer.bars[1].V++
	peer.marketSource.vendorClosed.correct(peer.bars[1:2])
	tt.Frame();tt.Frame()
	if row:=a.visibleChanAdvancedLinked(ind,s,"1m");row.result!=nil||!tt.HasText("1m · "+lang.T("CHAN来源或输入已变化")){t.Fatal("repair did not hide peer")}
	click(t,tt,"CHAN刷新高级联动")
	if len(*workers)!=4{t.Fatal("repair refresh did not schedule only affected peer")}
}

func TestChanAdvancedWorkspaceTrustedCardsAndLanguage(t *testing.T){
	a,c,s,_,_,_:=advancedReplayFixture(t,"1m",60_000)
	ind:=&c.indicators[0]
	ind.fix()
	ind.Params[chanParamShowCandidate]=1
	c.bars[0].V++
	a.syncChanAdvanced(ind,s,a.chanClosedInput())
	job:=s.advanced.active
	if job==nil{t.Fatal("missing admitted primary")}
	req:=job.request
	res:=advancedStateCompute(t,job)
	// Fixed presentation-only zone and BSP evidence. Use the actual
	// completion/visibility gates; this is not a generated market signal.
	res.Zones=[]chanlun.ZoneMeta{{ID:"zone",Level:"pen",Mode:"normal",State:"formed",
		FirstLeg:chanlun.LegRef{From:0,To:2,Known:3},
		LastLeg:chanlun.LegRef{From:2,To:4,Known:5},
		FormedKnown:5,UpdatedKnown:5,GG:31,ZG:28,ZD:25,DD:21}}
	ratio:=0.5
	p:=chanlun.BSP{ID:"b2",Type:"B2",Side:"buy",Variant:"fixture",Price:23,
		EndIndex:1,KnownIndex:3,ConfirmedIndex:3,EndAt:req.bars[1].T,
		KnownAt:req.at[3],ConfirmedAt:req.at[3],Status:"confirmed",
		MetricName:"directional_area",Ratio:&ratio,RatioKind:"retrace_ratio",
		EvidenceLegIDs:[]string{strings.Repeat("a",64)}}
	res.BSPs=[]chanlun.BSP{p}
	q:=p;q.ID,q.Type,q.Status,q.ConfirmedIndex,q.ConfirmedAt="candidate","B3","candidate",-1,0
	res.BSPs=append(res.BSPs,q)
	s.advanced.finish(job,res,nil,true)
	// Keep these view assertions independent of locale-specific fonts:
	// the offscreen tester returns actual native DIP element bounds.
	defer lang.Set("")
	for _,locale:=range []string{"zh-Hans","en"}{
		lang.Set(locale)
		tt:=advancedWorkspaceTester(a,ind,s,280,2100)
		if !tt.HasText(lang.T("CHAN高级中枢"))||!tt.HasText(lang.F("CHAN数据截至：%s",chanAdvancedWorkspaceTime(req.key.AsOf)))||
			!tt.HasText(lang.T("CHAN中枢内部"))||!tt.HasText(lang.F("BSP回撤比：%s","0.5000"))||
			!tt.HasText(lang.F("BSP确认：%s","—")){t.Fatalf("trusted card missing for %s",locale)}
		var prior ui.Rect
		for _,v:=range []struct{label string;value float64}{{"GG",31},{"ZG",28},{"ZD",25},{"DD",21}}{
			label:=v.label+" "+a.priceText(a.symbol,v.value)
			r,ok:=tt.Find(label)
			if !ok||r.W<=0||r.X<0||r.X+r.W>280||r.Y<prior.Y+prior.H{t.Fatalf("numeric tile outside narrow layout: %s %+v",label,r)}
			prior=r
		}
		if locale=="en"{for _,line:=range tt.Texts(){if han(line){t.Fatalf("untranslated Advanced UI: %s",line)}}}
		if !tt.HasText(strings.Repeat("a",16)){t.Fatal("dependency evidence not exposed")}
		shot(t,tt,"chan-advanced-workspace-"+locale)
	}
	lang.Set("en")
	tt:=advancedWorkspaceTester(a,ind,s,280,1600)
	c.bars[3].V++
	tt.Frame();tt.Frame()
	if !tt.HasText(lang.T("CHAN结构回退Legacy"))||tt.HasText(lang.T("CHAN高级中枢"))||tt.HasText(lang.T("CHAN最近BSP")){t.Fatal("stale trusted cards were not hidden")}
}

func TestChanAdvancedWorkspaceBSPOrderingAndBoundary(t *testing.T){
	a,c,s,_,_,_:=advancedReplayFixture(t,"1m",60_000)
	ind:=&c.indicators[0]
	a.syncChanAdvanced(ind,s,a.chanClosedInput())
	r:=s.advanced.active.request
	result:=chanlun.AdvancedResult{}
	for i:=0;i<8;i++{
		p:=chanlun.BSP{ID:string(rune('h'-i)),Type:"B2",Side:"buy",Price:23,EndIndex:0,KnownIndex:1,ConfirmedIndex:2,
			EndAt:r.bars[0].T,KnownAt:r.at[1],ConfirmedAt:r.at[2],Status:"confirmed"}
		result.BSPs=append(result.BSPs,p)
	}
	future:=result.BSPs[0];future.ID="future";future.ConfirmedAt=r.key.AsOf+1
	result.BSPs=append(result.BSPs,future)
	before:=slices.Clone(result.BSPs)
	rows:=chanWorkspaceRecentBSP(&result,r.key,true)
	if len(rows)!=6||rows[0].ID!="a"||rows[5].ID!="f"||!reflect.DeepEqual(before,result.BSPs){t.Fatal("bounded stable ordering or mutation")}
	z:=&chanlun.ZoneMeta{ZG:r.bars[len(r.bars)-1].C,ZD:10}
	if a.chanWorkspaceZonePosition(z,r.key)!=lang.T("CHAN中枢内部"){t.Fatal("exact upper boundary not within")}
	z.ZG--
	if a.chanWorkspaceZonePosition(z,r.key)!=lang.T("CHAN中枢上方"){t.Fatal("upper position")}
}
