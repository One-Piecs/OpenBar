package main

// resetAnalysisReplayState advances the chart's common analysis epoch before
// invalidating feature-specific state. CHAN forecast/plan and native backtest
// identities also use this epoch to reject old results.
func (a *application) resetAnalysisReplayState() {
	a.cancelChanWork()
	a.analysisReplayGen++
	a.resetWaveReplayInputs()
}

// Preserve the historical entry point for market recovery and source changes.
// These paths advance exactly the same common epoch as explicit replay controls.
func (a *application) resetWaveReplayState() {
	a.resetAnalysisReplayState()
}
