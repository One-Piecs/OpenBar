package main

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"candle/lang"
	"candle/market"
	"candle/pine"
	"candle/wave"
)

var waveIndicator = indKind{
	key:      "wave",
	short:    "EW",
	name:     "艾略特波浪",
	alias:    "Elliott Wave 波浪 推动浪 调整浪 斐波那契 auto fib",
	category: structureCategory,
	decimals: -1,
	params: []paramDef{
		{name: "灵敏度", kind: paramChoice, opts: []option{
			{"0", "标准"}, {"1", "精细"}, {"2", "宏观"}, {"3", "自定义"},
		}},
		pnum("ATR 周期", 14, 2, 100, 1),
		pnum("最小拐点间隔", 2, 1, 20, 1),
		{name: "显示大一级主浪", kind: paramBool, def: 1},
		{name: "显示当前子浪", kind: paramBool, def: 1},
		{name: "显示未确认拐点", kind: paramBool, def: 1},
		{name: "显示斐波那契", kind: paramBool, def: 1},
		{name: "显示条件走势", kind: paramBool, def: 1},
		{name: "显示防守线", kind: paramBool, def: 1},
		{name: "允许 ETF 重叠容差", kind: paramBool, def: 0, tip: "非标准波浪规则：仅对 ETF 允许 4 浪最多 3% 回踩进入 1 浪区间"},
		pnum("线宽", 1.6, 1, 4, 0.2),
		pnum("透明度 %", 85, 20, 100, 5),
		{name: "价格尺度", kind: paramChoice, opts: []option{
			{"0", "自动"}, {"1", "线性"}, {"2", "对数"},
		}, tip: "自动：价格跨度达 10 倍以上（如合股/杠杆 ETF）时自动切换对数百分比波浪计算"},
	},
}

var autoFibIndicator = indKind{
	key:      "autofib",
	short:    "AutoFib",
	name:     "自动斐波那契",
	alias:    "Auto Fibonacci 自动黄金分割 回撤 扩展 fib",
	category: "趋势",
	decimals: -1,
	params: []paramDef{
		{name: "灵敏度", kind: paramChoice, opts: []option{
			{"0", "标准"}, {"1", "精细"}, {"2", "宏观"}, {"3", "自定义"},
		}},
		pnum("ATR 周期", 14, 2, 100, 1),
		{name: "显示黄金分割区", kind: paramBool, def: 1},
		{name: "显示扩展位", kind: paramBool, def: 1},
		{name: "显示价格标签", kind: paramBool, def: 1},
		{name: "允许 ETF 重叠容差", kind: paramBool, def: 0, tip: "非标准波浪规则：仅对 ETF 允许 4 浪最多 3% 回踩进入 1 浪区间"},
		{name: "价格尺度", kind: paramChoice, opts: []option{
			{"0", "自动"}, {"1", "线性"}, {"2", "对数"},
		}, tip: "自动：价格跨度达 10 倍以上（如合股/杠杆 ETF）时自动切换对数百分比波浪计算"},
	},
}

// waveScaleForChoice maps the 价格尺度 parameter index to a wave.ScaleMode.
func waveScaleForChoice(idx int) wave.ScaleMode {
	switch idx {
	case 1:
		return wave.ScaleLinear
	case 2:
		return wave.ScaleLog
	default:
		return wave.ScaleAuto
	}
}

func scaleChoiceOf(ind *indicator, idx int) int {
	if ind == nil || len(ind.Params) <= idx {
		return 0
	}
	return int(ind.Params[idx])
}

// waveScaleChoice is the inverse of waveScaleForChoice.
func waveScaleChoice(m wave.ScaleMode) float64 {
	switch m {
	case wave.ScaleLinear:
		return 1
	case wave.ScaleLog:
		return 2
	}
	return 0
}

// waveSeriesState stores computed Elliott Wave results, async tracking, and snapshot/replay state per chart series.
type waveSeriesState struct {
	result           wave.AnalysisResult
	hasResult        bool
	localResult      wave.AnalysisResult
	hasLocal         bool
	busy             bool
	syncKey          string
	waitReason       string // explicit non-worker state
	retryKey         string
	retryAfter       time.Time
	requestSeq       uint64
	latestRequestID  uint64
	activeRequestID  uint64
	pendingRequest   *waveAnalysisRequest
	resultRequestID  uint64
	resultGen        int
	resultReplayGen  int
	resultSymbol     string
	resultInterval   string
	resultSession    string
	resultAdjustment string
	resultDataSource string
	latestConfigHash string
	latestDataRev    string
	cancel           context.CancelFunc
	detached         bool
	err              string
	updatedAt        time.Time
	mtfLoaded        bool
	usedReplay       bool
	snapshot         *waveSnapshot
	snapshotKey      string
	snapshotHist     []waveSnapshot
	snapshotErr      string
	replay           map[string]waveSnapshot
	replayHist       map[string][]waveSnapshot
	replayThru       int64
	hasConfluence    bool
	confluenceErr    string
	confluenceKey    string
	confluenceRes    chanWaveConfluenceResult
	hasConfluenceRes bool
}

// waveAnalysisRequest freezes the chart and replay identity for one MTF request.
// RawClosed is copied on the UI thread before the request reaches a worker.
type waveAnalysisRequest struct {
	RequestID        uint64
	IndicatorID      int64
	ChartGeneration  int
	ReplayGeneration int
	InputEpoch       uint64
	Symbol           string
	Interval         string
	Session          string
	Adjustment       string
	DataSource       string
	Config           wave.Config
	ConfigHash       string
	DataRevision     string
	AsOf             time.Time
	ReplayAt         int64
	RawClosed        []market.Bar
}

func (a *application) waveOverlayRange(ind *indicator, s *series, lo, hi *float64, log bool) {
	res, ok := a.displayWaveResult(s)
	if !ok || waveReferenceOnly(s,res) || *lo >= *hi {
		return
	}
	row := res.Levels[a.selectedWaveDegree(res)]
	if row == nil {
		return
	}
	addNear := func(v float64) {
		if v <= 0 || math.IsNaN(v) || math.IsInf(v, 0) {
			return
		}
		if log && v <= 0 {
			return
		}
		span := *hi - *lo
		if v >= *lo-span*0.45 && v <= *hi+span*0.45 {
			*lo = min(*lo, v)
			*hi = max(*hi, v)
		}
	}
	if ind.Kind == "wave" && (len(ind.Params) <= 8 || ind.Params[8] != 0) {
		for _, b := range row.Constraints {
			addNear(b.Price)
		}
	}
	if row.Fibonacci != nil && ((ind.Kind == "wave" && (len(ind.Params) <= 6 || ind.Params[6] != 0)) || ind.Kind == "autofib") {
		if row.Fibonacci.HasGoldenZone {
			addNear(row.Fibonacci.GoldenZone[0])
			addNear(row.Fibonacci.GoldenZone[1])
		}
	}
	if ind.Kind == "wave" && (len(ind.Params) <= 7 || ind.Params[7] != 0) {
		for i, sc := range row.Scenarios {
			if i >= 3 || a.waveScenarioHidden[i] || !sc.Visible || len(sc.Points) == 0 {
				continue
			}
			addNear(sc.Points[len(sc.Points)-1].Value)
		}
	}
}

func (a *application) activeWaveResult(s *series) (wave.AnalysisResult, bool) {
	if s == nil || s.wave == nil {
		return wave.AnalysisResult{}, false
	}
	if s.wave.hasResult && s.wave.resultRequestID == s.wave.latestRequestID {
		return s.wave.result, true
	}
	if s.wave.hasLocal {
		return s.wave.localResult, true
	}
	return wave.AnalysisResult{}, false
}

func (a *application) waveResultMatchesContext(s *waveSeriesState) bool {
	if s == nil || !s.hasResult {
		return false
	}
	if s.resultGen != a.gen || s.resultReplayGen != a.analysisReplayGen {
		return false
	}
	if s.resultSymbol != "" && a.symbol != "" && s.resultSymbol != a.symbol {
		return false
	}
	if s.resultInterval != "" && s.resultInterval != a.interval {
		return false
	}
	if s.resultSession != "" && s.resultSession != analysisSessionTag(a, a.symbol) {
		return false
	}
	if s.resultAdjustment != "" && s.resultAdjustment != waveAdjustmentTag(a, a.symbol) {
		return false
	}
	if s.resultDataSource != "" && s.resultDataSource != waveSourceTag(a, a.symbol) {
		return false
	}
	return true
}

func (a *application) waveResultRefreshing(s *waveSeriesState) bool {
	return s != nil && (s.busy || (s.syncKey == "" && s.err == "")) && a.waveResultMatchesContext(s)
}

// displayWaveResult keeps the previous same-context MTF result visible while
// an async refresh is in flight so the Wave tab and chart overlay do not
// collapse or reset scroll position on closed-bar or preset updates.
func (a *application) displayWaveResult(s *series) (wave.AnalysisResult, bool) {
	if s == nil || s.wave == nil {
		return wave.AnalysisResult{}, false
	}
	if s.wave.resultRequestID == s.wave.latestRequestID && a.waveResultMatchesContext(s.wave) {
		return s.wave.result, true
	}
	if a.waveResultRefreshing(s.wave) {
		return s.wave.result, true
	}
	if s.wave.hasLocal {
		return s.wave.localResult, true
	}
	return wave.AnalysisResult{}, false
}

// A rejected full history also limits the local fallback. Do not let
// failure restore projections that were disabled for successful recovery.
func waveVendorHistoryFailed(s *waveSeriesState)bool{
	if s==nil{return false}
	line,_,_:=strings.Cut(s.err,"\n")
	return strings.HasPrefix(line,"wave daily history: ")&&waveCanRecoverRecentDaily(strings.TrimPrefix(line,"wave daily history: "))
}
func waveReferenceOnly(s *series,res wave.AnalysisResult)bool{
	return res.HistoryLimited||(s!=nil&&waveVendorHistoryFailed(s.wave))
}

func waveAnalysisStatus(s *waveSeriesState) string {
	if s == nil {
		return "波浪分析加载中"
	}
	if s.waitReason != "" {
		return s.waitReason
	}
	if s.hasResult && s.resultRequestID == s.latestRequestID {
		if s.result.HistoryLimited{return "波浪历史受限 · 仅供参考"}
		return "波浪多周期分析就绪"
	}
	if s.busy {
		if s.hasResult || s.mtfLoaded {
			return "波浪结果等待更新"
		}
		return "波浪分析加载中"
	}
	if s.err != "" {
		if waveVendorHistoryFailed(s){return "历史校验失败，已暂停自动重试"}
		return "波浪多周期分析失败，可重试"
	}
	if s.hasResult && s.resultRequestID != s.latestRequestID {
		return "波浪结果已过期"
	}
	if s.hasLocal {
		return "仅有当前周期分析结果"
	}
	return "波浪分析等待启动"
}

// acceptWaveAnalysisResult is the single commit gate for asynchronous results.
// Cache and UI state are changed only after the complete request identity matches.
func (a *application) acceptWaveAnalysisResult(s *series, request waveAnalysisRequest, key waveAnalysisKey, result *wave.AnalysisResult, err error, updatedAt time.Time) bool {
	if s == nil || s.wave == nil || s.wave.detached || request.RequestID == 0 || request.RequestID != s.wave.latestRequestID ||
		request.ChartGeneration != a.gen || request.ReplayGeneration != a.analysisReplayGen ||
		request.InputEpoch != a.waveData.symbolEpoch(request.Symbol) ||
		(request.Symbol != "" && a.symbol != "" && request.Symbol != a.symbol) ||
		(request.Interval != "" && a.interval != "" && request.Interval != a.interval) ||
		(s.wave.latestConfigHash != "" && request.ConfigHash != s.wave.latestConfigHash) ||
		(s.wave.latestDataRev != "" && request.DataRevision != s.wave.latestDataRev) {
		return false
	}
	if request.IndicatorID != 0 && len(a.series) > 0 {
		if cur, ok := a.series[request.IndicatorID]; ok && cur != s {
			return false
		}
	}
	if err != nil {
		s.wave.err = err.Error()
		s.wave.resultRequestID = 0
		s.wave.retryKey = s.wave.syncKey
		s.wave.retryAfter = time.Now().Add(waveFailureBackoff)
		if request.ReplayAt==0&&waveVendorHistoryFailed(s.wave){
			s.wave.mtfLoaded=false
			s.wave.hasResult=false
			a.waveData.rememberPanelFailure(wavePanelFailureKey(request.Symbol,request.Session,request.Adjustment,request.DataSource),s.wave.err,time.Now().Add(time.Duration(a.clock)*time.Millisecond))
			// Keep the input key committed: repainting the same input is
			// not a retry event. New input checks the shared panel gate.
			return true
		}
		s.wave.syncKey = ""
		return true
	}
	if result == nil {
		return false
	}
	s.wave.result = *result
	s.wave.hasResult = true
	s.wave.resultRequestID = request.RequestID
	s.wave.resultGen = request.ChartGeneration
	s.wave.resultReplayGen = request.ReplayGeneration
	s.wave.resultSymbol = request.Symbol
	s.wave.resultInterval = request.Interval
	s.wave.resultSession = request.Session
	s.wave.resultAdjustment = request.Adjustment
	s.wave.resultDataSource = request.DataSource
	s.wave.mtfLoaded = !result.HistoryLimited
	s.wave.err = ""
	s.wave.retryKey = ""
	s.wave.retryAfter = time.Time{}
	s.wave.updatedAt = updatedAt
	if !result.HistoryLimited {a.waveData.putCachedAnalysis(key, *result)}
	return true
}

func wavePresetForChoice(idx int) wave.Preset {
	switch idx {
	case 1:
		return wave.PresetFine
	case 2:
		return wave.PresetMacro
	case 3:
		return wave.PresetCustom
	default:
		return wave.PresetStandard
	}
}

func waveChoiceForPreset(p wave.Preset) float64 {
	switch p {
	case wave.PresetFine:
		return 1
	case wave.PresetMacro:
		return 2
	case wave.PresetCustom:
		return 3
	default:
		return 0
	}
}

func syncAndMigrateWaveIndicator(ind *indicator) {
	if ind == nil || (ind.Kind != "wave" && ind.Kind != "autofib") {
		return
	}
	isWave := ind.Kind == "wave"
	if ind.Wave == nil || ind.Wave.SchemaVersion < waveIndicatorConfigVersion {
		// Migrate legacy Params-only indicator records once while preserving PresetCustom.
		choiceIdx := 0
		if len(ind.Params) > 0 {
			choiceIdx = int(ind.Params[0])
		}
		preset := wavePresetForChoice(choiceIdx)
		baseCfg := wave.ConfigForPreset(preset)
		wc := &waveIndicatorConfig{
			SchemaVersion: waveIndicatorConfigVersion,
			BasePreset:    preset,
			Overrides:     map[string]bool{},
		}
		if len(ind.Params) > 1 && ind.Params[1] >= 2 {
			atr := int(ind.Params[1])
			if atr != baseCfg.ATRLength {
				wc.ATRLength = atr
				wc.Overrides["atr_length"] = true
			}
		}
		if isWave {
			if len(ind.Params) > 2 && ind.Params[2] >= 1 {
				minGap := int(ind.Params[2])
				// Legacy saved Fine indicators copied generic default MinGap=2 without tracking overrides.
				if !(preset == wave.PresetFine && minGap == int(waveIndicator.params[2].def)) && minGap != baseCfg.MinGap {
					wc.MinGap = minGap
					wc.Overrides["min_gap"] = true
				}
			}
			if len(ind.Params) > 9 && ind.Params[9] != 0 {
				wc.AllowETFOverlap = true
				wc.Overrides["allow_etf_overlap"] = true
			}
			if len(ind.Params) > 12 && int(ind.Params[12]) != 0 {
				wc.ScaleMode = waveScaleForChoice(int(ind.Params[12]))
				wc.Overrides["scale_mode"] = true
			}
		} else {
			if len(ind.Params) > 5 && ind.Params[5] != 0 {
				wc.AllowETFOverlap = true
				wc.Overrides["allow_etf_overlap"] = true
			}
			if len(ind.Params) > 6 && int(ind.Params[6]) != 0 {
				wc.ScaleMode = waveScaleForChoice(int(ind.Params[6]))
				wc.Overrides["scale_mode"] = true
			}
		}
		if len(wc.Overrides) == 0 {
			wc.Overrides = nil
		}
		ind.Wave = wc
	}

	wc := ind.Wave
	if wc.BasePreset == "" {
		wc.BasePreset = wave.PresetStandard
	}
	baseCfg := wave.ConfigForPreset(wc.BasePreset)
	if len(ind.Params) > 0 {
		ind.Params[0] = waveChoiceForPreset(wc.BasePreset)
	}
	if len(ind.Params) > 1 {
		atr := baseCfg.ATRLength
		if wc.Overrides["atr_length"] && wc.ATRLength >= 2 {
			atr = wc.ATRLength
		}
		ind.Params[1] = float64(atr)
	}
	if isWave {
		if len(ind.Params) > 2 {
			mg := baseCfg.MinGap
			if wc.Overrides["min_gap"] && wc.MinGap >= 1 {
				mg = wc.MinGap
			}
			ind.Params[2] = float64(mg)
		}
		if len(ind.Params) > 9 {
			if wc.Overrides["allow_etf_overlap"] {
				ind.Params[9] = map[bool]float64{true: 1, false: 0}[wc.AllowETFOverlap]
			}
		}
		if len(ind.Params) > 12 {
			if wc.Overrides["scale_mode"] {
				ind.Params[12] = waveScaleChoice(wc.ScaleMode)
			}
		}
	} else {
		if len(ind.Params) > 5 && wc.Overrides["allow_etf_overlap"] {
			ind.Params[5] = map[bool]float64{true: 1, false: 0}[wc.AllowETFOverlap]
		}
		if len(ind.Params) > 6 && wc.Overrides["scale_mode"] {
			ind.Params[6] = waveScaleChoice(wc.ScaleMode)
		}
	}
}

func switchWaveIndicatorPreset(ind *indicator, preset wave.Preset) {
	if ind == nil || (ind.Kind != "wave" && ind.Kind != "autofib") {
		return
	}
	ind.fix()
	wc := ind.Wave
	wc.BasePreset = preset
	// Clearing preset-derived parameter overrides lets non-overridden settings adopt the new preset.
	delete(wc.Overrides, "atr_length")
	delete(wc.Overrides, "min_gap")
	delete(wc.Overrides, "factors")
	wc.ATRLength = 0
	wc.MinGap = 0
	wc.Factors = nil
	if len(wc.Overrides) == 0 {
		wc.Overrides = nil
	}
	syncAndMigrateWaveIndicator(ind)
}

func resetWaveIndicatorToPreset(ind *indicator) {
	if ind == nil || (ind.Kind != "wave" && ind.Kind != "autofib") {
		return
	}
	ind.fix()
	preset := ind.Wave.BasePreset
	ind.Wave = &waveIndicatorConfig{
		SchemaVersion: waveIndicatorConfigVersion,
		BasePreset:    preset,
	}
	baseCfg := wave.ConfigForPreset(preset)
	if len(ind.Params) > 9 && ind.Kind == "wave" {
		ind.Params[9] = map[bool]float64{true: 1, false: 0}[baseCfg.AllowETFOverlap]
	}
	if len(ind.Params) > 12 && ind.Kind == "wave" {
		ind.Params[12] = 0
	}
	if len(ind.Params) > 5 && ind.Kind == "autofib" {
		ind.Params[5] = map[bool]float64{true: 1, false: 0}[baseCfg.AllowETFOverlap]
	}
	if len(ind.Params) > 6 && ind.Kind == "autofib" {
		ind.Params[6] = 0
	}
	syncAndMigrateWaveIndicator(ind)
}

func applyWaveIndicatorParamChange(ind *indicator, j int, newVal float64) {
	if ind == nil || (ind.Kind != "wave" && ind.Kind != "autofib") {
		return
	}
	if ind.Wave == nil {
		ind.fix()
	}
	if len(ind.Params) > j {
		ind.Params[j] = newVal
	}
	if j == 0 {
		switchWaveIndicatorPreset(ind, wavePresetForChoice(int(newVal)))
		return
	}
	wc := ind.Wave
	if wc.Overrides == nil {
		wc.Overrides = map[string]bool{}
	}
	switch {
	case j == 1:
		wc.ATRLength = int(newVal)
		wc.Overrides["atr_length"] = true
	case ind.Kind == "wave" && j == 2:
		wc.MinGap = int(newVal)
		wc.Overrides["min_gap"] = true
	case (ind.Kind == "wave" && j == 9) || (ind.Kind == "autofib" && j == 5):
		wc.AllowETFOverlap = newVal != 0
		wc.Overrides["allow_etf_overlap"] = true
	case (ind.Kind == "wave" && j == 12) || (ind.Kind == "autofib" && j == 6):
		wc.ScaleMode = waveScaleForChoice(int(newVal))
		wc.Overrides["scale_mode"] = true
	}
}

func syncDirectWaveParamEdits(ind *indicator) {
	if ind == nil || ind.Wave == nil {
		return
	}
	raw := slices.Clone(ind.Params)
	wc := ind.Wave
	baseCfg := wave.ConfigForPreset(wc.BasePreset)
	expATR := baseCfg.ATRLength
	if wc.Overrides["atr_length"] && wc.ATRLength >= 2 {
		expATR = wc.ATRLength
	}
	expGap := baseCfg.MinGap
	if wc.Overrides["min_gap"] && wc.MinGap >= 1 {
		expGap = wc.MinGap
	}
	expOverlap := wc.Overrides["allow_etf_overlap"] && wc.AllowETFOverlap
	expScale := 0
	if wc.Overrides["scale_mode"] {
		expScale = int(waveScaleChoice(wc.ScaleMode))
	}

	presetSwitched := len(raw) > 0 && int(raw[0]) != int(waveChoiceForPreset(wc.BasePreset))
	if presetSwitched {
		switchWaveIndicatorPreset(ind, wavePresetForChoice(int(raw[0])))
	}
	if len(raw) > 1 && int(raw[1]) != expATR && raw[1] >= 2 {
		applyWaveIndicatorParamChange(ind, 1, raw[1])
	}
	if ind.Kind == "wave" && len(raw) > 2 && int(raw[2]) != expGap && raw[2] >= 1 {
		applyWaveIndicatorParamChange(ind, 2, raw[2])
	}
	ovIdx, scIdx := 9, 12
	if ind.Kind == "autofib" {
		ovIdx, scIdx = 5, 6
	}
	if len(raw) > ovIdx && (raw[ovIdx] != 0) != expOverlap {
		applyWaveIndicatorParamChange(ind, ovIdx, raw[ovIdx])
	}
	if len(raw) > scIdx && int(raw[scIdx]) != expScale {
		applyWaveIndicatorParamChange(ind, scIdx, raw[scIdx])
	}
}

// waveConfigFromIndicator resolves effective Elliott Wave config in 4 precedence layers:
// 1) Engine defaults, 2) BasePreset table (or prefs for PresetCustom), 3) Global prefs ratios/scale,
// 4) Per-indicator explicit overrides in ind.Wave.
func waveConfigFromIndicator(ind *indicator, prefs wavePrefs) wave.Config {
	if ind == nil {
		return prefs.toWaveConfig()
	}
	copyInd := cloneIndicator(*ind)
	if copyInd.Wave != nil && copyInd.Wave.SchemaVersion >= waveIndicatorConfigVersion {
		syncDirectWaveParamEdits(&copyInd)
	}
	copyInd.fix()
	wc := copyInd.Wave
	preset := wave.PresetStandard
	if wc != nil && wc.BasePreset != "" {
		preset = wc.BasePreset
	}

	var cfg wave.Config
	if preset == wave.PresetCustom {
		cfg = prefs.toWaveConfig()
	} else {
		cfg = wave.ConfigForPreset(preset)
		if len(prefs.RetracementRatios) > 0 {
			cfg.RetracementRatios = slices.Clone(prefs.RetracementRatios)
		}
		if len(prefs.ExtensionRatios) > 0 {
			cfg.ExtensionRatios = slices.Clone(prefs.ExtensionRatios)
		}
		if len(prefs.Degrees) > 0 {
			degs := make([]wave.Degree, 0, len(prefs.Degrees))
			for _, d := range prefs.Degrees {
				degs = append(degs, wave.Degree(d))
			}
			cfg.Degrees = degs
		}
		cfg.AllowETFOverlap = prefs.AllowETFOverlap
		cfg.EnableIntradayExt = prefs.EnableIntradayExt
		cfg.IncludeProvisional = prefs.IncludeProvisional
		if prefs.ScaleMode != "" {
			cfg.ScaleMode = wave.NormalizeScaleMode(prefs.ScaleMode)
		}
	}

	if wc != nil {
		if wc.Overrides["atr_length"] && wc.ATRLength >= 2 {
			cfg.ATRLength = wc.ATRLength
		}
		if wc.Overrides["min_gap"] && wc.MinGap >= 1 {
			cfg.MinGap = wc.MinGap
		}
		if wc.Overrides["factors"] && len(wc.Factors) > 0 {
			for d, v := range wc.Factors {
				if v >= 0.2 && v <= 8.0 {
					cfg.Factors[d] = v
				}
			}
		}
		if wc.Overrides["degrees"] && len(wc.Degrees) > 0 {
			cfg.Degrees = slices.Clone(wc.Degrees)
		}
		if wc.Overrides["allow_etf_overlap"] {
			cfg.AllowETFOverlap = wc.AllowETFOverlap
		}
		if wc.Overrides["retracement_ratios"] && len(wc.RetracementRatios) > 0 {
			cfg.RetracementRatios = slices.Clone(wc.RetracementRatios)
		}
		if wc.Overrides["extension_ratios"] && len(wc.ExtensionRatios) > 0 {
			cfg.ExtensionRatios = slices.Clone(wc.ExtensionRatios)
		}
		if wc.Overrides["enable_intraday_ext"] {
			cfg.EnableIntradayExt = wc.EnableIntradayExt
		}
		if wc.Overrides["include_provisional"] {
			cfg.IncludeProvisional = wc.IncludeProvisional
		}
		if wc.Overrides["scale_mode"] && wc.ScaleMode != "" {
			cfg.ScaleMode = wave.NormalizeScaleMode(string(wc.ScaleMode))
		}
	}
	return cfg.Validate()
}

func chartWaveDegree(interval string) wave.Degree {
	switch strings.TrimSpace(interval) {
	case "3M", "quarter":
		return wave.Degree3M
	case "1M", "M", "1mth", "month":
		return wave.Degree1M
	case "1w", "1W", "W":
		return wave.Degree1W
	case "1d", "1D", "D":
		return wave.Degree1D
	case "4h", "4H", "240":
		return wave.Degree4H
	case "1h", "1H", "60":
		return wave.Degree1H
	case "30m", "30":
		return wave.Degree30m
	case "15m", "15":
		return wave.Degree15m
	case "5m", "5":
		return wave.Degree5m
	case "1m", "1":
		return wave.Degree1m
	default:
		return ""
	}
}

func (a *application) selectedWaveDegree(res wave.AnalysisResult) wave.Degree {
	if a.waveDegree != "" {
		if row, ok := res.Levels[a.waveDegree]; ok && row != nil && !row.Skipped {
			return a.waveDegree
		}
	}
	pref := chartWaveDegree(a.interval)
	if pref != "" {
		if row, ok := res.Levels[pref]; ok && row != nil && !row.Skipped && len(row.Bars) > 0 {
			return pref
		}
	}
	for i := len(res.Order) - 1; i >= 0; i-- {
		d := res.Order[i]
		if row := res.Levels[d]; row != nil && !row.Skipped && len(row.Bars) > 0 {
			return d
		}
	}
	if pref != "" {
		return pref
	}
	return wave.Degree1D
}

func waveLocalFallback(rawClosed []market.Bar, symbol, interval, session, adj string, cfg wave.Config, observedAt, asOf time.Time) (wave.AnalysisResult, bool) {
	if len(rawClosed) == 0 {
		return wave.AnalysisResult{}, false
	}
	deg := chartWaveDegree(interval)
	if deg == "" || (!slices.Contains(wave.StandardDegrees, deg) && !cfg.EnableIntradayExt) {
		return wave.AnalysisResult{}, false
	}
	iv, ok := intervalOf(interval)
	ivMs := iv.ms
	if !ok || ivMs <= 0 {
		ivMs = 3_600_000
	}
	calName := wave.CalendarForSymbol(symbol)
	cal := wave.LookupCalendar(calName)
	if cal.Name == "UNSUPPORTED" {
		return wave.AnalysisResult{}, false
	}
	rawBars := marketBarsToWaveRawForSession(rawClosed, ivMs, "chart", calName, session, interval)

	if waveIntervalIsDaily(interval) && !cfg.EnableIntradayExt {
		res, err := wave.Analyze(wave.AnalysisInput{
			Symbol:     symbol,
			Calendar:   calName,
			Session:    session,
			Adjustment: adj,
			ObservedAt: observedAt,
			AsOf:       asOf,
			Daily:      rawBars,
		}, cfg)
		if err == nil {
			return res, true
		}
	}

	loc := cal.Loc
	if loc == nil {
		loc = time.UTC
		if in, found := market.InstrumentOf(symbol); found && in.Loc != nil {
			loc = in.Loc
		}
	}
	wbars := make([]wave.Bar, 0, len(rawClosed))
	rawValid := make([]wave.RawBar, 0, len(rawClosed))
	for i, b := range rawClosed {
		ct, closeOK := ivMsToWaveCloseForSession(calName, session, interval, b.T)
		if !closeOK {
			continue
		}
		lbl := wave.UTCLabel(time.UnixMilli(ct).UTC())
		if ivMs >= 86_400_000 {
			if b.T%86_400_000 == 0 {
				lbl = time.UnixMilli(b.T).UTC().Format("2006-01-02")
			} else {
				lbl = time.UnixMilli(b.T).In(loc).Format("2006-01-02")
			}
		}
		rawValid = append(rawValid, rawBars[i])
		wbars = append(wbars, wave.Bar{
			Time: b.T, CloseTime: ct, Label: lbl, PeriodEnd: lbl,
			Open: b.O, High: b.H, Low: b.L, Close: b.C, Volume: b.V,
			HighOn: lbl, LowOn: lbl, HighTime: b.T, LowTime: b.T, Session: b.Session,
		})
	}
	if len(wbars) == 0 {
		return wave.AnalysisResult{}, false
	}
	useLog, spanRatio := cfg.ResolveLogScale(rawValid)
	scaleUsed := wave.ScaleLinear
	if useLog {
		scaleUsed = wave.ScaleLog
	}
	atrMap := wave.WilderATRWithScale(wbars, cfg.ATRLength, useLog)
	det := wave.DetectWithScale(wbars, cfg.Factor(deg), cfg.MinGap, cfg.ATRLength, nil, atrMap, useLog)
	path := make([]wave.ChartPoint, len(det.Pivots))
	for i, p := range det.Pivots {
		path[i] = wave.ChartPoint{Time: p.Time, Date: p.Time, EventTime: p.EventTime, Value: p.Price, State: "counted", AvailableSince: p.ConfirmedAt}
	}
	var pendPath []wave.ChartPoint
	if det.Pending != nil && len(path) > 0 {
		pendPath = []wave.ChartPoint{
			path[len(path)-1],
			{Time: det.Pending.Time, Date: det.Pending.Time, EventTime: det.Pending.EventTime, Value: det.Pending.Price},
		}
	}

	var active *wave.ActiveWave
	var marks []wave.WaveMark
	var bounds []wave.Boundary
	var breach *wave.BreachInfo
	var fib *wave.FibRuler
	var scens []wave.Scenario
	status := "insufficient"
	msg := lang.T("还没出现幅度足够大的反转，先等收盘确认。")

	overlap := cfg.ActiveOverlap(symbol, "")
	opts := wave.RootCandidatesWithScale(det.Pivots, overlap, useLog, nil)
	var cnt *wave.Count
	if len(opts) > 0 {
		pickedIdx := -1
		for i, cand := range opts {
			if cand.Violation != "" {
				continue
			}
			candBounds := wave.BoundsForWithScale(cand, deg, overlap, useLog)
			candOrig := cand.Points[len(cand.Points)-1]
			candBreached := false
			for _, b := range wbars {
				if b.Time <= candOrig.EventTime {
					continue
				}
				for _, bnd := range candBounds {
					if bnd.Breached(b.Low, b.High) {
						candBreached = true
						break
					}
				}
				if candBreached {
					break
				}
			}
			if !candBreached {
				pickedIdx = i
				break
			}
		}
		if pickedIdx < 0 {
			pickedIdx = 0
		}
		c := opts[pickedIdx]
		if c.Done() == len(c.Labels) && len(det.Pivots) > 0 && c.Points[len(c.Points)-1] == det.Pivots[len(det.Pivots)-1] {
			nextLbls := wave.ImpulseLabels
			if slices.Equal(c.Labels, wave.ImpulseLabels) {
				nextLbls = wave.CorrectionLabels
			}
			c = wave.ReadCountWithScale(c.Points[len(c.Points)-1:], -c.Direction, nextLbls, overlap, useLog)
		}
		cnt = &c
		for i := 0; i < len(c.Labels) && i+1 < len(c.Points); i++ {
			pt := c.Points[i+1]
			marks = append(marks, wave.WaveMark{
				ChartPoint:     wave.ChartPoint{Time: pt.Time, Date: pt.Time, EventTime: pt.EventTime, Value: pt.Price},
				Label:          c.Labels[i],
				Kind:           pt.Kind,
				AvailableSince: pt.ConfirmedAt,
			})
		}
		if c.Done() < len(c.Labels) {
			d := c.Direction
			if c.Done()%2 != 0 {
				d = -d
			}
			bounds = wave.BoundsForWithScale(c, deg, overlap, useLog)
			orig := c.Points[len(c.Points)-1]
			active = &wave.ActiveWave{
				Level:            deg,
				Label:            c.Labels[c.Done()],
				Direction:        d,
				Phase:            "subdivision",
				AnchorStartTime:  orig.Time,
				AnchorStartPrice: orig.Price,
				ChartTime:        orig.Time,
				AvailableSince:   orig.ConfirmedAt,
				Invalidation:     bounds[0],
			}
			for _, b := range wbars {
				if b.Time <= orig.EventTime {
					continue
				}
				for _, bnd := range bounds {
					if bnd.Breached(b.Low, b.High) {
						breach = &wave.BreachInfo{
							Boundary: bnd, Date: b.Label, BreachTime: b.CloseTime,
						}
						break
					}
				}
				if breach != nil {
					break
				}
			}
			switch {
			case c.Violation != "":
				status = "conflict"
				msg = c.Violation
			case breach != nil:
				status = "invalidated"
				msg = fmt.Sprintf("%s 已破位防守价 %.2f，这段走势要重看。", breach.Date, breach.Price)
			case c.Done() == 0:
				status = "provisional"
				msg = "目前先看这个起点，等下一次转折来确认。"
			default:
				status = "active"
				msg = "这段还在走，等收盘后确认下一次转折。"
			}
		}
	}

	if len(det.Pivots) >= 2 {
		pA, pB := det.Pivots[len(det.Pivots)-2], det.Pivots[len(det.Pivots)-1]
		fib = wave.BuildRulerWithScale(
			wave.FibPoint{Time: pA.Time, Price: pA.Price, ChartTime: pA.Time},
			wave.FibPoint{Time: pB.Time, Price: pB.Price, ChartTime: pB.Time},
			wbars[len(wbars)-1].Close, "confirmed_swing", true, pB.ConfirmedAt,
			cfg.RetracementRatios, cfg.ExtensionRatios, useLog,
		)
	}

	futureDates := waveFutureDates(calName, session, interval, ivMs, wbars[len(wbars)-1], 12)

	var atrPtr *float64
	if det.HasATR {
		v := det.ATR
		atrPtr = &v
	}
	if cnt != nil && active != nil && len(bounds) > 0 {
		obsExt := wbars[len(wbars)-1].Close
		for i := len(wbars) - 1; i >= 0 && wbars[i].Label > active.AnchorStartTime; i-- {
			if active.Direction > 0 && wbars[i].High > obsExt {
				obsExt = wbars[i].High
			}
			if active.Direction <= 0 && wbars[i].Low < obsExt {
				obsExt = wbars[i].Low
			}
		}
		conflictMsg := ""
		if cnt != nil {
			conflictMsg = cnt.Violation
		}
		scens = wave.ProjectionsWithScale(wbars[len(wbars)-1].Label, wbars[len(wbars)-1].Close, futureDates, *cnt, active, bounds, atrPtr, nil, breach, conflictMsg, &obsExt, det.Pivots, "", active.AvailableSince, useLog)
	} else {
		scens = wave.Waiting(msg, "")
	}

	row := &wave.LevelResult{
		Level:         deg,
		Label:         deg.LabelCN(),
		Status:        status,
		Message:       msg,
		ClosedBars:    len(wbars),
		Bars:          wbars,
		PivotCount:    len(det.Pivots),
		Pivots:        det.Pivots,
		Pending:       det.Pending,
		ConfirmedPath: path,
		PendingPath:   pendPath,
		WaveMarks:     marks,
		Active:        active,
		Constraints:   bounds,
		Breach:        breach,
		Scenarios:     scens,
		FutureDates:   futureDates,
		ATR14:         atrPtr,
		Fibonacci:     fib,
	}
	wave.DescribeScenarios(row, fib, nil)

	provenance := "live_observed"
	if asOf.Before(observedAt) {
		provenance = "replay_reconstructed"
	}
	res := wave.AnalysisResult{
		Symbol:           symbol,
		Calendar:         calName,
		CalendarVersion:  wave.CalendarVersion,
		Session:          session,
		Adjustment:       adj,
		AlgorithmVersion: wave.AlgorithmVersion,
		ConfigHash:       cfg.Hash(),
		DataRevision:     wave.ComputeDataRevision(rawBars, nil),
		Timezone:         loc.String(),
		AsOf:             wave.UTCLabel(asOf.UTC()),
		AsOfMs:           asOf.UnixMilli(),
		ObservedAt:       wave.UTCLabel(observedAt.UTC()),
		DataProvenance:   provenance,
		LatestDate:       wbars[len(wbars)-1].Label,
		LatestClose:      wbars[len(wbars)-1].Close,
		EarliestDate:     wbars[0].Label,
		HighestLevel:     deg,
		Levels:           map[wave.Degree]*wave.LevelResult{deg: row},
		Order:            []wave.Degree{deg},
		ScaleUsed:        scaleUsed,
		ScaleModeVersion: wave.AlgorithmVersion,
		PriceSpanRatio:   spanRatio,
		Factors:          cfg.Factors,
		MinGap:           cfg.MinGap,
		ATRLength:        cfg.ATRLength,
	}
	if active != nil {
		short := deg.LabelCN()
		switch deg {
		case wave.Degree4H:
			short = "4时"
		case wave.Degree1H:
			short = "1时"
		}
		res.Chain = fmt.Sprintf("%s%s", short, strings.ToLower(active.Label))
	}
	return res, true
}

func waveIntervalIsDaily(interval string) bool {
	return interval == "1d"
}

// syncWaveSeries ensures raw-OHLC Elliott Wave state is updated locally (sync)
// and launches bounded deduplicated multi-timeframe analysis asynchronously.
func (a *application) syncWaveSeries(ind *indicator, s *series, rawClosed []market.Bar) {
	if s.wave == nil {
		s.wave = &waveSeriesState{}
	}
	cfg := waveConfigFromIndicator(ind, a.set.Wave)
	session := analysisSessionTag(a, a.symbol)
	adj := waveAdjustmentTag(a, a.symbol)
	dataSource := waveSourceTag(a, a.symbol)
	inputEpoch := a.waveData.symbolEpoch(a.symbol)
	syncKey := fmt.Sprintf("%d|%d|%s|%s|%s|%s|%s|%d|%d|%x|%t|%s",
		a.gen, a.analysisReplayGen, a.symbol, a.interval, session, adj, dataSource,
		inputEpoch, len(rawClosed), analysisBarsHash(rawClosed), a.replay.active, cfg.Hash())
	if s.wave.syncKey == syncKey {
		return
	}
	// Do not turn a failed query into a new worker on every repaint.
	// A changed source, closed input, or configuration may retry immediately.
	if s.wave.retryKey == syncKey && time.Now().Before(s.wave.retryAfter) {
		return
	}
	s.wave.waitReason = ""
	if len(rawClosed) == 0 {
		s.wave.waitReason = "波浪分析等待已闭合K线"
		s.wave.hasLocal = false
		s.wave.hasResult = false
		s.wave.requestSeq++
		s.wave.latestRequestID = s.wave.requestSeq
		s.wave.resultRequestID = 0
		s.wave.pendingRequest = nil
		s.wave.err = ""
		if s.wave.cancel != nil {
			s.wave.cancel()
			s.wave.cancel = nil
		}
		s.wave.syncKey = syncKey
		return
	}

	now := time.Now().Add(time.Duration(a.clock) * time.Millisecond)
	asOf := now
	var replayAt int64
	if a.replay.active {
		calName := wave.CalendarForSymbol(a.symbol)
		if closeAt, ok := ivMsToWaveCloseForSession(calName, session, a.interval, rawClosed[len(rawClosed)-1].T); ok {
			asOf = time.UnixMilli(closeAt).UTC()
		} else {
			asOf = time.UnixMilli(rawClosed[len(rawClosed)-1].T).UTC()
		}
		replayAt = asOf.UnixMilli()
	}

	// Do not carry a local fallback from a previous input or context
	// when the current interval cannot produce one.
	s.wave.hasLocal = false
	if local, ok := waveLocalFallback(rawClosed, a.symbol, a.interval, session, adj, cfg, now, asOf); ok {
		s.wave.localResult = local
		s.wave.hasLocal = true
	}
	if a.waveHubSourceBlocked(a.symbol){
		s.wave.waitReason = "波浪分析等待行情源一致"
		s.wave.err = ""
		s.wave.requestSeq++
		s.wave.latestRequestID=s.wave.requestSeq
		s.wave.resultRequestID=0
		s.wave.hasResult=false
		s.wave.mtfLoaded=false
		s.wave.pendingRequest=nil
		if s.wave.cancel!=nil{s.wave.cancel();s.wave.cancel=nil}
		s.wave.syncKey=syncKey
		return
	}

	// Local structure was refreshed above. Do not spawn another full
	// history worker for this same data identity during a shared failure gate.
	if replayAt==0{
		key:=wavePanelFailureKey(a.symbol,session,adj,dataSource)
		if failed,ok:=a.waveData.panelFailure(key,now);ok{
			s.wave.err=failed.err
			s.wave.hasResult=false
			s.wave.mtfLoaded=false
			s.wave.requestSeq++
			s.wave.latestRequestID=s.wave.requestSeq
			s.wave.resultRequestID=0
			s.wave.pendingRequest=nil
			if s.wave.cancel!=nil{s.wave.cancel();s.wave.cancel=nil}
			s.wave.syncKey=syncKey
			return
		}
	}

	s.wave.requestSeq++
	dataRevision := s.wave.localResult.DataRevision
	request := waveAnalysisRequest{
		RequestID:        s.wave.requestSeq,
		IndicatorID:      ind.ID,
		ChartGeneration:  a.gen,
		ReplayGeneration: a.analysisReplayGen,
		InputEpoch:       a.waveData.symbolEpoch(a.symbol),
		Symbol:           a.symbol,
		Interval:         a.interval,
		Session:          session,
		Adjustment:       adj,
		DataSource:       dataSource,
		Config:           cfg.Clone(),
		ConfigHash:       cfg.Hash(),
		DataRevision:     dataRevision,
		AsOf:             asOf,
		ReplayAt:         replayAt,
		RawClosed:        append([]market.Bar(nil), rawClosed...),
	}
	s.wave.latestRequestID = request.RequestID
	s.wave.latestConfigHash = request.ConfigHash
	s.wave.latestDataRev = request.DataRevision

	// Check MTF analysis cache first before spawning.
	aKey := waveAnalysisKey{
		Symbol:          a.symbol,
		Market:          analysisMarketOf(a.symbol),
		Interval:        a.interval,
		Session:         session,
		Adjustment:      adj,
		Calendar:        wave.CalendarForSymbol(a.symbol),
		CalendarVersion: wave.CalendarVersion,
		DataSource:      request.DataSource,
		AlgoVer:         wave.AlgorithmVersion,
		ConfigHash:      cfg.Hash(),
		ScaleMode:       cfg.ScaleMode,
		ReplayAt:        replayAt,
	}

	s.wave.syncKey = syncKey
	a.syncWaveSnapshot(s, ind, rawClosed, asOf)
	if s.wave.busy {
		s.wave.pendingRequest = &request
		if s.wave.cancel != nil {
			s.wave.cancel()
			s.wave.cancel = nil
		}
		return
	}
	s.wave.pendingRequest = nil

	// Snapshot any already-loaded daily/hourly bars on the main thread to avoid redundant Klines calls.
	var existingDaily, existingHourly []market.Bar
	if dBars, ok := a.existingBarsSnapshot(a.symbol, "1d", replayAt); ok {
		existingDaily = dBars
	}
	if hBars, ok := a.existingBarsSnapshot(a.symbol, "1h", replayAt); ok {
		existingHourly = hBars
	}

	cell := a.cell
	gen := request.ChartGeneration
	rGen := request.ReplayGeneration
	symbol := a.symbol
	replaying := request.ReplayAt != 0
	feed := a.waveFeedFor(symbol)
	mgr := a.waveData
	chartCtx := cell.ctx
	if chartCtx == nil {
		chartCtx = context.Background()
	}
	workerCtx, workerCancel := context.WithTimeout(chartCtx, 15*time.Second)
	s.wave.busy = true
	s.wave.activeRequestID = request.RequestID
	s.wave.cancel = workerCancel
	closedCopy := request.RawClosed
	var result *wave.AnalysisResult
	var analysisErr error
	cacheKey := aKey

	a.spawn(func() {
		defer workerCancel()
		defer func() {
			a.post(func() {
				a.on(cell, func() {
					if s.wave.activeRequestID == request.RequestID {
						s.wave.busy = false
						s.wave.activeRequestID = 0
						s.wave.cancel = nil
					}
					cur, exists := cell.series[ind.ID]
					seriesOK := !s.wave.detached && (!exists || cur == s)
					if cell.gen == gen && cell.analysisReplayGen == rGen && seriesOK {
						defer a.repaintAnalysisResult(cell)
						if a.acceptWaveAnalysisResult(s, request, cacheKey, result, analysisErr, now) && result != nil {
							snapAsOf := asOf
							if result.AsOfMs > 0 {
								snapAsOf = time.UnixMilli(result.AsOfMs).UTC()
							}
							a.syncWaveSnapshot(s, ind, closedCopy, snapAsOf)
						}
					}
					if pending := s.wave.pendingRequest; pending != nil {
						s.wave.pendingRequest = nil
						if !s.wave.busy && seriesOK &&
							pending.ChartGeneration == cell.gen &&
							pending.ReplayGeneration == cell.analysisReplayGen &&
							pending.Symbol == cell.symbol &&
							pending.Interval == cell.interval {
							s.wave.syncKey = ""
							a.syncWaveSeries(ind, s, pending.RawClosed)
						}
					}
				})
			})
		}()

		var dailyRaw []wave.RawBar
		var hourlyRaw []wave.RawBar
		var dailyObs, hourlyObs time.Time
		var dailyErr string
		historyLimited:=false
		historyGap:=""

		// A shared feed holds at most ~1000 daily bars (~3.9y), too few for 3M;
		// fetch deeper history unless the snapshot is already deep.
		if len(existingDaily) >= 2000 {
			dailyRaw = marketBarsToWaveRawForSession(existingDaily, 86_400_000, "sharedFeed", wave.CalendarForSymbol(symbol), session, "1d")
			dailyObs = now
		} else {
			dKey := waveBarKey{Symbol: symbol, Interval: "1d", Session: session, Adjustment: adj, DataSource: request.DataSource, ReplayAt: replayAt}
			endMs := int64(0)
			if replaying {
				endMs = replayAt
			}
			ent := mgr.fetchBarsWithDedupe(workerCtx, feed, dKey, endMs, 2200, 86_400_000, time.Minute, now)
			dailyErr = ent.err
			// Only the interactive panel may request a shorter verified
			// suffix. A distinct key excludes it from full history consumers.
			if pinned,ok:=feed.(market.PinnedHistory);ok&&pinned.Source==market.ChartHub&&!replaying&&waveCanRecoverRecentDaily(ent.err){
				recentKey:=dKey
				recentKey.RecentOnly=true
				var recoveryDetails []string
				for _,count:=range []int{waveRecentDailyLimit,200}{
					if workerCtx.Err()!=nil{break}
					recentKey.RecentCount=count
					recent:=mgr.fetchBarsWithDedupe(workerCtx,feed,recentKey,0,count,86_400_000,time.Minute,now)
					reason:=recent.err
					if reason==""{
						var closed []wave.RawBar
						closed,historyGap,reason=waveRecentDailySuffix(recent.bars,wave.CalendarForSymbol(symbol),request.AsOf,true)
						if reason==""{dailyRaw=closed;dailyObs=recent.observedAt;historyLimited=true;break}
					}
					recoveryDetails=append(recoveryDetails,fmt.Sprintf("wave recent daily %d: %s",count,reason))
					// Only another invalid vendor page justifies narrowing.
					// Do not retry authorization, quota, gap or calendar errors.
					if !waveCanRecoverRecentDaily(reason){break}
				}
				if !historyLimited{
					if len(recoveryDetails)==0{recoveryDetails=append(recoveryDetails,"wave recent daily 500: TIMEOUT")}
					analysisErr=fmt.Errorf("wave daily history: %s\n%s",dailyErr,strings.Join(recoveryDetails,"\n"));return
				}
			}else if ent.err == "" && len(ent.bars) > 0 {
				dailyRaw = ent.bars
				dailyObs = ent.observedAt
			} else if len(existingDaily) > 0 {
				dailyRaw = marketBarsToWaveRawForSession(existingDaily, 86_400_000, "sharedFeed", wave.CalendarForSymbol(symbol), session, "1d")
				dailyObs = now
			} else if request.Interval == "1d" {
				dailyRaw = marketBarsToWaveRawForSession(closedCopy, 86_400_000, "chart", wave.CalendarForSymbol(symbol), session, "1d")
				dailyObs = now
			}
		}

		// Daily history is mandatory. Do not spend the remaining worker
		// budget on hourly history when daily history has already failed.
		if len(dailyRaw) == 0 {
			if dailyErr != "" { analysisErr = fmt.Errorf("wave daily history: %s", dailyErr) } else { analysisErr = fmt.Errorf("wave analysis has no daily bars") }
			return
		}
		if len(existingHourly) > 0 {
			hourlyRaw = marketBarsToWaveRawForSession(existingHourly, 3_600_000, "sharedFeed", wave.CalendarForSymbol(symbol), session, "1h")
			hourlyObs = now
		} else if request.Interval == "1h" {
			hourlyRaw = marketBarsToWaveRawForSession(closedCopy, 3_600_000, "chart", wave.CalendarForSymbol(symbol), session, "1h")
			hourlyObs = now
		} else {
			hKey := waveBarKey{Symbol: symbol, Interval: "1h", Session: session, Adjustment: adj, DataSource: request.DataSource, ReplayAt: replayAt}
			endMs := int64(0)
			if replaying {
				endMs = replayAt
			}
			ent := mgr.fetchBarsWithDedupe(workerCtx, feed, hKey, endMs, 1500, 3_600_000, 30*time.Second, now)
			if ent.err == "" && len(ent.bars) > 0 {
				hourlyRaw = ent.bars
				hourlyObs = ent.observedAt
			}
		}

		if len(dailyRaw) == 0 {
			analysisErr = fmt.Errorf("wave analysis has no daily bars")
			return
		}
		if replaying {
			dailyRaw = filterRawUpTo(dailyRaw, replayAt)
			hourlyRaw = filterRawUpTo(hourlyRaw, replayAt)
		}
		if len(dailyRaw) == 0 {
			analysisErr = fmt.Errorf("wave analysis has no daily bars")
			return
		}
		calName := wave.CalendarForSymbol(symbol)
		cacheBoundaryMs := replayAt
		if !replaying {
			cacheBoundaryMs = liveAnalysisBoundaryMs(calName, dailyRaw, hourlyRaw, request.AsOf)
		}
		cacheKey.DataRev = wave.ComputeAnalysisRevision(
			wave.ComputeDataRevision(dailyRaw, hourlyRaw), request.DataSource,
			wave.CalendarVersion, request.Session, request.Adjustment, cacheBoundaryMs,
		)
		cacheKey.AsOfMs = cacheBoundaryMs
		if cached, ok := mgr.getCachedAnalysisForScale(cacheKey, request.Config.ScaleMode); ok && !historyLimited {
			cachedCopy := cached
			cachedCopy.AsOf = wave.UTCLabel(request.AsOf)
			cachedCopy.AsOfMs = request.AsOf.UnixMilli()
			cacheKey.EffectiveScale = cachedCopy.ScaleUsed
			result = &cachedCopy
			return
		}

		res, err := wave.Analyze(wave.AnalysisInput{
			Symbol:           request.Symbol,
			Market:           analysisMarketOf(request.Symbol),
			Calendar:         calName,
			Session:          request.Session,
			Adjustment:       request.Adjustment,
			DataSource:       request.DataSource,
			CalendarVersion:  wave.CalendarVersion,
			ObservedAt:       dailyObs,
			HourlyObservedAt: hourlyObs,
			AsOf:             request.AsOf,
			Daily:            dailyRaw,
			Hourly:           hourlyRaw,
			ExtendedHourly:   session == "eth" || calName == "24/7",
		}, request.Config)
		if err != nil {
			analysisErr = err
			return
		}
		res.HistoryLimited=historyLimited
		if historyLimited{
			res.HistoryLimitedStart=waveRecentDailyLabel(dailyRaw[0],calName)
			res.HistoryLimitedEnd=waveRecentDailyLabel(dailyRaw[len(dailyRaw)-1],calName)
			res.HistoryLimitedBars=len(dailyRaw)
			res.HistoryLimitedGap=historyGap
		}
		cacheKey.EffectiveScale = res.ScaleUsed
		result = &res
	})
}

func filterRawUpTo(bars []wave.RawBar, cutoffMs int64) []wave.RawBar {
	if cutoffMs <= 0 {
		return bars
	}
	var out []wave.RawBar
	for _, b := range bars {
		ct := b.CloseTime
		if ct == 0 {
			continue
		}
		if ct <= cutoffMs {
			out = append(out, b)
		}
	}
	return out
}

func ivMsToWaveClose(calendarName, interval string, openMs int64) (int64, bool) {
	return ivMsToWaveCloseForSession(calendarName, "", interval, openMs)
}

func ivMsToWaveCloseForSession(calendarName, session, interval string, openMs int64) (int64, bool) {
	closeAt, _, ok := wave.ResolveBarCloseTimeForSession(calendarName, session, interval, time.UnixMilli(openMs))
	if !ok {
		return 0, false
	}
	return closeAt.UnixMilli(), true
}

func waveFutureDates(calName, session, interval string, ivMs int64, lastBar wave.Bar, count int) []string {
	out := make([]string, 0, count)
	cal := wave.LookupCalendar(calName)
	if ivMs >= 86_400_000 && cal.Name != "" && cal.Name != "UNSUPPORTED" {
		day := time.UnixMilli(lastBar.Time).In(cal.Loc)
		if lastBar.Time%86_400_000 == 0 {
			day = time.UnixMilli(lastBar.Time).UTC()
		}
		cur := time.Date(day.Year(), day.Month(), day.Day(), 12, 0, 0, 0, cal.Loc)
		for steps := 0; len(out) < count && steps < 4000; steps++ {
			cur = cur.AddDate(0, 0, 1)
			if _, ok := cal.SessionWindowFor(cur); ok {
				if interval == "1d" || steps%5 == 0 {
					out = append(out, cur.Format("2006-01-02"))
				}
			}
		}
		if len(out) == count {
			return out
		}
	}
	lastMs := lastBar.CloseTime
	for len(out) < count {
		lastMs += ivMs
		out = append(out, wave.UTCLabel(time.UnixMilli(lastMs).UTC()))
	}
	return out
}

func (a *application) waveFullEnvMeta(sym, ivKey string, bars []market.Bar, env pine.Env) (wave.Config, wave.Degree, waveFullSeriesKey, []wave.RawBar) {
	cfg := wave.DefaultConfig()
	if env.WaveConfig != nil {
		cfg = *env.WaveConfig
	}
	cfg = cfg.Validate()
	deg := chartWaveDegree(ivKey)
	calName := wave.CalendarForSymbol(sym)
	session := env.Session
	if session == "" {
		session = analysisSessionTag(a, sym)
	}
	adj := waveAdjustmentFor(a, sym,ivKey)
	dataSource := waveSourceTag(a, sym)
	var replayAt int64
	if a.replay.active && a.symbol == sym && len(bars) > 0 {
		if closeAt, ok := ivMsToWaveCloseForSession(calName, session, ivKey, bars[len(bars)-1].T); ok {
			replayAt = closeAt
		} else {
			replayAt = bars[len(bars)-1].T
		}
	}
	iv, ok := intervalOf(ivKey)
	ivMs := iv.ms
	if !ok || ivMs <= 0 {
		ivMs = 3_600_000
	}
	chartRaw := marketBarsToWaveRawForSession(bars, ivMs, "chart", calName, session, ivKey)
	key := waveFullSeriesKey{
		Symbol:          sym,
		Interval:        ivKey,
		Session:         session,
		Adjustment:      adj,
		Calendar:        calName,
		CalendarVersion: wave.CalendarVersion,
		DataSource:      dataSource,
		AlgoVer:         wave.AlgorithmVersion,
		ConfigHash:      cfg.Hash(),
		ScaleMode:       cfg.ScaleMode,
		DataRev:         wave.ComputeDataRevision(chartRaw, nil),
		Extended:        session == "eth" || calName == "24/7",
		LastClosed:      env.LastClosed,
		ReplayAt:        replayAt,
	}
	return cfg, deg, key, chartRaw
}

func waveFullTimesAlign(times []int64, bars []market.Bar) bool {
	if len(times) != len(bars) {
		return false
	}
	for i, b := range bars {
		if times[i] != b.T {
			return false
		}
	}
	return true
}

func evaluateWaveFullEntry(
	cfg wave.Config,
	deg wave.Degree,
	fullKey waveFullSeriesKey,
	chartRaw, dailyRaw, hourlyRaw []wave.RawBar,
	now time.Time,
	lastClosed bool,
) waveFullSeriesEntry {
	if len(dailyRaw) == 0 {
		return waveFullSeriesEntry{observedAt: now, err: "wave full context has no daily bars"}
	}
	if fullKey.ReplayAt > 0 {
		dailyRaw = filterRawUpTo(dailyRaw, fullKey.ReplayAt)
		hourlyRaw = filterRawUpTo(hourlyRaw, fullKey.ReplayAt)
	}
	states, err := wave.EvaluateFullSeries(wave.FullSeriesInput{
		Symbol:          fullKey.Symbol,
		Market:          analysisMarketOf(fullKey.Symbol),
		Calendar:        fullKey.Calendar,
		Session:         fullKey.Session,
		Adjustment:      fullKey.Adjustment,
		DataSource:      fullKey.DataSource,
		CalendarVersion: fullKey.CalendarVersion,
		Degree:          deg,
		Daily:           dailyRaw,
		Hourly:          hourlyRaw,
		ChartBars:       chartRaw,
		ObservedAt:      now,
		ExtendedHourly:  fullKey.Extended,
		LastClosed:      lastClosed,
	}, cfg)
	if err != nil {
		return waveFullSeriesEntry{observedAt: now, err: err.Error()}
	}
	times := make([]int64, len(chartRaw))
	for i, b := range chartRaw {
		times[i] = b.Time
	}
	return waveFullSeriesEntry{states: states, times: times, observedAt: now}
}

// attachWaveFullEnv supplies aligned causal Full wave states to chart Pine scripts using wave.*.
// When MTF bars are absent or failed, it keeps WaveMode="full" with empty states (fail-closed "unavailable").
func (a *application) attachWaveFullEnv(k *indKind, s *series, bars []market.Bar, env pine.Env, envKey string) (pine.Env, string) {
	if k == nil || k.script == nil || !k.script.UsesWave {
		return env, envKey
	}
	env.WaveMode = "full"
	env.WaveStates = nil
	env.WaveStateTimes = nil
	if len(bars) == 0 {
		return env, envKey + "|full=empty"
	}
	if a.waveHubSourceBlocked(a.symbol){return env,envKey+"|full=source_unverified"}
	cfg, deg, fullKey, chartRaw := a.waveFullEnvMeta(a.symbol, a.interval, bars, env)
	if deg == "" || (!slices.Contains(wave.StandardDegrees, deg) && !cfg.EnableIntradayExt) {
		return env, envKey + "|full=unsupported"
	}
	reqKey := fmt.Sprintf("%d|%s|%s|%s|%s|%d|%t|%d|%s|%s|%s",
		a.gen, a.symbol, a.interval, fullKey.Session, fullKey.ConfigHash, fullKey.ReplayAt, fullKey.LastClosed, len(bars), fullKey.DataRev,fullKey.DataSource,fullKey.Adjustment)

	if ent, ok := a.waveData.getCachedFullSeries(fullKey); ok {
		if ent.err == "" && waveFullTimesAlign(ent.times, bars) {
			env.WaveStates = ent.states
			env.WaveStateTimes = ent.times
			return env, envKey + "|full=" + fullKey.DataRev
		}
		if ent.err != "" {
			return env, envKey + "|fullerr=" + ent.err
		}
	}

	if s == nil || (s.pineWaveBusy && s.pineWaveKey == reqKey) {
		return env, envKey + "|full=loading"
	}
	s.pineWaveBusy = true
	s.pineWaveKey = reqKey

	now := time.Now().Add(time.Duration(a.clock) * time.Millisecond)
	existingDaily, _ := a.existingBarsSnapshot(a.symbol, "1d", fullKey.ReplayAt)
	existingHourly, _ := a.existingBarsSnapshot(a.symbol, "1h", fullKey.ReplayAt)
	feed := a.waveFeedFor(a.symbol)
	mgr := a.waveData
	inputEpoch:=mgr.symbolEpoch(fullKey.Symbol)
	cell := a.cell
	gen := a.gen
	rGen := a.analysisReplayGen
	chartCtx := cell.ctx
	if chartCtx == nil {
		chartCtx = context.Background()
	}
	workerCtx, workerCancel := context.WithTimeout(chartCtx, 15*time.Second)

	a.spawn(func() {
		defer workerCancel()
		var dailyRaw, hourlyRaw []wave.RawBar
		if len(existingDaily) >= 2000 {
			dailyRaw = marketBarsToWaveRawForSession(existingDaily, 86_400_000, "sharedFeed", fullKey.Calendar, fullKey.Session, "1d")
		} else {
			dKey := waveBarKey{Symbol: fullKey.Symbol, Interval: "1d", Session: fullKey.Session, Adjustment: fullKey.Adjustment, DataSource: fullKey.DataSource, ReplayAt: fullKey.ReplayAt}
			endMs := fullKey.ReplayAt
			ent := mgr.fetchBarsWithDedupe(workerCtx, feed, dKey, endMs, 2200, 86_400_000, time.Minute, now)
			if ent.err == "" && len(ent.bars) > 0 {
				dailyRaw = ent.bars
			} else if len(existingDaily) > 0 {
				dailyRaw = marketBarsToWaveRawForSession(existingDaily, 86_400_000, "sharedFeed", fullKey.Calendar, fullKey.Session, "1d")
			} else if fullKey.Interval == "1d" {
				dailyRaw = chartRaw
			}
		}

		if len(existingHourly) > 0 {
			hourlyRaw = marketBarsToWaveRawForSession(existingHourly, 3_600_000, "sharedFeed", fullKey.Calendar, fullKey.Session, "1h")
		} else if fullKey.Interval == "1h" {
			hourlyRaw = chartRaw
		} else {
			hKey := waveBarKey{Symbol: fullKey.Symbol, Interval: "1h", Session: fullKey.Session, Adjustment: fullKey.Adjustment, DataSource: fullKey.DataSource, ReplayAt: fullKey.ReplayAt}
			endMs := fullKey.ReplayAt
			ent := mgr.fetchBarsWithDedupe(workerCtx, feed, hKey, endMs, 1500, 3_600_000, 30*time.Second, now)
			if ent.err == "" && len(ent.bars) > 0 {
				hourlyRaw = ent.bars
			}
		}

		ent := evaluateWaveFullEntry(cfg, deg, fullKey, chartRaw, dailyRaw, hourlyRaw, now, fullKey.LastClosed)
		if workerCtx.Err()==nil{mgr.putFullSeriesAtEpoch(fullKey,ent,inputEpoch)}
		a.post(func() {
			a.on(cell, func() {
				if cell.gen == gen && cell.analysisReplayGen == rGen && s.pineWaveKey == reqKey {
					s.pineWaveBusy = false
					a.repaintAnalysisResult(cell)
				}
			})
		})
	})

	return env, envKey + "|full=loading"
}

// attachWaveAlertFullEnv enforces fail-closed Full wave mode during Pine alert evaluation
// using cached Full series or cached MTF bars, never falling back silently to Local mode.
func (a *application) attachWaveAlertFullEnv(sym, ivKey string, bars []market.Bar, env pine.Env, envKey string) (pine.Env, string) {
	env.WaveMode = "full"
	env.WaveStates = nil
	env.WaveStateTimes = nil
	if len(bars) == 0 || a.waveData == nil {
		return env, envKey + "|full=unavailable"
	}
	if a.waveFeed==nil {
		if _,ok:=a.barFeed(sym).(market.Longbridge);ok{
			source,known:=a.waveAppliedSource(sym,ivKey)
			if !known||source!=market.ChartHub||a.symbol!=sym||a.interval!=ivKey||a.marketHistoryUncertain(){return env,envKey+"|full=source_unverified"}
		}
	}
	cfg, deg, fullKey, chartRaw := a.waveFullEnvMeta(sym, ivKey, bars, env)
	if deg == "" || (!slices.Contains(wave.StandardDegrees, deg) && !cfg.EnableIntradayExt) {
		return env, envKey + "|full=unsupported"
	}
	fullKey.ReplayAt = 0
	if ent, ok := a.waveData.getCachedFullSeries(fullKey); ok {
		if ent.err == "" && waveFullTimesAlign(ent.times, bars) {
			env.WaveStates = ent.states
			env.WaveStateTimes = ent.times
			return env, envKey + "|full=" + fullKey.DataRev
		}
		if ent.err != "" {
			return env, envKey + "|fullerr=" + ent.err
		}
	}

	// Build synchronously only if authoritative daily (and hourly if intraday) bars are already cached in memory.
	dKey := waveBarKey{Symbol: sym, Interval: "1d", Session: fullKey.Session, Adjustment: fullKey.Adjustment, DataSource: fullKey.DataSource}
	hKey := waveBarKey{Symbol: sym, Interval: "1h", Session: fullKey.Session, Adjustment: fullKey.Adjustment, DataSource: fullKey.DataSource}
	var dailyRaw, hourlyRaw []wave.RawBar
	if dEnt, ok := a.waveData.barsLRU.get(dKey); ok && dEnt.err == "" && len(dEnt.bars) > 0 {
		dailyRaw = dEnt.bars
	} else if dBars, ok := a.existingBarsSnapshot(sym, "1d", 0); ok && len(dBars) > 0 {
		dailyRaw = marketBarsToWaveRawForSession(dBars, 86_400_000, "sharedFeed", fullKey.Calendar, fullKey.Session, "1d")
	} else if ivKey == "1d" {
		dailyRaw = chartRaw
	}
	if hEnt, ok := a.waveData.barsLRU.get(hKey); ok && hEnt.err == "" && len(hEnt.bars) > 0 {
		hourlyRaw = hEnt.bars
	} else if hBars, ok := a.existingBarsSnapshot(sym, "1h", 0); ok && len(hBars) > 0 {
		hourlyRaw = marketBarsToWaveRawForSession(hBars, 3_600_000, "sharedFeed", fullKey.Calendar, fullKey.Session, "1h")
	} else if ivKey == "1h" {
		hourlyRaw = chartRaw
	}
	if len(dailyRaw) == 0 {
		return env, envKey + "|full=unavailable"
	}
	ent := evaluateWaveFullEntry(cfg, deg, fullKey, chartRaw, dailyRaw, hourlyRaw, time.Now(), env.LastClosed)
	a.waveData.putCachedFullSeries(fullKey, ent)
	if ent.err != "" || !waveFullTimesAlign(ent.times, bars) {
		return env, envKey + "|full=unavailable"
	}
	env.WaveStates = ent.states
	env.WaveStateTimes = ent.times
	return env, envKey + "|full=" + fullKey.DataRev
}
