package market

import (
	"context"
	"errors"
	"fmt"
	"net/url"
)

// Opt-in recovery only for Wave's pinned daily dataset. The budget belongs
// to one logical request, including all of its recursive history pages.
// Existing primary-chart, quote and Chan request policies are unchanged.
type historyPageRecoveryKey struct{}
type historyPageRecovery struct{ remaining int }

func WithHistoryPageRecovery(ctx context.Context) context.Context {
	return context.WithValue(ctx, historyPageRecoveryKey{}, &historyPageRecovery{remaining:1})
}

type historyPageError struct {
	err error
	stage string
	count int
	cursor int64
	retries int
}
func (e *historyPageError) Error() string { return e.err.Error() }
func (e *historyPageError) Unwrap() error { return e.err }

func transientHistoryGateway(err error) bool {
	var status hubStatusError
	if !errors.As(err,&status) || status.upstreamCode!=0 {return false}
	if status.status!=502 && status.status!=503 && status.status!=504 {return false}
	switch status.code {
	case "", "UPSTREAM_EMPTY_RESPONSE", "UPSTREAM_UNAVAILABLE", "UPSTREAM_ERROR":
		return true
	}
	return false
}

func(h Longbridge)getHistoryPage(ctx context.Context,path string,q url.Values,out any,end int64,count int)error{
	recovery,_:=ctx.Value(historyPageRecoveryKey{}).(*historyPageRecovery)
	if recovery==nil{return h.get(ctx,path,q,out)}
	ep,err:=h.getWithEndpoint(ctx,path,q,out)
	if err==nil{return nil}
	retries:=0
	// Never resolve a different endpoint for the retry. Scope retirement,
	// caller cancellation, vendor codes and validation failures fail closed.
	if recovery.remaining>0 && ctx.Err()==nil && transientHistoryGateway(err) && ep.Base!="" && h.endpointCurrent(ep) {
		scope,_:=ctx.Value(historyEndpointKey{}).(*ChartEndpointScope)
		if scope.Current()&&h.verifyHistoryEndpoint(ctx,ep)==nil{
			recovery.remaining--
			retries=1
			err=h.getOnce(ctx,ep.Base,ep.Token,path,q,out)
			if err==nil{err=h.verifyHistoryEndpoint(ctx,ep)}
			if err==nil{return nil}
		}
	}
	stage:="seed"
	if end>0{stage="history"}
	return &historyPageError{err:err,stage:stage,count:count,cursor:end,retries:retries}
}

func historyPageDiagnostic(err error) string {
	var page *historyPageError
	if !errors.As(err,&page){return ""}
	return fmt.Sprintf(" | %s count=%d cursor=%d retry=%d",page.stage,page.count,page.cursor,page.retries)
}
