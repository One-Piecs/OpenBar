package main

import (
	"cmp"
	"context"
	"errors"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"candle/lang"
	"candle/market"
)

const (
	newsFreshTTL      = 3 * time.Minute
	newsRetryCooldown = 30 * time.Second
	maxWatchNews      = 20
)

type newsState struct {
	items       []market.NewsItem
	loaded      bool
	loading     bool
	unsupported bool
	err         string
	asked       time.Time
	seq         int
}

func (a *application) newsAvailable(sym string) bool {
	return !a.set.HubOff && market.HubSupportsSymbol(sym)
}

func (a *application) newsLang() string {
	if lang.English() {
		return "en"
	}
	return "zh-CN"
}

func (a *application) newsClock() time.Time {
	if a.newsNow != nil {
		return a.newsNow()
	}
	return time.Now()
}

func (a *application) askNews(sym string, force bool) {
	if !a.newsAvailable(sym) {
		return
	}
	langCode := a.newsLang()
	key := sym + "|" + langCode
	now := a.newsClock()
	st := a.news[key]
	if !force {
		if st.loading {
			return
		}
		if st.loaded && now.Sub(st.asked) < newsFreshTTL {
			return
		}
		if (st.err != "" || st.unsupported) && now.Sub(st.asked) < newsRetryCooldown {
			return
		}
	}
	st.seq++
	st.loading = true
	st.asked = now
	if force {
		st.err = ""
		st.unsupported = false
	}
	a.news[key] = st
	seq := st.seq
	feed := a.feedOf(sym)
	a.spawn(func() {
		nf, ok := feed.(interface {
			News(context.Context, string, string, bool) ([]market.NewsItem, error)
		})
		if !ok {
			a.post(func() {
				cur := a.news[key]
				if cur.seq != seq {
					return
				}
				cur.loading = false
				cur.unsupported = true
				a.news[key] = cur
			})
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		items, err := nf.News(ctx, sym, langCode, force)
		a.post(func() {
			cur := a.news[key]
			if cur.seq != seq {
				return
			}
			cur.loading = false
			if err != nil {
				if errors.Is(err, market.ErrNewsUnsupported) {
					cur.unsupported = true
					cur.err = ""
				} else {
					cur.unsupported = false
					cur.err = lang.T("资讯加载失败")
				}
				a.news[key] = cur
				return
			}
			cur.items = sortNewsItems(items)
			cur.loaded = true
			cur.unsupported = false
			cur.err = ""
			a.news[key] = cur
		})
	})
}

func (a *application) watchDetailTabs(c *ui.Context, t *ui.Theme, k palette) {
	ui.Row(c.Key("watch-detail-tabs")).FillWidth().Padding(8, 14, 0, 14).Gap(18).AlignItems(ui.End).
		BorderWidth(0, 0, 1, 0).BorderColor(k.line).Children(func() {
		for _, tab := range []struct {
			news  bool
			key   string
			label string
		}{
			{false, "watch-detail-tab-quote", "行情"},
			{true, "watch-detail-tab-news", "资讯"},
		} {
			selected := a.detailNews == tab.news
			col, weight := t.TextMuted, 500
			if selected {
				col, weight = k.text, 600
			}
			b := ui.Column(c.Key(tab.key)).Shrink(0).Padding(4, 2, 0, 2).Gap(6).AlignItems(ui.Center).
				Cursor(ui.CursorPointer).Label(lang.T(tab.label))
			if !selected && b.Hovered() {
				col = k.text
			}
			if b.Children(func() {
				ui.Text(c, lang.T(tab.label)).FontSize(13).FontWeight(weight).TextColor(col).SingleLine()
				bar := ui.Box(c).FillWidth().Height(2).Radius(1)
				if selected {
					bar.Background(k.accent)
				}
			}).Clicked() {
				a.detailNews = tab.news
			}
		}
		ui.Box(c).Grow(1)
		if a.detailNews {
			rb := ui.ButtonBase(c.Key("watch-detail-news-refresh")).Size(24, 24).Shrink(0).Center().Radius(4).
				Margin(0, 0, 4, 0).Cursor(ui.CursorPointer).Label(lang.T("刷新资讯")).Tooltip(lang.T("刷新资讯"))
			ink := t.TextMuted
			if rb.Hovered() {
				rb.Background(k.hover)
				ink = k.text
			}
			if rb.Children(func() { ui.Icon(c, refreshIcon).Size(13, 13).TextColor(ink) }).Clicked() {
				a.askNews(a.symbol, true)
			}
		}
	})
}

func (a *application) watchNewsDetail(c *ui.Context, t *ui.Theme, k palette) {
	a.askNews(a.symbol, false)
	st := a.news[a.symbol+"|"+a.newsLang()]
	now := a.newsClock()

	ui.Column(c.Key("watch-detail-news")).FillWidth().Padding(4, 0, 10, 0).Children(func() {
		switch {
		case st.loading && !st.loaded && len(st.items) == 0:
			ui.Text(c, lang.T("正在加载资讯…")).FontSize(12).TextColor(t.TextMuted).Padding(10, 14)
			return
		case st.unsupported && len(st.items) == 0:
			ui.Column(c).FillWidth().Padding(10, 14).Gap(8).AlignItems(ui.Start).Children(func() {
				ui.Text(c, lang.T("当前 Longbridge Hub 版本不支持资讯接口，请升级 Hub")).FontSize(12).LineHeight(1.35).TextColor(t.TextMuted).FillWidth()
				if ui.Button(c.Key("watch-news-retry"), lang.T("重试")).Clicked() {
					a.askNews(a.symbol, true)
				}
			})
			return
		case st.err != "" && len(st.items) == 0:
			ui.Column(c).FillWidth().Padding(10, 14).Gap(8).AlignItems(ui.Start).Children(func() {
				ui.Text(c, st.err).FontSize(12).TextColor(k.downInk).FillWidth()
				if ui.Button(c.Key("watch-news-retry"), lang.T("重试")).Clicked() {
					a.askNews(a.symbol, true)
				}
			})
			return
		case st.loaded && len(st.items) == 0:
			ui.Text(c, lang.T("暂无相关资讯")).FontSize(12).TextColor(t.TextMuted).Padding(10, 14)
			return
		}

		if st.err != "" {
			ui.Text(c, st.err).FontSize(11).TextColor(k.downInk).Padding(4, 14)
		}

		limit := min(len(st.items), maxWatchNews)
		for i := range limit {
			item := st.items[i]
			title := newsDisplayTitle(item)
			tip := trimRunes(collapseNewsText(item.Description), 160)
			if tip == "" {
				tip = title
			}
			rowKey := "watch-news-" + strconv.Itoa(i) + "-" + item.ID
			row := ui.Column(c.Key(rowKey)).FillWidth().Shrink(0).Padding(8, 14).Gap(4).
				BorderWidth(0, 0, 1, 0).BorderColor(k.line.Alpha(0.6)).Cursor(ui.CursorPointer).
				Label(title).Tooltip(tip)
			if row.Hovered() {
				row.Background(k.hover)
			}
			ts := formatNewsTime(item.PublishedAt, now)
			if row.Children(func() {
				ui.Text(c, title).FontSize(12.5).FontWeight(500).LineHeight(1.35).MaxLines(2).TextColor(k.text).FillWidth()
				if ts != "" {
					ui.Text(c, ts).FontSize(11).FontFeatures("tnum").TextColor(t.TextMuted).SingleLine()
				}
			}).Clicked() {
				if u := localizeNewsURL(item.URL, a.newsLang()); u != "" && a.openExternal != nil {
					a.afterBuild(func() { _ = a.openExternal(u) })
				}
			}
		}
	})
}

func formatNewsTime(ts int64, now time.Time) string {
	if ts <= 0 {
		return ""
	}
	at := time.Unix(ts, 0).In(now.Location())
	diff := now.Sub(at)
	switch {
	case diff < time.Minute && diff >= -5*time.Minute:
		return lang.T("刚刚")
	case diff >= time.Minute && diff < time.Hour:
		return lang.F("%d 分钟前", int(diff/time.Minute))
	case diff >= time.Hour && diff < 24*time.Hour:
		return lang.F("%d 小时前", int(diff/time.Hour))
	}
	ny, _, _ := now.Date()
	yy, ym, yd := now.AddDate(0, 0, -1).Date()
	ay, am, ad := at.Date()
	if ay == yy && am == ym && ad == yd {
		return lang.F("昨日 %s", at.Format("15:04"))
	}
	if ay == ny {
		return at.Format("01/02 15:04")
	}
	return at.Format("2006/01/02")
}

func trimRunes(s string, max int) string {
	if max <= 0 || utf8.RuneCountInString(s) <= max {
		return s
	}
	n := 0
	for i := range s {
		if n == max {
			return s[:i] + "…"
		}
		n++
	}
	return s
}

func collapseNewsText(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func newsDisplayTitle(item market.NewsItem) string {
	if title := collapseNewsText(item.Title); title != "" {
		return title
	}
	if desc := collapseNewsText(item.Description); desc != "" {
		return desc
	}
	return strings.TrimSpace(item.URL)
}

func sortNewsItems(items []market.NewsItem) []market.NewsItem {
	out := slices.Clone(items)
	if len(out) <= 1 {
		return out
	}
	slices.SortStableFunc(out, func(a, b market.NewsItem) int {
		aPos, bPos := a.PublishedAt > 0, b.PublishedAt > 0
		if aPos != bPos {
			if aPos {
				return -1
			}
			return 1
		}
		if !aPos {
			return 0
		}
		return cmp.Compare(b.PublishedAt, a.PublishedAt)
	})
	return out
}

func newsCanonicalLocale(langCode string) string {
	switch strings.ToLower(strings.TrimSpace(langCode)) {
	case "en", "en-us", "en-gb":
		return "en"
	case "zh-hk", "zh-tw", "zh-hant":
		return "zh-HK"
	default:
		return "zh-CN"
	}
}

func isNewsHost(host string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	for _, domain := range []string{"longbridge.cn", "longbridge.com", "longportapp.cn", "longportapp.com"} {
		if host == domain || strings.HasSuffix(host, "."+domain) {
			return true
		}
	}
	return false
}

func isNewsLocale(seg string) bool {
	switch strings.ToLower(seg) {
	case "zh-cn", "zh-hk", "en":
		return true
	default:
		return false
	}
}

func isNewsRegion(seg string) bool {
	switch strings.ToLower(seg) {
	case "hk", "sg", "cn", "us", "jp", "au", "uk", "my", "nz":
		return true
	default:
		return false
	}
}

// localizeNewsURL ensures Longbridge news/topic links open in the locale
// matching OpenBar's active UI language instead of defaulting to English.
func localizeNewsURL(rawURL, langCode string) string {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return ""
	}
	u, err := url.Parse(trimmed)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	if !isNewsHost(u.Hostname()) {
		return u.String()
	}
	locale := newsCanonicalLocale(langCode)
	parts := strings.Split(strings.TrimPrefix(u.Path, "/"), "/")
	switch {
	case len(parts) >= 2 && isNewsLocale(parts[0]):
		parts[0] = locale
	case len(parts) >= 3 && isNewsRegion(parts[0]) && isNewsLocale(parts[1]):
		parts[1] = locale
	case len(parts) >= 2 && (parts[0] == "news" || parts[0] == "topics"):
		parts = append([]string{locale}, parts...)
	default:
		return u.String()
	}
	u.Path = "/" + strings.Join(parts, "/")
	u.RawPath = ""
	return u.String()
}
