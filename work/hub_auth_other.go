//go:build !ios

package main

import "github.com/egoist/mygo"

func hubAuthWindow(*mygo.Window) (func(string) error, func()) {
	return nil, nil
}
