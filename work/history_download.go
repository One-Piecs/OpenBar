package main

import (
	"context"
	"slices"
	"sort"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"candle/lang"
	"candle/market"
)

// historyDownload is the 下载历史 K 线 dialog's. A download goes on with the
// dialog closed.
type historyDownload struct {
	Open             bool
	Symbol, Interval string
	From, To         string // days in the chart's zone, YYYY-MM-DD

	stop     context.CancelFunc // of the download running, nil for none
	Bars     int                // how many it has
	Progress float64
	Message  string
	Failed   bool
	Saved    string // the market of the local history just written, to open
}

var downloadIcon = svg("<path d='M8 2.5v7.5M4.8 7 8 10.2 11.2 7M2.5 11v1.5a1 1 0 0 0 1 1h9a1 1 0 0 0 1-1V11'/>")

var downloadIntervals = []option{{"1m", "1分"}, {"5m", "5分"}, {"15m", "15分"}, {"30m", "30分"}, {"1h", "1小时"}, {"4h", "4小时"}, {"1d", "日线"}}

func (a *application) openHistoryDownload() {
	defer a.publishUI()
	d := &a.histDown
	d.Open = true
	if d.stop != nil {
		return
	}
	now := time.Now().In(a.set.Chart.loc())
	*d = historyDownload{Open: true, Symbol: a.symbol, Interval: "1m", From: now.AddDate(0, 0, -30).Format(time.DateOnly), To: now.Format(time.DateOnly)}
}

func (a *application) historySaid(msg string, failed bool) {
	d := &a.histDown
	d.Message, d.Failed = msg, failed
	if !d.Open {
		a.notify(msg, "")
	}
	a.publishUI()
}

// downloadSymbol is the market typed: the chart's own, or one the search
// has by that very name, with its exchange or without.
func (a *application) downloadSymbol(typed string) (string, bool) {
	if strings.EqualFold(typed, a.symbol) {
		return a.symbol, true
	}
	code := typed[strings.LastIndex(typed, ":")+1:]
	for _, hit := range a.foundFor(code).hits {
		if strings.EqualFold(hit.Symbol, typed) || strings.EqualFold(hit.Symbol[strings.LastIndex(hit.Symbol, ":")+1:], typed) {
			return hit.Symbol, true
		}
	}
	return "", false
}

// downloadKlines pages back from end until it has the bars of [start, end],
// oldest first. short is whether the source ran out before start. What came
// before an error comes with it.
func downloadKlines(ctx context.Context, feed market.Feed, sym, iv string, start, end int64, progress func(bars int, from int64)) (bars []market.Bar, short bool, err error) {
	var pages [][]market.Bar // newest first
	n := 0
	for at := end; at >= start && !short && err == nil; {
		var got []market.Bar
		got, err = feed.Klines(ctx, sym, iv, at, fullPageBars)
		short = err == nil && len(got) < fullPageBars
		got = got[:sort.Search(len(got), func(i int) bool { return got[i].T > at })]
		if len(got) == 0 {
			short = err == nil
			break
		}
		pages, n, at = append(pages, got), n+len(got), got[0].T-1
		progress(n, got[0].T)
	}
	slices.Reverse(pages)
	bars = slices.Concat(pages...)
	first := firstBarAt(bars, start)
	return bars[first:], short && first == 0, err
}

// startHistoryDownload fetches what the dialog asks for, then keeps it as
// local history, or with csv exports it to a file.
func (a *application) startHistoryDownload(csv bool) {
	d := &a.histDown
	d.Saved = ""
	loc := a.set.Chart.loc()
	from, err1 := time.ParseInLocation(time.DateOnly, strings.TrimSpace(d.From), loc)
	to, err2 := time.ParseInLocation(time.DateOnly, strings.TrimSpace(d.To), loc)
	if err1 != nil || err2 != nil || from.After(to) {
		a.historySaid(lang.T("日期格式应为 YYYY-MM-DD，且开始日期不晚于结束日期"), true)
		return
	}
	sym, ok := a.downloadSymbol(strings.TrimSpace(d.Symbol))
	switch {
	case !ok:
		a.historySaid(lang.F("没找到品种 %s，可以先在图表上打开它", d.Symbol), true)
		return
	case !a.hasBarsOf(sym, d.Interval):
		a.historySaid(lang.T("这个品种没有这个周期的 K 线"), true)
		return
	case !csv && market.IsHistory(sym):
		a.historySaid(lang.T("这个品种已经是本地历史"), true)
		return
	}
	iv, _ := intervalOf(d.Interval)
	start, now := from.UnixMilli(), time.Now().UnixMilli()
	end := min(to.AddDate(0, 0, 1).UnixMilli()-1, now)
	feed, history := a.barFeedOf(sym), a.history()
	code := strings.NewReplacer(":", "-", "/", "-").Replace(sym)
	name := strings.Join([]string{code, iv.key, from.Format(time.DateOnly), to.Format(time.DateOnly)}, "_") + ".csv"

	ctx, cancel := context.WithCancel(context.Background())
	d.stop, d.Bars, d.Progress, d.Message = cancel, 0, 0, ""
	a.publishUI()
	a.spawn(func() {
		bars, short, err := downloadKlines(ctx, feed, sym, iv.key, start, end, func(n int, from int64) {
			a.post(func() {
				if ctx.Err() == nil {
					d.Bars, d.Progress = n, min(float64(end-from)/float64(max(end-start, 1)), 1)
					a.publishUI()
				}
			})
		})
		for len(bars) > 0 && bars[len(bars)-1].T+iv.ms > now { // still running
			bars = bars[:len(bars)-1]
		}
		if ctx.Err() != nil {
			return
		}
		var failed error
		if !csv && len(bars) > 0 {
			failed = history.Save(code, bars)
		}
		a.post(func() {
			if ctx.Err() != nil {
				return
			}
			cancel()
			d.stop = nil
			if len(bars) == 0 {
				msg := lang.T("这段日期里没有 K 线，数据源可能不提供这么早的历史")
				if err != nil {
					msg = lang.F("下载失败：%s", err)
				}
				a.historySaid(msg, true)
				return
			}
			var path string
			if csv {
				path, failed = a.saveCSV(name, formatBarsCSV(bars, loc))
			}
			at := func(b market.Bar) string { return time.UnixMilli(b.T).In(loc).Format("2006-01-02 15:04") }
			msg := lang.F("%s 共 %d 根，%s 至 %s。", sym, len(bars), at(bars[0]), at(bars[len(bars)-1]))
			if err != nil {
				msg += "\n" + lang.F("下载中断，只有这一部分：%s", err)
			} else if short {
				msg += "\n" + lang.T("数据源没有更早的 K 线了，比选的开始日期晚。")
			}
			switch {
			case failed != nil:
				a.historySaid(lang.F("没保存上：%s", failed), true)
				return
			case !csv:
				d.Saved = "HIST:" + code
				a.searchGen++
				msg = lang.F("已存为本地历史，搜 %s 就能离线看图、回放和回测。", d.Saved) + "\n" + msg
			case path != "":
				msg = lang.F("已导出 CSV：%s", path) + "\n" + msg
			default:
				msg = lang.T("没有选保存位置，CSV 没导出。") + "\n" + msg
			}
			a.historySaid(msg, err != nil)
		})
	})
}

func (a *application) stopHistoryDownload() {
	d := &a.histDown
	d.stop()
	d.stop = nil
	a.historySaid(lang.T("已取消下载"), false)
}

func (a *application) historyDownloadDialog(t *ui.Theme, k palette) {
	d := &a.histDown
	if !d.Open {
		return
	}
	shut := func() { d.Open = false; a.publishUI() }
	dialogBase(&d.Open, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, 0.45)))
		panel.Style(s.Width(480), s.Radius(10), s.Background(k.bg), s.BorderWidth(1), s.BorderColor(k.line), s.Shadow(s.BoxShadow{Y: 12, Blur: 40, Color: s.RGBA(0, 0, 0, 0.35)})).Label(lang.T("下载历史 K 线"))
		ui.Column().Style(s.Width(s.Fill)).Children(func() {
			dialogHeader(t, k, "下载历史 K 线", "关闭", shut)
			ui.Column().Style(s.Width(s.Fill), s.Padding(0, 24, 20, 24), s.Gap(12)).Children(func() {
				field := func(label string, input func()) {
					ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(6)).Children(func() {
						ui.Text(label).Style(s.FontSize(12), s.TextColor(t.TextMuted))
						input()
					})
				}
				text := func(key, label string, v *string) {
					field(label, func() {
						value := ui.NewSignal(*v)
						ui.TextInput(value).OnChange(func() { *v = value.Peek() }).Key(key).Label(label).
							Style(s.Width(s.Fill), s.Height(34), s.FontSize(14), s.FontFeatures("tnum"), s.Background(k.field))
					})
				}
				ui.Row().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
					text("history-symbol", lang.T("品种"), &d.Symbol)
					field(lang.T("K 线周期"), func() {
						a.dropdown("K 线周期", downloadIntervals, d.Interval, func(v string) { d.Interval = v }).Style(s.Width(s.Fill), s.Height(34))
					})
				})
				ui.Row().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
					text("history-from", lang.T("开始日期"), &d.From)
					text("history-to", lang.T("结束日期"), &d.To)
				})
				ui.Text(lang.T("1 分钟线可以存为本地历史，离线看图、回放和回测，其他周期由它合成；每种周期都能导出 CSV。")).Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Width(s.Fill))
				ui.DynamicOn(modelValue(a, func() bool { return d.stop != nil }).Get, func(running bool) {
					if running {
						a.historyProgress(t)
						return
					}
					ui.DynamicOn(modelValue(a, func() [3]any { return [3]any{d.Message, d.Failed, d.Saved} }).Get, func([3]any) {
						if d.Message != "" {
							ink := t.Text
							if d.Failed {
								ink = k.down
							}
							ui.Text(d.Message).Key("history-message").Style(s.FontSize(12), s.TextColor(ink), s.Width(s.Fill))
						}
						ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Justify(s.End)).Children(func() {
							if d.Saved != "" {
								ui.Button(lang.T("打开离线历史")).Key("history-open").OnClick(func() {
									d.Open = false
									a.openSynced(d.Saved, "1m")
									a.publishUI()
								})
							}
							ui.Button(lang.T("导出 CSV…")).Key("history-csv").OnClick(func() { a.startHistoryDownload(true) })
							minutes := modelValue(a, func() bool { return d.Interval == "1m" })
							ui.PrimaryButton(lang.T("存为本地历史")).Key("history-save").Disabled(func() bool { return !minutes.Get() }).OnClick(func() { a.startHistoryDownload(false) })
						})
					})
				})
			})
		})
	}, shut)
}

func (a *application) historyProgress(t *ui.Theme) {
	d := &a.histDown
	progress := modelValue(a, func() float64 { return d.Progress })
	bars := modelValue(a, func() string { return lang.F("已下载 %d 根", d.Bars) })
	ui.ProgressBar(progress).Style(s.Width(s.Fill))
	ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Text(bars.Get).Key("history-bars").Style(s.Grow(1), s.FontSize(12), s.FontFeatures("tnum"), s.TextColor(t.TextMuted))
		ui.Button(lang.T("取消")).Key("history-cancel").OnClick(a.stopHistoryDownload)
	})
}
