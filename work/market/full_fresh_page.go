package market

import (
	"context"
	"slices"
)

// Optional request-local observation; never alters provider selection or paging.
// An unattested or composite result cannot be used to acknowledge a resume.
type FullFreshPageWitness struct{ rows []Bar }
type fullFreshPageKey struct{}

func ObserveFullFreshPage(ctx context.Context)(context.Context,*FullFreshPageWitness){
	w:=&FullFreshPageWitness{}
	return context.WithValue(ctx,fullFreshPageKey{},w),w
}
func recordFullFreshPage(ctx context.Context,rows []Bar){
	if w,ok:=ctx.Value(fullFreshPageKey{}).(*FullFreshPageWitness);ok{
		w.rows=slices.Clone(rows)
	}
}
func(w *FullFreshPageWitness)Matches(rows []Bar)bool{
	return w!=nil&&len(rows)==1000&&len(w.rows)==1000&&slices.Equal(w.rows,rows)
}
