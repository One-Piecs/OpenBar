package main

import (
	"candle/chanlun"
	"candle/market"
)

type chanCalibration = chanlun.Calibration

func calibrateChan(bars []market.Bar, old bool, current chanBias) chanCalibration {
	return chanlun.Calibrate(bars, old, current)
}
