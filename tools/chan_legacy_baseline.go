// Offline M0 Legacy baseline sampler. Run from the pinned work module.
// No production code, no market API, no performance gate claim.
package main

import (
	"candle/chanlun"
	"candle/market"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"runtime"
	"sort"
	"time"
)

const pin = "d88d74942de5704be2d5eee567616aea5dd2547e"
const nBars, warmup, measured, sessions = 2400, 100, 1000, 3

type sample struct {
	Dataset string
	InputSHA256 string
	Old bool
	Session int
	Pens, Segments, PenZones, SegmentZones int
	ResultSHA256 string
	SamplesNS []int64
	P50NS, P95NS, P99NS, MaxNS int64
	MeanNS, StdDevNS float64
}
type dataset struct {
	Name, InputSHA256 string
	Bars []market.Bar
}
func triangle(i, period int) int {
	p := i % period
	if p > period/2 { p = period-p }
	return p
}
func fixture(name string) []market.Bar {
	bars := make([]market.Bar, nBars)
	for i := range bars {
		var cents, width int
		switch name {
		case "trend":
			cents = 10000+2*i+triangle(i, 32)*25+triangle(i, 180)*20
			width = 14
		case "dense_consolidation":
			cents = 20000+triangle(i, 24)*36+triangle(i, 112)*11
			width = 12
		case "inclusion_alternation":
			cents = 18000+triangle(i, 44)*32+triangle(i, 220)*8
			width = 20
			if i%4 == 1 { cents -= 20; width = 75 }
			if i%4 == 2 { cents -= 20; width = 8 }
			if i >= nBars-4 { cents += (i-(nBars-4))*40 }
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
func hash(v any) string {
	b,err:=json.Marshal(v)
	if err!=nil { panic(err) }
	return fmt.Sprintf("%x",sha256.Sum256(b))
}
type result struct { Chart chanlun.Chart; Bias chanlun.Bias }
func analyze(bars []market.Bar, old bool) result {
	ch:=chanlun.Analyze(bars,old)
	return result{ch,chanlun.Assess(bars,ch)}
}
func stats(s *sample) {
	a:=append([]int64(nil),s.SamplesNS...)
	sort.Slice(a,func(i,j int)bool{return a[i]<a[j]})
	s.P50NS,s.P95NS,s.P99NS,s.MaxNS=a[499],a[949],a[989],a[999]
	for _,v:=range a {s.MeanNS+=float64(v)}
	s.MeanNS/=float64(len(a))
	for _,v:=range a { d:=float64(v)-s.MeanNS;s.StdDevNS+=d*d }
	s.StdDevNS=math.Sqrt(s.StdDevNS/float64(len(a)))
}
func main(){
	if len(os.Args)!=2 {panic("usage: go run /path/to/tools/chan_legacy_baseline.go output.json")}
	b,err:=exec.Command("git","rev-parse","HEAD").Output()
	if err!=nil||string(b)!=pin+"\n" {panic("run in exact pinned baseline checkout")}
	d,err:=exec.Command("git","status","--porcelain","--untracked-files=no").Output()
	if err!=nil||len(d)!=0 {panic("tracked baseline checkout is dirty")}
	var data []dataset
	var all []sample
	for _,name:=range []string{"trend","dense_consolidation","inclusion_alternation"}{
		bars:=fixture(name)
		f:=dataset{name,hash(bars),bars}
		data=append(data,f)
		for _,old:=range []bool{false,true}{
			want:=analyze(bars,old)
			if len(want.Chart.Pens)==0 {panic("degenerate dataset: "+name)}
			expected:=hash(want)
			for run:=1;run<=sessions;run++{
				s:=sample{Dataset:name,InputSHA256:f.InputSHA256,Old:old,Session:run,
					Pens:len(want.Chart.Pens),Segments:len(want.Chart.Segments),
					PenZones:len(want.Chart.PenZones),SegmentZones:len(want.Chart.SegmentZones),
					ResultSHA256:expected,SamplesNS:make([]int64,0,measured)}
				for i:=0;i<warmup;i++{if hash(analyze(bars,old))!=expected{panic("warmup changed result")}}
				for i:=0;i<measured;i++{
					start:=time.Now()
					got:=analyze(bars,old)
					ns:=time.Since(start).Nanoseconds()
					s.SamplesNS=append(s.SamplesNS,ns)
					if hash(got)!=expected{panic("nondeterministic result")}
				}
				stats(&s)
				all=append(all,s)
				fmt.Printf("Legacy %s old=%t session=%d pens=%d segments=%d n=%d p95_ns=%d\n",name,old,run,s.Pens,s.Segments,len(s.SamplesNS),s.P95NS)
			}
			if hash(bars)!=f.InputSHA256{panic("input mutated")}
		}
	}
	cpu,_:=exec.Command("uname","-a").Output()
	cpuInfo,_:=os.ReadFile("/proc/cpuinfo")
	report:=map[string]any{"baseline":pin,"algorithm":"Analyze + Assess","purpose":"M0 baseline only, not G9","synthetic":true,"interval":"1m","session":"synthetic","go":runtime.Version(),"os":runtime.GOOS,"arch":runtime.GOARCH,"gomaxprocs":runtime.GOMAXPROCS(0),"numCPU":runtime.NumCPU(),"uname":string(cpu),"cpuinfo":string(cpuInfo),"GOGC":os.Getenv("GOGC"),"GOMEMLIMIT":os.Getenv("GOMEMLIMIT"),"GOFLAGS":os.Getenv("GOFLAGS"),"bars":nBars,"warmup":warmup,"measured":measured,"sessions":sessions,"datasets":data,"results":all}
	raw,err:=json.MarshalIndent(report,"","  ")
	if err!=nil{panic(err)}
	if err=os.WriteFile(os.Args[1],append(raw,'\n'),0644);err!=nil{panic(err)}
	fmt.Printf("Recorded %d sessions, %d raw timed samples\n",len(all),len(all)*measured)
}
