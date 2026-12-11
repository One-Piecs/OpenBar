package market

import (
	"context"
	"sync"
	"time"
)

// Endpoint credentials are used only as private in-memory identity, never
// logged, persisted or sent outside the existing authenticated request.
type hubEndpointIdentity struct {
	source LongbridgeSource
	base,token string
	member int64
	hasMember bool
	generation uint64
}
func hubEndpointScope(ep LongbridgeEndpoint)hubEndpointIdentity{
	s:=hubEndpointIdentity{source:ep.Source,base:ep.Base,token:ep.Token,generation:ep.generation}
	if ep.Meta.MemberID!=nil{s.member=*ep.Meta.MemberID;s.hasMember=true}
	return s
}
func sameHubEndpointIdentity(a,b LongbridgeEndpoint)bool{
	x,y:=hubEndpointScope(a),hubEndpointScope(b)
	x.generation,y.generation=0,0
	return x==y
}
func(h Longbridge)resolveEndpoint(ctx context.Context)(LongbridgeEndpoint,error){
	if h.Resolver!=nil{return h.Resolver.Resolve(ctx)}
	return LongbridgeEndpoint{Base:h.Base,Token:h.Token},nil
}
func(h Longbridge)endpointCurrent(ep LongbridgeEndpoint)bool{
	if h.Resolver==nil{return true}
	r:=h.Resolver
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.active!=nil&&hubEndpointScope(*r.active)==hubEndpointScope(ep)
}
type hubReferenceKey struct{
	scope hubEndpointIdentity
	id,day string
}
func hubReferenceKeyAt(ep LongbridgeEndpoint,id,day string)hubReferenceKey{
	return hubReferenceKey{scope:hubEndpointScope(ep),id:id,day:day}
}
type hubReferenceValue struct{
	done chan struct{}
	close float64
	expires time.Time
}
type hubReferenceCache struct{
	mu sync.Mutex
	rows map[hubReferenceKey]*hubReferenceValue
	slots chan struct{}
}
const hubReferenceCacheLimit=1024

func(h Longbridge)referenceCache()*hubReferenceCache{
	if h.Resolver!=nil{return &h.Resolver.references}
	return &hubReferenceCache{}
}
func(c *hubReferenceCache)peek(key hubReferenceKey)float64{
	c.mu.Lock();defer c.mu.Unlock()
	if v:=c.rows[key];v!=nil&&v.done==nil&&time.Now().Before(v.expires){return v.close}
	return 0
}

// Synchronous quote lookups and Watch workers share one bounded cache,
// one in-flight query per exact key, and four network slots per resolver.
// Fresh recovery uses peek only, never waits for reference history.
func(c *hubReferenceCache)load(ctx context.Context,key hubReferenceKey,fetch func(context.Context)(float64,bool))float64{
	if key.day==""||ctx.Err()!=nil{return 0}
	c.mu.Lock()
	now:=time.Now()
	if v:=c.rows[key];v!=nil{
		if v.done!=nil{
			done:=v.done
			c.mu.Unlock()
			select{case <-ctx.Done():return 0;case <-done:return c.peek(key)}
		}
		if now.Before(v.expires){value:=v.close;c.mu.Unlock();return value}
		delete(c.rows,key)
	}
	if c.rows==nil{c.rows=make(map[hubReferenceKey]*hubReferenceValue);c.slots=make(chan struct{},hubWatchReferenceWorkers)}
	if len(c.rows)>=hubReferenceCacheLimit{
		var oldest hubReferenceKey
		var expires time.Time
		for k,v:=range c.rows{
			if v.done==nil&&(expires.IsZero()||v.expires.Before(expires)){oldest,expires=k,v.expires}
		}
		if expires.IsZero(){c.mu.Unlock();return 0}
		delete(c.rows,oldest)
	}
	v:=&hubReferenceValue{done:make(chan struct{})}
	c.rows[key]=v
	slots:=c.slots
	c.mu.Unlock()
	var closePrice float64
	select{
	case slots<-struct{}{}:
		if ctx.Err()==nil{if value,ok:=fetch(ctx);ok&&value>0{closePrice=value}}
		<-slots
	case <-ctx.Done():
	}
	c.mu.Lock()
	v.close=closePrice
	v.expires=time.Now().Add(time.Minute)
	if closePrice>0{v.expires=time.Now().Add(6*time.Hour)}
	if ctx.Err()!=nil&&closePrice==0{delete(c.rows,key)}
	close(v.done)
	v.done=nil
	c.mu.Unlock()
	return closePrice
}

func(h Longbridge)referenceAt(ctx context.Context,c *hubReferenceCache,ep LongbridgeEndpoint,id,day string,onlyCached bool)float64{
	if !h.endpointCurrent(ep){return 0}
	key:=hubReferenceKeyAt(ep,id,day)
	if onlyCached{return c.peek(key)}
	price:=c.load(ctx,key,func(ctx context.Context)(float64,bool){
		// The REST history must come from the exact endpoint that
		// produced the quote. Never let this lookup fail over.
		pinned:=h
		pinned.Resolver=nil
		pinned.Base,pinned.Token=ep.Base,ep.Token
		return pinned.usPreviousClose(ctx,id,day)
	})
	if !h.endpointCurrent(ep){return 0}
	return price
}
