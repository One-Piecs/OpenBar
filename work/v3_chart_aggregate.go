package main

import (
	"errors"
	"math"

	"candle/market"
)

// Only whole, minute-aligned buckets of the regular-session source
// are supported. US and HK local offsets are whole hours, so these
// divisors of an hour share the existing wall-clock alignment.
func v3ChartMinutes(iv string) int {
	switch iv {
	case "1m": return 1
	case "2m": return 2
	case "3m": return 3
	case "5m": return 5
	case "10m": return 10
	case "15m": return 15
	case "30m": return 30
	case "1h": return 60
	default: return 0
	}
}

// No synthetic minutes, partial buckets or inferred close boundaries.
// Even a complete observed bucket has unknown provider finality. The
// result does not assert that missing buckets imply a closed market.
func aggregateV3ChartBars(bars []market.Bar, ends []int64, iv string, asOf int64) ([]market.Bar,error) {
	n:=v3ChartMinutes(iv)
	if n==0||len(bars)!=len(ends){return nil,errors.New("invalid V3 aggregation input")}
	if n==1{return bars,nil}
	size:=int64(n)*60_000
	out:=make([]market.Bar,0,len(bars)/n)
	for i:=0;i<len(bars);{
		start:=bars[i].T/size*size
		j:=i+1
		for j<len(bars)&&bars[j].T/size*size==start{j++}
		if j-i==n&&bars[i].T==start&&start+size<=asOf {
			b:=bars[i]
			valid:=true
			for k:=i;k<j;k++{
				x:=bars[k]
				if x.T!=start+int64(k-i)*60_000||ends[k]!=x.T+60_000{
					valid=false
					break
				}
				if k==i{continue}
				if x.V<0||b.V>9007199254740991-x.V||math.IsNaN(x.V){
					return nil,errors.New("V3 aggregated volume exceeds exact float range")
				}
				b.H=max(b.H,x.H)
				b.L=min(b.L,x.L)
				b.C=x.C
				b.V+=x.V
			}
			if valid{b.Finality=market.FinalityUnknown;out=append(out,b)}
		}
		i=j
	}
	return out,nil
}
