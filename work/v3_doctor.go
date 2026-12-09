package main

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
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
	Adjustment string `json:"adjustment,omitempty"`
	FactorSHA256 string `json:"factor_sha256,omitempty"`
	Rows int `json:"source_rows,omitempty"`
	ChartBars int `json:"chart_bars,omitempty"`
	From int64 `json:"from_ms,omitempty"`
	To int64 `json:"to_ms,omitempty"`
	LastBarAt int64 `json:"last_bar_at,omitempty"`
	ScopeChecked bool `json:"expected_scope_checked"`
	FactorPinChecked bool `json:"expected_factor_pin_checked"`
	LastBarAgeSeconds *int64 `json:"last_bar_age_seconds,omitempty"`
	MaxBarAgeSeconds int64 `json:"max_bar_age_seconds,omitempty"`
	Coverage string `json:"coverage"`
	MinuteIntegrity *v3feed.MinuteIntegrity `json:"minute_integrity,omitempty"`
	ProviderRequests int `json:"provider_requests"`
	Permissions *v3feed.PermissionReport `json:"permissions,omitempty"`
}

// A diagnostic is a bounded, explicit, read-only operation, never ordinary
// application startup. No settings, checkpoint, sync, quote or SSE writes.
func runV3Doctor(ctx context.Context,args []string,token string,out,stderr io.Writer)error{
	v:=newV3ChartFeed(false)
	v.token=token
	fs:=flag.NewFlagSet("v3-doctor",flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&v.base,"hub",v.base,"HTTP loopback or explicitly configured HTTPS private LAN Hub address")
	symbol:=fs.String("symbol","","optional OpenBar symbol (e.g. US:AAPL)")
	iv:=fs.String("interval","1m","ordinary chart interval")
	session:=fs.String("session","regular","regular or all (US intraday only)")
	fs.StringVar(&v.expectedScope,"expect-scope",v.expectedScope,"optional exact owner data scope (not printed)")
	fs.StringVar(&v.expectedPin,"expect-factor-sha256","","optional independently trusted exact factor record SHA-256")
	fs.StringVar(&v.intradayAdjustment,"adjustment",v.intradayAdjustment,"intraday price basis: none (default) or forward")
	maxAge:=fs.Int64("max-bar-age-seconds",0,"optional maximum elapsed time since last displayed bar open; 0 disables")
	integrity:=fs.Bool("minute-integrity",false,"optional read-only regular 1m quality and repair diagnostics")
	permissions:=fs.Bool("permissions",false,"local owner cached permission profile only; no upstream requests")
	if e:=fs.Parse(args);e!=nil{return e}
	if *permissions{
		if fs.NArg()!=0{return v3feed.ErrInvalid}
		invalid:=false
		fs.Visit(func(f *flag.Flag){if f.Name!="hub"&&f.Name!="permissions"{invalid=true}})
		if invalid{return v3feed.ErrInvalid}
		// Separate path works even when auth_required makes capabilities unavailable.
		c,e:=v3feed.New(v.base,token,1);if e!=nil{return v3feed.ErrInvalid}
		defer c.Close()
		ctx,cancel:=context.WithTimeout(ctx,5*time.Second);defer cancel()
		report:=v3DoctorReport{Mode:"read_only_permission_diagnostic",Coverage:"unknown",Status:"permissions_unavailable"}
		if v,e:=c.Permissions(ctx);e==nil{
			report.Permissions=&v;report.Status=v.Permissions.State
		}
		if e:=json.NewEncoder(out).Encode(report);e!=nil{return e}
		if report.Status!="profile_reported"{return fmt.Errorf("V3 permission diagnostic: %s",report.Status)}
		return nil
	}
	if v.intradayAdjustment!=""&&v.intradayAdjustment!="none"&&v.intradayAdjustment!="forward"{return v3feed.ErrInvalid}
	if *integrity&&(*symbol==""||*iv!="1m"||*session!="regular"){return v3feed.ErrInvalid}
	if fs.NArg()!=0||(*session!="regular"&&*session!="all")||(v3ChartMinutes(*iv)==0&&!v3NativeChartPeriod(*iv)){return v3feed.ErrInvalid}
	if len(v.expectedScope)>128||strings.ContainsAny(v.expectedScope,"\r\n\x00")||*maxAge<0||*maxAge>730*86400{return v3feed.ErrInvalid}
	if v.expectedPin!=""{raw,e:=hex.DecodeString(v.expectedPin);if e!=nil||len(raw)!=32||hex.EncodeToString(raw)!=v.expectedPin{return v3feed.ErrInvalid}}
	explicitScope:=false
	fs.Visit(func(f *flag.Flag){if f.Name=="expect-scope"{explicitScope=true}})
	if explicitScope&&v.expectedScope==""{return v3feed.ErrInvalid}
	if *symbol==""&&(*iv!="1m"||*session!="regular"||explicitScope||v.expectedPin!=""||*maxAge!=0){return v3feed.ErrInvalid}
	report:=v3DoctorReport{Mode:"read_only_diagnostic",Coverage:"unknown",MaxBarAgeSeconds:*maxAge}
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
	c,e:=v.client(1)
	if e!=nil{return finish("invalid_local_configuration",true)}
	defer c.Close()
	caps,e:=c.Capabilities(ctx)
	if e!=nil{return finish("capabilities_unavailable_or_incompatible",true)}
	report.Capabilities=&caps
	if *symbol==""{return finish("configuration_only",false)}
	if (v3NativeChartPeriod(*iv)||v.intradayAdjustment=="forward")&&!caps.Factors{return finish("factor_service_disabled",true)}
	s,e:=v.open(ctx,*symbol,*iv,0,10000)
	if e!=nil{
		if errors.Is(e,errV3ChartScope){return finish("expected_scope_mismatch",true)}
		if errors.Is(e,errV3ChartPin){return finish("expected_factor_pin_mismatch",true)}
		if errors.Is(e,v3feed.ErrFactors){return finish("factor_unavailable_or_invalid",true)}
		return finish("snapshot_unavailable_or_invalid",true)
	}
	defer s.client.Close()
	report.Adjustment="forward";if s.rawMinute{report.Adjustment="none"}
	report.FactorSHA256=s.pin
	report.ScopeChecked=v.expectedScope!=""
	report.FactorPinChecked=v.expectedPin!=""
	report.Rows=len(s.prior.Bars)
	report.From,report.To=s.prior.Interval.Start,s.prior.Interval.End
	if report.Rows==0{return finish("cache_empty",true)}
	bars,e:=s.bars(ctx,s.prior)
	if e!=nil{return finish("projection_unavailable_or_invalid",true)}
	report.ChartBars=len(bars)
	report.LastBarAt=bars[len(bars)-1].T
	elapsed:=time.Now().UnixMilli()-report.LastBarAt
	if elapsed<0{return finish("projection_unavailable_or_invalid",true)}
	seconds:=elapsed/1000
	report.LastBarAgeSeconds=&seconds
	if *maxAge>0&&elapsed>*maxAge*1000{return finish("last_bar_age_exceeded",true)}
	if *integrity{
		q,e:=c.MinuteIntegrity(ctx,s.prior.Dataset)
		if e!=nil{return finish("minute_integrity_unavailable",true)}
		report.MinuteIntegrity=&q
	}
	return finish("chart_cache_readable",false)
}
