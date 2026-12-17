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
