package main

import (
	"slices"
	"testing"
	"time"

	"candle/market"
)

func TestChanAdvancedLinkedCutoffAndPeerSnapshot(t *testing.T) {
	a,c,_,e,workers,_:=advancedReplayFixture(t,"5m",300_000)
	// Tests use a shared in-memory endpoint token, not live attestation.
	endpoint:=&market.ChartEndpointScope{}
	e.endpoint=endpoint
	ind:=&c.indicators[0]
	primary,why:=a.currentChanAdvancedRequest(ind.ID,nil)
	if primary==nil {t.Fatalf("primary: %s",why)}
	cut:=primary.key.AsOf
	if got:=chanAdvancedLinkedCutoff(primary,cut+60_000);got!=cut {t.Fatal("future cutoff")}
	if r,_:=chanAdvancedCurrentLinkedRequest(primary,cut);r!=primary {t.Fatal("current row duplicated")}
	if r,_:=chanAdvancedCurrentLinkedRequest(primary,primary.at[3]);r==nil||r.key.Count!=4||r.key.AsOf!=primary.at[3] {t.Fatal("historical primary prefix")}
	if r,_:=chanAdvancedCurrentLinkedRequest(primary,primary.at[1]);r!=nil {t.Fatal("insufficient prefix")}
	peer:=&cell{}
	peer.symbol,peer.interval=c.symbol,"1m"
	peer.bars=advancedListedRows(t)
	peer.stream=live
	f:=&sharedFeed{key:a.feedKey(peer.symbol,peer.interval),cells:[]*cell{peer}}
	peer.share=f
	a.feeds[f.key]=f
	pe:=f.beginMarketSource(market.ChartHub,true)
	pe.endpoint=endpoint
	pe.lastVendorAt=time.Now().UnixMilli()
	peer.marketSource=pe
	// Only first eight minute bars are sealed; ninth is forming at read.
	loaded:=peer.bars[8].T
	pe.vendorClosed.verify(peer.bars,loaded+15_000,60_000)
	// Clamp the common cutoff to the peer's actual modeled read boundary.
	a.cross.from,a.cross.t=c,loaded
	snap,why:=a.captureChanAdvancedPeer(primary,"1m")
	if snap==nil {t.Fatalf("peer unavailable: %s",why)}
	if snap.scope.LoadedAt!=loaded||len(snap.bars)!=8||snap.scope.PeerEpoch!=pe {t.Fatal("snapshot identity or forming row")}
	if !a.chanAdvancedPeerSnapshotCurrent(snap,primary) {t.Fatal("fresh peer rejected")}
	r,stale,why:=snap.request(loaded+60_000,primary.config)
	if r==nil||!stale||r.key.AsOf!=loaded||r.key.Scope.LoadedAt!=loaded||r.key.Count!=8 {t.Fatalf("LoadedAt leaked: %v %s",r,why)}
	h,_,why:=snap.request(peer.bars[4].T,primary.config)
	if h==nil||h.key.Count!=4||h.key==r.key {t.Fatalf("historical peer: %s",why)}
	// A future sealed correction/append cannot age the loaded window.
	peer.bars[8].V++
	pe.vendorClosed.correct(peer.bars[8:])
	if !a.chanAdvancedPeerSnapshotCurrent(snap,primary) {t.Fatal("future mutation contaminated snapshot")}
	again,_,_:=snap.request(loaded+60_000,primary.config)
	if again==nil||again.key!=r.key {t.Fatal("immutable window aged")}
	// An actual admitted revision must invalidate the previous key.
	peer.bars[1].V++
	pe.vendorClosed.correct(peer.bars[1:2])
	if a.chanAdvancedPeerSnapshotCurrent(snap,primary) {t.Fatal("old peer repair accepted")}
	fresh,why:=a.captureChanAdvancedPeer(primary,"1m")
	if fresh==nil {t.Fatalf("repaired peer: %s",why)}
	revised,_,_:=fresh.request(loaded,primary.config)
	if revised==nil||revised.key.Fingerprint==r.key.Fingerprint||snap.bars[1]==fresh.bars[1] {t.Fatal("peer volume fingerprint failed")}
	f.marketSource.Store(&marketSourceEpoch{})
	if a.chanAdvancedPeerSnapshotCurrent(fresh,primary) {t.Fatal("peer epoch switched")}
	if got,_:=a.captureChanAdvancedPeer(primary,"1m");got!=nil {t.Fatal("unapplied epoch admitted")}
	if len(*workers)!=0 {t.Fatal("snapshot preparation started worker or read")}
}

func TestChanAdvancedPeerSnapshotClippingAndBound(t *testing.T) {
	// Exercise the pure capture contract without pretending to have a
	// connected data provider. Different LoadedAt is a different row key.
	p,rows,at,cfg:=advancedStateFixture(t)
	s:=&chanAdvancedPeerSnapshot{scope:p,bars:slices.Clone(rows),at:slices.Clone(at)}
	s.scope.LoadedAt=at[2]
	first,stale,why:=s.request(at[2],cfg)
	if first==nil||stale {t.Fatalf("exact snapshot: %s",why)}
	second,stale,why:=s.request(at[2]+1,cfg)
	if second==nil||!stale||second.key!=first.key {t.Fatalf("stale snapshot aged: %s",why)}
	s.scope.LoadedAt++
	third,_,_:=s.request(at[2],cfg)
	if third==nil||third.key==first.key {t.Fatal("LoadedAt omitted from identity")}
}
