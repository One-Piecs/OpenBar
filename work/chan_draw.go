package main

import (
	"candle/chanlun"
	"candle/lang"
	"candle/market"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
	"github.com/egoist/mygo/ui"
)

var chanIndicator = indKind{
	key: "chan", short: "Chan", name: "缠论结构", alias: "缠论 分型 笔 线段 中枢 chanlun chan theory", category: "趋势", decimals: -1,
	params: append([]paramDef{
		{name: "笔规则", kind: paramChoice, opts: []option{{"0", "新笔"}, {"1", "老笔"}}},
		{name: "显示分型", kind: paramBool, def: 1},
		{name: "显示笔", kind: paramBool, def: 1},
		{name: "显示线段", kind: paramBool, def: 1},
		{name: "显示笔中枢", kind: paramBool, def: 1},
		{name: "显示线段中枢", kind: paramBool, def: 1},
		{name: "显示类三买卖", kind: paramBool, def: 1},
		{name: "显示预判价位", kind: paramBool, def: 1},
		{name: "显示力度减弱与背驰", kind: paramBool, def: 1},
		{name: "显示中枢突破VWAP", kind: paramBool, def: 0},
	}, chanAdvancedParamDefs()...),
}

func chanShowCallouts(params []float64) bool {
	return len(params) <= 7 || params[7] != 0
}

func drawChan(cv canvas, chart *chanChart, params []float64, price func(float64) string) {
	pen, segment := ui.Hex("#4285df"), ui.Hex("#e49d27")
	zones := func(items []chanZone, color ui.Color) {
		for _, z := range items {
			if z.First > cv.to || z.Last < cv.from {
				continue
			}
			y := cv.y(z.High)
			box := ui.Rect{X: cv.x(z.First), Y: y, W: cv.x(z.Last) - cv.x(z.First), H: cv.y(z.Low) - y}
			cv.p.Fill(box, color.Alpha(0.12), 0)
			style := lineSolid
			if z.Broken {
				style = lineDashed
			}
			strokeBox(cv.p, box, cv.px, color.Alpha(0.7), style)
		}
	}
	legs := func(items []chanLeg, color ui.Color, width float32) {
		for _, l := range items {
			if l.From.Index > cv.to || l.To.Index < cv.from {
				continue
			}
			style := lineSolid
			if !l.Confirmed {
				style = lineDashed
			}
			strokeLine(cv.p, cv.x(l.From.Index), cv.y(l.From.Price), cv.x(l.To.Index), cv.y(l.To.Price), width, color, style)
		}
	}
	if params[4] != 0 {
		zones(chart.PenZones, pen)
	}
	if params[5] != 0 {
		zones(chart.SegmentZones, segment)
	}
	if params[2] != 0 {
		legs(chart.Pens, pen, 1.1)
	}
	if params[3] != 0 {
		legs(chart.Segments, segment, 1.8)
	}

	// Segment center labels have priority when the two layers overlap.
	var occupied []ui.Rect
	labels := func(items []chanZone, color ui.Color, prefix string) {
		for i, z := range items {
			if z.First > cv.to || z.Last < cv.from {
				continue
			}
			left := max(cv.r.X, cv.x(max(z.First, cv.from)))
			right := min(cv.r.X+cv.r.W, cv.x(min(z.Last, cv.to)))
			top := max(cv.r.Y, cv.y(z.High))
			bottom := min(cv.r.Y+cv.r.H, cv.y(z.Low))
			if right <= left || bottom <= top {
				continue
			}
			code := fmt.Sprintf("%s%d", lang.T(prefix), i+1)
			upper := fmt.Sprintf("%s · %s %s", code, lang.T("上沿 ZG"), price(z.High))
			lower := fmt.Sprintf("%s %s", lang.T("下沿 ZD"), price(z.Low))
			first, second := span(upper, 12, color, 0), span(lower, 12, color, 0)
			w1, h1 := cv.p.MeasureText(0, first)
			w2, h2 := cv.p.MeasureText(0, second)
			width, height := max(w1, w2), h1+h2
			full := right-left >= width+10 && bottom-top >= height+6
			if !full {
				first = span(code, 12, color, 600)
				width, height = cv.p.MeasureText(0, first)
				if right-left < max(40, width+10) || bottom-top < height+4 {
					continue
				}
			}
			area := ui.Rect{X: left + 5, Y: top + 2, W: width, H: height}
			overlaps := false
			for _, other := range occupied {
				if area.X < other.X+other.W+6 && area.X+area.W+6 > other.X && area.Y < other.Y+other.H+4 && area.Y+area.H+4 > other.Y {
					overlaps = true
					break
				}
			}
			if overlaps {
				continue
			}
			occupied = append(occupied, area)
			cv.p.RichText(area.X, area.Y, 0, first)
			if full {
				cv.p.RichText(area.X, area.Y+h1, 0, second)
			}
		}
	}
	if params[5] != 0 {
		labels(chart.SegmentZones, segment, "段")
	}
	if params[4] != 0 {
		labels(chart.PenZones, pen, "笔")
	}
	if params[6] != 0 {
		for _, z := range chart.SegmentZones {
			if z.Candidate == nil || z.Candidate.Index < cv.from || z.Candidate.Index > cv.to {
				continue
			}
			txt, color, offset := "类三卖候选", ui.Hex(barDown), float32(-16)
			if z.Candidate.Price > z.High {
				txt, color, offset = "类三买候选", ui.Hex(barUp), 4
			}
			cv.p.RichText(cv.x(z.Candidate.Index), cv.y(z.Candidate.Price)+offset, 0, span(lang.T(txt), 11, color, 0))
		}
	}
	if params[1] != 0 {
		for _, f := range chart.Pivots {
			if f.Index < cv.from || f.Index > cv.to {
				continue
			}
			c := ui.Hex(barUp)
			if f.Top {
				c = ui.Hex(barDown)
			}
			var path ui.Path
			cv.p.FillPath(path.Circle(cv.x(f.Index), cv.y(f.Price), 2.4), c)
		}
	}
}

// Raw indices are local to the admitted continuous suffix. Reject rather
// than clamp an invalid index; a chart viewport is not an input prefix.
func chanAdvancedDrawIndex(bars []market.Bar,offset,index int,asOf int64)(int,bool){
	if offset<0||offset>=len(bars)||index<0||index>=len(bars)-offset {return 0,false}
	i:=offset+index
	return i,bars[i].T>0&&bars[i].T<asOf
}

func chanAdvancedDrawPrice(v float64)bool{return v>0&&!math.IsNaN(v)&&!math.IsInf(v,0)}

// Copy only the presentation structure; all cached/core indices remain
// local to the original admitted suffix. Merged is not a raw index.
func chanAdvancedChartForDisplay(raw chanChart,bars []market.Bar,offset int,asOf int64)chanChart{
	var out chanChart
	index:=func(i int)(int,bool){return chanAdvancedDrawIndex(bars,offset,i,asOf)}
	point:=func(p chanPoint)(chanPoint,bool){
		i,ok:=index(p.Index);p.Index=i
		return p,ok&&chanAdvancedDrawPrice(p.Price)
	}
	for _,p:=range raw.Pivots{
		mapped,ok:=point(p.Point)
		known,visible:=index(p.Known)
		if !ok||!visible||known<mapped.Index {continue}
		p.Point,p.Known=mapped,known
		out.Pivots=append(out.Pivots,p)
	}
	legs:=func(items []chanLeg)[]chanLeg{
		var result []chanLeg
		for _,l:=range items{
			from,f:=point(l.From);to,t:=point(l.To)
			low,lo:=point(l.Span.Low);high,hi:=point(l.Span.High)
			known,k:=index(l.Known)
			if !f||!t||!lo||!hi||!k||from.Index>=to.Index||known<to.Index {continue}
			l.From,l.To,l.Span.Low,l.Span.High,l.Known=from,to,low,high,known
			result=append(result,l)
		}
		return result
	}
	out.Pens,out.Segments=legs(raw.Pens),legs(raw.Segments)
	for _,z:=range raw.PenZones {
		first,f:=index(z.First);last,l:=index(z.Last)
		if !f||!l||last<first||!chanAdvancedDrawPrice(z.Low)||!chanAdvancedDrawPrice(z.High)||z.Low>z.High {continue}
		z.First,z.Last,z.Candidate=first,last,nil
		out.PenZones=append(out.PenZones,z)
	}
	// Legacy segment zones and Legacy class-three candidates are not
	// Advanced centers/BSP. Do not copy or relabel them.
	return out
}

type chanBSPGroup struct{
	index int
	price float64
	buy,confirmed bool
	points []chanlun.BSP
}

// Group types at the same raw endpoint, retaining individual evidence
// for the tooltip. Confirmed and candidate groups never share a label.
func chanAdvancedBSPGroups(result *chanlun.AdvancedResult,bars []market.Bar,offset int,params []float64)[]chanBSPGroup{
	if result==nil||len(params)<=chanParamShowCandidate{return nil}
	type endpoint struct{index int;price float64;buy,confirmed bool}
	positions:=map[endpoint]int{}
	var groups []chanBSPGroup
	for _,p:=range result.BSPs{
		buy:=p.Type=="B1"||p.Type=="B2"||p.Type=="B3"
		sell:=p.Type=="S1"||p.Type=="S2"||p.Type=="S3"
		if !buy&&!sell||buy&&p.Side!="buy"||sell&&p.Side!="sell"||!chanAdvancedDrawPrice(p.Price){continue}
		i,ok:=chanAdvancedDrawIndex(bars,offset,p.EndIndex,result.AsOf)
		k,known:=chanAdvancedDrawIndex(bars,offset,p.KnownIndex,result.AsOf)
		if !ok||!known||k<i||p.EndAt!=bars[i].T||p.KnownAt<=bars[k].T||p.KnownAt>result.AsOf {continue}
		confirmed:=p.Status=="confirmed"
		switch p.Status{
		case "confirmed":
			c,valid:=chanAdvancedDrawIndex(bars,offset,p.ConfirmedIndex,result.AsOf)
			if params[chanParamShowBSP]==0||!valid||c<k||p.ConfirmedAt<=bars[c].T||
				p.ConfirmedAt<p.KnownAt||p.ConfirmedAt>result.AsOf {continue}
		case "candidate":
			if params[chanParamShowCandidate]==0||p.ConfirmedIndex!=-1||p.ConfirmedAt!=0 {continue}
		default:continue
		}
		key:=endpoint{i,p.Price,buy,confirmed}
		if j,exists:=positions[key];exists {groups[j].points=append(groups[j].points,p);continue}
		positions[key]=len(groups)
		groups=append(groups,chanBSPGroup{index:i,price:p.Price,buy:buy,confirmed:confirmed,points:[]chanlun.BSP{p}})
	}
	// Prefer confirmed groups on a crowded chart; deterministic ordering
	// makes screenshot and collision behavior independent of map iteration.
	slices.SortStableFunc(groups,func(a,b chanBSPGroup)int{
		if a.confirmed!=b.confirmed {if a.confirmed{return -1};return 1}
		if a.index!=b.index {if a.index<b.index{return -1};return 1}
		if a.price<b.price{return -1};if a.price>b.price{return 1};return 0
	})
	for i:=range groups {
		slices.SortStableFunc(groups[i].points,func(a,b chanlun.BSP)int{
			if a.Type!=b.Type{return strings.Compare(a.Type,b.Type)}
			return strings.Compare(a.ID,b.ID)
		})
	}
	return groups
}

func (g chanBSPGroup) label()string{
	var types []string
	for _,p:=range g.points {if !slices.Contains(types,p.Type){types=append(types,p.Type)}}
	label:=strings.Join(types,"/")
	if !g.confirmed {label+=" · "+lang.T("BSP候选")}
	return label
}

func chanBSPTooltip(g chanBSPGroup,id chanlun.AlgorithmIdentity)[]string{
	stamp:=func(t int64)string{if t<=0{return "—"};return time.UnixMilli(t).UTC().Format("2006-01-02 15:04:05 UTC")}
	lines:=[]string{string(id.Engine)+" · "+id.Version}
	for _,p:=range g.points{
		state:=lang.T("BSP已确认")
		if !g.confirmed {state=lang.T("BSP候选")}
		lines=append(lines,p.Type+" · "+state,lang.F("BSP端点：%s",stamp(p.EndAt)),lang.F("BSP可见：%s",stamp(p.KnownAt)),lang.F("BSP确认：%s",stamp(p.ConfirmedAt)))
		metric:=p.MetricName
		if metric=="" {metric="—"}
		ratio:="—"
		if p.Ratio!=nil&&!math.IsNaN(*p.Ratio)&&!math.IsInf(*p.Ratio,0){ratio=fmt.Sprintf("%.4f",*p.Ratio)}
		if p.RatioKind=="retrace_ratio" {lines=append(lines,lang.F("BSP回撤比：%s",ratio))
		}else {lines=append(lines,lang.F("BSP指标：%s · 比率 %s",metric,ratio))}
	}
	return lines
}

func chanBSPFits(r,plot ui.Rect,occupied []ui.Rect)bool{
	if r.X<plot.X||r.Y<plot.Y||r.X+r.W>plot.X+plot.W||r.Y+r.H>plot.Y+plot.H{return false}
	for _,other:=range occupied{if meets(r,other){return false}}
	return true
}

// Native DIP coordinates and existing outer clip; never remap an endpoint
// to the viewport boundary or extend the y-axis for a marker.
func drawChanBSP(cv canvas,plot ui.Rect,groups []chanBSPGroup,id chanlun.AlgorithmIdentity,occupied []ui.Rect){
	reservations:=slices.Clone(occupied)
	var hover *chanBSPGroup
	var anchor ui.Rect
	for i:=range groups{
		g:=&groups[i]
		if g.index<cv.from||g.index>cv.to {continue}
		x,y:=cv.x(g.index),cv.y(g.price)
		if math.IsNaN(float64(x))||math.IsNaN(float64(y))||x<plot.X+3||x>plot.X+plot.W-3||
			y<plot.Y+3||y>plot.Y+plot.H-3 {continue}
		color:=ui.Hex(barDown)
		if g.buy{color=ui.Hex(barUp)}
		style:=lineSolid
		if !g.confirmed{style=lineDashed}
		label:=span(g.label(),11,color,600)
		w,h:=cv.p.MeasureText(0,label)
		w,h=w+10,h+6
		if w>plot.W||h>plot.H{continue}
		left:=max(plot.X,min(x-w/2,plot.X+plot.W-w))
		top:=y+8
		if !g.buy{top=y-h-8}
		var box ui.Rect
		found:=false
		for _,dy:=range []float32{0,h+4,2*(h+4),-h-16}{
			if !g.buy{dy=-dy}
			box=ui.Rect{X:left,Y:top+dy,W:w,H:h}
			if chanBSPFits(box,plot,occupied){found=true;break}
		}
		if !found{continue}
		occupied=append(occupied,box)
		edge:=box.Y
		if box.Y<y{edge=box.Y+box.H}
		strokeLine(cv.p,x,y,max(box.X,min(x,box.X+box.W)),edge,max(cv.px,1),color,style)
		if g.confirmed{
			var path ui.Path
			cv.p.FillPath(path.Circle(x,y,3),color)
		}else{
			strokeBox(cv.p,ui.Rect{X:x-3,Y:y-3,W:6,H:6},max(cv.px,1),color,lineDashed)
		}
		cv.p.Fill(box,cv.k.bg,3)
		if g.confirmed{cv.p.Fill(box,color.Alpha(.15),3)}
		strokeBox(cv.p,box,max(cv.px,1),color,style)
		cv.p.RichText(box.X+5,box.Y+3,0,label)
		if cv.main&&cv.over&&cv.hx>=box.X&&cv.hx<=box.X+box.W&&cv.hy>=box.Y&&cv.hy<=box.Y+box.H{
			hover,anchor=g,box
		}
	}
	if hover==nil{return}
	// Hover-only painter tooltip, no input capture or additional UI node.
	// Keep the complete metadata inside the available plot or omit it
	// on very narrow plots (the Structure card will provide the same data).
	var lines []ui.Span
	var width,height float32
	for _,line:=range chanBSPTooltip(*hover,id){
		sp:=span(line,11,cv.k.text,0)
		w,h:=cv.p.MeasureText(0,sp)
		width=max(width,w);height+=h
		lines=append(lines,sp)
	}
	width,height=width+12,height+10
	if width>plot.W||height>plot.H{return}
	box:=ui.Rect{X:max(plot.X,min(anchor.X,plot.X+plot.W-width)),Y:anchor.Y+anchor.H+4,W:width,H:height}
	if box.Y+box.H>plot.Y+plot.H{box.Y=anchor.Y-height-4}
	if !chanBSPFits(box,plot,reservations){return}
	cv.p.Fill(box,cv.k.bg,4)
	strokeBox(cv.p,box,max(cv.px,1),cv.k.line,lineSolid)
	top:=box.Y+5
	for _,sp:=range lines{
		cv.p.RichText(box.X+6,top,0,sp)
		_,h:=cv.p.MeasureText(0,sp);top+=h
	}
}
