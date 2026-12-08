package v3feed

import (
	"math"
	"strconv"
	"time"
)

// QuotePreviewBasis binds a display-only price sample projection to the
// exact accepted raw checkpoint and its registered factor record.
// No extrapolation, volume, synthetic Bar, analysis identity or durable write.
type QuotePreviewBasis struct {
	record FactorRecord
	window Interval
	lastAt,lastReceipt int64
	lastConfirmed bool
	pin string
	raw bool
}
type AdjustedQuotePreview struct {
	Minute int64
	First,High,Low,Last float64
	Samples uint64
	FactorPin string
}

func NewQuotePreviewBasis(p Checkpoint,raw []byte,pin string,now time.Time)(*QuotePreviewBasis,error){
	if p.Dataset.Period!="1m"||p.Dataset.Session!="regular"||p.Dataset.Basis!="date-v1"||len(p.Bars)==0||p.validate(10000)!=nil{return nil,ErrFactors}
	r,e:=readFactors(raw,pin)
	if e!=nil||r.Factors.Raw!=p.Dataset||p.Interval.Start<r.Factors.Interval.Start||p.Interval.End>r.Factors.Interval.End||r.RegisteredAt>now.UnixMilli(){return nil,ErrFactors}
	o:=p.Bars[len(p.Bars)-1]
	if o.ReceivedAt<o.Bar.OpenAt||o.ReceivedAt>now.UnixMilli(){return nil,ErrFactors}
	return &QuotePreviewBasis{record:r,window:p.Interval,lastAt:o.Bar.OpenAt,lastReceipt:o.ReceivedAt,lastConfirmed:o.Bar.Confirmed!=nil&&*o.Bar.Confirmed,pin:pin},nil
}

// Project only observed samples under a single covered factor band. A
// current minute may lie outside the registered range; in that case there
// is deliberately no price-axis overlay. Receipt comparison is a
// conservative exclusion, not an inferred upstream event watermark.
func(b *QuotePreviewBasis) Project(p QuoteMinutePreview,now time.Time)(AdjustedQuotePreview,bool){
	var out AdjustedQuotePreview
	if b==nil||!p.Visible(b.record.Factors.Raw.Symbol,now)||p.EventAt<=b.lastReceipt||p.Minute<b.window.Start||(!b.raw&&p.EventAt>=b.window.End)||b.record.RegisteredAt>now.UnixMilli(){return out,false}
	if p.Minute!=b.lastAt&&p.Minute!=b.lastAt+60000{return out,false}
	if p.Minute==b.lastAt&&b.lastConfirmed{return out,false}
	if b.raw{
		for _,v:=range []float64{p.First,p.High,p.Low,p.Last}{if v<=0||math.IsInf(v,0)||math.IsNaN(v){return out,false}}
		if p.High<max(p.First,p.Last)||p.Low>min(p.First,p.Last){return out,false}
		return AdjustedQuotePreview{Minute:p.Minute,First:p.First,High:p.High,Low:p.Low,Last:p.Last,Samples:p.Samples},true
	}
	for _,band:=range b.record.Factors.Bands{
		if p.Minute<band.Interval.Start||p.EventAt>=band.Interval.End{continue}
		f,e:=strconv.ParseFloat(band.Factor,64)
		if e!=nil||f<=0||math.IsInf(f,0)||math.IsNaN(f){return out,false}
		a:=AdjustedQuotePreview{Minute:p.Minute,First:p.First*f,High:p.High*f,Low:p.Low*f,Last:p.Last*f,Samples:p.Samples,FactorPin:b.pin}
		for _,v:=range []float64{a.First,a.High,a.Low,a.Last}{if v<=0||math.IsInf(v,0)||math.IsNaN(v){return out,false}}
		if a.High<max(a.First,a.Last)||a.Low>min(a.First,a.Last){return out,false}
		return a,true
	}
	return out,false
}
