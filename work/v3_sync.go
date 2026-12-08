package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"time"

	"candle/market/v3feed"
)

func runV3Sync(ctx context.Context,args []string,token string,out,stderr io.Writer)error{
	v:=newV3ChartFeed(false)
	fs:=flag.NewFlagSet("v3-sync",flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&v.base,"hub",v.base,"HTTP loopback Hub address")
	allow:=fs.Bool("allow-sync",false,"explicit authorization for provider requests and Hub cache retention")
	symbol:=fs.String("symbol","","OpenBar stock symbol")
	scope:=fs.String("scope","","exact Hub owner data scope")
	period:=fs.String("period","1m","raw acquisition period (1m or 1d)")
	from:=fs.Int64("from-ms",-1,"inclusive Unix milliseconds (required)")
	to:=fs.Int64("to-ms",-1,"exclusive Unix milliseconds (required)")
	age:=fs.Int64("max-age-seconds",300,"reuse recently fetched unverified ranges (0..86400)")
	priority:=fs.String("priority","interactive","interactive or prefetch")
	if e:=fs.Parse(args);e!=nil{return e}
	if fs.NArg()!=0||!*allow||*symbol==""||*scope==""||*from<0||*to<=*from||(*period!="1m"&&*period!="1d"){
		return fmt.Errorf("require -allow-sync, -symbol, -scope, -from-ms, -to-ms and period 1m or 1d")
	}
	s,e:=v3ChartSymbol(*symbol);if e!=nil{return e}
	c,e:=v3feed.New(v.base,token,1);if e!=nil{return e}
	defer c.Close()
	ctx,cancel:=context.WithTimeout(ctx,40*time.Second);defer cancel()
	d:=v3feed.Dataset{Symbol:s,Scope:*scope,Period:*period,Session:"regular",Adjustment:"none",Source:"longbridge",Basis:"date-v1"}
	i:=v3feed.Interval{Start:*from,End:*to}
	result,e:=c.Sync(ctx,d,i,*age,*priority)
	if result.Dataset!=d{
		// No validated receipt: accepted pages may still exist if transport
		// failed after admission. Never automatically replay the mutation.
		return e
	}
	if err:=json.NewEncoder(out).Encode(result);err!=nil{return err}
	if e!=nil{return e}
	if !result.Complete||len(result.RefreshPending)>0{return fmt.Errorf("V3 sync: coverage or refresh remains unverified; inspect receipt before retry")}
	return nil
}
