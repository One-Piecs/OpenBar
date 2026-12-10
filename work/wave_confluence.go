package main

import (
	"fmt"
	"math"
	"strings"

	"github.com/egoist/mygo/ui"

	"candle/lang"
	"candle/market"
	"candle/wave"
)

const chanWaveConfluenceVersion = "cw-v1"

const (
	verdictStrongBull   = "strong_bull_confluence"
	verdictModerateBull = "moderate_bull_confluence"
	verdictNeutralWait  = "neutral_wait"
	verdictConflict     = "structure_conflict"
	verdictModerateBear = "moderate_bear_confluence"
	verdictStrongBear   = "strong_bear_confluence"
)

// chanWaveWeights parameterizes structural evidence weights for independent Chan+Wave confluence.
// Higher-timeframe alignment and confirmed directional structure carry the largest weight.
type chanWaveWeights struct {
	WaveDirection    float64
	WaveParent       float64
	WavePhase        float64
	WaveFibZone      float64
	WaveInvalidation float64
	ChanZonePos      float64
	ChanSegDir       float64
	ChanPenDir       float64
	ChanMACD         float64
	ChanRegime       float64
}

func defaultChanWaveWeights() chanWaveWeights {
	return chanWaveWeights{
		WaveDirection:    1.4,
		WaveParent:       1.2,
		WavePhase:        0.9,
		WaveFibZone:      0.8,
		WaveInvalidation: 0.7,
		ChanZonePos:      1.3,
		ChanSegDir:       1.1,
		ChanPenDir:       0.9,
		ChanMACD:         0.8,
		ChanRegime:       0.9,
	}
}

// chanWaveEvidence captures one causally stamped observation from either engine without mutating it.
type chanWaveEvidence struct {
	ID             string
	Source         string // "wave" or "chan"
	Timeframe      string
	Direction      int // +1, -1, or 0
	Weight         float64
	Strength       float64 // 0..1 effective confidence multiplier
	Available      bool
	AvailableSince int64
	Label          string
	Detail         string
}

type chanWaveConfluenceResult struct {
	Version        string
	Status         string // "ready", "wave_only", "chan_only", "insufficient"
	Verdict        string
	Direction      int     // +1, -1, 0
	Score          float64 // -100..+100 structural alignment score (NOT probability/win-rate)
	AgreementRatio float64 // 0..1 fraction of active evidence aligned with Direction
	WaveDirection  int
	ChanDirection  int
	WaveStatus     string
	WaveLabel      string
	ChanLongBias   int
	AvailableSince int64
	WaveDefense    float64
	HasWaveDefense bool
	ChanZoneLow    float64
	ChanZoneHigh   float64
	HasChanZone    bool
	Evidence       []chanWaveEvidence
}

// evaluateChanWaveConfluence reads Wave and Chan snapshots strictly read-only to assess structural confluence.
func evaluateChanWaveConfluence(bars []market.Bar, symbol, interval string, chanS *series, waveRes *wave.AnalysisResult, waveDeg wave.Degree, weights *chanWaveWeights) chanWaveConfluenceResult {
	var state *chanSeriesState
	if chanS != nil {
		state = &chanS.chanSeriesState
	}
	return evaluateAnalysisConfluence(bars, symbol, interval, state, waveRes, waveDeg, weights)
}

// evaluateAnalysisConfluence operates on analysis state, not the chart series.
func evaluateAnalysisConfluence(bars []market.Bar, symbol, interval string, chanS *chanSeriesState, waveRes *wave.AnalysisResult, waveDeg wave.Degree, weights *chanWaveWeights) chanWaveConfluenceResult {
	w := defaultChanWaveWeights()
	if weights != nil {
		w = *weights
	}
	res := chanWaveConfluenceResult{
		Version: chanWaveConfluenceVersion,
		Status:  "insufficient",
		Verdict: verdictNeutralWait,
	}

	cal := wave.LookupCalendar(wave.CalendarForSymbol(symbol))
	var waveRow *wave.LevelResult
	if waveRes != nil {
		validRes := true
		if waveRes.Symbol != "" && symbol != "" && waveRes.Symbol != symbol {
			validRes = false
		}
		if waveRes.AsOfMs > 0 && len(bars) > 0 && waveRes.AsOfMs < bars[len(bars)-1].T {
			validRes = false
		}
		if validRes {
			waveRow = waveRes.Levels[waveDeg]
			if waveRow == nil && waveRes.HighestLevel != "" {
				waveRow = waveRes.Levels[waveRes.HighestLevel]
			}
		}
	}

	iv, hasIV := intervalOf(interval)
	chanLastBarClose := int64(0)
	if len(bars) > 0 {
		lastT := bars[len(bars)-1].T
		if hasIV && iv.ms > 0 {
			chanLastBarClose = barClose(lastT, iv)
		} else {
			chanLastBarClose = lastT
		}
	}

	hasWave := false
	if waveRow != nil && !waveRow.Skipped {
		res.WaveStatus = waveRow.Status
		if waveRow.Active != nil {
			res.WaveLabel = waveRow.Active.Label
			if waveRow.Status == "active" || waveRow.Status == "provisional" {
				hasWave = true
				res.WaveDirection = waveRow.Active.Direction
			}
			if waveRow.Active.Invalidation.Price > 0 {
				res.WaveDefense = waveRow.Active.Invalidation.Price
				res.HasWaveDefense = true
			}
		} else if waveRow.Status == "invalidated" && waveRow.Breach != nil {
			res.WaveDefense = waveRow.Breach.Price
			res.HasWaveDefense = true
		}

		// 1. Wave active leg direction & confirmation.
		if waveRow.Active != nil && (waveRow.Status == "active" || waveRow.Status == "provisional") {
			strength := 1.0
			if waveRow.Status == "provisional" {
				strength = 0.65
			}
			avail := wave.ParseLabelMs(waveRow.Active.AvailableSince, cal.Loc)
			if avail == 0 {
				avail = chanLastBarClose
			}
			res.Evidence = append(res.Evidence, chanWaveEvidence{
				ID:             "wave_dir",
				Source:         "wave",
				Timeframe:      string(waveRow.Level),
				Direction:      waveRow.Active.Direction,
				Weight:         w.WaveDirection,
				Strength:       strength,
				Available:      true,
				AvailableSince: avail,
				Label:          "主浪方向",
				Detail:         fmt.Sprintf("%s · %s", waveRow.Active.Label, waveRow.Status),
			})
		}

		// 2. Parent degree constraint direction.
		if waveRow.Parent != nil && waveRow.Parent.Direction != 0 {
			avail := wave.ParseLabelMs(waveRow.Parent.AvailableSince, cal.Loc)
			if avail == 0 {
				avail = chanLastBarClose
			}
			res.Evidence = append(res.Evidence, chanWaveEvidence{
				ID:             "wave_parent",
				Source:         "wave",
				Timeframe:      string(waveRow.Parent.Level),
				Direction:      waveRow.Parent.Direction,
				Weight:         w.WaveParent,
				Strength:       1.0,
				Available:      true,
				AvailableSince: avail,
				Label:          "父级同向",
				Detail:         fmt.Sprintf("%s %s", waveRow.Parent.Level, strings.Join(waveRow.Parent.ExpectedStructure, "-")),
			})
		}

		// 3. Wave impulse vs pullback phase character.
		if waveRow.Active != nil && (waveRow.Status == "active" || waveRow.Status == "provisional") {
			strength := 0.55
			switch waveRow.Active.Label {
			case "3", "5", "C":
				strength = 1.0
			case "1", "A":
				strength = 0.8
			}
			avail := wave.ParseLabelMs(waveRow.Active.AvailableSince, cal.Loc)
			res.Evidence = append(res.Evidence, chanWaveEvidence{
				ID:             "wave_phase",
				Source:         "wave",
				Timeframe:      string(waveRow.Level),
				Direction:      waveRow.Active.Direction,
				Weight:         w.WavePhase,
				Strength:       strength,
				Available:      true,
				AvailableSince: avail,
				Label:          "浪型动能",
				Detail:         fmt.Sprintf("Wave %s", waveRow.Active.Label),
			})
		}

		// 4. Fibonacci golden zone / extension alignment (ignore unconfirmed observed_parent fib or invalidated structure).
		if fib := waveRow.Fibonacci; fib != nil && fib.Direction != 0 &&
			waveRow.Status != "invalidated" && waveRow.Status != "conflict" &&
			!(fib.Source == "observed_parent" && !fib.Confirmed) {
			fibDir := fib.Direction
			strength := 0.5
			if fib.Position.State == "above" && fib.Direction > 0 || fib.Position.State == "below" && fib.Direction < 0 {
				strength = 1.0
			} else if fib.HasGoldenZone && fib.CurrentPrice >= fib.GoldenZone[0] && fib.CurrentPrice <= fib.GoldenZone[1] {
				strength = 0.85
			} else if fib.Position.State == "below" && fib.Direction > 0 || fib.Position.State == "above" && fib.Direction < 0 {
				fibDir = -fib.Direction
				strength = 0.65
			}
			avail := wave.ParseLabelMs(fib.AvailableSince, cal.Loc)
			res.Evidence = append(res.Evidence, chanWaveEvidence{
				ID:             "wave_fib",
				Source:         "wave",
				Timeframe:      string(waveRow.Level),
				Direction:      fibDir,
				Weight:         w.WaveFibZone,
				Strength:       strength,
				Available:      true,
				AvailableSince: avail,
				Label:          "斐波区间",
				Detail:         fib.Position.State,
			})
		}

		// 5. Wave structural defense integrity.
		if waveRow.Active != nil && waveRow.Active.Invalidation.Price > 0 {
			defDir := waveRow.Active.Direction
			strength := 0.9
			if waveRow.Status == "invalidated" || waveRow.Breach != nil {
				defDir = -defDir
				strength = 1.0
			}
			avail := wave.ParseLabelMs(waveRow.Active.AvailableSince, cal.Loc)
			res.Evidence = append(res.Evidence, chanWaveEvidence{
				ID:             "wave_defense",
				Source:         "wave",
				Timeframe:      string(waveRow.Level),
				Direction:      defDir,
				Weight:         w.WaveInvalidation,
				Strength:       strength,
				Available:      true,
				AvailableSince: avail,
				Label:          "结构防守",
				Detail:         fmt.Sprintf("%.2f", waveRow.Active.Invalidation.Price),
			})
		}
	}

	hasChan := chanS != nil && chanS.bias.Samples >= 35
	if hasChan {
		res.ChanLongBias = chanS.bias.Long
		if chanS.bias.Long >= 56 {
			res.ChanDirection = 1
		} else if chanS.bias.Long <= 44 {
			res.ChanDirection = -1
		}
		if zones := chanS.structure.segmentZones; len(zones) > 0 {
			last := zones[len(zones)-1]
			res.ChanZoneLow = last.low
			res.ChanZoneHigh = last.high
			res.HasChanZone = true
		}

		// 6. Chan segment center position.
		res.Evidence = append(res.Evidence, chanWaveEvidence{
			ID:             "chan_zone",
			Source:         "chan",
			Timeframe:      interval,
			Direction:      chanS.bias.State[0],
			Weight:         w.ChanZonePos,
			Strength:       1.0,
			Available:      len(chanS.structure.segmentZones) > 0,
			AvailableSince: chanLastBarClose,
			Label:          "中枢位置",
			Detail:         fmt.Sprintf("state=%d", chanS.bias.State[0]),
		})

		// 7. Confirmed Chan segment direction.
		segDir := 0
		if chanS.bias.Factors[1] > 0 {
			segDir = 1
		} else if chanS.bias.Factors[1] < 0 {
			segDir = -1
		}
		res.Evidence = append(res.Evidence, chanWaveEvidence{
			ID:             "chan_segment",
			Source:         "chan",
			Timeframe:      interval,
			Direction:      segDir,
			Weight:         w.ChanSegDir,
			Strength:       1.0,
			Available:      segDir != 0,
			AvailableSince: chanLastBarClose,
			Label:          "确认线段",
			Detail:         fmt.Sprintf("%+d", chanS.bias.Factors[1]),
		})

		// 8. Confirmed Chan pen direction.
		res.Evidence = append(res.Evidence, chanWaveEvidence{
			ID:             "chan_pen",
			Source:         "chan",
			Timeframe:      interval,
			Direction:      chanS.bias.State[1],
			Weight:         w.ChanPenDir,
			Strength:       1.0,
			Available:      chanS.bias.State[1] != 0,
			AvailableSince: chanLastBarClose,
			Label:          "确认笔向",
			Detail:         fmt.Sprintf("%+d", chanS.bias.State[1]),
		})

		// 9. Chan MACD momentum (using live closed-candle evidence or bias state[2]).
		macdDir := chanS.bias.State[2]
		if chanS.evidence.MACDReady && chanS.evidence.MACDDirection != 0 {
			macdDir = chanS.evidence.MACDDirection
		}
		res.Evidence = append(res.Evidence, chanWaveEvidence{
			ID:             "chan_macd",
			Source:         "chan",
			Timeframe:      interval,
			Direction:      macdDir,
			Weight:         w.ChanMACD,
			Strength:       0.9,
			Available:      macdDir != 0 || chanS.evidence.MACDReady,
			AvailableSince: chanLastBarClose,
			Label:          "MACD动量",
			Detail:         fmt.Sprintf("%+d", macdDir),
		})

		// 10. Closed-bar ADX14 / breakout regime.
		regDir := 0
		regStrength := 0.65
		regAvail := false
		regAsOf := chanLastBarClose
		if len(bars) >= 28 {
			fbars := make([]chanForecastBar, len(bars))
			for i, b := range bars {
				fbars[i] = chanForecastBar{Bar: b, Open: false}
			}
			cutoff := chanLastBarClose
			if cutoff <= 0 {
				cutoff = bars[len(bars)-1].T
			}
			reg := evaluateChanRegime(fbars, cutoff)
			if reg.Status == "ready" {
				regAvail = true
				if reg.AsOf > 0 {
					regAsOf = reg.AsOf
				}
				switch reg.Direction {
				case "up":
					regDir = 1
				case "down":
					regDir = -1
				}
				if reg.State == "trend" {
					regStrength = 1.0
				}
			}
		}
		if chanS.breakout.Found {
			regAvail = true
			if chanS.breakout.Up {
				regDir = 1
			} else {
				regDir = -1
			}
			regStrength = 1.0
			if chanS.breakout.End > 0 {
				regAsOf = chanS.breakout.End
			}
		}
		res.Evidence = append(res.Evidence, chanWaveEvidence{
			ID:             "chan_regime",
			Source:         "chan",
			Timeframe:      interval,
			Direction:      regDir,
			Weight:         w.ChanRegime,
			Strength:       regStrength,
			Available:      regAvail,
			AvailableSince: regAsOf,
			Label:          "ADX/突破",
			Detail:         fmt.Sprintf("dir=%+d", regDir),
		})

		// Fallback Chan direction if Long bias sits in the neutral middle band (45..55).
		if res.ChanDirection == 0 && (chanS.bias.State[0] != 0 || segDir != 0) {
			vote := chanS.bias.State[0] + segDir + chanS.bias.State[1]
			if vote >= 2 {
				res.ChanDirection = 1
			} else if vote <= -2 {
				res.ChanDirection = -1
			}
		}
	}

	switch {
	case hasWave && hasChan:
		res.Status = "ready"
	case hasWave:
		res.Status = "wave_only"
	case hasChan:
		res.Status = "chan_only"
	default:
		res.Status = "insufficient"
	}

	var signedSum, weightSum float64
	var maxAvail int64
	for _, ev := range res.Evidence {
		if !ev.Available || ev.Weight <= 0 {
			continue
		}
		effW := ev.Weight * ev.Strength
		if ev.Direction == 0 {
			weightSum += effW * 0.5
		} else {
			signedSum += float64(ev.Direction) * effW
			weightSum += effW
		}
		if ev.AvailableSince > maxAvail {
			maxAvail = ev.AvailableSince
		}
	}
	res.AvailableSince = maxAvail

	if weightSum > 0 {
		raw := 100.0 * (signedSum / weightSum)
		res.Score = max(-100, min(100, math.Round(raw*10)/10))
	}
	if res.Score > 12 {
		res.Direction = 1
	} else if res.Score < -12 {
		res.Direction = -1
	}

	if res.Direction != 0 {
		var alignedW, totalDirW float64
		for _, ev := range res.Evidence {
			if !ev.Available || ev.Direction == 0 || ev.Weight <= 0 {
				continue
			}
			effW := ev.Weight * ev.Strength
			totalDirW += effW
			if ev.Direction == res.Direction {
				alignedW += effW
			}
		}
		if totalDirW > 0 {
			res.AgreementRatio = math.Round((alignedW/totalDirW)*100) / 100
		}
	}

	conflict := res.WaveStatus == "invalidated" || res.WaveStatus == "conflict" ||
		(hasWave && hasChan && res.WaveDirection != 0 && res.ChanDirection != 0 && res.WaveDirection != res.ChanDirection)

	switch {
	case res.Status == "insufficient":
		res.Verdict = verdictNeutralWait
	case conflict:
		res.Verdict = verdictConflict
		res.Direction = 0
	case res.Status == "ready" && res.WaveDirection == 1 && res.ChanDirection == 1 && res.Score >= 55:
		res.Verdict = verdictStrongBull
	case res.Status == "ready" && res.WaveDirection == -1 && res.ChanDirection == -1 && res.Score <= -55:
		res.Verdict = verdictStrongBear
	case res.Score >= 20:
		res.Verdict = verdictModerateBull
	case res.Score <= -20:
		res.Verdict = verdictModerateBear
	default:
		res.Verdict = verdictNeutralWait
	}
	return res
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

func (a *application) watchWaveConfluenceCard(c *ui.Context, t *ui.Theme, k palette, s *series) {
	res, hasWaveRes := a.displayWaveResult(s)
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
		chanPens = len(chanS.structure.segmentZones)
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
