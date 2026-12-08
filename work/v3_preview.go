package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"flag"
	"io"
	"os"
	"path/filepath"
	"strconv"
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
	owner *v3feed.OwnerLock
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
	s,e:=openV3PreviewWithCheck(ctx,args,token,stderr,false,out)
	if e!=nil{return e}
	if s==nil{return nil} // successful read-only preflight
	defer s.close()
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
	return openV3PreviewWithCheck(ctx,args,token,stderr,workspace,nil)
}

func openV3PreviewWithCheck(ctx context.Context,args []string,token string,stderr io.Writer,workspace bool,checkOut io.Writer)(*v3PreviewSession,error){
	name:="v3-research-preview"
	if workspace{name="v3-research-workspace"}
	fs:=flag.NewFlagSet(name,flag.ContinueOnError)
	fs.SetOutput(stderr)
	base:=fs.String("hub","http://127.0.0.1:44131","HTTP loopback address and port")
	dir:=fs.String("checkpoint-dir","","existing exclusive private directory (default: dataset/range-specific user config directory)")
	allow:=fs.Bool("allow-persist",false,"explicitly authorize local raw checkpoint retention")
	var check bool
	if checkOut!=nil&&!workspace{fs.BoolVar(&check,"check",false,"validate factor and resolved options only; no checkpoint or market requests")}
	factorPath:=fs.String("factor-record","","trusted Hub record JSON (or OPENBAR_V3_FACTOR_FILE)")
	pin:=fs.String("factor-sha256","","independent record SHA-256 (or OPENBAR_V3_FACTOR_SHA256)")
	var d v3feed.Dataset
	d.Period,d.Session,d.Adjustment,d.Source,d.Basis="1m","regular","none","longbridge","date-v1"
	fs.StringVar(&d.Symbol,"symbol","","canonical Hub US/HK symbol (required for Hub factor lookup)")
	fs.StringVar(&d.Scope,"scope","","Hub data scope (default: pinned record)")
	from:=fs.String("from-ms","","inclusive Unix milliseconds (empty: derive from record)")
	to:=fs.String("to-ms","","exclusive Unix milliseconds (empty: derive from record)")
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
	if !*allow&&!check{return nil,fmt.Errorf("V3 research requires -allow-persist for local raw checkpoint retention")}
	if fs.NArg()!=0||*timeout<=0||*timeout>4*time.Minute||*wsSessions<0||*wsSessions>8||*wsPages<0||*wsPages>16||
		(*wsSessions==0)!=(*wsPages==0)||(*replace&&*wsSessions!=0)||!validResearchGeometryConfig(cfg)||autoBatches<0||autoBatches>120||(workspace&&(autoInterval<5*time.Second||autoInterval>time.Minute)){
		return nil,errV3NativeInput
	}
	if e:=ctx.Err();e!=nil{return nil,e}
	start,e:=optionalV3Millis("from-ms",*from)
	if e!=nil{return nil,e}
	end,e:=optionalV3Millis("to-ms",*to)
	if e!=nil{return nil,e}
	if *factorPath==""{*factorPath=os.Getenv("OPENBAR_V3_FACTOR_FILE")}
	if *pin==""{*pin=os.Getenv("OPENBAR_V3_FACTOR_SHA256")}
	if len(token)<16{return nil,fmt.Errorf("V3 research requires the owner LB_HUB_TOKEN environment variable")}
	if (*factorPath=="")!=(*pin==""){return nil,fmt.Errorf("local factor record and independently pinned SHA-256 must be supplied together")}
	if *factorPath==""&&d.Symbol==""{return nil,fmt.Errorf("specify -symbol to retrieve the owner-registered Hub factor record")}
	client,e:=v3feed.New(*base,token,*maxBars)
	if e!=nil{return nil,fmt.Errorf("invalid Hub loopback address, token or max-bars: %w",e)}
	var raw []byte
	origin:="independently_pinned_file"
	if *factorPath!=""{
		raw,e=readV3FactorFile(*factorPath)
		if e!=nil{client.Close();return nil,fmt.Errorf("read factor record: %w",e)}
	}else{
		factorCtx,cancel:=context.WithTimeout(ctx,*timeout)
		raw,*pin,e=client.FetchFactorRecord(factorCtx,d.Symbol)
		cancel()
		if e!=nil{client.Close();return nil,e}
		origin="authenticated_local_hub"
	}
	d,interval,e:=v3feed.ResolveForwardInput(raw,*pin,d,start,end,time.Now())
	if e!=nil{client.Close();return nil,fmt.Errorf("factor record pin, dataset, interval or availability mismatch: %w",e)}
	if !v3feed.IsResearchSymbol(d.Symbol){client.Close();return nil,errV3NativeInput}
		if check{
		defer client.Close()
		if *dir==""{
			*dir,e=resolvedV3CheckpointDir(d,interval)
			if e!=nil{return nil,e}
		}
		if e=ctx.Err();e!=nil{return nil,e}
		result:=struct{
			Mode string `json:"mode"`
			Dataset v3feed.Dataset `json:"raw_dataset"`
			Interval v3feed.Interval `json:"interval"`
			FactorOrigin string `json:"factor_origin"`
			FactorSHA256 string `json:"factor_sha256"`
			CheckpointDir string `json:"checkpoint_dir"`
			MarketChecked bool `json:"market_checked"`
		}{"factor_preflight_only",d,interval,origin,*pin,*dir,false}
		raw,e:=json.Marshal(result)
		if e!=nil{return nil,e}
		raw=append(raw,'\n')
		n,e:=checkOut.Write(raw)
		if e==nil&&n!=len(raw){e=io.ErrShortWrite}
		return nil,e
	}
	if *dir==""{
		*dir,e=defaultV3CheckpointDir(d,interval)
		if e!=nil{client.Close();return nil,e}
	}
	owner,e:=v3feed.AcquireOwner(*dir)
	if e!=nil{client.Close();return nil,fmt.Errorf("acquire V3 checkpoint owner: %w",e)}
	s,e:=v3feed.OpenStore(*dir,d,interval,*maxBars)
	if e!=nil{owner.Release();client.Close();return nil,fmt.Errorf("open checkpoint directory: %w",e)}
	c,e:=newV3NativeController(s,client)
	if e!=nil{owner.Release();client.Close();return nil,e}
	c.factorOrigin=origin
	return &v3PreviewSession{controller:c,owner:owner,client:client,factor:raw,pin:*pin,cfg:cfg,replace:*replace,wsSessions:*wsSessions,wsPages:*wsPages,timeout:*timeout,autoInterval:autoInterval,autoBatches:autoBatches},nil
}

func optionalV3Millis(name,value string)(*int64,error){
	if value==""{return nil,nil}
	v,e:=strconv.ParseInt(value,10,64)
	if e!=nil||v<0{return nil,fmt.Errorf("-%s must be a nonnegative Unix millisecond integer or omitted",name)}
	return &v,nil
}

// Dataset/range hash deliberately excludes the factor version. A changed
// forward basis over the same raw input can resume the same raw cursor.
// This is a private trusted owner directory, not an interprocess lock.
func defaultV3CheckpointDir(d v3feed.Dataset,i v3feed.Interval)(string,error){
	dir,e:=resolvedV3CheckpointDir(d,i)
	if e!=nil{return "",e}
	if e=os.MkdirAll(dir,0700);e!=nil{return "",e}
	return dir,nil
}

func resolvedV3CheckpointDir(d v3feed.Dataset,i v3feed.Interval)(string,error){
	root,e:=os.UserConfigDir()
	if e!=nil{return "",e}
	raw,e:=json.Marshal(struct{Dataset v3feed.Dataset;Interval v3feed.Interval}{d,i})
	if e!=nil{return "",e}
	h:=sha256.Sum256(raw)
	return filepath.Join(root,"OpenBar","v3-checkpoints",hex.EncodeToString(h[:])),nil
}

func(s *v3PreviewSession)close(){
	s.client.Close()
	_ = s.owner.Release()
}
