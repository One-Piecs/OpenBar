package chanlun

import (
	"encoding/json"
	"math"
	"os"
	"os/exec"
	"runtime"
	"runtime/debug"
	"sort"
	"strings"
	"testing"
	"time"

	"candle/market"
)

// Frozen BENCHMARK.md protocol. No environment knobs may reduce the
// input count, sessions or measured/warmup samples for this test.
const advancedP95Sessions=3
const advancedP95Warmup=100
const advancedP95Samples=1000
const advancedP95LimitNS int64=5000000

type advancedP95Stats struct{
	P50NS,P95NS,P99NS,MaxNS int64
	MeanNS,StdDevNS float64
}

func advancedP95Summarize(raw []int64)advancedP95Stats{
	if len(raw)!=advancedP95Samples{panic("wrong P95 sample count")}
	sorted:=append([]int64(nil),raw...)
	sort.Slice(sorted,func(i,j int)bool{return sorted[i]<sorted[j]})
	s:=advancedP95Stats{P50NS:sorted[499],P95NS:sorted[949],P99NS:sorted[989],MaxNS:sorted[999]}
	for _,v:=range raw{s.MeanNS+=float64(v)}
	s.MeanNS/=float64(len(raw))
	for _,v:=range raw{d:=float64(v)-s.MeanNS;s.StdDevNS+=d*d}
	s.StdDevNS=math.Sqrt(s.StdDevNS/float64(len(raw)))
	return s
}
func advancedP95Pass(s advancedP95Stats)bool{return s.P95NS<advancedP95LimitNS}

type advancedP95Session struct{
	Dataset,InputSHA256,ResultSHA256 string
	Config AdvancedConfig
	Identity AlgorithmIdentity
	Session int
	Pens,Segments,Zones,Confirmed,Candidates int
	Diagnostic string
	SamplesNS []int64
	Stats advancedP95Stats
	Pass bool
}

type advancedP95Fixture struct{
	Name,InputSHA256,Source,Interval,Session string
	FirstOpen,LastOpen,LastAvailable int64
	Bars int
}
type advancedP95Report struct{
	SchemaVersion int
	Commit,AlgorithmVersion,StartedUTC,CompletedUTC string
	Go,OS,Arch,Machine,OSVersion,CPU,HostNotes,BuildInfo string
	GOMAXPROCS,NumCPU int
	GOGC,GOMEMLIMIT,GOFLAGS,GOEXPERIMENT,GODEBUG string
	Bars,Warmup,Measured,Sessions,ExpectedCombinations int
	LimitNS int64
	Fixtures []advancedP95Fixture
	Results []advancedP95Session
	Complete bool
	FailedSessions,FailedCombinations int
}

func advancedP95Command(name string,args ...string)string{
	b,e:=exec.Command(name,args...).CombinedOutput()
	if e!=nil{return ""}
	return strings.TrimSpace(string(b))
}

// No output hashing is timed. Full production call, including all
// validation, proof, result allocation and input fingerprint, is timed.
var advancedP95Sink AdvancedResult

func advancedP95Measure(t *testing.T,b []market.Bar,a []int64,cfg AdvancedConfig,want string)(AdvancedResult,int64){
	t.Helper()
	start:=time.Now()
	got,e:=AnalyzeAdvanced(b,a,cfg)
	elapsed:=time.Since(start).Nanoseconds()
	if e!=nil{t.Fatal(e)}
	if stableAdvancedHash(got)!=want{t.Fatal("non-deterministic full result")}
	advancedP95Sink=got
	return got,elapsed
}
func advancedP95Save(t *testing.T,path string,r advancedP95Report){
	t.Helper()
	raw,e:=json.MarshalIndent(r,"","  ");if e!=nil{t.Fatal(e)}
	// Persist completed sessions even when a later session fails or
	// the run is interrupted. Partial output is explicitly not PASS.
	if e=os.WriteFile(path,append(raw,'\n'),0644);e!=nil{t.Fatal(e)}
}

// Normal CI exercises the exact statistic boundary and real measurement
// path without pretending that one observation is the G9 protocol.
func TestChanAdvancedP95Harness(t *testing.T){
	raw:=make([]int64,advancedP95Samples)
	for i:=range raw{raw[i]=int64(advancedP95Samples-i)}
	got:=advancedP95Summarize(raw)
	if got.P50NS!=500||got.P95NS!=950||got.P99NS!=990||got.MaxNS!=1000||got.MeanNS!=500.5||
		math.Abs(got.StdDevNS-math.Sqrt((1000.0*1000-1)/12))>1e-9||raw[0]!=1000{t.Fatalf("incorrect nearest-rank statistics %+v",got)}
	if advancedP95Pass(advancedP95Stats{P95NS:5000000})||!advancedP95Pass(advancedP95Stats{P95NS:4999999}){t.Fatal("P95 must be strictly < 5ms")}
	b:=m2BenchFixture("dense_consolidation")
	a:=make([]int64,len(b));for i,x:=range b{a[i]=x.T+60000}
	cfg:=DefaultAdvancedConfig()
	want,e:=AnalyzeAdvanced(b,a,cfg);if e!=nil{t.Fatal(e)}
	if len(b)!=2400||len(want.BSPs)==0||want.Diagnostic!=""{t.Fatal("non-vacuous full-coverage fixture required")}
	before:=stableAdvancedHash(b)
	r,elapsed:=advancedP95Measure(t,b,a,cfg,stableAdvancedHash(want))
	if elapsed<=0||len(r.BSPs)!=len(want.BSPs)||stableAdvancedHash(b)!=before{t.Fatal("invalid measurement")}
	t.Log("P95 harness smoke only; full G9 protocol NOT RUN")
}

// Dedicated run only. CHAN_ADVANCED_P95_REPORT must name the destination
// and CHAN_ADVANCED_P95_HOST_NOTES must record power/thermal/isolation.
// A Linux or Windows run is valid supplemental evidence, not the Mac
// primary G9 acceptance or application/replay/user validation.
func TestChanAdvancedP95(t *testing.T){
	path:=os.Getenv("CHAN_ADVANCED_P95_REPORT")
	if path==""{t.Skip("explicit dedicated G9 core run only")}
	notes:=strings.TrimSpace(os.Getenv("CHAN_ADVANCED_P95_HOST_NOTES"))
	if notes==""{t.Fatal("record machine, power, thermal and workload isolation in CHAN_ADVANCED_P95_HOST_NOTES")}
	if g:=os.Getenv("GOGC");g!=""&&g!="100"{t.Fatal("GC must be default/enabled")}
	if g:=os.Getenv("GOMEMLIMIT");g!=""&&g!="off"{t.Fatal("nondefault GOMEMLIMIT")}
	commit:=advancedP95Command("git","rev-parse","HEAD")
	if len(commit)!=40{t.Fatal("cannot verify candidate commit")}
	dirty,e:=exec.Command("git","status","--porcelain","--untracked-files=no").Output()
	if e!=nil||len(dirty)!=0{t.Fatal("tracked checkout must be clean")}
	r:=advancedP95Report{SchemaVersion:1,Commit:commit,AlgorithmVersion:AdvancedAlgorithmVersion,
		StartedUTC:time.Now().UTC().Format(time.RFC3339Nano),Go:runtime.Version(),OS:runtime.GOOS,Arch:runtime.GOARCH,
		HostNotes:notes,GOMAXPROCS:runtime.GOMAXPROCS(0),NumCPU:runtime.NumCPU(),GOGC:os.Getenv("GOGC"),
		GOMEMLIMIT:os.Getenv("GOMEMLIMIT"),GOFLAGS:os.Getenv("GOFLAGS"),GOEXPERIMENT:os.Getenv("GOEXPERIMENT"),GODEBUG:os.Getenv("GODEBUG"),
		Bars:m2BenchBars,Warmup:advancedP95Warmup,Measured:advancedP95Samples,Sessions:advancedP95Sessions,ExpectedCombinations:48,LimitNS:advancedP95LimitNS}
	if info,ok:=debug.ReadBuildInfo();ok{r.BuildInfo=info.String()}
	switch runtime.GOOS{
	case "darwin":
		r.CPU=advancedP95Command("sysctl","-n","machdep.cpu.brand_string")
		r.Machine=advancedP95Command("sysctl","-n","hw.model")
		r.OSVersion=advancedP95Command("sw_vers")
	case "linux":
		if b,e:=os.ReadFile("/proc/cpuinfo");e==nil{r.CPU=string(b)}
		r.OSVersion=advancedP95Command("uname","-a")
	case "windows":
		r.CPU=os.Getenv("PROCESSOR_IDENTIFIER")
		r.OSVersion=advancedP95Command("cmd","/c","ver")
	}
	advancedP95Save(t,path,r)
	combinations:=0
	for _,name:=range []string{"trend","dense_consolidation","inclusion_alternation"}{
		b:=m2BenchFixture(name)
		a:=make([]int64,len(b));for i,x:=range b{a[i]=x.T+60000}
		if len(b)!=2400{t.Fatal("wrong fixture length")}
		input:=stableAdvancedHash(b)
		availability:=stableAdvancedHash(a)
		r.Fixtures=append(r.Fixtures,advancedP95Fixture{Name:name,InputSHA256:input,Source:"deterministic synthetic frozen M0 generator",
			Interval:"1m",Session:"synthetic",FirstOpen:b[0].T,LastOpen:b[len(b)-1].T,LastAvailable:a[len(a)-1],Bars:len(b)})
		for _,old:=range []bool{false,true}{
			for _,mode:=range []string{ZoneNormal,ZoneOverSeg}{
				for _,metric:=range []string{MomentumDirectionalArea,MomentumPeak,MomentumFullArea,MomentumSlope}{
					cfg:=DefaultAdvancedConfig();cfg.Old=old;cfg.ZoneMode=mode;cfg.Momentum=metric
					want,e:=AnalyzeAdvanced(b,a,cfg);if e!=nil{t.Fatal(e)}
					if len(want.Chart.Pens)==0||len(want.Chart.Segments)==0||want.Diagnostic=="historical_probe_budget"{t.Fatal("degenerate or capped core")}
					expected:=stableAdvancedHash(want)
					fail:=false
					for session:=1;session<=advancedP95Sessions;session++{
						s:=advancedP95Session{Dataset:name,InputSHA256:input,ResultSHA256:expected,Config:cfg,Identity:want.Identity,
							Session:session,Pens:len(want.Chart.Pens),Segments:len(want.Chart.Segments),Zones:len(want.Zones),Diagnostic:want.Diagnostic,
							SamplesNS:make([]int64,0,advancedP95Samples)}
						for _,p:=range want.BSPs{if p.Status=="confirmed"{s.Confirmed++}else{s.Candidates++}}
						for i:=0;i<advancedP95Warmup;i++{advancedP95Measure(t,b,a,cfg,expected)}
						for i:=0;i<advancedP95Samples;i++{
							_,ns:=advancedP95Measure(t,b,a,cfg,expected)
							if ns<=0{t.Fatal("invalid timer sample")}
							s.SamplesNS=append(s.SamplesNS,ns)
						}
						s.Stats=advancedP95Summarize(s.SamplesNS);s.Pass=advancedP95Pass(s.Stats)
						if !s.Pass{r.FailedSessions++;fail=true}
						r.Results=append(r.Results,s)
						advancedP95Save(t,path,r)
						t.Logf("G9 CORE %s old=%t mode=%s metric=%s session=%d p95_ns=%d pass=%t",name,old,mode,metric,session,s.Stats.P95NS,s.Pass)
					}
					if fail{r.FailedCombinations++}
					combinations++
				}
			}
		}
		if stableAdvancedHash(b)!=input||stableAdvancedHash(a)!=availability{t.Fatal("fixture mutated")}
	}
	if combinations!=48||len(r.Results)!=144{t.Fatal("incomplete measurement")}
	r.Complete=true;r.CompletedUTC=time.Now().UTC().Format(time.RFC3339Nano)
	advancedP95Save(t,path,r)
	t.Logf("G9 CORE sessions=%d measured=%d warmup=%d failed_sessions=%d failed_combinations=%d",len(r.Results),len(r.Results)*advancedP95Samples,len(r.Results)*advancedP95Warmup,r.FailedSessions,r.FailedCombinations)
	if r.FailedSessions!=0{t.Errorf("core P95 hard gate FAIL: %d/144 sessions, %d/48 combinations",r.FailedSessions,r.FailedCombinations)}
}
