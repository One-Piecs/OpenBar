//go:build !android

package main

func platformUpdates() updates { return myGoUpdates() }
