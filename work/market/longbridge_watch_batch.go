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
	stopMissing context.CancelFunc
}

func(m *hubWatchMember)begin(){
	m.mu.Lock()
	defer m.mu.Unlock()
	m.quote.reset()
	m.active,m.seen=true,false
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
	if !m.active||ctx.Err()!=nil{return}
	q,ok:=m.quote.accept(m.id,v.Type,v.Data,func(day string)float64{return pool.lookup(m,day)})
	if !ok{return}
	m.seen=true
	if m.stopMissing!=nil{m.stopMissing();m.stopMissing=nil}
	fn(q)
}
func(m *hubWatchMember)referenceReady(ctx context.Context,day string,close float64,fn func(Ticker)){
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.active||!m.seen||ctx.Err()!=nil{return}
	if q,ok:=m.quote.enrich(day,close);ok{fn(q)}
}
func(m *hubWatchMember)fallback(ctx context.Context,h Longbridge,missing bool,fn func(Ticker)){
	if h.Fallback==nil{return}
	for ctx.Err()==nil{
		_ = h.Fallback.Watch(ctx,[]string{m.id},func(q Ticker){
			m.mu.Lock()
			defer m.mu.Unlock()
			if ctx.Err()!=nil||q.Symbol!=m.id{return}
			if missing&&(!m.active||m.seen){return}
			if !missing&&m.active{return}
			fn(q)
		})
		if !hubWatchPause(ctx,3*time.Second){return}
	}
}

type hubWatchReferenceJob struct{member *hubWatchMember;day string}
type hubWatchReferenceEntry struct{day string;close float64;pending bool;retry time.Time}
type hubWatchReferencePool struct{
	ctx context.Context
	h Longbridge
	fn func(Ticker)
	mu sync.Mutex
	entries map[string]hubWatchReferenceEntry
	jobs chan hubWatchReferenceJob
	workers sync.WaitGroup
}

func newHubWatchReferencePool(ctx context.Context,h Longbridge,fn func(Ticker))*hubWatchReferencePool{
	p:=&hubWatchReferencePool{ctx:ctx,h:h,fn:fn,entries:make(map[string]hubWatchReferenceEntry),jobs:make(chan hubWatchReferenceJob,hubWatchReferenceLimit)}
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
	if e.day!=day{e=hubWatchReferenceEntry{day:day}}
	if e.close>0||e.pending||time.Now().Before(e.retry){return e.close}
	e.pending=true
	select{
	case p.jobs<-hubWatchReferenceJob{m,day}:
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
			close,ok:=p.h.usPreviousClose(ctx,job.member.id,job.day)
			cancel()
			p.mu.Lock()
			e:=p.entries[job.member.id]
			valid:=e.day==job.day
			if valid{
				e.pending=false
				if ok{e.close=close}else{e.retry=time.Now().Add(time.Minute)}
				p.entries[job.member.id]=e
			}
			p.mu.Unlock()
			if valid&&ok{job.member.referenceReady(p.ctx,job.day,close,p.fn)}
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
	if len(symbols)==0{return nil}
	ctx,cancel:=context.WithCancel(ctx)
	defer cancel()
	pool:=newHubWatchReferencePool(ctx,h,fn)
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
	for ctx.Err()==nil{
		for _,m:=range members{m.begin()}
		session,cancel:=context.WithCancel(ctx)
		var missing sync.WaitGroup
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
		err:=h.stream(session,request,func(msg []byte)error{
			v,err:=decodeHubWatchQuote(msg)
			if err!=nil{return err}
			if v.Type!="quote"&&v.Type!="quote_snapshot"{return nil}
			hs:=v.Symbol
			if hs==""{hs=v.Data.Symbol}
			if v.Symbol!=""&&v.Data.Symbol!=""&&v.Symbol!=v.Data.Symbol{return nil}
			if hs==""&&len(names)==1{hs=names[0]} // legacy single-symbol endpoints
			for _,m:=range bySymbol[hs]{m.consume(session,v,pool,fn)}
			return nil
		})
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
