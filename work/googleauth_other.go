//go:build !ios

package main

var googleAuthOpen func(string, string, func(string, error)) error
var googleAuthCancel func()
