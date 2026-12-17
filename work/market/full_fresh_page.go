package market

import (
	"context"
	"slices"
)

// Optional request-local observation; never alters provider selection or paging.
// An unattested or composite result cannot be used to acknowledge a resume.
type FullFreshPageWitness struct{
	rows []Bar
	symbol,interval string
	limit int
}
type fullFreshPageKey struct{}

func ObserveFullFreshPage(ctx context.Context)(context.Context,*FullFreshPageWitness){
	w:=&FullFreshPageWitness{}
	return context.WithValue(ctx,fullFreshPageKey{},w),w
}
func beginFullFreshPage(ctx context.Context,symbol,interval string,limit int){
	if w,ok:=ctx.Value(fullFreshPageKey{}).(*FullFreshPageWitness);ok{
		w.rows=nil
		w.symbol,w.interval,w.limit=symbol,interval,limit
	}
}
func recordFullFreshPage(ctx context.Context,symbol,interval string,rows []Bar){
	if w,ok:=ctx.Value(fullFreshPageKey{}).(*FullFreshPageWitness);ok&&w.limit==1000&&w.symbol==symbol&&w.interval==interval{
		w.rows=slices.Clone(rows)
	}
}
func(w *FullFreshPageWitness)Matches(rows []Bar)bool{
	return w!=nil&&len(rows)==1000&&len(w.rows)==1000&&slices.Equal(w.rows,rows)
}
