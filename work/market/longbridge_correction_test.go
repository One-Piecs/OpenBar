package market

import "testing"

func TestMarketUSIntradayUsesRawHubPriceBasis(t *testing.T){
	for _,session:=range []string{"intraday","all"} {
		h:=Longbridge{Session:session}
		for _,iv:=range []string{"1m","5m","1h"}{
			if got:=h.adjustForPeriod("US:AAPL",iv);got!="none"{t.Fatalf("%s/%s adjust=%q",session,iv,got)}
		}
		if got:=h.adjustForPeriod("US:AAPL","1d");got!="forward"{t.Fatalf("daily adjust=%q",got)}
	}
}

func TestMarketHubClosedRepairValidation(t *testing.T){
	in,_:=InstrumentOf("US:AAPL")
	row:=hubCandle{Time:1796825100,Open:100,High:104,Low:99,Close:103,Volume:20,Session:"Pre",Revision:1,Quality:"CONFIRMED"}
	now:=row.Time*1000+120_000
	if b,ok:=hubRepairBar(row,in,"1m","all",row.Time,row.Time,now);!ok || b.C!=103 || b.V!=20{t.Fatalf("valid repair=%+v ok=%v",b,ok)}
	if _,ok:=hubRepairBar(row,in,"1m","intraday",row.Time,row.Time,now);ok{t.Fatal("RTH accepted extended repair")}
	if _,ok:=hubRepairBar(row,in,"1m","all",row.Time,row.Time,row.Time*1000+30_000);ok{t.Fatal("forming bar accepted")}
	row.Revision=0
	if _,ok:=hubRepairBar(row,in,"1m","all",row.Time,row.Time,now);ok{t.Fatal("unversioned repair accepted")}
}

func TestMarketRepairFenceRejectsLatePushAndBoundsMemory(t *testing.T){
	var f hubRepairFence
	if ok,_:=f.live(1000,0);!ok{t.Fatal("initial live row rejected")}
	if ok,_:=f.repair(1000,2);!ok{t.Fatal("repair rejected")}
	for _,rev:=range []int64{0,1,2}{
		if ok,_:=f.live(1000,rev);ok{t.Fatalf("old live revision %d accepted",rev)}
	}
	if !f.sealed(1000){t.Fatal("bridge fence missing")}
	if ok,_:=f.repair(1000,2);ok{t.Fatal("duplicate repair accepted")}
	if ok,_:=f.repair(1000,3);!ok{t.Fatal("new correction rejected")}
	for i:=int64(1);i<hubRepairFenceLimit;i++ {
		if ok,_:=f.live(1000+i,1);!ok{t.Fatal("fence filled early")}
	}
	if ok,overflow:=f.repair(9999,1);ok||!overflow{t.Fatal("overflow did not require resync")}
	if ok,_:=f.live(1000,0);ok{t.Fatal("overflow forgot old repair")}
}

func TestMarketIntegrityNoticeUnitsAndUnknownRange(t *testing.T){
	n:=hubIntegrityNotice([]int64{120,60,120},false,nil,60,120,180_000)
	if n.Unknown||len(n.Times)!=2||n.Times[0]!=60_000||n.Times[1]!=120_000{t.Fatalf("notice=%+v",n)}
	if n:=hubIntegrityNotice(nil,false,nil,60,120,180_000);!n.Unknown{t.Fatal("old range falsely exact")}
	if n:=hubIntegrityNotice(nil,false,nil,60,60,180_000);n.Unknown||len(n.Times)!=1{t.Fatal("single bucket lost")}
}
