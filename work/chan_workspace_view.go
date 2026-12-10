package main

import (
	"candle/lang"
	"github.com/egoist/mygo/ui"
)

type chanWorkspacePage uint8

const (
	chanWorkspaceOverview chanWorkspacePage = iota
	chanWorkspaceStructure
	chanWorkspaceTracking
	chanWorkspaceResearch
)

func (p chanWorkspacePage) normalized() chanWorkspacePage {
	if p > chanWorkspaceResearch { return chanWorkspaceOverview }
	return p
}

func (p chanWorkspacePage) key() string {
	return [...]string{"overview","structure","tracking","research"}[p.normalized()]
}

// Keep navigation outside the scroll body and the selection in the existing
// per-cell view state. No analysis reset or settings write on tab changes.
func (a *application) watchChanWorkspaceTabs(c *ui.Context,t *ui.Theme,k palette) {
	ui.Row(c.Key("chan-workspace-tabs")).FillWidth().Shrink(0).Height(34).Padding(4,8).Gap(3).
		AlignItems(ui.Center).BorderWidth(0,0,1,0).BorderColor(k.line).Children(func(){
		for _,item:=range []struct{page chanWorkspacePage;label string}{
			{chanWorkspaceOverview,"总览"},{chanWorkspaceStructure,"结构"},
			{chanWorkspaceTracking,"跟踪"},{chanWorkspaceResearch,"研究"},
		}{
			selected:=a.chanWorkspacePage.normalized()==item.page
			label:=lang.T(item.label)
			b:=ui.ButtonBase(c.Key("chan-workspace-"+item.page.key())).Grow(1).Basis(0).MinWidth(0).Height(26).Radius(4).Center().Cursor(ui.CursorPointer).Label(label)
			fg,weight:=t.TextMuted,500
			if selected{b.Background(k.field).Border(1,k.line);fg,weight=k.text,600}else if b.Hovered(){b.Background(k.hover);fg=k.text}
			b.Children(func(){ui.Text(c,label).FontSize(11.5).FontWeight(weight).TextColor(fg).SingleLine()})
			if b.Clicked(){a.chanWorkspacePage=item.page;c.Invalidate()}
		}
	})
}
