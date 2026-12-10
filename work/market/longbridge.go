package market

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	json "encoding/json/v2"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

// Longbridge routes listed equities through the local hub, manual config, or
// embedded hub, retaining the existing feed for errors and unsupported symbols or intervals.
type Longbridge struct {
	Base     string
	Token    string
	HTTP     *http.Client
	Fallback Feed
	Resolver *LongbridgeResolver
	// Session selects the US intraday session mode ("intraday" or "all"); empty keeps hub default.
	Session string
	// Adjust selects the chart price basis. Empty preserves the legacy default.
	Adjust string
	// VendorOHLCV is a chart-only policy: raw vendor snapshots own the series.
	VendorOHLCV bool
	freshSnapshot bool
	// Background reconciliation yields quota to user-initiated recovery.
	LowPriority bool
}

func normalizeHubBase(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if !strings.Contains(s, "://") {
		s = "http://" + s
	}
	return strings.TrimRight(s, "/")
}

func resolveLocalHubConfig() (base, token string) {
	base = normalizeHubBase(os.Getenv("OPENBAR_LONGBRIDGE_HUB_URL"))
	if base == "" {
		base = "http://127.0.0.1:44130"
	}
	envToken, tokenSet := os.LookupEnv("OPENBAR_LONGBRIDGE_HUB_TOKEN")
	token = strings.TrimSpace(envToken)
	if !tokenSet {
		if home, err := os.UserHomeDir(); err == nil {
			dir := filepath.Join(home, ".config", "longbridge-hub")
			for _, name := range []string{"hub.local.env", "hub.env"} {
				data, err := os.ReadFile(filepath.Join(dir, name))
				if err != nil {
					continue
				}
				for line := range strings.SplitSeq(string(data), "\n") {
					key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
					if ok && strings.TrimSpace(key) == "LB_HUB_API_TOKEN" {
						token = strings.Trim(strings.TrimSpace(value), "\"'")
						break
					}
				}
				break
			}
		}
	}
	return base, token
}

// NewLongbridge reads the local hub configuration without exposing its token.
func NewLongbridge(fallback Feed) Longbridge {
	return NewLongbridgeWithConfig(fallback, "", "")
}

// NewLongbridgeWithResolver routes through a priority resolver (local > manual > embedded).
func NewLongbridgeWithResolver(fallback Feed, resolver *LongbridgeResolver) Longbridge {
	return Longbridge{HTTP: &http.Client{Timeout: 8 * time.Second}, Fallback: fallback, Resolver: resolver}
}

// NewLongbridgeWithConfig configures a Longbridge Hub feed, preferring
// non-empty base and token over environment variables and local env files.
func NewLongbridgeWithConfig(fallback Feed, base, token string) Longbridge {
	localBase, localToken := resolveLocalHubConfig()
	base = normalizeHubBase(base)
	if base == "" {
		base = localBase
	}
	token = strings.TrimSpace(token)
	if token == "" {
		token = localToken
	}
	return Longbridge{Base: base, Token: token, HTTP: &http.Client{Timeout: 8 * time.Second}, Fallback: fallback}
}

func hubSymbol(id string) (string, bool) {
	in, ok := InstrumentOf(id)
	if !ok {
		return "", false
	}
	ex, code, _ := strings.Cut(id, ":")
	switch ex {
	case "US":
		return strings.ReplaceAll(code, "-", ".") + ".US", true
	case "SSE":
		return code + ".SH", true
	case "SZSE":
		return code + ".SZ", true
	case "HKEX":
		if !in.Index {
			code = strings.TrimLeft(code, "0")
		}
		if code != "" {
			return code + ".HK", true
		}
	}
	return "", false
}

// ErrNewsUnsupported reports that the connected Longbridge Hub does not expose /v1/news.
var ErrNewsUnsupported = errors.New("longbridge hub: news endpoint unsupported")

// NewsItem is a stock news article returned by Longbridge Hub.
type NewsItem struct {
	ID            string `json:"id"`
	Title         string `json:"title"`
	Description   string `json:"description,omitempty"`
	URL           string `json:"url"`
	PublishedAt   int64  `json:"publishedAt"`
	CommentsCount int32  `json:"commentsCount,omitempty"`
	LikesCount    int32  `json:"likesCount,omitempty"`
	SharesCount   int32  `json:"sharesCount,omitempty"`
}

// HubSupportsSymbol reports whether id maps to a Longbridge Hub US/HK/CN symbol.
func HubSupportsSymbol(id string) bool {
	_, ok := hubSymbol(id)
	return ok
}

var errHubUnverifiedCandles=errors.New("longbridge hub: candle recovery returned unverifiable data")

type hubStatusError struct {
	status int
	code string
	upstreamCode int
}

func (e hubStatusError) Error() string {
	return fmt.Sprintf("longbridge hub: HTTP %d", e.status)
}

func (h Longbridge) get(ctx context.Context, path string, q url.Values, out any) error {
	_,err:=h.getWithEndpoint(ctx,path,q,out)
	return err
}

func(h Longbridge)getWithEndpoint(ctx context.Context,path string,q url.Values,out any)(LongbridgeEndpoint,error){
	if path == "/v1/kline" || path == "/v1/kline/history" {
		if scope, ok := ctx.Value(historyEndpointKey{}).(*ChartEndpointScope); ok && !scope.Current() {
			return LongbridgeEndpoint{}, errHubResync
		}
	}
	ep, err := h.getResolved(ctx, path, q, out)
	if err == nil && (path == "/v1/kline" || path == "/v1/kline/history") {
		err = h.verifyHistoryEndpoint(ctx, ep)
	}
	return ep, err
}

func(h Longbridge)getResolved(ctx context.Context,path string,q url.Values,out any)(LongbridgeEndpoint,error){
	ep,err:=h.resolveEndpoint(ctx)
	if err!=nil{return ep,err}
	err=h.getOnce(ctx,ep.Base,ep.Token,path,q,out)
	if err==nil||ctx.Err()!=nil||h.Resolver==nil{return ep,err}
	var se hubStatusError
	if errors.As(err,&se)&&(se.status==http.StatusBadRequest||se.status==http.StatusNotFound||se.status==http.StatusNotImplemented||se.status==http.StatusTooManyRequests){return ep,err}
	// A fresh candle endpoint may report a scoped vendor failure while
	// the Hub remains healthy. Let its normal readiness TTL decide tier
	// changes instead of evicting a working quote/socket endpoint.
	if h.VendorOHLCV&&path=="/v1/kline"&&q.Get("fresh")=="1"&&errors.As(err,&se)&&se.status>=500{return ep,err}
	h.Resolver.ReportFailure(ep)
	ep2,err2:=h.Resolver.ResolveFresh(ctx,ep.Source)
	if err2!=nil{return ep,err}
	return ep2,h.getOnce(ctx,ep2.Base,ep2.Token,path,q,out)
}

func (h Longbridge) getOnce(ctx context.Context, base, token, path string, q url.Values, out any) error {
	rawURL := base + path
	if len(q) > 0 {
		rawURL += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	client := h.HTTP
	if client == nil {
		client = &http.Client{Timeout: 8 * time.Second}
	}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		var envelope struct{Error struct{Code string `json:"code"`; UpstreamCode int `json:"upstreamCode"`} `json:"error"`}
		_ = json.UnmarshalRead(io.LimitReader(res.Body,4096),&envelope)
		return hubStatusError{status:res.StatusCode,code:safeHubDiagnosticCode(envelope.Error.Code),upstreamCode:envelope.Error.UpstreamCode}
	}
	return json.UnmarshalRead(io.LimitReader(res.Body, 8<<20), out)
}

// LongbridgePackage describes an active quote package returned by /v1/meta.
type LongbridgePackage struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description"`
	StartAt     string `json:"startAt"`
	EndAt       string `json:"endAt"`
}

// LongbridgeMeta describes Longbridge Hub upstream status and market entitlements.
type LongbridgeMeta struct {
	Ready      bool                `json:"ready"`
	Status     string              `json:"status"`
	AuthMode   string              `json:"authMode"`
	Reason     string              `json:"reason"`
	MemberID   *int64              `json:"memberId"`
	QuoteLevel string              `json:"quoteLevel"`
	Packages   []LongbridgePackage `json:"packages"`
}

// LongbridgeMarketSupport summarizes one market's quote tier in Longbridge Hub.
type LongbridgeMarketSupport struct {
	Market    string
	Level     string
	Realtime  bool
	Supported bool
}

// LongbridgePackageMarket infers the market bucket from a Longbridge package key.
func LongbridgePackageMarket(key string) string {
	switch {
	case strings.HasPrefix(key, "US_"):
		return "US"
	case strings.HasPrefix(key, "HK_"):
		return "HK"
	case strings.HasPrefix(key, "CN_"), strings.HasPrefix(key, "SH_"), strings.HasPrefix(key, "SZ_"):
		return "CN"
	case strings.HasPrefix(key, "SG_"):
		return "SG"
	default:
		return ""
	}
}

func quoteLevelRank(level string) int {
	switch level {
	case "NBBO":
		return 5
	case "LV2":
		return 4
	case "LV1":
		return 3
	case "Delay":
		return 2
	case "LV0":
		return 1
	default:
		return 0
	}
}

// MarketLevels parses quoteLevel and packages into per-market entitlement summaries.
func (m LongbridgeMeta) MarketLevels() []LongbridgeMarketSupport {
	levels := map[string]string{}
	setBest := func(market, level string) {
		if market == "" || level == "" {
			return
		}
		if quoteLevelRank(level) > quoteLevelRank(levels[market]) {
			levels[market] = level
		}
	}

	for item := range strings.SplitSeq(m.QuoteLevel, ";") {
		code, rest, ok := strings.Cut(strings.TrimSpace(item), ":")
		if !ok {
			continue
		}
		code = strings.TrimSpace(code)
		parts := strings.Split(rest, "|")
		level := strings.TrimSpace(parts[len(parts)-1])
		var market string
		switch {
		case code == "USON":
			market = "US_OVERNIGHT"
		case strings.HasPrefix(code, "US"):
			market = "US"
		case strings.HasPrefix(code, "HK"):
			market = "HK"
		case strings.HasPrefix(code, "SH"), strings.HasPrefix(code, "SZ"), strings.HasPrefix(code, "CN"):
			market = "CN"
		case strings.HasPrefix(code, "SG"):
			market = "SG"
		}
		setBest(market, level)
	}

	for _, pkg := range m.Packages {
		mkt := LongbridgePackageMarket(pkg.Key)
		if mkt == "" || levels[mkt] != "" {
			continue
		}
		level := "LV1"
		for _, tok := range []string{"NBBO", "LV2", "LV1", "Delay"} {
			if strings.Contains(pkg.Name, tok) {
				level = tok
				break
			}
		}
		setBest(mkt, level)
	}

	if len(levels) == 0 {
		return nil
	}

	out := make([]LongbridgeMarketSupport, 0, 5)
	for _, market := range []string{"US", "US_OVERNIGHT", "HK", "CN"} {
		lvl := levels[market]
		supported := lvl != "" && lvl != "LV0"
		if lvl == "" {
			lvl = "LV0"
		}
		out = append(out, LongbridgeMarketSupport{
			Market:    market,
			Level:     lvl,
			Realtime:  quoteLevelRank(lvl) >= 3,
			Supported: supported,
		})
	}
	if lvl := levels["SG"]; lvl != "" && lvl != "LV0" {
		out = append(out, LongbridgeMarketSupport{
			Market:    "SG",
			Level:     lvl,
			Realtime:  quoteLevelRank(lvl) >= 3,
			Supported: true,
		})
	}
	return out
}

// ResolveMeta queries /v1/meta using the configured resolver or static base/token,
// returning both the resolved tier metadata and LongbridgeMeta.
func (h Longbridge) ResolveMeta(ctx context.Context) (LongbridgeEndpoint, error) {
	if h.Resolver != nil {
		return h.Resolver.ResolveFresh(ctx, LongbridgeSourceNone)
	}
	var meta LongbridgeMeta
	err := h.getOnce(ctx, h.Base, h.Token, "/v1/meta", nil, &meta)
	return LongbridgeEndpoint{Base: h.Base, Token: h.Token, Meta: meta}, err
}

// Meta queries Longbridge Hub's authenticated /v1/meta endpoint.
func (h Longbridge) Meta(ctx context.Context) (LongbridgeMeta, error) {
	if h.Resolver != nil {
		ep, err := h.Resolver.ResolveFresh(ctx, LongbridgeSourceNone)
		return ep.Meta, err
	}
	var meta LongbridgeMeta
	err := h.get(ctx, "/v1/meta", nil, &meta)
	return meta, err
}

// Check verifies that Longbridge Hub responds, accepts the token, and has a ready upstream.
func (h Longbridge) Check(ctx context.Context) error {
	meta, err := h.Meta(ctx)
	if err != nil {
		return err
	}
	if !meta.Ready {
		return fmt.Errorf("longbridge hub: %s", cmp.Or(meta.Reason, meta.Status, "not ready"))
	}
	return nil
}

type hubCandle struct {
	Time    int64   `json:"time"`
	Open    float64 `json:"open"`
	High    float64 `json:"high"`
	Low     float64 `json:"low"`
	Close   float64 `json:"close"`
	Volume  float64 `json:"volume"`
	Session string  `json:"session"`
	Revision int64 `json:"revision"`
	Quality string `json:"quality"`
	Ambiguous bool `json:"ambiguous"`
}

func validHubBar(b Bar)bool{
	if b.T<=0||b.O<=0||b.H<=0||b.L<=0||b.C<=0||b.V<0||b.L>min(b.O,b.C)||b.H<max(b.O,b.C){return false}
	for _,v:=range []float64{b.O,b.H,b.L,b.C,b.V}{
		if math.IsNaN(v)||math.IsInf(v,0){return false}
	}
	return true
}

func validNativeHubSession(session,mode string)bool{
	if mode==""{mode="intraday"}
	switch strings.ToLower(session){
	case "intraday":return true
	case "pre","post","overnight":return mode=="all"
	default:return false
	}
}

func (c hubCandle) bar(in Instrument, interval string) Bar {
	t := time.Unix(c.Time, 0).In(in.clock())
	if iv, ok := ParseInterval(interval); ok && !iv.Intraday() {
		t = periodStart(t, map[byte]int{'w': 102, 'M': 103}[iv.Unit]).Add(in.Opens)
		if in.Loc == nil {
			t = t.Add(9*time.Hour + 30*time.Minute)
		}
	}
	volume := c.Volume
	if strings.HasPrefix(in.ID, "SSE:") || strings.HasPrefix(in.ID, "SZSE:") {
		volume *= 100
	}
	return Bar{T: t.UnixMilli(), O: c.Open, H: c.High, L: c.Low, C: c.Close, V: volume, Session: c.Session}
}

// US intraday history and the native candle stream must use the same
// unadjusted basis. Keep the existing daily/higher history policy.
func (h Longbridge) adjustForPeriod(symbol,interval string) string {
	if h.Adjust!="" {return h.Adjust}
	if h.usSession(symbol,interval)!="" {return "none"}
	return "forward"
}

func (h Longbridge) usSession(symbol, interval string) string {
	if h.Session == "" || !IsUSStock(symbol) {
		return ""
	}
	if iv, ok := ParseInterval(interval); !ok || !iv.Intraday() {
		return ""
	}
	return h.Session
}

var hubPeriods = []string{"1m", "2m", "3m", "5m", "10m", "15m", "20m", "30m", "45m", "1h", "2h", "3h", "4h", "1d", "1w", "1M"}

var (
	hubNow                   = time.Now
	hubOvernightStartDelay   = 300 * time.Millisecond
	hubOvernightIdleCheck    = 15 * time.Second
	hubOvernightRolloverWait = 1500 * time.Millisecond
	hubOvernightPollOverride time.Duration
)

func isUSClosedFlatBar(symbol, interval string, b Bar) bool {
	if !IsUSStock(symbol) {
		return false
	}
	iv, ok := ParseInterval(interval)
	if !ok || !iv.Intraday() {
		return false
	}
	if b.V > 0 || b.O != b.H || b.H != b.L || b.L != b.C {
		return false
	}
	local := time.UnixMilli(b.T).In(newYork)
	if IsUSMaintenancePause(local) {
		return true
	}
	wd, h := local.Weekday(), local.Hour()
	return wd == time.Saturday || (wd == time.Friday && h >= 20) || (wd == time.Sunday && h < 20)
}

// FreshKlines bypasses the Hub's live/TTL caches for the newest page.
// It deliberately does not fall back to an unverifiable or different source.
func (h Longbridge) FreshKlines(ctx context.Context, symbol, interval string, limit int) ([]Bar, error) {
	h.freshSnapshot = true
	return h.hubKlines(ctx, symbol, interval, 0, limit)
}

func (h Longbridge) hubKlines(ctx context.Context, symbol, interval string, end int64, limit int) ([]Bar, error) {
	return h.hubKlinesDepth(withHistoryEndpoint(ctx), symbol, interval, end, limit, 0)
}

func (h Longbridge) hubKlinesDepth(ctx context.Context, symbol, interval string, end int64, limit, depth int) ([]Bar, error) {
	hs, ok := hubSymbol(symbol)
	if !ok {
		return nil, fmt.Errorf("unsupported market")
	}
	in, _ := InstrumentOf(symbol)
	if limit <= 0 {
		return []Bar{}, nil
	}
	if g, ok := calendarGrouping(interval, in.clock()); ok {
		return g.klines(ctx, hubOnly{h}, symbol, end, limit, 1000)
	}
	if !slices.Contains(hubPeriods, interval) {
		g, grouped, err := groupingOf(interval, hubPeriods, in.clock())
		if err != nil || !grouped {
			return nil, fmt.Errorf("unsupported interval")
		}
		if g.iv.Intraday() {
			// Build custom intraday intervals from minute bars so boundaries
			// follow the exchange session, including its midday break.
			var source []Bar
			want := (limit + 1) * int(g.iv.Ms()/60_000)
			for len(source) < want {
				count := min(1000, want-len(source))
				page, err := h.hubKlines(ctx, symbol, "1m", end, count)
				if err != nil {
					return nil, err
				}
				source = append(page, source...)
				if len(page) < count || len(page) == 0 {
					break
				}
				end = page[0].T - 1
			}
			if len(source) == 0 {
				return nil, nil
			}
			var bars []Bar
			if in.Loc == shanghai || in.Loc == hongKong {
				bars = in.group(source, in.starts(time.Duration(g.iv.Ms())*time.Millisecond, 1))
			} else {
				sessionStart := func(t int64) int64 {
					start := in.SessionStart(t)
					if t < start {
						start -= ((start - t + g.iv.Ms() - 1) / g.iv.Ms()) * g.iv.Ms()
					}
					return start
				}
				bars = groupBars(source, int(g.iv.Ms()/60_000), 60_000, sessionStart, source[0].T)
			}
			return bars[max(0, len(bars)-limit):], nil
		}
		return g.klines(ctx, hubOnly{h}, symbol, end, limit, 1000)
	}
	reqCount := min(limit, 1000)
	if end > 0 {
		reqCount = min(limit+1, 1000)
	}
	adjust := h.adjustForPeriod(symbol,interval)
	q := url.Values{"symbol": {hs}, "period": {interval}, "count": {strconv.Itoa(reqCount)}, "adjust": {adjust}}
	if h.LowPriority{q.Set("priority","low")}
	if s := h.usSession(symbol, interval); s != "" {
		q.Set("session", s)
	}
	path := "/v1/kline"
	if h.freshSnapshot && end == 0 {
		q.Set("fresh", "1")
	}
	if end > 0 {
		path = "/v1/kline/history"
		q.Set("mode", "offset")
		q.Set("forward", "false")
		// Hub's offset API takes exchange-local minute precision. Include the
		// containing minute and filter against the precise requested boundary.
		q.Set("datetime", time.UnixMilli(end).In(in.clock()).Format("2006-01-02T15:04:05"))
	}
	var response struct {
		Candles []hubCandle `json:"candles"`
		Fresh bool `json:"fresh"`
		Source string `json:"source"`
	}
	if err := h.get(ctx, path, q, &response); err != nil {
		return nil, err
	}
	if h.freshSnapshot && end == 0 && (!response.Fresh || response.Source != "upstream") {
		return nil, errHubUnverifiedCandles
	}
	bars := make([]Bar, 0, len(response.Candles))
	var earliestT int64
	filtered := 0
	for _, c := range response.Candles {
		b := c.bar(in, interval)
		if c.Ambiguous {return nil,fmt.Errorf("longbridge hub: ambiguous history row")}
		if c.Time <= 0 || !validHubBar(b) {
			return nil, fmt.Errorf("invalid longbridge candle")
		}
		if h.VendorOHLCV && !validNativeHubSession(b.Session,h.usSession(symbol,interval)){
			return nil,fmt.Errorf("invalid longbridge candle session")
		}
		if end == 0 || b.T <= end {
			if earliestT == 0 || b.T < earliestT {
				earliestT = b.T
			}
			if isUSClosedFlatBar(symbol, interval, b) {
				filtered++
				continue
			}
			bars = append(bars, b)
		}
	}
	if len(bars) == 0 && end == 0 {
		if filtered == 0 {
			return nil, fmt.Errorf("empty longbridge candles")
		}
		if limit <= 5 || earliestT == 0 || depth >= 2 {
			return []Bar{}, nil
		}
		return h.hubKlinesDepth(ctx, symbol, interval, earliestT-1, limit, depth+1)
	}
	slices.SortFunc(bars, func(a, b Bar) int {
		if a.T < b.T {
			return -1
		}
		if a.T > b.T {
			return 1
		}
		return 0
	})
	// OpenBar's Bar identity is the timestamp. Identical duplicates can
	// collapse, but conflicting session/OHLCV rows must never be silently
	// chosen by an unstable sort or overwritten in merge().
	n:=0
	for _,b:=range bars{
		if n>0&&bars[n-1].T==b.T{
			if bars[n-1]!=b{return nil,fmt.Errorf("conflicting longbridge candle timestamp")}
			continue
		}
		bars[n]=b
		n++
	}
	bars=bars[:n]
	// A full history page can include the candle just beyond end, or filtered
	// maintenance bars may shrink a page below limit. Fetch earlier bars up to
	// a bounded depth so callers do not mistake a partial page for the start.
	needOlder := len(response.Candles) == 1000 || (filtered > 0 && len(response.Candles) >= reqCount)
	if depth < 2 && needOlder && len(bars) < limit && earliestT > 0 {
		nextEnd := earliestT - 1
		if len(bars) > 0 && bars[0].T-1 < nextEnd {
			nextEnd = bars[0].T - 1
		}
		if end == 0 || nextEnd < end {
			older, err := h.hubKlinesDepth(ctx, symbol, interval, nextEnd, limit-len(bars), depth+1)
			if err != nil {
				return nil, err
			}
			if len(bars) == 0 {
				bars = older
			} else if len(older) > 0 && older[len(older)-1].T < bars[0].T {
				bars = append(older, bars...)
			}
		}
	}
	return bars[max(0, len(bars)-limit):], nil
}

type hubOnly struct{ Longbridge }

func (h hubOnly) Klines(ctx context.Context, symbol, interval string, end int64, limit int) ([]Bar, error) {
	return h.hubKlines(ctx, symbol, interval, end, limit)
}
func (h Longbridge) Klines(ctx context.Context, symbol, interval string, end int64, limit int) ([]Bar, error) {
	bars, err := h.hubKlines(ctx, symbol, interval, end, limit)
	if err == nil {
		return bars, nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return h.Fallback.Klines(ctx, symbol, interval, end, limit)
}

type hubQuote struct {
	Symbol     string    `json:"symbol"`
	Last       *float64  `json:"lastDone"`
	Prev       *float64  `json:"prevClose"`
	Time       int64     `json:"time"`
	Volume     int64     `json:"volume"`
	CurrentVol int64     `json:"currentVolume"`
	Turnover   *float64  `json:"turnover"`
	Pre        *hubQuote `json:"preMarketQuote"`
	Post       *hubQuote `json:"postMarketQuote"`
	Overnight  *hubQuote `json:"overnightQuote"`
	Session    string    `json:"tradeSession"`
}

func parseHubExtSession(name string) (Session, bool) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "pre":
		return SessionPre, true
	case "post":
		return SessionPost, true
	case "overnight":
		return SessionOvernight, true
	default:
		return SessionRegular, false
	}
}

func (q hubQuote) latest() (hubQuote, bool) {
	latest := q
	overnight := strings.EqualFold(q.Session, "overnight")
	for _, candidate := range []struct{quote *hubQuote;session string}{{q.Pre,"Pre"},{q.Post,"Post"},{q.Overnight,"Overnight"}} {
		extra:=candidate.quote
		if extra != nil && extra.Last != nil && extra.Time > latest.Time {
			latest = *extra
			latest.Session=candidate.session
			overnight = extra == q.Overnight
		}
	}
	return latest, overnight
}

func (q hubQuote) extended() (ExtQuote, bool) {
	bestTime := q.Time
	var best *hubQuote
	var session Session
	for _, c := range []struct {
		s Session
		q *hubQuote
	}{
		{SessionPre, q.Pre},
		{SessionPost, q.Post},
		{SessionOvernight, q.Overnight},
	} {
		if c.q != nil && c.q.Last != nil && *c.q.Last > 0 && c.q.Time > bestTime {
			bestTime = c.q.Time
			best = c.q
			session = c.s
		}
	}
	if best == nil {
		return ExtQuote{}, false
	}
	var base float64
	switch {
	case q.Last != nil && *q.Last > 0:
		base = *q.Last
	case best.Prev != nil && *best.Prev > 0:
		base = *best.Prev
	case q.Prev != nil && *q.Prev > 0:
		base = *q.Prev
	}
	if base <= 0 {
		return ExtQuote{}, false
	}
	return ExtQuote{Session: session, Price: *best.Last, Base: base, At: best.Time * 1000}, true
}

// Extended returns a US stock's latest pre-market, post-market, or overnight
// quote from Longbridge Hub, falling back to Fallback when the hub fails.
func (h Longbridge) Extended(ctx context.Context, id string) (ExtQuote, bool, error) {
	if !IsUSStock(id) {
		return ExtQuote{}, false, nil
	}
	hs, ok := hubSymbol(id)
	if !ok {
		return ExtQuote{}, false, nil
	}
	var r struct {
		Quotes []hubQuote `json:"quotes"`
	}
	err := h.get(ctx, "/v1/quote", url.Values{"symbols": {hs}}, &r)
	if err == nil {
		for _, q := range r.Quotes {
			if q.Symbol == hs {
				ext, ok := q.extended()
				return ext, ok, nil
			}
		}
		return ExtQuote{}, false, nil
	}
	if ctx.Err() != nil {
		return ExtQuote{}, false, ctx.Err()
	}
	type extFeed interface {
		Extended(context.Context, string) (ExtQuote, bool, error)
	}
	if f, ok := h.Fallback.(extFeed); ok {
		return f.Extended(ctx, id)
	}
	return ExtQuote{}, false, err
}

// News fetches news articles for id from Longbridge Hub in the requested language.
func (h Longbridge) News(ctx context.Context, id, lang string, refresh bool) ([]NewsItem, error) {
	hs, ok := hubSymbol(id)
	if !ok {
		return nil, nil
	}
	q := url.Values{"symbol": {hs}}
	if lang != "" {
		q.Set("lang", lang)
	}
	if refresh {
		q.Set("refresh", "1")
	}
	var r struct {
		Items []NewsItem `json:"items"`
	}
	if err := h.get(ctx, "/v1/news", q, &r); err != nil {
		var se hubStatusError
		if errors.As(err, &se) && (se.status == http.StatusNotFound || se.status == http.StatusNotImplemented) {
			return nil, ErrNewsUnsupported
		}
		return nil, err
	}
	return r.Items, nil
}

func (q hubQuote) ticker(id string) (Ticker, bool) {
	latest, _ := q.latest()
	if latest.Last == nil || *latest.Last <= 0 {
		return Ticker{}, false
	}
	t := Ticker{Symbol: id, Last: *latest.Last, ExchangeTime: latest.Time * 1000}
	if IsUSStock(id)&&latest.Time>0{
		t.HubSession=latest.Session
		if t.HubSession==""&&USSession(t.ExchangeTime)==SessionRegular{t.HubSession="Intraday"}
	}
	if q.Prev != nil && *q.Prev > 0 {
		t.Open = *q.Prev
	}
	if latest.Turnover != nil {
		t.QuoteVolume = *latest.Turnover
	}
	return t, true
}

// usQuoteDay is the trading date whose previous regular close is the
// comparison baseline. Overnight quotes belong to the following date.
func usQuoteDay(q hubQuote) string {
	latest, overnight := q.latest()
	if latest.Time <= 0 {
		return ""
	}
	at := time.Unix(latest.Time, 0).In(newYork)
	if overnight && at.Hour() >= 20 {
		at = at.AddDate(0, 0, 1)
	}
	return at.Format("2006-01-02")
}

func (h Longbridge) usPreviousClose(ctx context.Context, id, day string) (float64, bool) {
	if day == "" || !strings.HasPrefix(id, "US:") {
		return 0, false
	}
	bars, err := h.hubKlines(ctx, id, "1d", 0, 5)
	if err != nil {
		return 0, false
	}
	for i := len(bars) - 1; i >= 0; i-- {
		if bars[i].C > 0 && time.UnixMilli(bars[i].T).In(newYork).Format("2006-01-02") < day {
			return bars[i].C, true
		}
	}
	return 0, false
}
func (h Longbridge) Quotes(ctx context.Context, ids []string) ([]Ticker, error) {
	return h.quotes(ctx, ids, false)
}

// FreshQuotes requests an upstream quote snapshot rather than a cached quote.
// Old Hub deployments that serve a cache hit are not treated as fresh.
func (h Longbridge) FreshQuotes(ctx context.Context, ids []string) ([]Ticker, error) {
	return h.quotes(ctx, ids, true)
}

func (h Longbridge) quotes(ctx context.Context, ids []string, fresh bool) ([]Ticker, error) {
	var names []string
	bySymbol := map[string]string{}
	var missing []string
	for _, id := range ids {
		if s, ok := hubSymbol(id); ok {
			names = append(names, s)
			bySymbol[s] = id
		} else {
			missing = append(missing, id)
		}
	}
	var out []Ticker
	if len(names) > 0 {
		var days []string
		var r hubQuoteSnapshotResponse
		params := url.Values{"symbols": {strings.Join(names, ",")}}
		if fresh {
			params.Set("fresh", "1")
		}
		ep,err:=h.getWithEndpoint(ctx,"/v1/quote",params,&r)
		if err==nil&&!h.endpointCurrent(ep){err=errHubResync}
		if fresh {
			if err != nil {
				return nil, err
			}
			if !r.verifiedFresh() {
				return nil, fmt.Errorf("longbridge hub: quote recovery returned cached or unverifiable data")
			}
		}
		if err == nil {
			for _, q := range r.Quotes {
				if id, ok := bySymbol[q.Symbol]; ok {
					if t, ok := q.ticker(id); ok {
						if IsUSStock(id) {
							if ext, ok := q.extended(); ok {
								t.Ext = &ext
							}
							t.ExtKnown = true
						}
						out = append(out, t)
						days = append(days, usQuoteDay(q))
						delete(bySymbol, q.Symbol)
					}
				}
			}
		}
		refs:=h.referenceCache()
		var pending sync.WaitGroup
		for i:=range out{
			if !IsUSStock(out[i].Symbol){continue}
			out[i].Open=0
			if fresh{
				out[i].Open=h.referenceAt(ctx,refs,ep,out[i].Symbol,days[i],true)
				continue
			}
			pending.Go(func(){out[i].Open=h.referenceAt(ctx,refs,ep,out[i].Symbol,days[i],false)})
		}
		pending.Wait()
		if len(out)>0&&!h.endpointCurrent(ep){return nil,errHubResync}
		for _, s := range names {
			if id, ok := bySymbol[s]; ok {
				missing = append(missing, id)
				delete(bySymbol, s)
			}
		}
	}
	if fresh && len(missing) > 0 {
		return out, fmt.Errorf("longbridge hub: %d quote snapshots unavailable", len(missing))
	}
	if len(missing) > 0 && ctx.Err() == nil {
		type quoter interface {
			Quotes(context.Context, []string) ([]Ticker, error)
		}
		if f, ok := h.Fallback.(quoter); ok {
			got, err := f.Quotes(ctx, missing)
			out = append(out, got...)
			if err != nil && len(out) == 0 {
				return nil, err
			}
		}
	}
	if len(out) == 0 && len(ids) > 0 {
		return nil, fmt.Errorf("no quotes")
	}
	return out, nil
}
func (h Longbridge) Symbols(ctx context.Context, names ...string) ([]Symbol, error) {
	// The hub's static endpoint has no price tick. The existing feeds provide
	// exchange-specific precision, especially for Hong Kong's price bands.
	return h.Fallback.Symbols(ctx, names...)
}

// stream opens a dedicated subscription. The deadline applies only until the
// server supplies the first snapshot, since quiet markets need no updates.
func (h Longbridge) stream(ctx context.Context, request any, receive func([]byte) error, ready ...func()) error {
	ep,err:=h.resolveEndpoint(ctx)
	if err!=nil{return err}
	return h.streamAt(ctx,ep,request,receive,ready...)
}

func(h Longbridge)streamAt(ctx context.Context,ep LongbridgeEndpoint,request any,receive func([]byte)error,ready ...func())error{
	err:=h.streamOnce(ctx,ep.Base,ep.Token,request,receive,ready...)
	if err!=nil&&h.Resolver!=nil&&ctx.Err()==nil&&!errors.Is(err,errHubResync)&&!hubScopedStreamError(err){
		if h.VendorOHLCV{
			if _,probeErr:=probeHubMeta(ctx,h.HTTP,ep.Base,ep.Token,2*time.Second);probeErr==nil{return err}
		}
		h.Resolver.ReportFailure(ep)
	}
	return err
}

func (h Longbridge) streamOnce(ctx context.Context, base, token string, request any, receive func([]byte) error, ready ...func()) error {
	u, err := url.Parse(base)
	if err != nil {
		return err
	}
	if u.Scheme == "https" {
		u.Scheme = "wss"
	} else {
		u.Scheme = "ws"
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/v1/stream"
	query := u.Query()
	query.Set("protocol", "reliable-v1")
	u.RawQuery = query.Encode()
	hdr := http.Header{}
	if token != "" {
		hdr.Set("Authorization", "Bearer "+token)
	}
	dialctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	conn, _, err := websocket.Dial(dialctx, u.String(), &websocket.DialOptions{HTTPHeader: hdr, HTTPClient: h.HTTP})
	cancel()
	if err != nil {
		return err
	}
	defer conn.CloseNow()
	conn.SetReadLimit(4 << 20)
	if err = wsjson.Write(ctx, conn, request); err != nil {
		return err
	}
	readctx, stop := context.WithCancel(ctx)
	defer stop()
	timer := time.AfterFunc(12*time.Second, stop)
	defer timer.Stop()
	var wire hubWireState
	announced:=false
	for {
		_, msg, err := conn.Read(readctx)
		if err != nil {
			return err
		}
		var envelope hubWireEnvelope
		if err = json.Unmarshal(msg, &envelope); err != nil {
			return err
		}
		if err = wire.accept(envelope); err != nil {
			return err
		}
		if envelope.Type == "candlesticks_snapshot" || envelope.Type == "candlestick" || envelope.Type == "quote_snapshot" || envelope.Type == "quote" ||
			(wire.reliable && hubSubscriptionAcknowledged(request, envelope)) {
			// An accepted subscription is not a guarantee of fresh data, but
			// market silence is not a transport failure. Recovery runs separately.
			timer.Stop()
		}
		if envelope.Type == "error" {
			return hubStreamError{code:envelope.Code,message:envelope.Message}
		}
		if err = receive(msg); err != nil {
			return err
		}
		// Only an acknowledged subscription or a successfully decoded
		// data frame establishes readiness, not a TCP connection or ping.
		if !announced && (hubSubscriptionAcknowledged(request,envelope) ||
			envelope.Type=="candlesticks_snapshot"||envelope.Type=="candlestick"||
			envelope.Type=="quote_snapshot"||envelope.Type=="quote"){
			announced=true
			if len(ready)>0&&ready[0]!=nil{ready[0]()}
		}
	}
}

type usOvernightState struct {
	lastNativePush atomic.Int64
	mu             sync.Mutex
	curBar         Bar
	hasCurBar      bool
	curQuoteTime   int64
}

func isUSOvernightLiveWindow(t time.Time) bool {
	return IsUSOvernightTime(t)
}

// usExtendedBridgeSession identifies the active scheduled ETH window. The
// event's actual tradeSession must agree; wall clock alone is not a trade.
func usExtendedBridgeSession(t time.Time) string {
	if IsUSOvernightTime(t) {
		return "Overnight"
	}
	local := t.In(newYork)
	if local.Weekday() == time.Saturday || local.Weekday() == time.Sunday {
		return ""
	}
	switch USSession(t.UnixMilli()) {
	case SessionPre:
		return "Pre"
	case SessionPost:
		return "Post"
	}
	return ""
}

func hubOvernightPollInterval(interval string) time.Duration {
	if hubOvernightPollOverride > 0 {
		return hubOvernightPollOverride
	}
	switch interval {
	case "1m":
		return 4 * time.Second
	case "2m", "3m", "5m":
		return 6 * time.Second
	case "10m", "15m", "20m", "30m", "45m":
		return 12 * time.Second
	case "1h", "2h", "3h", "4h":
		return 22 * time.Second
	default:
		return 10 * time.Second
	}
}

func hubOvernightCacheWindowSec(interval string) int64 {
	switch interval {
	case "1m":
		return 4
	case "2m", "3m", "5m":
		return 6
	case "10m", "15m", "20m", "30m", "45m":
		return 11
	case "1h", "2h", "3h", "4h":
		return 21
	default:
		return 11
	}
}

func usOvernightBarStart(unixSec, ivMs int64) int64 {
	local := time.Unix(unixSec, 0).In(newYork)
	midnight := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, newYork)
	mins := max(1, int(ivMs/60_000))
	curMin := local.Hour()*60 + local.Minute()
	startMin := (curMin / mins) * mins
	return midnight.Add(time.Duration(startMin) * time.Minute).UnixMilli()
}

// runUSOvernightBridge covers all US extended sessions when the native
// candle stream is quiet, including pre/post and the quarantined overnight
// session. Quote-driven prices are provisional until kline reconciliation.
func (h Longbridge) runUSOvernightBridge(
	ctx context.Context,
	symbol, hs, interval string,
	iv Interval,
	state *usOvernightState,
	emit func(Bar, bool, int64),
) {
	timer := time.NewTimer(hubOvernightStartDelay)
	select {
	case <-ctx.Done():
		timer.Stop()
		return
	case <-timer.C:
	}

	emittedClosed := make(map[int64]Bar, 8)
	for ctx.Err() == nil {
		now := hubNow()
		if usExtendedBridgeSession(now) == "" || now.Unix()-state.lastNativePush.Load() < 10 {
			wait := time.NewTimer(hubOvernightIdleCheck)
			select {
			case <-ctx.Done():
				wait.Stop()
				return
			case <-wait.C:
			}
			continue
		}

		sessCtx, cancelSess := context.WithCancel(ctx)
		rolloverCh := make(chan struct{}, 1)
		signalRollover := func() {
			select {
			case rolloverCh <- struct{}{}:
			default:
			}
		}

		pollOnce := func() {
			pollStartSec := hubNow().Unix()
			bars, err := h.hubKlines(sessCtx, symbol, interval, 0, 3)
			if err != nil || len(bars) == 0 {
				return
			}
			nowMs := hubNow().UnixMilli()
			type closedItem struct {
				bar    Bar
				closed bool
			}
			var toEmit []closedItem
			last := bars[len(bars)-1]

			for _, b := range bars[:len(bars)-1] {
				if prev, seen := emittedClosed[b.T]; !seen || prev != b {
					emittedClosed[b.T] = b
					toEmit = append(toEmit, closedItem{bar: b, closed: true})
				}
			}
			if len(emittedClosed) > 8 {
				for ts := range emittedClosed {
					if ts < bars[0].T {
						delete(emittedClosed, ts)
					}
				}
			}

			state.mu.Lock()
			switch {
			case !state.hasCurBar || last.T > state.curBar.T:
				state.curBar = last
				state.hasCurBar = true
				state.curQuoteTime = 0
				toEmit = append(toEmit, closedItem{bar: last, closed: false})
			case last.T < state.curBar.T:
				// Poll caught the just-finished bucket slightly before the new bar opened upstream.
				toEmit = append(toEmit, closedItem{bar: last, closed: false})
			default:
				cur := state.curBar
				cur.O = last.O
				if last.H > cur.H {
					cur.H = last.H
				}
				if last.L < cur.L || cur.L == 0 {
					cur.L = last.L
				}
				if last.Session != "" {
					cur.Session = last.Session
				}
				cacheWin := hubOvernightCacheWindowSec(interval)
				if state.curQuoteTime > 0 && state.curQuoteTime >= pollStartSec-cacheWin {
					cur.V = max(last.V, cur.V)
				} else {
					cur.C = last.C
					cur.V = last.V
				}
				state.curBar = cur
				toEmit = append(toEmit, closedItem{bar: cur, closed: false})
			}
			state.mu.Unlock()

			for _, item := range toEmit {
				emit(item.bar, item.closed, nowMs)
			}
		}

		// Seed authoritative bar state before live quote pushes begin mutating curBar.
		pollOnce()

		var quoteWG sync.WaitGroup
		quoteWG.Go(func() {
			req := map[string]any{"action": "subscribe", "symbols": []string{hs}, "channels": []string{"quote"}}
			for sessCtx.Err() == nil {
				_ = h.stream(sessCtx, req, func(msg []byte) error {
					var v struct {
						Type string   `json:"type"`
						Data hubQuote `json:"data"`
					}
					if err := json.Unmarshal(msg, &v); err != nil {
						return err
					}
					if v.Type != "quote" && v.Type != "quote_snapshot" {
						return nil
					}
					nowT := hubNow()
					if usExtendedBridgeSession(nowT) == "" || nowT.Unix()-state.lastNativePush.Load() < 10 {
						return nil
					}
					var price float64
					var tickSec int64
					var curVol int64
					hasTradeActivity := false
					switch v.Type {
					case "quote_snapshot":
						latest, _ := v.Data.latest()
						if latest.Last == nil || *latest.Last <= 0 {
							return nil
						}
						price, tickSec = *latest.Last, latest.Time
					case "quote":
						if !strings.EqualFold(v.Data.Session, usExtendedBridgeSession(nowT)) || v.Data.Last == nil || *v.Data.Last <= 0 {
							return nil
						}
						price, tickSec, curVol = *v.Data.Last, v.Data.Time, v.Data.CurrentVol
						hasTradeActivity = v.Data.CurrentVol > 0 || v.Data.Volume > 0
					}
					if price <= 0 || tickSec <= 0 {
						return nil
					}
					tickTime := time.Unix(tickSec, 0)
					session := usExtendedBridgeSession(tickTime)
					if session == "" || session != usExtendedBridgeSession(nowT) || tickSec < nowT.Unix()-120 {
						return nil
					}
					tickMs := tickSec * 1000
					var toEmit *Bar
					shouldRollover := false

					state.mu.Lock()
					if tickSec < state.curQuoteTime {
						state.mu.Unlock()
						return nil
					}
					switch {
					case state.hasCurBar && tickMs >= state.curBar.T && tickMs < state.curBar.T+iv.Ms():
						b := state.curBar
						b.C = price
						if price > b.H {
							b.H = price
						}
						if price < b.L {
							b.L = price
						}
						// Pre/post quotes are a provisional price view, not a
						// complete trade tape. Leave volume to the kline pull.
						if session == "Overnight" && curVol > 0 {
							b.V += float64(curVol)
						}
						state.curBar = b
						state.curQuoteTime = tickSec
						toEmit = &b
					case iv.Ms() <= 3_600_000 && (!state.hasCurBar || tickMs >= state.curBar.T+iv.Ms()) && tickSec >= nowT.Unix()-120:
						if session == "Overnight" || hasTradeActivity {
							newT := usOvernightBarStart(tickSec, iv.Ms())
							volume := float64(0)
							if session == "Overnight" {
								volume = float64(max(0, curVol))
							}
							b := Bar{
								T:       newT,
								O:       price,
								H:       price,
								L:       price,
								C:       price,
								V:       volume,
								Session: session,
							}
							state.curBar = b
							state.hasCurBar = true
							state.curQuoteTime = tickSec
							toEmit = &b
							shouldRollover = true
						}
					case state.hasCurBar && tickMs >= state.curBar.T+iv.Ms():
						shouldRollover = true
					}
					state.mu.Unlock()

					if shouldRollover {
						signalRollover()
					}
					if toEmit != nil {
						emit(*toEmit, false, nowT.UnixMilli())
					}
					return nil
				})
				if sessCtx.Err() != nil {
					return
				}
				retry := time.NewTimer(time.Second)
				select {
				case <-sessCtx.Done():
					retry.Stop()
					return
				case <-retry.C:
				}
			}
		})

		pollTicker := time.NewTicker(hubOvernightPollInterval(interval))
		var rolloverTimer *time.Timer
		var rolloverC <-chan time.Time

		for sessCtx.Err() == nil {
			now = hubNow()
			if usExtendedBridgeSession(now) == "" || now.Unix()-state.lastNativePush.Load() < 10 {
				break
			}
			select {
			case <-sessCtx.Done():
			case <-pollTicker.C:
				pollOnce()
			case <-rolloverCh:
				if rolloverTimer == nil {
					rolloverTimer = time.NewTimer(hubOvernightRolloverWait)
					rolloverC = rolloverTimer.C
				}
			case <-rolloverC:
				rolloverTimer = nil
				rolloverC = nil
				pollOnce()
			}
		}

		if rolloverTimer != nil {
			rolloverTimer.Stop()
		}
		pollTicker.Stop()
		cancelSess()
		quoteWG.Wait()
	}
}

func (h Longbridge) hubStream(ctx context.Context, symbol, interval string, fn func(Bar, bool, int64), preview ...func(CandlePricePreview)) error {
	return h.hubStreamWithRecovery(ctx,symbol,interval,fn,nil,preview...)
}

func (h Longbridge) hubStreamWithRecovery(ctx context.Context, symbol, interval string, fn func(Bar, bool, int64), repair func(), preview ...func(CandlePricePreview)) error {
	return h.hubStreamEvents(ctx,symbol,interval,fn,repair,nil,nil,preview...)
}

func (h Longbridge) hubStreamEvents(ctx context.Context, symbol, interval string, fn func(Bar, bool, int64), repair func(), corrected func([]Bar), integrity func(CandleIntegrityNotice), preview ...func(CandlePricePreview)) error {
	return h.hubStreamEventsReady(ctx,symbol,interval,fn,repair,corrected,integrity,nil,preview...)
}

func (h Longbridge) hubStreamEventsReady(ctx context.Context, symbol, interval string, fn func(Bar, bool, int64), repair func(), corrected func([]Bar), integrity func(CandleIntegrityNotice), ready func(), preview ...func(CandlePricePreview)) error {
	return h.hubStreamEventsReadyForming(ctx,symbol,interval,fn,repair,corrected,integrity,ready,nil,preview...)
}

// forming receives actual provisional candle frames only, never cached
// subscription snapshots, quote previews or legacy synthesized callbacks.
func (h Longbridge) hubStreamEventsReadyForming(ctx context.Context, symbol, interval string, fn func(Bar,bool,int64), repair func(), corrected func([]Bar), integrity func(CandleIntegrityNotice), ready func(), forming func(Bar,int64), preview ...func(CandlePricePreview)) error {
	hs, ok := hubSymbol(symbol)
	if !ok {
		return fmt.Errorf("unsupported stream")
	}
	var emitMu sync.Mutex
	// All callbacks that can publish a bar or a correction serialize here.
	// Keep sealed repair revisions for the whole connection; never evict one
	// just to make room for a newer timestamp.
	var repairFence hubRepairFence
	emit := func(b Bar, closed bool, at int64) {
		if !validHubBar(b) || isUSClosedFlatBar(symbol, interval, b) {
			return
		}
		emitMu.Lock()
		defer emitMu.Unlock()
		fn(b, closed, at)
	}
	// The Hub candle stream is unadjusted. For explicitly forward-adjusted
	// charts, poll the matching HTTP series rather than splice raw bars into it.
	if h.Adjust == "forward" || !slices.Contains(hubPeriods, interval) {
		for {
			bars, err := h.hubKlines(ctx, symbol, interval, 0, 2)
			if err != nil {
				return err
			}
			for _, bar := range bars {
				emit(bar, false, hubNow().UnixMilli())
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(5 * time.Second):
			}
		}
	}
	ep, err := h.resolveEndpoint(ctx)
	if err != nil {
		return err
	}
	if err := h.verifyHistoryEndpoint(ctx, ep); err != nil {
		return err
	}
	// Use the same generation fence as quote subscriptions. A previous
	// socket must not publish after the resolver moves to another tier.
	session, cancel := context.WithCancel(ctx)
	defer cancel()
	var monitor sync.WaitGroup
	if h.Resolver != nil {
		monitor.Go(func() {
			t := time.NewTicker(5 * time.Second)
			defer t.Stop()
			for {
				select {
				case <-session.Done():
					return
				case <-t.C:
					if !h.endpointCurrent(ep) {
						cancel()
						return
					}
				}
			}
		})
	}
	defer func() { cancel(); monitor.Wait() }()
	in, _ := InstrumentOf(symbol)
	req := map[string]any{"action": "subscribe_candlesticks", "symbol": hs, "period": interval}
	if s := h.usSession(symbol, interval); s != "" {
		req["session"] = s
	}
	var state usOvernightState
	// Keep the compatibility bridge for old or incapable Hub endpoints.
	// Only a negotiated, valid price preview proves that this subscription
	// can use the Hub-owned price path. Thereafter the app pulls verified
	// candles on demand, instead of maintaining a second quote subscription.
	var hubManaged atomic.Bool
	var bridgeWG sync.WaitGroup
	bridgeCtx, stopBridge := context.WithCancel(session)
	defer func() {
		stopBridge()
		bridgeWG.Wait()
	}()
	if iv, hasIV := ParseInterval(interval); !h.VendorOHLCV && IsUSStock(symbol) && h.Session == "all" && hasIV && iv.Intraday() {
		bridgeWG.Go(func() {
			h.runUSOvernightBridge(bridgeCtx, symbol, hs, interval, iv, &state, func(b Bar, closed bool, at int64) {
				repairFence.mu.Lock()
				defer repairFence.mu.Unlock()
				if session.Err() == nil && h.endpointCurrent(ep) && !hubManaged.Load() && !repairFence.sealed(b.T) {emit(b,closed,at)}
			})
		})
	}
	var hasPreviewCapability, hasRepairCapability bool
	// Integrity metadata travels with the row as well as a separate notice.
	// Never rely on ordering between those two independent producers.
	reportAmbiguous:=func(c hubCandle,nowMs int64){
		if !c.Ambiguous || integrity==nil{return}
		iv,ok:=ParseInterval(interval)
		if !ok||!iv.Intraday(){integrity(CandleIntegrityNotice{Unknown:true});return}
		integrity(hubIntegrityNotice([]int64{c.Time},false,nil,c.Time,c.Time,nowMs))
	}
	var lastPreviewAt,lastPreviewT int64
	clearPreview := func(t int64) {
		if lastPreviewT != 0 && t >= lastPreviewT && len(preview) != 0 && preview[0] != nil {
			lastPreviewT = 0
			preview[0](CandlePricePreview{})
		}
	}
	err = h.streamAt(session, ep, req, func(msg []byte) error {
		if session.Err() != nil || !h.endpointCurrent(ep) {
			return errHubResync
		}
		var v struct {
			Type      string      `json:"type"`
			Candle    hubCandle   `json:"candlestick"`
			Candles   []hubSnapshotCandle `json:"candlesticks"`
			Confirmed bool        `json:"isConfirmed"`
			Preview hubPricePreview `json:"preview"`
			Features []string `json:"features"`
			Symbol string `json:"symbol"`
			Period string `json:"period"`
			Reason string `json:"reason"`
			From int64 `json:"from"`
			To int64 `json:"to"`
			Repaired []hubCandle `json:"repairedCandles"`
			PendingTimes []int64 `json:"pendingTimes"`
			PendingOverflow bool `json:"pendingOverflow"`
		}
		if err := json.Unmarshal(msg, &v); err != nil {
			return err
		}
		nowMs := hubNow().UnixMilli()
		if v.Type == "capabilities" {
			hasPreviewCapability = slices.Contains(v.Features, "candle_price_preview")
			hasRepairCapability = slices.Contains(v.Features, "candle_reconcile_hint")
		}
		if v.Type == "candle_reconcile_needed" {
			if hasRepairCapability && v.Symbol == hs && v.Period == interval &&
				v.Reason == "closed_bar_mismatch" {
				if integrity!=nil {
					integrity(hubIntegrityNotice(v.PendingTimes,v.PendingOverflow,v.Repaired,v.From,v.To,nowMs))
				}
				if v.From<=0 || v.To<v.From || v.To>nowMs/1000 {
					if repair!=nil {repair()}
					return nil
				}
				// Historical corrections are never emitted through the live
				// bar callback. A range hint still requests verification
				// because it may contain unresolved rows as well.
				if corrected!=nil && h.adjustForPeriod(symbol,interval)=="none" {
					var rows []Bar
					repairFence.mu.Lock()
					defer repairFence.mu.Unlock()
					for _,c:=range v.Repaired {
						b,ok:=hubRepairBar(c,in,interval,h.Session,v.From,v.To,nowMs)
						if !ok {continue}
						accepted,overflow:=repairFence.repair(b.T,c.Revision)
						if overflow {return errHubResync}
						if accepted {rows=append(rows,b)}
					}
					if len(rows)>0 {corrected(rows)}
				}
				if repair!=nil {repair()}
			}
			return nil
		}
		if v.Type == "candle_price_preview" && hasPreviewCapability && len(preview) != 0 && preview[0] != nil {
			if p, ok := v.Preview.forChart(hs, interval, h.Session, nowMs); ok && p.At >= lastPreviewAt {
				lastPreviewAt, lastPreviewT = p.At,p.T
				// Serialize the ownership transition with legacy publication.
				// Cancel does not join the bridge while holding this lock.
				repairFence.mu.Lock()
				if !hubManaged.Swap(true) {
					stopBridge()
				}
				preview[0](p)
				repairFence.mu.Unlock()
			}
			return nil
		}
		if v.Type == "candlestick" && v.Candle.Time > 0 {
			b := v.Candle.bar(in, interval)
			if validHubBar(b) && !isUSClosedFlatBar(symbol, interval, b) && (!h.VendorOHLCV||validNativeHubSession(b.Session,h.usSession(symbol,interval))) {
				repairFence.mu.Lock()
				defer repairFence.mu.Unlock()
				accepted,overflow:=repairFence.live(b.T,v.Candle.Revision)
				if overflow {return errHubResync}
				if !accepted {return nil}
				reportAmbiguous(v.Candle,nowMs)
				state.lastNativePush.Store(hubNow().Unix())
				state.mu.Lock()
				if !state.hasCurBar || b.T >= state.curBar.T {
					state.curBar = b
					state.hasCurBar = true
					state.curQuoteTime = 0
				}
				state.mu.Unlock()
				clearPreview(b.T)
				if forming!=nil && !v.Confirmed && v.Symbol==hs && v.Period==interval{
					forming(b,nowMs)
				}
				emit(b, v.Confirmed && !v.Candle.Ambiguous, nowMs)
			}
		}
		if v.Type == "candlesticks_snapshot" {
			var toEmit []Bar
			repairFence.mu.Lock()
			defer repairFence.mu.Unlock()
			// Also report flagged historical rows in the seed, even though
			// only its last two rows are emitted to the chart.
			for _,row:=range v.Candles{reportAmbiguous(row.barData(),nowMs)}
			state.mu.Lock()
			for _, row := range v.Candles[max(0, len(v.Candles)-2):] {
				c := row.barData()
				if c.Time <= 0 {
					continue
				}
				b := c.bar(in, interval)
				if !validHubBar(b) || isUSClosedFlatBar(symbol, interval, b) || (h.VendorOHLCV&&!validNativeHubSession(b.Session,h.usSession(symbol,interval))) {
					continue
				}
				if state.hasCurBar && b.T < state.curBar.T {
					continue
				}
				accepted,overflow:=repairFence.live(b.T,c.Revision)
				if overflow {state.mu.Unlock();return errHubResync}
				if !accepted {continue}
				state.curBar = b
				state.hasCurBar = true
				state.curQuoteTime = 0
				toEmit = append(toEmit, b)
			}
			state.mu.Unlock()
			for _, b := range toEmit {
				clearPreview(b.T)
				emit(b, false, nowMs)
			}
		}
		return nil
	},ready)
	if ctx.Err() == nil && !h.endpointCurrent(ep) {
		return errHubResync
	}
	return err
}
func (h Longbridge) Stream(ctx context.Context, symbol, interval string, fn func(Bar, bool, int64)) error {
	return h.StreamWithPreview(ctx, symbol, interval, fn, nil)
}

// StreamWithPreview preserves Feed.Stream. Preview messages are display-only
// and must never enter the Bar callback used by indicators and strategies.
func (h Longbridge) StreamWithPreview(ctx context.Context, symbol, interval string, fn func(Bar, bool, int64), preview func(CandlePricePreview), repair ...func()) error {
	var onRepair func()
	if len(repair)>0 { onRepair=repair[0] }
	return h.StreamWithCorrections(ctx,symbol,interval,fn,preview,onRepair,nil)
}

// StreamWithCorrections adds a distinct historical-repair path without
// changing the upstream Feed interface.
func (h Longbridge) StreamWithCorrections(ctx context.Context,symbol,interval string,fn func(Bar,bool,int64),preview func(CandlePricePreview),onRepair func(),corrected func([]Bar), notices ...func(CandleIntegrityNotice))error{
	var integrity func(CandleIntegrityNotice)
	if len(notices)>0 {integrity=notices[0]}
	for ctx.Err() == nil {
		err := h.hubStreamEvents(ctx, symbol, interval, fn, onRepair,corrected,integrity,preview)
		if preview != nil {
			preview(CandlePricePreview{})
		}
		if err == nil || ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, errHubResync) {
			// The application already has a full history reconciliation path
			// on Stream return. Do not hide a gap behind an internal reconnect.
			return err
		}
		fallback, cancel := context.WithTimeout(ctx, 30*time.Second)
		_ = h.Fallback.Stream(fallback, symbol, interval, fn)
		cancel()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
	return ctx.Err()
}
func (h Longbridge) watchOne(ctx context.Context, id string, fn func(Ticker)) error {
	var state hubWatchQuoteState
	hs, ok := hubSymbol(id)
	if !ok {
		if h.Fallback==nil{return fmt.Errorf("unsupported watch symbol %s",id)}
		return h.Fallback.Watch(ctx, []string{id}, fn)
	}
	for ctx.Err() == nil {
		state.reset()
		var retryAfter time.Time
		var retryDay string
		req := map[string]any{"action": "subscribe", "symbols": []string{hs}, "channels": []string{"quote"}}
		err := h.stream(ctx, req, func(msg []byte) error {
			v,err:=decodeHubWatchQuote(msg)
			if err!=nil{return err}
			if v.Type!="quote"&&v.Type!="quote_snapshot"{return nil}
			if q,ok:=state.accept(id,v.Type,v.Data,func(day string)float64{
				if retryDay!=day{retryDay,retryAfter=day,time.Time{}}
				if time.Now().Before(retryAfter){return 0}
				if close,ok:=h.usPreviousClose(ctx,id,day);ok{return close}
				retryAfter=time.Now().Add(time.Minute)
				return 0
			});ok{fn(q)}
			return nil
		})
		if err == nil || ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, errHubResync) {
			// Re-subscribe for a new quote snapshot without treating a data
			// gap as a failure of the entire Hub endpoint.
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Second):
				continue
			}
		}
		retryAt:=time.Now().Add(time.Second)
		if hubCapacityError(err){retryAt=time.Now().Add(30*time.Second)}
		if h.Fallback!=nil{
			fallback,cancel:=context.WithTimeout(ctx,30*time.Second)
			_ = h.Fallback.Watch(fallback,[]string{id},func(t Ticker){if fallback.Err()==nil{fn(t)}})
			cancel()
		}
		if ctx.Err()!=nil{return ctx.Err()}
		select{
		case <-ctx.Done():return ctx.Err()
		case <-time.After(max(time.Second,time.Until(retryAt))):
		}
	}
	return ctx.Err()
}
