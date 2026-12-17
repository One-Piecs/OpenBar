package market

import(
 "context"
 "encoding/json"
 "net/url"
 "net/http"
 "net/http/httptest"
 "os"
 "os/exec"
 "path/filepath"
 "strings"
 "sync"
 "sync/atomic"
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


// A fresh subprocess evaluates the actual opt-in environment at package init.
// It exercises real client.Do calls and the production exclusive report writer,
// without mutating globals shared with other market tests.
func TestMarketDemandEnabledReport(t *testing.T){
 if os.Getenv("OPENBAR_DEMAND_TEST_CHILD")=="1"{
  if demandOutput==""{t.Fatal("diagnostic not enabled")}
  var calls atomic.Int32
  srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
   if r.Header.Get("Authorization")!="Bearer PRIVATE_TOKEN"{t.Error("request authorization changed")}
   if r.URL.Query().Get("symbol")!="PRIVATE_SYMBOL"{t.Error("query changed")}
   calls.Add(1)
   if r.URL.Path=="/v1/kline/history"{w.WriteHeader(http.StatusBadGateway);return}
   _,_ = w.Write([]byte("{}"))
  }))
  defer srv.Close()
  h:=Longbridge{HTTP:srv.Client()}
  ctx:=WithDemandReason(t.Context(),DemandChartSeed)
  q:=url.Values{"symbol":{"PRIVATE_SYMBOL"},"fresh":{"1"},"count":{"1000"}}
  var out map[string]any
  if err:=h.getOnce(ctx,srv.URL,"PRIVATE_TOKEN","/v1/kline",q,&out);err!=nil{t.Fatal(err)}
  q.Del("fresh")
  if err:=h.getOnce(ctx,srv.URL,"PRIVATE_TOKEN","/v1/kline/history",q,&out);err==nil{t.Fatal("expected HTTP error")}
  if err:=h.getOnce(t.Context(),srv.URL,"PRIVATE_TOKEN","/v1/kline",q,&out);err!=nil{t.Fatal(err)}
  if err:=h.getOnce(ctx,srv.URL,"PRIVATE_TOKEN","/v1/meta",q,&out);err!=nil{t.Fatal(err)}
  if calls.Load()!=4{t.Fatal("unexpected request count",calls.Load())}
  NoteDemandRecovery(DemandResume,true)
  NoteDemandRecovery(DemandRepair,false)
  NoteDemandResumeWindow(true)
  NoteDemandResumeWindow(false)
  NoteDemandResumeEvaluated()
  NoteDemandResumeCandidate()
  WriteDemandReport()
  before,err:=os.ReadFile(demandOutput)
  if err!=nil{t.Fatal(err)}
  NoteDemandRecovery(DemandResume,true)
  WriteDemandReport()
  after,err:=os.ReadFile(demandOutput)
  if err!=nil||string(before)!=string(after){t.Fatal("existing report overwritten",err)}
  return
 }
 path:=filepath.Join(t.TempDir(),"demand.json")
 cmd:=exec.Command(os.Args[0],"-test.run=^TestMarketDemandEnabledReport$","-test.count=1")
 cmd.Env=append(os.Environ(),"OPENBAR_DEMAND_TEST_CHILD=1","OPENBAR_MARKET_DEMAND_FILE="+path)
 if b,err:=cmd.CombinedOutput();err!=nil{t.Fatalf("child: %v %s",err,b)}
 b,err:=os.ReadFile(path)
 if err!=nil{t.Fatal(err)}
 var report struct{
  Schema string `json:"schema"`
  Reasons map[string]demandRow `json:"reasons"`
  ResumeWindowEvents uint64 `json:"resumeWindowEvents"`
  ResumeWindowPaired uint64 `json:"resumeWindowPaired"`
  ResumeEvaluated uint64 `json:"resumeEvaluated"`
  ResumeCandidates uint64 `json:"resumeCandidates"`
  ResumeSuppressed uint64 `json:"resumeSuppressed"`
 }
 if err=json.Unmarshal(b,&report);err!=nil{t.Fatal(err)}
 s:=report.Reasons
 if report.Schema!="openbar-producers/v1"||len(s)!=int(demandReasonLimit)||s["chartSeed"].Intents!=1||
  s["chartSeed"].HTTP["freshLatest"]!=(demandHTTP{1,1000,1})||
  s["chartSeed"].HTTP["history"]!=(demandHTTP{1,1000,1})||
  s["unknown"].HTTP["normalLatest"]!=(demandHTTP{1,1000,1})||
  s["resume"].RecoveryQueued!=1||s["repair"].RecoveryCoalesced!=1||
  report.ResumeWindowEvents!=2||report.ResumeWindowPaired!=1||report.ResumeEvaluated!=1||report.ResumeCandidates!=1||report.ResumeSuppressed!=0{t.Fatal(report)}
 for _,secret:=range []string{"PRIVATE_SYMBOL","PRIVATE_TOKEN","127.0.0.1","http://"}{
  if strings.Contains(string(b),secret){t.Fatal("report contains private payload")}
 }
}
