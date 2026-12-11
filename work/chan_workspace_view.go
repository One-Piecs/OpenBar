package main

import (
	"github.com/egoist/mygo/ui"
)

type chanWorkspacePage uint8

const (
	chanWorkspaceOverview chanWorkspacePage = iota
	chanWorkspaceStructure
	chanWorkspaceTracking
	chanWorkspaceResearch
)

func (p chanWorkspacePage) normalized() chanWorkspacePage {
	if p > chanWorkspaceResearch {
		return chanWorkspaceOverview
	}
	return p
}

func (p chanWorkspacePage) key() string {
	return [...]string{"overview", "structure", "tracking", "research"}[p.normalized()]
}

// Keep navigation outside the scroll body and the selection in the existing
// per-cell view state. No analysis reset or settings write on tab changes.
func (a *application) watchChanWorkspaceTabs(t *ui.Theme, k palette) {
	analysisWorkspaceTabs(t, k, "chan", int(a.chanWorkspacePage.normalized()), []string{"overview", "structure", "tracking", "research"}, []string{"总览", "结构", "跟踪", "研究"}, func(next int) { a.chanWorkspacePage = chanWorkspacePage(next); a.refreshAnalysisUI() })
}
