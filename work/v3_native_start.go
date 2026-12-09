package main

import (
	"context"
	"os"
	"sync"
	"time"

	"candle/market/v3feed"
)

// The worker owns any newly opened Engine until the UI explicitly takes
// it. Abandon also closes an unclaimed result if the UI stops processing.
type nativeStartResult struct {
	prefs   nativeDesktopPrefs
	owner   *v3feed.LocalOwner
	message string
}
type nativeStartJob struct {
	mu        sync.Mutex
	abandoned bool
	result    *nativeStartResult
	cancel    context.CancelFunc
	done      chan struct{}
}

func (j *nativeStartJob) publish(r nativeStartResult) {
	j.mu.Lock()
	if j.abandoned {
		j.mu.Unlock()
		closeV3NativeOwner(r.owner)
		return
	}
	j.result = &r
	j.mu.Unlock()
}
func (j *nativeStartJob) take() *nativeStartResult {
	j.mu.Lock()
	defer j.mu.Unlock()
	r := j.result
	j.result = nil
	j.abandoned = true
	return r
}
func (j *nativeStartJob) abandon() {
	j.cancel()
	r := j.take()
	if r != nil {
		closeV3NativeOwner(r.owner)
	}
}

func (a *application) beginNativeStartup() {
	if a.nativeClosing || a.nativeStart != nil || a.nativeAuthBusy || !v3NativeDesktopSelected(a.set, a.v3LocalChild, os.Getenv("OPENBAR_V3_HUB_URL")) {
		return
	}
	// The old facade must have drained; callers replace it only after a
	// successful close. A V2 stop error remains sticky until process exit.
	if a.embeddedHub != nil {
		if err := a.embeddedHub.SetEnabled(false); err != nil {
			a.nativeStartupMessage = "长桥行情引擎停止失败，请重新打开 OpenBar"
			return
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	j := &nativeStartJob{cancel: cancel, done: make(chan struct{})}
	a.nativeStart = j
	a.v3NativeOwner = v3feed.UnavailableLocalOwner()
	a.nativeStartupMessage = "正在启动内嵌长桥行情引擎"
	file := a.file
	a.spawn(func() {
		defer close(j.done)
		defer cancel()
		p, o, msg := openDesktopNativeContext(ctx, file)
		j.publish(nativeStartResult{prefs: p, owner: o, message: msg})
		a.post(func() {
			if a.nativeStart != j {
				return
			}
			r := j.take()
			a.nativeStart = nil
			if r == nil {
				return
			}
			a.v3NativeOwner = r.owner
			a.nativePrefs, a.nativeDraft = r.prefs, r.prefs
			a.nativeStartupMessage = r.message
			a.resetV3PermissionView()
			a.reloadHubCharts()
		})
	})
}
func (a *application) stopNativeStartup() {
	a.nativeClosing = true
	j := a.nativeStart
	if j == nil {
		return
	}
	a.nativeStart = nil
	j.abandon()
	select {
	case <-j.done:
	case <-time.After(10 * time.Second):
	}
}
