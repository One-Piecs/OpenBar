package chanlun

import (
	"encoding/json"
	"os"
	"runtime"
	"sort"
	"testing"
	"time"

	"candle/market"
)

const m2BenchBars=2400

// Identical frozen synthetic data generator to tools/chan_legacy_baseline.go.
// M2 preliminary sampling only, not the M4/G9 3x1000 protocol.
func m2BenchTriangle(i, period int) int {
	p := i % period
	if p > period/2 { p = period-p }
	return p
}
func m2BenchFixture(name string) []market.Bar {
	bars := make([]market.Bar, m2BenchBars)
	for i := range bars {
		var cents, width int
		switch name {
		case "trend":
			cents = 10000+2*i+m2BenchTriangle(i, 32)*25+m2BenchTriangle(i, 180)*20
			width = 14
		case "dense_consolidation":
			cents = 20000+m2BenchTriangle(i, 24)*36+m2BenchTriangle(i, 112)*11
			width = 12
		case "inclusion_alternation":
			cents = 18000+m2BenchTriangle(i, 44)*32+m2BenchTriangle(i, 220)*8
			width = 20
			if i%4 == 1 { cents -= 20; width = 75 }
			if i%4 == 2 { cents -= 20; width = 8 }
			if i >= m2BenchBars-4 { cents += (i-(m2BenchBars-4))*40 }
		default:
			panic("unknown dataset")
		}
		c := float64(cents)/100
		o := c
		if i%2 == 0 { o -= 0.03 } else { o += 0.03 }
		w := float64(width)/100
		bars[i] = market.Bar{T:1704067200000+int64(i)*60000,O:o,H:max(o,c)+w,L:min(o,c)-w,C:c,V:float64(1000+i%31)}
	}
	return bars
}

func TestChanAdvancedPreliminaryFullCore(t *testing.T){
	path:=os.Getenv("CHAN_ADVANCED_PRELIM_REPORT")
	if path==""{t.Skip("preliminary M2 measurement is opt-in")}
	type sample struct{
		Dataset,InputSHA256,ResultSHA256,CappedResultSHA256 string
		Config AdvancedConfig
		SamplesNS []int64
		P95NS,MaxNS int64
		Pens,Segments,Zones,Confirmed,Candidates int
		CappedConfirmed,RestoredConfirmed,Probes int
		Diagnostic string
	}
	var results []sample
	for _,name:=range []string{"trend","dense_consolidation","inclusion_alternation"}{
		b:=m2BenchFixture(name)
		a:=make([]int64,len(b));for i,x:=range b{a[i]=x.T+60000}
		input:=stableAdvancedHash(b)
		for _,old:=range []bool{false,true}{
			for _,mode:=range []string{ZoneNormal,ZoneOverSeg}{
				for _,metric:=range []string{MomentumDirectionalArea,MomentumPeak,MomentumFullArea,MomentumSlope}{
					cfg:=DefaultAdvancedConfig();cfg.Old=old;cfg.ZoneMode=mode;cfg.Momentum=metric
					want,e:=AnalyzeAdvanced(b,a,cfg);if e!=nil{t.Fatal(e)}
					probes:=0
					tracked,e:=analyzeAdvancedWithLimit(b,a,cfg,len(b),&probes)
					if e!=nil||stableAdvancedHash(tracked)!=stableAdvancedHash(want){t.Fatal("tracked result mismatch")}
					capped,e:=analyzeAdvancedWithLimit(b,a,cfg,advancedHistoricalProbeLimit,nil);if e!=nil{t.Fatal(e)}
					if len(want.Chart.Pens)==0||len(want.Chart.Segments)==0{t.Fatal("degenerate benchmark")}
					s:=sample{Dataset:name,InputSHA256:input,ResultSHA256:stableAdvancedHash(want),Config:cfg,
						Pens:len(want.Chart.Pens),Segments:len(want.Chart.Segments),Zones:len(want.Zones),Diagnostic:want.Diagnostic}
					s.CappedResultSHA256=stableAdvancedHash(capped);s.Probes=probes
					// New output may restore coverage; unchanged core and
					// existing exact confirmations must be byte identical.
					x,y:=want,capped;x.BSPs=nil;y.BSPs=nil;x.Diagnostic="";y.Diagnostic=""
					if stableAdvancedHash(x)!=stableAdvancedHash(y){t.Fatal("coverage change altered non-BSP core")}
					current:=map[string]BSP{}
					for _,p:=range want.BSPs{
						m2ValidateBSP(t,p,len(b),a)
						current[m2EvidenceKey(p)]=p
						if p.Status=="confirmed"{s.Confirmed++}else{s.Candidates++}
					}
					for _,p:=range capped.BSPs{
						q,ok:=current[m2EvidenceKey(p)]
						if p.Status=="confirmed"{
							s.CappedConfirmed++
							if !ok||stableAdvancedHash(p)!=stableAdvancedHash(q){t.Fatal("lost or changed prior confirmed point")}
						}else if !ok{t.Fatal("lost prior eligibility")}
					}
					s.RestoredConfirmed=s.Confirmed-s.CappedConfirmed
					if want.Diagnostic=="historical_probe_budget"||s.RestoredConfirmed<0||probes>=len(b){t.Fatal("incomplete target schedule")}
					if capped.Diagnostic!="historical_probe_budget"&&s.ResultSHA256!=s.CappedResultSHA256{t.Fatal("changed uncapped baseline")}
					for i:=0;i<5;i++{r,e:=AnalyzeAdvanced(b,a,cfg);if e!=nil||stableAdvancedHash(r)!=s.ResultSHA256{t.Fatal("warmup mismatch")}}
					for i:=0;i<20;i++{
						start:=time.Now()
						r,e:=AnalyzeAdvanced(b,a,cfg)
						ns:=time.Since(start).Nanoseconds()
						s.SamplesNS=append(s.SamplesNS,ns)
						if e!=nil||stableAdvancedHash(r)!=s.ResultSHA256{t.Fatal("nondeterministic result")}
					}
					sorted:=append([]int64(nil),s.SamplesNS...)
					sort.Slice(sorted,func(i,j int)bool{return sorted[i]<sorted[j]})
					s.P95NS,s.MaxNS=sorted[18],sorted[19]
					t.Logf("M2 PRELIM %s old=%t mode=%s metric=%s p95_ns=%d max_ns=%d points=%d/%d restored=%d requested_probes=%d diagnostic=%q",name,old,mode,metric,s.P95NS,s.MaxNS,s.Confirmed,s.Candidates,s.RestoredConfirmed,s.Probes,s.Diagnostic)
					results=append(results,s)
				}
			}
		}
		if stableAdvancedHash(b)!=input{t.Fatal("benchmark input mutated")}
	}
	if len(results)!=48{t.Fatal("missing combination")}
	raw,e:=json.MarshalIndent(map[string]any{"purpose":"M2 preliminary full-core only, NOT G9","bars":m2BenchBars,"warmup":5,"measured":20,"sessions":1,
		"go":runtime.Version(),"os":runtime.GOOS,"arch":runtime.GOARCH,"gomaxprocs":runtime.GOMAXPROCS(0),"GOGC":os.Getenv("GOGC"),"results":results},"","  ");if e!=nil{t.Fatal(e)}
	if e=os.WriteFile(path,raw,0644);e!=nil{t.Fatal(e)}
	t.Logf("M2 PRELIM combinations=%d timed=%d",len(results),len(results)*20)
}


// Separate diagnostic profiles. Do not mix CPU/memory profiling with the
// preliminary P95 samples. Consume the complete production result and
// compare deterministic fingerprint outside the timed benchmark loop.
var m2ProfileSink AdvancedResult

func m2ProfileFullCore(b *testing.B,name string,cfg AdvancedConfig){
	b.Helper()
	bars:=m2BenchFixture(name)
	at:=make([]int64,len(bars));for i,x:=range bars{at[i]=x.T+60000}
	input:=stableAdvancedHash(bars)
	want,e:=AnalyzeAdvanced(bars,at,cfg);if e!=nil{b.Fatal(e)}
	hash:=stableAdvancedHash(want)
	if len(want.Chart.Pens)==0||len(want.Chart.Segments)==0{b.Fatal("profile input lacks native structure")}
	// The frozen default trend/normal combination legitimately has no
	// advanced center. Only the dense hotspot must exercise BSP proofs.
	if name=="dense_consolidation"&&(len(want.Zones)==0||len(want.BSPs)==0){b.Fatal("dense profile lacks center/BSP work")}
	confirmed,candidates:=0,0
	for _,p:=range want.BSPs{if p.Status=="confirmed"{confirmed++}else{candidates++}}
	b.Logf("profile dataset=%s config=%+v input=%s result=%s pens=%d segments=%d zones=%d confirmed=%d candidates=%d diagnostic=%s",name,cfg,input,hash,len(want.Chart.Pens),len(want.Chart.Segments),len(want.Zones),confirmed,candidates,want.Diagnostic)
	b.ReportAllocs()
	b.ResetTimer()
	for i:=0;i<b.N;i++{
		got,e:=AnalyzeAdvanced(bars,at,cfg)
		if e!=nil{b.Fatal(e)}
		m2ProfileSink=got
	}
	b.StopTimer()
	if stableAdvancedHash(m2ProfileSink)!=hash||stableAdvancedHash(bars)!=input{b.Fatal("profile changed result or input")}
}

func BenchmarkChanAdvancedProfileDense(b *testing.B){
	cfg:=DefaultAdvancedConfig();cfg.Old=true;cfg.Momentum=MomentumSlope
	m2ProfileFullCore(b,"dense_consolidation",cfg)
}
func BenchmarkChanAdvancedProfileTrend(b *testing.B){
	m2ProfileFullCore(b,"trend",DefaultAdvancedConfig())
}
