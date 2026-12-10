package main

import (
	"candle/lang"
	"github.com/egoist/mygo/ui"
)

// Shared visual navigation only. It owns no indicator, settings or engine state.
func analysisWorkspaceTabs(c *ui.Context,t *ui.Theme,k palette,prefix string,selected int,keys,labels []string) int {
	next:=selected
	ui.Row(c.Key(prefix+"-workspace-tabs")).FillWidth().Shrink(0).Height(34).Padding(4,8).Gap(3).
		AlignItems(ui.Center).BorderWidth(0,0,1,0).BorderColor(k.line).Children(func(){
		for i,key:=range keys{
			label:=lang.T(labels[i])
			b:=ui.ButtonBase(c.Key(prefix+"-workspace-"+key)).Grow(1).Basis(0).MinWidth(0).Height(26).Radius(4).Center().Cursor(ui.CursorPointer).Label(label)
			fg,weight:=t.TextMuted,500
			// Reserve the same border in every state to avoid hover jitter.
			b.Border(1,ui.Color{})
			if selected==i{b.Background(k.field).Border(1,k.line);fg,weight=k.text,600}else if b.Hovered(){b.Background(k.hover);fg=k.text}
			b.Children(func(){ui.Text(c,label).FontSize(11.5).FontWeight(weight).TextColor(fg).SingleLine()})
			if b.Clicked(){next=i;c.Invalidate()}
		}
	})
	return next
}
