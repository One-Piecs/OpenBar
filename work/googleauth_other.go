//go:build !ios

package main

import "net/http"

var googleAuthOpen func(string, string, func(string, error)) error
var googleAuthCancel func()

func configureGoogleTransport(*http.Client) {}
