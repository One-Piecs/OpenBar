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
