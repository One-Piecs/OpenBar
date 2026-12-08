package main

import "strings"

// A mistyped/misplaced research entry must never fall through to the
// ordinary application (which may load settings, subscribe or update).
// Only reserved research prefixes are intercepted; existing ordinary
// arguments and exact research entry handling remain unchanged.
func reservedResearchArgs(args []string) bool {
	for _, arg := range args {
		for _, prefix := range []string{"--v3-", "-v3-", "--research-", "-research-"} {
			if strings.HasPrefix(arg,prefix) { return true }
		}
	}
	return false
}
