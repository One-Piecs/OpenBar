package main

import (
	"errors"
	"runtime"

	"github.com/egoist/mygo"

	"candle/secret"
)

// onDevice is whether this is a phone or a tablet.
const onDevice = runtime.GOOS == "ios" || runtime.GOOS == "android"

// deviceSecrets is a phone's or tablet's own store: iOS's Keychain, or on
// Android files encrypted with a key of its Keystore. They stay on the device,
// as the credentials the settings page says are this machine's alone.
type deviceSecrets struct{}

func (deviceSecrets) Get(key string) (string, error) {
	v, err := mygo.Secrets.Get(key)
	if errors.Is(err, mygo.ErrSecretNotFound) {
		return "", secret.ErrNotFound
	}
	return string(v), err
}

func (deviceSecrets) Set(key, value string) error {
	return mygo.Secrets.Set(key, []byte(value), mygo.SecretOptions{ThisDeviceOnly: true})
}

func (deviceSecrets) Delete(key string) error { return mygo.Secrets.Delete(key) }
func (deviceSecrets) BackendName() string     { return "device" }
func (deviceSecrets) IsOSProtected() bool     { return true }

// deviceVault is s, a phone's store, as the app uses it. Asked on the main
// goroutine, MyGo handles the window's events until the store answers: one
// that saves the settings, as leaving the app does, would then wait for the
// lock Memoize holds for the call under way, for ever. Asked on another
// goroutine, it only waits.
func deviceVault(s secret.Store) secret.Store { return secret.Memoize(offMain{s}) }

type offMain struct{ secret.Store }

func (o offMain) Get(key string) (v string, err error) {
	wait(func() { v, err = o.Store.Get(key) })
	return v, err
}

func (o offMain) Set(key, value string) (err error) {
	wait(func() { err = o.Store.Set(key, value) })
	return err
}

func (o offMain) Delete(key string) (err error) {
	wait(func() { err = o.Store.Delete(key) })
	return err
}

func wait(fn func()) {
	done := make(chan struct{})
	go func() { defer close(done); fn() }()
	<-done
}
