package main

import (
	"slices"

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

// Stable standard navigation, plus only existing explicitly enabled extensions.
func waveWorkspaceDegrees(res wave.AnalysisResult)[]wave.Degree{
	order:=slices.Clone(wave.StandardDegrees)
	for _,d:=range res.Order{
		if !slices.Contains(order,d)&&slices.Contains(wave.IntradayExtensionDegrees,d){order=append(order,d)}
	}
	return order
}
func waveWorkspaceDegreeAvailable(res wave.AnalysisResult,d wave.Degree)bool{
	row:=res.Levels[d]
	return row!=nil&&!row.Skipped&&len(row.Bars)>0
}

func(a *application)watchWaveWorkspaceDegrees(c *ui.Context,t *ui.Theme,k palette,res wave.AnalysisResult){
	selected:=a.selectedWaveDegree(res)
	ui.Text(c,lang.T("当前分析级别")).FontSize(10.5).TextColor(t.TextMuted)
	ui.Text(c,lang.T("仅可选择已有有效数据的级别")).FontSize(10).TextColor(t.TextMuted)
	ui.Grid(c).Columns(3).GapX(4).GapY(4).FillWidth().Children(func(){
		for _,deg:=range waveWorkspaceDegrees(res){
			available:=waveWorkspaceDegreeAvailable(res,deg)
			b:=ui.ButtonBase(c.Key("wave-quick-degree-"+string(deg))).Height(24).Radius(4).Center().Label(string(deg)).Border(1,k.line)
			fg:=t.TextMuted
			if available{
				b.Cursor(ui.CursorPointer)
				if deg==selected{b.Background(k.field).Border(1,k.accent);fg=k.text}else if b.Hovered(){b.Background(k.hover)}
			}else{b.Tooltip(lang.T("该级别数据暂不可用"))}
			b.Children(func(){ui.Text(c,string(deg)).FontSize(11).TextColor(fg).SingleLine()})
			if available&&b.Clicked(){a.waveDegree=deg;c.Invalidate()}
		}
	})
}
