package main

import (
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"candle/lang"
)

type marketStatus struct {
	text, tip string
	color     mygostyle.Color
}

func (a *application) marketStatus(t *ui.Theme, k palette) marketStatus {
	if a.replay.active {
		text := lang.T("回放中")
		return marketStatus{text: text, tip: text, color: k.amber}
	}
	text, color := a.streamState(t, k)
	tip := a.marketSourceTooltip()
	if tip == "" {
		tip = text + " · " + a.feedTip(a.symbol)
	} else if a.bar.fold >= foldMore {
		tip = text + "\n" + tip
	}
	return marketStatus{text: text, tip: tip, color: color}
}
