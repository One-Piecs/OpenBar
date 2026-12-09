package main

import (
	"context"
	"errors"
	"testing"
)

func TestDesktopAuthorizationDrainsFirst(t *testing.T) {
	closed := false
	closeOwner := func(context.Context) error {
		closed = true
		return nil
	}
	open := func(string) {}
	auth := func(_ context.Context, browser func(string)) (string, error) {
		if !closed {
			t.Fatal("registered before old owner drained")
		}
		browser("https://example.invalid")
		return "fixture", nil
	}
	if id, err := authorizeDesktopProfile(context.Background(), closeOwner, auth, open); err != nil || id != "fixture" {
		t.Fatal(id, err)
	}
	blocked := errors.New("owner held")
	deny := func(context.Context, func(string)) (string, error) {
		t.Fatal("authorization admitted after failed drain")
		return "", nil
	}
	if _, err := authorizeDesktopProfile(context.Background(), func(context.Context) error { return blocked }, deny, open); !errors.Is(err, blocked) {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := authorizeDesktopProfile(ctx, closeOwner, deny, open); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
