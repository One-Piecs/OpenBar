// Package confluence combines independent Chan and Wave results without UI state.
package confluence

import (
	"fmt"
	"math"
	"strings"

	"candle/chanlun"
	"candle/market"
	"candle/wave"
)

// ChanInput contains only the read-only evidence used by the combined engine.
type ChanInput struct {
	Chart chanlun.Chart
	Bias chanlun.Bias
	Evidence chanlun.Evidence
	BreakoutFound bool
	BreakoutUp bool
	BreakoutEnd int64
}

const Version = "cw-v1"

const (
	VerdictStrongBull   = "strong_bull_confluence"
	VerdictModerateBull = "moderate_bull_confluence"
	VerdictNeutralWait  = "neutral_wait"
	VerdictConflict     = "structure_conflict"
	VerdictModerateBear = "moderate_bear_confluence"
	VerdictStrongBear   = "strong_bear_confluence"
)

// Weights parameterizes structural evidence weights for independent Chan+Wave confluence.
// Higher-timeframe alignment and confirmed directional structure carry the largest weight.
type Weights struct {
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

func DefaultWeights() Weights {
	return Weights{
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

// Evidence captures one causally stamped observation from either engine without mutating it.
type Evidence struct {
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

type Result struct {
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
	Evidence       []Evidence
}


// Evaluate operates on analysis state, not the chart series.
func Evaluate(bars []market.Bar, symbol, interval string, chanS *ChanInput, waveRes *wave.AnalysisResult, waveDeg wave.Degree, weights *Weights, closeAt func(int64, string) int64) Result {
	w := DefaultWeights()
	if weights != nil {
		w = *weights
	}
	res := Result{
		Version: Version,
		Status:  "insufficient",
		Verdict: VerdictNeutralWait,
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

	chanLastBarClose := int64(0)
	if len(bars) > 0 {
		chanLastBarClose = closeAt(bars[len(bars)-1].T, interval)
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
			res.Evidence = append(res.Evidence, Evidence{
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
			res.Evidence = append(res.Evidence, Evidence{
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
			res.Evidence = append(res.Evidence, Evidence{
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
			res.Evidence = append(res.Evidence, Evidence{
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
			res.Evidence = append(res.Evidence, Evidence{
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

	hasChan := chanS != nil && chanS.Bias.Samples >= 35
	if hasChan {
		res.ChanLongBias = chanS.Bias.Long
		if chanS.Bias.Long >= 56 {
			res.ChanDirection = 1
		} else if chanS.Bias.Long <= 44 {
			res.ChanDirection = -1
		}
		if zones := chanS.Chart.SegmentZones; len(zones) > 0 {
			last := zones[len(zones)-1]
			res.ChanZoneLow = last.Low
			res.ChanZoneHigh = last.High
			res.HasChanZone = true
		}

		// 6. Chan segment center position.
		res.Evidence = append(res.Evidence, Evidence{
			ID:             "chan_zone",
			Source:         "chan",
			Timeframe:      interval,
			Direction:      chanS.Bias.State[0],
			Weight:         w.ChanZonePos,
			Strength:       1.0,
			Available:      len(chanS.Chart.SegmentZones) > 0,
			AvailableSince: chanLastBarClose,
			Label:          "中枢位置",
			Detail:         fmt.Sprintf("state=%d", chanS.Bias.State[0]),
		})

		// 7. Confirmed Chan segment direction.
		segDir := 0
		if chanS.Bias.Factors[1] > 0 {
			segDir = 1
		} else if chanS.Bias.Factors[1] < 0 {
			segDir = -1
		}
		res.Evidence = append(res.Evidence, Evidence{
			ID:             "chan_segment",
			Source:         "chan",
			Timeframe:      interval,
			Direction:      segDir,
			Weight:         w.ChanSegDir,
			Strength:       1.0,
			Available:      segDir != 0,
			AvailableSince: chanLastBarClose,
			Label:          "确认线段",
			Detail:         fmt.Sprintf("%+d", chanS.Bias.Factors[1]),
		})

		// 8. Confirmed Chan pen direction.
		res.Evidence = append(res.Evidence, Evidence{
			ID:             "chan_pen",
			Source:         "chan",
			Timeframe:      interval,
			Direction:      chanS.Bias.State[1],
			Weight:         w.ChanPenDir,
			Strength:       1.0,
			Available:      chanS.Bias.State[1] != 0,
			AvailableSince: chanLastBarClose,
			Label:          "确认笔向",
			Detail:         fmt.Sprintf("%+d", chanS.Bias.State[1]),
		})

		// 9. Chan MACD momentum (using live closed-candle evidence or bias state[2]).
		macdDir := chanS.Bias.State[2]
		if chanS.Evidence.MACDReady && chanS.Evidence.MACDDirection != 0 {
			macdDir = chanS.Evidence.MACDDirection
		}
		res.Evidence = append(res.Evidence, Evidence{
			ID:             "chan_macd",
			Source:         "chan",
			Timeframe:      interval,
			Direction:      macdDir,
			Weight:         w.ChanMACD,
			Strength:       0.9,
			Available:      macdDir != 0 || chanS.Evidence.MACDReady,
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
			fbars := make([]chanlun.ForecastBar, len(bars))
			for i, b := range bars {
				fbars[i] = chanlun.ForecastBar{Bar: b, Open: false}
			}
			cutoff := chanLastBarClose
			if cutoff <= 0 {
				cutoff = bars[len(bars)-1].T
			}
			reg := chanlun.EvaluateRegime(fbars, cutoff)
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
		if chanS.BreakoutFound {
			regAvail = true
			if chanS.BreakoutUp {
				regDir = 1
			} else {
				regDir = -1
			}
			regStrength = 1.0
			if chanS.BreakoutEnd > 0 {
				regAsOf = chanS.BreakoutEnd
			}
		}
		res.Evidence = append(res.Evidence, Evidence{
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
		if res.ChanDirection == 0 && (chanS.Bias.State[0] != 0 || segDir != 0) {
			vote := chanS.Bias.State[0] + segDir + chanS.Bias.State[1]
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
		res.Verdict = VerdictNeutralWait
	case conflict:
		res.Verdict = VerdictConflict
		res.Direction = 0
	case res.Status == "ready" && res.WaveDirection == 1 && res.ChanDirection == 1 && res.Score >= 55:
		res.Verdict = VerdictStrongBull
	case res.Status == "ready" && res.WaveDirection == -1 && res.ChanDirection == -1 && res.Score <= -55:
		res.Verdict = VerdictStrongBear
	case res.Score >= 20:
		res.Verdict = VerdictModerateBull
	case res.Score <= -20:
		res.Verdict = VerdictModerateBear
	default:
		res.Verdict = VerdictNeutralWait
	}
	return res
}

