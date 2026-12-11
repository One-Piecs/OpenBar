package main

import (
	"image"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
	"unicode"

	"candle/chanlun"
	"candle/lang"
	"github.com/egoist/mygo/ui"
)

// Deterministic display-contract fixture, not a claim that these market
// bars generate any BSP in the core. Real admission, immutable request,
// fingerprint validation and visible selector are used. The synthetic
// presentation records explicitly exercise all six marker types.
func advancedDrawFixture(t *testing.T)(*application,*indicator,*series,*chanAdvancedRequest,chanlun.AdvancedResult){
	t.Helper()
	a,c,s,_,_,_:=advancedReplayFixture(t,"1m",60_000)
	ind:=&c.indicators[0]
	ind.Params=append(slices.Clone(ind.Params),0,5,3,0)
	for i:=1;i<=6;i++{ind.Params[i]=1}
	ind.Params[7],ind.Params[8],ind.Params[9]=0,1,0
	ind.Params[chanParamShowBSP],ind.Params[chanParamShowCandidate]=1,1
	// Unsealed elapsed prefix breaks the exact-row fence.
	c.bars[0].V++;c.bars[1].V++
	a.syncChanAdvanced(ind,s,a.chanClosedInput())
	if s.advanced==nil||s.advanced.active==nil{t.Fatal("missing admitted job")}
	j:=s.advanced.active
	r:=j.request
	if r.key.Scope.Offset!=2||len(r.bars)<6 {t.Fatalf("suffix fixture: %+v",r.key)}
	res:=advancedStateCompute(t,j)
	p:=func(i int,v float64)chanPoint{return chanPoint{Index:i,Price:v}}
	res.Chart=chanChart{
		Pivots:[]chanPivot{{Point:p(0,22),Known:1,Merged:0},{Point:p(3,25),Known:4,Top:true}},
		Pens:[]chanLeg{{From:p(0,22),To:p(3,25),Span:chanRange{Low:p(0,22),High:p(3,25)},Known:4,Confirmed:true}},
		PenZones:[]chanZone{{First:0,Last:3,Low:23,High:24}},
		SegmentZones:[]chanZone{{First:0,Last:3,Low:23,High:24}},
	}
	ratio:=0.5
	for i,kind:=range []string{"B1","B2","B3","S1","S2","S3"} {
		side,idx,price:="buy",1,22.0
		if i>=3{side,idx,price="sell",3,26}
		b:=chanlun.BSP{ID:kind,Type:kind,Side:side,Price:price,EndIndex:idx,KnownIndex:4,
			ConfirmedIndex:4,EndAt:r.bars[idx].T,KnownAt:r.at[4],ConfirmedAt:r.at[4],
			Status:"confirmed",MetricName:"directional_area",Ratio:&ratio,RatioKind:"momentum_ratio"}
		if kind=="B2"||kind=="S2" {b.RatioKind="retrace_ratio"}
		res.BSPs=append(res.BSPs,b)
	}
	candidate:=res.BSPs[0]
	candidate.ID,candidate.Status,candidate.ConfirmedIndex,candidate.ConfirmedAt="candidate","candidate",-1,0
	res.BSPs=append(res.BSPs,candidate)
	// The real finish gate checks identity, fingerprint, AsOf and status.
	s.advanced.finish(j,res,nil,true)
	return a,ind,s,r,res
}

func TestChanAdvancedDisplaySelectorAndMapping(t *testing.T){
	a,ind,s,r,res:=advancedDrawFixture(t)
	before:=s.structure
	selected:=a.displayChanStructure(ind,s)
	if selected.advanced==nil||selected.offset!=2||selected.count!=len(r.bars)||selected.chart.Pivots[0].Index!=2||
		selected.chart.Pivots[0].Known!=3||selected.chart.Pivots[0].Merged!=0||
		selected.chart.Pens[0].From.Index!=2||selected.chart.Pens[0].To.Index!=5||
		selected.chart.Pens[0].Span.High.Index!=5||selected.chart.PenZones[0].First!=2||
		len(selected.chart.SegmentZones)!=0{t.Fatal("Advanced mapping or zone isolation")}
	if !reflect.DeepEqual(s.structure,before)||res.Chart.Pivots[0].Index!=0||r.key.Scope.Offset!=2{t.Fatal("display mutated core or Legacy")}
	ind.Params[chanParamEngine]=0
	if v:=a.displayChanStructure(ind,s);v.advanced!=nil||v.chart!=&s.structure {t.Fatal("Legacy not selected")}
	ind.Params[chanParamEngine]=1
	a.bars[3].V++
	if v:=a.displayChanStructure(ind,s);v.advanced!=nil||v.chart!=&s.structure{t.Fatal("revised input still visible")}
	a.bars[3].V--
	a.cell.share.marketSource.Store(&marketSourceEpoch{})
	if v:=a.displayChanStructure(ind,s);v.advanced!=nil||v.chart!=&s.structure{t.Fatal("unapplied epoch visible")}
}

func TestChanAdvancedDisplayBSPFlagsAndCausalBounds(t *testing.T){
	a,ind,_,r,res:=advancedDrawFixture(t)
	bad:=res.BSPs[0]
	bad.ID="negative";bad.EndIndex=-1
	future:=res.BSPs[0];future.ID="future";future.ConfirmedAt=res.AsOf+1
	outside:=res.BSPs[0];outside.ID="outside";outside.EndIndex=len(a.bars)
	wrong:=res.BSPs[0];wrong.ID="wrong";wrong.EndAt++
	invalid:=res.BSPs[0];invalid.ID="nan";invalid.Price=math.NaN()
	res.BSPs=append(res.BSPs,bad,future,outside,wrong,invalid)
	groups:=chanAdvancedBSPGroups(&res,a.bars,r.key.Scope.Offset,ind.Params)
	if len(groups)!=3||groups[0].index!=3||groups[0].label()!="B1/B2/B3"||
		groups[1].index!=5||groups[1].label()!="S1/S2/S3"||groups[2].confirmed||len(groups[2].points)!=1{t.Fatalf("marker grouping: %+v",groups)}
	if len(groups[0].points)!=3 {t.Fatal("invalid marker not dropped")}
	ind.Params[chanParamShowBSP]=0
	if only:=chanAdvancedBSPGroups(&res,a.bars,2,ind.Params);len(only)!=1||only[0].confirmed{t.Fatal("candidate not independent")}
	ind.Params[chanParamShowCandidate]=0
	if len(chanAdvancedBSPGroups(&res,a.bars,2,ind.Params))!=0{t.Fatal("both toggles off")}
	ind.Params[chanParamShowBSP]=1
	if only:=chanAdvancedBSPGroups(&res,a.bars,2,ind.Params);len(only)!=2||!only[0].confirmed||!only[1].confirmed{t.Fatal("confirmed not independent")}
	res.Chart.Pivots=append(res.Chart.Pivots,chanPivot{Point:chanPoint{Index:len(a.bars),Price:20},Known:0})
	if got:=chanAdvancedChartForDisplay(res.Chart,a.bars,2,res.AsOf);len(got.Pivots)!=2{t.Fatal("invalid structure index clamped")}
}

func TestChanAdvancedDisplayOverlayOffscreen(t *testing.T){
	a,ind,s,_,_:=advancedDrawFixture(t)
	// Isolate BSP layer pixels on the real overlay entry. Existing raw
	// chart/VPVR/price-range regression tests remain intact.
	for i:=1;i<=6;i++{ind.Params[i]=0}
	ind.Params[8]=0
	k:=palette{bg:ui.Hex("#101010"),text:ui.Hex("#eeeeee"),line:ui.Hex("#707070")}
	var plot ui.Rect
	from,to:=0,len(a.bars)-1
	var hover bool
	tt:=ui.NewTester(func(cx *ui.Context){
		ui.Box(cx).Size(600,600).Draw(func(p *ui.Painter,r ui.Rect){
			p.Fill(r,k.bg,0)
			plot=ui.Rect{X:r.X+30,Y:r.Y+25,W:540,H:540}
			x:=func(i int)float32{return plot.X+15+float32(i)*55}
			y:=func(v float64)float32{return plot.Y+210-float32(v-20)*25}
			cv:=canvas{p:p,r:plot,x:x,y:y,from:from,to:to,px:1/p.Scale(),sp:55,k:k,main:true,
				over:hover,hx:x(3),hy:y(22)+14}
			a.drawChanOverlay(cv,ind,s)
		})
	},600,600)
	tt.SetScale(1.5)
	frame:=func()*image.RGBA{tt.Frame();im:=tt.Image();copyIm:=image.NewRGBA(im.Bounds());copy(copyIm.Pix,im.Pix);return copyIm}
	ind.Params[chanParamShowBSP],ind.Params[chanParamShowCandidate]=0,0
	blank:=frame()
	ind.Params[chanParamShowBSP]=1
	confirmed:=frame()
	if slices.Equal(blank.Pix,confirmed.Pix){t.Fatal("no confirmed pixels")}
	ind.Params[chanParamShowCandidate]=1
	both:=frame()
	if slices.Equal(both.Pix,confirmed.Pix){t.Fatal("no candidate pixels")}
	// Whole image difference must be within plot at device scale. Check
	// positive endpoint region at offset+1, not the local index 1.
	const scale=1.5
	bounds:=image.Rect(int(plot.X*scale),int(plot.Y*scale),int((plot.X+plot.W)*scale),int((plot.Y+plot.H)*scale))
	positive:=false
	for y:=both.Bounds().Min.Y;y<both.Bounds().Max.Y;y++{
		for x:=both.Bounds().Min.X;x<both.Bounds().Max.X;x++{
			if both.RGBAAt(x,y)==blank.RGBAAt(x,y){continue}
			if !image.Pt(x,y).In(bounds){t.Fatalf("marker escaped clip: %d,%d",x,y)}
			anchorX:=float64(plot.X+15+3*55)*scale
			if math.Abs(float64(x)-anchorX)<5{positive=true}
		}
	}
	if !positive{t.Fatal("offset endpoint was not painted")}
	// Actual hover branch and visible-index boundary (do not clamp
	// either anchor to the left edge when both are offscreen).
	ind.Params[chanParamShowCandidate]=0
	hover=true
	if got:=frame();slices.Equal(got.Pix,confirmed.Pix){t.Fatal("hover metadata not painted")}
	hover=false
	from=6
	if got:=frame();!slices.Equal(got.Pix,blank.Pix){t.Fatal("off-window marker clamped or drawn")}
	from=0
	ind.Params[chanParamShowCandidate]=1
	// A changed raw source invalidates the visible result before any
	// worker or primary sync. Legacy has no visible layers in this fixture.
	a.bars[3].V++
	if got:=frame();!slices.Equal(got.Pix,blank.Pix){t.Fatal("stale marker painted instead of Legacy fallback")}
	a.bars[3].V--
	a.set.Chart.Type="renko"
	if got:=frame();!slices.Equal(got.Pix,blank.Pix){t.Fatal("Renko painted raw-index structure/BSP")}
	a.set.Chart.Type=""
	// An existing VPVR reservation must not be covered by the BSP layer.
	// Its own renderer, width and price range are untouched.
	vpvr,_:=kindOf("vpvr")
	a.indicators=append(a.indicators,newIndicator(vpvr,77,nil))
	ind=&a.indicators[0] // append may relocate indicator storage
	a.indicators[1].Params[2]=60
	reserved:=frame()
	right:=int((plot.X+plot.W*0.4)*scale)+2
	for y:=bounds.Min.Y;y<bounds.Max.Y;y++{
		for x:=right;x<bounds.Max.X;x++{
			if reserved.RGBAAt(x,y)!=blank.RGBAAt(x,y){t.Fatal("BSP over VPVR reservation")}
		}
	}
	shot(t,tt,"chan-advanced-bsp-clip")
	// Actual drawChan structure selection in the same painter. Deliberate
	// Legacy pivot outside the Advanced suffix must not get remapped.
	a.indicators[1].Hidden=true
	ind.Params[1]=1
	ind.Params[chanParamShowBSP],ind.Params[chanParamShowCandidate]=0,0
	s.structure=chanChart{Pivots:[]chanPivot{{Point:chanPoint{Index:0,Price:23},Known:1}}}
	advanced:=frame()
	if slices.Equal(advanced.Pix,blank.Pix){t.Fatal("advanced structure not painted")}
	ind.Params[chanParamEngine]=0
	legacy:=frame()
	if slices.Equal(legacy.Pix,advanced.Pix)||slices.Equal(legacy.Pix,blank.Pix){t.Fatal("legacy fallback structure not painted")}
	ind.Params[chanParamEngine]=1
	a.bars[3].V++
	if got:=frame();!slices.Equal(got.Pix,legacy.Pix){t.Fatal("stale frame not identical to Legacy structure")}
}

func TestChanAdvancedDisplayBilingualTooltip(t *testing.T){
	a,ind,s,_,res:=advancedDrawFixture(t)
	defer lang.Set("")
	for _,locale:=range []string{"zh-Hans","en"}{
		lang.Set(locale)
		groups:=chanAdvancedBSPGroups(&res,a.bars,2,ind.Params)
		text:=a.chanStructureLegend(ind,s)+"\n"+groups[2].label()+"\n"+strings.Join(chanBSPTooltip(groups[0],res.Identity),"\n")+"\n"+strings.Join(chanBSPTooltip(groups[2],res.Identity),"\n")
		if locale=="en"{
			for _,r:=range text {if unicode.Is(unicode.Han,r){t.Fatalf("untranslated tooltip/legend: %s",text)}}
			if !strings.Contains(text,"Legacy levels")||!strings.Contains(text,"Retrace ratio:")||!strings.Contains(text,"Confirmed: —")||!strings.Contains(text,"Candidate"){t.Fatal("missing metadata or candidate time")}
		}
	}
}

func TestChanAdvancedDisplayActualWorker(t *testing.T){
	a,c,s,_,workers,posts:=advancedReplayFixture(t,"1m",60_000)
	ind:=&c.indicators[0]
	c.bars[0].V++
	a.syncChanAdvanced(ind,s,a.chanClosedInput())
	if v:=a.displayChanStructure(ind,s);v.advanced!=nil||v.chart!=&s.structure{t.Fatal("loading did not fall back")}
	if len(*workers)!=1{t.Fatal("worker not scheduled")}
	(*workers)[0]();(*posts)[0]()
	got:=a.displayChanStructure(ind,s)
	if got.advanced==nil||got.offset!=1||got.count<3{t.Fatal("real core result not selected")}
	// Source key changes without any new draw-time analysis.
	c.bars[2].V++
	if v:=a.displayChanStructure(ind,s);v.advanced!=nil||len(*workers)!=1{t.Fatal("stale core result or render-time scheduling")}
}

func TestChanAdvancedDisplayCalloutRangeAndReservation(t *testing.T){
	a,ind,s,_,_:=advancedDrawFixture(t)
	a.chanShowPlan=true
	ind.Params[7]=1
	s.planReady=true
	s.plans[0]=chanPlan{Long:true,Status:"waiting",EntryLow:23,EntryHigh:24,Trigger:23,Stop:19,Target1:30,Target2:32}
	vpvr,_:=kindOf("vpvr")
	a.indicators=append(a.indicators,newIndicator(vpvr,77,nil))
	ind=&a.indicators[0]
	a.indicators[1].Params[2]=30
	plot:=ui.Rect{X:40,Y:20,W:800,H:400}
	cv:=canvas{r:plot,to:len(a.bars)-1}
	lo,hi:=a.chanOverlayRange(ind,s,cv.to,len(a.bars),22,28,false)
	if lo!=19||hi!=32{t.Fatalf("legacy plan range %v %v",lo,hi)}
	reserved:=a.chanBSPPlot(cv)
	histogram:=chanVPVRWidth(plot.W,30,true)
	if reserved.W>=plot.W-histogram-chanCalloutWidth(plot.W){t.Fatal("BSP reservation covers callouts")}
	ind.Params[chanParamEngine]=0
	l,h:=a.chanOverlayRange(ind,s,cv.to,len(a.bars),22,28,false)
	if l!=lo||h!=hi||a.chanBSPPlot(cv)!=reserved{t.Fatal("mode altered price range/reservation")}
}
