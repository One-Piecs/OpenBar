package main

import "candle/market"

// Preserve exactly the existing nonblocking capacity-one mailbox semantics.
// The counter describes admission only; no causal attribution to its drain.
func(f *sharedFeed)noteDemandRecovery(reason market.DemandReason){
 select{
 case f.recoverMarket<-struct{}{}:market.NoteDemandRecovery(reason,true)
 default:market.NoteDemandRecovery(reason,false)
 }
}
