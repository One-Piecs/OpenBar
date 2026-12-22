package lang

func init() {
	for zh, enText := range map[string]string{
		"主力真吸货 · ACCUM PRO OB v1.0.4": "Accumulation Pro OB v1.0.4",
		"01 · Classic 原版指标":           "01 · Classic indicator", "02 · Advanced 量价分析": "02 · Price and volume", "03 · 特征评分权重": "03 · Score weights", "04 · Pro 多周期共振": "04 · Multi-timeframe", "05 · 策略与风险管理": "05 · Strategy and risk", "06 · 显示设置": "06 · Display",
		"低点检测周期": "Low detection length", "吸货平滑周期": "Accumulation smoothing", "风险周期": "Risk length", "涨跌周期": "Trend length", "吸货缩放系数": "Accumulation scale", "成交量分析周期": "Volume length", "吸筹评分阈值": "Accumulation score threshold", "趋势确认最低评分": "Minimum confirmation score", "低位区间阈值": "Low zone threshold", "底部形态有效周期": "Setup validity bars", "背离确认周期": "Divergence confirmation length", "突破检测周期": "Breakout length", "回收相对成交量": "Recovery relative volume",
		"低位异动": "Low-zone activity", "相对成交量": "Relative volume", "下跌承接": "Downside absorption", "资金流代理": "Money flow proxy", "量价背离": "Price-volume divergence", "波动率收缩": "Volatility contraction", "启用多周期过滤": "Use multi-timeframe filter", "自动匹配高周期": "Choose higher timeframes automatically", "手动高周期一": "First higher timeframe", "手动高周期二": "Second higher timeframe", "最少确认周期数": "Minimum confirmed timeframes",
		"启用策略回测": "Enable strategy backtest", "ATR止损倍数": "ATR stop multiplier", "盈亏比": "Reward/risk ratio", "启用趋势离场": "Enable trend exit", "回测开始日期": "Backtest start", "回测结束日期": "Backtest end", "显示Classic原版": "Show classic indicator", "显示综合评分": "Show score", "显示形态信号": "Show signals", "显示分析面板": "Show analysis panel", "显示参考线": "Show levels", "显示吸货柱高光": "Show column highlights", "曲线仅显示收盘值": "Show closed-bar values only", "前景颜色": "Foreground color", "背景颜色": "Background color",
		"吸筹标签Y": "Accumulation label Y", "回收标签Y": "Recovery label Y", "背离标签Y": "Divergence label Y", "确认标签Y": "Confirmation label Y", "派发标签Y": "Distribution label Y", "底线": "Baseline", "吸货柱": "Accumulation bars", "吸货柱外层": "Accumulation outer", "吸货柱高光": "Accumulation highlight", "主力吸货": "Accumulation", "风险": "Risk", "涨跌": "Trend", "吸筹特征评分": "Accumulation score", "高位参考线": "Upper reference", "中轴": "Midline", "低位参考线": "Lower reference",
		"疑似吸筹": "Possible accumulation", "扫低回收": "Sweep recovery", "趋势确认": "Trend confirmed", "派发特征": "Distribution signs", "已确认底背离": "Confirmed bullish divergence", "主图趋势确认": "Chart trend confirmation", "主图派发特征": "Chart distribution", "吸筹": "Accum", "回收": "Recovery", "确认": "Confirm", "派发": "Distribution", "背离": "Divergence", "数据不足": "Insufficient data", "底部观察": "Watching lows", "综合评分": "Overall score", "相对量": "Relative volume", "未确认": "Unconfirmed", "共振": "Alignment", "高周期数据": "Higher timeframe data",
	} {
		if _, exists := en[zh]; !exists {
			en[zh] = enText
		}
	}
}
