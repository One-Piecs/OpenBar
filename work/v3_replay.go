package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	"candle/market/v3feed"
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
}

func replayV3Geometry(ctx context.Context,raw []byte,pin string,sequence int,cfg researchStructureConfig,build string)(v3ReplayReport,error){
	if !validResearchGeometryConfig(cfg)||build==""{return v3ReplayReport{},errV3NativeInput}
	f,e:=v3feed.ReplayJournal(ctx,raw,pin,sequence)
	if e!=nil{return v3ReplayReport{},e}
	p:=f.State.Checkpoint
	out:=v3ReplayReport{Version:1,Mode:"recorded_observation_recomputed_geometry",JournalSHA256:pin,Sequence:f.Sequence,ObservedAt:f.ObservedAt,
		Kind:f.Kind,RawDataset:p.Dataset,Interval:p.Interval,Cursor:p.Cursor,Generation:f.State.Generation,NeedsResync:f.State.NeedsResync,
		More:f.More,RawBarCount:len(p.Bars),Status:"projection_unavailable",Build:build,Config:cfg}
	if f.State.NeedsResync{out.Status="resync_required";return out,ctx.Err()}
	if f.Projection==nil{return out,ctx.Err()}
	g,e:=computeV3Geometry(ctx,*f.Projection,cfg,build)
	if e!=nil{return v3ReplayReport{},e}
	g.Mode="recorded_observation_geometry_only"
	g.FactorOrigin="journal_recorded_selection"
	compareV3Geometry(&g)
	out.Geometry=&g
	out.Status="recomputed"
	return out,ctx.Err()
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
