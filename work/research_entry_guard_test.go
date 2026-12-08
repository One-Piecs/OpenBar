package main

import "testing"

func TestReservedResearchArgs(t *testing.T) {
	for _, args := range [][]string{
		{"--v3-research-workspce"},
		{"-v3-journal"},
		{"--research-preveiw"},
		{"ordinary","--v3-research-preview"},
		{"--v3-replay-workspace=1"},
	} {
		if !reservedResearchArgs(args) { t.Fatal("research typo can fall through",args) }
	}
	for _, args := range [][]string{nil,{"ordinary"},{"--other"},{"file-v3-journal"}} {
		if reservedResearchArgs(args) { t.Fatal("ordinary arguments intercepted",args) }
	}
}
