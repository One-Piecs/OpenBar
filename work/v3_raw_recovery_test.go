package main

import("testing";"time")

func TestRawRecoveryBudgetCountsAttempts(t *testing.T){
	var s v3ChartSession
	now:=time.Unix(1800000000,0)
	if !s.reserveRawRecovery(now)||s.reserveRawRecovery(now.Add(time.Minute))||s.reserveRawRecovery(now.Add(-time.Minute)){t.Fatal("cooldown")}
	if !s.reserveRawRecovery(now.Add(5*time.Minute))||s.reserveRawRecovery(now.Add(time.Hour))||s.rawRecoveryAttempts!=2||s.rawRecoverySuccesses!=0{t.Fatal("attempt limit")}
}
