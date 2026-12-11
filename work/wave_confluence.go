package main

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"candle/confluence"
	"candle/lang"
	"candle/market"
	"candle/wave"
)

const (
	chanWaveConfluenceVersion = confluence.Version
	verdictStrongBull = confluence.VerdictStrongBull
	verdictModerateBull = confluence.VerdictModerateBull
	verdictNeutralWait = confluence.VerdictNeutralWait
	verdictConflict = confluence.VerdictConflict
	verdictModerateBear = confluence.VerdictModerateBear
	verdictStrongBear = confluence.VerdictStrongBear
)

type chanWaveWeights = confluence.Weights
type chanWaveEvidence = confluence.Evidence
type chanWaveConfluenceResult = confluence.Result

func defaultChanWaveWeights() chanWaveWeights { return confluence.DefaultWeights() }

func evaluateChanWaveConfluence(bars []market.Bar, symbol, interval string, chanS *series, waveRes *wave.AnalysisResult, waveDeg wave.Degree, weights *chanWaveWeights) chanWaveConfluenceResult {
	var input *confluence.ChanInput
	if chanS != nil && chanS.chanSeriesState != nil {
		input = &confluence.ChanInput{
			Chart: chanS.structure, Bias: chanS.bias, Evidence: chanS.evidence,
			BreakoutFound: chanS.breakout.Found, BreakoutUp: chanS.breakout.Up, BreakoutEnd: chanS.breakout.End,
		}
	}
	return confluence.Evaluate(bars, symbol, interval, input, waveRes, waveDeg, weights, func(t int64, interval string) int64 {
		if iv, ok := intervalOf(interval); ok && iv.ms > 0 {
			return barClose(t, iv)
		}
		return t
	})
}

func (a *application) findVisibleChanSeries() (*series, bool) {
	for i := range a.indicators {
		ind := &a.indicators[i]
		if ind.Kind == "chan" && !ind.Hidden {
			return a.seriesFor(ind), true
		}
	}
	return nil, false
}

func waveConfluenceBadgeStyle(verdict string, t *ui.Theme, k palette) (label string, note string, fg, bg ui.Color) {
	switch verdict {
	case verdictStrongBull:
		return lang.T("强烈多头共振"), lang.T("多头结构一致，波浪与缠论中枢方向协同"), k.upInk, k.up.Alpha(0.18)
	case verdictModerateBull:
		return lang.T("温和多头共振"), lang.T("多头占优，等待次级别进一步确认"), k.upInk, k.up.Alpha(0.12)
	case verdictConflict:
		return lang.T("结构冲突"), lang.T("波浪与缠论结构反向或防守已被跌破"), k.amber, k.amber.Alpha(0.16)
	case verdictModerateBear:
		return lang.T("温和空头共振"), lang.T("空头占优，反弹受制于结构防守"), k.downInk, k.down.Alpha(0.12)
	case verdictStrongBear:
		return lang.T("强烈空头共振"), lang.T("空头结构一致，波浪与缠论中枢下行协同"), k.downInk, k.down.Alpha(0.18)
	default:
		return lang.T("中性观望"), lang.T("方向分化或动能不足，建议观望"), t.TextMuted, k.hover
	}
}

func waveDirWord(dir int) string {
	switch dir {
	case 1:
		return lang.T("多头")
	case -1:
		return lang.T("空头")
	default:
		return lang.T("中性")
	}
}

func (a *application) currentWaveConfluence(s *series) chanWaveConfluenceResult {
	res, hasWaveRes := a.displayWaveResult(s)
	if hasWaveRes&&res.HistoryLimited{
		if s!=nil&&s.wave!=nil{s.wave.hasConfluence=false;s.wave.hasConfluenceRes=false}
		return chanWaveConfluenceResult{Status:"history_limited"}
	}
	var wavePtr *wave.AnalysisResult
	var waveDeg wave.Degree
	if hasWaveRes {
		wavePtr = &res
		waveDeg = a.selectedWaveDegree(res)
	}
	chanS, _ := a.findVisibleChanSeries()
	bars := a.analysisClosedBars()
	var lastT int64
	var lastC float64
	if len(bars) > 0 {
		lastT = bars[len(bars)-1].T
		lastC = bars[len(bars)-1].C
	}
	var waveRev, waveCfgHash string
	var waveAsOf int64
	if hasWaveRes {
		waveRev = res.DataRevision
		waveCfgHash = res.ConfigHash
		waveAsOf = res.AsOfMs
	}
	var chanSamples, chanPens, chanLong int
	var chanBreak bool
	if chanS != nil {
		chanSamples = chanS.bias.Samples
		chanPens = len(chanS.structure.SegmentZones)
		chanLong = chanS.bias.Long
		chanBreak = chanS.breakout.Found
	}
	cwKey := fmt.Sprintf("%s|%s|%d|%d|%.8g|%d|%d|%d|%t|%s|%s|%d|%s",
		a.symbol, a.interval, len(bars), lastT, lastC, chanSamples, chanPens, chanLong, chanBreak, waveRev, waveCfgHash, waveAsOf, waveDeg)
	var cw chanWaveConfluenceResult
	if s != nil && s.wave != nil && s.wave.hasConfluenceRes && s.wave.confluenceKey == cwKey {
		cw = s.wave.confluenceRes
	} else {
		cw = evaluateChanWaveConfluence(bars, a.symbol, a.interval, chanS, wavePtr, waveDeg, nil)
		if s != nil && s.wave != nil {
			s.wave.confluenceKey = cwKey
			s.wave.confluenceRes = cw
			s.wave.hasConfluenceRes = true
		}
	}

	if s != nil && s.wave != nil {
		s.wave.hasConfluence = cw.Status == "ready"
	}

	return cw
}

func (a *application) watchWaveConfluenceCard(c *ui.Context,t *ui.Theme,k palette,s *series) {
	a.watchWaveConfluenceResult(c,t,k,a.currentWaveConfluence(s))
}

func (a *application) watchWaveConfluenceResult(c *ui.Context,t *ui.Theme,k palette,cw chanWaveConfluenceResult) {
	if cw.Status=="history_limited"{
		analysisCard(c,k,func(){
			ui.Text(c,lang.T("缠波结构共振")).FontSize(12).FontWeight(600).TextColor(k.text)
			ui.Text(c,lang.T("历史受限，暂停共振评分")).FontSize(11).TextColor(k.amber)
		})
		return
	}
	badgeText, noteText, bfg, bbg := waveConfluenceBadgeStyle(cw.Verdict, t, k)

	analysisCard(c, k, func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
			ui.Text(c, lang.T("缠波结构共振")).FontSize(12).FontWeight(600).TextColor(k.text).SingleLine()
			ui.Box(c).Grow(1)
			analysisBadge(c, badgeText, bfg, bbg)
		})
		ui.Text(c, lang.T("双引擎 · 非胜率")).FontSize(10.5).TextColor(t.TextMuted).SingleLine()

		switch cw.Status {
		case "wave_only":
			ui.Text(c, lang.T("仅波浪就绪（添加缠论可开启双引擎共振）")).FontSize(11).TextColor(t.TextMuted)
		case "chan_only":
			ui.Text(c, lang.T("仅缠论就绪（当前波浪样本不足）")).FontSize(11).TextColor(t.TextMuted)
		case "insufficient":
			ui.Text(c, lang.T("双引擎暂未形成有效结构")).FontSize(11).TextColor(t.TextMuted)
		}

		scoreCol := k.text
		if cw.Score >= 20 {
			scoreCol = k.upInk
		} else if cw.Score <= -20 {
			scoreCol = k.downInk
		}
		waveLabel := waveDirWord(cw.WaveDirection)
		if cw.WaveLabel != "" {
			waveLabel = fmt.Sprintf("%s (%s)", waveLabel, cw.WaveLabel)
		}
		wCol := t.TextMuted
		if cw.WaveDirection > 0 {
			wCol = k.upInk
		} else if cw.WaveDirection < 0 {
			wCol = k.downInk
		}
		cCol := t.TextMuted
		if cw.ChanDirection > 0 {
			cCol = k.upInk
		} else if cw.ChanDirection < 0 {
			cCol = k.downInk
		}
		chanVal := waveDirWord(cw.ChanDirection)
		if cw.ChanLongBias > 0 {
			chanVal = fmt.Sprintf("%s %d%%", chanVal, cw.ChanLongBias)
		}
		ui.Grid(c).Columns(2).GapX(8).GapY(6).FillWidth().Children(func() {
			chanMetricTile(c, t, k, lang.T("结构评分"), fmt.Sprintf("%+.0f", cw.Score), scoreCol, k.line)
			chanMetricTile(c, t, k, lang.T("一致度"), fmt.Sprintf("%.0f%%", cw.AgreementRatio*100), k.text, k.line)
			chanMetricTile(c, t, k, lang.T("波浪方向"), waveLabel, wCol, k.line)
			chanMetricTile(c, t, k, lang.T("缠论方向"), chanVal, cCol, k.line)
		})

		if cw.HasWaveDefense || cw.HasChanZone {
			parts := make([]string, 0, 2)
			if cw.HasWaveDefense {
				parts = append(parts, fmt.Sprintf("%s %s", lang.T("防守"), a.priceText(a.symbol, cw.WaveDefense)))
			}
			if cw.HasChanZone {
				parts = append(parts, fmt.Sprintf("%s [%s, %s]", lang.T("中枢位置"),
					a.priceText(a.symbol, cw.ChanZoneLow), a.priceText(a.symbol, cw.ChanZoneHigh)))
			}
			ui.Text(c, fmt.Sprintf("%s: %s", lang.T("防守与中枢"), strings.Join(parts, " · "))).
				FontSize(10.5).FontFeatures("tnum").TextColor(t.TextMuted)
		}

		ui.Text(c, noteText).FontSize(11).TextColor(k.text)

		if len(cw.Evidence) > 0 {
			var tags []string
			for _, ev := range cw.Evidence {
				if !ev.Available || len(tags) >= 5 {
					continue
				}
				sym := "·"
				if ev.Direction > 0 {
					sym = "▲"
				} else if ev.Direction < 0 {
					sym = "▼"
				}
				tags = append(tags, fmt.Sprintf("%s%s", sym, lang.T(ev.Label)))
			}
			if len(tags) > 0 {
				ui.Text(c, fmt.Sprintf("%s: %s", lang.T("关键证据"), strings.Join(tags, "  "))).
					FontSize(10.5).TextColor(t.TextMuted)
			}
		}
	})
}
