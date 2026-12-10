package main

// resetAnalysisReplayState advances the chart's common analysis epoch before
// invalidating feature-specific state. CHAN forecast/plan and native backtest
// identities also use this epoch to reject old results.
func (a *application) resetAnalysisReplayState() {
	a.analysisReplayGen++
	a.resetWaveReplayInputs()
}
