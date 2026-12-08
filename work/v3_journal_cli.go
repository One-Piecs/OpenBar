package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"candle/market/v3feed"
)

type v3JournalStatus struct{
	Mode string `json:"mode"`
	Action string `json:"action"`
	JournalSHA256 string `json:"journal_sha256"`
	Sequence int `json:"sequence"`
	ObservedAt int64 `json:"observed_at"`
	Kind string `json:"kind"`
	Dataset v3feed.Dataset `json:"raw_dataset"`
	Interval v3feed.Interval `json:"interval"`
	Cursor string `json:"cursor"`
	Generation uint64 `json:"generation"`
	NeedsResync bool `json:"needs_resync"`
	More bool `json:"more"`
	ProjectionAvailable bool `json:"projection_available"`
	WS *v3feed.JournalWSStats `json:"ws,omitempty"`
}

func runV3Journal(ctx context.Context,args []string,token string,out,stderr io.Writer)error{
	fs:=flag.NewFlagSet("v3-journal",flag.ContinueOnError)
	fs.SetOutput(stderr)
	dir:=fs.String("journal-dir","","existing private exclusive journal directory")
	action:=fs.String("action","http","http, ws, factor, inspect, or export")
	base:=fs.String("hub","http://127.0.0.1:44131","HTTP loopback address")
	allow:=fs.Bool("allow-persist",false,"authorize local raw and factor evidence retention")
	replace:=fs.Bool("replace",false,"explicit snapshot replacement (http only)")
	symbol:=fs.String("symbol","","canonical symbol (required for new journal)")
	scope:=fs.String("scope","","raw scope (required for new journal)")
	from:=fs.String("from-ms","","inclusive range start (required for new journal)")
	to:=fs.String("to-ms","","exclusive range end (required for new journal)")
	maxBars:=fs.Int("max-bars",0,"row cap (new default 10000; resume preserves cap)")
	wsSessions:=fs.Int("ws-sessions",0,"WS session budget (ws default 1)")
	wsPages:=fs.Int("ws-pages",0,"WS ACK budget (ws default 1)")
	factorFile:=fs.String("factor-record","","trusted local factor record")
	factorPin:=fs.String("factor-sha256","","independently trusted local record SHA-256")
	hubFactor:=fs.Bool("hub-factor",false,"explicitly select authenticated local Hub factor")
	timeout:=fs.Duration("timeout",30*time.Second,"bounded operation timeout (max 4m)")
	if e:=fs.Parse(args);e!=nil{return e}
	write:=*action=="http"||*action=="ws"||*action=="factor"
	if fs.NArg()!=0||*dir==""||(!write&&*action!="inspect"&&*action!="export")||
		(write&&!*allow)||(*replace&&*action!="http")||*timeout<=0||*timeout>4*time.Minute||
		*maxBars<0||*maxBars>10000||*wsSessions<0||*wsSessions>8||*wsPages<0||*wsPages>16||
		(*action!="ws"&&(*wsSessions!=0||*wsPages!=0))||
		(*action!="factor"&&(*factorFile!=""||*factorPin!=""||*hubFactor))||
		(*action=="factor"&&((*hubFactor&&(*factorFile!=""||*factorPin!=""))||(!*hubFactor&&(*factorFile==""||*factorPin=="")))){
		return fmt.Errorf("invalid journal action/options; writes require -allow-persist; factor requires an explicit source")
	}
	start,e:=optionalV3Millis("from-ms",*from)
	if e!=nil{return e}
	end,e:=optionalV3Millis("to-ms",*to)
	if e!=nil{return e}
	ctx,cancel:=context.WithTimeout(ctx,*timeout)
	defer cancel()
	st,e:=os.Lstat(*dir)
	if e!=nil{return e}
	if !st.IsDir(){return v3feed.ErrJournal}
	if !write{
		spec,frame,raw,pin,e:=v3feed.ReadJournalSnapshot(ctx,*dir)
		if e!=nil{return e}
		if (*symbol!=""&&*symbol!=spec.Dataset.Symbol)||(*scope!=""&&*scope!=spec.Dataset.Scope)||
			(start!=nil&&*start!=spec.Interval.Start)||(end!=nil&&*end!=spec.Interval.End)||(*maxBars!=0&&*maxBars!=spec.MaxBars){
			return fmt.Errorf("journal identity/range/cap mismatch: %w",v3feed.ErrJournal)
		}
		return writeV3JournalResult(ctx,*action,spec,frame,raw,pin,nil,out,stderr)
	}
	owner,e:=v3feed.AcquireOwner(*dir)
	if e!=nil{return fmt.Errorf("acquire V3 journal owner: %w",e)}
	defer owner.Release()
	j,spec,e:=v3feed.ResumeJournal(ctx,*dir)
	if errors.Is(e,os.ErrNotExist)&&*action=="http"{
		if *symbol==""||*scope==""||start==nil||end==nil{return fmt.Errorf("new journal requires -symbol, -scope, -from-ms and -to-ms")}
		if *maxBars==0{*maxBars=10000}
		spec=v3feed.JournalSpec{Dataset:v3feed.Dataset{Symbol:*symbol,Scope:*scope,Period:"1m",Session:"regular",Adjustment:"none",Source:"longbridge",Basis:"date-v1"},Interval:v3feed.Interval{Start:*start,End:*end},MaxBars:*maxBars}
		j,e=v3feed.OpenJournal(*dir,spec.Dataset,spec.Interval,spec.MaxBars)
	}
	if e!=nil{return e}
	if (*symbol!=""&&*symbol!=spec.Dataset.Symbol)||(*scope!=""&&*scope!=spec.Dataset.Scope)||
		(start!=nil&&*start!=spec.Interval.Start)||(end!=nil&&*end!=spec.Interval.End)||(*maxBars!=0&&*maxBars!=spec.MaxBars){
		return fmt.Errorf("journal identity/range/cap mismatch: %w",v3feed.ErrJournal)
	}
	var stats *v3feed.JournalWSStats
	var c *v3feed.Client
	if *action=="http"||*action=="ws"||(*action=="factor"&&*hubFactor){
		c,e=v3feed.New(*base,token,spec.MaxBars)
		if e!=nil{return e}
		defer c.Close()
	}
	switch *action{
	case "http":
		_,e=j.CaptureHTTP(ctx,c,*replace)
	case "ws":
		var s v3feed.JournalWSStats
		_,s,e=j.CaptureWS(ctx,c,max(1,*wsSessions),max(1,*wsPages))
		stats=&s
	case "factor":
		var raw []byte
		pin:=*factorPin
		if *hubFactor{raw,pin,e=c.FetchFactorRecord(ctx,spec.Dataset.Symbol)}else{raw,e=readV3FactorFile(*factorFile)}
		if e!=nil{return e}
		if e=v3feed.ValidateForwardRecord(raw,pin,spec.Dataset,spec.Interval,time.Now());e!=nil{return e}
		_,e=j.SelectFactor(ctx,raw,pin)
	}
	// Failed capture can still have durable pages or a gap marker.
	if e!=nil{return e}
	raw,pin,e:=j.Export(ctx)
	if e!=nil{return e}
	f,e:=v3feed.ReplayJournal(ctx,raw,pin,0)
	if e!=nil{return e}
	return writeV3JournalResult(ctx,*action,spec,f,raw,pin,stats,out,stderr)
}

func writeV3JournalResult(ctx context.Context,action string,spec v3feed.JournalSpec,f v3feed.JournalFrame,raw []byte,pin string,stats *v3feed.JournalWSStats,out,stderr io.Writer)error{
	if e:=ctx.Err();e!=nil{return e}
	if action=="export"{
		if e:=writeV3JournalBytes(out,raw);e!=nil{return e}
		_,e:=fmt.Fprintf(stderr,"journal_sha256=%s\n",pin)
		return e
	}
	status:=v3JournalStatus{"journal_capture_status",action,pin,f.Sequence,f.ObservedAt,f.Kind,spec.Dataset,spec.Interval,f.State.Checkpoint.Cursor,f.State.Generation,f.State.NeedsResync,f.More,f.Projection!=nil,stats}
	body,e:=json.Marshal(status)
	if e!=nil{return e}
	if e=ctx.Err();e!=nil{return e}
	return writeV3JournalBytes(out,append(body,'\n'))
}

func writeV3JournalBytes(out io.Writer,b []byte)error{
	n,e:=out.Write(b)
	if e==nil&&n!=len(b){return io.ErrShortWrite}
	return e
}
