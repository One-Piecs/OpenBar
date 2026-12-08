package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"time"

	"candle/market"
	"candle/market/v3feed"
)

type v3DoctorReport struct {
	Mode string `json:"mode"`
	Status string `json:"status"`
	Capabilities *v3feed.Capabilities `json:"capabilities,omitempty"`
	Symbol string `json:"symbol,omitempty"`
	Interval string `json:"interval,omitempty"`
	Session string `json:"session,omitempty"`
	FactorSHA256 string `json:"factor_sha256,omitempty"`
	Rows int `json:"source_rows,omitempty"`
	ChartBars int `json:"chart_bars,omitempty"`
	From int64 `json:"from_ms,omitempty"`
	To int64 `json:"to_ms,omitempty"`
	LastBarAt int64 `json:"last_bar_at,omitempty"`
	Coverage string `json:"coverage"`
	ProviderRequests int `json:"provider_requests"`
}

// A diagnostic is a bounded, explicit, read-only operation, never ordinary
// application startup. No settings, checkpoint, sync, quote or SSE writes.
func runV3Doctor(ctx context.Context,args []string,token string,out,stderr io.Writer)error{
	v:=newV3ChartFeed(false)
	v.token=token
	fs:=flag.NewFlagSet("v3-doctor",flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&v.base,"hub",v.base,"HTTP loopback Hub address")
	symbol:=fs.String("symbol","","optional OpenBar symbol (e.g. US:AAPL)")
	iv:=fs.String("interval","1m","ordinary chart interval")
	session:=fs.String("session","regular","regular or all (US intraday only)")
	if e:=fs.Parse(args);e!=nil{return e}
	if fs.NArg()!=0||(*session!="regular"&&*session!="all")||(v3ChartMinutes(*iv)==0&&!v3NativeChartPeriod(*iv)){return v3feed.ErrInvalid}
	if *symbol==""&&(*iv!="1m"||*session!="regular"){return v3feed.ErrInvalid}
	report:=v3DoctorReport{Mode:"read_only_diagnostic",Coverage:"unknown"}
	if *symbol!=""{
		s,e:=v3ChartSymbol(*symbol);if e!=nil{return v3feed.ErrInvalid}
		if *session=="all"&&(!market.IsUSStock(*symbol)||v3ChartMinutes(*iv)==0){return v3feed.ErrInvalid}
		if _,e=v3ChartDaysForPeriod(v.historyDays,v.dailyHistoryDays,*iv);e!=nil{return e}
		report.Symbol,report.Interval,report.Session=s,*iv,*session
		v.extended=*session=="all"
	}
	finish:=func(status string,failed bool)error{
		report.Status=status
		if e:=json.NewEncoder(out).Encode(report);e!=nil{return e}
		if failed{return fmt.Errorf("V3 diagnostic: %s",status)}
		return nil
	}
	ctx,cancel:=context.WithTimeout(ctx,35*time.Second);defer cancel()
	c,e:=v3feed.New(v.base,v.token,1)
	if e!=nil{return finish("invalid_local_configuration",true)}
	defer c.Close()
	caps,e:=c.Capabilities(ctx)
	if e!=nil{return finish("capabilities_unavailable_or_incompatible",true)}
	report.Capabilities=&caps
	if *symbol==""{return finish("configuration_only",false)}
	if !caps.Factors{return finish("factor_service_disabled",true)}
	s,e:=v.open(ctx,*symbol,*iv,0,10000)
	if e!=nil{
		if errors.Is(e,v3feed.ErrFactors){return finish("factor_unavailable_or_invalid",true)}
		return finish("snapshot_unavailable_or_invalid",true)
	}
	defer s.client.Close()
	report.FactorSHA256=s.pin
	report.Rows=len(s.prior.Bars)
	report.From,report.To=s.prior.Interval.Start,s.prior.Interval.End
	if report.Rows==0{return finish("cache_empty",true)}
	bars,e:=s.bars(ctx,s.prior)
	if e!=nil{return finish("projection_unavailable_or_invalid",true)}
	report.ChartBars=len(bars)
	report.LastBarAt=bars[len(bars)-1].T
	return finish("chart_cache_readable",false)
}
