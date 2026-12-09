package market

import "testing"

func TestMarketHubPricePreviewContract(t *testing.T) {
	p := hubPricePreview{Symbol:"AAPL.US",Period:"1m",Session:"Pre",BarTime:1000,EventTime:1020,Price:103,HasTradeActivity:true}
	got,ok:=p.forChart("AAPL.US","1m","all",1021_000)
	if !ok || got.T!=1000_000 || got.At!=1020_000 || got.Price!=103 { t.Fatalf("preview=%+v ok=%v",got,ok) }
	for _,tc:=range []struct{symbol,interval,session string;now int64}{
		{"AAPL.US","1m","intraday",1021_000},
		{"MSFT.US","1m","all",1021_000},
		{"AAPL.US","5m","all",1021_000},
		{"AAPL.US","1m","all",1200_000},
	} {
		if _,ok:=p.forChart(tc.symbol,tc.interval,tc.session,tc.now);ok {t.Fatalf("accepted wrong/stale preview: %+v",tc)}
	}
}
