package lang

func init() {
	en["均线交易系统 V1.0 · OpenBar"] = "MA System V1.0 · OpenBar"
	en["状态面板内容"] = "Panel content"
	en["行情状态"] = "Market status"
	en["回测统计"] = "Backtest statistics"
	en["标记显示"] = "Marker mode"
	en["候选信号"] = "Candidate signals"
	en["仅实际发单"] = "Submitted orders only"
	en["离场-止损"] = "Exit - Stop"
	en["离场-止盈"] = "Exit - Target"
	en["离场-主动平仓"] = "Exit - Close"
	for zh, english := range map[string]string{"状态面板位置": "Panel position", "右下": "Bottom right", "右中": "Middle right", "左下": "Bottom left", "左中": "Middle left", "右上": "Top right", "左上": "Top left"} {
		if _, exists := en[zh]; !exists {
			en[zh] = english
		}
	}
	for zh, english := range map[string]string{
		"均线交易系统 V1.0 · OpenBar 指标": "MA System V1.0 · OpenBar Indicator",
		"均线交易系统 V1.0 · OpenBar 回测": "MA System V1.0 · OpenBar Backtest",
		"01 均线预设": "01 MA presets", "02 入场与过滤": "02 Entry and filters", "03 图表显示": "03 Display", "04 仓位与风控": "04 Position and risk",
		"均线组合": "MA preset", "激进模式": "Aggressive", "日内模式": "Intraday", "经典模式": "Classic", "稳健模式": "Conservative", "波段模式": "Swing",
		"均线类型": "MA type", "自定义快线": "Custom fast length", "自定义慢线": "Custom slow length", "自定义趋势线": "Custom trend length",
		"第三条均线趋势过滤": "Third MA trend filter", "慢线方向过滤": "Slow MA direction filter", "慢线斜率回看": "Slow MA slope lookback",
		"入场模式": "Entry mode", "趋势启动+回踩": "Trend start + pullback", "仅趋势启动": "Trend start only", "仅回踩": "Pullback only", "仅金叉死叉": "Crossovers only",
		"交易方向": "Trade direction", "仅做多": "Long only", "仅做空": "Short only", "双向": "Both directions",
		"回踩确认有效K线数": "Pullback confirmation window", "回踩确认要求同向实体": "Require directional confirmation candle", "ATR周期": "ATR length",
		"快慢线最小间距/ATR（0关闭）": "Minimum MA spread / ATR (0 disables)", "回踩确认距快线最大ATR（0关闭）": "Maximum pullback distance / ATR (0 disables)",
		"启用已收盘高周期确认": "Use confirmed higher timeframe", "高周期（须大于图表周期）": "Higher timeframe (must exceed chart)",
		"限制美东入场时段": "Restrict New York entry session", "允许入场时段": "Entry session", "美东时段末强平/禁新仓（仅策略执行平仓）": "Close and block entries in exit session (strategy only)", "强平时段": "Exit session",
		"显示第三条趋势线": "Show trend MA", "趋势背景": "Trend background", "信号标记": "Signal markers", "状态面板": "Status panel",
		"仓位模式": "Position sizing", "固定风险金额": "Fixed cash risk", "固定股数": "Fixed shares", "单笔理论风险（USD）": "Theoretical risk per trade (USD)",
		"最大预计持仓金额（USD）": "Maximum estimated notional (USD)", "初始止损ATR倍数": "Initial stop ATR multiplier", "启用ATR跟踪保护": "Use ATR trailing stop", "跟踪启动R倍数": "Trail activation in R", "跟踪ATR倍数": "Trailing ATR multiplier", "启用固定止盈": "Use fixed target", "固定止盈R倍数": "Target in R", "均线退出逻辑": "MA exit rule", "快慢线反转": "Fast/slow reversal", "收盘破慢线": "Close beyond slow MA", "仅保护单": "Protective orders only", "平仓后跳过K线根数": "Bars skipped after exit", "显示已提交保护价格": "Show submitted stop",
		"快线": "Fast MA", "慢线": "Slow MA", "趋势线": "Trend MA", "多头趋势启动": "Long trend start", "多头回踩": "Long pullback", "空头趋势启动": "Short trend start", "空头回踩": "Short pullback", "多头回踩确认": "Long pullback confirmed", "空头回踩确认": "Short pullback confirmed", "多头趋势失效": "Long trend lost", "空头趋势失效": "Short trend lost", "快慢线金叉": "Bull cross", "快慢线死叉": "Bear cross",
		"提交趋势多单": "Trend long submitted", "提交回踩多单": "Pullback long submitted", "提交趋势空单": "Trend short submitted", "提交回踩空单": "Pullback short submitted", "提交均线/时段退出": "Exit submitted", "保护价（收盘提交/次根生效）": "Stop (submitted at close; active next bar)", "权益": "Equity", "当前收盘回撤 %": "Current close drawdown %", "最大收盘回撤 %": "Maximum close drawdown %",
		"均线系统": "MA System", "均线回测": "MA backtest", "均线周期": "MA lengths", "回踩": "Pullback", "高周期": "Higher timeframe", "入场时段": "Entry session", "预热中": "Warming up", "无明确趋势": "No clear trend", "多头确认": "Long confirmed", "空头确认": "Short confirmed", "待多头确认": "Awaiting long confirmation", "待空头确认": "Awaiting short confirmation", "周期无效": "Invalid timeframe", "未就绪/中性": "Not ready / neutral", "允许候选": "Candidates allowed", "禁止候选": "Candidates blocked",
		"已实现净收益": "Realized net profit", "当前权益": "Current equity", "最大收盘回撤": "Max close drawdown", "最大收盘回撤额": "Max close drawdown amount", "已平仓次数": "Closed trades", "盈利因子 PF": "Profit factor", "无亏损样本": "No losing trades", "保护状态": "Protection", "空仓/待成交": "Flat / pending", "ATR跟踪": "ATR trailing", "初始保护": "Initial protection", "信号状态": "Signal status", "预热": "Warming up", "高周期无效": "Invalid higher timeframe", "时段禁入": "Outside entry session",
	} {
		if _, exists := en[zh]; !exists {
			en[zh] = english
		}
	}
}
