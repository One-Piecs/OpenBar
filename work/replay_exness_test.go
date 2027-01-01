package main

import (
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"candle/exness"
)

// throttledKlines refuses the next requests for the newest page, and for older
// ones, with Exness's 429, as many as each says.
type throttledKlines struct {
	klineServer
	newest, older atomic.Int32
}

func (s *throttledKlines) RoundTrip(r *http.Request) (*http.Response, error) {
	q, refuse := r.URL.Query(), &s.older
	if !q.Has("endTime") {
		refuse = &s.newest
		q.Set("endTime", "9999999999999")
		r = r.Clone(r.Context())
		r.URL.RawQuery = q.Encode()
	}
	if strings.HasSuffix(r.URL.Path, "/klines") && refuse.Add(-1) >= 0 {
		return nil, &exness.Error{Status: 429, Code: 3015, Name: "REQUEST_RATE_LIMIT"}
	}
	return s.klineServer.RoundTrip(r)
}

// A replay switched to another timeframe keeps its time and paper account
// while a throttle holds back its bars, the first page or those before it. It
// goes on by itself, or after too many tries by 重试, and pages on their way
// for a timeframe left meanwhile do not end it (#329).
func TestReplayWaitsOutThrottle(t *testing.T) {
	was := throttlePause
	throttlePause = time.Millisecond
	t.Cleanup(func() { throttlePause = was })
	a := testApp()
	hours := fakeBars(1200, hourMs)
	for i := range hours { // to after 1970, for pages before them to have an end
		hours[i].T += 100 * dayMs
	}
	fours := bucketed(hours, 4*hourMs)
	a.open("BTCUSDT", "4h")
	barsCome(a, fours)
	k := 50 // before the first page of hours
	a.cutAt(k)
	r := &a.replay
	r.sim.open("", 1, 1, fours[k].C, fours[k].T)
	pos, at := r.sim.only(), a.replayEndAt()
	last := hours[indexAtT(t, hours, fours[k].T+3*hourMs)]

	srv := &throttledKlines{klineServer: klineServer{bars: hours, iv: "1h"}}
	a.bin.HTTP = &http.Client{Transport: srv}
	posts := make(chan func(), 256)
	a.post = func(fn func()) { posts <- fn }
	a.spawn = func(fn func()) { go fn() }
	t.Cleanup(a.park)
	kept := func(when string) {
		t.Helper()
		if !r.active || r.sim.only() != pos || a.replayPoint().at != at || noticeHas(a, "已退出回放") {
			t.Fatalf("%s: active %v, position %+v, at %d want %d, notices %+v", when, r.active, r.sim.only(), a.replayPoint().at, at, a.notices)
		}
	}
	restored := func(when string) {
		t.Helper()
		drainPosts(t, posts, func() bool { return !r.restoring() })
		kept(when)
		if a.bars[len(a.bars)-1] != last || a.err != "" {
			t.Fatalf("%s: newest shown %+v, want %+v; error %q", when, a.bars[len(a.bars)-1], last, a.err)
		}
	}

	srv.older.Store(2)
	a.open("BTCUSDT", "1h")
	restored("the older page throttled")
	if !noticeHas(a, "稍后自动重试") {
		t.Fatalf("notices %+v", a.notices)
	}

	srv.older.Store(1 + throttleTries)
	a.open("BTCUSDT", "4h") // left before its bars come
	a.open("BTCUSDT", "1h")
	drainPosts(t, posts, func() bool { return a.err != "" })
	kept("out of tries")
	if !r.restoring() || !noticeHas(a, "稍后点「重试」继续") {
		t.Fatalf("out of tries: restoring %v, notices %+v", r.restoring(), a.notices)
	}
	a.open("BTCUSDT", "1h") // 重试
	restored("asked again by hand")

	srv.newest.Store(2)
	a.open("BTCUSDT", "4h")
	srv.newest.Store(2)
	a.open("BTCUSDT", "1h")
	restored("the first page throttled")
}
