package market

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// ChartSource is the outer provider boundary. The existing fallback Feed
// may itself have backup providers; their original behavior is unchanged.
type ChartSource uint8

const (
	ChartHub ChartSource = iota+1
	ChartFallback
)

// ChartKlinesAt never silently switches source. A history page belongs
// to the same provider as its seed and live stream.
func (h Longbridge) ChartKlinesAt(ctx context.Context,symbol,interval string,end int64,limit int,source ChartSource)([]Bar,error){
	switch source {
	case ChartHub:
		return h.hubKlines(ctx,symbol,interval,end,limit)
	case ChartFallback:
		if h.Fallback!=nil{return h.Fallback.Klines(ctx,symbol,interval,end,limit)}
	}
	return nil,fmt.Errorf("chart source unavailable")
}

func (h Longbridge) ChartSeed(ctx context.Context,symbol,interval string)([]Bar,ChartSource,error){
	rows,err:=h.ChartKlinesAt(ctx,symbol,interval,0,1000,ChartHub)
	if err==nil || ctx.Err()!=nil{return rows,ChartHub,err}
	rows,err=h.ChartKlinesAt(ctx,symbol,interval,0,1000,ChartFallback)
	return rows,ChartFallback,err
}

type ChartStreamHooks struct {
	Bar func(ChartSource,Bar,bool,int64)
	Preview func(CandlePricePreview)
	Repair func()
	Correction func([]Bar)
	Integrity func(CandleIntegrityNotice)
	Switch func(ChartSource,[]Bar)
}

// StreamChart changes provider only after retrieving a replacement seed.
// A provider transition is a series replacement, never an additive merge.
// Ordinary Feed.Stream remains compatible for other upstream consumers.
func (h Longbridge) StreamChart(ctx context.Context,symbol,interval string,source ChartSource,hooks ChartStreamHooks)error{
	if hooks.Bar==nil || hooks.Switch==nil{return fmt.Errorf("chart stream callbacks required")}
	// The history basis also controls the live path, including US daily.
	h.Adjust=h.adjustForPeriod(symbol,interval)
	switchTo:=func(next ChartSource)error{
		rows,err:=h.ChartKlinesAt(ctx,symbol,interval,0,1000,next)
		if err!=nil{return err}
		if len(rows)==0{return fmt.Errorf("empty replacement chart seed")}
		if ctx.Err()!=nil{return ctx.Err()}
		hooks.Switch(next,rows)
		source=next
		return nil
	}
	for ctx.Err()==nil {
		switch source {
		case ChartHub:
			err:=h.hubStreamEvents(ctx,symbol,interval,func(b Bar,closed bool,at int64){hooks.Bar(ChartHub,b,closed,at)},hooks.Repair,hooks.Correction,hooks.Integrity,hooks.Preview)
			if hooks.Preview!=nil{hooks.Preview(CandlePricePreview{})}
			if ctx.Err()!=nil{return ctx.Err()}
			if err==nil || errors.Is(err,errHubResync){return err}
			if switchErr:=switchTo(ChartFallback);switchErr!=nil{return err}
		case ChartFallback:
			if h.Fallback==nil{return fmt.Errorf("fallback unavailable")}
			fallback,cancel:=context.WithTimeout(ctx,30*time.Second)
			_ = h.Fallback.Stream(fallback,symbol,interval,func(b Bar,closed bool,at int64){
				if fallback.Err()==nil{hooks.Bar(ChartFallback,b,closed,at)}
			})
			cancel()
			if ctx.Err()!=nil{return ctx.Err()}
			_ = switchTo(ChartHub) // remain on fallback if no complete seed
			select{case <-ctx.Done():return ctx.Err();case <-time.After(time.Second):}
		default:
			return fmt.Errorf("unknown chart source")
		}
	}
	return ctx.Err()
}
