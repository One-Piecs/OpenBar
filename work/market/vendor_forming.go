package market

import (
	"slices"
	"strings"
)

// CandleStreamOrder identifies a validated reliable frame, not an exchange
// trade timestamp. The connection number is process-local, never a token.
type CandleStreamOrder struct{
	Connection uint64
	Sequence uint64
}
func(o CandleStreamOrder) Valid()bool{return o.Connection!=0&&o.Sequence!=0}

type VendorForming struct {
	Bar Bar
	At int64 // local stream receipt time, not exchange event time
	Order CandleStreamOrder `json:",omitempty"`
	Previous []VendorForming // immutable, ordered earlier actual frames
}

const MaxVendorVisualBuckets=8

// Retain actual observations, not a synthetic time grid. Same-bucket
// updates share the immutable prefix; only rollover allocates a new prefix.
func NextVendorForming(old *VendorForming,b Bar,at int64,orders ...CandleStreamOrder)*VendorForming{
	var order CandleStreamOrder
	if len(orders)>0{order=orders[0]}
	if old!=nil{
		if b.T<old.Bar.T||at<old.At{return nil}
		if old.Order.Valid()&&order.Valid()&&(order.Connection!=old.Order.Connection||order.Sequence<=old.Order.Sequence){return nil}
	}
	p:=&VendorForming{Bar:b,At:at,Order:order}
	if old==nil{return p}
	if b.T==old.Bar.T{p.Previous=old.Previous;return p}
	prev:=VendorForming{Bar:old.Bar,At:old.At,Order:old.Order}
	p.Previous=make([]VendorForming,0,min(len(old.Previous)+1,MaxVendorVisualBuckets-1))
	p.Previous=append(p.Previous,old.Previous[max(0,len(old.Previous)-(MaxVendorVisualBuckets-2)):]...)
	p.Previous=append(p.Previous,prev)
	return p
}

// Display only: an actual Hub forming row may replace the current bucket
// or occupy the immediately following bucket. Never invent a gap or trade.
func VendorFormingEligible(last Bar,p VendorForming,verifiedAt,period,now int64,eth bool)bool{
	return VendorFormingRejection(last,p,verifiedAt,period,now,eth)==""
}

// A flat zero-volume official row is a possible carry-forward placeholder.
// Its REST request cut is not evidence that it contains any trade. An
// already-observed actual forming row may remain visible across that cut
// only with reliable stream identity and a cut inside the same bucket.
// Legacy/unsequenced observations retain the existing strict receipt gate.
// This is a display decision, never a vendor history correction.
func vendorPlaceholderTrade(last Bar,p VendorForming,verifiedAt,period int64)bool{
	b:=p.Bar
	if b.T!=last.T||last.V!=0||last.O!=last.H||last.O!=last.L||last.O!=last.C||b.V<=0{return false}
	if p.At>verifiedAt{return true}
	return ValidVendorClosed(last)&&p.Order.Valid()&&verifiedAt>=last.T&&verifiedAt<last.T+period
}

// Keep the rejection reason in the same predicate used by the painter,
// so copied diagnostics cannot accidentally report a different policy.
func VendorFormingRejection(last Bar,p VendorForming,verifiedAt,period,now int64,eth bool)string{
	b:=p.Bar
	switch {
	case period<=0 || !ValidVendorClosed(b):return "INVALID_OHLCV"
	case b.T<last.T:return "OLDER_BUCKET"
	case b.T>last.T+period:return "MISSING_BUCKET"
	case now<b.T||now>=b.T+period:return "BUCKET_NOT_FORMING"
	case p.At<b.T||p.At>=b.T+period||p.At>now+2_000:return "RECEIPT_OUTSIDE_BUCKET"
	}
	switch strings.ToLower(b.Session){
	case "intraday":
	case "pre","post","overnight":if !eth{return "SESSION_FILTER"}
	default:return "UNKNOWN_SESSION"
	}
	if b.T>last.T{
		if b.T==last.T+period{return ""}
		return "UNALIGNED_BUCKET"
	}
	if !strings.EqualFold(b.Session,last.Session){return "SESSION_MISMATCH"}
	// Only a flat zero-volume seed is a possible carry-forward placeholder.
	// Keep non-flat vendor ranges protected even if volume happens to be zero.
	if vendorPlaceholderTrade(last,p,verifiedAt,period){return ""}
	if b.O!=last.O{
		// Different official/stream opening cuts cannot establish a new
		// authoritative open. A newer forming observation may still
		// contribute a display price; VendorVisualBars retains the base.
		// A volume-less conflicting frame cannot establish that a price
		// trade occurred; in particular it must not move a flat placeholder.
		if b.V>0&&verifiedAt>0&&p.At>verifiedAt&&ValidVendorClosed(last){return ""}
		return "OPEN_MISMATCH"
	}
	// Independently cut official and trade aggregates may have different
	// extrema. Only a strictly newer actual forming observation can
	// contribute its price without narrowing the official range.
	if b.H<last.H||b.L>last.L{
		if p.At>verifiedAt&&verifiedAt>0{return ""}
		return "RANGE_SHRINK"
	}
	// HTTP and aggregation volumes have no proven common trade cut.
	if p.At>verifiedAt||b.V>last.V{return ""}
	return "VENDOR_CUT"
}

func VendorFormingDisplayRejection(last Bar,p *VendorForming,closedThrough,verifiedAt,period,now int64,eth bool)string{
	if p==nil{return "NO_LIVE_CANDLE"}
	if p.Bar.T<=closedThrough{return "CLOSED_BUCKET"}
	return VendorFormingRejection(last,*p,verifiedAt,period,now,eth)
}

// Append only a contiguous prefix of actual observations after the canonical
// tail. An elapsed missing row can remain visible provisionally until the
// vendor catches up; an elapsed canonical row is never overwritten.
// reason describes the newest observation if it cannot be shown.
func VendorVisualBars(bars []Bar,p *VendorForming,closedThrough,verifiedAt,period,now int64,eth bool)([]Bar,bool,string){
	if len(bars)==0||p==nil{return bars,false,"NO_LIVE_CANDLE"}
	if period<=0{return bars,false,"INVALID_OHLCV"}
	base:=bars[len(bars)-1]
	out:=bars
	changed:=false
	reason:=""
	apply:=func(row VendorForming,newest bool){
		b:=row.Bar
		if b.T<base.T{if newest{reason="OLDER_BUCKET"};return}
		if !newest&&b.T==base.T{return}
		last:=out[len(out)-1]
		checkNow:=now
		if b.T>base.T&&now>=b.T+period&&now-b.T<MaxVendorVisualBuckets*period{
			// Validate the observation at the end of its own forming
			// bucket, not as a newly generated historical candle.
			checkNow=b.T+period-1
		}
		r:=VendorFormingDisplayRejection(last,&row,closedThrough,verifiedAt,period,checkNow,eth)
		if newest{reason=r}
		if r!=""{return}
		placeholder:=vendorPlaceholderTrade(last,row,verifiedAt,period)
		if b.T==last.T&&!placeholder&&(b.O!=last.O||b.H<last.H||b.L>last.L){
			// Projection only. A conflicting aggregate is not a replacement
			// OHLCV record. Keep the official open and volume, preserve both
			// observed price extrema, and use the newer displayed close.
			b.O=last.O
			b.H,b.L=max(b.H,last.H),min(b.L,last.L)
			b.V,b.Buy=last.V,last.Buy
		}
		if b==last{return}
		if !changed{out=slices.Clone(bars);changed=true}
		if b.T>last.T{out=append(out,b)}else{out[len(out)-1]=b}
	}
	for _,row:=range p.Previous{apply(row,false)}
	apply(*p,true)
	return out,changed,reason
}

