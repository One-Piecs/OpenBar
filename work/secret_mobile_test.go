package main

import (
	"bytes"
	"runtime"
	"testing"
	"time"

	"candle/secret"
)

// pumping is a phone's store as MyGo's is: asked on the main goroutine, it
// handles the window's events until it answers.
type pumping struct {
	secret.Store
	main  string
	event func()
}

func goroutineName() string {
	b := make([]byte, 64)
	b = b[:runtime.Stack(b, false)]
	return string(b[:bytes.IndexByte(b, '[')])
}

func (p *pumping) Get(key string) (string, error) {
	if event := p.event; event != nil && goroutineName() == p.main {
		p.event = nil
		event()
	}
	return p.Store.Get(key)
}

// Started with Google sync on, the app asks the store for its token; one left
// meanwhile, which saves the settings, does not hang it (#123).
func TestGoogleColdStartLeftMeanwhile(t *testing.T) {
	a := syncMachine(t, "")
	a.set.SyncTo = googleTarget
	store := &pumping{Store: secret.NewMemory()}
	store.Set(googleTokenName, `{"Refresh":"refresh-1","Email":"me@example.com"}`)
	vault = deviceVault(store)
	t.Cleanup(func() { vault = nil })
	started := make(chan bool, 1)
	go func() {
		store.main = goroutineName()
		store.event = func() { saveSettings(a.file, a.current()) }
		a.watchSync()
		started <- a.syncer.folder != nil
	}()
	select {
	case watching := <-started:
		if !watching {
			t.Fatal("the account was not found")
		}
		a.syncer.unwatch()
	case <-time.After(5 * time.Second):
		t.Fatal("the start hangs")
	}
}
