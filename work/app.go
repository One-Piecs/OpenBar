package main

import (
	"cmp"
	"context"
	"errors"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui"

	"candle/lang"
	"candle/market"
)

// The stream's state, for the toolbar.
const (
	connecting = iota
	live
	reconnecting
	subscribed // acknowledged Hub chart; awaiting a canonical bar
)

// What the pointer drags.
const (
	dragNone = iota
	dragChart
	dragAxis     // the price axis
	dragCreate   // a drawing being drawn
	dragDrawing  // a drawing, or one of its points
	dragSep      // the line above an indicator's pane
	dragPaneAxis // an indicator's pane's price axis
	dragMeasure  // the measure being stretched
)

type detailTab uint8

const (
	detailTabQuote detailTab = iota // 行情
	detailTabNews                   // 资讯
	detailTabChan                   // 缠论
	detailTabWave                   // 波浪
)

type hubConfig struct {
	off         bool
	url, token  string
	embeddedOff bool
	region      string
}

// application is the window's state. Everything here belongs to the main
// thread: background work hands its results over with post.
type application struct {
	bin              market.Binance
	yahoo            market.Yahoo                  // CME futures and US stocks
	east             market.Eastmoney              // the search by Chinese names
	tq               *market.TqSdk                 // China's futures, with a 快期 account
	embeddedHub      *market.EmbeddedLongbridgeHub // in-process OAuth hub fallback
	hubResolver      *market.LongbridgeResolver    // local > manual > embedded priority router
	post             func(func())                  // runs fn on the main thread
	spawn            func(func())                  // starts background work; the tests drop it
	file             string
	set              settings
	planStore        chanPlanStore
	forecastStore    chanForecastSnapshotStore
	waveSnapshots waveSnapshotStore
	waveData      *waveDataManager
	// saveErr is why the settings last failed to save, "" once they do;
	// while it is not, the chart says so and saving is tried again.
	saveErr   string
	saveRetry bool

	// The layout's charts, cells holding them all, those it hides too (as
	// TradingView keeps them, for a layout with more), and the one the
	// toolbar acts on. cell is the one being built, drawn or handled.
	*cell
	cells       []*cell
	active      int
	maxed       int                      // the chart maximized, -1 for none
	feeds       map[string]*sharedFeed   // by feedKey
	compareFeed func(string) market.Feed // optional feed override for compare tests
	waveFeed    func(string) market.Feed // optional feed override for wave tests
	cross       crossPoint               // where the crosshair is, this frame
	splitHeld   string                   // the line between charts being dragged
	layoutMenu  bool                     // the layout menu is open
	tabMenu     bool                     // the menu a new tab starts from is open
	tabsSub     bool                     // the layout menu shows the ways a new tab starts
	pendTab     *tabSettings             // the tab the search makes once it picks a market
	watchMenu   bool                     // the menu of where the watchlist goes is open
	ivMenu      bool                     // the menu of every bar size is open
	typeMenu    bool                     // the menu of chart types is open
	zoneMenu    bool                     // the bottom bar's menu of time zones is open
	shotMenu    bool                     // the snapshot's menu is open
	toolsMenu   bool                     // the tools popover menu is open
	pal         palette                  // the colors the last frame drew with, for a snapshot
	ivq         ivQuick                  // the box a digit typed opens, to switch the bar size
	ivNew       ivNew                    // the bar size being made at the foot of the menu of them
	naming      naming                   // a list's or a section's name being typed
	reveal      string                   // the market the watchlist scrolls to, stepped to by the keys
	// The symbol search over the charts: open, shown last frame, and whether
	// it is adding a comparison overlay instead of switching the main symbol.
	symSearch, symShown, symSearchCompare bool
	winW                                  float32 // the window's width in the content's DIPs, as the last frame had it
	bar                                   barFit  // how much the top bar folds to fit
	watchBand                             ui.Rect // the watchlist's band under the charts, as the last frame had it
	area                                  ui.Rect // the charts' area in the window, as the last frame had it
	clock                                 int64   // Binance's clock minus this machine's, ms

	// The watchlist and the search.
	infos         map[string]market.Symbol
	quotes        map[string]market.Ticker
	all           []market.Ticker
	allState      int             // 0 not asked, 1 loading, 2 loaded, 3 failed
	perps         []market.Ticker // every perpetual, for the search
	perpState     int             // as allState
	others        []market.Ticker // the other exchanges' markets, for the search
	funding       market.Funding  // the perpetual on the chart's, once in
	fundingOf     string          // whose funding is in funding
	searchKind    string          // the watchlist search's section shown whole, empty for every one
	query         string          // what is typed in the search box
	qb            searchBox       // the box's caret, selection and composition
	stopWatch     context.CancelFunc
	marketSync    marketSyncState
	watchedQuoted []string
	icons         icons                          // the coins' icons
	usFound       map[string][]market.Instrument // Yahoo's answers for US stocks, by query, until usList is in
	usNames       map[string]string              // the stocks' names, from those answers
	usAsking      string                         // the query being asked
	zhFound       map[string][]market.Instrument // what Eastmoney's search found for queries in Chinese, by query
	zhNames       map[string]string              // the US stocks' Chinese names, from those answers
	zhAsking      string                         // the query being asked
	usList        []market.Instrument            // the US stocks and ETFs, from Nasdaq's list
	usByID        map[string]int                 // where in usList each ID is
	usLoading     bool
	usFailed      time.Time // when the list last did not come
	usFetch       func(context.Context) ([]byte, error)
	// The search's instrument lists, cached on disk so it works before they
	// come. The fetchers are fields so it can be tested without a network.
	allFetch, perpFetch, othersFetch func(context.Context) ([]market.Ticker, error)
	searchGen                        int // grows as what the search looks through changes
	watchList                        ui.ListState
	found                            foundCache
	priced                           map[string]time.Time // when the results' prices were asked for
	dayOpens                         map[string]dayOpen   // Binance's markets' prices as the day began, by symbol
	ext                              map[string]extState  // US stocks' pre-market and after-hours prices, by symbol
	detailTab                        detailTab            // active tab in market detail (quote, news, chan, wave)
	news                             map[string]newsState // Longbridge Hub news articles, keyed by symbol|lang
	newsNow                          func() time.Time     // clock for relative news timestamps (time.Now in production)
	paper                            paperForm            // the live paper trading bar's order being made
	trading                          tradingState
	realTrade                        realTradingState

	searchIdx         int
	searchReveal      bool
	searchShown       searchFilter
	visibleSearchHits []market.Ticker

	// tradesOf is where a footprint's trades come from: false for a market
	// without them. A field, for the tests.
	tradesOf func(sym string) (tradeFeed, bool)
	// derivsOf is where a perpetual's open interest comes from: false for a
	// market without it. A field, for the tests.
	derivsOf func(sym string) (derivSource, bool)
	// liqsOf is where a perpetual's liquidations come from, as derivsOf; liqs
	// are those followed, by market.
	liqsOf func(sym string) (liqSource, bool)
	liqs   map[string]*liqFeed
	liqNow func() time.Time // clock for liquidation receipt and pace; time.Now in production
	// booksOf is where a market's whole order book streams from: false for
	// one without, whose panel polls. A field, for the tests.
	booksOf func(sym string) (bookStreamer, bool)
	// books are the order books streaming, by market: the panel's, and
	// those of the charts showing an order book kind.
	books map[string]*bookFeed

	// The drawings: the tool in hand, what is copied and on which market.
	tool    string
	nextID  int64
	clip    *drawing // what Ctrl+C copied, and on which market
	clipSym string
	// The column's text tools under 文字: their menu.
	textMenu           bool
	brushMenu, fibMenu bool // and those under 画笔 and 斐波那契回撤
	// The object tree: open.
	treeOpen bool

	// The indicators: the list to add them from and the dialog setting one,
	// with it as it was, for 取消. later is what the frame being built
	// changes once it is built.
	indList    bool
	indQuery   string
	indSeen    string
	indIdx     int
	indReveal  bool
	indFocus   bool
	indDialog  bool
	indEditing bool
	indEdit    int64
	indBefore  indicator
	stratOpen  bool
	stratMenu  bool
	stratID    int64
	stratRange strategyRangeState // backtest date range and its cached result
	scr        screenerState
	ob         orderBookState
	gex        gexState
	later      []func()

	// A template or a workspace being named, to keep.
	tplNaming, tplFocus bool
	tplName             string
	wsNaming, wsFocus   bool
	wsName              string

	// A drawing's settings: the dialog, the drawing and its market's
	// drawings as they were, for 取消 and 撤销, the tab, and its points'
	// times as typed.
	drawDialog  bool
	drawEditing bool
	drawEdit    int64
	drawBefore  []drawing
	drawOpened  []drawing // and as the dialog opened, its defaults made plain
	drawTab     int
	ptTimes     map[string]*string

	// The user's scripts: the folder they are in (beside the settings
	// unless set), the words on the chart about them, those OpenBar saved
	// itself, and the editor.
	indDir  string
	notices []notice
	ownSave map[string]bool
	ed      *scriptEditor

	// The settings dialog: open, and the style and the language as they
	// were, for 取消, the 快期 account, Longbridge Hub, and local API too.
	dialog, editing   bool
	before            style
	beforeTq          [2]string
	beforeAPI         bool
	beforeAPIPort     int
	apiPortInput      string
	beforeHub         hubConfig
	hubTesting        bool
	hubSource         market.LongbridgeSource
	hubMeta           *market.LongbridgeMeta
	hubTestErr        string
	hubTestGen        int
	hubTestedFor      hubConfig
	hubAutoQueried    bool
	hubAuthChanged    bool
	hubOAuthLoggingIn bool
	hubOAuthURL       string
	hubOAuthErr       string
	hubOAuthCancel    context.CancelFunc
	// The settings dialog's 下单确认 switches are inverted from the stored
	// skip flags; they are written back only when 确认 keeps the settings.
	confirmAll, confirmBuy, confirmSell, confirmClose, confirmStop, confirmCancel bool
	signalHookBefore                                                              bool
	signalWebhookBefore                                                           string
	langBefore                                                                    string
	lang                                                                          language
	page                                                                          int
	picks                                                                         map[string]*choice[string]
	colors                                                                        map[string]*choice[ui.Color]

	upd updates

	// The chart area's tabs: the one shown is a.cells, with set.Layout,
	// set.Active and set.Sync; the others keep their own charts and feeds
	// (see tabs.go). symTab is the tab the symbol search was opened for, -1
	// for the chart itself; opening is while the tabs' charts first ask for
	// their bars.
	tabs    []*tab
	symTab  int
	opening bool

	intra    *intraday // the days' minutes, double-clicked open; nil closed
	onCharts bool      // the pointer is over the charts, no dialog on top of them
	// menuPrice is the price pressed on the candles, NaN off them: the chart
	// menu's alert price, kept from the press because the pointer has left
	// the candles by the time an item is chosen.
	menuPrice float64

	// The price alerts: the dialog and its form, the ⊕ by the price axis,
	// each market's last price heard, for telling a crossing, and the
	// last alert's ID.
	alertsOpen bool
	af         alertForm

	// 转到日期: open, the date typed, what is wrong with it, and whether
	// its field takes the focus.
	gotoOpen       bool
	gotoText       string
	gotoErr        string
	gotoFocus      bool
	plus           plusState
	alertPrev      map[string]float64
	indAlertPrev   map[int64]float64
	indAlertSeen   map[int64]bool
	indAlertSeries map[int64]*series
	alertID        int64
	webhookHTTP    *http.Client // posts the alerts' webhooks

	// Per-symbol chart notes / trade journal: see notes.go.
	notesOpen  bool
	notesInput string
	notesFocus bool
	noteID     int64

	// Loopback-only local AI / agent HTTP JSON bridge: see agent_api.go.
	api     *localAPIServer
	apiErr  string
	apiAddr string

	// Strategy → live auto trading: see strategy_live.go. The arm flag is
	// per session only; seen holds the signal ids already mirrored.
	autoTrade     autoTradeRuntime
	tradeNotifyOn bool

	// What leaves the window, main.go's: a desktop notification, text and
	// a PNG put on the clipboard, and files saved where the user picks, name
	// suggested ("" when canceled). The tests keep them in.
	notifyDesktop func(title, body string)
	copyText      func(text string)
	copyImage     func(png []byte) error
	saveImage     func(name string, png []byte) (string, error)
	openExternal  func(url string) error
	saveCSV       func(name string, data []byte) (string, error)
	saveXLSX      func(name string, data []byte) (string, error)
	syncer        syncer
}

func newApplication(set settings, file string, bin market.Binance, post func(func())) *application {
	set.Tabs = tabsOf(set) // settings from before the tabs have the one chart area
	tq := &market.TqSdk{HTTP: bin.HTTP}
	tq.SetLogin(set.TqUser, set.TqPass)
	oauthPath := ""
	if file != "" {
		oauthPath = filepath.Join(filepath.Dir(file), "longbridge-oauth.json")
	}
	embeddedHub := market.NewEmbeddedLongbridgeHub(oauthPath, set.HubRegion, "zh-CN")
	a := &application{
		bin: bin, yahoo: market.NewYahoo(bin.HTTP), east: market.Eastmoney{HTTP: bin.HTTP},
		tq: tq, embeddedHub: embeddedHub, post: post, file: file, set: set,
		waveData: newWaveDataManager(),
		usFound: map[string][]market.Instrument{}, usNames: map[string]string{}, priced: map[string]time.Time{}, dayOpens: map[string]dayOpen{}, ext: map[string]extState{}, news: map[string]newsState{}, newsNow: time.Now,
		zhFound: map[string][]market.Instrument{}, zhNames: map[string]string{},
		usFetch:        func(ctx context.Context) ([]byte, error) { return market.USList(ctx, bin.HTTP) },
		spawn:          func(f func()) { go f() },
		infos:          map[string]market.Symbol{},
		quotes:         map[string]market.Ticker{},
		picks:          map[string]*choice[string]{},
		colors:         map[string]*choice[ui.Color]{},
		ptTimes:        map[string]*string{},
		feeds:          map[string]*sharedFeed{},
		nextID:         maxDrawingID(set.Drawings),
		alertID:        maxAlertID(set.Alerts),
		noteID:         maxNoteID(set.Notes),
		alertPrev:      map[string]float64{},
		liqs:           map[string]*liqFeed{},
		liqNow:         time.Now,
		indAlertPrev:   map[int64]float64{},
		indAlertSeen:   map[int64]bool{},
		indAlertSeries: map[int64]*series{},
		webhookHTTP:    &http.Client{Timeout: 10 * time.Second},
		notifyDesktop:  func(string, string) {},
		copyText:       func(string) {},
		copyImage:      func([]byte) error { return errors.New("no clipboard") },
		saveImage:      func(string, []byte) (string, error) { return "", nil },
		openExternal:   func(string) error { return nil },
		saveCSV:        func(string, []byte) (string, error) { return "", nil },
		saveXLSX:       func(string, []byte) (string, error) { return "", nil },
		icons:          newIcons("", bin.Icons, bin.Icon),
		lang:           ownLanguage(),
		menuPrice:      math.NaN(),
	}
	a.hubResolver = market.NewLongbridgeResolver(a.hubResolverConfig(), a.embeddedHub)
	// Read the clients at call time: tests and proxies can replace them after
	// the application is built.
	a.allFetch = func(ctx context.Context) ([]market.Ticker, error) { return a.bin.Tickers(ctx) }
	a.perpFetch = func(ctx context.Context) ([]market.Ticker, error) {
		return market.Exchanges[0].Perp(a.bin.HTTP).Tickers(ctx)
	}
	a.othersFetch = func(ctx context.Context) ([]market.Ticker, error) { return fetchOtherTickers(ctx, a.bin.HTTP) }
	a.tradesOf = func(sym string) (tradeFeed, bool) {
		tf, ok := a.feedOf(sym).(tradeFeed)
		return tf, ok
	}
	a.derivsOf = func(sym string) (derivSource, bool) {
		if !binancePerp(sym) {
			return nil, false
		}
		return market.Perp{HTTP: a.bin.HTTP}, true
	}
	a.liqsOf = func(sym string) (liqSource, bool) {
		if !binancePerp(sym) {
			return nil, false
		}
		return market.Perp{HTTP: a.bin.HTTP}, true
	}
	a.booksOf = func(sym string) (bookStreamer, bool) {
		bs, ok := a.feedOf(sym).(bookStreamer)
		return bs, ok
	}
	a.books = map[string]*bookFeed{}
	for _, ts := range set.Tabs {
		t := &tab{tabSettings: ts}
		if len(ts.Charts) == 0 { // a tab the file left empty
			t.Charts = []chartSettings{{Symbol: "BTCUSDT", Interval: "1h"}}
		}
		for _, cs := range t.Charts {
			t.cells = append(t.cells, newCell(cloneChart(cs), set.Chart))
		}
		a.tabs = append(a.tabs, t)
	}
	a.cells = a.tabs[set.Tab].cells
	a.symTab = -1
	a.active, a.maxed = min(max(set.Active, 0), len(a.cells)-1), -1
	a.cell = a.activeCell()
	return a
}

func (a *application) hubOAuthPath() string {
	if a.file == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(a.file), "longbridge-oauth.json")
}

func (a *application) hubResolverConfig() market.LongbridgeResolverConfig {
	return market.LongbridgeResolverConfig{
		ManualURL:       a.set.HubURL,
		ManualToken:     a.set.HubToken,
		EmbeddedEnabled: !a.set.HubOff && !a.set.HubEmbeddedOff,
	}
}

func (a *application) syncHubConfig() {
	if a.embeddedHub != nil {
		a.embeddedHub.Configure(a.hubOAuthPath(), a.set.HubRegion, "zh-CN")
	}
	if a.hubResolver != nil {
		a.hubResolver.Configure(a.hubResolverConfig())
	}
}

func (a *application) close() {
	a.cancelHubOAuth()
	if a.waveData != nil {
		a.waveData.close()
	}
	waitSnapshotWrites(a.waveSnapshotsPath())
	if a.embeddedHub != nil {
		_ = a.embeddedHub.Close()
	}
}

func maxDrawingID(all map[string][]drawing) (id int64) {
	for _, ds := range all {
		for _, d := range ds {
			id = max(id, d.ID)
		}
	}
	return id
}

func (a *application) start() {
	// A day-old price step is still right. Load them before the charts and
	// the quotes start so neither asks the exchange for symbols we know.
	if refresh := a.loadSymbolInfoCache(); len(refresh) > 0 {
		a.spawn(func() {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			a.lookup(ctx, refresh)
		})
	}
	a.opening = true // the charts ask for their bars: nothing new to keep yet
	for _, t := range a.tabs {
		a.openTab(t)
	}
	a.opening = false
	a.watchQuotes()
	a.loadAll()
	a.loadPerps()
	a.loadExchanges()
	a.loadUS()
	a.loadIcons(false)
	a.spawn(a.syncClock)
	a.watchUpdates()
	a.watchScripts()
	a.watchSync()
	a.resumeRealTradingProtection()
	if a.set.LocalAPI {
		a.syncLocalAPI()
	}
}

// openTab asks for the bars of a tab's charts, the tabs not shown too: they
// follow their markets while another shows.
func (a *application) openTab(t *tab) {
	for _, c := range t.cells[:min(len(t.cells), layoutCells(t.Layout))] {
		if c.symbol == "" { // a blank tab, its market not chosen yet
			continue
		}
		a.on(c, func() { a.open(c.symbol, c.interval) })
	}
}

// shutdown cancels background scans, compare streams, order book polling, and the local API server when the window closes.
func (a *application) shutdown() {
	a.marketSync.advanceWatch()
	for _, cl := range a.allCells() {
		a.on(cl, func() {
			a.stopCompares()
			a.cancelCellWaveRequests()
		})
	}
	if a.waveData != nil {
		a.waveData.close()
	}
	a.closeScreener()
	a.stopOrderBook()
	a.stopGEX()
	a.stopLocalAPI()
	a.stopTrading()
	a.shutdownRealTrading()
}

func (a *application) cancelCellWaveRequests() {
	for _, s := range a.series {
		if s == nil {
			continue
		}
		s.pineWaveBusy = false
		if s.wave != nil {
			s.wave.pendingRequest = nil
			if s.wave.cancel != nil {
				s.wave.cancel()
				s.wave.cancel = nil
			}
		}
	}
}

// save writes the settings, the charts' as they are. While the settings
// dialog is open the chart is saved as it was: what the dialog shows is
// 确认's to keep.
func (a *application) save() {
	if err := saveSettings(a.file, a.current()); err != nil {
		a.saveErr = err.Error()
		if !a.saveRetry {
			a.saveRetry = true
			a.spawn(func() {
				time.Sleep(5 * time.Second)
				a.post(func() {
					a.saveRetry = false
					if a.saveErr != "" {
						a.save()
					}
				})
			})
		}
		return
	}
	a.saveErr = ""
	a.pushSoon()
}

// current are the settings to keep, the charts' as they are.
func (a *application) current() settings {
	if a.opening {
		return a.set
	}
	a.set.Charts = make([]chartSettings, len(a.cells))
	for i, c := range a.cells {
		a.set.Charts[i] = c.saved()
	}
	a.set.Active = a.active
	a.captureTab()
	s := a.set
	if a.editing {
		s.Chart = a.before
	}
	return s
}

// open shows sym in bars of iv, keeping the zoom; the bars come from the
// feed another cell has for them, if one does.
func (a *application) open(sym, iv string) {
	if len(a.cells) > 0 && a.cell == a.activeCell() && (sym != a.symbol || iv != a.interval) {
		a.resetTradingChartContext()
	}
	a.park()
	a.gen++
	a.cell.marketSource=nil
	a.ctx, a.stop = context.WithCancel(context.Background())
	if sym != a.symbol { // undo stays with the market it was done on
		a.undo, a.redo, a.lastEdit = nil, nil, ""
	}
	a.symbol, a.interval = sym, iv
	a.bars, a.loading, a.older, a.atStart, a.err, a.stream, a.drag = nil, true, false, false, "", connecting, dragNone
	a.replay, a.ruler, a.glide = replayState{}, ruler{}, glide{} // a replay is of the bars it cut
	a.scale = prices{}
	clear(a.paneViews)
	a.sel, a.creating = 0, nil
	a.olderFailed = time.Time{}
	a.pendingFit, a.gotoAt = "", 0
	a.view.offset = a.home()
	beforeCompares := len(a.compares)
	a.compares = slices.DeleteFunc(a.compares, func(cs *compareSeries) bool { return cs.Symbol == sym })
	if beforeCompares > 0 && len(a.compares) == 0 {
		a.restoreCompareScale()
	}
	a.save()
	a.loadCompares()
	if a.cell == a.activeCell() {
		a.syncOrderBook()
		a.syncGEX()
	}
	a.syncWatchQuotes()
	key := a.feedKey(sym, iv)
	if a.joinFeed(key) {
		return
	}
	ctx, stop := context.WithCancel(context.Background())
	f := &sharedFeed{key: key, stop: stop, cells: []*cell{a.cell}, recoverMarket: make(chan struct{}, 1), previewRecovery: make(chan struct{},1)}
	a.feeds[key], a.share = f, f
	feed := a.barFeed(sym)
	_, known := a.infos[sym]
	a.spawn(func() { a.feed(ctx, f, feed, sym, iv, !known) })
	if fu, ok := feed.(market.Funder); ok && market.IsPerp(sym) {
		a.spawn(func() { a.followFunding(ctx, f, fu, sym) })
	}
}

// park stops the cell's requests: what is on its way, and its feed unless
// another cell takes it. The cell keeps its market, for showing it again.
func (a *application) park() {
	if a.stop != nil {
		a.stop()
		a.stop = nil
	}
	a.cancelCellWaveRequests()
	a.stopCompares()
	a.leaveFeed()
}

// followFunding asks for the perpetual's mark price and funding every half
// minute while it is on a chart.
func (a *application) followFunding(ctx context.Context, f *sharedFeed, perp market.Funder, sym string) {
	var hours float64 // how many hours apart it settles, where the exchange tells it
	if fh, ok := perp.(interface {
		FundingHours(context.Context, string) (float64, error)
	}); ok {
		hours, _ = fh.FundingHours(ctx, sym)
	}
	for {
		got, err := perp.Funding(ctx, sym)
		got.Hours = hours
		if err == nil {
			a.post(func() {
				a.each(f, func() { a.funding, a.fundingOf = got, sym })
			})
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(30 * time.Second):
		}
	}
}

// feed loads the newest page, then follows the live bar, reconnecting with a
// growing pause and filling in what it missed meanwhile, for the cells f
// feeds. A first page that does not come ends it, and the next cell to
// show the market starts another.
func (a *application) feed(ctx context.Context, f *sharedFeed, feed market.Feed, sym, iv string, needInfo bool) {
	if needInfo {
		go a.lookup(ctx, []string{sym})
	}
	var bars []market.Bar
	var err error
	var initialSource *marketSourceEpoch
	if lb,ok:=feed.(market.Longbridge);ok{
		lb.VendorOHLCV=lb.UseVendorOHLCV(sym,iv)
		feed=lb // chart-local copy; Watch/other Feed consumers are unchanged.
		var source market.ChartSource
		var verified bool
		bars,source,verified,err=lb.ChartSeedWithStatus(ctx,sym,iv,func(reason string){f.marketDiagnostic.Store(&reason)})
		if err==nil{
			initialSource=f.beginMarketSource(source,lb.VendorOHLCV,!verified)
			if source==market.ChartHub&&verified{f.marketDiagnostic.Store(nil)}
		}
	}else{bars,err=feed.Klines(ctx,sym,iv,0,1000)}
	if ctx.Err() != nil {
		return
	}
	a.post(func() {
		if ctx.Err()!=nil || a.feeds[f.key]!=f || f.marketSource.Load()!=initialSource{return}
		if err != nil && a.feeds[f.key] == f {
			delete(a.feeds, f.key)
		}
		a.each(f, func() {
			a.loading = false
			if err != nil {
				a.err = shorten(errText(err), 160)
				return
			}
			a.cell.marketSource=initialSource
			a.bars, a.atStart = slices.Clone(bars), len(bars) < 1000 && (initialSource==nil||!initialSource.vendorOHLCV)
			if (iv == "1h" || iv == "1d") && a.waveData != nil {
				a.invalidateWaveInputs(sym, iv)
			}
		})
		if err == nil {
			if initialSource!=nil&&initialSource.vendorOHLCV&&!initialSource.vendorSeedPending.Load() {
				initialSource.lastVendorAt=time.Now().UnixMilli()
				initialSource.vendorTailChangedAt=initialSource.lastVendorAt
				if len(bars)>0{initialSource.vendorTail=bars[len(bars)-1]}
				if p,ok:=market.ParseInterval(iv);ok&&p.Intraday(){initialSource.vendorAlertClosedThrough=marketVendorElapsedThrough(bars,initialSource.lastVendorAt,p.Ms())}
			}
			a.seedIndicatorAlerts(sym, iv, bars)
		}
	})
	if err != nil {
		return
	}
	var recovery marketBarWatermark
	if lb, ok := feed.(market.Longbridge); ok {
		go a.reconcileMarketBars(ctx, f, lb, sym, iv, &recovery)
		// Verify the recent closed tail soon after initial cache-first seed.
		if initialSource!=nil&&initialSource.source==market.ChartHub{
			select{case f.previewRecovery<-struct{}{}:default:}
		}
	}
	pause := time.Second
	for {
		var heard atomic.Bool
		onBar := func(bar market.Bar, closed bool, _ int64) {
			heard.Store(true)
			sourceEpoch:=f.marketSource.Load()
			recovery.mark(bar.T)
			a.post(func() {
				if ctx.Err() != nil || a.feeds[f.key] != f || f.marketSource.Load()!=sourceEpoch {
					return
				}
				if sourceEpoch!=nil&&sourceEpoch.source==market.ChartHub{
					// A closed vendor snapshot is stronger than the Hub's
					// locally assembled trade stream, even when its frame
					// arrives later. Re-query conflicts; never replay them.
					if sealed,conflict:=sourceEpoch.vendorClosed.check(bar);sealed{
						if conflict{
							if f.integrity.note(market.CandleIntegrityNotice{Times:[]int64{bar.T}})&&a.share==f{a.resetTradingChartContext()}
							f.requestPreviewRecovery(iv,time.Now().UnixMilli())
						}
						return
					}
				}
				if closed && sourceEpoch!=nil && sourceEpoch.source==market.ChartHub{f.closedThrough=max(f.closedThrough,bar.T)}
				var liveBars []market.Bar
				now:=time.Now().UnixMilli()
				wasCandleMissing:=sourceEpoch!=nil&&sourceEpoch.candles.overdue(now)
				a.each(f, func() {
					if a.cell.marketSource!=sourceEpoch{return}
					a.stream = live
					a.addBars([]market.Bar{bar})
					liveBars = a.live()
					if sourceEpoch!=nil&&sourceEpoch.source==market.ChartHub{
						if len(liveBars)>0&&bar.T==liveBars[len(liveBars)-1].T{
							sourceEpoch.lastBarAt=now
						}
						sourceEpoch.candles.cover(liveBars)
					}
					// The watchlist's quote keeps up with the chart's newest bar.
					if q, ok := a.quotes[sym]; ok && q.ExchangeTime == 0 && len(liveBars) > 0 && bar.T == liveBars[len(liveBars)-1].T && a.fresherThanQuote(bar) {
						q.Last = bar.C
						a.quotes[sym] = q
					}
				})
				if len(liveBars)>0 && !f.integrity.uncertain() && f.recoveryAnchor.Load()==0 && (sourceEpoch==nil||!sourceEpoch.candles.overdue(time.Now().UnixMilli())) {
					if wasCandleMissing{
						// The row that resolves missing history is a recovery
						// boundary, not a newly discovered trading signal.
						a.seedIndicatorAlerts(sym,iv,liveBars)
						return
					}
					if a.quotes[sym].ExchangeTime == 0 {a.onPrice(sym,bar.C)}
					a.checkIndicatorAlerts(sym,iv,liveBars,closed)
				}
			})
		}
		if lb, ok := feed.(market.Longbridge); ok {
			sourceEpoch:=f.marketSource.Load()
			if sourceEpoch==nil{return}
			lb.StreamChart(ctx,sym,iv,sourceEpoch.source,market.ChartStreamHooks{
				Forming:func(b market.Bar,at int64){
					if epoch:=f.marketSource.Load();epoch!=nil&&epoch.vendorOHLCV&&ctx.Err()==nil{
						a.publishVendorForming(ctx,f,epoch,b,at)
						if b.T>0&&b.V>0{
							epoch.candles.observe(market.CandlePricePreview{T:b.T,Session:b.Session,HasTradeActivity:true},at)
						}
					}
				},
				Activity:func(){
					if epoch:=f.marketSource.Load();epoch!=nil&&epoch.vendorOHLCV&&ctx.Err()==nil{
						heard.Store(true)
						now:=time.Now().UnixMilli()
						epoch.vendorActivity.Store(now)
						f.requestPreviewRecovery(iv,now)
					}
				},
				Bar:func(source market.ChartSource,b market.Bar,closed bool,at int64){
					if epoch:=f.marketSource.Load();epoch!=nil && epoch.source==source{onBar(b,closed,at)}
				},
				Connection:func(source market.ChartSource,ready bool){
					epoch:=f.marketSource.Load()
					if epoch==nil||epoch.source!=source||ctx.Err()!=nil{return}
					a.post(func(){
						if ctx.Err()!=nil||a.feeds[f.key]!=f||f.marketSource.Load()!=epoch{return}
						a.each(f,func(){
							if a.cell.marketSource!=epoch{return}
							if !ready{a.stream=reconnecting}else if a.stream!=live{a.stream=subscribed}
						})
					})
				},
				Preview:func(p market.CandlePricePreview){a.publishCandlePreview(ctx,f,iv,p)},
				Repair:func(){if ctx.Err()==nil{select{case f.recoverMarket<-struct{}{}:default:}}},
				Correction:func(rows []market.Bar){a.applyHubHistoryCorrections(ctx,f,sym,iv,rows,&recovery)},
				Integrity:func(n market.CandleIntegrityNotice){
					if ctx.Err()!=nil{return}
					if !f.integrity.note(n){return}
					a.post(func(){
						if ctx.Err()!=nil || a.feeds[f.key]!=f{return}
						if a.share==f && f.integrity.uncertain(){a.resetTradingChartContext()}
					})
				},
				Diagnostic:func(reason string){f.marketDiagnostic.Store(&reason)},
				SwitchSeed:func(source market.ChartSource,rows []market.Bar,verified bool){
					if source==market.ChartHub&&verified{f.marketDiagnostic.Store(nil)}
					a.replaceMarketSource(ctx,f,sym,iv,source,rows,lb.VendorOHLCV,!verified)
				},
			})
		} else {
			feed.Stream(ctx, sym, iv, onBar)
		}
		if ctx.Err() != nil {
			return
		}
		if heard.Load() {
			pause = time.Second
		}
		a.post(func() {
			a.each(f, func() { a.stream = reconnecting })
		})
		select {
		case <-ctx.Done():
			return
		case <-time.After(pause):
		}
		pause = min(pause*2, 30*time.Second)
		sourceEpoch:=f.marketSource.Load()
		var got []market.Bar
		var err error
		if lb,ok:=feed.(market.Longbridge);ok && sourceEpoch!=nil {
			if sourceEpoch.source==market.ChartHub {
				// The existing recovery loop checks both the vendor
				// attestation and concurrent push watermark. Never merge
				// a cached Hub ring as reconnect history.
				select{case f.recoverMarket<-struct{}{}:default:}
				continue
			}
			got,err=lb.ChartKlinesAt(ctx,sym,iv,0,1000,sourceEpoch.source)
		}else{got,err=feed.Klines(ctx,sym,iv,0,1000)}
		if err == nil && len(got) > 0 {
			a.post(func() {
				if ctx.Err() != nil || a.feeds[f.key] != f || f.marketSource.Load()!=sourceEpoch {
					return
				}
				a.each(f, func() {
					if a.cell.marketSource!=sourceEpoch{return}
					// Away longer than a page: start over rather than leave a
					// hole, the replay of the bars before it too.
					live := a.live()
					_, isHub := feed.(market.Longbridge)
					disjoint := len(live)==0 || got[0].T>live[len(live)-1].T
					if isHub && len(live)>0 {
						disjoint = !marketRecoveryOverlaps(live,got)
					}
					if disjoint {
						if isHub && len(live)>0 {
							f.requireMarketAnchor(live[len(live)-1].T)
							if a.cell==a.activeCell(){a.resetTradingChartContext()}
							return
						}
						a.resetWaveReplayState()
						a.replay, a.glide = replayState{}, glide{}
						a.bars, a.atStart, a.view.offset = slices.Clone(got), len(got) < 1000, a.home()
						if (iv == "1h" || iv == "1d") && a.waveData != nil {
							a.invalidateWaveInputs(sym, iv)
						}
						return
					}
					a.addBars(got)
				})
			})
		}
	}
}

// addBars merges bars from the stream or a refetch. Looking at the past, the
// view stays put; looking at the newest bar, it follows new ones. In a
// replay they go behind the cut, shown once it ends.
func (a *application) addBars(got []market.Bar) {
	trackWave := (a.interval == "1h" || a.interval == "1d") && a.waveData != nil
	if a.replay.active {
		var beforeLen int
		var beforeHash uint64
		if trackWave {
			before := a.splitWaveLiveClosedBars(a.replay.full)
			beforeLen, beforeHash = len(before), chanBarsHash(before)
		}
		a.replay.full, _ = merge(a.replay.full, got)
		if trackWave {
			after := a.splitWaveLiveClosedBars(a.replay.full)
			if len(after) != beforeLen || chanBarsHash(after) != beforeHash {
				a.waveData.invalidateInterval(a.symbol, a.interval)
			}
		}
		return
	}
	var beforeLen int
	var beforeHash uint64
	if trackWave {
		// Snapshot closed bars before merge because merge mutates slice entries in place.
		before := a.splitWaveClosedBars()
		beforeLen, beforeHash = len(before), chanBarsHash(before)
	}
	renkoScrolled := a.view.offset < 0 && a.set.Chart.Type == "renko"
	beforeN := 0
	if renkoScrolled {
		beforeBars, _ := a.displayBars()
		beforeN = len(beforeBars)
	}
	var added int
	a.bars, added = merge(a.bars, got)
	if trackWave {
		after := a.splitWaveClosedBars()
		if len(after) != beforeLen || chanBarsHash(after) != beforeHash {
			a.invalidateWaveInputs(a.symbol, a.interval)
		}
	}
	if a.view.offset < 0 {
		if renkoScrolled {
			if beforeN > 0 {
				afterBars, _ := a.displayBars()
				added = len(afterBars) - beforeN
			} else {
				added = 0
			}
		}
		a.view.offset -= float32(added)
	}
}

func (a *application) invalidateWaveInputs(symbol, interval string) {
	if a.waveData == nil {
		return
	}
	a.waveData.invalidateInterval(symbol, interval)
	for _, cl := range a.cells {
		if cl == nil {
			continue
		}
		for _, s := range cl.series {
			if s == nil || s.wave == nil {
				continue
			}
			matches := cl.symbol == symbol ||
				s.wave.localResult.Symbol == symbol ||
				s.wave.result.Symbol == symbol ||
				(s.wave.pendingRequest != nil && s.wave.pendingRequest.Symbol == symbol)
			if !matches {
				continue
			}
			s.wave.requestSeq++
			s.wave.latestRequestID = s.wave.requestSeq
			s.wave.resultRequestID = 0
			s.wave.syncKey = ""
			if s.wave.cancel != nil {
				s.wave.cancel()
				s.wave.cancel = nil
			}
		}
	}
}

// manualScale fixes the price axis at the prices on screen, for scaling or
// moving them by hand; false before a frame has shown any.
func (a *application) manualScale() bool { return holdPrices(&a.scale, a.shown) }

// holdPrices fixes sc, unless set by hand already, at shown, the prices on
// screen; false before a frame has shown any.
func holdPrices(sc *prices, shown prices) bool {
	if !sc.manual {
		if shown.hi <= shown.lo {
			return false
		}
		*sc = prices{manual: true, lo: shown.lo, hi: shown.hi}
	}
	return true
}

// loadOlder fetches the page before the first bar once the view nears it;
// not in a replay, whose cut counts from the first bar.
func (a *application) loadOlder() {
	if !a.replay.active {
		a.loadOlderCompares()
	}
	bars, _ := a.displayBars()
	n := len(bars)
	if n == 0 || a.replay.active || a.loading || a.older || a.atStart || a.plotW <= 0 || time.Since(a.olderFailed) < 5*time.Second {
		return
	}
	v := a.view
	a.clampView(&v, a.plotW, n)
	if from, _ := v.span(a.plotW, n); from > 200 {
		return
	}
	a.older = true
	c, ctx, gen, sym, iv, end, feed := a.cell, a.ctx, a.gen, a.symbol, a.interval, a.bars[0].T-1, a.barFeed(a.symbol)
	f:=a.share
	var sourceEpoch *marketSourceEpoch
	if f!=nil{sourceEpoch=f.marketSource.Load()}
	a.spawn(func() {
		var got []market.Bar
		var err error
		if lb,ok:=feed.(market.Longbridge);ok && sourceEpoch!=nil {
			lb.VendorOHLCV=sourceEpoch.vendorOHLCV
			got,err=lb.ChartKlinesAt(ctx,sym,iv,end,1000,sourceEpoch.source)
		}else{got,err=feed.Klines(ctx,sym,iv,end,1000)}
		a.post(func() {
			if gen != c.gen || (f!=nil && (f.marketSource.Load()!=sourceEpoch || c.marketSource!=sourceEpoch)) {
				return
			}
			a.on(c, func() { a.olderCame(got, err) })
		})
	})
}

// olderCame puts the page before the first bar in front of it.
func (a *application) olderCame(got []market.Bar, err error) {
	a.older = false
	if a.replay.active { // asked before the cut: asked again after the replay
		return
	}
	if err != nil {
		a.olderFailed = time.Now()
		return
	}
	a.atStart = len(got) < 1000
	if len(a.bars) > 0 {
		got = got[:sort.Search(len(got), func(i int) bool { return got[i].T >= a.bars[0].T })]
	}
	if len(got) == 0 {
		return
	}
	var edgeT int64
	pinRenko := a.set.Chart.Type == "renko" && a.view.offset < 0 && len(a.bars) > 0
	if pinRenko {
		if before, _ := a.displayBars(); len(before) > 0 {
			v := a.view
			if a.plotW > 0 {
				a.clampView(&v, a.plotW, len(before))
			}
			edgeT = timeAt(before, v.right(len(before)), a.intervalMs())
		} else {
			pinRenko = false
		}
	}
	a.bars = append(got, a.bars...)
	if (a.interval == "1h" || a.interval == "1d") && a.waveData != nil {
		a.invalidateWaveInputs(a.symbol, a.interval)
	}
	if pinRenko {
		if after, _ := a.displayBars(); len(after) > 0 {
			a.view.offset = indexAt(after, edgeT, a.intervalMs()) - float32(len(after)-1)
			if a.plotW > 0 {
				a.clampView(&a.view, a.plotW, len(after))
			}
		}
	}
}

// watchQuotes follows the watchlist's prices and those alerts watch,
// restarting when they change: Binance's pairs on its stream, futures and
// stocks from Yahoo.
func (a *application) watchQuotes() {
	a.marketSync.advanceWatch()
	if a.stopWatch != nil {
		a.stopWatch()
	}
	ctx, stop := context.WithCancel(context.Background())
	a.stopWatch = stop
	list := a.quotedSymbols()
	a.watchedQuoted = slices.Clone(list)
	if len(list) == 0 {
		return
	}
	var missing []string
	for _, s := range list {
		if _, ok := a.infos[s]; !ok {
			missing = append(missing, s)
		}
	}
	if len(missing) > 0 {
		a.spawn(func() { a.lookup(ctx, missing) })
	}
	for _, group := range byFeed(list) {
		feed := a.feedOf(group[0])
		a.spawn(func() { a.follow(ctx, feed, group) })
	}
}

// syncWatchQuotes expands live quote subscriptions when the active chart's
// symbol is outside the existing watchlist or alert set.
func (a *application) syncWatchQuotes() {
	if a.stopWatch == nil || slices.Equal(a.quotedSymbols(), a.watchedQuoted) {
		return
	}
	a.watchQuotes()
}

// follow batches incoming quotes briefly (at most ten times a second) so
// rapid market updates coalesce cleanly without visibly lagging the chart.
// Timers for quote batching and search debouncing (overridable in tests).
var (
	followFlushDelay = 100 * time.Millisecond
	searchUSDelay    = 200 * time.Millisecond
	searchZhDelay    = 150 * time.Millisecond
	priceHitsDelay   = 150 * time.Millisecond
)

func (a *application) follow(ctx context.Context, feed market.Feed, list []string) {
	var mailbox marketQuoteMailbox
	pause := time.Second
	for {
		var heard atomic.Bool
		receive := func(t market.Ticker,recovered bool) {
			if ctx.Err() != nil {
				return
			}
			heard.Store(true)
			if mailbox.offerEvent(t,recovered) {
				time.AfterFunc(followFlushDelay, func() {
					a.post(func() {
						batch,recovered := mailbox.drainEvents()
						if ctx.Err() == nil {
							a.applyMarketQuoteEvents(batch,recovered)
						}
					})
				})
			}
		}
		if h,ok:=feed.(market.Longbridge);ok{
			_ = h.WatchWithRecovery(ctx,list,func(t market.Ticker){receive(t,false)},func(t market.Ticker){receive(t,true)})
		}else{
			_ = feed.Watch(ctx,list,func(t market.Ticker){receive(t,false)})
		}
		if heard.Load() {
			pause = time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(pause):
		}
		pause = min(pause*2, 30*time.Second)
	}
}

// findings are what the search shows for query: Binance's pairs, the
// futures and the US stocks. Asked every frame, it searches once a query.
func (a *application) findings(query string, limit int) []market.Ticker {
	hits := a.foundFor(query).hits
	return hits[:min(len(hits), limit)]
}

// foundFor is what the search finds for query, all of it best first and by
// section, searched once a query.
func (a *application) foundFor(query string) *foundCache {
	q := strings.TrimSpace(query)
	f := &a.found
	var watch []string
	if q == "" {
		watch = a.watchedSymbols()
	}
	if !f.done || f.q != q || f.gen != a.searchGen || !slices.Equal(f.watch, watch) {
		pairs := slices.Concat(a.all, a.perps, a.others)
		if q == "" {
			hits := browseHits(pairs, watch)
			*f = foundCache{done: true, gen: a.searchGen, watch: slices.Clone(watch), hits: hits, groups: groupHits(hits)}
			return f
		}
		local := localMarkets
		if in, ok := market.CnContract(q); ok { // a month of China's futures: au2606
			local = slices.Concat(local, []market.Instrument{in})
		}
		hits := searchAll(q, pairs, local, a.stocksFor(q), a.zhFound[q], math.MaxInt)
		*f = foundCache{done: true, q: q, gen: a.searchGen, hits: hits, groups: groupHits(hits)}
	}
	return f
}

// stocksFor is the US stocks the search looks through: Nasdaq's list, or
// until it is in, the popular ones and what Yahoo found for q.
func (a *application) stocksFor(q string) []market.Instrument {
	if a.usList != nil {
		return a.usList
	}
	return market.WithPopular(slices.Clone(a.usFound[q]))
}

// loadSymbolInfoCache puts yesterday's price steps in place before the first
// quote request. It reports the watched symbols that need a background
// refresh when the file is older than a day; a fresh file needs none.
func (a *application) loadSymbolInfoCache() []string {
	cached, ok, fresh := a.readSymbolCache(a.marketCacheFile("symbol-info.json"))
	if !ok {
		return nil
	}
	for name, sym := range cached {
		a.infos[name] = sym
	}
	if fresh {
		return nil
	}
	var refresh []string
	for _, name := range a.quotedSymbols() {
		if _, ok := cached[name]; ok {
			refresh = append(refresh, name)
		}
	}
	return refresh
}

// loadUS reads the list of US stocks from the cache folder or, a week old or
// missing, from Nasdaq, keeping the old one if Nasdaq does not answer.
func (a *application) loadUS() {
	if a.usList != nil || a.usLoading || time.Since(a.usFailed) < iconRetry {
		return
	}
	a.usLoading = true
	file, fetch := "", a.usFetch
	if a.icons.dir != "" {
		file = filepath.Join(a.icons.dir, "us-symbols.txt")
	}
	a.spawn(func() {
		var list []market.Instrument
		fresh := false
		if fi, err := os.Stat(file); file != "" && err == nil {
			if data, err := os.ReadFile(file); err == nil {
				list, _ = market.ParseUSList(data)
				fresh = list != nil && time.Since(fi.ModTime()) < iconListAge
			}
		}
		if !fresh {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			data, err := fetch(ctx)
			cancel()
			if err == nil {
				if got, err := market.ParseUSList(data); err == nil {
					list = got
					if file != "" {
						writeFile(file, data)
					}
				}
			}
		}
		byID := make(map[string]int, len(list))
		for i, in := range list {
			byID[in.ID] = i
		}
		a.post(func() {
			a.usLoading = false
			if list == nil {
				a.usFailed = time.Now()
				return
			}
			a.usList, a.usByID = list, byID
			a.searchGen++
		})
	})
}

// searchUS asks Yahoo for the US stocks query names, a moment after the
// typing stops, while Nasdaq's list is not in. Answers are kept by query.
func (a *application) searchUS(query string) {
	q := strings.TrimSpace(query)
	if q == "" || a.usList != nil || a.usFound[q] != nil || a.usAsking == q {
		return
	}
	a.usAsking = q
	a.spawn(func() {
		time.Sleep(searchUSDelay)
		a.post(func() {
			if a.searchQuery() != q { // typed on: that query asks
				if a.usAsking == q {
					a.usAsking = ""
				}
				return
			}
			a.spawn(func() {
				ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
				defer cancel()
				found, err := a.yahoo.Search(ctx, q)
				a.post(func() {
					if a.usAsking == q {
						a.usAsking = ""
					}
					if err != nil {
						return // asked again when the query changes back
					}
					if len(a.usFound) > 200 {
						clear(a.usFound)
					}
					a.usFound[q] = append([]market.Instrument{}, found...)
					for _, in := range found {
						a.usNames[in.ID] = in.Name
					}
					a.searchGen++
				})
			})
		})
	})
}

// searchZh asks Eastmoney's search for the stocks a query in Chinese names
// (闪迪, 海力士, 国电电力, 丰田) or digits (600795, 00700, 7203) finds, US
// stocks, A shares, Hong Kong's, Korea's and Japan's, a moment after the
// typing stops. Answers
// are kept by query; one that did not come is asked again when the query
// comes back.
func (a *application) searchZh(query string) {
	q := strings.TrimSpace(query)
	if !market.HasHan(q) && !codeQuery(q) || a.zhFound[q] != nil || a.zhAsking == q {
		return
	}
	a.zhAsking = q
	a.spawn(func() {
		time.Sleep(searchZhDelay)
		a.post(func() {
			if a.searchQuery() != q { // typed on: that query asks
				if a.zhAsking == q {
					a.zhAsking = ""
				}
				return
			}
			a.spawn(func() {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				got, err := a.east.Suggest(ctx, q, 30)
				a.post(func() {
					if a.zhAsking == q {
						a.zhAsking = ""
					}
					if err != nil {
						return
					}
					if len(a.zhFound) > 200 {
						clear(a.zhFound)
					}
					found := append([]market.Instrument{}, market.Found(got)...)
					a.zhFound[q] = found
					for _, in := range found {
						if in.Alias != "" {
							a.zhNames[in.ID] = in.Alias
						}
					}
					a.searchGen++
				})
			})
		})
	})
}

// codeQuery is whether q is a stock's code in digits, three or more: an A
// share's 600795, Hong Kong's 00700.
func codeQuery(q string) bool {
	return len(q) >= 3 && !strings.ContainsFunc(q, func(r rune) bool { return r < '0' || r > '9' })
}

// priceHits asks Yahoo and Eastmoney for the prices of the futures, stocks
// and indices among the first results that have none, a moment after the
// typing stops: the results show at once, the prices a moment after.
func (a *application) priceHits(q string, hits []market.Ticker) {
	var ids []string
	for _, h := range hits[:min(len(hits), 15)] {
		if _, ok := a.quotes[h.Symbol]; !ok && market.IsListed(h.Symbol) && time.Since(a.priced[h.Symbol]) > 30*time.Second {
			ids = append(ids, h.Symbol)
		}
	}
	if len(ids) == 0 {
		return
	}
	for _, id := range ids {
		a.priced[id] = time.Now()
	}
	a.spawn(func() {
		time.Sleep(priceHitsDelay)
		a.post(func() {
			if a.searchQuery() != q { // typed on: ask for these again when they show
				for _, id := range ids {
					delete(a.priced, id)
				}
				return
			}
			a.spawn(func() {
				ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
				defer cancel()
				var got []market.Ticker
				for _, group := range byFeed(ids) {
					if feed, ok := a.feedOf(group[0]).(interface {
						Quotes(context.Context, []string) ([]market.Ticker, error)
					}); ok {
						quotes, _ := feed.Quotes(ctx, group)
						got = append(got, quotes...)
					}
				}
				a.post(func() {
					for _, t := range got {
						if _, ok := a.quotes[t.Symbol]; !ok { // the watchlist's own are fresher
							a.quotes[t.Symbol] = t
						}
					}
				})
			})
		})
	})
}

// foundCache is the search's last results, for the query, the generation of
// what it looked through and how many it wanted.
type foundCache struct {
	done   bool
	q      string
	gen    int
	watch  []string
	hits   []market.Ticker
	groups []hitGroup
}

// A hitGroup is the search's findings in a section of the watchlist's.
type hitGroup struct {
	sec  watchSection
	hits []market.Ticker // best first
}

// groupHits parts hits, best first, by section, the section of the best
// first: typing btc puts the coins first, nvda the stocks.
func groupHits(hits []market.Ticker) []hitGroup {
	var out []hitGroup
	at := map[string]int{}
	for _, h := range hits {
		key := sectionOf(h.Symbol)
		i, ok := at[key]
		if !ok {
			i, at[key] = len(out), len(out)
			out = append(out, hitGroup{sec: sections[slices.IndexFunc(sections, func(s watchSection) bool { return s.key == key })]})
		}
		out[i].hits = append(out[i].hits, h)
	}
	return out
}

// popularByID are the popular US markets by ID, for their names before
// Nasdaq's list is in.
var popularByID = func() map[string]market.Instrument {
	m := map[string]market.Instrument{}
	for _, in := range market.PopularOnly() {
		m[in.ID] = in
	}
	return m
}()

// localMarkets are the markets the search finds without asking anyone,
// beside the pairs and the stocks: the futures, the currency pairs and the
// indices, by code and by Chinese name.
var localMarkets = slices.Concat(market.Futures, market.CnFutures, market.Forex, market.Indices)

// feedOf is where sym's bars come from: Yahoo for CME futures, US, Korean
// and Japanese stocks, the VIX, the Nikkei 225 and currency pairs, Eastmoney for A shares and Hong
// Kong's, Shinnytech's (TqSdk) for China's futures, its exchange for a coin's.
func (a *application) feedOf(sym string) market.Feed {
	return a.preferredMarketFeed(sym, a.originalFeedOf(sym), false)
}

// originalFeedOf preserves the upstream provider selection. Fork policy is
// applied once, after the original provider has been configured.
func (a *application) originalFeedOf(sym string) market.Feed {
	switch {
	case market.IsYahoo(sym):
		return a.yahoo
	case market.IsEastmoney(sym):
		return a.east
	case market.IsCnFuture(sym):
		return a.tq
	}
	ex, _ := market.ExchangeOf(sym)
	return ex.Feed(a.bin.HTTP, sym)
}

func (a *application) barFeed(sym string) market.Feed {
	var original market.Feed
	switch {
	case market.IsYahoo(sym):
		y := a.yahoo
		y.RTH, y.ETH = a.set.FuturesRTH, a.set.StocksETH
		original = y
	case market.IsEastmoney(sym):
		e := a.east
		e.Raw = a.set.Unadjusted
		original = e
	default:
		original = a.originalFeedOf(sym)
	}
	return a.preferredMarketFeed(sym, original, true)
}

// rth is whether the chart shows a CME future's regular trading hours only:
// the setting is on, and the bars are shorter than a day.
func (a *application) rth() bool {
	return strings.HasPrefix(a.symbol, "CME:") && a.set.FuturesRTH && a.intervalMs() < 86_400_000
}

// chanRTH is whether Chan persistence isolates this chart as RTH (CME futures
// in RTH or US intraday stocks with StocksETH off).
func (a *application) chanRTH() bool {
	return a.rth() || (market.IsUSStock(a.symbol) && !a.set.StocksETH && a.intervalMs() < 86_400_000)
}

// byFeed splits names by where they come from, keeping their order: each
// exchange's pairs and perpetuals, then Yahoo's, then Eastmoney's.
func byFeed(names []string) (groups [][]string) {
	source := func(n string) string {
		switch {
		case strings.HasPrefix(n, "US:"):
			return "hub-us"
		case market.IsYahoo(n):
			return "yahoo"
		case market.IsEastmoney(n):
			return "east"
		case market.IsCnFuture(n):
			return "cnfuture"
		}
		ex, _ := market.ExchangeOf(n)
		if market.IsPerp(n) {
			return ex.Name + ".P"
		}
		return ex.Name
	}
	by := map[string][]string{}
	for _, n := range names {
		by[source(n)] = append(by[source(n)], n)
	}
	var order []string
	for _, ex := range market.Exchanges {
		order = append(order, ex.Name, ex.Name+".P")
	}
	for _, s := range append(order, "yahoo", "hub-us", "east", "cnfuture") {
		if g := by[s]; len(g) > 0 {
			groups = append(groups, g)
		}
	}
	return groups
}

// lookup fetches names and price steps. One delisted name fails a batch, so
// then it asks one by one. The UI thread alone keeps a.infos and its copy on
// disk, so lookups running at once never write the file over each other.
func (a *application) lookup(ctx context.Context, names []string) {
	var syms []market.Symbol
	for _, group := range byFeed(names) {
		feed := a.feedOf(group[0])
		got, err := feed.Symbols(ctx, group...)
		if err != nil && len(group) > 1 {
			for _, n := range group {
				if s, err := feed.Symbols(ctx, n); err == nil {
					got = append(got, s...)
				}
			}
		}
		syms = append(syms, got...)
	}
	if len(syms) == 0 {
		return
	}
	a.post(func() {
		for _, s := range syms {
			a.infos[s.Name] = s
		}
		a.searchGen++
		a.writeSymbolCache(a.marketCacheFile("symbol-info.json"), a.infos)
	})
}

// loadPerps fetches every perpetual once, for the search, the last
// session's list searchable until it comes. It takes a proxy from mainland
// China; without one the search has no perpetuals' prices.
func (a *application) loadPerps() {
	if a.perpState == 1 || a.perpState == 2 {
		return
	}
	a.perpState = 1
	file := a.marketCacheFile("search-perps.json")
	if cached, ok := a.readTickerCache(file); ok {
		a.perps = cached
		a.searchGen++
	}
	a.spawn(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		all, err := a.perpFetch(ctx)
		a.post(func() {
			if err != nil {
				a.perpState = 3
				return
			}
			a.perps, a.perpState = all, 2
			a.searchGen++
			a.writeTickerCache(file, all)
		})
	})
}

// fetchOtherTickers is the default feed for the exchanges after Binance.
// Each list comes on its own; a venue that is down is simply left out.
func fetchOtherTickers(ctx context.Context, h *http.Client) ([]market.Ticker, error) {
	feeds := make([]market.Crypto, 0, 2*(len(market.Exchanges)-1))
	for _, ex := range market.Exchanges[1:] {
		feeds = append(feeds, ex.Spot(h), ex.Perp(h))
	}
	got, errs := make([][]market.Ticker, len(feeds)), make([]error, len(feeds))
	var wg sync.WaitGroup
	for i, feed := range feeds {
		wg.Add(1)
		go func(i int, f market.Crypto) {
			defer wg.Done()
			got[i], errs[i] = f.Tickers(ctx)
		}(i, feed)
	}
	wg.Wait()
	var out []market.Ticker
	for i := range feeds {
		if errs[i] == nil {
			out = append(out, got[i]...)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("no exchange lists")
	}
	return out, nil
}

// loadExchanges fetches every market of the exchanges after Binance once,
// for the search, the last session's list searchable until it comes.
// Binance's are loadAll's and loadPerps'. Without a proxy the other venues
// may not answer.
func (a *application) loadExchanges() {
	file := a.marketCacheFile("search-others.json")
	if cached, ok := a.readTickerCache(file); ok {
		a.others = cached
		a.searchGen++
	}
	a.spawn(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		all, err := a.othersFetch(ctx)
		a.post(func() {
			if err != nil {
				return // the old list stays, without prices, until the venues answer
			}
			a.others = all
			a.searchGen++
			a.writeTickerCache(file, all)
		})
	})
}

// loadAll fetches every Binance market once, for the search, the last
// session's list searchable until it comes.
func (a *application) loadAll() {
	if a.allState == 1 || a.allState == 2 {
		return
	}
	a.allState = 1
	file := a.marketCacheFile("search-all.json")
	if cached, ok := a.readTickerCache(file); ok {
		a.all = cached
		a.searchGen++
	}
	a.spawn(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		all, err := a.allFetch(ctx)
		a.post(func() {
			if err != nil {
				a.allState = 3
				return
			}
			a.all, a.allState = all, 2
			a.searchGen++
			a.writeTickerCache(file, all)
		})
	})
}

// syncClock measures Binance's clock against ours, for the bar countdown.
func (a *application) syncClock() {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	t0 := time.Now()
	server, err := a.bin.ServerTime(ctx)
	if err != nil {
		return
	}
	off := server - t0.Add(time.Since(t0)/2).UnixMilli()
	a.post(func() { a.clock = off })
}

// pick shows sym and keeps it on the watchlist, at the top when it is new.
func (a *application) pick(sym string) {
	a.clearSearch()
	a.watch(sym)
	if sym != a.symbol {
		a.openSynced(sym, a.interval)
	}
}

// watch keeps sym on the watchlist shown, new at the top of its market's
// section, or in a list of the user's own of its first, and opens the
// section it is in, to show where it went.
func (a *application) watch(sym string) {
	sec := sectionOf(sym)
	d := a.deck()
	if d != nil {
		if len(d.Groups) == 0 {
			d.Groups = []watchGroup{{Name: lang.T("自选")}}
		}
		sec = d.Groups[0].Name
		for _, g := range d.Groups {
			if slices.Contains(g.Symbols, sym) {
				sec = g.Name
				break
			}
		}
	}
	if f := a.foldedList(); slices.Contains(*f, sec) {
		*f = slices.DeleteFunc(slices.Clone(*f), func(s string) bool { return s == sec })
		a.save()
	}
	if a.watched(sym) {
		return
	}
	if d != nil {
		groups := cloneGroups(d.Groups)
		groups[0].Symbols = slices.Insert(groups[0].Symbols, 0, sym)
		d.Groups = groups
	} else {
		a.set.Watch = slices.Insert(slices.Clone(a.set.Watch), 0, sym)
	}
	a.save()
	a.watchQuotes()
}

// unwatch takes sym off the watchlist shown, from every section of it.
func (a *application) unwatch(sym string) {
	drop := func(s string) bool { return s == sym }
	if d := a.deck(); d != nil {
		groups := cloneGroups(d.Groups)
		for i := range groups {
			groups[i].Symbols = slices.DeleteFunc(groups[i].Symbols, drop)
		}
		d.Groups = groups
	} else {
		a.set.Watch = slices.DeleteFunc(slices.Clone(a.set.Watch), drop)
	}
	a.save()
	a.watchQuotes()
}

// openSymSearch opens the symbol search over the charts, typed seed in it.
func (a *application) openSymSearch(seed string) {
	if a.symSearch {
		return
	}
	a.clearSearch()
	a.query, a.symSearch, a.symSearchCompare = seed, true, false
	a.qb.seed, a.qb.seeded = seed, time.Now()
}

// choose shows sym on the chart from the symbol search, which closes,
// leaving the watchlist as it is. In compare mode it overlays sym instead.
func (a *application) choose(sym string) {
	compare := a.symSearchCompare
	tab := a.symTab
	a.symSearch, a.symSearchCompare, a.symTab = false, false, -1
	a.clearSearch()
	if compare {
		a.addCompare(sym)
		return
	}
	if ts := a.pendTab; ts != nil { // the new tab the search was asked for, made now
		a.pendTab = nil
		a.addTab(*ts)
		if sym != a.symbol {
			a.openSynced(sym, a.interval)
		}
		a.watchQuotes()
		return
	}
	if tab >= 0 && tab < len(a.tabs) {
		a.showTab(tab)
	}
	if sym != a.symbol {
		a.openSynced(sym, a.interval)
	}
	if tab >= 0 { // the tab's new market is followed, as tabSymbols says
		a.watchQuotes()
	}
}

// names splits a market's name into what it trades and what it is priced in,
// guessing from common quote assets until Binance says. A future or a stock
// is its code, priced in dollars: "NQ", "AAPL".
func (a *application) names(sym string) (base, quote string) {
	if s, ok := a.infos[sym]; ok && s.Base != "" {
		return s.Base, s.Quote
	}
	if in, ok := market.InstrumentOf(sym); ok {
		return in.Code, ""
	}
	return splitPair(market.Code(sym)) // a perpetual: as its pair
}

// priceDecimals is how many decimals sym's prices show; sample stands in until
// its step is known.
func (a *application) priceDecimals(sym string, sample float64) int {
	if tick := a.tick(sym); tick > 0 {
		return decimals(tick)
	}
	return autoDecimals(sample)
}

// home is where the newest bar rests: as many bars from the right edge as
// the settings leave room for.
func (a *application) home() float32 { return float32(a.set.Chart.RightBars) }

// clampView is clamp for the chart's view v in a plot w wide, its edges
// locked when the settings say.
func (a *application) clampView(v *view, w float32, n int) {
	v.clamp(w, n, a.widest())
	if a.set.Chart.LockEdges && n > 0 && w > 0 {
		v.lock(w, n, a.home(), a.atStart)
	}
}

// chartDecimals is how many decimals the chart's prices show: as the settings
// say, else the market's step.
func (a *application) chartDecimals(sample float64) int {
	if d := a.set.Chart.Precision; d >= 0 {
		return d
	}
	return a.priceDecimals(a.symbol, sample)
}

// tick is sym's price step, 0 until known. A future's is known at once.
func (a *application) tick(sym string) float64 {
	if s, ok := a.infos[sym]; ok && s.Tick > 0 {
		return s.Tick
	}
	in, _ := market.InstrumentOf(sym)
	return in.Tick
}

// after is what reads, muted, after a market's name: "/USDT" for a pair,
// what it is for a future or a stock: " 纳指 E-mini", " Apple Inc.". In
// English a US stock goes by its own name, not the Chinese one.
func (a *application) after(sym string) string {
	_, quote := a.names(sym)
	if market.IsPerp(sym) {
		return suffix(quote) + " " + a.perpKind(sym)
	}
	if !market.IsListed(sym) {
		return suffix(quote)
	}
	in := popularByID[sym]
	if i, ok := a.usByID[sym]; ok {
		in = a.usList[i]
	}
	if zh, _, _ := strings.Cut(in.Alias, " "); zh != "" && !lang.English() { // 英伟达, as the futures read in Chinese
		return " " + zh
	}
	if zh := a.zhNames[sym]; zh != "" && !lang.English() { // 闪迪, as Eastmoney calls it
		return " " + zh
	}
	if s, ok := a.infos[sym]; ok && s.Desc != "" {
		return " " + lang.T(s.Desc)
	}
	if in.Name != "" {
		return " " + lang.T(in.Name)
	}
	if n := a.usNames[sym]; n != "" {
		return " " + n
	}
	if in, _ := market.InstrumentOf(sym); in.Name != "" {
		return " " + lang.T(in.Name)
	}
	return ""
}

// countsDown is whether the newest bar's close is a bar's length after it
// opened, for the countdown: not for a stock's or a future's day, which
// closes with its session.
func (a *application) countsDown(ivMs int64) bool {
	return !market.IsListed(a.symbol) || ivMs < 86_400_000
}

// delay is how late the market on the chart comes.
func (a *application) delay() time.Duration {
	in, _ := market.InstrumentOf(a.symbol)
	return in.Delay
}

// dayOf is when the day holding a time began, for the day lines: a stock's
// or a future's session (9:30 or 18:00 the evening before, New York time),
// a pair's midnight as the settings say.
func (a *application) dayOf() func(int64) int64 {
	if in, ok := market.InstrumentOf(a.symbol); ok {
		return in.SessionStart
	}
	return midnights(a.set.Chart.breakLoc())
}

// perpKind is what a perpetual is: 永续, or for one on a stock or gold,
// 股票永续 or 商品永续.
func (a *application) perpKind(sym string) string {
	if s := a.infos[sym]; s.Desc != "" {
		return lang.T(s.Desc)
	}
	return lang.T("永续")
}

// venue is where sym trades, and how late its prices are, for the legend:
// 上交所, 港交所, Cboe · 晚 15 分钟.
func venue(sym string) string {
	in, ok := market.InstrumentOf(sym)
	where := lang.T(cmp.Or(in.Venue, "美股"))
	ex, _ := market.ExchangeOf(sym)
	switch {
	case !ok && market.IsPerp(sym) && ex.Prefix != "":
		return lang.F("%s 永续", ex.Name)
	case !ok && market.IsPerp(sym):
		return lang.T("币安永续")
	case !ok:
		return ex.Name
	case in.Future && strings.HasPrefix(sym, "CME:"):
		where = "CME"
	case in.Future && in.Venue != "":
		where = lang.T(in.Venue)
	}
	if in.Delay > 0 {
		return lang.F("%s · 晚 %d 分钟", where, int(in.Delay.Minutes()))
	}
	return where
}

// exchangeTag is the exchange a coin's market is on, after its name in its
// row and the top bar, when it is not Binance's, which one without a tag
// is: "Bybit".
func exchangeTag(sym string) string {
	if ex, ok := market.ExchangeOf(sym); ok && ex.Prefix != "" {
		return ex.Name
	}
	return ""
}

// lateWhat is what comes late, for the top bar's word on it.
func lateWhat(sym string) string {
	in, _ := market.InstrumentOf(sym)
	switch {
	case in.Future:
		return lang.T("CME 期货")
	case in.Index:
		return lang.F("%s 指数", lang.T(in.Venue))
	}
	return lang.F("%s股票", lang.T(in.Venue))
}

// hasVolume is whether sym's bars count what traded: a currency pair's, from
// Yahoo, are all 0.
func hasVolume(sym string) bool {
	in, _ := market.InstrumentOf(sym)
	return !in.FX
}

// volumeUnit is what a bar's volume counts: coins, contracts or shares.
func (a *application) volumeUnit(sym string) string {
	base, _ := a.names(sym)
	if in, ok := market.InstrumentOf(sym); ok {
		switch {
		case in.Future:
			return lang.T("手")
		case in.Index:
			return ""
		}
		return lang.T("股")
	}
	return base
}

func (a *application) intervalMs() int64 {
	iv, _ := intervalOf(a.interval)
	return iv.ms
}

// errText is what a feed's error says, for people: Eastmoney's resting in
// the language shown, the rest as the source put it.
func errText(err error) string {
	for _, known := range []error{market.ErrEastmoneyResting, market.ErrTqLogin, market.ErrTqRefused} {
		if errors.Is(err, known) {
			return lang.T(known.Error())
		}
	}
	return err.Error()
}

func shorten(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
