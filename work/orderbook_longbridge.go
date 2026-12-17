package main

import (
	"context"
	"time"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"candle/lang"
	"candle/market"
)

type longbridgeOrderBookState struct {
	revision   int
	pushed     bool
	delayed    bool
	showTrades bool
	trades     []market.LongbridgeTrade
}

func (a *application) supportsOrderBook(sym string) bool {
	return market.SupportsDepth(sym) || !a.set.HubOff && market.SupportsLongbridgeDepth(sym)
}

func (a *application) orderBookUnavailableText() string {
	if a.set.HubOff && market.SupportsLongbridgeDepth(a.symbol) {
		return lang.T("请启用长桥 Hub 以查看股票盘口")
	}
	return lang.T("当前品种不支持盘口深度")
}

func (a *application) refreshLongbridgeOrderBook() {
	if a.set.OrderBook && market.SupportsLongbridgeDepth(a.symbol) {
		a.refreshOrderBook()
	}
}

func (a *application) startLongbridgeOrderBook(sym string) bool {
	if !market.SupportsLongbridgeDepth(sym) || a.set.HubOff {
		return false
	}
	gen := a.ob.Gen
	// The side panel keeps following the stock when its chart reloads.
	ctx, stop := context.WithCancel(context.Background())
	a.ob.stop = stop
	showTrades := a.ob.longbridge.showTrades
	a.ob.longbridge = longbridgeOrderBookState{showTrades: showTrades}
	feed := market.NewLongbridgeWithResolver(nil, a.hubResolver)
	a.spawn(func() {
		a.watchLongbridgeOrderBook(ctx, gen, sym, feed, showTrades)
	})
	return true
}

func (a *application) watchLongbridgeOrderBook(ctx context.Context, gen int, sym string, feed market.Longbridge, showTrades bool) {
	const retryMin = 2 * time.Second
	retry := retryMin
	post := func(apply func()) {
		if ctx.Err() != nil {
			return
		}
		a.post(func() {
			if ctx.Err() != nil || a.ob.Gen != gen || !a.set.OrderBook || a.ob.Symbol != sym {
				return
			}
			apply()
			a.publishUI()
		})
	}
	accept := func(pushed, delayed bool, apply func()) {
		if pushed {
			retry = retryMin
		}
		post(func() {
			apply()
			a.ob.Loading, a.ob.Err = false, ""
			a.ob.longbridge.revision++
			a.ob.longbridge.pushed = pushed
			a.ob.longbridge.delayed = delayed
		})
	}
	watch := func() error {
		if showTrades {
			return feed.WatchTrades(ctx, sym, func(update market.LongbridgeTradesUpdate) {
				accept(update.Pushed, update.Delayed, func() { a.ob.longbridge.trades = update.Trades })
			})
		}
		return feed.WatchDepth(ctx, sym, func(update market.LongbridgeDepthUpdate) {
			accept(update.Pushed, update.Delayed, func() { a.ob.Book = update.Book })
		})
	}
	for ctx.Err() == nil {
		err := watch()
		post(func() {
			a.ob.Loading = false
			a.ob.Err = shorten(errText(err), 120)
		})
		select {
		case <-ctx.Done():
			return
		case <-time.After(retry):
			retry = min(2*retry, 30*time.Second)
		}
	}
}

func (a *application) orderBookLongbridgeStatus(t *ui.Theme, k palette) {
	if a.ob.Loading || a.set.HubOff || !market.SupportsLongbridgeDepth(a.symbol) {
		return
	}
	status := lang.T("长桥盘口快照")
	switch {
	case a.ob.Err != "" && a.ob.longbridge.showTrades:
		status = lang.T("长桥逐笔成交重连中…")
	case a.ob.Err != "":
		status = lang.T("长桥盘口重连中…")
	case a.ob.longbridge.delayed && a.ob.longbridge.showTrades:
		status = lang.T("长桥逐笔成交 · 延迟行情")
	case a.ob.longbridge.delayed:
		status = lang.T("长桥盘口 · 延迟行情")
	case a.ob.longbridge.pushed && a.ob.longbridge.showTrades:
		status = lang.T("长桥逐笔成交推送")
	case a.ob.longbridge.pushed:
		status = lang.T("长桥盘口推送")
	case a.ob.longbridge.showTrades:
		status = lang.T("长桥逐笔成交快照")
	}
	ui.Row().Key("ob-longbridge-status").Style(
		mygostyle.Width(mygostyle.Fill), mygostyle.Height(22), mygostyle.NoShrink(true),
		mygostyle.Align(mygostyle.Center), mygostyle.Padding(0, 10),
		mygostyle.BorderColor(k.line), mygostyle.BorderWidth(0, 0, 1, 0),
	).Children(func() {
		ui.Text(status).Style(mygostyle.FontSize(11), mygostyle.TextColor(t.TextMuted), mygostyle.SingleLine(true))
	})
}
