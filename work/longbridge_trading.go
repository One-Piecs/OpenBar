package main

import (
	"context"
	"errors"
	"math"
	"strconv"
	"strings"
	"time"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"candle/lang"
	"candle/market"
	"candle/trading"
)

type longbridgeOAuthUI struct {
	LoggingIn   bool
	URL         string
	Err         string
	cancel      context.CancelFunc
	gen         int
	authorizeFn func(context.Context, trading.LongbridgeOAuthOptions) (string, error)
	logoutFn    func(context.Context, trading.LongbridgeOAuthOptions) error
}

type longbridgeOAuthKey struct {
	authMode, region, clientID, url, err string
	loggingIn                            bool
	gen                                  int
}

func (s *tradingState) lbOAuthKey() longbridgeOAuthKey {
	return longbridgeOAuthKey{
		authMode:  s.Config.LongbridgeAuthMode(),
		region:    s.Config.Region,
		clientID:  s.Config.OAuthClientID,
		url:       s.lbOAuth.URL,
		err:       s.lbOAuth.Err,
		loggingIn: s.lbOAuth.LoggingIn,
		gen:       s.lbOAuth.gen,
	}
}

func sameLongbridgeProfile(a, b trading.Config) bool {
	if a.Exchange == trading.Longbridge {
		if b.AuthMode != "" && a.LongbridgeAuthMode() != b.LongbridgeAuthMode() {
			return false
		}
		if b.Region != "" && a.Region != b.Region {
			return false
		}
	}
	return true
}

func chooseLongbridgeProfile(cur trading.Config, exchange trading.Exchange, mkt trading.Market, demo bool) trading.Config {
	cfg := trading.Config{Exchange: exchange, Market: mkt, Demo: demo}
	if exchange == trading.Bitget && cur.Exchange == trading.Bitget {
		cfg.AccountMode = cur.AccountMode
	}
	if exchange == trading.Longbridge {
		cfg.Market = trading.Stock
		cfg.Demo = true
		if cur.Exchange == trading.Longbridge {
			cfg.AuthMode = cur.AuthMode
			cfg.Region = cur.Region
		}
	} else if cfg.Market == trading.Stock {
		cfg.Market = trading.Spot
	}
	return cfg
}

func longbridgeAccountKindSuffix(c trading.Config) string {
	if c.Exchange != trading.Longbridge {
		return ""
	}
	auth := "API Key"
	if c.LongbridgeAuthMode() == "oauth" {
		auth = "OAuth"
	}
	s := " · " + auth
	if c.Region == "cn" {
		s += " · CN"
	}
	return s
}

func (a *application) cancelTradingOAuth() {
	o := &a.trading.lbOAuth
	if o.cancel != nil {
		o.cancel()
		o.cancel = nil
	}
	o.gen++
	o.LoggingIn = false
	o.URL = ""
}

func (a *application) startTradingOAuth() {
	defer a.publishUI()
	s := &a.trading
	o := &s.lbOAuth
	if s.Busy || o.LoggingIn {
		return
	}
	a.cancelTradingOAuth()
	ctx, cancel := context.WithCancel(context.Background())
	o.cancel = cancel
	o.LoggingIn = true
	o.Err = ""
	o.URL = ""
	o.gen++
	gen := o.gen
	region := s.Config.Region
	clientID := s.Config.OAuthClientID
	authFn := trading.AuthorizeLongbridgeOAuth
	if o.authorizeFn != nil {
		authFn = o.authorizeFn
	}
	httpClient := a.bin.HTTP
	a.spawn(func() {
		registeredID, err := authFn(ctx, trading.LongbridgeOAuthOptions{
			Region:   region,
			ClientID: clientID,
			HTTP:     httpClient,
			OnOpenURL: func(authURL string) {
				a.post(func() {
					defer a.publishUI()
					if o.gen != gen || o.cancel == nil {
						return
					}
					o.URL = authURL
				})
				if a.openExternal != nil {
					_ = a.openExternal(authURL)
				}
			},
		})
		a.post(func() {
			defer a.publishUI()
			if o.gen != gen {
				return
			}
			o.cancel = nil
			o.LoggingIn = false
			o.URL = ""
			if err != nil {
				if !errors.Is(err, context.Canceled) {
					o.Err = err.Error()
					s.Message = err.Error()
				}
				return
			}
			o.Err = ""
			o.gen++
			s.Config.Exchange = trading.Longbridge
			s.Config.Market = trading.Stock
			s.Config.Demo = true
			s.Config.AuthMode = "oauth"
			s.Config.Region = region
			s.Config.OAuthClientID = registeredID
			s.Config.APIKey = ""
			s.Config.Secret = ""
			s.Config.Passphrase = ""
			a.saveTradingProfile()
		})
	})
}

func (a *application) logoutTradingOAuth() {
	defer a.publishUI()
	s := &a.trading
	o := &s.lbOAuth
	if s.Busy {
		return
	}
	a.cancelTradingOAuth()
	o.Err = ""
	clientID := s.Config.OAuthClientID
	if strings.TrimSpace(clientID) == "" {
		return
	}
	region := s.Config.Region
	logoutFn := trading.LogoutLongbridgeOAuth
	if o.logoutFn != nil {
		logoutFn = o.logoutFn
	}
	httpClient := a.bin.HTTP
	o.gen++
	gen := o.gen
	a.spawn(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := logoutFn(ctx, trading.LongbridgeOAuthOptions{
			Region:   region,
			ClientID: clientID,
			HTTP:     httpClient,
		})
		cancel()
		a.post(func() {
			defer a.publishUI()
			if err != nil {
				o.Err = err.Error()
				s.Message = err.Error()
				return
			}
			if o.gen == gen {
				o.gen++
			}
			s.Message = lang.T("已退出长桥 OAuth 授权")
		})
	})
}

func (a *application) tradeLongbridgeConfigForm(t *ui.Theme, k palette) {
	s := &a.trading
	o := &s.lbOAuth
	tradeField(t, "市场", func() {
		tradeSegments(t, k, "trade-market", []tradeOption{{string(trading.Stock), marketName(trading.Config{Exchange: trading.Longbridge, Market: trading.Stock})}}, string(trading.Stock), true, func(string) {})
		ui.Text(lang.T("环境")).Style(mygostyle.FontSize(12.5), mygostyle.TextColor(t.TextMuted), mygostyle.Padding(0, 0, 0, 12), mygostyle.SingleLine(true), mygostyle.NoShrink(true))
		tradeSegments(t, k, "trade-env", []tradeOption{{"demo", lang.T("模拟盘")}}, "demo", true, func(string) {})
	})
	ui.Text(lang.T("长桥仅接入港/新加坡（HK/SG）模拟盘账户；美区（US）账户无模拟盘功能，已禁止下单。")).
		Style(mygostyle.FontSize(12), mygostyle.TextColor(k.amber), mygostyle.Padding(0, 0, 0, 108))
	tradeField(t, "认证方式", func() {
		modes := []tradeOption{{"apikey", "API Key"}, {"oauth", lang.T("OAuth 登录")}}
		tradeSegments(t, k, "trade-lb-auth", modes, s.Config.LongbridgeAuthMode(), s.Busy || o.LoggingIn, func(mode string) {
			s.Config.AuthMode = mode
			o.Err = ""
			a.syncTradingIdentity()
			a.publishUI()
		})
		ui.Text(lang.T("接入线路")).Style(mygostyle.FontSize(12.5), mygostyle.TextColor(t.TextMuted), mygostyle.Padding(0, 0, 0, 12), mygostyle.SingleLine(true), mygostyle.NoShrink(true))
		regions := []tradeOption{{"global", lang.T("国际")}, {"cn", lang.T("中国大陆")}}
		curRegion := "global"
		if s.Config.Region == "cn" {
			curRegion = "cn"
		}
		tradeSegments(t, k, "trade-lb-region", regions, curRegion, s.Busy || o.LoggingIn, func(region string) {
			nextRegion := ""
			if region == "cn" {
				nextRegion = "cn"
			}
			if s.Config.Region != nextRegion {
				s.Config.Region = nextRegion
				o.Err = ""
				a.cancelTradingOAuth()
				a.syncTradingIdentity()
				a.publishUI()
			}
		})
	})
	if s.Config.LongbridgeAuthMode() == "oauth" {
		tradeHeading(t, "OAuth 授权", "使用独立回调端口授权长桥模拟盘，与行情中心登录互不影响。")
		authed := trading.HasLongbridgeOAuthToken(s.Config.OAuthClientID)
		statusText, statusCol := lang.T("未授权"), t.TextMuted
		switch {
		case o.LoggingIn:
			statusText, statusCol = lang.T("等待浏览器完成授权…"), k.amber
		case authed:
			statusText, statusCol = lang.T("已授权"), k.up
		}
		tradeField(t, "授权状态", func() {
			ui.Text(statusText).Style(mygostyle.FontSize(12.5), mygostyle.FontWeight(600), mygostyle.TextColor(statusCol), mygostyle.SingleLine(true))
			if o.LoggingIn {
				ui.Button(lang.T("取消授权")).Key("trade-lb-oauth-cancel").OnClick(func() {
					a.cancelTradingOAuth()
					a.publishUI()
				})
				if o.URL != "" {
					ui.Button(lang.T("打开授权页")).Key("trade-lb-oauth-open").OnClick(func() {
						if a.openExternal != nil {
							_ = a.openExternal(o.URL)
						}
					})
				}
			} else {
				ui.PrimaryButton(lang.T("登录长桥 OAuth")).Key("trade-lb-oauth-login").Disabled(s.Busy).OnClick(func() {
					a.startTradingOAuth()
				})
				if authed || s.Config.OAuthClientID != "" {
					ui.Button(lang.T("退出 OAuth 授权")).Key("trade-lb-oauth-logout").Disabled(s.Busy).OnClick(func() {
						a.logoutTradingOAuth()
					})
				}
			}
		})
		if o.LoggingIn && o.URL != "" {
			ui.Text(o.URL).Style(mygostyle.FontSize(11), mygostyle.TextColor(t.TextMuted), mygostyle.Padding(0, 0, 0, 108))
		}
		if o.Err != "" {
			ui.Text(o.Err).Style(mygostyle.FontSize(12), mygostyle.TextColor(k.down), mygostyle.Padding(0, 0, 0, 108))
		}
	} else {
		tradeHeading(t, "API 密钥", "请在长桥开发者中心切换到模拟账户获取 App Key、App Secret 与 Access Token（仅保存于本机）。")
		tradeField(t, "App Key", func() {
			a.tradeTextInput(k, "trade-api-key", "App Key", &s.Config.APIKey, true, s.Busy).Style(mygostyle.Grow(1), mygostyle.MinWidth(0))
		})
		tradeField(t, "App Secret", func() {
			a.tradeTextInput(k, "trade-secret", "App Secret", &s.Config.Secret, true, s.Busy).Style(mygostyle.Grow(1), mygostyle.MinWidth(0))
		})
		tradeField(t, "Access Token", func() {
			a.tradeTextInput(k, "trade-passphrase", "Access Token", &s.Config.Passphrase, true, s.Busy).Style(mygostyle.Grow(1), mygostyle.MinWidth(0))
		})
	}
	ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(10), mygostyle.Padding(8, 0, 0, 0)).Children(func() {
		ui.Box().Style(mygostyle.Grow(1))
		ui.Button(lang.T("设为默认交易账户")).Key("trade-default-profile").Disabled(s.Busy || o.LoggingIn).OnClick(func() {
			a.setDefaultTradingProfile()
		})
		ui.PrimaryButton(lang.T("保存账户配置")).Key("trade-save").Disabled(s.Busy || o.LoggingIn).OnClick(func() {
			a.saveTradingProfile()
		})
	})
}

func longbridgeRealChartSymbol(chart string) (string, error) {
	in, ok := market.InstrumentOf(chart)
	if !ok || in.Index {
		return "", errors.New(lang.T("长桥模拟盘仅支持美股、港股与 A 股个股图表"))
	}
	ex, code, _ := strings.Cut(chart, ":")
	switch ex {
	case "US":
		if code != "" && !strings.HasPrefix(code, "^") {
			native := strings.ToUpper(strings.ReplaceAll(code, "-", ".")) + ".US"
			if len(native) <= 50 && !strings.ContainsAny(native, ":/^ ") {
				return native, nil
			}
		}
	case "HKEX":
		code = strings.TrimLeft(code, "0")
		if code != "" {
			return strings.ToUpper(code) + ".HK", nil
		}
	case "SSE":
		if code != "" {
			return strings.ToUpper(code) + ".SH", nil
		}
	case "SZSE":
		if code != "" {
			return strings.ToUpper(code) + ".SZ", nil
		}
	}
	return "", errors.New(lang.T("长桥模拟盘仅支持美股、港股与 A 股个股图表"))
}

func longbridgeChartSymbol(native string) string {
	s := strings.ToUpper(strings.TrimSpace(native))
	if ticker, ok := strings.CutSuffix(s, ".US"); ok && ticker != "" {
		return "US:" + strings.ReplaceAll(ticker, ".", "-")
	}
	if code, ok := strings.CutSuffix(s, ".HK"); ok && code != "" {
		for len(code) < 5 {
			code = "0" + code
		}
		return "HKEX:" + code
	}
	if code, ok := strings.CutSuffix(s, ".SH"); ok && code != "" {
		return "SSE:" + code
	}
	if code, ok := strings.CutSuffix(s, ".SZ"); ok && code != "" {
		return "SZSE:" + code
	}
	return ""
}

func (a *application) enrichLongbridgePositions(positions []trading.Position, activeChart, activeNative string) []trading.Position {
	if len(positions) == 0 {
		return positions
	}
	out := append([]trading.Position(nil), positions...)
	priceFor := func(native string) float64 {
		if native == activeNative && (activeChart == "" || activeChart == a.symbol) {
			if p, ok := a.livePrice(); ok && p > 0 {
				return p
			}
		}
		chart := longbridgeChartSymbol(native)
		if chart == "" && native == activeNative {
			chart = activeChart
		}
		if chart != "" {
			if q, ok := a.quotes[chart]; ok && q.Last > 0 {
				return q.Last
			}
			for _, cl := range a.allCells() {
				if cl.symbol == chart {
					bars := cl.live()
					if len(bars) > 0 && bars[len(bars)-1].C > 0 {
						return bars[len(bars)-1].C
					}
				}
			}
		}
		return 0
	}
	for i := range out {
		p := &out[i]
		if realValue(p.MarkPrice) > 0 {
			continue
		}
		mark := priceFor(p.Symbol)
		if mark <= 0 {
			continue
		}
		p.MarkPrice = strconv.FormatFloat(mark, 'f', -1, 64)
		if p.UnrealizedPnL == "" {
			if entry, qty := realValue(p.EntryPrice), realValue(p.Amount); entry > 0 && qty > 0 {
				diff := mark - entry
				if p.Side == "short" {
					diff = -diff
				}
				p.UnrealizedPnL = strconv.FormatFloat(diff*qty, 'f', 2, 64)
			}
		}
	}
	return out
}

func cancelLongbridgeProtectionBeforeClose(ctx context.Context, client tradingAPI, action realAction) error {
	if action.Identity.Config.Exchange != trading.Longbridge || len(action.Old) == 0 {
		return nil
	}
	for _, old := range action.Old {
		if err := client.Cancel(ctx, old); err != nil {
			return err
		}
	}
	return nil
}

func tradingQuoteAsset(symbol string) string {
	s := strings.ToUpper(strings.TrimSpace(symbol))
	switch {
	case strings.HasSuffix(s, ".US"):
		return "USD"
	case strings.HasSuffix(s, ".HK"):
		return "HKD"
	case strings.HasSuffix(s, ".SH"), strings.HasSuffix(s, ".SZ"):
		return "CNH"
	}
	for _, quote := range []string{"USDT", "USDC", "FDUSD", "USD1", "GUSD", "RLUSD", "USD", "BTC", "ETH", "BNB", "EUR", "PLN", "TRY", "DAI"} {
		if strings.HasSuffix(strings.TrimSuffix(s, "-SWAP"), quote) {
			return quote
		}
	}
	return "USDT"
}

func currencyPrefix(quote string) string {
	switch strings.ToUpper(strings.TrimSpace(quote)) {
	case "HKD":
		return "HK$"
	case "CNH", "CNY":
		return "¥"
	case "EUR":
		return "€"
	default:
		return "$"
	}
}

func formatWholeCurrency(v float64, quote string) string {
	pfx := currencyPrefix(quote)
	if math.Abs(v) < 0.5 {
		return pfx + "0"
	}
	if v < 0 {
		return "-" + pfx + commas(strconv.FormatFloat(-v, 'f', 0, 64))
	}
	return pfx + commas(strconv.FormatFloat(v, 'f', 0, 64))
}

func formatCompactSignedCurrency(v float64, quote string) string {
	pfx := currencyPrefix(quote)
	av := math.Abs(v)
	if av < 0.005 {
		return "+" + pfx + "0"
	}
	sign := "+"
	if v < 0 {
		sign = "-"
	}
	switch {
	case av >= 100:
		return sign + pfx + commas(strconv.FormatFloat(av, 'f', 0, 64))
	case av >= 10:
		return sign + pfx + commas(strconv.FormatFloat(av, 'f', 1, 64))
	default:
		return sign + pfx + commas(strconv.FormatFloat(av, 'f', 2, 64))
	}
}

func formatSignedCurrency(v float64, quote string) string {
	pfx := currencyPrefix(quote)
	if math.Abs(v) < 0.005 {
		return "+" + pfx + "0.00"
	}
	if v < 0 {
		return "-" + pfx + commas(strconv.FormatFloat(-v, 'f', 2, 64))
	}
	return "+" + pfx + commas(strconv.FormatFloat(v, 'f', 2, 64))
}

func (a *application) realStockOrderAmount(free, pct, px float64) (string, string) {
	shares := int64(math.Floor(free*pct/px + 1e-9))
	if shares < 1 {
		return "", lang.F("按百分比估算的数量不足 1 股（可用 %s，当前价 %s），请提高百分比或改用固定数量", a.realMoney(free), strconv.FormatFloat(px, 'f', -1, 64))
	}
	amount := strconv.FormatInt(shares, 10)
	return amount, lang.F("%s 可用 %s × %s ÷ 市价估算为 %s %s（约 %s）", lang.T("按"), a.realMoney(free), sizeText(pct), amount, lang.T("股"), a.realMoney(float64(shares)*px))
}

func autoStockOrderAmount(freeLabel string, free, pct, px float64, money func(float64) string) (string, string) {
	shares := int64(math.Floor(free*pct/px + 1e-9))
	if shares < 1 {
		return "", lang.F("按百分比估算的数量不足 1 股（可用 %s，当前价 %s），请提高百分比或改用固定数量", money(free), strconv.FormatFloat(px, 'f', -1, 64))
	}
	amount := strconv.FormatInt(shares, 10)
	return amount, lang.F("%s%s %s × %s ÷ 市价估算为 %s %s（约 %s）", lang.T("按"), freeLabel, money(free), sizeText(pct), amount, lang.T("股"), money(float64(shares)*px))
}
