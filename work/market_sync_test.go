package main

import (
	"context"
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
