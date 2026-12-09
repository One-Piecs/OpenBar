package main

import(
	"testing"
	"candle/market"
)

func TestMarketClosedVendorSnapshotCannotBeReplacedByLocalAggregation(t *testing.T){
	var f marketVendorClosed
	row:=market.Bar{T:60_000,O:13.24,H:13.29,L:13.205,C:13.279,V:95900,Session:"Intraday"}
	local:=row;local.O=13.23;local.V+=100
	f.verify([]market.Bar{row},134_999,60_000)
	if sealed,_:=f.check(local);sealed{t.Fatal("forming or grace-period candle sealed")}
	f.verify([]market.Bar{row},135_000,60_000)
	if sealed,conflict:=f.check(local);!sealed||!conflict{t.Fatal("local aggregation could overwrite vendor")}
	if sealed,conflict:=f.check(local);!sealed||conflict{t.Fatal("duplicate conflict rearmed verification")}
	if sealed,conflict:=f.check(row);!sealed||conflict{t.Fatal("identical closed row replayed")}
	revised:=row;revised.C=13.28
	f.correct([]market.Bar{revised})
	if sealed,conflict:=f.check(revised);!sealed||conflict{t.Fatal("vendor correction not accepted")}
	if sealed,conflict:=f.check(row);!sealed||!conflict{t.Fatal("older vendor row could return through local path")}
}

func TestMarketClosedVendorFenceBoundedAndGenerationScoped(t *testing.T){
	var feed sharedFeed
	a:=feed.beginMarketSource(market.ChartHub)
	for i:=1;i<=marketVendorClosedLimit+1;i++{
		a.vendorClosed.verify([]market.Bar{{T:int64(i)*60_000,O:1,H:1,L:1,C:1}},200_000_000,60_000)
	}
	if len(a.vendorClosed.rows)!=marketVendorClosedLimit{t.Fatal("unbounded fence")}
	if sealed,_:=a.vendorClosed.check(market.Bar{T:60_000});sealed{t.Fatal("oldest row retained")}
	b:=feed.beginMarketSource(market.ChartHub)
	if sealed,_:=b.vendorClosed.check(market.Bar{T:120_000});sealed{t.Fatal("old provider fence leaked")}
}
