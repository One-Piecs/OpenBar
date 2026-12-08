package v3feed

import "time"

// ValidateRawMinuteCheckpoint admits only the source date-v1 snapshot.
// Minute labels are aligned; a missing CloseAt is not finality evidence.
func ValidateRawMinuteCheckpoint(p Checkpoint,now time.Time)error{
	if p.Dataset.Period!="1m"||p.Dataset.Basis!="date-v1"||p.Dataset.Adjustment!="none"||p.validate(10000)!=nil||p.Interval.End>now.UnixMilli(){return ErrInvalid}
	for _,o:=range p.Bars{
		b:=o.Bar
		if b.OpenAt%60000!=0||o.ReceivedAt<b.OpenAt||o.ReceivedAt>now.UnixMilli()||(b.CloseAt!=nil&&*b.CloseAt!=b.OpenAt+60000){return ErrInvalid}
	}
	return nil
}

func NewRawQuotePreviewBasis(p Checkpoint,now time.Time)(*QuotePreviewBasis,error){
	if e:=ValidateRawMinuteCheckpoint(p,now);e!=nil||p.Dataset.Session!="regular"||len(p.Bars)==0{return nil,ErrInvalid}
	o:=p.Bars[len(p.Bars)-1]
	return &QuotePreviewBasis{record:FactorRecord{Factors:FactorSet{Raw:p.Dataset}},window:p.Interval,lastAt:o.Bar.OpenAt,lastReceipt:o.ReceivedAt,lastConfirmed:o.Bar.Confirmed!=nil&&*o.Bar.Confirmed,raw:true},nil
}
