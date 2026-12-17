package main

import(
 "testing"
 "candle/market"
)
func TestMarketDemandRecoveryMailboxUnchanged(t *testing.T){
 f:=&sharedFeed{recoverMarket:make(chan struct{},1)}
 f.noteDemandRecovery(market.DemandResume)
 f.noteDemandRecovery(market.DemandRepair)
 if len(f.recoverMarket)!=1{t.Fatal("mailbox changed")}
 <-f.recoverMarket
 f.noteDemandRecovery(market.DemandAnchor)
 if len(f.recoverMarket)!=1{t.Fatal("mailbox did not rearm")}
}


// Diagnostic candidates must retain the released fork's indicator identity.
func TestMarketDemandForkChanCatalog(t *testing.T){
 if forkChanKind!="chan_pine"{t.Fatal("wrong fork Chan identity",forkChanKind)}
 found:=false
 for _,k:=range searchKinds("Chan Structure"){
  if k.key==forkChanKind&&k.category==structureCategory{found=true;break}
 }
 if !found{t.Fatal("released fork Chan missing from indicator search")}
}
