package main

import "candle/market"

// Preserve exactly the existing nonblocking capacity-one mailbox semantics.
// The counter describes admission only; no causal attribution to its drain.
func(f *sharedFeed)noteDemandRecovery(reason market.DemandReason){
 if epoch:=f.marketSource.Load();epoch!=nil&&epoch.source==market.ChartHub&&epoch.resume.active.Load(){
  epoch.resume.version.Add(1)
  if reason!=market.DemandResume{epoch.resume.intent.Store(nil)}
 }
 select{
 case f.recoverMarket<-struct{}{}:market.NoteDemandRecovery(reason,true)
 default:market.NoteDemandRecovery(reason,false)
 }
}
