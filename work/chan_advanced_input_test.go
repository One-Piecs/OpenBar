package main

import (
	"math"
	"reflect"
	"slices"
	"testing"
	"time"

	"candle/chanlun"
	"candle/market"
)

func advancedListedRows(t *testing.T) []market.Bar {
	t.Helper()
	loc, err := time.LoadLocation("America/New_York")
	if err != nil { t.Fatal(err) }
	base := time.Date(2026, 12, 9, 10, 0, 0, 0, loc).UnixMilli()
	rows := make([]market.Bar, 9)
	for i := range rows {
		p := float64(20+i)
		rows[i] = market.Bar{T: base+int64(i)*60_000, O:p, H:p+1, L:p-1, C:p, V:100, Session:"Intraday"}
	}
	return rows
}

func TestChanAdvancedVerifiedSuffixAdmission(t *testing.T) {
	rows := advancedListedRows(t)
	scope := chanAdvancedScope{Symbol:"US:SOXL", Interval:"1m", Session:"rth", Source:"hub"}
	cutoff := rows[8].T
	var fence market.VendorClosed
	fence.Verify(rows, cutoff+15_000, 60_000)
	b, at, off, reason := chanAdvancedVerifiedSuffix(scope, rows, cutoff, fence.MatchesSealed)
	if len(b)!=8 || len(at)!=8 || off!=0 || reason!="" || at[7]!=cutoff { t.Fatalf("closed prefix: %d %d %d %q",len(b),len(at),off,reason) }
	if fence.MatchesSealed(rows[8]) { t.Fatal("forming bar sealed") }

	// Exact proof differs from Check's duplicate-conflict suppression.
	changed := rows[2]; changed.V++
	if sealed, conflict := fence.Check(changed); !sealed || !conflict { t.Fatal("fixture conflict") }
	if sealed, conflict := fence.Check(changed); !sealed || conflict { t.Fatal("fixture repeated conflict") }
	if fence.MatchesSealed(changed) { t.Fatal("conflicting row admitted") }
	revised := slices.Clone(rows); revised[2] = changed
	b, _, off, reason = chanAdvancedVerifiedSuffix(scope, revised, cutoff, fence.MatchesSealed)
	if off!=3 || len(b)!=5 || reason=="" { t.Fatalf("unsealed revision crossed: %d %d %q",off,len(b),reason) }
	fence.Correct([]market.Bar{changed})
	b, _, off, reason = chanAdvancedVerifiedSuffix(scope, revised, cutoff, fence.MatchesSealed)
	if off!=0 || len(b)!=8 || reason!="" { t.Fatal("authoritative repair not admitted") }

	gap := append(slices.Clone(revised[:3]), revised[4:]...)
	b, _, off, reason = chanAdvancedVerifiedSuffix(scope, gap, cutoff, fence.MatchesSealed)
	if off!=3 || len(b)!=4 || reason!="historical gap" { t.Fatalf("gap: %d %d %q",off,len(b),reason) }
	bad := slices.Clone(revised); bad[3].H=math.NaN()
	b, _, off, reason = chanAdvancedVerifiedSuffix(scope,bad,cutoff,fence.MatchesSealed)
	if off!=4 || len(b)!=4 || reason=="" { t.Fatal("invalid bar connected") }
	bad = slices.Clone(revised); bad[3].T=bad[2].T
	if b,_,_,_ := chanAdvancedVerifiedSuffix(scope,bad,cutoff,fence.MatchesSealed); len(b)!=0 { t.Fatal("duplicate sorted or connected") }
	bad = slices.Clone(revised); bad[7].V++
	if b,_,_,_ := chanAdvancedVerifiedSuffix(scope,bad,cutoff,fence.MatchesSealed); len(b)!=0 { t.Fatal("unknown elapsed tail accepted") }
}

func TestChanAdvancedRuntimeRevalidatesActualInput(t *testing.T) {
	fixture, c, s, _, workers, posts := advancedAdapterFixture(t)
	a := testApp()
	a.cell, a.cells, a.active = c, []*cell{c}, 0
	a.spawn, a.post = fixture.spawn, fixture.post
	c.symbol, c.interval = "US:SOXL", "1m"
	a.set.StocksETH = false
	c.share.key = a.feedKey(c.symbol,c.interval)
	c.bars = advancedListedRows(t)
	c.loading, c.err, c.stream = false, "", live
	now := time.Now().UnixMilli()
	a.clock = c.bars[8].T + 15_000 - now
	e := c.share.beginMarketSource(market.ChartHub,true)
	c.marketSource = e
	e.lastVendorAt = now
	e.vendorClosed.verify(c.bars, c.bars[8].T+15_000, 60_000)
	ind := &c.indicators[0]
	a.syncChanAdvanced(ind,s,a.chanClosedInput())
	if len(*workers)!=1 || s.advanced.request==nil || s.advanced.request.key.Count!=8 { t.Fatalf("runtime admission failed: %+v",s.advanced) }
	first := s.advanced.request
	a.syncChanAdvanced(ind,s,a.chanClosedInput())
	if len(*workers)!=1 || s.advanced.request!=first { t.Fatal("same input recalculated") }
	(*workers)[0]()
	// Repair after worker computes, before the UI callback (no intervening sync).
	c.bars[1].V++
	e.vendorClosed.correct([]market.Bar{c.bars[1]})
	(*posts)[0]()
	if s.advanced.result!=nil || s.advanced.hasDesired { t.Fatal("old result published after repair") }
	a.syncChanAdvanced(ind,s,a.chanClosedInput())
	if len(*workers)!=2 || s.advanced.request.key.Fingerprint==first.key.Fingerprint { t.Fatal("repair did not rekey") }
	(*workers)[1](); (*posts)[1]()
	got,off,ok := a.visibleChanAdvanced(ind,s)
	if !ok || off!=0 { t.Fatal("new result missing") }
	req := s.advanced.request
	cold,err := chanlun.AnalyzeAdvanced(req.bars,req.at,req.config)
	if err!=nil || got.InputFingerprint!=cold.InputFingerprint || got.AsOf!=cold.AsOf { t.Fatal("cold restart differs") }
	c.bars[2].V++ // no seal, no new submit
	if _,_,ok := a.visibleChanAdvanced(ind,s); ok { t.Fatal("stale display before resync") }
	c.share.marketSource.Store(&marketSourceEpoch{})
	if _,_,ok := a.visibleChanAdvanced(ind,s); ok { t.Fatal("published epoch switch leaked") }
	a.syncChanAdvanced(ind,s,a.chanClosedInput())
	if s.advanced.result!=nil || s.advanced.hasDesired { t.Fatal("source transition retained snapshot") }
}

// Build an independently owned raw source and fake application scheduler.
// The fixture clock is only a historical model; no provider events claimed.
func advancedReplayFixture(t *testing.T, period string, ms int64) (*application, *cell, *series, *marketSourceEpoch, *[]func(), *[]func()) {
	t.Helper()
	fixture, c, s, _, workers, posts := advancedAdapterFixture(t)
	a := testApp()
	a.cell, a.cells, a.active = c, []*cell{c}, 0
	a.spawn, a.post = fixture.spawn, fixture.post
	c.symbol, c.interval = "US:SOXL", period
	a.set.StocksETH = false
	c.share.key = a.feedKey(c.symbol,c.interval)
	rows := advancedListedRows(t)
	for i := range rows { rows[i].T = rows[0].T + int64(i)*ms }
	c.bars = slices.Clone(rows)
	c.loading, c.err, c.stream = false, "", live
	now := time.Now().UnixMilli()
	a.clock = rows[8].T+ms+15_000-now
	e := c.share.beginMarketSource(market.ChartHub,true)
	c.marketSource = e
	e.lastVendorAt = now
	e.vendorClosed.verify(rows, rows[8].T+ms+15_000, ms)
	t.Cleanup(a.cancelChanWork)
	return a,c,s,e,workers,posts
}

func TestChanAdvancedReplayRawRepairAndCursor(t *testing.T) {
	a,c,s,e,workers,posts := advancedReplayFixture(t,"1m",60_000)
	full := slices.Clone(c.bars)
	c.replay = replayState{active:true, full:full, cut:5}
	c.bars = slices.Clone(full[:6])
	ind := &c.indicators[0]
	get := func(previous *chanAdvancedRequest) *chanAdvancedRequest {
		t.Helper()
		r, why := a.currentChanAdvancedRequest(ind.ID,previous)
		if r==nil { t.Fatalf("missing request: %s",why) }
		return r
	}
	first := get(nil)
	if first.key.Count!=6 || first.key.Scope.Cutoff!=full[5].T+60_000 { t.Fatal("initial Replay prefix") }
	a.syncChanAdvanced(ind,s,a.chanClosedInput())
	if len(*workers)!=1 { t.Fatal("initial worker") }
	(*workers)[0]()
	// Same change as the applied recovery path: update backing history,
	// not the Legacy Replay display copy, and replace the exact seal.
	full[1].V++
	e.vendorClosed.correct([]market.Bar{full[1]})
	(*posts)[0]()
	if s.advanced.result!=nil || s.advanced.hasDesired { t.Fatal("pre-repair callback survived") }
	repaired := get(nil)
	if repaired.key.Fingerprint==first.key.Fingerprint || repaired.bars[1]!=full[1] || c.bars[1]==full[1] {
		t.Fatal("authoritative revision not isolated from Legacy view")
	}
	// Future correction cannot affect the selected visible prefix.
	full[7].V++
	e.vendorClosed.correct([]market.Bar{full[7]})
	if get(repaired)!=repaired { t.Fatal("future repair invalidated history") }
	a.syncChanAdvanced(ind,s,a.chanClosedInput())
	(*workers)[1](); (*posts)[1]()
	before,_,ok := a.visibleChanAdvanced(ind,s)
	if !ok { t.Fatal("repaired result not visible") }

	if !a.replayStep(1) { t.Fatal("forward failed") }
	forward := get(nil)
	if forward.key.Count!=7 || forward.key==repaired.key { t.Fatal("forward did not rekey") }
	if _,_,ok := a.visibleChanAdvanced(ind,s); ok { t.Fatal("old cursor result visible") }
	if !a.replayStep(-1) { t.Fatal("backward failed") }
	back := get(nil)
	cold,err := chanlun.AnalyzeAdvanced(back.bars,back.at,back.config)
	if err!=nil || back.key!=repaired.key || !reflect.DeepEqual(*before,cold) { t.Fatal("backward differs from cold prefix") }

	// Simulate a repair inserting an earlier missing row. Until the chart
	// rebuilds its original index mapping, never draw shifted structures.
	c.replay.full = append([]market.Bar{{T:full[0].T-60_000,O:10,H:11,L:9,C:10,V:1,Session:"Intraday"}},full...)
	if r,_ := a.currentChanAdvancedRequest(ind.ID,nil); r!=nil { t.Fatal("shifted raw index admitted") }
	if _,_,ok := a.visibleChanAdvanced(ind,s); ok { t.Fatal("shifted result visible") }
	c.replay.full = full
	c.stream = reconnecting
	if r,_ := a.currentChanAdvancedRequest(ind.ID,nil); r!=nil { t.Fatal("Replay admitted disconnected source") }
	c.stream = live
	if get(nil).key!=repaired.key { t.Fatal("recovery did not restore exact prefix") }
	// Exit invalidates the Replay identity and result; Legacy view returns
	// to full history without an Advanced write to any store.
	a.exitReplay()
	if c.replay.active || s.advanced.result!=nil || s.advanced.hasDesired { t.Fatal("Replay exit retained state") }
	if liveReq:=get(nil); liveReq.key.Scope.Replay || liveReq.key.Count!=9 { t.Fatal("live prefix not restored") }
}

func TestChanAdvancedReplaySubstepExactClose(t *testing.T) {
	a,c,s,e,_,_ := advancedReplayFixture(t,"5m",300_000)
	full := slices.Clone(c.bars)
	// At the fourth main bar, use an intentionally different synthetic
	// display tail. Missing future substeps cannot promote that bar.
	c.replay = replayState{active:true,full:full,cut:3,step:"1m"}
	c.bars = slices.Clone(full[:4])
	c.bars[3].C = c.bars[3].O+0.5
	sub := full[3]
	sub.V = 1
	c.replay.sub = []market.Bar{sub}
	ind := &c.indicators[0]
	r,why := a.currentChanAdvancedRequest(ind.ID,nil)
	if r==nil || r.key.Count!=3 || r.key.Scope.Cutoff!=sub.T+60_000 { t.Fatalf("forming substep: %v %s",r,why) }
	// Current substep's known close coincides with the main close.
	// Only the exact original sealed main row, not the synthetic display,
	// is now admissible. No next substep needs to exist.
	sub.T += 4*60_000
	c.replay.sub = append(c.replay.sub,sub)
	c.replay.subCut=1
	r,why=a.currentChanAdvancedRequest(ind.ID,nil)
	if r==nil || r.key.Count!=4 || r.bars[3]!=full[3] || r.key.AsOf!=full[3].T+300_000 { t.Fatalf("sealed main close: %v %s",r,why) }
	changed:=full[3]; changed.V++
	e.vendorClosed.correct([]market.Bar{changed})
	if r,_:=a.currentChanAdvancedRequest(ind.ID,nil); r!=nil { t.Fatal("main close without matching seal admitted") }
	e.vendorClosed.correct([]market.Bar{full[3]})
	c.replay.sub[1].T = full[4].T
	if r,_:=a.currentChanAdvancedRequest(ind.ID,nil); r!=nil { t.Fatal("substep outside main bar admitted") }
	s.invalidateChanAdvanced("test cleanup")
}

func TestChanAdvancedSuffixRepairAndCalendarBoundaries(t *testing.T) {
	loc,err:=time.LoadLocation("America/New_York")
	if err!=nil {t.Fatal(err)}
	label:=func(y int,m time.Month,d,h,min int)int64{return time.Date(y,m,d,h,min,0,0,loc).UnixMilli()}
	scope:=chanAdvancedScope{Symbol:"US:SOXL",Interval:"1m",Session:"rth",Source:"hub"}
	makeRows:=func(times ...int64)[]market.Bar{
		b:=make([]market.Bar,len(times))
		for i,ts:=range times {b[i]=market.Bar{T:ts,O:10,H:11,L:9,C:10,V:1,Session:"Intraday"}}
		return b
	}
	// Friday early close -> next Monday RTH open; and DST weekend.
	for _,tc:=range []struct{name string;times []int64}{
		{"early close",[]int64{label(2026,11,27,12,58),label(2026,11,27,12,59),label(2026,11,30,9,30),label(2026,11,30,9,31)}},
		{"DST",[]int64{label(2026,3,6,15,58),label(2026,3,6,15,59),label(2026,3,9,9,30),label(2026,3,9,9,31)}},
	}{
		t.Run(tc.name,func(t *testing.T){
			rows:=makeRows(tc.times...)
			cut:=rows[3].T+60_000
			var f market.VendorClosed
			f.Verify(rows,cut+15_000,60_000)
			b,at,off,reason:=chanAdvancedVerifiedSuffix(scope,rows,cut,f.MatchesSealed)
			if len(b)!=4||off!=0||reason!=""||at[3]!=cut {t.Fatalf("closed session misclassified: %d %d %q",len(b),off,reason)}
		})
	}
	// 23/5 maintenance pause, not a missing open market minute.
	scope.Session="eth"
	rows:=makeRows(label(2026,12,9,19,58),label(2026,12,9,19,59),label(2026,12,9,21,0),label(2026,12,9,21,1))
	rows[0].Session,rows[1].Session="Post","Post"
	rows[2].Session,rows[3].Session="Overnight","Overnight"
	cut:=rows[3].T+60_000
	var f market.VendorClosed
	f.Verify(rows,cut+15_000,60_000)
	if b,_,off,reason:=chanAdvancedVerifiedSuffix(scope,rows,cut,f.MatchesSealed);len(b)!=4||off!=0||reason!="" {t.Fatalf("maintenance gap misclassified: %d %d %q",len(b),off,reason)}
	scope.Session="rth"
	if b,_,_,_:=chanAdvancedVerifiedSuffix(scope,rows,cut,f.MatchesSealed);len(b)!=0 {t.Fatal("RTH accepted extended rows")}
}
