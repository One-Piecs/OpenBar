package market

import (
	"context"
	"fmt"
	"slices"
)

const recoveryMaxPages = 5

// FreshKlinesTo retrieves a bounded chain of overlapping vendor pages back
// to an exact local anchor. It never falls back to another provider or
// reports a non-overlapping history cursor as a successful repair.
func (h Longbridge) FreshKlinesTo(ctx context.Context,symbol,interval string,anchor int64)([]Bar,error){
	if !slices.Contains(hubPeriods,interval) {
		return nil,fmt.Errorf("longbridge hub: anchored recovery requires a native interval")
	}
	return coverRecoveryAnchor(withHistoryEndpoint(ctx),anchor,recoveryMaxPages,func(c context.Context,end int64)([]Bar,error){
		if end==0 {return h.FreshKlines(c,symbol,interval,1000)}
		// History is a direct vendor request. The vendor cursor contract may
		// be undeclared: require the returned page to contain the boundary.
		return h.hubKlines(c,symbol,interval,end,1000)
	})
}

func coverRecoveryAnchor(ctx context.Context,anchor int64,maxPages int,fetch func(context.Context,int64)([]Bar,error))([]Bar,error){
	if anchor<=0 || maxPages<=0 {return nil,fmt.Errorf("invalid recovery anchor")}
	var rows []Bar
	var end int64
	for i:=0;i<maxPages;i++ {
		if err:=ctx.Err();err!=nil{return nil,err}
		page,err:=fetch(ctx,end)
		if err!=nil{return nil,err}
		if len(page)==0{return nil,fmt.Errorf("empty recovery page")}
		for j,b:=range page {
			if b.T<=0 || (j>0 && b.T<=page[j-1].T) {
				return nil,fmt.Errorf("non-monotonic recovery page")
			}
		}
		if end!=0 {
			if len(page)<2 || page[len(page)-1].T!=end {
				return nil,fmt.Errorf("unverified history cursor: no overlapping boundary at %d",end)
			}
			// Retain the newer response for the duplicate boundary.
			rows=append(slices.Clone(page[:len(page)-1]),rows...)
		} else {
			rows=slices.Clone(page)
		}
		if rows[0].T<=anchor {
			if _,ok:=slices.BinarySearchFunc(rows,anchor,func(b Bar,t int64)int{
				if b.T<t{return -1};if b.T>t{return 1};return 0
			});!ok {return nil,fmt.Errorf("recovery page does not contain local anchor %d",anchor)}
			return rows,nil
		}
		end=rows[0].T
	}
	return nil,fmt.Errorf("recovery anchor outside bounded history window")
}
