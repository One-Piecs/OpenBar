package market

import (
	"context"
	"errors"
	"math"
	"net/http"
	"net/url"
	"strings"
)

// ErrStockDetailUnsupported reports that the connected Longbridge Hub does not
// expose /v1/stock-detail or legacy /v1/static + /v1/calc-indexes fallback endpoints.
var ErrStockDetailUnsupported = errors.New("longbridge hub: stock detail unsupported")

// StockDetail holds normalized fundamental, earnings, dividend, financial,
// rating, options, and community topic data from Longbridge Hub.
type StockDetail struct {
	Symbol            string               `json:"symbol"`
	Market            string               `json:"market"`
	Language          string               `json:"language"`
	Cached            bool                 `json:"cached"`
	FetchedAt         int64                `json:"fetchedAt"`
	Sources           []string             `json:"sources"`
	LegacyHubFallback bool                 `json:"legacyHubFallback,omitempty"`
	Profile           *StockProfileInfo    `json:"profile,omitempty"`
	Stats             *StockKeyStats       `json:"stats,omitempty"`
	Dividends         *StockDividendInfo   `json:"dividends,omitempty"`
	Earnings          *StockEarningsInfo   `json:"earnings,omitempty"`
	Financials        *StockFinancialsInfo `json:"financials,omitempty"`
	Ratings           *StockAnalystRating  `json:"ratings,omitempty"`
	Options           *StockOptionsSummary `json:"options,omitempty"`
	Topics            []StockTopicItem     `json:"topics,omitempty"`
	Warnings          []string             `json:"warnings,omitempty"`
}

type StockProfileInfo struct {
	Name        string `json:"name,omitempty"`
	CompanyName string `json:"companyName,omitempty"`
	Exchange    string `json:"exchange,omitempty"`
	Currency    string `json:"currency,omitempty"`
	Sector      string `json:"sector,omitempty"`
	Industry    string `json:"industry,omitempty"`
	Website     string `json:"website,omitempty"`
	Employees   int64  `json:"employees,omitempty"`
	Founded     string `json:"founded,omitempty"`
	ListingDate string `json:"listingDate,omitempty"`
	Address     string `json:"address,omitempty"`
	Description string `json:"description,omitempty"`
	IconURL     string `json:"iconUrl,omitempty"`
}

type StockKeyStats struct {
	MarketCap          *float64 `json:"marketCap,omitempty"`
	PETTM              *float64 `json:"peTtm,omitempty"`
	PB                 *float64 `json:"pb,omitempty"`
	EPSTTM             *float64 `json:"epsTtm,omitempty"`
	EPS                *float64 `json:"eps,omitempty"`
	BPS                *float64 `json:"bps,omitempty"`
	DividendYieldTTM   *float64 `json:"dividendYieldTtm,omitempty"`
	DividendPerShare   *float64 `json:"dividendPerShare,omitempty"`
	PayoutRatioTTM     *float64 `json:"payoutRatioTtm,omitempty"`
	TotalShares        int64    `json:"totalShares,omitempty"`
	CirculatingShares  int64    `json:"circulatingShares,omitempty"`
	TurnoverRate       *float64 `json:"turnoverRate,omitempty"`
	VolumeRatio        *float64 `json:"volumeRatio,omitempty"`
	YTDChangeRate      *float64 `json:"ytdChangeRate,omitempty"`
	FiveDayChangeRate  *float64 `json:"fiveDayChangeRate,omitempty"`
	HalfYearChangeRate *float64 `json:"halfYearChangeRate,omitempty"`
	NextEarningsDate   string   `json:"nextEarningsDate,omitempty"`
	NextEarningsDesc   string   `json:"nextEarningsDesc,omitempty"`
}

type StockDividendInfo struct {
	YieldTTM       *float64               `json:"yieldTtm,omitempty"`
	PayoutRatioTTM *float64               `json:"payoutRatioTtm,omitempty"`
	LatestAmount   *float64               `json:"latestAmount,omitempty"`
	Currency       string                 `json:"currency,omitempty"`
	LastExDate     string                 `json:"lastExDate,omitempty"`
	LastPayDate    string                 `json:"lastPayDate,omitempty"`
	History        []StockDividendHistory `json:"history,omitempty"`
}

type StockDividendHistory struct {
	Desc        string   `json:"desc,omitempty"`
	Amount      *float64 `json:"amount,omitempty"`
	Currency    string   `json:"currency,omitempty"`
	ExDate      string   `json:"exDate,omitempty"`
	RecordDate  string   `json:"recordDate,omitempty"`
	PaymentDate string   `json:"paymentDate,omitempty"`
}

type StockEarningsInfo struct {
	NextDate string              `json:"nextDate,omitempty"`
	Period   string              `json:"period,omitempty"`
	Points   []StockEarningsItem `json:"points,omitempty"`
}

type StockEarningsItem struct {
	Label      string   `json:"label"`
	FiscalYear int32    `json:"fiscalYear,omitempty"`
	Actual     *float64 `json:"actual,omitempty"`
	Estimate   *float64 `json:"estimate,omitempty"`
	Released   bool     `json:"released"`
}

type StockFinancialsInfo struct {
	Currency  string                     `json:"currency,omitempty"`
	Annual    StockFinancialStatementSet `json:"annual"`
	Quarterly StockFinancialStatementSet `json:"quarterly"`
}

type StockFinancialStatementSet struct {
	Income   []StockIncomePoint   `json:"income,omitempty"`
	Balance  []StockBalancePoint  `json:"balance,omitempty"`
	CashFlow []StockCashFlowPoint `json:"cashFlow,omitempty"`
}

type StockIncomePoint struct {
	Label     string   `json:"label"`
	Revenue   *float64 `json:"revenue,omitempty"`
	NetIncome *float64 `json:"netIncome,omitempty"`
	NetMargin *float64 `json:"netMargin,omitempty"`
	EPS       *float64 `json:"eps,omitempty"`
}

type StockBalancePoint struct {
	Label       string   `json:"label"`
	Assets      *float64 `json:"assets,omitempty"`
	Liabilities *float64 `json:"liabilities,omitempty"`
	DebtRatio   *float64 `json:"debtRatio,omitempty"`
}

type StockCashFlowPoint struct {
	Label     string   `json:"label"`
	Operating *float64 `json:"operating,omitempty"`
	Investing *float64 `json:"investing,omitempty"`
	Financing *float64 `json:"financing,omitempty"`
	FreeCF    *float64 `json:"freeCf,omitempty"`
}

type StockAnalystRating struct {
	StrongBuy  int32    `json:"strongBuy"`
	Buy        int32    `json:"buy"`
	Hold       int32    `json:"hold"`
	Under      int32    `json:"under"`
	Sell       int32    `json:"sell"`
	Total      int32    `json:"total"`
	Recommend  string   `json:"recommend,omitempty"`
	TargetMean *float64 `json:"targetMean,omitempty"`
	TargetHigh *float64 `json:"targetHigh,omitempty"`
	TargetLow  *float64 `json:"targetLow,omitempty"`
	Currency   string   `json:"currency,omitempty"`
	UpdatedAt  string   `json:"updatedAt,omitempty"`
}

type StockOptionsSummary struct {
	TotalCallVolume       int64                  `json:"totalCallVolume,omitempty"`
	TotalPutVolume        int64                  `json:"totalPutVolume,omitempty"`
	TotalCallOpenInterest int64                  `json:"totalCallOpenInterest,omitempty"`
	TotalPutOpenInterest  int64                  `json:"totalPutOpenInterest,omitempty"`
	PutCallVolumeRatio    *float64               `json:"putCallVolumeRatio,omitempty"`
	PutCallOIRatio        *float64               `json:"putCallOiRatio,omitempty"`
	ByExpiry              []StockOptionExpiryRow `json:"byExpiry,omitempty"`
	NeedsOPRA             bool                   `json:"needsOpra,omitempty"`
}

type StockOptionExpiryRow struct {
	Expiry           string `json:"expiry"`
	CallVolume       int64  `json:"callVolume"`
	PutVolume        int64  `json:"putVolume"`
	CallOpenInterest int64  `json:"callOpenInterest"`
	PutOpenInterest  int64  `json:"putOpenInterest"`
}

type StockTopicItem struct {
	ID            string `json:"id"`
	Title         string `json:"title"`
	Description   string `json:"description,omitempty"`
	URL           string `json:"url"`
	PublishedAt   int64  `json:"publishedAt"`
	CommentsCount int32  `json:"commentsCount,omitempty"`
	LikesCount    int32  `json:"likesCount,omitempty"`
}

// StockDetail fetches normalized stock fundamentals and statistics from Longbridge Hub.
// When talking to an older remote Hub lacking /v1/stock-detail, it gracefully falls
// back to /v1/static and /v1/calc-indexes.
func (h Longbridge) StockDetail(ctx context.Context, id, lang string, refresh bool) (StockDetail, error) {
	hs, ok := hubSymbol(id)
	if !ok {
		return StockDetail{}, nil
	}
	q := url.Values{"symbol": {hs}}
	if lang != "" {
		q.Set("lang", lang)
	}
	if refresh {
		q.Set("refresh", "1")
	}
	var detail StockDetail
	err := h.get(ctx, "/v1/stock-detail", q, &detail)
	if err == nil {
		return detail, nil
	}
	var se hubStatusError
	if errors.As(err, &se) && (se.status == http.StatusNotFound || se.status == http.StatusNotImplemented) {
		return h.stockDetailLegacyFallback(ctx, id, hs, lang)
	}
	return StockDetail{}, err
}

func (h Longbridge) stockDetailLegacyFallback(ctx context.Context, id, hs, lang string) (StockDetail, error) {
	var staticResp struct {
		Items []struct {
			Symbol            string   `json:"symbol"`
			NameCn            string   `json:"nameCn"`
			NameEn            string   `json:"nameEn"`
			NameHk            string   `json:"nameHk"`
			Exchange          string   `json:"exchange"`
			Currency          string   `json:"currency"`
			TotalShares       int64    `json:"totalShares"`
			CirculatingShares int64    `json:"circulatingShares"`
			Eps               *float64 `json:"eps"`
			EpsTtm            *float64 `json:"epsTtm"`
			Bps               *float64 `json:"bps"`
			DividendYield     *float64 `json:"dividendYield"`
		} `json:"items"`
	}
	var calcResp struct {
		Items []struct {
			Symbol             string   `json:"symbol"`
			YtdChangeRate      *float64 `json:"ytdChangeRate"`
			TurnoverRate       *float64 `json:"turnoverRate"`
			TotalMarketValue   *float64 `json:"totalMarketValue"`
			VolumeRatio        *float64 `json:"volumeRatio"`
			PeTtmRatio         *float64 `json:"peTtmRatio"`
			PbRatio            *float64 `json:"pbRatio"`
			DividendRatioTtm   *float64 `json:"dividendRatioTtm"`
			FiveDayChangeRate  *float64 `json:"fiveDayChangeRate"`
			HalfYearChangeRate *float64 `json:"halfYearChangeRate"`
		} `json:"items"`
	}

	staticErr := h.get(ctx, "/v1/static", url.Values{"symbols": {hs}}, &staticResp)
	calcErr := h.get(ctx, "/v1/calc-indexes", url.Values{
		"symbols": {hs},
		"indexes": {"total_market_value,pe_ttm_ratio,pb_ratio,dividend_ratio_ttm,turnover_rate,volume_ratio,ytd_change_rate,five_day_change_rate,half_year_change_rate"},
	}, &calcResp)

	if staticErr != nil && calcErr != nil {
		var se1, se2 hubStatusError
		if errors.As(staticErr, &se1) && (se1.status == http.StatusNotFound || se1.status == http.StatusNotImplemented) &&
			errors.As(calcErr, &se2) && (se2.status == http.StatusNotFound || se2.status == http.StatusNotImplemented) {
			return StockDetail{}, ErrStockDetailUnsupported
		}
		return StockDetail{}, staticErr
	}

	out := StockDetail{
		Symbol:            hs,
		Market:            marketCodeFromSymbol(id),
		Language:          lang,
		Sources:           []string{"longbridge-legacy"},
		LegacyHubFallback: true,
	}
	profile := &StockProfileInfo{}
	stats := &StockKeyStats{}
	hasProfile := false
	hasStats := false

	if staticErr == nil && len(staticResp.Items) > 0 {
		s := staticResp.Items[0]
		profile.Name = pickFallbackName(lang, s.NameCn, s.NameHk, s.NameEn)
		profile.Exchange = strings.TrimSpace(s.Exchange)
		profile.Currency = strings.TrimSpace(s.Currency)
		hasProfile = profile.Name != "" || profile.Exchange != "" || profile.Currency != ""

		stats.TotalShares = s.TotalShares
		stats.CirculatingShares = s.CirculatingShares
		stats.EPS = s.Eps
		stats.EPSTTM = s.EpsTtm
		stats.BPS = s.Bps
		stats.DividendPerShare = s.DividendYield
		hasStats = true
	}

	if calcErr == nil && len(calcResp.Items) > 0 {
		c := calcResp.Items[0]
		stats.MarketCap = c.TotalMarketValue
		stats.PETTM = c.PeTtmRatio
		stats.PB = c.PbRatio
		stats.DividendYieldTTM = c.DividendRatioTtm
		stats.TurnoverRate = c.TurnoverRate
		stats.VolumeRatio = c.VolumeRatio
		stats.YTDChangeRate = c.YtdChangeRate
		stats.FiveDayChangeRate = c.FiveDayChangeRate
		stats.HalfYearChangeRate = c.HalfYearChangeRate
		hasStats = true
	}

	if stats.DividendPerShare != nil && stats.EPSTTM != nil && *stats.EPSTTM > 0 && *stats.DividendPerShare >= 0 {
		ratio := (*stats.DividendPerShare / *stats.EPSTTM) * 100
		if !math.IsNaN(ratio) && !math.IsInf(ratio, 0) {
			stats.PayoutRatioTTM = &ratio
		}
	}
	if stats.DividendYieldTTM != nil || stats.PayoutRatioTTM != nil {
		out.Dividends = &StockDividendInfo{
			YieldTTM:       stats.DividendYieldTTM,
			PayoutRatioTTM: stats.PayoutRatioTTM,
			LatestAmount:   stats.DividendPerShare,
			Currency:       profile.Currency,
		}
	}
	if hasProfile {
		out.Profile = profile
	}
	if hasStats {
		out.Stats = stats
	}
	return out, nil
}

func pickFallbackName(lang, cn, hk, en string) string {
	order := []string{cn, hk, en}
	switch {
	case strings.HasPrefix(strings.ToLower(lang), "en"):
		order = []string{en, cn, hk}
	case strings.EqualFold(lang, "zh-HK"):
		order = []string{hk, cn, en}
	}
	for _, s := range order {
		if t := strings.TrimSpace(s); t != "" {
			return t
		}
	}
	return ""
}

func marketCodeFromSymbol(id string) string {
	switch {
	case strings.HasPrefix(id, "US:"):
		return "US"
	case strings.HasPrefix(id, "HKEX:"):
		return "HK"
	case strings.HasPrefix(id, "SSE:"), strings.HasPrefix(id, "SZSE:"):
		return "CN"
	default:
		return ""
	}
}

// HasConfiguredOrActive reports whether a Longbridge Hub endpoint is already
// resolved/active or explicitly configured (manual URL/token, LocalURL override,
// or saved embedded OAuth credentials).
func (r *LongbridgeResolver) HasConfiguredOrActive() bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	active := r.active != nil
	cfg := r.cfg
	emb := r.embedded
	r.mu.Unlock()
	if active {
		return true
	}
	if strings.TrimSpace(cfg.ManualURL) != "" || strings.TrimSpace(cfg.ManualToken) != "" || strings.TrimSpace(cfg.LocalURL) != "" {
		return true
	}
	return cfg.EmbeddedEnabled && emb != nil && emb.HasSavedAuth()
}
