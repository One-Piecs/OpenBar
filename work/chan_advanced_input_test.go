package main

import (
	"math"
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
