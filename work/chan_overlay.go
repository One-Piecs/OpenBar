package main

import (
	"math"
	"slices"

	"candle/chanlun"
	"candle/lang"
	"github.com/egoist/mygo/ui"
)

type chanDisplayStructure struct {
	chart *chanChart
	advanced *chanlun.AdvancedResult
	offset,count int
}

// Presentation only. Never assign this view to series.structure/bias or
// pass it to any Legacy signal, plan, forecast or calibration consumer.
func (a *application) displayChanStructure(ind *indicator, s *series) chanDisplayStructure {
	if s==nil||s.chanSeriesState==nil {return chanDisplayStructure{}}
	legacy:=chanDisplayStructure{chart:&s.structure}
	if ind==nil||len(ind.Params)<=chanParamEngine||ind.Params[chanParamEngine]!=1 {return legacy}
	result,key,ok:=a.visibleChanAdvancedKey(ind,s)
	offset,count:=key.Scope.Offset,key.Count
	if !ok||result==nil||offset<0||offset>=len(a.bars)||count<=0||count>len(a.bars)-offset||
		result.Status!="core_ready"||result.Identity.Engine!=chanlun.EngineAdvanced||
		result.Identity!=key.Identity||result.InputFingerprint!=key.Fingerprint||result.AsOf!=key.AsOf {
		return legacy
	}
	chart:=chanAdvancedChartForDisplay(result.Chart,a.bars[:offset+count],offset,result.AsOf)
	return chanDisplayStructure{chart:&chart,advanced:result,offset:offset,count:count}
}

// Legend reflects the actual current selector, not the requested mode.
// Levels/VWAP remain the Legacy model even when structure is Advanced.
func (a *application) chanStructureLegend(ind *indicator,s *series) string {
	if ind==nil||ind.Hidden||len(ind.Params)<=chanParamEngine||ind.Params[chanParamEngine]!=1 {return ""}
	if a.set.Chart.Type=="renko" {return lang.T("结构隐藏 · 价位 Legacy")}
	if _,_,ok:=a.visibleChanAdvanced(ind,s);ok {return lang.T("Advanced · 价位 Legacy")}
	return lang.T("Legacy · Advanced 未就绪")
}

// Keep the marker/hover layer clear of fixed right-hand overlays. This
// never changes the VPVR width, callout placement or price range.
func (a *application) chanBSPPlot(cv canvas) ui.Rect {
	r:=cv.r
	callouts:=false
	if cv.to==len(a.bars)-1 {
		for i:=range a.indicators {
			ind:=&a.indicators[i]
			if ind.Kind=="chan"&&!ind.Hidden&&chanShowCallouts(ind.Params)&&a.chanSeriesCalloutsVisible(a.series[ind.ID]) {callouts=true;break}
		}
	}
	var reserved float32
	for i:=range a.indicators {
		ind:=&a.indicators[i]
		if ind.Kind=="vpvr"&&!ind.Hidden {
			_,_,pct,_:=vpvrParams(ind)
			reserved=max(reserved,chanVPVRWidth(r.W,pct,callouts))
		}
	}
	if callouts {reserved+=chanCalloutWidth(r.W)+20}
	r.W=max(0,r.W-reserved)
	return r
}

// chanOverlayRange adds the existing Chan callout prices to the chart range.
func (a *application) chanOverlayRange(ind *indicator, s *series, to, displayCount int, lo, hi float64, log bool) (float64, float64) {
	if displayCount > 0 && to == displayCount-1 && chanShowCallouts(ind.Params) && a.chanSeriesCalloutsVisible(s) {
		addVal := func(v float64) {
			if v > 0 && !math.IsInf(v, 0) && !math.IsNaN(v) && (!log || v > 0) {
				lo = min(lo, v)
				hi = max(hi, v)
			}
		}
		if !a.chanShowPlan {
			if a.chanForecastChartVisible(s.forecast, a.chanDataFresh(), s.forecastSnapshot) {
				if side, ok := a.activeChanForecastSide(s.forecast); ok {
					for _, v := range []float64{side.ZoneLow, side.ZoneHigh, side.TriggerPrice, side.InvalidationPrice, side.Targets[0].Price, side.Targets[1].Price} {
						addVal(v)
					}
				} else {
					if s.forecast.Support != nil {
						addVal(s.forecast.Support.Price)
					}
					if s.forecast.Resistance != nil {
						addVal(s.forecast.Resistance.Price)
					}
				}
			}
		} else if plan, ok := a.chanChartPlan(s); ok {
			for _, v := range []float64{plan.Stop, plan.EntryLow, plan.EntryHigh, plan.Target1, plan.Target2} {
				addVal(v)
			}
		}
	}
	return lo, hi
}

// drawChanOverlay preserves the raw-bar drawing and callout rules.
func (a *application) drawChanOverlay(cv canvas, ind *indicator, s *series) {
	// Renko bricks do not have a one-to-one mapping to the raw bars
	// used by the Chan analysis, so drawing its indices would misalign.
	if a.set.Chart.Type != "renko" {
		selected:=a.displayChanStructure(ind,s)
		price:=func(v float64) string {return formatPrice(v,a.chartDecimals(v))}
		if selected.advanced!=nil {
			// Advanced uses only advanced pen zones. Segment zones and
			// class-three candidates are Legacy-only; leave stored flags intact.
			params:=slices.Clone(ind.Params[:chanLegacyParamCount])
			params[5],params[6]=0,0
			cv.p.Clip(cv.r,0,func(){
				drawChan(cv,selected.chart,params,price)
				plot:=a.chanBSPPlot(cv)
				if plot.W>0&&plot.H>0 {
					var avoid []ui.Rect
					if a.legendBox.W>0&&a.legendBox.H>0 {
						avoid=append(avoid,ui.Rect{X:cv.r.X+a.legendBox.X,Y:cv.r.Y+a.legendBox.Y,W:a.legendBox.W,H:a.legendBox.H})
					}
					groups:=chanAdvancedBSPGroups(selected.advanced,a.bars[:selected.offset+selected.count],selected.offset,ind.Params)
					cv.p.Clip(plot,0,func(){drawChanBSP(cv,plot,groups,selected.advanced.Identity,avoid)})
				}
			})
		} else if selected.chart!=nil {
			drawChan(cv,selected.chart,ind.Params,price)
		}
		if chanShowBreakoutVWAP(ind.Params) && s.planReady && a.chanDataFresh() {
			drawChanBreakoutVWAP(cv,s.breakoutVWAP)
		}
		if selected.advanced==nil&&chanShowDivergence(ind.Params) {
			drawChanDivergence(cv, s.divergenceSignals)
		}
	}
	display, _ := a.displayBars()
	if len(display) > 0 && cv.to == len(display)-1 && chanShowCallouts(ind.Params) && a.chanSeriesCalloutsVisible(s) {
		if !a.chanShowPlan {
			a.drawChanForecast(cv, s.forecast, a.chanDataFresh(), s.forecastSnapshot)
		} else if plan, ok := a.chanChartPlan(s); ok {
			a.drawChanPlan(cv, plan)
		}
	}
}
