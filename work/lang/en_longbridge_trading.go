package lang

func init() {
	for zh, enText := range map[string]string{
		"股票（美/港/A股）":     "Stocks (US/HK/CN)",
		"已退出长桥 OAuth 授权": "Signed out of Longbridge OAuth",
		"长桥仅接入港/新加坡（HK/SG）模拟盘账户；美区（US）账户无模拟盘功能，已禁止下单。": "Longbridge only supports HK/SG paper trading accounts; US accounts have no paper trading and orders are blocked.",
		"认证方式":     "Auth method",
		"接入线路":     "Endpoint",
		"国际":       "Global",
		"中国大陆":     "Mainland China",
		"OAuth 授权": "OAuth authorization",
		"使用独立回调端口授权长桥模拟盘，与行情中心登录互不影响。": "Authorizes Longbridge paper trading on its own callback port, separate from Quote Hub login.",
		"授权状态":        "Auth status",
		"未授权":         "Not signed in",
		"等待浏览器完成授权…":  "Waiting for browser authorization…",
		"已授权":         "Authorized",
		"取消授权":        "Cancel authorization",
		"登录长桥 OAuth":  "Sign in with Longbridge OAuth",
		"退出 OAuth 授权": "Sign out OAuth",
		"请在长桥开发者中心切换到模拟账户获取 App Key、App Secret 与 Access Token（仅保存于本机）。": "Switch to a paper account in Longbridge Developer Center to obtain App Key, App Secret, and Access Token (stored locally only).",
		"股票数量须为正整数股；港股与 A 股请按每手股数填写。":                                   "Stock quantity must be a positive whole number of shares; enter board-lot multiples for HK and A-share stocks.",
		"股": "shares",
		"长桥模拟盘仅支持美股、港股与 A 股个股图表":                      "Longbridge paper trading only supports US, HK, and China A-share stock charts",
		"按百分比估算的数量不足 1 股（可用 %s，当前价 %s），请提高百分比或改用固定数量": "Percent-sized quantity is under 1 share (available %s at price %s); raise the percentage or use a fixed amount",
		"%s 可用 %s × %s ÷ 市价估算为 %s %s（约 %s）":           "%s available %s × %s ÷ market price ≈ %s %s (about %s)",
		"%s%s %s × %s ÷ 市价估算为 %s %s（约 %s）":            "%s%s %s × %s ÷ market price ≈ %s %s (about %s)",
		"股票模拟盘固定 1x，不支持杠杆调节。":                         "Stock paper trading uses a fixed 1x leverage and cannot be adjusted.",
		"长桥模拟盘股票账户暂不支持做空信号，已忽略":                       "Longbridge paper stock accounts do not support short entries; signal ignored",
		"股票模拟盘仅执行多头信号，自动忽略空头开仓。":                      "Stock paper trading runs long-only and ignores short entry signals.",
	} {
		en[zh] = enText
	}
}
