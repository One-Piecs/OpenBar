package main

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"time"

	"candle/market"
	"candle/market/v3feed"
)

// v3ChartFeed is a snapshot-only ordinary chart adapter. No live append,
// history pagination, provider sync or synthetic quote is permitted.
type v3ChartFeed struct {
	base, token string
	extended bool
}

func newV3ChartFeed(extended bool) v3ChartFeed {
	base:=strings.TrimSpace(os.Getenv("OPENBAR_V3_HUB_URL"))
	if base==""{base="http://127.0.0.1:44131"}
	return v3ChartFeed{base:base,token:os.Getenv("LB_HUB_TOKEN"),extended:extended}
}

func (a *application) useV3Hub(sym string)bool{
	return !a.set.HubOff&&!a.set.HubV2&&(market.IsUSStock(sym)||market.IsEastmoney(sym))
}

func (a *application) v3SnapshotChart()bool{
	if a.share==nil{return false}
	_,ok:=a.share.feed.(v3ChartFeed)
	return ok
}

func (v v3ChartFeed) FeedSource()string{return "Longbridge Hub V3 (cache snapshot, not live)"}
var _ market.Feed = v3ChartFeed{}

func v3ChartSymbol(sym string)(string,error){
	ex,code,ok:=strings.Cut(sym,":")
	if !ok||code==""{return "",v3feed.ErrInvalid}
	switch ex{
	case "US":
		return strings.ReplaceAll(code,"-",".")+".US",nil
	case "HKEX":
		code=strings.TrimLeft(code,"0")
		if code!=""{return code+".HK",nil}
	}
	return "",errors.New("Hub V3 snapshot supports US/HK stocks only; explicitly select V2 for other markets")
}

func (v v3ChartFeed) Klines(ctx context.Context,sym,iv string,end int64,limit int)([]market.Bar,error){
	if iv!="1m"||end!=0||limit<1||limit>10000||v.extended&&market.IsUSStock(sym){
		return nil,errors.New("Hub V3 cache snapshot requires regular 1m and no history paging; use explicit V2 for other modes")
	}
	symbol,e:=v3ChartSymbol(sym)
	if e!=nil{return nil,e}
	ctx,cancel:=context.WithTimeout(ctx,30*time.Second)
	defer cancel()
	c,e:=v3feed.New(v.base,v.token,10000)
	if e!=nil{return nil,e}
	defer c.Close()
	raw,pin,e:=c.FetchFactorRecord(ctx,symbol)
	if e!=nil{return nil,e}
	d,i,e:=v3feed.ResolveForwardInput(raw,pin,v3feed.Dataset{Symbol:symbol,Period:"1m",Session:"regular",Adjustment:"none",Source:"longbridge",Basis:"date-v1"},nil,nil,time.Now())
	if e!=nil{return nil,e}
	p,e:=c.Load(ctx,d,i)
	if e!=nil{return nil,e}
	proj,e:=v3feed.ProjectSnapshot(ctx,p,raw,pin,time.Now())
	if e!=nil{return nil,e}
	bars,_,e:=v3NativeBars(proj)
	if e!=nil{return nil,e}
	if len(bars)==0{return nil,errors.New("Hub V3 has no cached rows in the registered factor range")}
	return slices.Clone(bars[max(0,len(bars)-limit):]),ctx.Err()
}

func (v v3ChartFeed) Stream(ctx context.Context,_ string,_ string,_ func(market.Bar,bool,int64))error{
	<-ctx.Done()
	return ctx.Err()
}
func (v v3ChartFeed) Watch(ctx context.Context,_ []string,_ func(market.Ticker))error{
	<-ctx.Done()
	return ctx.Err()
}
func (v v3ChartFeed) Symbols(ctx context.Context,_ ...string)([]market.Symbol,error){
	return nil,errors.New("Hub V3 cache does not serve symbol metadata")
}

// Adopt the entire snapshot once. Do not seed alerts, bootstrap gap recovery,
// start legacy streams or join data from a second factor basis.
func (a *application) loadV3ChartSnapshot(ctx context.Context,f *sharedFeed,v v3ChartFeed,sym,iv string){
	bars,e:=v.Klines(ctx,sym,iv,0,1000)
	if ctx.Err()!=nil{return}
	a.post(func(){
		if ctx.Err()!=nil||a.feeds[f.key]!=f{return}
		a.each(f,func(){
			a.loading=false
			a.atStart=true
			a.streamSource=v.FeedSource()
			if e!=nil{a.bars=nil;a.err=shorten(errText(e),160);return}
			a.bars=slices.Clone(bars)
		})
		if e!=nil{delete(a.feeds,f.key)}
	})
}
