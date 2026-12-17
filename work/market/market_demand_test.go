package market

import(
 "context"
 "encoding/json"
 "net/url"
 "strings"
 "sync"
 "testing"
)

func TestMarketDemandFixedCounters(t *testing.T){
 var d demandCounters
 ctx:=context.WithValue(t.Context(),demandContextKey{},DemandChartSeed)
 q:=url.Values{"symbol":{"PRIVATE_SYMBOL"},"count":{"1000"},"fresh":{"1"}}
 var wg sync.WaitGroup
 for range 20{
  wg.Add(1)
  go func(){defer wg.Done();d.countHTTP(ctx,"/v1/kline",q);d.countHTTP(ctx,"/v1/kline/history",q)}()
 }
 wg.Wait()
 d.countHTTP(t.Context(),"/v1/meta",q)
 d.countHTTP(context.WithValue(t.Context(),demandContextKey{},DemandReason(255)),"/v1/kline",url.Values{"count":{"5"}})
 s:=d.snapshot()
 if len(s)!=int(demandReasonLimit)||s["chartSeed"].HTTP["freshLatest"]!=(demandHTTP{20,20000,20})||s["chartSeed"].HTTP["history"]!=(demandHTTP{20,20000,20})||s["unknown"].HTTP["normalLatest"]!=(demandHTTP{1,5,0}){t.Fatal(s)}
 b,err:=json.Marshal(s)
 if err!=nil||strings.Contains(string(b),"PRIVATE_SYMBOL"){t.Fatal("unexpected report payload",err)}
}
func TestMarketDemandDisabledContextIdentity(t *testing.T){
 if demandOutput!=""{t.Skip("operator diagnostic enabled")}
 ctx:=t.Context()
 if WithDemandReason(ctx,DemandChartSeed)!=ctx{t.Fatal("disabled context changed")}
}
