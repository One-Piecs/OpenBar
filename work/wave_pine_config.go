package main

import "candle/wave"

// pineWaveConfig retains visible, hidden, then saved preference precedence.
func (a *application) pineWaveConfig() *wave.Config {
	var wcfg *wave.Config
	var waveInd *indicator
	for i := range a.indicators {
		if !a.indicators[i].Hidden && a.indicators[i].Kind == "wave" {
			waveInd = &a.indicators[i]
			break
		}
	}
	if waveInd == nil {
		for i := range a.indicators {
			if a.indicators[i].Kind == "wave" {
				waveInd = &a.indicators[i]
				break
			}
		}
	}
	if waveInd != nil {
		c := waveConfigFromIndicator(waveInd, a.set.Wave)
		wcfg = &c
	} else {
		c := a.set.Wave.toWaveConfig().Validate()
		if c.Hash() != wave.DefaultConfig().Hash() {
			wcfg = &c
		}
	}
	return wcfg
}
