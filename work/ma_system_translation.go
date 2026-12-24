package main

import "candle/lang"

func maSystemTableText(kind, text string) string {
	if kind == "ma_system" || kind == "strat_ma_system" || kind == "accum_pro" || isFibAlgo(kind) {
		return lang.T(text)
	}
	return text
}
