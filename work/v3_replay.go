package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	"candle/market/v3feed"
	"candle/market"
	"candle/pine"
	"math"
	"reflect"
	"candle/research"
)

// Replay is a recomputation using the selected recorded observation boundary,
// not evidence that the geometry was calculated or published at that time.
// It never creates a CurrentResearchContext or enters the live pipeline.
type v3ReplayReport struct {
	Version int `json:"version"`
	Mode string `json:"mode"`
	JournalSHA256 string `json:"journal_sha256"`
	Sequence int `json:"sequence"`
	ObservedAt int64 `json:"observed_at"`
	Kind string `json:"kind"`
	RawDataset v3feed.Dataset `json:"raw_dataset"`
	Interval v3feed.Interval `json:"interval"`
	Cursor string `json:"cursor"`
	Generation uint64 `json:"generation"`
	NeedsResync bool `json:"needs_resync"`
	More bool `json:"more"`
	RawBarCount int `json:"raw_bar_count"`
	Status string `json:"status"`
	Build string `json:"build_sha256"`
	Config researchStructureConfig `json:"config"`
	Geometry *v3NativeReport `json:"geometry"`
	PineReplay *v3ReplayPine `json:"pine_replay"`
}

func replayV3Geometry(ctx context.Context,raw []byte,pin string,sequence int,cfg researchStructureConfig,build string)(v3ReplayReport,error){
	report,_,e:=replayV3Frame(ctx,raw,pin,sequence,cfg,build)
	return report,e
}

func replayV3Frame(ctx context.Context,raw []byte,pin string,sequence int,cfg researchStructureConfig,build string)(v3ReplayReport,[]market.Bar,error){
	if !validResearchGeometryConfig(cfg)||build==""{return v3ReplayReport{},nil,errV3NativeInput}
	f,e:=v3feed.ReplayJournal(ctx,raw,pin,sequence)
	if e!=nil{return v3ReplayReport{},nil,e}
	p:=f.State.Checkpoint
	out:=v3ReplayReport{Version:2,Mode:"recorded_observation_recomputed_geometry",JournalSHA256:pin,Sequence:f.Sequence,ObservedAt:f.ObservedAt,
		Kind:f.Kind,RawDataset:p.Dataset,Interval:p.Interval,Cursor:p.Cursor,Generation:f.State.Generation,NeedsResync:f.State.NeedsResync,
		More:f.More,RawBarCount:len(p.Bars),Status:"projection_unavailable",Build:build,Config:cfg}
	if f.State.NeedsResync{out.Status="resync_required";return out,nil,ctx.Err()}
	if f.Projection==nil{return out,nil,ctx.Err()}
	g,e:=computeV3Geometry(ctx,*f.Projection,cfg,build)
	if e!=nil{return v3ReplayReport{},nil,e}
	g.Mode="recorded_observation_geometry_only"
	g.FactorOrigin="journal_recorded_selection"
	a,b:=compareV3Geometry(&g)
	bars,_,e:=v3NativeBars(*f.Projection)
	if e!=nil{return v3ReplayReport{},nil,e}
	if e=attachReplayPine(ctx,&out,&g,bars,a,b);e!=nil{return v3ReplayReport{},nil,e}
	out.Geometry=&g
	out.Status="recomputed"
	return out,bars,ctx.Err()
}

func readV3JournalInput(path string)([]byte,error){
	st,e:=os.Lstat(path)
	if e!=nil{return nil,e}
	if !st.Mode().IsRegular()||st.Size()<=0||st.Size()>v3feed.MaxJournalBytes{return nil,v3feed.ErrJournal}
	f,e:=os.Open(path)
	if e!=nil{return nil,e}
	defer f.Close()
	st,e=f.Stat()
	if e!=nil{return nil,e}
	if !st.Mode().IsRegular()||st.Size()<=0||st.Size()>v3feed.MaxJournalBytes{return nil,v3feed.ErrJournal}
	raw,e:=io.ReadAll(io.LimitReader(f,v3feed.MaxJournalBytes+1))
	if e!=nil{return nil,e}
	if len(raw)>v3feed.MaxJournalBytes{return nil,v3feed.ErrLimit}
	return raw,nil
}

func runV3ResearchReplay(ctx context.Context,args []string,out,stderr io.Writer)error{
	fs:=flag.NewFlagSet("v3-research-replay",flag.ContinueOnError)
	fs.SetOutput(stderr)
	file:=fs.String("journal","","exact exported causal journal")
	pin:=fs.String("sha256","","independently trusted exact journal digest")
	seq:=fs.Int("sequence",0,"one-based logical boundary (0 = final)")
	var cfg researchStructureConfig
	fs.BoolVar(&cfg.ChanOld,"chan-old",false,"old Chan pen rule")
	fs.IntVar(&cfg.WaveATRLength,"wave-atr",14,"Wave ATR length")
	fs.IntVar(&cfg.WaveMinGap,"wave-gap",2,"Wave minimum gap")
	fs.Float64Var(&cfg.WaveFactor,"wave-factor",1.8,"Wave ATR multiplier")
	fs.BoolVar(&cfg.WaveLogScale,"wave-log",false,"Wave log price scale")
	if e:=fs.Parse(args);e!=nil{return e}
	if fs.NArg()!=0||*file==""||len(*pin)!=64||*seq<0||*seq>v3feed.MaxJournalRecords||!validResearchGeometryConfig(cfg){return fmt.Errorf("require -journal, -sha256 and valid logical sequence/config")}
	if e:=ctx.Err();e!=nil{return e}
	raw,e:=readV3JournalInput(*file)
	if e!=nil{return e}
	build,e:=research.BuildDigest()
	if e!=nil{return e}
	report,e:=replayV3Geometry(ctx,raw,*pin,*seq,cfg,build)
	if e!=nil{return e}
	body,e:=json.Marshal(report)
	if e!=nil{return e}
	if len(body)>=maxResearchReportBytes{return errV3NativeInput}
	if e=ctx.Err();e!=nil{return e}
	body=append(body,'\n')
	n,e:=out.Write(body)
	if e==nil&&n!=len(body){return io.ErrShortWrite}
	return e
}

type v3ReplayPine struct{
	Mode string `json:"mode"`
	Sequence int `json:"sequence"`
	ObservedAt int64 `json:"observed_at"`
	ChanDirection *int `json:"chan_direction"`
	WaveDirection *int `json:"wave_direction"`
	FusionCode *int `json:"fusion_code"`
}

const replayDiagnostic = "//@version=6\nindicator(\"Recorded observation diagnostic\")\nplot(research.mode() == \"recorded_geometry\" ? 1 : 0)\nplot(chan.replay_direction())\nplot(wave.replay_direction())\nplot(fusion.replay_relation())\nplot(wave.mode() == \"unavailable\" ? 1 : 0)\nplot(chan.current_direction())\nplot(chan.archive_direction())\nplot(chan.replay_direction()[1])"

func attachReplayPine(ctx context.Context,out *v3ReplayReport,g *v3NativeReport,bars []market.Bar,a,b *research.Leg)error{
	if e:=ctx.Err();e!=nil{return e}
	if len(bars)==0{return nil}
	last:=bars[len(bars)-1]
	c,e:=pine.NewReplayResearchContext(out.JournalSHA256,out.Sequence,g.Identity,g.Dataset.Symbol,g.Interval,last,out.ObservedAt,a,b)
	if e!=nil{return e}
	sc,e:=pine.Compile(replayDiagnostic)
	if e!=nil{return e}
	m:=sc.Run(nil,[]market.Bar{last},nil,0,pine.Env{Replay:c,Ticker:g.Dataset.Symbol,Period:"1",IntervalMs:60000,WaveMode:"unavailable"})
	if m.Err!=nil{return m.Err}
	if len(m.Plots)!=8{return errV3NativeInput}
	for _,v:=range m.Plots{if len(v)!=1{return errV3NativeInput}}
	if m.Plots[0][0]!=1||m.Plots[4][0]!=1{return errV3NativeInput}
	for _,v:=range m.Plots[5:]{if !math.IsNaN(v[0]){return errV3NativeInput}}
	for _,v:=range m.Plots[1:4]{if !math.IsNaN(v[0])&&v[0]!=-1&&v[0]!=0&&v[0]!=1{return errV3NativeInput}}
	n:=func(v float64)*int{if math.IsNaN(v){return nil};x:=int(v);return &x}
	p:=&v3ReplayPine{"recorded_geometry",out.Sequence,out.ObservedAt,n(m.Plots[1][0]),n(m.Plots[2][0]),n(m.Plots[3][0])}
	if !reflect.DeepEqual(p.ChanDirection,g.Fusion.Chan.Direction)||!reflect.DeepEqual(p.WaveDirection,g.Fusion.Wave.Direction)||!reflect.DeepEqual(p.FusionCode,g.Fusion.Code){return errV3NativeInput}
	out.PineReplay=p
	return ctx.Err()
}
