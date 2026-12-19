package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"candle/lang"
	"candle/market"
)

const (
	stockDetailTTL         = 15 * time.Minute
	stockDetailErrCooldown = 15 * time.Second
)

type stockDetailFeed interface {
	StockDetail(ctx context.Context, id, lang string, refresh bool) (market.StockDetail, error)
}

type stockDetailEntry struct {
	detail       market.StockDetail
	hasDetail    bool
	unsupported  bool
	analytics    StockAnalytics
	hasAnalytics bool
	dailyBars    []market.Bar
	loaded       bool
	loading      bool
	err          string
	asked        time.Time
	fetched      time.Time
	seq          int
}

type stockDetailStore struct {
	entries   map[string]stockDetailEntry
	now       func() time.Time
	lastSym   string
	finKind   int
	finPeriod int
	expEPS    bool
	expDiv    bool
	expFin    bool
	expSeason bool
	expTech   bool
	expRating bool
	expOpt    bool
	expTopics bool
	expDesc   bool
}

type stockDetailRenderKey struct {
	sym        string
	available  bool
	langCode   string
	dark       bool
	loaded     bool
	loading    bool
	err        string
	seq        int
	newsLoaded bool
	newsCount  int
	finKind    int
	finPeriod  int
	expEPS     bool
	expDiv     bool
	expFin     bool
	expSeason  bool
	expTech    bool
	expRating  bool
	expOpt     bool
	expTopics  bool
	expDesc    bool
}

func (a *application) stockDetailNow() time.Time {
	if a.stockDetail.now != nil {
		return a.stockDetail.now()
	}
	return time.Now()
}

func (a *application) stockDetailLang() string {
	return a.newsLang()
}

func stockDetailCacheKey(sym, langCode string) string {
	return sym + "|" + langCode
}

func (a *application) stockDetailAvailable(sym string) bool {
	if a.set.HubOff || a.hubResolver == nil || !a.hubResolver.HasConfiguredOrActive() {
		return false
	}
	in, ok := market.InstrumentOf(sym)
	if !ok || in.Index || in.Future || in.FX {
		return false
	}
	if !market.HubSupportsSymbol(sym) {
		return false
	}
	_, hasDetail := a.feedOf(sym).(stockDetailFeed)
	return hasDetail
}

func (a *application) askStockDetail(sym string, force bool) {
	if !a.stockDetailAvailable(sym) {
		return
	}
	detailFeed, ok := a.feedOf(sym).(stockDetailFeed)
	if !ok {
		return
	}
	dailyFeed := a.feedOf(sym)
	langCode := a.stockDetailLang()
	key := stockDetailCacheKey(sym, langCode)
	now := a.stockDetailNow()

	if a.stockDetail.entries == nil {
		a.stockDetail.entries = make(map[string]stockDetailEntry)
	}
	st := a.stockDetail.entries[key]
	if st.loading {
		return
	}
	if !force {
		if st.loaded && now.Sub(st.asked) < stockDetailTTL {
			return
		}
		if st.unsupported {
			ttl := stockDetailErrCooldown
			if st.hasAnalytics {
				ttl = stockDetailTTL
			}
			if now.Sub(st.asked) < ttl {
				return
			}
		}
		if st.err != "" && now.Sub(st.asked) < stockDetailErrCooldown {
			return
		}
	}

	benchSym := BenchmarkSymbolFor(sym)
	var benchFeed market.Feed
	if benchSym != "" {
		benchFeed = a.feedOf(benchSym)
	}

	st.loading = true
	st.asked = now
	if force {
		st.err = ""
	}
	st.seq++
	seq := st.seq
	a.stockDetail.entries[key] = st

	var inSpawn atomic.Bool
	inSpawn.Store(true)
	a.spawn(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		var (
			wg        sync.WaitGroup
			detail    market.StockDetail
			detailErr error
			daily     []market.Bar
			dailyErr  error
			bench     []market.Bar
		)

		wg.Add(2)
		go func() {
			defer wg.Done()
			detail, detailErr = detailFeed.StockDetail(ctx, sym, langCode, force)
		}()
		go func() {
			defer wg.Done()
			if dailyFeed != nil {
				daily, dailyErr = dailyFeed.Klines(ctx, sym, "1d", 0, 900)
			}
		}()
		if benchFeed != nil && benchSym != "" {
			wg.Add(1)
			go func() {
				defer wg.Done()
				bench, _ = benchFeed.Klines(ctx, benchSym, "1d", 0, 300)
			}()
		}
		wg.Wait()

		var analytics StockAnalytics
		hasAnalytics := false
		if len(daily) > 0 {
			analytics = ComputeStockAnalytics(daily, bench, now)
			hasAnalytics = analytics.LatestVolume > 0 || analytics.AvgVolume30D > 0 ||
				len(analytics.Performance) > 0 || len(analytics.Seasonality) > 0 ||
				analytics.Technicals.Buy+analytics.Technicals.Neutral+analytics.Technicals.Sell > 0
		}

		a.post(func() {
			if a.stockDetail.entries == nil {
				return
			}
			cur := a.stockDetail.entries[key]
			if cur.seq != seq {
				return
			}
			cur.loading = false
			cur.fetched = now

			switch {
			case detailErr == nil:
				cur.detail = detail
				cur.hasDetail = true
				cur.unsupported = false
				cur.loaded = true
				cur.err = ""
			case errors.Is(detailErr, market.ErrStockDetailUnsupported):
				cur.unsupported = true
				if !cur.hasDetail {
					cur.err = ""
				}
			default:
				if !cur.hasDetail {
					cur.err = detailErr.Error()
				}
			}

			if len(daily) > 0 && dailyErr == nil {
				cur.dailyBars = daily
				cur.analytics = analytics
				cur.hasAnalytics = hasAnalytics
				if cur.unsupported {
					cur.loaded = true
				}
			}
			a.stockDetail.entries[key] = cur
			if !inSpawn.Load() {
				a.publishUI()
			}
		})
	})
	inSpawn.Store(false)
}

func (a *application) resetStockDetailExpansions(sym string) {
	if a.stockDetail.lastSym == sym {
		return
	}
	a.stockDetail.lastSym = sym
	a.stockDetail.finKind = 0
	a.stockDetail.finPeriod = 0
	a.stockDetail.expEPS = false
	a.stockDetail.expDiv = false
	a.stockDetail.expFin = false
	a.stockDetail.expSeason = false
	a.stockDetail.expTech = false
	a.stockDetail.expRating = false
	a.stockDetail.expOpt = false
	a.stockDetail.expTopics = false
	a.stockDetail.expDesc = false
}

func (a *application) watchStockDetail(t *ui.Theme, _ palette) {
	a.askStockDetail(a.symbol, false)
	tradeRegion(a, func() stockDetailRenderKey {
		sym := a.symbol
		if !a.stockDetailAvailable(sym) {
			return stockDetailRenderKey{sym: sym}
		}
		langCode := a.stockDetailLang()
		entry := a.stockDetail.entries[stockDetailCacheKey(sym, langCode)]
		nst := a.hubNews[sym+"|"+a.newsLang()]
		return stockDetailRenderKey{
			sym:        sym,
			available:  true,
			langCode:   langCode,
			dark:       t.Dark,
			loaded:     entry.loaded,
			loading:    entry.loading,
			err:        entry.err,
			seq:        entry.seq,
			newsLoaded: nst.loaded,
			newsCount:  len(nst.items),
			finKind:    a.stockDetail.finKind,
			finPeriod:  a.stockDetail.finPeriod,
			expEPS:     a.stockDetail.expEPS,
			expDiv:     a.stockDetail.expDiv,
			expFin:     a.stockDetail.expFin,
			expSeason:  a.stockDetail.expSeason,
			expTech:    a.stockDetail.expTech,
			expRating:  a.stockDetail.expRating,
			expOpt:     a.stockDetail.expOpt,
			expTopics:  a.stockDetail.expTopics,
			expDesc:    a.stockDetail.expDesc,
		}
	}, func() {
		sym := a.symbol
		if !a.stockDetailAvailable(sym) {
			return
		}
		a.resetStockDetailExpansions(sym)

		langCode := a.stockDetailLang()
		entry := a.stockDetail.entries[stockDetailCacheKey(sym, langCode)]
		if !entry.loaded && !entry.loading && !entry.unsupported && entry.err == "" {
			a.askStockDetail(sym, false)
			entry = a.stockDetail.entries[stockDetailCacheKey(sym, langCode)]
		}
		k := themePalette(t.Dark)
		now := a.stockDetailNow()

		ui.Column().Key("watch-stock-detail").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(4, 14, 16, 14), mygostyle.Gap(12)).Children(func() {
			if entry.loading && !entry.hasDetail && !entry.hasAnalytics {
				ui.Text(lang.T("正在加载基本面与分析数据…")).Style(mygostyle.FontSize(12), mygostyle.TextColor(k.muted), mygostyle.Width(mygostyle.Fill))
				return
			}
			if entry.err != "" && !entry.hasDetail && !entry.hasAnalytics {
				ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(8)).Children(func() {
					ui.Text(lang.F("基本面暂不可用：%s", entry.err)).Style(mygostyle.FontSize(12), mygostyle.TextColor(k.down), mygostyle.Width(mygostyle.Fill))
					detailPillButton("stock-detail-retry", lang.T("重试"), k, func() {
						a.askStockDetail(sym, true)
						a.publishUI()
					})
				})
				return
			}

			a.renderStockDetailBody(sym, entry, k, now)
		})
	})
}

func (a *application) renderStockDetailBody(sym string, entry stockDetailEntry, k palette, now time.Time) {
	d := entry.detail
	an := entry.analytics

	// 1. Company & sector subtitle (only when detail profile provides metadata).
	if entry.hasDetail && d.Profile != nil {
		var metaParts []string
		if d.Profile.CompanyName != "" && d.Profile.CompanyName != d.Profile.Name {
			metaParts = append(metaParts, d.Profile.CompanyName)
		} else if d.Profile.Name != "" {
			metaParts = append(metaParts, d.Profile.Name)
		}
		if d.Profile.Exchange != "" {
			metaParts = append(metaParts, d.Profile.Exchange)
		}
		var sectorParts []string
		if d.Profile.Sector != "" {
			sectorParts = append(sectorParts, d.Profile.Sector)
		}
		if d.Profile.Industry != "" && d.Profile.Industry != d.Profile.Sector {
			sectorParts = append(sectorParts, d.Profile.Industry)
		}
		if len(metaParts) > 0 || len(sectorParts) > 0 {
			ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(2)).Children(func() {
				if len(metaParts) > 0 {
					ui.Text(strings.Join(metaParts, " · ")).Style(mygostyle.FontSize(11.5), mygostyle.TextColor(k.muted), mygostyle.Width(mygostyle.Fill))
				}
				if len(sectorParts) > 0 {
					ui.Text(strings.Join(sectorParts, " · ")).Style(mygostyle.FontSize(11), mygostyle.TextColor(k.muted), mygostyle.Width(mygostyle.Fill))
				}
			})
		}
	}

	// 2. Volume vs 30D average volume.
	latestVol := an.LatestVolume
	if latestVol <= 0 && a.interval == "1d" {
		if bars := a.live(); len(bars) > 0 && bars[len(bars)-1].V > 0 {
			latestVol = bars[len(bars)-1].V
		}
	}
	if latestVol > 0 || an.AvgVolume30D > 0 {
		ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(5)).Children(func() {
			ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Justify(mygostyle.SpaceBetween), mygostyle.Gap(8)).Children(func() {
				ui.Column().Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.Gap(2)).Children(func() {
					ui.Text(lang.T("成交量")).Style(mygostyle.FontSize(11), mygostyle.TextColor(k.muted))
					ui.Text(stockFormatCompact(latestVol, 2)).Style(mygostyle.FontSize(13), mygostyle.FontWeight(600), mygostyle.FontFeatures("tnum"), mygostyle.TextColor(k.text))
				})
				ui.Column().Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.Align(mygostyle.End), mygostyle.Gap(2)).Children(func() {
					ui.Text(lang.T("平均交易量 (30天)")).Style(mygostyle.FontSize(11), mygostyle.TextColor(k.muted))
					ui.Text(stockFormatCompact(an.AvgVolume30D, 2)).Style(mygostyle.FontSize(13), mygostyle.FontWeight(600), mygostyle.FontFeatures("tnum"), mygostyle.TextColor(k.text))
				})
			})
			detailChartBox("stock-vol-compare", "", 6, func(p *ui.Painter, r ui.Rect) {
				drawVolumeCompareBar(p, r, k, latestVol, an.AvgVolume30D)
			})
		})
	}

	// 3. Highlighted news card (passively uses cached News or Hub Topics; clicking More opens News tab on demand).
	var newsTitle, newsMeta, newsOpenURL string
	nst := a.hubNews[sym+"|"+a.newsLang()]
	if len(nst.items) > 0 {
		first := nst.items[0]
		newsTitle = newsDisplayTitle(first)
		if newsTitle != "" {
			newsMeta = lang.T("新闻") + " · " + formatNewsTime(first.PublishedAt, now)
			newsOpenURL = localizeNewsURL(first.URL, a.newsLang())
		}
	} else if entry.hasDetail && len(d.Topics) > 0 && a.newsAvailable(sym) {
		tp := d.Topics[0]
		newsTitle = strings.TrimSpace(tp.Title)
		if newsTitle == "" {
			newsTitle = strings.TrimSpace(tp.Description)
		}
		if newsTitle != "" {
			newsMeta = lang.T("新闻")
			if tp.PublishedAt > 0 {
				newsMeta += " · " + formatNewsTime(tp.PublishedAt, now)
			}
			newsOpenURL = localizeNewsURL(tp.URL, a.newsLang())
		}
	}
	if newsTitle != "" {
		card := ui.Column().Key("stock-news-highlight").Style(
			mygostyle.Width(mygostyle.Fill),
			mygostyle.Background(k.accent.Alpha(0.11)),
			mygostyle.Radius(8),
			mygostyle.Padding(10, 12, 10, 12),
			mygostyle.Gap(4),
		)
		card.Children(func() {
			ui.Text(newsMeta).Style(mygostyle.FontSize(11), mygostyle.FontWeight(600), mygostyle.TextColor(k.accent))
			titleBtn := ui.ButtonBase().Key("stock-news-headline").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Cursor(mygostyle.CursorPointer)).Label(newsTitle)
			titleBtn.Children(func() {
				ui.Text(newsTitle).Style(mygostyle.FontSize(12.5), mygostyle.FontWeight(500), mygostyle.LineHeight(1.35), mygostyle.MaxLines(2), mygostyle.TextColor(k.text), mygostyle.Width(mygostyle.Fill))
			})
			if newsOpenURL != "" {
				titleBtn.OnClick(func() { _ = a.openExternal(newsOpenURL) })
			}
			if a.newsAvailable(sym) {
				moreBtn := ui.ButtonBase().Key("stock-news-more").Style(mygostyle.Padding(2, 0, 0, 0), mygostyle.Cursor(mygostyle.CursorPointer)).Label(lang.T("更多事件 ›"))
				moreBtn.Children(func() {
					ui.Text(lang.T("更多事件 ›")).Style(mygostyle.FontSize(11.5), mygostyle.FontWeight(500), mygostyle.TextColor(k.accent))
				}).OnClick(func() {
					a.detailTab = detailTabNews
					a.askNews(sym, false)
					a.publishUI()
				})
			}
		})
	}

	// 4. Key Stats.
	a.renderKeyStatsSection(d, an, k, now)

	// 5. EPS Chart.
	if entry.hasDetail && d.Earnings != nil && len(d.Earnings.Points) > 0 {
		a.renderEPSSection(d.Earnings, k, now)
	}

	// 6. Dividends Donut & Summary.
	if entry.hasDetail && d.Dividends != nil && (d.Dividends.PayoutRatioTTM != nil || d.Dividends.YieldTTM != nil || d.Dividends.LatestAmount != nil || len(d.Dividends.History) > 0) {
		a.renderDividendsSection(d.Dividends, k)
	}

	// 7. Financials Statements & Chart.
	if entry.hasDetail && d.Financials != nil {
		a.renderFinancialsSection(d.Financials, k)
	}

	// 8. Performance Grid.
	if len(an.Performance) > 0 {
		a.renderPerformanceSection(an.Performance, k)
	}

	// 9. Seasonality.
	if len(an.Seasonality) > 0 {
		a.renderSeasonalitySection(an.Seasonality, k)
	}

	// 10. Technicals Gauge.
	if an.Technicals.Buy+an.Technicals.Neutral+an.Technicals.Sell > 0 {
		a.renderTechnicalsSection(an.Technicals, k)
	}

	// 11. Analyst Ratings.
	if entry.hasDetail && d.Ratings != nil {
		var dailyClose float64
		if len(entry.dailyBars) > 0 {
			dailyClose = entry.dailyBars[len(entry.dailyBars)-1].C
		}
		a.renderAnalystRatingsSection(sym, d.Ratings, dailyClose, k)
	}

	// 12. US Options Statistics.
	if entry.hasDetail && d.Options != nil && (len(d.Options.ByExpiry) > 0 || d.Options.TotalCallVolume+d.Options.TotalPutVolume+d.Options.TotalCallOpenInterest+d.Options.TotalPutOpenInterest > 0) {
		a.renderOptionsSection(d.Options, k)
	}

	// 13. Community Topics.
	if entry.hasDetail && len(d.Topics) > 0 {
		a.renderTopicsSection(d.Topics, k, now)
	}

	// 14. Company Profile.
	if entry.hasDetail && d.Profile != nil {
		a.renderProfileSection(d.Profile, k)
	}

	// Legacy Hub notice when connected Hub does not expose /v1/stock-detail.
	if entry.hasDetail && d.LegacyHubFallback {
		ui.Text(lang.T("基本面数据仅展示基础行情摘要（远端 Hub 暂未升级扩展接口）")).Style(
			mygostyle.FontSize(11),
			mygostyle.TextColor(k.muted),
			mygostyle.Width(mygostyle.Fill),
		)
	}
}

func (a *application) renderKeyStatsSection(d market.StockDetail, an StockAnalytics, k palette, now time.Time) {
	type kvRow struct {
		label string
		val   string
	}
	var rows []kvRow
	if d.Stats != nil {
		s := d.Stats
		if s.NextEarningsDate != "" {
			txt := s.NextEarningsDate
			if days, ok := DaysUntilDate(s.NextEarningsDate, now); ok {
				if days == 0 {
					txt = lang.T("今日")
				} else {
					txt = lang.F("%d天后", days)
				}
			}
			rows = append(rows, kvRow{lang.T("下一份财报"), txt})
		}
		if s.MarketCap != nil && stockFinite(*s.MarketCap) && *s.MarketCap > 0 {
			rows = append(rows, kvRow{lang.T("市值"), stockFormatCompact(*s.MarketCap, 2)})
		}
		if s.DividendYieldTTM != nil && stockFinite(*s.DividendYieldTTM) {
			rows = append(rows, kvRow{lang.T("股息收益率（指定）"), fmt.Sprintf("%.2f%%", *s.DividendYieldTTM)})
		}
		if s.PETTM != nil && stockFinite(*s.PETTM) {
			rows = append(rows, kvRow{lang.T("市盈率(TTM)"), fmt.Sprintf("%.2f", *s.PETTM)})
		}
		if s.PB != nil && stockFinite(*s.PB) {
			rows = append(rows, kvRow{lang.T("市净率(PB)"), fmt.Sprintf("%.2f", *s.PB)})
		}
		if s.EPSTTM != nil && stockFinite(*s.EPSTTM) {
			rows = append(rows, kvRow{lang.T("基本每股收益(TTM)"), fmt.Sprintf("%.2f", *s.EPSTTM)})
		}
		if s.CirculatingShares > 0 {
			rows = append(rows, kvRow{lang.T("流通股"), stockFormatCompact(float64(s.CirculatingShares), 2)})
		} else if s.TotalShares > 0 {
			rows = append(rows, kvRow{lang.T("总股本"), stockFormatCompact(float64(s.TotalShares), 2)})
		}
		if s.TurnoverRate != nil && stockFinite(*s.TurnoverRate) {
			rows = append(rows, kvRow{lang.T("换手率"), fmt.Sprintf("%.2f%%", *s.TurnoverRate)})
		}
	}
	if an.Beta1Y != nil && stockFinite(*an.Beta1Y) {
		rows = append(rows, kvRow{"Beta (1Y)", fmt.Sprintf("%.2f", *an.Beta1Y)})
	}
	if len(rows) == 0 {
		return
	}
	detailDivider(k)
	ui.Column().Key("stock-key-stats").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(6)).Children(func() {
		detailSectionHeader(lang.T("关键统计"), k)
		for _, r := range rows {
			detailRow(r.label, r.val, k.text, k)
		}
	})
}

func (a *application) renderEPSSection(earn *market.StockEarningsInfo, k palette, now time.Time) {
	detailDivider(k)
	ui.Column().Key("stock-eps").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(8)).Children(func() {
		ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Justify(mygostyle.SpaceBetween), mygostyle.Align(mygostyle.Center)).Children(func() {
			detailSectionHeader("EPS", k)
			if days, ok := DaysUntilDate(earn.NextDate, now); ok {
				ui.Box().Style(
					mygostyle.Padding(2, 7, 2, 7),
					mygostyle.Radius(5),
					mygostyle.BorderColor(k.line),
					mygostyle.BorderWidth(1, 1, 1, 1),
				).Children(func() {
					ui.Text(fmt.Sprintf("%d", days)).Style(mygostyle.FontSize(11), mygostyle.FontWeight(600), mygostyle.FontFeatures("tnum"), mygostyle.TextColor(k.text))
				})
			}
		})

		detailChartBox("stock-eps-chart", "", 152, func(p *ui.Painter, r ui.Rect) {
			drawEPSChart(p, r, k, earn.Points)
		})

		ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Justify(mygostyle.Center), mygostyle.Gap(16)).Children(func() {
			detailLegendDot(k.up, false, lang.T("公布值"), k)
			detailLegendDot(k.muted, true, lang.T("预估"), k)
		})

		toggleText := lang.T("更多信息")
		if a.stockDetail.expEPS {
			toggleText = lang.T("收起")
		}
		ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Justify(mygostyle.Center)).Children(func() {
			detailPillButton("stock-eps-more", toggleText, k, func() {
				a.stockDetail.expEPS = !a.stockDetail.expEPS
				a.publishUI()
			})
		})

		if a.stockDetail.expEPS {
			ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(4), mygostyle.Padding(4, 0, 0, 0)).Children(func() {
				for _, pt := range earn.Points {
					actualStr := lang.T("待公布")
					if pt.Actual != nil && stockFinite(*pt.Actual) {
						actualStr = fmt.Sprintf("%.2f", *pt.Actual)
					}
					estStr := "—"
					if pt.Estimate != nil && stockFinite(*pt.Estimate) {
						estStr = fmt.Sprintf("%.2f", *pt.Estimate)
					}
					detailRow(pt.Label, fmt.Sprintf("%s / %s", actualStr, estStr), k.text, k)
				}
			})
		}
	})
}

func (a *application) renderDividendsSection(div *market.StockDividendInfo, k palette) {
	detailDivider(k)
	ui.Column().Key("stock-dividends").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(8)).Children(func() {
		detailSectionHeader(lang.T("股利"), k)

		if div.PayoutRatioTTM != nil && stockFinite(*div.PayoutRatioTTM) {
			detailChartBox("stock-div-donut", fmt.Sprintf("%.2f%%", *div.PayoutRatioTTM), 126, func(p *ui.Painter, r ui.Rect) {
				drawDividendDonut(p, r, k, *div.PayoutRatioTTM)
			})
			ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Justify(mygostyle.Center), mygostyle.Gap(16)).Children(func() {
				detailLegendDot(k.muted, false, lang.T("留存收益"), k)
				detailLegendDot(k.up, false, lang.T("派息率(TTM)"), k)
			})
		}

		if div.YieldTTM != nil && stockFinite(*div.YieldTTM) {
			detailRow(lang.T("股息收益率TTM"), fmt.Sprintf("%.2f%%", *div.YieldTTM), k.text, k)
		}
		if div.LatestAmount != nil && stockFinite(*div.LatestAmount) {
			amt := fmt.Sprintf("%.2f", *div.LatestAmount)
			if div.Currency != "" {
				amt += " " + div.Currency
			}
			detailRow(lang.T("最新股息金额"), amt, k.text, k)
		}
		if div.LastExDate != "" {
			detailRow(lang.T("最后除息日"), div.LastExDate, k.text, k)
		}
		if div.LastPayDate != "" {
			detailRow(lang.T("最后付款日期"), div.LastPayDate, k.text, k)
		}

		if len(div.History) > 0 {
			toggleText := lang.T("更多信息")
			if a.stockDetail.expDiv {
				toggleText = lang.T("收起")
			}
			ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Justify(mygostyle.Center)).Children(func() {
				detailPillButton("stock-div-more", toggleText, k, func() {
					a.stockDetail.expDiv = !a.stockDetail.expDiv
					a.publishUI()
				})
			})
			if a.stockDetail.expDiv {
				n := min(6, len(div.History))
				ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(4), mygostyle.Padding(4, 0, 0, 0)).Children(func() {
					for _, h := range div.History[:n] {
						lbl := h.ExDate
						if lbl == "" {
							lbl = h.Desc
						}
						amt := "—"
						if h.Amount != nil && stockFinite(*h.Amount) {
							amt = fmt.Sprintf("%.3g %s", *h.Amount, h.Currency)
						} else if h.Desc != "" {
							amt = h.Desc
						}
						detailRow(lbl, strings.TrimSpace(amt), k.text, k)
					}
				})
			}
		}
	})
}

func (a *application) renderFinancialsSection(fin *market.StockFinancialsInfo, k palette) {
	hasAnnual := len(fin.Annual.Income) > 0 || len(fin.Annual.Balance) > 0 || len(fin.Annual.CashFlow) > 0
	hasQuarter := len(fin.Quarterly.Income) > 0 || len(fin.Quarterly.Balance) > 0 || len(fin.Quarterly.CashFlow) > 0
	if !hasAnnual && !hasQuarter {
		return
	}
	period := a.stockDetail.finPeriod
	if period == 0 && !hasAnnual && hasQuarter {
		period = 1
	} else if period == 1 && !hasQuarter && hasAnnual {
		period = 0
	}
	set := fin.Annual
	if period == 1 {
		set = fin.Quarterly
	}
	mode := a.stockDetail.finKind
	hasMode := func(m int) bool {
		switch m {
		case 1:
			return len(set.Balance) > 0
		case 2:
			return len(set.CashFlow) > 0
		default:
			return len(set.Income) > 0
		}
	}
	if !hasMode(mode) {
		for _, cand := range []int{0, 1, 2} {
			if hasMode(cand) {
				mode = cand
				break
			}
		}
	}

	detailDivider(k)
	ui.Column().Key("stock-financials").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(8)).Children(func() {
		ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Justify(mygostyle.SpaceBetween), mygostyle.Align(mygostyle.Center)).Children(func() {
			detailSectionHeader(lang.T("财务"), k)
			ui.Row().Style(mygostyle.Gap(10), mygostyle.Align(mygostyle.Center)).Children(func() {
				if hasAnnual {
					detailPeriodTab("stock-fin-annual", lang.T("年度"), period == 0, k, func() {
						a.stockDetail.finPeriod = 0
						a.publishUI()
					})
				}
				if hasQuarter {
					detailPeriodTab("stock-fin-quarter", lang.T("季度"), period == 1, k, func() {
						a.stockDetail.finPeriod = 1
						a.publishUI()
					})
				}
			})
		})

		ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Wrap(true), mygostyle.Gap(6)).Children(func() {
			stmts := []struct {
				kind  int
				key   string
				label string
				has   bool
			}{
				{0, "stock-fin-income", lang.T("损益表"), len(set.Income) > 0},
				{1, "stock-fin-balance", lang.T("资产负债表"), len(set.Balance) > 0},
				{2, "stock-fin-cashflow", lang.T("现金流量表"), len(set.CashFlow) > 0},
			}
			for _, st := range stmts {
				if !st.has {
					continue
				}
				active := mode == st.kind
				bg := k.chip
				col := k.muted
				weight := 400
				if active {
					bg = k.chosen
					col = k.text
					weight = 600
				}
				kind := st.kind
				btn := ui.ButtonBase().Key(st.key).Label(st.label).Style(
					mygostyle.Padding(3, 8, 3, 8),
					mygostyle.Radius(5),
					mygostyle.Background(bg),
					mygostyle.Cursor(mygostyle.CursorPointer),
					mygostyle.Hover(mygostyle.Background(k.hover)),
				)
				btn.Children(func() {
					ui.Text(st.label).Style(mygostyle.FontSize(11), mygostyle.FontWeight(weight), mygostyle.TextColor(col))
				}).OnClick(func() {
					a.stockDetail.finKind = kind
					a.publishUI()
				})
			}
		})

		detailChartBox("stock-fin-chart", "", 164, func(p *ui.Painter, r ui.Rect) {
			drawFinancialsChart(p, r, k, mode, set.Income, set.Balance, set.CashFlow)
		})

		ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Wrap(true), mygostyle.Justify(mygostyle.Center), mygostyle.Gap(12)).Children(func() {
			switch mode {
			case 1:
				detailLegendDot(k.accent, false, lang.T("总资产"), k)
				detailLegendDot(k.down, false, lang.T("总负债"), k)
				detailLegendDot(k.amber, false, lang.T("资产负债率 %"), k)
			case 2:
				detailLegendDot(k.accent, false, lang.T("经营现金流"), k)
				detailLegendDot(k.up, false, lang.T("自由现金流"), k)
			default:
				detailLegendDot(k.accent, false, lang.T("收入"), k)
				detailLegendDot(k.up, false, lang.T("净收入"), k)
				detailLegendDot(k.amber, false, lang.T("净利润率 %"), k)
			}
		})

		toggleText := lang.T("更多财务数据")
		if a.stockDetail.expFin {
			toggleText = lang.T("收起")
		}
		ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Justify(mygostyle.Center)).Children(func() {
			detailPillButton("stock-fin-more", toggleText, k, func() {
				a.stockDetail.expFin = !a.stockDetail.expFin
				a.publishUI()
			})
		})

		if a.stockDetail.expFin {
			ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(4), mygostyle.Padding(4, 0, 0, 0)).Children(func() {
				switch mode {
				case 1:
					for _, pt := range set.Balance {
						val := fmtPtrCompact(pt.Assets) + " / " + fmtPtrCompact(pt.Liabilities)
						if pt.DebtRatio != nil && stockFinite(*pt.DebtRatio) {
							val += fmt.Sprintf(" (%.1f%%)", *pt.DebtRatio)
						}
						detailRow(pt.Label, val, k.text, k)
					}
				case 2:
					for _, pt := range set.CashFlow {
						detailRow(pt.Label, fmtPtrCompact(pt.Operating)+" / "+fmtPtrCompact(pt.FreeCF), k.text, k)
					}
				default:
					for _, pt := range set.Income {
						val := fmtPtrCompact(pt.Revenue) + " / " + fmtPtrCompact(pt.NetIncome)
						if pt.NetMargin != nil && stockFinite(*pt.NetMargin) {
							val += fmt.Sprintf(" (%.1f%%)", *pt.NetMargin)
						}
						detailRow(pt.Label, val, k.text, k)
					}
				}
			})
		}
	})
}

func fmtPtrCompact(v *float64) string {
	if v == nil || !stockFinite(*v) {
		return "—"
	}
	return stockFormatCompact(*v, 2)
}

func (a *application) renderPerformanceSection(perf []StockPerfMetric, k palette) {
	detailDivider(k)
	ui.Column().Key("stock-performance").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(8)).Children(func() {
		detailSectionHeader(lang.T("表现"), k)
		for i := 0; i < len(perf); i += 3 {
			end := min(i+3, len(perf))
			row := perf[i:end]
			ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(6)).Children(func() {
				for _, m := range row {
					bg := k.chip
					valCol := k.muted
					valStr := "—"
					if m.Valid && stockFinite(m.ChangePct) {
						valStr = fmt.Sprintf("%+.2f%%", m.ChangePct)
						if m.ChangePct > 0 {
							bg = k.up.Alpha(0.16)
							valCol = k.up
						} else if m.ChangePct < 0 {
							bg = k.down.Alpha(0.16)
							valCol = k.down
						}
					}
					ui.Column().Style(
						mygostyle.Grow(1),
						mygostyle.MinWidth(0),
						mygostyle.Background(bg),
						mygostyle.Radius(7),
						mygostyle.Padding(8, 4, 8, 4),
						mygostyle.Align(mygostyle.Center),
						mygostyle.Gap(3),
					).Children(func() {
						ui.Text(valStr).Style(mygostyle.FontSize(12.5), mygostyle.FontWeight(600), mygostyle.FontFeatures("tnum"), mygostyle.TextColor(valCol), mygostyle.SingleLine(true))
						ui.Text(m.Label).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(k.muted), mygostyle.SingleLine(true))
					})
				}
			})
		}
	})
}

func (a *application) renderSeasonalitySection(series []SeasonalitySeries, k palette) {
	detailDivider(k)
	ui.Column().Key("stock-seasonality").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(8)).Children(func() {
		detailSectionHeader(lang.T("季节性"), k)
		detailChartBox("stock-season-chart", "", 138, func(p *ui.Painter, r ui.Rect) {
			drawSeasonalityChart(p, r, k, series)
		})
		cols := seasonalityColors(k)
		ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Wrap(true), mygostyle.Justify(mygostyle.Center), mygostyle.Gap(12)).Children(func() {
			for i, s := range series {
				detailLegendDot(cols[i%len(cols)], false, fmt.Sprintf("%d", s.Year), k)
			}
		})
		toggleText := lang.T("更多季节性")
		if a.stockDetail.expSeason {
			toggleText = lang.T("收起")
		}
		ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Justify(mygostyle.Center)).Children(func() {
			detailPillButton("stock-season-more", toggleText, k, func() {
				a.stockDetail.expSeason = !a.stockDetail.expSeason
				a.publishUI()
			})
		})
		if a.stockDetail.expSeason {
			ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(4)).Children(func() {
				for _, s := range series {
					if len(s.Points) == 0 {
						continue
					}
					lastRet := s.Points[len(s.Points)-1].ReturnPct
					col := k.text
					if lastRet > 0 {
						col = k.up
					} else if lastRet < 0 {
						col = k.down
					}
					detailRow(fmt.Sprintf("%d", s.Year), fmt.Sprintf("%+.2f%%", lastRet), col, k)
				}
			})
		}
	})
}

func (a *application) renderTechnicalsSection(tg TechnicalGauge, k palette) {
	detailDivider(k)
	verdictTxt, verdictCol := stockTechnicalVerdict(tg.Verdict, k)
	segCols := [5]mygostyle.Color{
		k.down,
		k.down.Alpha(0.58),
		k.muted.Alpha(0.45),
		k.accent.Alpha(0.58),
		k.accent,
	}
	ui.Column().Key("stock-technicals").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(6)).Children(func() {
		detailSectionHeader(lang.T("技术指标"), k)
		detailChartBox("stock-tech-gauge", verdictTxt, 118, func(p *ui.Painter, r ui.Rect) {
			drawGaugeChart(p, r, k, tg.Score, verdictTxt, segCols, verdictCol)
		})
		toggleText := lang.T("更多技术指标")
		if a.stockDetail.expTech {
			toggleText = lang.T("收起")
		}
		ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Justify(mygostyle.Center)).Children(func() {
			detailPillButton("stock-tech-more", toggleText, k, func() {
				a.stockDetail.expTech = !a.stockDetail.expTech
				a.publishUI()
			})
		})
		if a.stockDetail.expTech {
			ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Justify(mygostyle.SpaceBetween), mygostyle.Padding(4, 10, 0, 10)).Children(func() {
				detailRowMini(lang.T("卖出"), tg.Sell, k.down, k)
				detailRowMini(lang.T("中性"), tg.Neutral, k.muted, k)
				detailRowMini(lang.T("买入"), tg.Buy, k.accent, k)
			})
		}
	})
}

func stockTechnicalVerdict(v string, k palette) (string, mygostyle.Color) {
	switch v {
	case "strong_sell":
		return lang.T("强烈卖出"), k.down
	case "sell":
		return lang.T("卖出"), k.down
	case "buy":
		return lang.T("买入"), k.accent
	case "strong_buy":
		return lang.T("强烈买入"), k.accent
	default:
		return lang.T("中性"), k.muted
	}
}

func stockAnalystScoreAndLabel(r *market.StockAnalystRating, k palette) (float64, string, mygostyle.Color) {
	total := r.StrongBuy + r.Buy + r.Hold + r.Under + r.Sell
	var score float64
	if total > 0 {
		score = float64(r.StrongBuy*2+r.Buy-r.Under-r.Sell*2) / float64(total*2)
	} else {
		switch strings.ToLower(strings.TrimSpace(r.Recommend)) {
		case "strong_buy":
			score = 0.85
		case "buy":
			score = 0.50
		case "underperform", "under":
			score = -0.50
		case "sell", "strong_sell":
			score = -0.85
		}
	}
	switch strings.ToLower(strings.TrimSpace(r.Recommend)) {
	case "strong_buy":
		return score, lang.T("强烈买入"), k.up
	case "buy":
		return score, lang.T("买入"), k.up
	case "underperform", "under":
		return score, lang.T("减持"), k.amber
	case "sell", "strong_sell":
		return score, lang.T("卖出"), k.amber
	case "hold", "neutral":
		return score, lang.T("中性"), k.muted
	default:
		switch {
		case score >= 0.6:
			return score, lang.T("强烈买入"), k.up
		case score >= 0.2:
			return score, lang.T("买入"), k.up
		case score <= -0.6:
			return score, lang.T("卖出"), k.amber
		case score <= -0.2:
			return score, lang.T("减持"), k.amber
		default:
			return score, lang.T("中性"), k.muted
		}
	}
}

func (a *application) renderAnalystRatingsSection(sym string, r *market.StockAnalystRating, dailyClose float64, k palette) {
	detailDivider(k)
	score, verdict, verdictCol := stockAnalystScoreAndLabel(r, k)
	segCols := [5]mygostyle.Color{
		k.amber,
		k.amber.Alpha(0.58),
		k.muted.Alpha(0.45),
		k.up.Alpha(0.58),
		k.up,
	}
	ui.Column().Key("stock-ratings").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(6)).Children(func() {
		detailSectionHeader(lang.T("分析师评级"), k)
		detailChartBox("stock-ratings-gauge", verdict, 118, func(p *ui.Painter, rect ui.Rect) {
			drawGaugeChart(p, rect, k, score, verdict, segCols, verdictCol)
		})
		if r.TargetMean != nil && stockFinite(*r.TargetMean) && *r.TargetMean > 0 {
			ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Justify(mygostyle.SpaceBetween), mygostyle.Align(mygostyle.Center)).Children(func() {
				ui.Text(lang.T("1年价格目标")).Style(mygostyle.FontSize(12), mygostyle.TextColor(k.muted))
				ui.Row().Style(mygostyle.Gap(6), mygostyle.Align(mygostyle.Center)).Children(func() {
					ui.Text(fmt.Sprintf("%.2f", *r.TargetMean)).Style(mygostyle.FontSize(12.5), mygostyle.FontWeight(600), mygostyle.FontFeatures("tnum"), mygostyle.TextColor(k.text))
					type upside struct {
						text  string
						color mygostyle.Color
					}
					display := modelValue(a, func() upside {
						last := a.quotes[sym].Last
						if last <= 0 {
							last = dailyClose
						}
						if last <= 0 || !stockFinite(last) {
							return upside{}
						}
						pct := (*r.TargetMean/last - 1) * 100
						col := k.up
						if pct < 0 {
							col = k.down
						}
						return upside{fmt.Sprintf("(%+.2f%%)", pct), col}
					})
					ui.Show(func() bool { return display.Get().text != "" }, func() {
						ui.Text(func() string { return display.Get().text }).Style(mygostyle.FontSize(12), mygostyle.FontFeatures("tnum"),
							mygostyle.TextColor(func() mygostyle.Color { return display.Get().color }))
					})
				})
			})
		}

		toggleText := lang.T("查看预测")
		if a.stockDetail.expRating {
			toggleText = lang.T("收起")
		}
		ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Justify(mygostyle.Center)).Children(func() {
			detailPillButton("stock-ratings-more", toggleText, k, func() {
				a.stockDetail.expRating = !a.stockDetail.expRating
				a.publishUI()
			})
		})
		if a.stockDetail.expRating {
			ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(4)).Children(func() {
				if r.Total > 0 {
					ui.Text(lang.F("共 %d 位分析师", r.Total)).Style(mygostyle.FontSize(11), mygostyle.TextColor(k.muted))
				}
				if r.TargetLow != nil && stockFinite(*r.TargetLow) {
					detailRow(lang.T("最低目标"), fmt.Sprintf("%.2f", *r.TargetLow), k.text, k)
				}
				if r.TargetMean != nil && stockFinite(*r.TargetMean) {
					detailRow(lang.T("平均目标"), fmt.Sprintf("%.2f", *r.TargetMean), k.text, k)
				}
				if r.TargetHigh != nil && stockFinite(*r.TargetHigh) {
					detailRow(lang.T("最高目标"), fmt.Sprintf("%.2f", *r.TargetHigh), k.text, k)
				}
				if r.Total > 0 {
					detailRow(lang.T("强烈买入"), fmt.Sprintf("%d", r.StrongBuy), k.up, k)
					detailRow(lang.T("买入"), fmt.Sprintf("%d", r.Buy), k.up, k)
					detailRow(lang.T("中性"), fmt.Sprintf("%d", r.Hold), k.muted, k)
					detailRow(lang.T("减持"), fmt.Sprintf("%d", r.Under), k.amber, k)
					detailRow(lang.T("卖出"), fmt.Sprintf("%d", r.Sell), k.down, k)
				}
			})
		}
	})
}

func (a *application) renderOptionsSection(opt *market.StockOptionsSummary, k palette) {
	detailDivider(k)
	ui.Column().Key("stock-options").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(10)).Children(func() {
		if len(opt.ByExpiry) > 0 {
			detailSectionHeader(lang.T("按到期日划分的期权交易量"), k)
			detailChartBox("stock-opt-vol-chart", "", 150, func(p *ui.Painter, r ui.Rect) {
				drawOptionsBarChart(p, r, k, opt.ByExpiry, false)
			})
			ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Justify(mygostyle.Center), mygostyle.Gap(16)).Children(func() {
				detailLegendDot(k.accent, false, lang.T("看涨"), k)
				detailLegendDot(k.down, false, lang.T("看跌"), k)
			})

			detailSectionHeader(lang.T("到期日期权未平仓合约"), k)
			detailChartBox("stock-opt-oi-chart", "", 150, func(p *ui.Painter, r ui.Rect) {
				drawOptionsBarChart(p, r, k, opt.ByExpiry, true)
			})
			ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Justify(mygostyle.Center), mygostyle.Gap(16)).Children(func() {
				detailLegendDot(k.accent, false, lang.T("看涨"), k)
				detailLegendDot(k.down, false, lang.T("看跌"), k)
			})
		} else {
			detailSectionHeader(lang.T("按到期日划分的期权交易量"), k)
			if opt.NeedsOPRA {
				ui.Text(lang.T("需开通 OPRA 美股期权行情查看分到期日分布")).Style(mygostyle.FontSize(11), mygostyle.TextColor(k.muted), mygostyle.Width(mygostyle.Fill))
			}
		}

		toggleText := lang.T("更多关于选择权")
		if a.stockDetail.expOpt {
			toggleText = lang.T("收起")
		}
		ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Justify(mygostyle.Center)).Children(func() {
			detailPillButton("stock-opt-more", toggleText, k, func() {
				a.stockDetail.expOpt = !a.stockDetail.expOpt
				a.publishUI()
			})
		})
		if a.stockDetail.expOpt || len(opt.ByExpiry) == 0 {
			ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(4)).Children(func() {
				if opt.TotalCallVolume > 0 {
					detailRow(lang.T("看涨成交量"), stockFormatCompact(float64(opt.TotalCallVolume), 2), k.accent, k)
				}
				if opt.TotalPutVolume > 0 {
					detailRow(lang.T("看跌成交量"), stockFormatCompact(float64(opt.TotalPutVolume), 2), k.down, k)
				}
				if opt.PutCallVolumeRatio != nil && stockFinite(*opt.PutCallVolumeRatio) {
					detailRow(lang.T("看跌/看涨成交比"), fmt.Sprintf("%.2f", *opt.PutCallVolumeRatio), k.text, k)
				}
				if opt.PutCallOIRatio != nil && stockFinite(*opt.PutCallOIRatio) {
					detailRow(lang.T("看跌/看涨持仓比"), fmt.Sprintf("%.2f", *opt.PutCallOIRatio), k.text, k)
				}
			})
		}
	})
}

func (a *application) renderTopicsSection(topics []market.StockTopicItem, k palette, now time.Time) {
	detailDivider(k)
	ui.Column().Key("stock-topics").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(6)).Children(func() {
		btnLabel := lang.F("浏览社区帖子 (%d) ›", len(topics))
		btn := ui.ButtonBase().Key("stock-topics-toggle").Label(btnLabel).Style(
			mygostyle.Width(mygostyle.Fill),
			mygostyle.Background(k.chip),
			mygostyle.Radius(8),
			mygostyle.Padding(10, 12, 10, 12),
			mygostyle.Cursor(mygostyle.CursorPointer),
			mygostyle.Hover(mygostyle.Background(k.hover)),
		)
		btn.Children(func() {
			ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.SpaceBetween)).Children(func() {
				ui.Text(btnLabel).Style(mygostyle.FontSize(12.5), mygostyle.FontWeight(500), mygostyle.TextColor(k.text))
			})
		}).OnClick(func() {
			a.stockDetail.expTopics = !a.stockDetail.expTopics
			a.publishUI()
		})

		if a.stockDetail.expTopics {
			n := min(6, len(topics))
			for i, tp := range topics[:n] {
				title := strings.TrimSpace(tp.Title)
				if title == "" {
					title = strings.TrimSpace(tp.Description)
				}
				if title == "" {
					continue
				}
				urlStr := localizeNewsURL(tp.URL, a.newsLang())
				row := ui.Column().Key(fmt.Sprintf("stock-topic-%d", i)).Style(
					mygostyle.Width(mygostyle.Fill),
					mygostyle.Padding(8, 8, 8, 8),
					mygostyle.Radius(6),
					mygostyle.Gap(3),
					mygostyle.Cursor(mygostyle.CursorPointer),
					mygostyle.Hover(mygostyle.Background(k.hover)),
				)
				row.Children(func() {
					ui.Text(title).Style(mygostyle.FontSize(12), mygostyle.FontWeight(500), mygostyle.LineHeight(1.35), mygostyle.MaxLines(2), mygostyle.TextColor(k.text), mygostyle.Width(mygostyle.Fill))
					var meta []string
					if tp.PublishedAt > 0 {
						meta = append(meta, formatNewsTime(tp.PublishedAt, now))
					}
					if tp.LikesCount > 0 || tp.CommentsCount > 0 {
						meta = append(meta, fmt.Sprintf("%d · %d", tp.LikesCount, tp.CommentsCount))
					}
					if len(meta) > 0 {
						ui.Text(strings.Join(meta, " · ")).Style(mygostyle.FontSize(10.5), mygostyle.TextColor(k.muted))
					}
				})
				if urlStr != "" {
					row.OnClick(func() { _ = a.openExternal(urlStr) })
				}
			}
		}
	})
}

func (a *application) renderProfileSection(p *market.StockProfileInfo, k palette) {
	hasRows := p.Exchange != "" || p.Sector != "" || p.Industry != "" || p.Website != "" ||
		p.Employees > 0 || p.Founded != "" || p.ListingDate != "" || p.Address != ""
	if !hasRows && p.Description == "" {
		return
	}
	detailDivider(k)
	ui.Column().Key("stock-profile").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(6)).Children(func() {
		detailSectionHeader(lang.T("概览"), k)
		if p.Exchange != "" {
			detailRow(lang.T("交易所"), p.Exchange, k.text, k)
		}
		var sec []string
		if p.Sector != "" {
			sec = append(sec, p.Sector)
		}
		if p.Industry != "" && p.Industry != p.Sector {
			sec = append(sec, p.Industry)
		}
		if len(sec) > 0 {
			detailRow(lang.T("行业"), strings.Join(sec, " · "), k.text, k)
		}
		if p.Website != "" {
			rawURL := strings.TrimSpace(p.Website)
			openURL := rawURL
			if !strings.HasPrefix(openURL, "http://") && !strings.HasPrefix(openURL, "https://") {
				openURL = "https://" + openURL
			}
			dispURL := strings.TrimPrefix(strings.TrimPrefix(rawURL, "https://"), "http://")
			dispURL = strings.TrimSuffix(dispURL, "/")
			ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Justify(mygostyle.SpaceBetween), mygostyle.Gap(8)).Children(func() {
				ui.Text(lang.T("网站")).Style(mygostyle.FontSize(12), mygostyle.TextColor(k.muted), mygostyle.NoShrink(true))
				link := ui.ButtonBase().Key("stock-profile-website").Label(dispURL).Style(mygostyle.MinWidth(0), mygostyle.Cursor(mygostyle.CursorPointer))
				link.Children(func() {
					ui.Text(dispURL+" ↗").Style(mygostyle.FontSize(12), mygostyle.FontWeight(600), mygostyle.TextColor(k.accent), mygostyle.SingleLine(true))
				}).OnClick(func() {
					_ = a.openExternal(openURL)
				})
			})
		}
		if p.Employees > 0 {
			detailRow(lang.T("员工(FY)"), stockFormatCompact(float64(p.Employees), 0), k.text, k)
		}
		if p.Founded != "" {
			detailRow(lang.T("成立时间"), p.Founded, k.text, k)
		}
		if p.ListingDate != "" {
			detailRow(lang.T("上市日期"), p.ListingDate, k.text, k)
		}
		if p.Address != "" {
			detailRow(lang.T("总部地址"), p.Address, k.text, k)
		}
		if p.Description != "" {
			ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(6), mygostyle.Padding(4, 0, 0, 0)).Children(func() {
				descStyle := []mygostyle.Attr{
					mygostyle.FontSize(12),
					mygostyle.LineHeight(1.42),
					mygostyle.TextColor(k.muted),
					mygostyle.Width(mygostyle.Fill),
				}
				if !a.stockDetail.expDesc {
					descStyle = append(descStyle, mygostyle.MaxLines(4))
				}
				ui.Text(p.Description).Style(descStyle...)
				toggleText := lang.T("展开")
				if a.stockDetail.expDesc {
					toggleText = lang.T("收起")
				}
				ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Justify(mygostyle.Center)).Children(func() {
					detailPillButton("stock-desc-toggle", toggleText, k, func() {
						a.stockDetail.expDesc = !a.stockDetail.expDesc
						a.publishUI()
					})
				})
			})
		}
	})
}

func detailSectionHeader(title string, k palette) {
	ui.Text(title).Style(mygostyle.FontSize(14), mygostyle.FontWeight(700), mygostyle.TextColor(k.text))
}

func detailDivider(k palette) {
	ui.Box().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(1), mygostyle.Background(k.line))
}

func detailRow(labelTxt, valTxt string, valCol mygostyle.Color, k palette) {
	ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Justify(mygostyle.SpaceBetween), mygostyle.Align(mygostyle.Start), mygostyle.Gap(8)).Children(func() {
		ui.Text(labelTxt).Style(mygostyle.FontSize(12), mygostyle.TextColor(k.muted), mygostyle.MinWidth(0), mygostyle.Shrink(1))
		ui.Text(valTxt).Style(mygostyle.FontSize(12), mygostyle.FontWeight(600), mygostyle.FontFeatures("tnum"), mygostyle.TextColor(valCol), mygostyle.NoShrink(true))
	})
}

func detailRowMini(labelTxt string, count int, col mygostyle.Color, k palette) {
	ui.Column().Style(mygostyle.Align(mygostyle.Center), mygostyle.Gap(1)).Children(func() {
		ui.Text(fmt.Sprintf("%d", count)).Style(mygostyle.FontSize(13), mygostyle.FontWeight(600), mygostyle.FontFeatures("tnum"), mygostyle.TextColor(col))
		ui.Text(labelTxt).Style(mygostyle.FontSize(11), mygostyle.TextColor(k.muted))
	})
}

func detailPillButton(key, labelTxt string, k palette, onClick func()) {
	btn := ui.ButtonBase().Key(key).Label(labelTxt).Style(
		mygostyle.Padding(4, 14, 4, 14),
		mygostyle.Radius(999),
		mygostyle.Background(k.chip),
		mygostyle.Cursor(mygostyle.CursorPointer),
		mygostyle.Hover(mygostyle.Background(k.hover)),
	)
	btn.Children(func() {
		ui.Text(labelTxt).Style(mygostyle.FontSize(11.5), mygostyle.FontWeight(500), mygostyle.TextColor(k.text))
	}).OnClick(onClick)
}

func detailPeriodTab(key, labelTxt string, active bool, k palette, onClick func()) {
	col := k.muted
	weight := 400
	if active {
		col = k.accent
		weight = 600
	}
	btn := ui.ButtonBase().Key(key).Label(labelTxt).Style(
		mygostyle.Direction(mygostyle.Vertical),
		mygostyle.Gap(3),
		mygostyle.Padding(2, 2, 0, 2),
		mygostyle.Cursor(mygostyle.CursorPointer),
	)
	btn.Children(func() {
		ui.Text(labelTxt).Style(mygostyle.FontSize(12), mygostyle.FontWeight(weight), mygostyle.TextColor(col))
		bar := ui.Box().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(2))
		if active {
			bar.Style(mygostyle.Background(k.accent))
		}
	}).OnClick(onClick)
}

func detailLegendDot(col mygostyle.Color, hollow bool, labelTxt string, k palette) {
	ui.Row().Style(mygostyle.Align(mygostyle.Center), mygostyle.Gap(5)).Children(func() {
		dot := ui.Box().Style(mygostyle.Width(7), mygostyle.Height(7), mygostyle.Radius(999), mygostyle.NoShrink(true))
		if hollow {
			dot.Style(mygostyle.BorderColor(col), mygostyle.BorderWidth(1.5, 1.5, 1.5, 1.5))
		} else {
			dot.Style(mygostyle.Background(col))
		}
		ui.Text(labelTxt).Style(mygostyle.FontSize(11), mygostyle.TextColor(k.muted))
	})
}

func detailChartBox(key, labelTxt string, height float32, drawFn func(p *ui.Painter, r ui.Rect)) {
	b := ui.Box().Key(key).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(height)).Draw(drawFn)
	if labelTxt != "" {
		b.Label(labelTxt)
	}
}
