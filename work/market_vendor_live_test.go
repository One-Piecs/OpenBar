package main

import (
	"testing"
	"context"
	"strings"

	"github.com/egoist/mygo/ui"
	"candle/lang"
	"time"

	"candle/market"
)

func TestMarketVendorOHLCVDoesNotPaintQuoteAsCandle(t *testing.T){
	a:=testApp()
	a.set.HubOff=false
	a.set.StocksETH=true
	a.open("US:AAPL","1m")
	a.set.Chart.Type="candle"
	loc,err:=time.LoadLocation("America/New_York")
	if err!=nil{t.Fatal(err)}
	for _,session:=range []struct{hour int;name string;eth bool}{{10,"Intraday",false},{10,"Intraday",true},{8,"Pre",true},{17,"Post",true},{21,"Overnight",true}}{
		a.set.StocksETH=session.eth
		at:=time.Date(2026,12,9,session.hour,15,0,0,loc).UnixMilli()
		a.cell.marketSource=a.share.beginMarketSource(market.ChartHub,true)
		a.bars=[]market.Bar{{T:at,O:13.535,H:13.566,L:13.530,C:13.565,V:26200,Session:session.name}}
		a.quotes[a.symbol]=market.Ticker{Symbol:a.symbol,Last:13.53,ExchangeTime:at+11_000,HubSession:session.name}
		a.share.pricePreview.Store(&market.CandlePricePreview{T:at,At:at+12_000,Price:13.60,Session:session.name,HasTradeActivity:true})
		got,preview:=a.marketPreviewBars(a.bars,at+13_000)
		if preview||got[0]!=a.bars[0]{t.Fatalf("quote modified vendor OHLCV: %+v",got)}
		if a.marketLinePrice(a.bars[0])!=13.53{t.Fatal("quote marker stopped")}
	}
}

func TestMarketVendorShortPollClassification(t *testing.T){
	bar:=func(at int64,c float64)market.Bar{return market.Bar{T:at,O:10,H:12,L:9,C:c,V:10,Session:"Intraday"}}
	before:=[]market.Bar{bar(60_000,10),bar(120_000,11)}
	if !marketVendorLiveTail(before,[]market.Bar{before[0],bar(120_000,12)},130_000,135_000,60_000){t.Fatal("current vendor update suppressed")}
	if !marketVendorLiveTail(before,[]market.Bar{before[1],bar(180_000,12)},175_000,185_000,60_000){t.Fatal("adjacent new bucket suppressed")}
	if marketVendorLiveTail(before,[]market.Bar{bar(60_000,11),bar(120_000,12)},130_000,135_000,60_000){t.Fatal("historical correction treated as live")}
	if marketVendorLiveTail(before,[]market.Bar{bar(240_000,12)},235_000,245_000,60_000){t.Fatal("gap treated as live")}
	if marketVendorLiveTail(before,[]market.Bar{bar(120_000,12)},100_000,135_000,60_000){t.Fatal("stale poll treated as live")}
	if got:=marketVendorRecentClose(before,195_000,60_000,0);got!=120_000{t.Fatalf("close=%d",got)}
	if marketVendorRecentClose(before,195_000,60_000,120_000)!=0{t.Fatal("closed row replayed")}
	if marketVendorRecentClose(before,240_000,60_000,0)!=0{t.Fatal("old close replayed")}
}

func TestMarketVendorStatusAndSeedCloseBoundary(t *testing.T){
	a:=testApp();a.set.HubOff=false;a.open("US:AAPL","1m")
	e:=a.share.beginMarketSource(market.ChartHub,true);a.cell.marketSource=e
	e.lastVendorAt=100_000
	e.vendorActivity.Store(100_000)
	if active,stale:=a.marketVendorStatus(134_000);!active||stale{t.Fatal("healthy vendor marked stale")}
	if active,stale:=a.marketVendorStatus(136_000);!active||!stale{t.Fatal("active vendor failure hidden")}
	e.vendorActivity.Store(0)
	if _,stale:=a.marketVendorStatus(180_000);stale{t.Fatal("quiet vendor marked stale before audit")}
	rows:=[]market.Bar{{T:60_000},{T:120_000},{T:180_000}}
	if got:=marketVendorElapsedThrough(rows,195_000,60_000);got!=120_000{t.Fatalf("seed close boundary=%d",got)}
}

func TestMarketVendorPendingSeedCannotClaimFreshness(t *testing.T){
	a:=testApp()
	a.set.HubOff=false
	a.open("US:MUU","1m")
	e:=a.share.beginMarketSource(market.ChartHub,true,true)
	a.cell.marketSource=e
	e.lastVendorAt=100_000
	if a.marketSourceDegraded(){t.Fatal("pending Hub incorrectly classified as fallback")}
	if active,stale:=a.marketVendorStatus(101_000);!active||!stale{t.Fatal("unverified seed claimed freshness")}
	if !a.marketHistoryUncertain(){t.Fatal("pending seed did not gate signals")}
	e.vendorSeedPending.Store(false)
	if active,stale:=a.marketVendorStatus(101_000);!active||stale{t.Fatal("verified seed failed freshness gate")}
}

func TestMarketVendorSuccessfulButLaggedSnapshot(t *testing.T){
	e:=&marketSourceEpoch{vendorOHLCV:true,lastVendorAt:120_000,vendorTail:market.Bar{T:60_000}}
	e.vendorObserveQuote(120_000,120_000,60_000)
	e.vendorObserveQuote(125_000,125_000,60_000)
	if e.vendorStale(134_999){t.Fatal("grace lost")}
	e.lastVendorAt=135_000 // another successful HTTP read of the same stale tail
	if !e.vendorStale(135_000){t.Fatal("successful old OHLCV hid lag")}
	e.vendorTail=market.Bar{T:120_000}
	e.vendorCheckLag(136_000,60_000)
	if e.vendorStale(136_000){t.Fatal("vendor catchup did not clear lag")}
}

func TestMarketVendorFormingDisplayOnly(t *testing.T){
	a:=testApp()
	a.set.HubOff=false
	a.open("US:MUU","1m")
	a.set.Chart.Type="candle"
	for _,session:=range []struct{name string;eth bool}{{"Intraday",false},{"Intraday",true},{"Pre",true},{"Post",true},{"Overnight",true}}{
		a.set.StocksETH=session.eth
		e:=a.share.beginMarketSource(market.ChartHub,true)
		a.cell.marketSource=e
		last:=market.Bar{T:60_000,O:50.21,H:50.25,L:50.16,C:50.22,V:1000,Session:session.name}
		a.bars=[]market.Bar{last}
		e.lastVendorAt=70_000
		e.vendorTailChangedAt=70_000
		b:=last;b.C=50.15;b.L=50.15;b.V=1500
		e.vendorForming.Store(&marketVendorForming{Bar:b,At:71_000})
		got,preview:=a.marketPreviewBars(a.bars,72_000)
		if !preview||got[0].C!=50.15||got[0].V!=b.V||a.bars[0]!=last{t.Fatalf("session=%s preview=%v got=%+v canonical=%+v",session.name,preview,got,a.bars)}
		e.lastVendorAt=71_000
		e.vendorTailChangedAt=71_000
		// A truly newer vendor cumulative row fences older content;
		// receipt time alone must not discard a more complete frame.
		official:=b;official.V++
		a.bars[0]=official
		if _,preview:=a.marketPreviewBars(a.bars,72_000);preview{t.Fatal("old preview overwrote new vendor response")}
		a.bars[0]=last
		if _,preview:=a.marketPreviewBars(a.bars,72_000);!preview{t.Fatal("receipt time discarded more complete frame")}
		e.lastVendorAt=70_000
		e.vendorTailChangedAt=70_000
		for _,bad:=range []market.Bar{
			{T:120_000,O:50.21,H:50.25,L:50.15,C:50.15,Session:session.name},
		}{
			e.vendorForming.Store(&marketVendorForming{Bar:bad,At:71_000})
			if _,preview:=a.marketPreviewBars(a.bars,72_000);preview{t.Fatal("incompatible aggregate accepted")}
		}
		e.vendorForming.Store(&marketVendorForming{Bar:b,At:71_000})
		if _,preview:=a.marketPreviewBars(a.bars,120_000);preview{t.Fatal("closed candle previewed")}
		if _,preview:=a.marketPreviewBars(a.bars,82_000);!preview{t.Fatal("quiet current bucket lost its last observation")}
	}
}

func TestMarketVendorCompactLiveStatusAndTooltip(t *testing.T){
	a:=testApp()
	a.set.HubOff=false
	a.open("US:MUU","1m")
	e:=a.share.beginMarketSource(market.ChartHub,true)
	a.cell.marketSource=e
	e.lastVendorAt=time.Now().UnixMilli()
	a.err=""
	a.stream=subscribed
	theme:=&ui.Theme{}
	k:=paletteFor(false)
	got,_:=a.streamState(theme,k)
	if a.delay()==0&&got!=lang.T("实时"){t.Fatalf("healthy status %q",got)}
	tooltip:=a.marketSourceTooltip()
	if !strings.Contains(tooltip,"Longbridge Hub")||strings.Contains(tooltip,"\n")||strings.Contains(tooltip,"OHLCV")||strings.Contains(tooltip,lang.T("权威K线轮询")){t.Fatalf("compact tooltip %q",tooltip)}
	detail:=a.marketDataDiagnostic()
	if !strings.Contains(detail,"Longbridge Hub")||!strings.Contains(detail,lang.T("权威K线轮询")){t.Fatalf("tooltip %q",detail)}
	e.vendorSeedPending.Store(true)
	if got,_:=a.streamState(theme,k);got!=lang.T("权威K线待更新"){t.Fatalf("pending seed hidden: %q",got)}
	e.vendorSeedPending.Store(false)
	a.stream=reconnecting
	if got,_:=a.streamState(theme,k);got!=lang.T("重连中"){t.Fatalf("reconnect hidden: %q",got)}
	a.cell.marketSource=a.share.beginMarketSource(market.ChartFallback)
	if got,_:=a.streamState(theme,k);got!=lang.T("备用行情"){t.Fatalf("fallback hidden: %q",got)}
	if !strings.Contains(a.marketDataDiagnostic(),"Yahoo Finance")||!strings.Contains(a.marketSourceTooltip(),"Yahoo Finance"){t.Fatal("fallback provider absent")}
}

func TestMarketVendorNextBucketAndUnchangedSnapshot(t *testing.T){
	a:=testApp();a.set.HubOff=false;a.open("US:MUU","1m")
	a.set.Chart.Type="candle"
	e:=a.share.beginMarketSource(market.ChartHub,true);a.cell.marketSource=e
	last:=market.Bar{T:60_000,O:50.21,H:50.25,L:50.15,C:50.22,V:1000,Session:"Intraday"}
	a.bars=[]market.Bar{last}
	e.vendorTailChangedAt=70_000
	e.lastVendorAt=73_000 // unchanged official snapshot does not fence a push
	b:=last;b.C=50.15
	e.vendorForming.Store(&marketVendorForming{Bar:b,At:72_000})
	visual,ok:=a.marketPreviewBars(a.bars,74_000)
	if !ok||visual[0].C!=50.15{t.Fatal("unchanged poll hid newer preview")}
	a.quotes[a.symbol]=market.Ticker{Last:50.14,ExchangeTime:73_000,HubSession:"Intraday"}
	if got:=a.marketChartPrice(last,visual,ok);got!=50.15{t.Fatalf("axis diverged from candle: %v",got)}
	next:=market.Bar{T:120_000,O:50.15,H:50.16,L:50.14,C:50.14,V:100,Session:"Intraday"}
	e.vendorForming.Store(&marketVendorForming{Bar:next,At:121_000})
	a.share.closedThrough=last.T
	visual,ok=a.marketPreviewBars(a.bars,122_000)
	if !ok||len(visual)!=2||visual[1].C!=50.14||visual[1].V!=next.V||len(a.bars)!=1||a.bars[0]!=last{t.Fatalf("new bucket=%+v ok=%v",visual,ok)}
	next.T=180_000
	e.vendorForming.Store(&marketVendorForming{Bar:next,At:181_000})
	if _,ok:=a.marketPreviewBars(a.bars,182_000);ok{t.Fatal("disjoint bucket accepted")}
}

func TestMarketUnifiedChartSequenceAndZeroMargin(t *testing.T){
	a:=testApp()
	a.set.HubOff=false
	a.open("US:MUU","1m")
	a.set.Chart.Type="candle"
	a.set.Chart.RightBars=0
	a.set.Chart.LockEdges=false
	e:=a.share.beginMarketSource(market.ChartHub,true)
	a.cell.marketSource=e
	now:=int64(1796832250000)
	start:=now-now%60_000
	last:=market.Bar{T:start-60_000,O:50.21,H:50.25,L:50.15,C:50.22,V:1000,Session:"Intraday"}
	next:=market.Bar{T:start,O:50.22,H:50.23,L:50.14,C:50.15,V:125,Session:"Intraday"}
	a.bars=[]market.Bar{last}
	e.vendorForming.Store(&marketVendorForming{Bar:next,At:now})
	a.plotW=600
	a.boxH=400
	a.view=defaultView();a.view.offset=0
	visual,_,ok:=a.chartDisplayBarsAt(now)
	if !ok||len(visual)!=2||visual[1]!=next{t.Fatalf("visual=%+v ok=%v",visual,ok)}
	// Pin a synthetic painter snapshot for deterministic interaction and
	// volume checks, without a wall-clock boundary race.
	a.chartFrame=&marketChartFrame{bars:visual,provisional:ok}
	defer func(){a.chartFrame=nil}()
	if canonical,_:=a.displayBars();len(canonical)!=1||canonical[0]!=last{t.Fatal("canonical series changed")}
	v:=a.chartDisplayView(len(visual),a.plotW)
	x:=v.x(1,a.plotW,len(visual))
	if x<0||x>=a.plotW{t.Fatal("new bucket not visible with zero right margin")}
	if slot,ts:=a.hoverSlot(x);slot!=1||ts!=next.T{t.Fatalf("crosshair slot=%d time=%d",slot,ts)}
	if a.hoverBar(x,10,true)!=1{t.Fatal("legend does not see displayed bucket")}
	if dm:=a.mapper();len(dm.bars)!=2||dm.bars[1]!=next{t.Fatal("drawing mapper uses old series")}
	if got:=a.marketChartPrice(last,visual,true);got!=next.C{t.Fatalf("axis=%v",got)}
	ind:=&indicator{ID:99,Kind:"vol",Params:[]float64{2}}
	vs:=a.chartSeriesFor(ind)
	if len(vs.out[0])!=2||vs.out[0][1]!=next.V{t.Fatal("VOL pane did not consume displayed volume")}
	cs:=a.seriesFor(ind)
	if len(cs.out[0])!=1||cs.out[0][0]!=last.V{t.Fatal("visual volume polluted canonical series")}
	// An explicit visual view must retain the historical right edge.
	a.chartFrame=nil
	a.bars=make([]market.Bar,40)
	for i:=range a.bars{a.bars[i]=last;a.bars[i].T=last.T-int64(39-i)*60_000}
	a.view.offset=-10
	before:=a.view
	a.clampView(&before,a.plotW,len(a.bars))
	after:=a.chartDisplayView(len(a.bars)+1,a.plotW)
	if after.right(len(a.bars)+1)!=before.right(len(a.bars)){t.Fatal("preview shifted historical viewport")}
}

func TestMarketVendorRealtimeNotBlockedByIndependentVolume(t *testing.T){
	a:=testApp()
	a.set.HubOff=false
	a.open("US:MUU","1m")
	a.set.Chart.Type="candle"
	for _,session:=range []struct{name string;eth bool}{{"Intraday",false},{"Intraday",true},{"Pre",true},{"Post",true},{"Overnight",true}}{
		a.set.StocksETH=session.eth
		e:=a.share.beginMarketSource(market.ChartHub,true)
		a.cell.marketSource=e
		last:=market.Bar{T:60_000,O:50.21,H:50.25,L:50.15,C:50.22,V:3000,Session:session.name}
		a.bars=[]market.Bar{last}
		e.vendorTailChangedAt=70_000
		e.lastVendorAt=75_000 // response arrived after the live frame
		b:=last
		b.C=50.15
		b.V=1000
		e.vendorForming.Store(&marketVendorForming{Bar:b,At:72_000})
		got,ok:=a.marketPreviewBars(a.bars,76_000)
		if !ok||got[0]!=b||a.bars[0]!=last{t.Fatalf("session=%s display=%+v ok=%v canonical=%+v",session.name,got,ok,a.bars)}
		e.vendorTailChangedAt=73_000
		if _,ok:=a.marketPreviewBars(a.bars,76_000);ok{t.Fatal("older smaller frame overwrote a newer request cut")}
	}
}

func TestMarketVendorPublicationDoesNotWaitForUI(t *testing.T){
	a:=testApp()
	a.set.HubOff=false
	a.open("US:MUU","1m")
	e:=a.share.beginMarketSource(market.ChartHub,true)
	a.cell.marketSource=e
	var queued []func()
	a.post=func(fn func()){queued=append(queued,fn)}
	b:=market.Bar{T:60_000,O:50.21,H:50.25,L:50.15,C:50.22,V:100,Session:"Intraday"}
	a.publishVendorForming(context.Background(),a.share,e,b,71_000)
	b.C=50.15
	a.publishVendorForming(context.Background(),a.share,e,b,72_000)
	if p:=e.vendorForming.Load();p==nil||p.Bar!=b||len(queued)!=1{t.Fatalf("publication=%+v queued=%d",p,len(queued))}
	queued[0]()
	a.publishVendorForming(context.Background(),a.share,e,market.Bar{},0)
	if e.vendorForming.Load()!=nil{t.Fatal("disconnect did not clear provisional frame")}
}

func TestMarketVendorFirstTradeReplacesZeroVolumePlaceholder(t *testing.T){
	a:=testApp()
	a.set.HubOff=false
	a.open("US:MUU","1m")
	a.set.Chart.Type="candle"
	for _,tc:=range []struct{session string;eth bool}{{"Intraday",false},{"Intraday",true},{"Pre",true},{"Post",true},{"Overnight",true}}{
		a.set.StocksETH=tc.eth
		e:=a.share.beginMarketSource(market.ChartHub,true)
		a.cell.marketSource=e
		last:=market.Bar{T:60_000,O:50.27,H:50.27,L:50.27,C:50.27,V:0,Session:tc.session}
		a.bars=[]market.Bar{last}
		e.vendorTailChangedAt=70_000
		b:=market.Bar{T:last.T,O:50.31,H:50.33,L:50.30,C:50.32,V:100,Session:tc.session}
		e.vendorForming.Store(&marketVendorForming{Bar:b,At:71_000})
		visual,ok:=a.marketPreviewBars(a.bars,72_000)
		if !ok||visual[0]!=b||a.bars[0]!=last{t.Fatalf("session=%s visual=%+v ok=%v canonical=%+v",tc.session,visual,ok,a.bars)}
		e.vendorTailChangedAt=72_000
		if _,ok:=a.marketPreviewBars(a.bars,73_000);ok{t.Fatal("unsequenced pre-cut frame replaced zero-volume vendor row")}
		// A validated reliable forming frame with actual volume is stronger
		// display evidence than a flat carry-forward seed, even if the
		// request for that seed started after the frame arrived.
		e.vendorForming.Store(&marketVendorForming{Bar:b,At:71_000,Order:market.CandleStreamOrder{Connection:1,Sequence:5}})
		visual,ok=a.marketPreviewBars(a.bars,73_000)
		if !ok||visual[0]!=b||a.bars[0]!=last{t.Fatal("reliable pre-cut trade lost behind placeholder",visual)}
		e.vendorTailChangedAt=70_000
		b.V=0
		e.vendorForming.Store(&marketVendorForming{Bar:b,At:71_000})
		if _,ok:=a.marketPreviewBars(a.bars,72_000);ok{t.Fatal("untraded frame replaced placeholder")}
	}
}

func TestMarketVendorPendingBootstrapAllowsProvisionalDisplayOnly(t *testing.T){
	a:=testApp()
	a.set.HubOff=false
	a.open("US:MUU","1m")
	a.set.Chart.Type="candle"
	e:=a.share.beginMarketSource(market.ChartHub,true,true)
	a.cell.marketSource=e
	last:=market.Bar{T:60_000,O:50.21,H:50.25,L:50.15,C:50.22,V:100,Session:"Intraday"}
	a.bars=[]market.Bar{last}
	b:=last
	b.C=50.16
	b.V=120
	e.vendorForming.Store(&marketVendorForming{Bar:b,At:71_000})
	visual,ok:=a.marketPreviewBars(a.bars,72_000)
	if !ok||visual[0]!=b||a.bars[0]!=last{t.Fatalf("pending display=%+v ok=%v",visual,ok)}
	if !e.vendorSeedPending.Load()||!a.marketHistoryUncertain(){t.Fatal("provisional display cleared formal verification gate")}
}

func TestMarketVendorFormingRejectionReasons(t *testing.T){
	last:=market.Bar{T:60_000,O:50.21,H:50.25,L:50.15,C:50.22,V:1000,Session:"Intraday"}
	p:=marketVendorForming{Bar:last,At:72_000}
	check:=func(want string){
		t.Helper()
		if got:=marketVendorFormingDisplayRejection(last,&p,0,70_000,60_000,73_000,false);got!=want{t.Fatalf("got %q want %q",got,want)}
	}
	check("")
	p.Bar.O=50.20
	check("")
	last.V=0 // non-flat zero volume is not a carry-forward placeholder
	check("")
	if got:=marketVendorFormingDisplayRejection(last,&p,0,p.At,60_000,73_000,false);got!="OPEN_MISMATCH"{t.Fatal("old conflicting open accepted",got)}
	last.O,last.H,last.L,last.C=50.21,50.21,50.21,50.21
	check("")
	p.Bar=last
	p.Bar.Session="Pre"
	check("SESSION_FILTER")
	p.Bar=last
	p.Bar.T=180_000
	check("MISSING_BUCKET")
	if got:=marketVendorFormingDisplayRejection(last,nil,0,70_000,60_000,73_000,false);got!="NO_LIVE_CANDLE"{t.Fatal(got)}
}

func TestMarketVendorVisualChainDoesNotInventMissingRows(t *testing.T){
	a:=testApp()
	a.set.HubOff=false
	a.open("US:MUU","1m")
	a.set.Chart.Type="candle"
	for _,tc:=range []struct{session string;eth bool}{{"Intraday",false},{"Intraday",true},{"Pre",true},{"Post",true},{"Overnight",true}}{
		a.set.StocksETH=tc.eth
		e:=a.share.beginMarketSource(market.ChartHub,true)
		a.cell.marketSource=e
		base:=market.Bar{T:60_000,O:50.21,H:50.25,L:50.15,C:50.22,V:1000,Session:tc.session}
		a.bars=[]market.Bar{base}
		a.share.closedThrough=base.T
		one:=base;one.T=120_000;one.C=50.15;one.V=100
		two:=one;two.T=180_000;two.C=50.23;two.V=200
		three:=two;three.T=240_000;three.C=50.24
		p:=nextVendorForming(nil,one,121_000)
		e.vendorForming.Store(p)
		got,ok:=a.marketPreviewBars(a.bars,180_500)
		if !ok||len(got)!=2||got[1]!=one{t.Fatal("actual elapsed missing row disappeared at rollover")}
		p=nextVendorForming(p,two,181_000)
		p=nextVendorForming(p,three,241_000)
		e.vendorForming.Store(p)
		got,ok=a.marketPreviewBars(a.bars,242_000)
		if !ok||len(got)!=4||got[1]!=one||got[2]!=two||got[3]!=three||len(a.bars)!=1{t.Fatalf("session=%s got=%+v ok=%v",tc.session,got,ok)}
		official:=one;official.C=50.24;official.V=150
		a.bars=append(a.bars,official)
		a.share.closedThrough=official.T
		got,ok=a.marketPreviewBars(a.bars,242_000)
		if !ok||len(got)!=4||got[1]!=official||got[2]!=two||got[3]!=three{t.Fatal("official closed row not preferred")}
		gap:=three;gap.T=300_000
		e.vendorForming.Store(nextVendorForming(nextVendorForming(nil,two,181_000),gap,301_000))
		got,ok=a.marketPreviewBars(a.bars,302_000)
		if !ok||len(got)!=3||got[2]!=two{t.Fatalf("gap prefix=%+v",got)}
		e.vendorForming.Store(nil)
		if got,ok=a.marketPreviewBars(a.bars,302_000);ok||len(got)!=2{t.Fatal("disconnect retained provisional rows")}
	}
}

func TestMarketVendorVisualChainBoundedAndImmutable(t *testing.T){
	b:=market.Bar{T:60_000,O:50.21,H:50.25,L:50.15,C:50.22,V:100,Session:"Intraday"}
	p:=nextVendorForming(nil,b,b.T+1000)
	first:=p
	for range 20{
		b.T+=60_000
		p=nextVendorForming(p,b,b.T+1000)
	}
	if len(p.Previous)!=maxVendorVisualBuckets-1||first.Bar.T!=60_000||len(first.Previous)!=0{t.Fatal("unbounded or mutated snapshot")}
	if nextVendorForming(p,first.Bar,first.At)!=nil{t.Fatal("old frame rewound chain")}
	b.C=50.24
	q:=nextVendorForming(p,b,b.T+2000)
	if q==nil||len(q.Previous)!=len(p.Previous)||q.Bar.C!=50.24||p.Bar.C==q.Bar.C{t.Fatal("same-bucket update mutated prior frame")}
}

func TestMarketReceiptToPainterMatchingObservation(t *testing.T){
	b:=market.Bar{T:60_000,O:50,H:51,L:49,C:50,V:100,Session:"Intraday"}
	p:=&marketVendorForming{Bar:b,At:71_000}
	var m marketPaintLatency
	m.record(p,b,71_025)
	m.record(p,b,72_000)
	if m.samples!=1||m.last!=25||m.max!=25{t.Fatalf("sample=%+v",m)}
	next:=*p;next.At=72_000;next.Bar.C=51
	m.record(&next,b,72_050)
	if m.samples!=1{t.Fatal("unpainted frame measured")}
	m.record(&next,next.Bar,72_050)
	if m.samples!=2||m.last!=50||m.max!=50{t.Fatalf("sample=%+v",m)}
}

func TestMarketVisualBuiltInIndicatorDoesNotMutateCanonical(t *testing.T){
	a:=testApp()
	a.set.HubOff=false
	a.open("US:MUU","1m")
	a.set.Chart.Type="candle"
	base:=market.Bar{T:60_000,O:50,H:51,L:49,C:50,V:100,Session:"Intraday"}
	b:=base;b.T+=60_000;b.C=51
	a.bars=[]market.Bar{base}
	a.chartFrame=&marketChartFrame{bars:[]market.Bar{base,b},provisional:true}
	defer func(){a.chartFrame=nil}()
	for i,kind:=range []string{"ma","ema","vol"}{
		ind:=&indicator{ID:int64(900+i),Kind:kind,Params:[]float64{1}}
		c:=a.seriesFor(ind)
		v:=a.chartSeriesFor(ind)
		if len(v.out[0])!=2||len(c.out[0])!=1||v==c{t.Fatalf("%s canonical/display mismatch",kind)}
		if v!=a.chartSeriesFor(ind){t.Fatal("duplicate calculation in one painter")}
		if kind!="vol"&&v.out[0][1]!=51{t.Fatalf("%s close=%v",kind,v.out[0][1])}
	}
}


// Reproduce the reported SOXL night-session divergence using a real
// dedicated candle preview, not the separate quote mailbox.
func TestMarketVendorDedicatedPreviewAdvancesOnlyExistingFormingRow(t *testing.T){
	a:=testApp()
	a.set.HubOff=false
	a.open("US:SOXL","1m")
	a.set.Chart.Type="candle"
	loc,err:=time.LoadLocation("America/New_York")
	if err!=nil{t.Fatal(err)}
	for _,tc:=range []struct{hour int;session string;eth bool}{{10,"Intraday",false},{10,"Intraday",true},{8,"Pre",true},{17,"Post",true},{21,"Overnight",true}}{
		a.set.StocksETH=tc.eth
		at:=time.Date(2026,12,9,tc.hour,15,0,0,loc).UnixMilli()
		e:=a.share.beginMarketSource(market.ChartHub,true);a.cell.marketSource=e
		last:=market.Bar{T:at,O:35.20,H:35.42,L:35.10,C:35.36,V:1000,Session:tc.session}
		a.bars=[]market.Bar{last}
		a.share.closedThrough=at-60_000
		e.vendorTailChangedAt=at+10_000
		b:=last;b.C=35.40;b.V=1200
		frame:=&marketVendorForming{Bar:b,At:at+15_000}
		e.vendorForming.Store(frame)
		q:=market.Ticker{Symbol:a.symbol,Last:35.37,ExchangeTime:at+17_000,HubSession:tc.session}
		a.quotes[a.symbol]=q
		p:=market.CandlePricePreview{T:at,At:at+17_000,Price:35.37,Session:tc.session,HasTradeActivity:true}
		a.share.pricePreview.Store(&p)
		got,ok:=a.marketPreviewBars(a.bars,at+18_000)
		if !ok||got[0].C!=35.37||got[0].O!=b.O||got[0].H!=b.H||got[0].L!=b.L||got[0].V!=b.V||a.bars[0]!=last||frame.Bar!=b{t.Fatalf("session=%s visual=%+v canonical=%+v",tc.session,got,a.bars)}
		if a.marketChartPrice(last,got,ok)!=35.37{t.Fatal("axis did not follow displayed candle")}
		for _,bad:=range []market.CandlePricePreview{
			{T:at,At:at+14_000,Price:35.33,Session:tc.session},
			{T:at,At:at+15_000,Price:35.33,Session:tc.session},
			{T:at+60_000,At:at+17_000,Price:35.33,Session:tc.session},
			{T:at,At:at+17_000,Price:35.33,Session:"unknown"},
		}{
			a.share.pricePreview.Store(&bad)
			got,_:=a.marketPreviewBars(a.bars,at+18_000)
			if got[0].C!=35.40||len(got)!=1{t.Fatal("ineligible preview rewound or invented a bucket",bad)}
		}
		a.share.pricePreview.Store(nil)
		got,_=a.marketPreviewBars(a.bars,at+18_000)
		if got[0].C!=35.40{t.Fatal("independent quote overwrote candle")}
		a.share.pricePreview.Store(&p)
		e.vendorTailChangedAt=at+18_000
		got,_=a.marketPreviewBars(a.bars,at+19_000)
		if got[0].C==35.37{t.Fatal("old preview overwrote official cut")}
		a.share.closedThrough=at
		got,ok=a.marketPreviewBars(a.bars,at+19_000)
		if ok||got[0]!=last{t.Fatal("closed row changed")}
	}
}

func TestMarketVendorNewerRangeConflictPreservesAuthority(t *testing.T){
	// Minimal regression case derived from the captured SOXL range conflict.
	// Relative timestamps and literals only; never commit the original capture.
	for _,session:=range []string{"Intraday","Pre","Post","Overnight"}{
		eth:=session!="Intraday"
		base:=market.Bar{T:60_000,O:34.39,H:34.44,L:34.38,C:34.40,V:8742,Session:session}
		b:=market.Bar{T:60_000,O:34.39,H:34.50,L:34.39,C:34.50,V:13126,Session:session}
		frame:=&marketVendorForming{Bar:b,At:76_000}
		rows:=[]market.Bar{base}
		got,changed,reason:=marketVendorVisualBars(rows,frame,0,61_000,60_000,77_000,eth)
		if !changed||reason!=""||got[0].C!=b.C||got[0].H!=b.H||got[0].L!=base.L||got[0].O!=base.O||got[0].V!=base.V||rows[0]!=base||frame.Bar!=b{t.Fatalf("range conflict: %s %v %v %s",session,got,changed,reason)}
		for _,cut:=range []int64{0,76_000,77_000}{
			got,changed,reason=marketVendorVisualBars(rows,frame,0,cut,60_000,77_000,eth)
			if changed||got[0]!=base||reason!="RANGE_SHRINK"{t.Fatal("unverified or older range conflict accepted",cut,reason)}
		}
		got,changed,_=marketVendorVisualBars(rows,frame,base.T,61_000,60_000,77_000,eth)
		if changed||got[0]!=base{t.Fatal("sealed candle changed")}
		b.O=34.40;frame=&marketVendorForming{Bar:b,At:76_000}
		got,changed,_=marketVendorVisualBars(rows,frame,0,61_000,60_000,77_000,eth)
		if !changed||got[0].O!=base.O||got[0].V!=base.V||got[0].C!=b.C||got[0].L!=base.L||rows[0]!=base{t.Fatal("conflicting open changed authority or blocked price")}
		for _,cut:=range []int64{0,76_000,77_000}{
			got,changed,reason=marketVendorVisualBars(rows,frame,0,cut,60_000,77_000,eth)
			if changed||got[0]!=base||reason!="OPEN_MISMATCH"{t.Fatal("old conflicting open accepted",cut,reason)}
		}
	}
}

func TestMarketVendorConflictingOpenProjectionOnly(t *testing.T){
	// Reduced third-capture scenario: a differing open must not freeze
	// the close. No original capture or precise real event times stored.
	for _,session:=range []string{"Intraday","Pre","Post","Overnight"}{
		base:=market.Bar{T:60_000,O:33.920,H:33.930,L:33.890,C:33.890,V:4729,Session:session}
		b:=market.Bar{T:60_000,O:33.911,H:33.930,L:33.890,C:33.920,V:6739,Session:session}
		frame:=&marketVendorForming{Bar:b,At:76_000}
		rows:=[]market.Bar{base}
		got,ok,reason:=marketVendorVisualBars(rows,frame,0,70_000,60_000,77_000,session!="Intraday")
		if !ok||reason!=""||got[0].O!=base.O||got[0].V!=base.V||got[0].C!=b.C||got[0].H!=base.H||got[0].L!=base.L||rows[0]!=base||frame.Bar!=b{t.Fatalf("session %s: %v %v %s",session,got,ok,reason)}
		b.Session="Post";if session=="Post"{b.Session="Pre"};frame.Bar=b
		got,ok,_=marketVendorVisualBars(rows,frame,0,70_000,60_000,77_000,true)
		if ok||got[0]!=base{t.Fatal("cross-session overwrite")}
	}
}


func TestMarketVendorReliablePlaceholderAcrossRESTCut(t *testing.T){
	for _,tc:=range []struct{session string;eth bool}{{"Intraday",false},{"Intraday",true},{"Pre",true},{"Post",true},{"Overnight",true}}{
		// Reduced fifth-capture case, relative times; no raw capture.
		base:=market.Bar{T:60_000,O:34.68,H:34.68,L:34.68,C:34.68,Session:tc.session}
		b:=market.Bar{T:60_000,O:34.69,H:34.69,L:34.69,C:34.69,V:208,Session:tc.session}
		frame:=marketVendorForming{Bar:b,At:60_714,Order:market.CandleStreamOrder{Connection:7,Sequence:5}}
		rows:=[]market.Bar{base}
		for _,cut:=range []int64{60_714,63_132}{
			got,ok,reason:=marketVendorVisualBars(rows,&frame,0,cut,60_000,63_367,tc.eth)
			if !ok||got[0]!=b||rows[0]!=base||frame.Bar!=b||reason!=""{t.Fatalf("session %s cut %d: %v %v %s",tc.session,cut,got,ok,reason)}
		}
		for _,bad:=range []struct{name string;official market.Bar;frame marketVendorForming;closed,cut,now int64;eth bool}{
			{"sealed",base,frame,base.T,63_132,63_367,tc.eth},
			{"elapsed",base,frame,0,63_132,120_000,tc.eth},
			{"future cut",base,frame,0,120_000,63_367,tc.eth},
			{"nonzero official volume",func()market.Bar{x:=base;x.V=1;return x}(),frame,0,63_132,63_367,tc.eth},
			{"nonflat official",func()market.Bar{x:=base;x.H=34.70;return x}(),frame,0,63_132,63_367,tc.eth},
			{"legacy",base,marketVendorForming{Bar:b,At:frame.At},0,63_132,63_367,tc.eth},
			{"no trade",base,func()marketVendorForming{x:=frame;x.Bar.V=0;return x}(),0,63_132,63_367,tc.eth},
			{"wrong session",base,func()marketVendorForming{x:=frame;x.Bar.Session="Pre";if tc.session=="Pre"{x.Bar.Session="Post"};return x}(),0,63_132,63_367,true},
			{"previous bucket",base,func()marketVendorForming{x:=frame;x.Bar.T=1;return x}(),0,63_132,63_367,tc.eth},
			{"missing bucket",base,func()marketVendorForming{x:=frame;x.Bar.T=180_000;return x}(),0,63_132,63_367,tc.eth},
		}{
			input:=[]market.Bar{bad.official}
			got,ok,reason:=marketVendorVisualBars(input,&bad.frame,bad.closed,bad.cut,60_000,bad.now,bad.eth)
			if ok||len(got)!=1||got[0]!=bad.official||input[0]!=bad.official||reason==""{t.Fatalf("session %s %s: %v %v %s",tc.session,bad.name,got,ok,reason)}
		}
	}
}

func TestMarketVendorRepaintWatchdogDoesNotDependOnEligiblePreview(t *testing.T) {
	a:=testApp()
	a.set.HubOff=false
	a.open("US:MUU","1m")
	a.set.Chart.Type="candle"
	e:=a.share.beginMarketSource(market.ChartHub,true)
	a.cell.marketSource=e
	last:=market.Bar{T:60_000,O:50,H:51,L:49,C:50,V:100,Session:"Intraday"}
	a.stream=subscribed
	if !a.marketLiveRepaintNeeded(e,last,75_000) { t.Fatal("quiet initial forming bucket lacks repaint watchdog") }
	e.vendorActivity.Store(130_000)
	if !a.marketLiveRepaintNeeded(e,last,150_000) { t.Fatal("active stream with stale canonical candle lacks repaint watchdog") }
	if a.marketLiveRepaintNeeded(e,last,260_001) { t.Fatal("quiet closed chart keeps repainting") }
	a.replay.active=true
	if a.marketLiveRepaintNeeded(e,last,150_000) { t.Fatal("replay should not use live repaint watchdog") }
	a.replay.active=false
	a.share.beginMarketSource(market.ChartFallback)
	if a.marketLiveRepaintNeeded(e,last,150_000) { t.Fatal("retired epoch should not use repaint watchdog") }
}
