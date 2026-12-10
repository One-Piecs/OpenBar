package main

import "github.com/egoist/mygo/ui"

func analysisCard(c *ui.Context, k palette, body func()) {
	ui.Column(c).FillWidth().Padding(11, 12, 11, 12).Gap(8).Radius(8).Background(k.field).Border(1, k.line).Children(body)
}

func analysisBadge(c *ui.Context, text string, fg, bg ui.Color) {
	ui.Row(c).Padding(2, 7).Radius(4).Background(bg).Shrink(0).AlignItems(ui.Center).Children(func() {
		ui.Text(c, text).FontSize(10.5).FontWeight(600).TextColor(fg).SingleLine()
	})
}
