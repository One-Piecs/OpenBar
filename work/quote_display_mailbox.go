package main

import (
	"context"
	"sync"
	"time"
)

// quoteDisplayMailbox retains one latest immutable display value and permits
// at most one queued UI delivery. It never blocks a network callback on UI
// processing. The UI callback reads the latest value, not a captured stale
// snapshot. Source-specific accumulation still observes every sample.
type quoteDisplayMailbox[T any] struct {
	mu sync.Mutex
	latest T
	dirty,pending,closed bool
	post func(func())
	apply func(T)
}

func(m *quoteDisplayMailbox[T]) offer(v T){
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed{return}
	m.latest=v
	m.dirty=true
}
func(m *quoteDisplayMailbox[T]) flush(){
	m.mu.Lock()
	if !m.dirty||m.pending{m.mu.Unlock();return}
	m.pending=true
	m.mu.Unlock()
	m.post(func(){
		m.mu.Lock()
		v:=m.latest
		m.dirty=false
		m.pending=false
		m.mu.Unlock()
		m.apply(v)
	})
}
func(m *quoteDisplayMailbox[T]) close(){
	m.mu.Lock()
	var zero T
	m.latest=zero
	m.closed=true
	m.dirty=true
	m.mu.Unlock()
	m.flush()
}

// Run one sampler per subscription epoch. Independent ticker delivers the
// trailing sample even if no next event arrives; stop and join the ticker
// before publishing the terminal zero. watch must obey ctx (both adapters
// already have bounded read lifetimes). No provider calls or retry policy
// are added by this helper.
func runQuoteDisplaySampler[T any](ctx context.Context,interval time.Duration,post func(func()),apply func(T),watch func(func(T))error)error{
	m:=quoteDisplayMailbox[T]{post:post,apply:apply}
	done,joined:=make(chan struct{}),make(chan struct{})
	go func(){
		defer close(joined)
		t:=time.NewTicker(interval)
		defer t.Stop()
		for{
			select{
			case <-ctx.Done():return
			case <-done:return
			case <-t.C:m.flush()
			}
		}
	}()
	defer func(){close(done);<-joined;m.close()}()
	return watch(m.offer)
}
