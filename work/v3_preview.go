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

type v3PreviewSession struct{
	controller *v3NativeController
	client *v3feed.Client
	factor []byte
	pin string
	cfg researchStructureConfig
	replace bool
	wsSessions,wsPages int
	timeout,autoInterval time.Duration
	autoBatches int
}

func (s *v3PreviewSession) refresh(ctx context.Context,replace bool)(v3NativeFrame,error){
	ctx,cancel:=context.WithTimeout(ctx,s.timeout)
	defer cancel()
	if e:=s.controller.refresh(ctx,s.factor,s.pin,s.cfg,replace,s.wsSessions,s.wsPages);e!=nil{return v3NativeFrame{},e}
	return s.controller.currentFrame(ctx)
}

func runV3ResearchPreview(ctx context.Context,args []string,token string,out,stderr io.Writer)error{
	s,e:=openV3Preview(ctx,args,token,stderr,false)
	if e!=nil{return e}
	defer s.client.Close()
	ctx,cancel:=context.WithTimeout(ctx,s.timeout)
	defer cancel()
	if e=s.controller.refresh(ctx,s.factor,s.pin,s.cfg,s.replace,s.wsSessions,s.wsPages);e!=nil{return e}
	report,e:=s.controller.current(ctx)
	if e!=nil{return e}
	if e=ctx.Err();e!=nil{return e}
	report=append(report,'\n')
	n,e:=out.Write(report)
	if e==nil&&n!=len(report){return io.ErrShortWrite}
	return e
}

// runV3ResearchPreview is an opt-in single batch, not the ordinary application
// startup. The token is supplied through the environment, never through flags.
func openV3Preview(ctx context.Context,args []string,token string,stderr io.Writer,workspace bool)(*v3PreviewSession,error){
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
	var autoInterval time.Duration
	var autoBatches int
	if workspace {
		fs.DurationVar(&autoInterval,"auto-interval",5*time.Second,"delay between automatic refresh batches (5s..1m)")
		fs.IntVar(&autoBatches,"auto-batches",0,"maximum batches per explicit auto start (0 disables, max 120)")
	}
	var cfg researchStructureConfig
	fs.BoolVar(&cfg.ChanOld,"chan-old",false,"old Chan pen rule")
	fs.IntVar(&cfg.WaveATRLength,"wave-atr",14,"Wave ATR length")
	fs.IntVar(&cfg.WaveMinGap,"wave-gap",2,"Wave minimum gap")
	fs.Float64Var(&cfg.WaveFactor,"wave-factor",1.8,"Wave ATR multiplier")
	fs.BoolVar(&cfg.WaveLogScale,"wave-log",false,"Wave log price scale")
	if e:=fs.Parse(args);e!=nil{return nil,e}
	if fs.NArg()!=0||!*allow||*dir==""||*base==""||*factorPath==""||*pin==""||
		*timeout<=0||*timeout>4*time.Minute||*wsSessions<0||*wsSessions>8||*wsPages<0||*wsPages>16||
		(*wsSessions==0)!=(*wsPages==0)||(*replace&&*wsSessions!=0)||!validResearchGeometryConfig(cfg)||autoBatches<0||autoBatches>120||(workspace&&(autoInterval<5*time.Second||autoInterval>time.Minute)){
		return nil,errV3NativeInput
	}
	if e:=ctx.Err();e!=nil{return nil,e}
	raw,e:=readV3FactorFile(*factorPath)
	if e!=nil{return nil,e}
	if e=v3feed.ValidateForwardRecord(raw,*pin,d,interval,time.Now());e!=nil{return nil,e}
	s,e:=v3feed.OpenStore(*dir,d,interval,*maxBars)
	if e!=nil{return nil,e}
	client,e:=v3feed.New(*base,token,*maxBars)
	if e!=nil{return nil,e}
	c,e:=newV3NativeController(s,client)
	if e!=nil{client.Close();return nil,e}
	return &v3PreviewSession{controller:c,client:client,factor:raw,pin:*pin,cfg:cfg,replace:*replace,wsSessions:*wsSessions,wsPages:*wsPages,timeout:*timeout,autoInterval:autoInterval,autoBatches:autoBatches},nil
}
