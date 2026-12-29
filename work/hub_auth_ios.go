//go:build ios

package main

import (
	"sync"

	"github.com/egoist/mygo"
)

// hubAuthWindow hosts the Longbridge OAuth page inside the app. iOS suspends
// an app in the background while Safari is open, so the loopback callback
// cannot reach the embedded hub there.
func hubAuthWindow(main *mygo.Window) (func(string) error, func()) {
	if main == nil {
		return nil, nil
	}
	var mu sync.Mutex
	var current *mygo.Window
	closeCurrent := func() {
		mu.Lock()
		w := current
		current = nil
		mu.Unlock()
		if w != nil {
			w.Close()
		}
	}
	open := func(raw string) error {
		closeCurrent()
		w := mygo.NewWindow(mygo.WindowOptions{Title: "Longbridge OAuth", URL: raw, Hidden: true})
		w.OnClosed(func() {
			mu.Lock()
			if current == w {
				current = nil
			}
			mu.Unlock()
		})
		mu.Lock()
		current = w
		mu.Unlock()
		main.Push(w)
		return nil
	}
	return open, closeCurrent
}
