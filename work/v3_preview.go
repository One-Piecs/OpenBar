package main

import (
	"context"
	"flag"
	"io"
	"os"
	"time"

	"candle/market/v3feed"
)

func readV3FactorFile(path string)([]byte,error){
	st,e:=os.Lstat(path)
	if e!=nil{return nil,e}
	if !st.Mode().IsRegular()||st.Size()<=0||st.Size()>v3feed.MaxFactorRecordBytes{return nil,v3feed.ErrFactors}
	f,e:=os.Open(path)
	if e!=nil{return nil,e}
	defer f.Close()
	st,e=f.Stat()
	if e!=nil{return nil,e}
	if !st.Mode().IsRegular()||st.Size()<=0||st.Size()>v3feed.MaxFactorRecordBytes{return nil,v3feed.ErrFactors}
	raw,e:=io.ReadAll(io.LimitReader(f,v3feed.MaxFactorRecordBytes+1))
	if e!=nil{return nil,e}
	if len(raw)==0||len(raw)>v3feed.MaxFactorRecordBytes{return nil,v3feed.ErrFactors}
	return raw,nil
}

// runV3ResearchPreview is an opt-in single batch, not the ordinary application
// startup. The token is supplied through the environment, never through flags.
func runV3ResearchPreview(ctx context.Context,args []string,token string,out,stderr io.Writer)error{
	fs:=flag.NewFlagSet("v3-research-preview",flag.ContinueOnError)
	fs.SetOutput(stderr)
	base:=fs.String("hub","","explicit HTTP loopback address and port")
	dir:=fs.String("checkpoint-dir","","existing exclusive private checkpoint directory")
	allow:=fs.Bool("allow-persist",false,"explicitly authorize local raw checkpoint retention")
	factorPath:=fs.String("factor-record","","trusted registered Hub factor record JSON")
	pin:=fs.String("factor-sha256","","independent exact factor record SHA-256")
	var d v3feed.Dataset
	d.Period,d.Session,d.Adjustment,d.Source,d.Basis="1m","regular","none","longbridge","date-v1"
	fs.StringVar(&d.Symbol,"symbol","","canonical Hub US/HK symbol")
	fs.StringVar(&d.Scope,"scope","","explicit Hub data scope")
	var interval v3feed.Interval
	fs.Int64Var(&interval.Start,"from-ms",-1,"inclusive Unix millisecond range start")
	fs.Int64Var(&interval.End,"to-ms",0,"exclusive Unix millisecond range end")
	maxBars:=fs.Int("max-bars",10000,"maximum retained observations (1..10000)")
	replace:=fs.Bool("replace",false,"explicitly replace checkpoint with a fresh pinned snapshot")
	wsSessions:=fs.Int("ws-sessions",0,"bounded WebSocket session budget (0 = HTTP)")
	wsPages:=fs.Int("ws-pages",0,"bounded WebSocket ACK page budget (0 = HTTP)")
	timeout:=fs.Duration("timeout",30*time.Second,"overall operation context deadline (max 4m)")
	var cfg researchStructureConfig
	fs.BoolVar(&cfg.ChanOld,"chan-old",false,"old Chan pen rule")
	fs.IntVar(&cfg.WaveATRLength,"wave-atr",14,"Wave ATR length")
	fs.IntVar(&cfg.WaveMinGap,"wave-gap",2,"Wave minimum gap")
	fs.Float64Var(&cfg.WaveFactor,"wave-factor",1.8,"Wave ATR multiplier")
	fs.BoolVar(&cfg.WaveLogScale,"wave-log",false,"Wave log price scale")
	if e:=fs.Parse(args);e!=nil{return e}
	if fs.NArg()!=0||!*allow||*dir==""||*base==""||*factorPath==""||*pin==""||
		*timeout<=0||*timeout>4*time.Minute||*wsSessions<0||*wsSessions>8||*wsPages<0||*wsPages>16||
		(*wsSessions==0)!=(*wsPages==0)||(*replace&&*wsSessions!=0)||!validResearchGeometryConfig(cfg){
		return errV3NativeInput
	}
	ctx,cancel:=context.WithTimeout(ctx,*timeout)
	defer cancel()
	if e:=ctx.Err();e!=nil{return e}
	raw,e:=readV3FactorFile(*factorPath)
	if e!=nil{return e}
	if e=v3feed.ValidateForwardRecord(raw,*pin,d,interval,time.Now());e!=nil{return e}
	s,e:=v3feed.OpenStore(*dir,d,interval,*maxBars)
	if e!=nil{return e}
	client,e:=v3feed.New(*base,token,*maxBars)
	if e!=nil{return e}
	defer client.Close()
	c,e:=newV3NativeController(s,client)
	if e!=nil{return e}
	if e=c.refresh(ctx,raw,*pin,cfg,*replace,*wsSessions,*wsPages);e!=nil{return e}
	report,e:=c.current(ctx)
	if e!=nil{return e}
	if e=ctx.Err();e!=nil{return e}
	report=append(report,'\n')
	n,e:=out.Write(report)
	if e==nil&&n!=len(report){return io.ErrShortWrite}
	return e
}
