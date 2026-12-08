package main

import (
	"context"
	"math"
	"reflect"

	"candle/market"
	"candle/pine"
	"candle/research"
)

type v3PineDiagnostic struct {
	Mode string `json:"mode"`
	EvaluatedAt int64 `json:"evaluated_at"`
	ChanDirection *int `json:"chan_direction"`
	WaveDirection *int `json:"wave_direction"`
	FusionCode *int `json:"fusion_code"`
}

const v3Diagnostic = "//@version=6\nindicator(\"Current geometry diagnostic\")\nplot(research.mode() == \"current_geometry\" ? 1 : 0)\nplot(chan.current_direction())\nplot(wave.current_direction())\nplot(fusion.current_relation())\nplot(wave.mode() == \"unavailable\" ? 1 : 0)"

func compareV3Geometry(out *v3NativeReport)(*research.Leg,*research.Leg){
	var a,b *research.Leg
	if n:=len(out.Pens);n>0{
		l:=out.Pens[n-1]
		a=&research.Leg{From:research.Point{OpenAt:l.From.OpenAt,Price:l.From.Price},To:research.Point{OpenAt:l.To.OpenAt,Price:l.To.Price}}
	}
	if n:=len(out.Wave);n>=2&&out.WaveStatus=="reconstructed"{
		x,y:=out.Wave[n-2],out.Wave[n-1]
		b=&research.Leg{From:research.Point{OpenAt:x.OpenAt,Price:x.Price},To:research.Point{OpenAt:y.OpenAt,Price:y.Price}}
	}
	out.Fusion=research.Compare(a,b)
	return a,b
}

func attachV3Fusion(ctx context.Context,out *v3NativeReport,bars []market.Bar)error{
	a,b:=compareV3Geometry(out)
	if e:=ctx.Err();e!=nil{return e}
	if len(bars)==0{return nil}
	last:=bars[len(bars)-1]
	current,e:=pine.NewCurrentResearchContext(out.Identity,out.Dataset.Symbol,out.Interval,last,out.EvaluatedAt,a,b)
	if e!=nil{return e}
	sc,e:=pine.Compile(v3Diagnostic)
	if e!=nil{return e}
	m:=sc.Run(nil,[]market.Bar{last},nil,0,pine.Env{Current:current,Ticker:out.Dataset.Symbol,Period:"1",IntervalMs:60000,WaveMode:"unavailable"})
	if m.Err!=nil{return m.Err}
	if len(m.Plots)!=5{return errV3NativeInput}
	for _,v:=range m.Plots{if len(v)!=1{return errV3NativeInput}}
	if m.Plots[0][0]!=1||m.Plots[4][0]!=1{return errV3NativeInput}
	for _,v:=range m.Plots[1:4]{if !math.IsNaN(v[0])&&v[0]!=-1&&v[0]!=0&&v[0]!=1{return errV3NativeInput}}
	n:=func(v float64)*int{if math.IsNaN(v){return nil};x:=int(v);return &x}
	p:=&v3PineDiagnostic{"current_geometry",out.EvaluatedAt,n(m.Plots[1][0]),n(m.Plots[2][0]),n(m.Plots[3][0])}
	if !reflect.DeepEqual(p.ChanDirection,out.Fusion.Chan.Direction)||!reflect.DeepEqual(p.WaveDirection,out.Fusion.Wave.Direction)||!reflect.DeepEqual(p.FusionCode,out.Fusion.Code){return errV3NativeInput}
	out.PineCurrent=p
	return ctx.Err()
}
