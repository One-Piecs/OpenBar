package market

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"
)

const(
	hubWatchBatchSize=50
	hubWatchSeedWait=20*time.Second
	hubWatchReferenceWorkers=4
	hubWatchReferenceLimit=1024
)

// The batch owns each symbol exactly once. Quotes from the same symbol
// serialize with reference enrichment and temporary fallback publication.
type hubWatchMember struct{
	id,hub string
	mu sync.Mutex
	quote hubWatchQuoteState
	active,seen bool
	revision uint64
	lastRecovered bool
	endpoint LongbridgeEndpoint
	stopMissing context.CancelFunc
}

func(m *hubWatchMember)begin(ep LongbridgeEndpoint){
	m.mu.Lock()
	defer m.mu.Unlock()
	m.quote.reset()
	m.endpoint=ep
	m.active,m.seen=true,false
	m.revision=0
	m.lastRecovered=false
	m.stopMissing=nil
}
func(m *hubWatchMember)end(){
	m.mu.Lock()
	defer m.mu.Unlock()
	m.active=false
	if m.stopMissing!=nil{m.stopMissing();m.stopMissing=nil}
}
func(m *hubWatchMember)consume(ctx context.Context,v hubWatchQuoteFrame,pool *hubWatchReferencePool,fn func(Ticker)){
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.active||ctx.Err()!=nil||!pool.h.endpointCurrent(m.endpoint){return}
	q,ok:=m.quote.accept(m.id,v.Type,v.Data,func(day string)float64{return pool.lookup(m,day)})
	if !ok{return}
	m.seen=true
	m.revision++
	m.lastRecovered=false
	if m.stopMissing!=nil{m.stopMissing();m.stopMissing=nil}
	fn(q)
}
func(m *hubWatchMember)referenceReady(ctx context.Context,ep LongbridgeEndpoint,day string,close float64,fn,recovered func(Ticker)){
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.active||!m.seen||ctx.Err()!=nil||hubEndpointScope(m.endpoint)!=hubEndpointScope(ep){return}
	if q,ok:=m.quote.enrich(day,close);ok{
		if m.lastRecovered{recovered(q)}else{fn(q)}
	}
}
func(m *hubWatchMember)fallback(ctx context.Context,h Longbridge,missing bool,fn func(Ticker)){
	feed := h.quoteFallback()
	if feed==nil{return}
	for ctx.Err()==nil{
		_ = feed.Watch(ctx,[]string{m.id},func(q Ticker){
			m.mu.Lock()
			defer m.mu.Unlock()
			if ctx.Err()!=nil||q.Symbol!=m.id{return}
			if missing&&(!m.active||m.seen){return}
			if !missing&&m.active{return}
			if MarketTraceEnabled(q.Symbol,""){
				TraceMarket(MarketTraceRecord{Kind:"watch_fallback",Symbol:q.Symbol,EventAt:q.ExchangeTime,Price:q.Last,Session:q.HubSession,Reason:"watch_batch_fallback"})
			}
			fn(q)
		})
		if !hubWatchPause(ctx,3*time.Second){return}
	}
}

type hubWatchReferenceJob struct{member *hubWatchMember;day string;ep LongbridgeEndpoint}
type hubWatchReferenceEntry struct{key hubReferenceKey;pending bool;retry time.Time}
type hubWatchReferencePool struct{
	ctx context.Context
	h Longbridge
	fn func(Ticker)
	recovered func(Ticker)
	recoverySlots chan struct{}
	recoveryInterval time.Duration
	mu sync.Mutex
	entries map[string]hubWatchReferenceEntry
	cache *hubReferenceCache
	jobs chan hubWatchReferenceJob
	workers sync.WaitGroup
}

func newHubWatchReferencePool(ctx context.Context,h Longbridge,fn func(Ticker))*hubWatchReferencePool{
	p:=&hubWatchReferencePool{ctx:ctx,h:h,fn:fn,recovered:fn,recoverySlots:make(chan struct{},3),recoveryInterval:30*time.Second,entries:make(map[string]hubWatchReferenceEntry),cache:h.referenceCache(),jobs:make(chan hubWatchReferenceJob,hubWatchReferenceLimit)}
	for range hubWatchReferenceWorkers{p.workers.Go(p.run)}
	return p
}

// Never do network I/O or wait for a worker in a WebSocket read callback.
// One outstanding job per symbol/day, shared across this Watch's groups
// and reconnects. New day invalidates the previous reference immediately.
func(p *hubWatchReferencePool)lookup(m *hubWatchMember,day string)float64{
	if day==""||p.ctx.Err()!=nil{return 0}
	p.mu.Lock()
	defer p.mu.Unlock()
	e,exists:=p.entries[m.id]
	if !exists&&len(p.entries)>=hubWatchReferenceLimit{return 0}
	key:=hubReferenceKeyAt(m.endpoint,m.id,day)
	if price:=p.cache.peek(key);price>0{return price}
	if e.key!=key{e=hubWatchReferenceEntry{key:key}}
	if e.pending||time.Now().Before(e.retry){return 0}
	e.pending=true
	select{
	case p.jobs<-hubWatchReferenceJob{m,day,m.endpoint}:
	default:e.pending=false;e.retry=time.Now().Add(2*time.Second)
	}
	p.entries[m.id]=e
	return 0
}
func(p *hubWatchReferencePool)run(){
	for{
		select{
		case <-p.ctx.Done():return
		case job:=<-p.jobs:
			if p.ctx.Err()!=nil{return}
			ctx,cancel:=context.WithTimeout(p.ctx,8*time.Second)
			price:=p.h.referenceAt(ctx,p.cache,job.ep,job.member.id,job.day,false)
			cancel()
			p.mu.Lock()
			e:=p.entries[job.member.id]
			valid:=e.key==hubReferenceKeyAt(job.ep,job.member.id,job.day)
			if valid{
				e.pending=false
				if price<=0{e.retry=time.Now().Add(time.Minute)}
				p.entries[job.member.id]=e
			}
			p.mu.Unlock()
			if valid&&price>0&&p.h.endpointCurrent(job.ep){job.member.referenceReady(p.ctx,job.ep,job.day,price,p.fn,p.recovered)}
		}
	}
}

func hubWatchPause(ctx context.Context,d time.Duration)bool{
	timer:=time.NewTimer(d)
	defer timer.Stop()
	select{case <-ctx.Done():return false;case <-timer.C:return true}
}

// Watch multiplexes up to 50 symbols per normal socket. Unsupported
// symbols and rejected batches have isolated workers and never cancel peers.
func(h Longbridge)Watch(ctx context.Context,symbols []string,fn func(Ticker))error{
	return h.WatchWithRecovery(ctx,symbols,fn,fn)
}

// WatchWithRecovery keeps historical snapshot repairs distinct from live
// events. The normal Feed.Watch contract still receives both.
func(h Longbridge)WatchWithRecovery(ctx context.Context,symbols []string,fn,recovered func(Ticker))error{
	if len(symbols)==0{return nil}
	if recovered==nil{recovered=fn}
	ctx,cancel:=context.WithCancel(ctx)
	defer cancel()
	pool:=newHubWatchReferencePool(ctx,h,fn)
	pool.recovered=recovered
	var workers sync.WaitGroup
	var supported []*hubWatchMember
	seen:=make(map[string]bool,len(symbols))
	for _,id:=range symbols{
		if seen[id]{continue}
		seen[id]=true
		hs,ok:=hubSymbol(id)
		m:=&hubWatchMember{id:id,hub:hs}
		if !ok{
			workers.Go(func(){m.fallback(ctx,h,false,fn)})
			continue
		}
		supported=append(supported,m)
	}
	for group:=range slices.Chunk(supported,hubWatchBatchSize){
		workers.Go(func(){h.watchBatch(ctx,group,pool,fn,hubWatchSeedWait)})
	}
	<-ctx.Done()
	workers.Wait()
	pool.workers.Wait()
	return ctx.Err()
}

// Only a symbol-specific rejection is bisected immediately. A capacity
// rejection first uses the normal cooldown; a rate limit never fans out
// into many additional subscription attempts.
func hubWatchSplit(err error)(split,cooldown bool){
	var e hubStreamError
	if !errors.As(err,&e){return false,false}
	switch e.code{
	case "INVALID_SYMBOL","QUOTE_PERMISSION_DENIED":return true,false
	case "SUBSCRIPTION_LIMIT_REACHED","TOO_MANY_SYMBOLS":return true,true
	}
	return false,false
}
func(h Longbridge)watchBatch(ctx context.Context,members []*hubWatchMember,pool *hubWatchReferencePool,fn func(Ticker),seedWait time.Duration){
	if len(members)==0{return}
	bySymbol:=make(map[string][]*hubWatchMember,len(members))
	var names []string
	for _,m:=range members{
		if len(bySymbol[m.hub])==0{names=append(names,m.hub)}
		bySymbol[m.hub]=append(bySymbol[m.hub],m)
	}
	request:=map[string]any{"action":"subscribe","symbols":names,"channels":[]string{"quote"}}
	var lastFastRetry time.Time
	for ctx.Err()==nil{
		session,cancel:=context.WithCancel(ctx)
		ep,resolveErr:=h.resolveEndpoint(session)
		for _,m:=range members{m.begin(ep)}
		var missing sync.WaitGroup
		if resolveErr==nil{
			missing.Go(func(){pool.reconcileLoop(session,ep,members,names)})
		}
		if resolveErr==nil&&h.Resolver!=nil{
			missing.Go(func(){
				t:=time.NewTicker(5*time.Second)
				defer t.Stop()
				for{
					select{case <-session.Done():return;case <-t.C:}
					if !h.endpointCurrent(ep){cancel();return}
				}
			})
		}
		missing.Go(func(){
			if !hubWatchPause(session,seedWait){return}
			var workers sync.WaitGroup
			for _,m:=range members{
				m.mu.Lock()
				if m.active&&!m.seen&&session.Err()==nil{
					fallback,stop:=context.WithCancel(session)
					m.stopMissing=stop
					workers.Go(func(){defer stop();m.fallback(fallback,h,true,fn)})
				}
				m.mu.Unlock()
			}
			workers.Wait()
		})
		err:=resolveErr
		ready:=false
		if err==nil{err=h.streamAt(session,ep,request,func(msg []byte)error{
			if !h.endpointCurrent(ep){return errHubResync}
			v,err:=decodeHubWatchQuote(msg)
			if err!=nil{return err}
			if v.Type!="quote"&&v.Type!="quote_snapshot"{return nil}
			hs:=v.Symbol
			if hs==""{hs=v.Data.Symbol}
			if v.Symbol!=""&&v.Data.Symbol!=""&&v.Symbol!=v.Data.Symbol{return nil}
			if hs==""&&len(names)==1{hs=names[0]} // legacy single-symbol endpoints
			for _,m:=range bySymbol[hs]{m.consume(session,v,pool,fn)}
			return nil
		},func(){ready=true})}
		if resolveErr==nil&&h.Resolver!=nil&&!h.endpointCurrent(ep)&&session.Err()!=nil&&ctx.Err()==nil{err=errHubResync}
		cancel()
		for _,m:=range members{m.end()}
		missing.Wait()
		if ctx.Err()!=nil{return}
		if errors.Is(err,errHubResync){
			if !hubWatchPause(ctx,time.Second){return}
			continue
		}
		split,cooldown:=hubWatchSplit(err)
		if split&&!cooldown&&len(members)>1{
			h.splitWatchBatch(ctx,members,pool,fn,seedWait)
			return
		}
		// A formerly ready socket may break while the same Hub continues
		// serving history/candles. Give that batch one early retry per
		// 30s; application rejections and repeated failures keep the
		// existing fallback/capacity cooldown. Never retire peer groups.
		var serverErr hubStreamError
		now:=time.Now()
		if ready&&err!=nil&&resolveErr==nil&&h.endpointCurrent(ep)&&
			!errors.As(err,&serverErr)&&(lastFastRetry.IsZero()||now.Sub(lastFastRetry)>=30*time.Second){
			lastFastRetry=now
			if !hubWatchPause(ctx,time.Second){return}
			continue
		}
		// Only this failed group falls back. Each worker remains independent.
		fallback,stop:=context.WithTimeout(ctx,30*time.Second)
		var workers sync.WaitGroup
		if h.Fallback!=nil{
			for _,m:=range members{workers.Go(func(){m.fallback(fallback,h,false,fn)})}
		}
		// Respect the retry interval even when a fallback returns immediately
		// or is unavailable. This also bounds a capacity-error split.
		<-fallback.Done()
		stop()
		workers.Wait()
		if ctx.Err()!=nil{return}
		if split&&len(members)>1{
			h.splitWatchBatch(ctx,members,pool,fn,seedWait)
			return
		}
		if !hubWatchPause(ctx,time.Second){return}
	}
}
func(h Longbridge)splitWatchBatch(ctx context.Context,members []*hubWatchMember,pool *hubWatchReferencePool,fn func(Ticker),seedWait time.Duration){
	var children sync.WaitGroup
	mid:=len(members)/2
	children.Go(func(){h.watchBatch(ctx,members[:mid],pool,fn,seedWait)})
	children.Go(func(){h.watchBatch(ctx,members[mid:],pool,fn,seedWait)})
	children.Wait()
}
