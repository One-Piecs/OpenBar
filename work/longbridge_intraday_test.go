package main

import (
 "context"
 "testing"
 "candle/market"
)

type intradayChartProbe struct {
 market.ChartFeed
 interval string
 vendor bool
}

func (p *intradayChartProbe) UseVendorOHLCV(sym, iv string) bool {
 p.interval = iv
 return true
}
func (p *intradayChartProbe) WithChartVendorOHLCV(v bool) market.ChartFeed {
 p.vendor = v
 return p
}
func (p *intradayChartProbe) ChartSeed(ctx context.Context, sym, iv string) ([]market.Bar, market.ChartSource, error) {
 p.interval = iv
 return []market.Bar{{T: 1}}, market.ChartHub, nil
}
func (p *intradayChartProbe) ChartKlinesAt(ctx context.Context, sym, iv string, end int64, limit int, source market.ChartSource) ([]market.Bar, error) {
 p.interval = iv
 return []market.Bar{{T: end}}, nil
}
func TestLongbridgeIntradayRetainsChartFeed(t *testing.T) {
 p := &intradayChartProbe{}
 f, ok := intradayFeedOf(p, intradayKey).(market.ChartFeed)
 if !ok { t.Fatal("intraday lost chart capability") }
 if !f.UseVendorOHLCV("US:AAPL", intradayKey) || p.interval != "1m" { t.Fatalf("vendor interval=%q",p.interval) }
 f = f.WithChartVendorOHLCV(true)
 if !p.vendor { t.Fatal("vendor mode lost") }
 rows, src, err := f.ChartSeed(context.Background(), "US:AAPL", intradayKey)
 if err != nil || len(rows)!=1 || src!=market.ChartHub || p.interval!="1m" { t.Fatalf("seed %v %v %v %q",rows,src,err,p.interval) }
 rows, err = f.ChartKlinesAt(context.Background(), "US:AAPL", intradayKey, 42, 10, market.ChartHub)
 if err!=nil || len(rows)!=1 || rows[0].T!=42 || p.interval!="1m" { t.Fatalf("history %v %v %q",rows,err,p.interval) }
}
