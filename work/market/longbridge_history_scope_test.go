package market

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestMarketHistoryEndpointScopeRejectsMixedPages(t *testing.T) {
	h := Longbridge{}
	ctx := withHistoryEndpoint(context.Background())
	a := LongbridgeEndpoint{Base: "http://local", generation: 1}
	if err := h.verifyHistoryEndpoint(ctx, a); err != nil {
		t.Fatal(err)
	}
	child, cancel := context.WithCancel(ctx)
	defer cancel()
	if err := h.verifyHistoryEndpoint(withHistoryEndpoint(child), a); err != nil {
		t.Fatal("same endpoint rejected", err)
	}
	for _, b := range []LongbridgeEndpoint{
		{Base: a.Base, generation: 2},
		{Base: "http://remote", generation: 1},
	} {
		if err := h.verifyHistoryEndpoint(ctx, b); !errors.Is(err, errHubResync) {
			t.Fatal("mixed endpoint accepted")
		}
		if err := h.verifyHistoryEndpoint(withHistoryEndpoint(context.Background()), b); err != nil {
			t.Fatal("new independent request cannot use new endpoint")
		}
	}
}

func TestMarketHistoryEndpointScopeRejectsRetiredResponse(t *testing.T) {
	old := LongbridgeEndpoint{Base: "http://local", generation: 1}
	next := LongbridgeEndpoint{Base: "http://local", generation: 2}
	r := &LongbridgeResolver{active: &next}
	h := Longbridge{Resolver: r}
	if err := h.verifyHistoryEndpoint(withHistoryEndpoint(context.Background()), old); !errors.Is(err, errHubResync) {
		t.Fatal("retired endpoint response accepted")
	}
	if err := h.verifyHistoryEndpoint(withHistoryEndpoint(context.Background()), next); err != nil {
		t.Fatal(err)
	}
}

func TestMarketChartScopeCurrentAndPeerIdentity(t *testing.T) {
	old := LongbridgeEndpoint{Base: "http://local", generation: 1}
	r := &LongbridgeResolver{active: &old}
	h := Longbridge{Resolver:r}
	a, b := &ChartEndpointScope{}, &ChartEndpointScope{}
	if a.Same(b) { t.Fatal("unbound scopes attested peer identity") }
	for _, scope := range []*ChartEndpointScope{a,b} {
		if err := h.verifyHistoryEndpoint(scope.Context(t.Context()),old);err!=nil{t.Fatal(err)}
	}
	if !a.Current()||!a.Same(b){t.Fatal("matching peer endpoint rejected")}
	next:=old;next.generation++
	r.mu.Lock();r.active=&next;r.mu.Unlock()
	if a.Current()||a.Same(b){t.Fatal("retired peer endpoint accepted")}
	if err:=h.verifyHistoryEndpoint(a.Context(t.Context()),next);!errors.Is(err,errHubResync){t.Fatal("old scope rebound")}
	c:=&ChartEndpointScope{}
	if err:=h.verifyHistoryEndpoint(c.Context(t.Context()),next);err!=nil||!c.Current()||a.Same(c){t.Fatal("replacement identity not isolated",err)}
}


func TestMarketLegacyStreamRejectsRetiredScopeBeforeDial(t *testing.T) {
	old:=LongbridgeEndpoint{Base:"http://127.0.0.1:1",generation:1}
	next:=LongbridgeEndpoint{Base:"http://127.0.0.1:2",generation:2}
	r:=&LongbridgeResolver{active:&old,checkedAt:time.Now(),probeTTL:time.Hour,generation:1}
	h:=Longbridge{Resolver:r}
	scope:=&ChartEndpointScope{}
	ctx:=scope.Context(t.Context())
	if err:=h.verifyHistoryEndpoint(ctx,old);err!=nil{t.Fatal(err)}
	r.mu.Lock();r.active=&next;r.generation=2;r.checkedAt=time.Now();r.mu.Unlock()
	err:=h.stream(ctx,map[string]any{"action":"subscribe"},func([]byte)error{t.Error("retired scope delivered message");return nil})
	if !errors.Is(err,errHubResync){t.Fatalf("expected retired scope error, got %v",err)}
}
