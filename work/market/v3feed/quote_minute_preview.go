package v3feed

import (
	"strconv"
	"time"
)

// QuoteMinutePreview contains observed price samples, not executed trades or
// an OHLCV candle. All prices are raw. It has no volume, finality, durable
// revision, or authority to update a Checkpoint. One instance per SSE epoch.
type QuoteMinutePreview struct {
	Symbol string
	Minute int64
	First, High, Low, Last float64
	Samples uint64
	EventAt, ReceivedAt int64
}

// Observe adds a regular-session quote to the current sampled minute only.
// An unknown/extended session revokes the preview. Receipt/event ordering
// protects against delayed callbacks, but does not establish trade ordering.
func (p *QuoteMinutePreview) Observe(q Quote, now time.Time) bool {
	ms:=now.UnixMilli()
	if !q.valid(ms)||q.Session!="regular"||q.Quality=="delayed"||
		ms-q.EventAt>15000||ms-q.ReceivedAt>15000 {
		*p=QuoteMinutePreview{}
		return false
	}
	if p.Symbol!="" && (p.Symbol!=q.Symbol||q.EventAt<p.EventAt||q.ReceivedAt<p.ReceivedAt){
		*p=QuoteMinutePreview{}
		return false
	}
	value,e:=strconv.ParseFloat(q.Last,64)
	if e!=nil{*p=QuoteMinutePreview{};return false}
	minute:=q.EventAt/60000*60000
	if minute!=ms/60000*60000{
		*p=QuoteMinutePreview{}
		return false
	}
	if p.Symbol==""||p.Minute!=minute{
		*p=QuoteMinutePreview{Symbol:q.Symbol,Minute:minute,First:value,High:value,Low:value,Last:value,Samples:1,EventAt:q.EventAt,ReceivedAt:q.ReceivedAt}
		return true
	}
	if q.EventAt==p.EventAt&&q.ReceivedAt==p.ReceivedAt{
		if value==p.Last{return true}
		*p=QuoteMinutePreview{}
		return false
	}
	p.High=max(p.High,value)
	p.Low=min(p.Low,value)
	p.Last=value
	p.EventAt,p.ReceivedAt=q.EventAt,q.ReceivedAt
	p.Samples++
	return true
}

// Visible expires at the minute boundary, even if the feed is silent.
// Caller also revokes the preview at disconnect, epoch or symbol changes.
func (p QuoteMinutePreview) Visible(symbol string,now time.Time)bool{
	ms:=now.UnixMilli()
	return p.Symbol==symbol&&symbol!=""&&p.Samples>0&&p.Minute==ms/60000*60000&&
		p.EventAt>=p.Minute&&p.ReceivedAt>=p.EventAt&&p.ReceivedAt<=ms&&
		ms-p.EventAt<=15000&&ms-p.ReceivedAt<=15000
}
