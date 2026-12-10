package main

import (
	"candle/chanlun"
	"candle/market"
)

type chanConfluence = chanlun.Evidence
type chanHigher = chanlun.Higher
type chanSnapshotInput = chanlun.SnapshotInput
type chanConfluenceSnapshot = chanlun.ConfluenceSnapshot

func chanEvidence(bars []market.Bar, symbol, interval string) chanConfluence {
	return chanlun.EvaluateEvidence(bars, symbol, interval)
}
func chanHigherInterval(mkt, symbol, interval string) string {
	return chanlun.HigherInterval(mkt, symbol, interval)
}
func higherChanInterval(symbol, interval string) string {
	return chanHigherInterval("", symbol, interval)
}
func assessChanConfluenceSide(side string, evidence chanConfluence, higher chanHigher) string {
	return chanlun.AssessConfluenceSide(side, evidence, higher)
}
func buildChanConfluenceSnapshot(bars []market.Bar, symbol, interval string, evidence chanConfluence, higher chanHigher, input *chanSnapshotInput, asOf int64) *chanConfluenceSnapshot {
	return chanlun.BuildConfluenceSnapshot(bars, symbol, interval, evidence, higher, input, asOf)
}
