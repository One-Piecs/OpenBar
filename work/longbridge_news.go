package main

import (
	"cmp"
	"context"
	"errors"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"candle/lang"
	"candle/market"
)

const (
	newsFreshTTL      = 3 * time.Minute
	newsRetryCooldown = 30 * time.Second
	maxWatchNews      = 20
)

type hubNewsState struct {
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
	st := a.hubNews[key]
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
	a.hubNews[key] = st
	seq := st.seq
	feed := a.feedOf(sym)
	a.spawn(func() {
		nf, ok := feed.(interface {
			News(context.Context, string, string, bool) ([]market.NewsItem, error)
		})
		if !ok {
			a.post(func() {
				defer a.publishUI()
				cur := a.hubNews[key]
				if cur.seq != seq {
					return
				}
				cur.loading = false
				cur.unsupported = true
				a.hubNews[key] = cur
			})
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		items, err := nf.News(ctx, sym, langCode, force)
		a.post(func() {
			defer a.publishUI()
			cur := a.hubNews[key]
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
				a.hubNews[key] = cur
				return
			}
			cur.items = sortNewsItems(items)
			cur.loaded = true
			cur.unsupported = false
			cur.err = ""
			a.hubNews[key] = cur
		})
	})
}

func (a *application) watchNewsDetail(t *ui.Theme, k palette) {
	symbol := a.symbol
	a.askNews(symbol, false)
	type newsView struct {
		seq                          int
		loaded, loading, unsupported bool
		err                          string
	}
	tradeRegion(a, func() newsView {
		s := a.hubNews[symbol+"|"+a.newsLang()]
		return newsView{s.seq, s.loaded, s.loading, s.unsupported, s.err}
	}, func() { a.showNewsDetail(t, k) })
}

func (a *application) showNewsDetail(t *ui.Theme, k palette) {
	st := a.hubNews[a.symbol+"|"+a.newsLang()]
	now := a.newsClock()

	ui.Column().Key("watch-detail-news").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(4, 0, 10, 0)).Children(func() {
		switch {
		case st.loading && !st.loaded && len(st.items) == 0:
			ui.Text(lang.T("正在加载资讯…")).Style(mygostyle.FontSize(12), mygostyle.TextColor(t.TextMuted), mygostyle.Padding(10, 14))
			return
		case st.unsupported && len(st.items) == 0:
			ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(10, 14), mygostyle.Gap(8), mygostyle.Align(mygostyle.Start)).Children(func() {
				ui.Text(lang.T("当前 Longbridge Hub 版本不支持资讯接口，请升级 Hub")).Style(mygostyle.FontSize(12), mygostyle.LineHeight(1.35), mygostyle.TextColor(t.TextMuted), mygostyle.Width(mygostyle.Fill))
				ui.Button(lang.T("重试")).Key("watch-news-retry").OnClick(func() {
					a.askNews(a.symbol, true)
					a.publishUI()
				})
			})
			return
		case st.err != "" && len(st.items) == 0:
			ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(10, 14), mygostyle.Gap(8), mygostyle.Align(mygostyle.Start)).Children(func() {
				ui.Text(st.err).Style(mygostyle.FontSize(12), mygostyle.TextColor(k.downInk), mygostyle.Width(mygostyle.Fill))
				ui.Button(lang.T("重试")).Key("watch-news-retry").OnClick(func() {
					a.askNews(a.symbol, true)
					a.publishUI()
				})
			})
			return
		case st.loaded && len(st.items) == 0:
			ui.Text(lang.T("暂无相关资讯")).Style(mygostyle.FontSize(12), mygostyle.TextColor(t.TextMuted), mygostyle.Padding(10, 14))
			return
		}

		if st.err != "" {
			ui.Text(st.err).Style(mygostyle.FontSize(11), mygostyle.TextColor(k.downInk), mygostyle.Padding(4, 14))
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
			row := ui.Column().Key(rowKey).Style(mygostyle.Width(mygostyle.Fill), mygostyle.NoShrink(true), mygostyle.Padding(8, 14), mygostyle.Gap(4), mygostyle.BorderColor(k.line.Alpha(0.6)), mygostyle.Cursor(mygostyle.CursorPointer), mygostyle.BorderWidth(0, 0, 1, 0)).
				Label(title).Tooltip(tip)
			row.Style(mygostyle.Hover(mygostyle.Background(k.hover)))
			ts := formatNewsTime(item.PublishedAt, now)
			row.Children(func() {
				ui.Text(title).Style(mygostyle.FontSize(12.5), mygostyle.FontWeight(500), mygostyle.LineHeight(1.35), mygostyle.MaxLines(2), mygostyle.TextColor(k.text), mygostyle.Width(mygostyle.Fill))
				if ts != "" {
					ui.Text(ts).Style(mygostyle.FontSize(11), mygostyle.FontFeatures("tnum"), mygostyle.TextColor(t.TextMuted), mygostyle.SingleLine(true))
				}
			}).OnClick(func() {
				if u := localizeNewsURL(item.URL, a.newsLang()); u != "" && a.openExternal != nil {
					_ = a.openExternal(u)
				}
			})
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

func canonicalNewsHost(host string) string {
	host = strings.ToLower(strings.TrimSpace(host))
	for _, pair := range [][2]string{
		{"longbridge.cn", "longbridge.com"},
		{"longportapp.cn", "longportapp.com"},
	} {
		cn, com := pair[0], pair[1]
		if host == cn {
			return com
		}
		if strings.HasSuffix(host, "."+cn) {
			return strings.TrimSuffix(host, cn) + com
		}
	}
	return host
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
	if canonical := canonicalNewsHost(u.Hostname()); canonical != "" && canonical != strings.ToLower(u.Hostname()) {
		if port := u.Port(); port != "" {
			u.Host = net.JoinHostPort(canonical, port)
		} else {
			u.Host = canonical
		}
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
