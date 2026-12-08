package market

import (
	"errors"
	"testing"
)

func TestResearchTransition(t *testing.T) {
	a := ResearchIdentity{Pin: ResearchFeedPin{Symbol: "US:AAPL", Scope: "local", Basis: "a"}, Start: 1000, End: 2000, AsOf: 3000, SavedAt: 4000}
	b := a
	b.SavedAt++
	if kind, err := ResearchTransition(a, b); err != nil || kind != "archive_replacement" {
		t.Fatal(kind, err)
	}
	b.Pin.Basis = "b"
	if kind, err := ResearchTransition(a, b); err != nil || kind != "basis_replacement" {
		t.Fatal(kind, err)
	}
	for _, mutate := range []func(*ResearchIdentity){
		func(b *ResearchIdentity) { b.SavedAt = a.SavedAt },
		func(b *ResearchIdentity) { b.SavedAt = a.SavedAt - 1 },
		func(b *ResearchIdentity) { b.AsOf = a.AsOf - 1 },
		func(b *ResearchIdentity) { b.Pin.Symbol = "US:MSFT" },
		func(b *ResearchIdentity) { b.Pin.Scope = "other" },
		func(b *ResearchIdentity) { b.Start++ },
		func(b *ResearchIdentity) { b.End++ },
	} {
		v := b
		mutate(&v)
		if _, err := ResearchTransition(a, v); !errors.Is(err, ErrResearchUnavailable) {
			t.Fatal(v, err)
		}
	}
}
