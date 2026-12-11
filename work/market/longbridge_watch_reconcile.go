package market

import (
	"context"
	"math"
	"net/url"
	"strings"
	"time"
)

// Both focus recovery and periodic Watch reconciliation require explicit
// proof that the Hub queried upstream instead of its cache/stream.
type hubQuoteSnapshotResponse struct {
	Quotes []hubQuote `json:"quotes"`
	CacheHits *int `json:"cacheHitCount"`
	StreamHits *int `json:"streamHitCount"`
	Fresh bool `json:"fresh"`
}

func(r hubQuoteSnapshotResponse)verifiedFresh()bool{
	return r.Fresh&&r.CacheHits!=nil&&r.StreamHits!=nil&&*r.CacheHits==0&&*r.StreamHits==0
}

// One periodic loop per existing socket, with at most three REST requests
// in flight per Watch. The session owns cancellation; a failed audit is
// not a failed WebSocket and never invalidates the endpoint.
func(p *hubWatchReferencePool)reconcileLoop(ctx context.Context,ep LongbridgeEndpoint,members []*hubWatchMember,names []string){
	ticker:=time.NewTicker(p.recoveryInterval)
	defer ticker.Stop()
	for{
		select{case <-ctx.Done():return;case <-ticker.C:}
		p.reconcileQuotes(ctx,ep,members,names)
		// Do not replay elapsed ticks after a slow request or machine sleep.
		ticker.Reset(p.recoveryInterval)
	}
}

func(p *hubWatchReferencePool)reconcileQuotes(ctx context.Context,ep LongbridgeEndpoint,members []*hubWatchMember,names []string){
	select{case <-ctx.Done():return;case p.recoverySlots<-struct{}{}:}
	defer func(){<-p.recoverySlots}()
	if ctx.Err()!=nil||!p.h.endpointCurrent(ep){return}
	cuts:=make(map[*hubWatchMember]uint64,len(members))
	bySymbol:=make(map[string][]*hubWatchMember,len(names))
	for _,m:=range members{
		m.mu.Lock()
		if m.active&&hubEndpointScope(m.endpoint)==hubEndpointScope(ep){
			cuts[m]=m.revision
			bySymbol[m.hub]=append(bySymbol[m.hub],m)
		}
		m.mu.Unlock()
	}
	if len(cuts)==0{return}
	query,cancel:=context.WithTimeout(ctx,8*time.Second)
	defer cancel()
	var r hubQuoteSnapshotResponse
	params:=url.Values{"symbols":{strings.Join(names,",")},"fresh":{"1"},"priority":{"low"}}
	if err:=p.h.getOnce(query,ep.Base,ep.Token,"/v1/quote",params,&r);err!=nil||query.Err()!=nil||!r.verifiedFresh()||!p.h.endpointCurrent(ep){return}
	for _,row:=range r.Quotes{
		for _,m:=range bySymbol[row.Symbol]{
			m.reconcile(ctx,ep,cuts[m],row,p)
		}
		// Ignore duplicate rows and unsolicited symbols.
		delete(bySymbol,row.Symbol)
	}
}

func(m *hubWatchMember)reconcile(ctx context.Context,ep LongbridgeEndpoint,cut uint64,row hubQuote,p *hubWatchReferencePool){
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.active||ctx.Err()!=nil||hubEndpointScope(m.endpoint)!=hubEndpointScope(ep)||!p.h.endpointCurrent(ep){return}
	latest,_:=row.latest()
	if latest.Last==nil||*latest.Last<=0||math.IsNaN(*latest.Last)||math.IsInf(*latest.Last,0)||latest.Time<=0||latest.Time<m.quote.lastAt{return}
	// An equal-second REST response cannot overrule a push accepted while
	// the request was outstanding. A strictly newer observation can.
	if m.revision!=cut&&latest.Time<=m.quote.lastAt{return}
	before:=m.quote.last
	q,ok:=m.quote.accept(m.id,"quote_snapshot",row,func(day string)float64{return p.lookup(m,day)})
	if !ok{return}
	m.seen=true
	if m.stopMissing!=nil{m.stopMissing();m.stopMissing=nil}
	if sameWatchTicker(before,q){return}
	m.revision++
	m.lastRecovered=true
	p.recovered(q)
}

func sameWatchTicker(a,b Ticker)bool{
	if (a.Ext==nil)!=(b.Ext==nil){return false}
	if a.Ext!=nil&&*a.Ext!=*b.Ext{return false}
	a.Ext,b.Ext=nil,nil
	return a==b
}
