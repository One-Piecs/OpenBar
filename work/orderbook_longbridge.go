package main

import (
	"context"
	"sync"
	"time"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"candle/lang"
	"candle/market"
)

type longbridgeBookStatus struct {
	revision        int
	pushed, delayed bool
}

type longbridgeOrderBookState struct {
	depth, trades longbridgeBookStatus
	tradesLoading bool
	tradesErr     string
	tradeRows     []market.LongbridgeTrade
}

func (a *application) supportsOrderBook(sym string) bool {
	return market.SupportsDepth(sym) || a.longbridgeOrderBook(sym)
}

func (a *application) longbridgeOrderBook(sym string) bool {
	return !a.set.HubOff && market.SupportsLongbridgeDepth(sym)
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
	if !a.longbridgeOrderBook(sym) {
		return false
	}
	gen := a.ob.Gen
	// The side panel keeps following the stock when its chart reloads.
	ctx, stop := context.WithCancel(context.Background())
	a.ob.stop = stop
	a.ob.longbridge = longbridgeOrderBookState{tradesLoading: true}
	feed := market.NewLongbridgeWithResolver(nil, a.hubResolver)
	a.spawn(func() {
		var trades sync.WaitGroup
		trades.Go(func() { a.watchLongbridgeOrderBook(ctx, gen, sym, feed, true) })
		a.watchLongbridgeOrderBook(ctx, gen, sym, feed, false)
		trades.Wait()
	})
	return true
}

func (a *application) watchLongbridgeOrderBook(ctx context.Context, gen int, sym string, feed market.Longbridge, trades bool) {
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
			status := &a.ob.longbridge.depth
			if trades {
				status = &a.ob.longbridge.trades
				a.ob.longbridge.tradesLoading, a.ob.longbridge.tradesErr = false, ""
			} else {
				a.ob.Loading, a.ob.Err = false, ""
			}
			status.revision++
			status.pushed, status.delayed = pushed, delayed
		})
	}
	watch := func() error {
		if trades {
			return feed.WatchTrades(ctx, sym, func(update market.LongbridgeTradesUpdate) {
				accept(update.Pushed, update.Delayed, func() { a.ob.longbridge.tradeRows = update.Trades })
			})
		}
		return feed.WatchDepth(ctx, sym, func(update market.LongbridgeDepthUpdate) {
			accept(update.Pushed, update.Delayed, func() { a.ob.Book = update.Book })
		})
	}
	for ctx.Err() == nil {
		err := watch()
		post(func() {
			message := shorten(errText(err), 120)
			if trades {
				a.ob.longbridge.tradesLoading, a.ob.longbridge.tradesErr = false, message
			} else {
				a.ob.Loading, a.ob.Err = false, message
			}
		})
		select {
		case <-ctx.Done():
			return
		case <-time.After(retry):
			retry = min(2*retry, 30*time.Second)
		}
	}
}

func (a *application) orderBookDepthStatus(t *ui.Theme, k palette) {
	if a.ob.Loading {
		return
	}
	status := lang.T("长桥盘口快照")
	switch {
	case a.ob.Err != "":
		status = lang.T("长桥盘口重连中…")
	case a.ob.longbridge.depth.delayed:
		status = lang.T("长桥盘口 · 延迟行情")
	case a.ob.longbridge.depth.pushed:
		status = lang.T("长桥盘口推送")
	}
	orderBookStreamStatus(t, k, "ob-depth-status", status)
}

func (a *application) orderBookTradesStatus(t *ui.Theme, k palette) {
	book := &a.ob.longbridge
	if book.tradesLoading {
		return
	}
	status := lang.T("长桥逐笔成交快照")
	switch {
	case book.tradesErr != "":
		status = lang.T("长桥逐笔成交重连中…")
	case book.trades.delayed:
		status = lang.T("长桥逐笔成交 · 延迟行情")
	case book.trades.pushed:
		status = lang.T("长桥逐笔成交推送")
	}
	orderBookStreamStatus(t, k, "ob-trades-status", status)
}

func orderBookStreamStatus(t *ui.Theme, k palette, key, status string) {
	ui.Row().Key(key).Style(
		mygostyle.Width(mygostyle.Fill), mygostyle.Height(22), mygostyle.NoShrink(true),
		mygostyle.Align(mygostyle.Center), mygostyle.Padding(0, 10),
		mygostyle.BorderColor(k.line), mygostyle.BorderWidth(0, 0, 1, 0),
	).Children(func() {
		ui.Text(status).Style(mygostyle.FontSize(11), mygostyle.TextColor(t.TextMuted), mygostyle.SingleLine(true))
	})
}
