package main

import (
	"sort"

	"candle/market"
)

func marketVendorRecentlyActive(at,now int64)bool{
	return at>0&&now>=at&&now-at<=120_000
}

func marketVendorContinuous(last,requested int64)bool{
	return last>0&&requested>=last&&requested-last<=30_000
}

// A short, continuous poll may update the forming tail or append exactly
// one adjacent bucket. Never classify a historical correction or a
// multi-bucket catch-up as a live signal.
func marketVendorLiveTail(before,rows []market.Bar,last,requested,period int64)bool{
	if len(before)==0||len(rows)==0||period<=0||!marketVendorContinuous(last,requested){return false}
	prev:=before[len(before)-1]
	tail:=rows[len(rows)-1]
	if tail.T<prev.T||tail.T>prev.T+period||requested<tail.T||requested-tail.T>=period+15_000{return false}
	for _,b:=range rows{
		if b.T>=prev.T{continue}
		i:=sort.Search(len(before),func(i int)bool{return before[i].T>=b.T})
		if i==len(before)||before[i]!=b{return false}
	}
	return marketRecoveryChanges(before,rows)
}

// A recent close must be present in the current verified response, not
// inferred from the quote or from an older local aggregate.
func marketVendorRecentClose(rows []market.Bar,requested,period,through int64)int64{
	if period<=0{return 0}
	for i:=len(rows)-1;i>=0;i--{
		b:=rows[i]
		if b.T<=through||b.T>requested-period-15_000||b.T<requested-period-45_000||!validVendorClosed(b){continue}
		return b.T
	}
	return 0
}

// Recovery and initialization advance the alert boundary without evaluating
// past closes; the close watermark is not a data-completeness assertion.
func marketVendorElapsedThrough(rows []market.Bar,now,period int64)int64{
	if period<=0{return 0}
	for i:=len(rows)-1;i>=0;i--{if rows[i].T<=now-period{return rows[i].T}}
	return 0
}
