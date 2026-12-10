package main

import (
	"candle/lang"
	"candle/wave"
	"github.com/egoist/mygo/ui"
)

type waveWorkspacePage uint8
const (
	waveWorkspaceOverview waveWorkspacePage = iota
	waveWorkspaceStructure
	waveWorkspaceScenario
	waveWorkspaceTracking
)
func(p waveWorkspacePage) normalized() waveWorkspacePage {
	if p>waveWorkspaceTracking{return waveWorkspaceOverview}
	return p
}
func(p waveWorkspacePage) key()string{return [...]string{"overview","structure","scenario","tracking"}[p.normalized()]}
func(a *application)watchWaveWorkspaceTabs(c *ui.Context,t *ui.Theme,k palette){
	a.waveWorkspacePage=waveWorkspacePage(analysisWorkspaceTabs(c,t,k,"wave",int(a.waveWorkspacePage.normalized()),[]string{"overview","structure","scenario","tracking"},[]string{"总览","结构","推演","跟踪"}))
}

// Use only degrees actually present in this result; no synthetic levels.
func(a *application)watchWaveWorkspaceDegrees(c *ui.Context,t *ui.Theme,k palette,res wave.AnalysisResult){
	selected:=a.selectedWaveDegree(res)
	ui.Text(c,lang.T("当前分析级别")).FontSize(10.5).TextColor(t.TextMuted)
	ui.Grid(c).Columns(3).GapX(4).GapY(4).FillWidth().Children(func(){
		for _,deg:=range res.Order{
			if res.Levels[deg]==nil{continue}
			b:=ui.ButtonBase(c.Key("wave-quick-degree-"+string(deg))).Height(24).Radius(4).Center().Cursor(ui.CursorPointer).Label(string(deg)).Border(1,k.line)
			fg:=t.TextMuted
			if deg==selected{b.Background(k.field).Border(1,k.accent);fg=k.text}else if b.Hovered(){b.Background(k.hover)}
			b.Children(func(){ui.Text(c,string(deg)).FontSize(11).TextColor(fg).SingleLine()})
			if b.Clicked(){a.waveDegree=deg;c.Invalidate()}
		}
	})
}
