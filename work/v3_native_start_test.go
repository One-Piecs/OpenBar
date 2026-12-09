package main

import (
	"context"
	"testing"

	"candle/market/v3feed"
)

func TestNativeStartupHandoff(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	j := &nativeStartJob{cancel: cancel}
	o := v3feed.UnavailableLocalOwner()
	j.publish(nativeStartResult{owner: o})
	if got := j.take(); got == nil || got.owner != o {
		t.Fatal("owner lost")
	}
	if j.take() != nil {
		t.Fatal("owner handed off twice")
	}
	j.abandon()
	if ctx.Err() == nil {
		t.Fatal("not cancelled")
	}
	late := v3feed.UnavailableLocalOwner()
	j.publish(nativeStartResult{owner: late})
	if j.take() != nil {
		t.Fatal("abandoned startup adopted")
	}
	if _, err := late.Client(1); err == nil {
		t.Fatal("late owner left available")
	}
}

func TestDisabledV2Admission(t *testing.T) {
	a := testApp()
	if err := a.embeddedHub.SetEnabled(false); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := a.embeddedHub.EnsureStarted(context.Background()); err == nil {
		t.Fatal("disabled V2 admitted")
	}
}
