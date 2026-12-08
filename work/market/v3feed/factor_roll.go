package v3feed

import (
	"reflect"
	"time"
)

// ResolveFactorSuccessor validates both exact records, preserving the raw
// dataset and factor source. Automatic replacement cannot roll back a
// registry version, availability time, or the covered endpoint.
func ResolveFactorSuccessor(oldRaw []byte,oldPin string,newRaw []byte,newPin string,d Dataset,days int,now time.Time)(Interval,bool,error){
	old,e:=readFactors(oldRaw,oldPin)
	if e!=nil||old.Factors.Raw!=d||old.RegisteredAt>now.UnixMilli(){return Interval{},false,ErrFactors}
	if newPin==oldPin{
		if digest(newRaw)!=oldPin{return Interval{},false,ErrFactors}
		return Interval{},false,nil
	}
	next,e:=readFactors(newRaw,newPin)
	if e!=nil||next.Factors.Raw!=d||next.Factors.Source!=old.Factors.Source||
		next.ID<=old.ID||next.RegisteredAt<old.RegisteredAt||next.Factors.KnownAt<old.Factors.KnownAt||
		next.Factors.Interval.End<old.Factors.Interval.End{return Interval{},false,ErrFactors}
	_,i,e:=ResolveForwardWindow(newRaw,newPin,d,days,now)
	if e!=nil{return Interval{},false,e}
	return i,true,nil
}

// ValidateRollingSnapshot requires the same storage epoch and monotonic
// event cursor. Observations in the overlapping range may be revised,
// but cannot disappear, regress, or change at an unchanged revision.
func ValidateRollingSnapshot(prior,next Checkpoint)error{
	if prior.validate(10000)!=nil||next.validate(10000)!=nil{return ErrResync}
	return validateRollingOverlap(prior,next)
}

// Both inputs must already have passed Checkpoint validation.
func validateRollingOverlap(prior,next Checkpoint)error{
	if prior.Dataset!=next.Dataset||next.Interval.End<prior.Interval.End||next.Interval.Start>=prior.Interval.End{return ErrResync}
	a,_:=parseCursor(prior.Dataset,prior.Cursor,false)
	b,_:=parseCursor(next.Dataset,next.Cursor,false)
	if a.db!=b.db||b.event<a.event{return ErrResync}
	j:=0
	for _,old:=range prior.Bars{
		at:=old.Bar.OpenAt
		if at<next.Interval.Start||at>=next.Interval.End{continue}
		for j<len(next.Bars)&&next.Bars[j].Bar.OpenAt<at{j++}
		if j==len(next.Bars)||next.Bars[j].Bar.OpenAt!=at{return ErrResync}
		n:=next.Bars[j]
		or,_:=number(old.Revision);nr,_:=number(n.Revision)
		oc,_:=number(old.CommitID);nc,_:=number(n.CommitID)
		if nr<or||nc<oc||n.ReceivedAt<old.ReceivedAt||!preservesFinality(old,n)||(nr==or&&!reflect.DeepEqual(old,n))||
			(nr>or&&(b.event==a.event||(nc==oc&&n.ReceivedAt<=old.ReceivedAt))){return ErrResync}
	}
	return nil
}
