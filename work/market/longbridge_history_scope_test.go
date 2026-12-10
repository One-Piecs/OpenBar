package market

import (
	"context"
	"errors"
	"testing"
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
