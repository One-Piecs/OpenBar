package main

import (
	"context"
	"math"
	"testing"
	"time"

	"candle/market"
)

func TestMarketQuoteEventWatermark(t *testing.T) {
	current := market.Ticker{Symbol: "US:AAPL", Last: 105.20, ExchangeTime: 1005}
	for _, tc := range []struct {
		name string
		quote market.Ticker
		accept bool
	}{
		{"older", market.Ticker{Last: 105.10, ExchangeTime: 1003}, false},
		{"newer", market.Ticker{Last: 105.30, ExchangeTime: 1006}, true},
		{"invalid", market.Ticker{Last: 0, ExchangeTime: 1006}, false},
		{"legacy", market.Ticker{Last: 105.30}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := marketQuoteAccepts(current, tc.quote); got != tc.accept {
				t.Fatalf("accept=%v want=%v", got, tc.accept)
			}
		})
	}
}

func TestMarketQuoteMailboxCoalescesUntilUIConsumes(t *testing.T) {
	var mailbox marketQuoteMailbox
	for i := int64(1); i <= 1000; i++ {
		scheduled := mailbox.offer(market.Ticker{Symbol:"US:AAPL", Last:float64(i), ExchangeTime:i})
		if scheduled != (i == 1) {
			t.Fatalf("update %d scheduled=%v", i, scheduled)
		}
	}
	mailbox.offer(market.Ticker{Symbol:"US:AAPL", Last:1, ExchangeTime:1})
	got := mailbox.drain()
	if len(got) != 1 || got["US:AAPL"].Last != 1000 {
		t.Fatalf("drained=%+v", got)
	}
	if !mailbox.offer(market.Ticker{Symbol:"US:AAPL", Last:1001, ExchangeTime:1001}) {
		t.Fatal("new UI task not scheduled after drain")
	}
}

func TestMarketBarRecoveryWatermark(t *testing.T) {
	var w marketBarWatermark
	w.mark(1)
	rev := w.version()
	w.mark(3)
	rows := w.safe([]market.Bar{{T:1,C:10},{T:2,C:11},{T:3,C:12}}, rev)
	if len(rows) != 2 || rows[0].T != 1 || rows[1].T != 2 {
		t.Fatalf("overwrote concurrent push: %+v", rows)
	}
	if !marketRecoveryChanges([]market.Bar{{T:1,C:10},{T:3,C:12}}, rows) {
		t.Fatal("missing bar not detected")
	}
	if marketRecoveryChanges(rows, rows) {
		t.Fatal("identical recovery marked changed")
	}
}

func TestMarketPriceLineUsesLiveQuote(t *testing.T) {
	a := testApp()
	a.open("US:AAPL", "1m")
	a.set.HubOff = false
	a.set.StocksETH = true
	last := market.Bar{T:1000,O:100,H:102,L:99,C:101,V:20}
	a.quotes[a.symbol] = market.Ticker{Symbol:a.symbol, Last:103, ExchangeTime:2000}
	if got := a.marketLinePrice(last); got != 103 {
		t.Fatalf("price line=%v want live quote", got)
	}
	a.quotes[a.symbol] = market.Ticker{Last:103, ExchangeTime:999}
	if a.marketLinePrice(last) != last.C {
		t.Fatal("stale quote replaced bar close")
	}
	a.quotes[a.symbol] = market.Ticker{Last:103, ExchangeTime:2000, Ext:&market.ExtQuote{Price:103, Base:101, Session:market.SessionOvernight}}
	a.set.StocksETH = false
	if a.marketLinePrice(last) != last.C {
		t.Fatal("overnight quote changed regular-only marker")
	}
	a.set.StocksETH = true
	a.replay.active = true
	if a.marketLinePrice(last) != last.C {
		t.Fatal("live quote leaked into historical replay")
	}
}

func TestMarketCandlePreviewIsDisplayOnly(t *testing.T) {
	last := market.Bar{T:60_000,O:100,H:102,L:99,C:101,V:20,Session:"Pre"}
	p := market.CandlePricePreview{T:60_000,At:80_000,Price:103,Session:"Pre"}
	got,ok := previewCandle(last,p,60_000,81_000)
	if !ok || got.C!=103 || got.H!=103 || got.O!=100 || got.L!=99 || got.V!=20 || last.C!=101 {
		t.Fatalf("preview=%+v original=%+v ok=%v",got,last,ok)
	}
	p.T=120_000
	if _,ok:=previewCandle(last,p,60_000,121_000);ok { t.Fatal("preview fabricated a missing bucket") }
	p.T=60_000
	if _,ok:=previewCandle(last,p,60_000,120_000);ok { t.Fatal("preview changed a closed bar") }
	p.Session="Post"
	if _,ok:=previewCandle(last,p,60_000,81_000);ok { t.Fatal("preview crossed sessions") }
}

func TestMarketPreviewRecoveryIsCoalesced(t *testing.T) {
	f := &sharedFeed{previewRecovery:make(chan struct{},1)}
	f.requestPreviewRecovery("1m",1000)
	for i:=int64(1001); i<6000; i++ {
		f.requestPreviewRecovery("1m",i)
	}
	if len(f.previewRecovery)!=1 || f.lastPreviewPull.Load()!=1000 {
		t.Fatal("preview triggered unbounded pulls")
	}
	<-f.previewRecovery
	f.requestPreviewRecovery("1m",6000)
	if len(f.previewRecovery)!=1 || f.lastPreviewPull.Load()!=6000 {
		t.Fatal("preview recovery did not rearm")
	}
}

func TestMarketLongGapRetainsEarliestAnchor(t *testing.T){
	f:=&sharedFeed{recoverMarket:make(chan struct{},1)}
	f.requireMarketAnchor(200)
	f.requireMarketAnchor(300)
	f.requireMarketAnchor(100)
	if f.recoveryAnchor.Load()!=100 || len(f.recoverMarket)!=1 {t.Fatal("gap anchor lost or recovery not coalesced")}
	if marketRecoveryOverlaps([]market.Bar{{T:100},{T:300}},[]market.Bar{{T:200},{T:400}}) {t.Fatal("disjoint pages accepted")}
	if !marketRecoveryOverlaps([]market.Bar{{T:100},{T:300}},[]market.Bar{{T:200},{T:300},{T:400}}) {t.Fatal("overlap rejected")}
}

func TestMarketResumeSnapshotCannotOverwriteConcurrentPush(t *testing.T){
	cut:=market.Ticker{Symbol:"US:AAPL",Last:100,Open:99,ExchangeTime:1000}
	current:=cut
	current.Last=101
	if marketRecoveryQuoteAccepts(cut,current,cut){t.Fatal("same-time newer UI revision overwritten")}
	fresh:=current;fresh.ExchangeTime=1001
	if !marketRecoveryQuoteAccepts(cut,current,fresh){t.Fatal("strictly newer recovery rejected")}
	current.ExchangeTime=0
	if marketRecoveryQuoteAccepts(cut,current,fresh){t.Fatal("concurrent untimed fallback overwritten")}
	if !marketRecoveryQuoteAccepts(cut,cut,fresh){t.Fatal("quiet gap not recovered")}
}
func TestMarketWatchReplacementCancelsRecovery(t *testing.T){
	ctx,cancel:=context.WithCancel(t.Context())
	s:=marketSyncState{watchEpoch:4,recovering:true,cancel:cancel,lastRecovery:time.Now()}
	s.advanceWatch()
	if ctx.Err()==nil||s.watchEpoch!=5||s.recovering||s.cancel!=nil||!s.lastRecovery.IsZero(){t.Fatalf("replacement did not retire old recovery: %+v",s)}
}

func TestMarketQuoteOnlyPreviewRTHAndETH(t *testing.T){
	loc,err:=time.LoadLocation("America/New_York")
	if err!=nil{t.Fatal(err)}
	for _,tc:=range []struct{hour int;session string;eth,ok bool}{
		{10,"Intraday",false,true},{10,"Intraday",true,true},
		{8,"Pre",true,true},{8,"Pre",false,false},
		{17,"Post",true,true},{17,"Post",false,false},
		{21,"Overnight",true,true},{20,"Overnight",true,false},
	}{
		at:=time.Date(2026,12,9,tc.hour,0,0,0,loc).UnixMilli()
		b:=market.Bar{T:at,O:100,H:102,L:99,C:101,V:20,Session:tc.session}
		q:=market.Ticker{Symbol:"US:AAPL",Last:103,ExchangeTime:at+10_000,HubSession:tc.session}
		p,ok:=quoteCandlePreview(b,q,60_000,at+11_000,tc.eth)
		if ok!=tc.ok{t.Fatalf("%+v accepted=%v",tc,ok)}
		if ok{
			got,yes:=previewCandle(b,p,60_000,at+11_000)
			if !yes||got.C!=103||got.O!=b.O||got.V!=b.V||b.C!=101{t.Fatalf("display mutated authority: %+v",got)}
		}
		q.ExchangeTime=at+60_000
		if _,ok:=quoteCandlePreview(b,q,60_000,at+61_000,tc.eth);ok{t.Fatal("next bucket stretched old candle")}
	}
}
func TestMarketQuotePreviewUsesLatestWithoutHubPreview(t *testing.T){
	a:=testApp()
	a.set.HubOff=false
	a.set.StocksETH=true
	a.open("US:AAPL","1m")
	a.set.Chart.Type="candle"
	loc,err:=time.LoadLocation("America/New_York")
	if err!=nil{t.Fatal(err)}
	at:=time.Date(2026,12,9,8,0,0,0,loc).UnixMilli()
	a.cell.marketSource=a.share.beginMarketSource(market.ChartHub)
	a.bars=[]market.Bar{{T:at,O:100,H:102,L:99,C:101,V:20,Session:"Pre"}}
	a.quotes[a.symbol]=market.Ticker{Symbol:a.symbol,Last:103,ExchangeTime:at+10_000,HubSession:"Pre"}
	a.share.pricePreview.Store(&market.CandlePricePreview{T:at,At:at+9000,Price:102,Session:"Pre"})
	got,ok:=a.marketPreviewBars(a.bars,at+11_000)
	if !ok||got[0].C!=103||a.bars[0].C!=101{t.Fatalf("visual=%+v ok=%v",got,ok)}
	a.share.pricePreview.Store(nil)
	got,ok=a.marketPreviewBars(a.bars,at+11_000)
	if !ok||got[0].C!=103{t.Fatal("missing dedicated preview froze candle")}
	a.share.closedThrough=at
	if _,ok:=a.marketPreviewBars(a.bars,at+11_000);ok{t.Fatal("confirmed candle altered")}
	a.share.closedThrough=0
	a.replay.active=true
	if _,ok:=a.marketPreviewBars(a.bars,at+11_000);ok{t.Fatal("replay candle altered")}
}

func TestMarketPreviewRejectsIneligibleNewerObservation(t *testing.T) {
	a := testApp()
	a.set.HubOff = false
	a.set.StocksETH = true
	a.open("US:AAPL", "1m")
	a.set.Chart.Type = "candle"
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 9, 8, 0, 0, 0, loc).UnixMilli()
	a.cell.marketSource = a.share.beginMarketSource(market.ChartHub)
	a.bars = []market.Bar{{T: at, O: 100, H: 102, L: 99, C: 101, V: 20, Session: "Pre"}}
	now := at + 15_000
	quote := market.Ticker{Symbol: a.symbol, Last: 104, ExchangeTime: at + 10_000, HubSession: "Pre"}
	preview := market.CandlePricePreview{T: at, At: at + 9_000, Price: 103, Session: "Pre"}
	for _, tc := range []struct {
		name string
		q market.Ticker
		p market.CandlePricePreview
		want float64
	}{
		{"newer wrong-session quote", market.Ticker{Last: 105, ExchangeTime: at + 11_000, HubSession: "Post"}, preview, 103},
		{"newer nonfinite quote", market.Ticker{Last: math.NaN(), ExchangeTime: at + 11_000, HubSession: "Pre"}, preview, 103},
		{"future quote", market.Ticker{Last: 105, ExchangeTime: at + 30_000, HubSession: "Pre"}, preview, 103},
		{"newer wrong-bucket preview", quote, market.CandlePricePreview{T: at + 60_000, At: at + 12_000, Price: 105, Session: "Pre"}, 104},
		{"newer wrong-session preview", quote, market.CandlePricePreview{T: at, At: at + 12_000, Price: 105, Session: "Post"}, 104},
		{"newer valid preview", quote, market.CandlePricePreview{T: at, At: at + 12_000, Price: 105, Session: "Pre"}, 105},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a.quotes[a.symbol] = tc.q
			a.share.pricePreview.Store(&tc.p)
			got, ok := a.marketPreviewBars(a.bars, now)
			if !ok || got[0].C != tc.want || got[0].O != 100 || got[0].V != 20 || a.bars[0].C != 101 {
				t.Fatalf("visual=%+v ok=%v want=%v", got, ok, tc.want)
			}
		})
	}
	// A legitimate newest observation equal to the canonical close must not
	// revive an older, different preview.
	a.quotes[a.symbol] = market.Ticker{Last: 101, ExchangeTime: at + 10_000, HubSession: "Pre"}
	a.share.pricePreview.Store(&preview)
	if _, ok := a.marketPreviewBars(a.bars, now); ok {
		t.Fatal("older price revived after newest quote matched close")
	}
}

func TestMarketPriceLineRespectsSourceGeneration(t *testing.T) {
	a := testApp()
	a.set.HubOff = false
	a.set.StocksETH = true
	a.open("US:AAPL", "1m")
	last := market.Bar{T: 1000, C: 101}
	a.quotes[a.symbol] = market.Ticker{Last: 103, ExchangeTime: 2000, HubSession: "Intraday"}
	a.cell.marketSource = a.share.beginMarketSource(market.ChartHub)
	if a.marketLinePrice(last) != 103 {
		t.Fatal("applied Hub quote not displayed")
	}
	fallback := a.share.beginMarketSource(market.ChartFallback)
	if a.marketLinePrice(last) != last.C {
		t.Fatal("pending source transition used unrelated quote")
	}
	a.cell.marketSource = fallback
	if a.marketLinePrice(last) != last.C {
		t.Fatal("fallback chart used unrelated quote")
	}
	hub := a.share.beginMarketSource(market.ChartHub)
	if a.marketLinePrice(last) != last.C {
		t.Fatal("pending Hub seed used unrelated quote")
	}
	a.cell.marketSource = hub
	if a.marketLinePrice(last) != 103 {
		t.Fatal("Hub quote not restored")
	}
	a.quotes[a.symbol] = market.Ticker{Last: math.Inf(1), ExchangeTime: 2000}
	if a.marketLinePrice(last) != last.C {
		t.Fatal("nonfinite quote reached chart axis")
	}
}

func TestMarketMailboxPreservesRecoveryProvenance(t *testing.T){
	var m marketQuoteMailbox
	q:=market.Ticker{Symbol:"US:AAPL",Last:100,ExchangeTime:1000}
	if !m.offer(q){t.Fatal("first event must schedule")}
	q.Last,q.ExchangeTime=101,1001
	if m.offerEvent(q,true){t.Fatal("recovery must coalesce")}
	old:=q;old.ExchangeTime=1000
	m.offer(old)
	batch,recovered:=m.drainEvents()
	if batch[q.Symbol].Last!=101||!recovered[q.Symbol]{t.Fatal("recovery provenance lost")}
	m.offerEvent(q,true)
	q.Last,q.ExchangeTime=102,1002
	m.offer(q)
	batch,recovered=m.drainEvents()
	if batch[q.Symbol].Last!=102||recovered[q.Symbol]{t.Fatal("new live provenance lost")}
}


// Reproduction of the captured 34.83 -> untimed 36.05 fallback.
func TestMarketOvernightFallbackProtectsRecentSession(t *testing.T){
	at:=time.Date(2026,12,10,7,15,41,0,time.UTC).UnixMilli()
	current:=market.Ticker{Symbol:"US:SOXL",Last:34.83,ExchangeTime:at,HubSession:"Overnight"}
	fallback:=market.Ticker{Symbol:current.Symbol,Last:36.05}
	if !marketOvernightFallbackBlocked(current,fallback,at+1232){t.Fatal("untimed fallback overwrote active overnight price")}
	fallback.ExchangeTime=at+1000;fallback.HubSession="Post"
	if !marketOvernightFallbackBlocked(current,fallback,at+1232){t.Fatal("other-session quote overwrote active overnight price")}
	fallback.HubSession="Overnight";fallback.Last=34.84
	if marketOvernightFallbackBlocked(current,fallback,at+1232)||!marketQuoteAccepts(current,fallback){t.Fatal("valid recovery blocked")}
	fallback.ExchangeTime=0;fallback.HubSession=""
	if marketOvernightFallbackBlocked(current,fallback,at+120001){t.Fatal("stale quote blocked fallback indefinitely")}
	current.Symbol="HK:00700";fallback.Symbol=current.Symbol
	if marketOvernightFallbackBlocked(current,fallback,at+1232){t.Fatal("non-US behavior changed")}
}

func TestMarketSameMillisecondReliablePreviewOrder(t *testing.T){
	base:=market.Bar{T:60_000,O:34.78,H:34.87,L:34.76,C:34.83,V:15357,Session:"Overnight"}
	frame:=&marketVendorForming{Bar:base,At:75_820,Order:market.CandleStreamOrder{Connection:6,Sequence:5}}
	p:=market.CandlePricePreview{T:60_000,At:75_000,ReceivedAt:75_820,Price:34.84,Session:"Overnight",Order:market.CandleStreamOrder{Connection:6,Sequence:6}}
	got,ok:=marketVendorPricePreview(base,frame,&p,0,70_000,60_000,76_000,true)
	if !ok||got.C!=34.84||got.O!=base.O||got.V!=base.V{t.Fatal("valid ordered preview blocked",got)}
	for _,order:=range []market.CandleStreamOrder{{Connection:6,Sequence:5},{Connection:6,Sequence:4},{Connection:7,Sequence:6},{}}{
		p.Order=order
		if got,ok:=marketVendorPricePreview(base,frame,&p,0,70_000,60_000,76_000,true);ok||got!=base{t.Fatal("invalid or legacy tie accepted",order)}
	}
	p.Order=market.CandleStreamOrder{Connection:6,Sequence:6}
	if _,ok:=marketVendorPricePreview(base,frame,&p,base.T,70_000,60_000,76_000,true);ok{t.Fatal("closed candle changed")}
	if _,ok:=marketVendorPricePreview(base,frame,&p,0,75_000,60_000,76_000,true);ok{t.Fatal("official cut bypassed")}
}


func TestMarketPreviewSameSecondRESTCut(t *testing.T){
	// Reduced recovery capture: exchange second 63.000, REST cut 63.249,
	// later received dedicated preview on the same reliable candle socket.
	for _,session:=range []string{"Intraday","Pre","Post","Overnight"}{
		base:=market.Bar{T:60_000,O:34.33,H:34.35,L:34.32,C:34.33,V:208,Session:session}
		frame:=&marketVendorForming{Bar:base,At:63_300,Order:market.CandleStreamOrder{Connection:5,Sequence:65}}
		p:=market.CandlePricePreview{T:60_000,At:63_000,ReceivedAt:63_353,Price:34.34,Session:session,HasTradeActivity:true,Order:market.CandleStreamOrder{Connection:5,Sequence:66}}
		got,ok:=marketVendorPricePreview(base,frame,&p,0,63_249,60_000,64_149,true)
		if !ok||got.C!=34.34||got.O!=base.O||got.V!=base.V||got.H!=base.H||got.L!=base.L{t.Fatalf("%s: display preview lost or modified OHLCV: %+v",session,got)}
		for _,tc:=range []struct{name string; mutate func(*market.CandlePricePreview)}{
			{"older second",func(x *market.CandlePricePreview){x.At=62_000}},
			{"receipt before cut",func(x *market.CandlePricePreview){x.ReceivedAt=63_248}},
			{"legacy",func(x *market.CandlePricePreview){x.Order=market.CandleStreamOrder{}}},
			{"different connection",func(x *market.CandlePricePreview){x.Order.Connection++}},
			{"old sequence",func(x *market.CandlePricePreview){x.Order.Sequence=65}},
			{"no trade activity",func(x *market.CandlePricePreview){x.HasTradeActivity=false}},
			{"different bucket",func(x *market.CandlePricePreview){x.T+=60_000}},
			{"different session",func(x *market.CandlePricePreview){x.Session="unknown"}},
		}{
			bad:=p;tc.mutate(&bad)
			if got,ok:=marketVendorPricePreview(base,frame,&bad,0,63_249,60_000,64_149,true);ok||got!=base{t.Fatalf("%s %s bypassed guard: %+v",session,tc.name,got)}
		}
		if _,ok:=marketVendorPricePreview(base,frame,&p,base.T,63_249,60_000,64_149,true);ok{t.Fatal("sealed row changed")}
		if _,ok:=marketVendorPricePreview(base,nil,&p,0,63_249,60_000,64_149,true);ok{t.Fatal("preview without reliable forming evidence")}
		if _,ok:=marketVendorPricePreview(base,frame,&p,0,63_249,60_000,120_000,true);ok{t.Fatal("elapsed row changed")}
	}
}
