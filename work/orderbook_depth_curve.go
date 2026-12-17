package main

import (
	"fmt"
	"math"
)

func orderBookShares(m bookMetrics) (bid, ask string) {
	total := m.TotalBidQty + m.TotalAskQty
	if total == 0 {
		return "50%", "50%"
	}
	bidPercent := int(math.Round(m.BidRatio * 100))
	small := min(m.TotalBidQty, m.TotalAskQty) / total * 100
	if small > 0 && small < 1 {
		minority, majority := "<0.01%", ">99.99%"
		if small >= 0.01 {
			minority = fmt.Sprintf("%.2f%%", small)
			majority = fmt.Sprintf("%.2f%%", 100-small)
		}
		if m.TotalBidQty < m.TotalAskQty {
			return minority, majority
		}
		return majority, minority
	}
	return fmt.Sprintf("%d%%", bidPercent), fmt.Sprintf("%d%%", 100-bidPercent)
}

func orderBookImbalanceWidths(width, bidRatio, scale float32) (bidWidth, gap float32) {
	// Keep a sliver for the smaller side and shrink the gap before it can
	// consume that side. The labels still report the measured proportions.
	minWidth := min(2/scale, width/2)
	bidWidth = min(max(width*bidRatio, minWidth), width-minWidth)
	gap = min(1.5, max(min(bidWidth, width-bidWidth)-minWidth, 0))
	return bidWidth, gap
}

func orderBookDepthY(cumulative, maxVolume float64, bottom, height, pixel float32) float32 {
	if cumulative <= 0 {
		return bottom
	}
	return bottom - max(float32(min(cumulative/maxVolume, 1))*height, pixel)
}
