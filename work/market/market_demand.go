package market

import (
 "context"
 "encoding/json"
 "fmt"
 "net/url"
 "os"
 "strconv"
 "sync/atomic"
)

// Fixed, redacted producer attribution. No IDs, URLs, prices or payloads.
type DemandReason uint8
const (
 DemandUnknown DemandReason = iota
 DemandChartSeed
 DemandResume
 DemandRepair
 DemandReconnect
 DemandSourceSwitch
 DemandDisjoint
 DemandRecovery
 DemandAnchor
 DemandPeriodic
 DemandPreview
 DemandPreviewEscalation
 DemandPendingSeed
 DemandScroll
 DemandChan
 DemandWave
 DemandCompare
 demandReasonLimit
)
var demandNames=[demandReasonLimit]string{"unknown","chartSeed","resume","repair","reconnect","sourceSwitch","disjoint","recovery","anchor","periodic","preview","previewEscalation","pendingSeed","scroll","chan","wave","compare"}
const (
 demandNormal= iota
 demandFresh
 demandHistory
 demandClassLimit
)
var demandClassNames=[demandClassLimit]string{"normalLatest","freshLatest","history"}
type demandContextKey struct{}
type demandHTTP struct {
 Attempts uint64 `json:"attempts"`
 RequestedRows uint64 `json:"requestedRows"`
 Count1000 uint64 `json:"count1000"`
}
type demandHTTPCount struct{ attempts,rows,large atomic.Uint64 }
type demandCounters struct {
 resumeSuppressed atomic.Uint64
 resumeWindowEvents,resumeWindowPaired,resumeEvaluated,resumeCandidates atomic.Uint64
 intents,queued,coalesced [demandReasonLimit]atomic.Uint64
 http [demandReasonLimit][demandClassLimit]demandHTTPCount
}
var demandOutput=os.Getenv("OPENBAR_MARKET_DEMAND_FILE")
var demandStats demandCounters
func demandReason(r DemandReason) DemandReason {
 if r>=demandReasonLimit{return DemandUnknown};return r
}
func WithDemandReason(ctx context.Context,r DemandReason)context.Context{
 if demandOutput==""{return ctx}
 r=demandReason(r)
 demandStats.intents[r].Add(1)
 return context.WithValue(ctx,demandContextKey{},r)
}
// Record the existing mailbox's outcome, not a unique cause of its next dispatch.
func NoteDemandRecovery(r DemandReason,queued bool){
 if demandOutput==""{return}
 r=demandReason(r)
 if queued{demandStats.queued[r].Add(1)}else{demandStats.coalesced[r].Add(1)}
}
// Window counters count callbacks delivered to the model, not native
// background episodes. Evaluated/candidates count paired Hub feed admissions.
func NoteDemandResumeWindow(paired bool){
 if demandOutput==""{return}
 demandStats.resumeWindowEvents.Add(1)
 if paired{demandStats.resumeWindowPaired.Add(1)}
}
func NoteDemandResumeEvaluated(){
 if demandOutput!=""{demandStats.resumeEvaluated.Add(1)}
}
func NoteDemandResumeCandidate(){
 if demandOutput!=""{demandStats.resumeCandidates.Add(1)}
}
// Count only actual experimental skips; no inferred savings.
func NoteDemandResumeSuppressed(){
 if demandOutput!=""{demandStats.resumeSuppressed.Add(1)}
}
func countMarketDemandHTTP(ctx context.Context,path string,q url.Values){
 if demandOutput==""{return}
 demandStats.countHTTP(ctx,path,q)
}
func(d *demandCounters)countHTTP(ctx context.Context,path string,q url.Values){
 class:=demandNormal
 switch path{
 case "/v1/kline":if q.Get("fresh")=="1"{class=demandFresh}
 case "/v1/kline/history":class=demandHistory
 default:return
 }
 r,_:=ctx.Value(demandContextKey{}).(DemandReason)
 c:=&d.http[demandReason(r)][class]
 c.attempts.Add(1)
 if n,err:=strconv.Atoi(q.Get("count"));err==nil&&n>0&&n<=1000{
  c.rows.Add(uint64(n))
  if n==1000{c.large.Add(1)}
 }
}
type demandRow struct{
 Intents uint64 `json:"intents"`
 RecoveryQueued uint64 `json:"recoveryQueued"`
 RecoveryCoalesced uint64 `json:"recoveryCoalesced"`
 HTTP map[string]demandHTTP `json:"http"`
}
func(d *demandCounters)snapshot()map[string]demandRow{
 out:=make(map[string]demandRow,demandReasonLimit)
 for i,name:=range demandNames{
  row:=demandRow{Intents:d.intents[i].Load(),RecoveryQueued:d.queued[i].Load(),RecoveryCoalesced:d.coalesced[i].Load(),HTTP:make(map[string]demandHTTP,demandClassLimit)}
  for j,class:=range demandClassNames{
   c:=&d.http[i][j]
   row.HTTP[class]=demandHTTP{Attempts:c.attempts.Load(),RequestedRows:c.rows.Load(),Count1000:c.large.Load()}
  }
  out[name]=row
 }
 return out
}
// Write only on normal main return. No background worker or market request.
// A snapshot is not an atomic multi-counter cut if callers are still active.
func WriteDemandReport(){
 if demandOutput==""{return}
 f,err:=os.OpenFile(demandOutput,os.O_CREATE|os.O_EXCL|os.O_WRONLY,0600)
 if err!=nil{fmt.Fprintln(os.Stderr,"OpenBar demand report: cannot create new file");return}
 defer f.Close()
 if err:=json.NewEncoder(f).Encode(struct{
  Schema string `json:"schema"`
  Reasons map[string]demandRow `json:"reasons"`
  ResumeSuppressed uint64 `json:"resumeSuppressed"`
  ResumeWindowEvents uint64 `json:"resumeWindowEvents"`
  ResumeWindowPaired uint64 `json:"resumeWindowPaired"`
  ResumeEvaluated uint64 `json:"resumeEvaluated"`
  ResumeCandidates uint64 `json:"resumeCandidates"`
 }{"openbar-producers/v1",demandStats.snapshot(),demandStats.resumeSuppressed.Load(),demandStats.resumeWindowEvents.Load(),demandStats.resumeWindowPaired.Load(),demandStats.resumeEvaluated.Load(),demandStats.resumeCandidates.Load()});err!=nil{fmt.Fprintln(os.Stderr,"OpenBar demand report: write failed")}
}
