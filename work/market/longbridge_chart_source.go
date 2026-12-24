package market

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
)

// ChartSource is the outer provider boundary. The existing fallback Feed
// may itself have backup providers; their original behavior is unchanged.
type ChartSource uint8

const (
	ChartHub ChartSource = iota+1
	ChartFallback
	ChartSecondary
	ChartTDX
)

// ChartKlinesAt never silently switches source. A history page belongs
// to the same provider as its seed and live stream.
func (h Longbridge) ChartKlinesAt(ctx context.Context,symbol,interval string,end int64,limit int,source ChartSource)([]Bar,error){
	if source != ChartHub {
		if fallback, ok := h.autoAShareChart(symbol); ok {
			return h.aShareChartKlines(ctx, fallback, symbol, interval, end, limit, source)
		}
	}
	switch source {
	case ChartHub:
		if h.VendorOHLCV && end==0 {
			return h.FreshKlines(ctx,symbol,interval,limit)
		}
		return h.hubKlines(ctx,symbol,interval,end,limit)
	case ChartFallback:
		switch f:=h.Fallback.(type){
		case Yahoo:
			f.Backup,f.rest=nil,nil
			return f.klines(ctx,symbol,interval,end,limit)
		case Eastmoney:
			f.chartNoTencent=true
			return f.Klines(ctx,symbol,interval,end,limit)
		default:
			if h.Fallback!=nil{return h.Fallback.Klines(ctx,symbol,interval,end,limit)}
		}
	case ChartSecondary:
		switch f:=h.Fallback.(type){
		case Yahoo:
			if f.Backup!=nil && f.Backup.Has(symbol){return f.Backup.Klines(ctx,symbol,interval,end,limit)}
		case Eastmoney:
			if bars,_:=f.tencent();bars!=""{
				in,err:=f.market(symbol)
				if err!=nil{return nil,err}
				rows,err:=f.tencentKlines(ctx,in,interval,end,limit)
				if err!=nil{return nil,err}
				if end>0{rows=slices.DeleteFunc(rows,func(b Bar)bool{return b.T>end})}
				return rows[max(0,len(rows)-limit):],nil
			}
		}
	}
	return nil,fmt.Errorf("chart source unavailable")
}

func (h Longbridge) ChartSeed(ctx context.Context,symbol,interval string)([]Bar,ChartSource,error){
	return h.chartSeedFrom(ctx,symbol,interval,h.ChartSourceOrder(symbol,interval))
}

// ChartSeedWithStatus distinguishes a display-only Hub bootstrap from
// a verified vendor seed. Only the primary chart consumes pending seeds.
func(h Longbridge)ChartSeedWithStatus(ctx context.Context,symbol,interval string,diagnose ...func(string))([]Bar,ChartSource,bool,error){
	return h.chartSeedFromWithStatus(ctx,symbol,interval,h.ChartSourceOrder(symbol,interval),diagnose...)
}

// FreshChartSeed retries smaller official pages within one bounded budget.
// A large-page failure is not evidence that small vendor reads are unavailable.
func(h Longbridge)FreshChartSeed(ctx context.Context,symbol,interval string,limit int)([]Bar,error){
	ctx,cancel:=context.WithTimeout(ctx,12*time.Second)
	defer cancel()
	var failures error
	previous:=0
	for _,count:=range []int{limit,min(limit,200),min(limit,20)}{
		if count<=0||count==previous{continue}
		previous=count
		q,stop:=context.WithTimeout(ctx,5*time.Second)
		rows,err:=h.FreshKlines(q,symbol,interval,count)
		stop()
		if err==nil&&len(rows)>0{return rows,nil}
		if err==nil{err=fmt.Errorf("empty fresh chart seed")}
		failures=errors.Join(failures,err)
		var status hubStatusError
		if ctx.Err()!=nil||errors.Is(err,errHubUnverifiedCandles)||
			(errors.As(err,&status)&&status.status==429){break}
	}
	return nil,failures
}

// A vendor page rejection is a data-scope failure, not evidence
// that the provider is unavailable. Only the chart seed boundary may
// request a smaller independently verified page. Pinned history callers
// still receive the original error, and adjusted streaming is unchanged.
func(h Longbridge)chartSeedAt(ctx context.Context,symbol,interval string,source ChartSource)([]Bar,error){
	if source==ChartHub{ctx=withHistoryEndpoint(ctx)}
	rows,err:=h.ChartKlinesAt(ctx,symbol,interval,0,1000,source)
	if source!=ChartHub||h.VendorOHLCV||!chartVendorPageRejected(err)||ctx.Err()!=nil{return rows,err}
	if _,ok:=ParseInterval(interval);!ok{return rows,err}
	ctx,cancel:=context.WithTimeout(ctx,10*time.Second)
	defer cancel()
	var failures error=err
	for _,count:=range []int{500,200}{
		if ctx.Err()!=nil{break}
		q,stop:=context.WithTimeout(ctx,5*time.Second)
		rows,err=h.shortChartSeed(q,symbol,interval,count)
		stop()
		if err==nil&&len(rows)>0{return rows,nil}
		if err==nil{err=fmt.Errorf("empty fresh chart seed")}
		failures=errors.Join(failures,err)
		if !chartVendorPageRejected(err){break}
	}
	return nil,failures
}
func chartVendorPageRejected(err error)bool{
	var status hubStatusError
	return errors.As(err,&status)&&status.status==502&&status.code=="INVALID_VENDOR_CANDLES"&&status.upstreamCode==0
}

// shortChartSeed bounds the number of base rows, not output buckets.
// A single independently verified native page is sufficient for a chart
// bootstrap; it is not a complete-history guarantee.
func(h Longbridge)shortChartSeed(ctx context.Context,symbol,interval string,count int)([]Bar,error){
	in,ok:=InstrumentOf(symbol)
	if !ok{return nil,fmt.Errorf("unsupported market")}
	if slices.Contains(hubPeriods,interval){return h.freshChartSeedPage(ctx,symbol,interval,count)}
	if g,ok:=calendarGrouping(interval,in.clock());ok{
		raw,err:=h.freshChartSeedPage(ctx,symbol,g.base,count)
		if err!=nil{return nil,err}
		// Never build a recovery bucket across a missing base period.
		// For daily bases, conservatively treat every missing weekday as
		// a boundary, including possible holidays. No holiday is inferred.
		raw=shortSeedCalendarSuffix(raw,g)
		return discardShortSeedFirstBucket(g.group(raw)),nil
	}
	g,grouped,err:=groupingOf(interval,hubPeriods,in.clock())
	if err!=nil||!grouped||!g.iv.Intraday(){return nil,fmt.Errorf("unsupported interval")}
	raw,err:=h.freshChartSeedPage(ctx,symbol,"1m",count)
	if err!=nil{return nil,err}
	if len(raw)==0{return nil,nil}
	// Keep the most recent uninterrupted minute sequence. A session
	// break is also a boundary; do not guess missing trade minutes.
	start:=0
	for j:=1;j<len(raw);j++{if raw[j].T-raw[j-1].T!=60_000{start=j}}
	return discardShortSeedFirstBucket(groupHubIntraday(in,g,raw[start:])),nil
}
func shortSeedCalendarSuffix(raw []Bar,g grouping)[]Bar{
	start:=0
	base,_:=ParseInterval(g.base)
	for j:=1;j<len(raw);j++{
		prev:=time.UnixMilli(base.bucket(raw[j-1].T+g.shift,g.loc,g.weekdays)).In(g.loc)
		next:=prev.AddDate(0,0,1)
		switch g.iv.Unit{
		case 'M': next=prev.AddDate(0,1,0)
		case 'w': next=prev.AddDate(0,0,7)
		case 'd':
			for next.Weekday()==time.Saturday||next.Weekday()==time.Sunday{next=next.AddDate(0,0,1)}
		}
		if base.bucket(raw[j].T+g.shift,g.loc,g.weekdays)!=next.UnixMilli(){start=j}
	}
	return raw[start:]
}
func discardShortSeedFirstBucket(bars []Bar)[]Bar{
	if len(bars)<=1{return nil}
	return bars[1:]
}

func(h Longbridge)chartSeedFromWithStatus(ctx context.Context,symbol,interval string,sources []ChartSource,diagnose ...func(string))([]Bar,ChartSource,bool,error){
	return h.chartSeedWithCachePolicy(ctx,symbol,interval,sources,true,diagnose...)
}

func(h Longbridge)chartSeedWithCachePolicy(ctx context.Context,symbol,interval string,sources []ChartSource,allowCachedHub bool,diagnose ...func(string))([]Bar,ChartSource,bool,error){
	report:=func(err error){
		if err!=nil&&ctx.Err()==nil&&len(diagnose)>0&&diagnose[0]!=nil{diagnose[0](HubDiagnostic(err))}
	}
	var failures error
	for _,source:=range sources{
		if ctx.Err()!=nil{return nil,source,false,ctx.Err()}
		if source==ChartHub&&h.VendorOHLCV{
			rows,err:=h.FreshChartSeed(ctx,symbol,interval,1000)
			if err==nil&&len(rows)>0{return rows,source,true,nil}
			failures=errors.Join(failures,err)
			report(err)
			// Bootstrapping a chart or reseeding an existing Hub generation
			// may use a pending cache seed. Promotion from a working fallback
			// must wait for verified vendor history, or it can oscillate.
			if !allowCachedHub{continue}
			// A valid ordinary Hub seed is still useful for display while
			// waiting for fresh data. Never call it verified or merge it
			// into the eventual official replacement.
			q,stop:=context.WithTimeout(ctx,8*time.Second)
			rows,err=h.hubKlines(q,symbol,interval,0,200)
			stop()
			if err==nil&&len(rows)>0{return rows,source,false,nil}
			failures=errors.Join(failures,err)
			report(err)
			continue
		}
		rows,err:=h.chartSeedAt(ctx,symbol,interval,source)
		if err==nil&&len(rows)>0{return rows,source,true,nil}
		if err==nil{err=fmt.Errorf("empty chart seed")}
		failures=errors.Join(failures,err)
		if source==ChartHub{report(err)}
	}
	if failures==nil{failures=fmt.Errorf("chart seed unavailable")}
	return nil,0,false,failures
}

func(h Longbridge)chartSeedFrom(ctx context.Context,symbol,interval string,sources []ChartSource)([]Bar,ChartSource,error){
	var err error
	for _,source:=range sources{
		rows,e:=h.chartSeedAt(ctx,symbol,interval,source)
		if e==nil&&len(rows)>0{return rows,source,nil}
		if ctx.Err()!=nil{return nil,source,ctx.Err()}
		if e==nil{e=fmt.Errorf("empty chart seed")}
		err=errors.Join(err,e)
	}
	return nil,0,err
}

// Only the primary chart route uses this strict secondary-provider path.
func(h Longbridge)streamFallbackAt(ctx context.Context,symbol,interval string,source ChartSource,fn func(Bar,bool,int64))error{
	if fallback, ok := h.autoAShareChart(symbol); ok {
		return h.streamAShareChartFallback(ctx, fallback, symbol, interval, source, fn)
	}
	switch f:=h.Fallback.(type){
	case Yahoo:
		if source==ChartFallback{
			f.Backup,f.rest=nil,nil
			return f.stream(ctx,symbol,interval,fn)
		}
		if source==ChartSecondary&&f.Backup!=nil&&f.Backup.Has(symbol){
			return f.Backup.Stream(ctx,symbol,interval,fn)
		}
	case Eastmoney:
		if source==ChartFallback{
			f.chartNoTencent=true
			return f.Stream(ctx,symbol,interval,fn)
		}
		if source==ChartSecondary{
			for ctx.Err()==nil{
				rows,err:=h.ChartKlinesAt(ctx,symbol,interval,0,2,source)
				if err!=nil{return err}
				for _,b:=range rows{fn(b,false,time.Now().UnixMilli())}
				select{case <-ctx.Done():return ctx.Err();case <-time.After(5*time.Second):}
			}
			return ctx.Err()
		}
	default:
		if source==ChartFallback&&h.Fallback!=nil{return h.Fallback.Stream(ctx,symbol,interval,fn)}
	}
	return fmt.Errorf("fallback chart source unavailable")
}

// UseVendorOHLCV applies the strict policy only to raw native minute
// periods. Adjusted histories must never be spliced with raw pushes.
func(h Longbridge) UseVendorOHLCV(symbol,interval string)bool{
	iv,ok:=ParseInterval(interval)
	return HubSupportsSymbol(symbol)&&ok&&iv.Intraday()&&slices.Contains(hubPeriods,interval)&&h.adjustForPeriod(symbol,interval)=="none"
}

type ChartStreamHooks struct {
	// Activity is only a pull hint, not an OHLCV update.
	Activity func()
	// Forming is display-only Hub aggregation. A zero bar clears it.
	Forming func(Bar,int64)
	// FormingOrdered carries reliable socket ordering for display only.
	// Existing callers of Forming remain compatible.
	FormingOrdered func(Bar,int64,CandleStreamOrder)

	// Connection reports subscription readiness separately from canonical bars.
	Connection func(ChartSource,bool)
	Bar func(ChartSource,Bar,bool,int64)
	Preview func(CandlePricePreview)
	Repair func()
	Correction func([]Bar)
	Integrity func(CandleIntegrityNotice)
	Switch func(ChartSource,[]Bar)
	SwitchSeed func(ChartSource,[]Bar,bool) // verified flag for the primary chart
	Endpoint *ChartEndpointScope // applied seed identity
	SwitchEpoch func(ChartSource,[]Bar,bool,*ChartEndpointScope) // replacement seed and identity, committed together
	Diagnostic func(string) // sanitized failure information, not raw credentials
}

// StreamChart changes provider only after retrieving a replacement seed.
// A provider transition is a series replacement, never an additive merge.
// Ordinary Feed.Stream remains compatible for other upstream consumers.
func (h Longbridge) StreamChart(ctx context.Context,symbol,interval string,source ChartSource,hooks ChartStreamHooks)error{
	if hooks.Bar==nil || (hooks.Switch==nil&&hooks.SwitchSeed==nil&&hooks.SwitchEpoch==nil){return fmt.Errorf("chart stream callbacks required")}
	// The history basis also controls the live path, including US daily.
	h.Adjust=h.adjustForPeriod(symbol,interval)
	order := h.ChartSourceOrder(symbol, interval)
	_, autoAShare := h.autoAShareChart(symbol)
	var failed map[ChartSource]bool
	if autoAShare {
		failed = make(map[ChartSource]bool)
	}
	scope := hooks.Endpoint
	switchTo:=func(sources ...ChartSource)error{
		var rows []Bar
		var next ChartSource
		var err error
		verified:=true
		var nextScope *ChartEndpointScope
		seedCtx := ctx
		if hooks.SwitchEpoch != nil {
			nextScope = &ChartEndpointScope{}
			seedCtx = nextScope.Context(ctx)
		}
		if hooks.SwitchSeed!=nil || hooks.SwitchEpoch!=nil{
			rows,next,verified,err=h.chartSeedWithCachePolicy(seedCtx,symbol,interval,sources,source==ChartHub,hooks.Diagnostic)
		}else{
			rows,next,err=h.chartSeedFrom(seedCtx,symbol,interval,sources)
		}
		if err!=nil{return err}
		if ctx.Err()!=nil{return ctx.Err()}
		if next != ChartHub { nextScope = nil }
		if !nextScope.Current() { return errHubResync }
		if hooks.SwitchEpoch!=nil{hooks.SwitchEpoch(next,rows,verified,nextScope)}else if hooks.SwitchSeed!=nil{hooks.SwitchSeed(next,rows,verified)}else{hooks.Switch(next,rows)}
		source, scope = next, nextScope
		return nil
	}
	for ctx.Err()==nil {
		switch source {
		case ChartHub:
			// A retired endpoint needs a complete replacement seed even if
			// the provider enum is still ChartHub. Do not append across it.
			if !scope.Current() && hooks.SwitchEpoch != nil {
				if err := switchTo(order...); err != nil { return err }
				continue
			}
			hubCtx := scope.Context(ctx)
			correction,integrity:=hooks.Correction,hooks.Integrity
			repair:=hooks.Repair
			if h.VendorOHLCV {
				// Local aggregation uncertainty is not uncertainty of our
				// independently fetched vendor series. Hints still requery.
				correction,integrity=nil,nil
				repair=hooks.Activity // local audit mismatches need a bounded pull, not full-page fanout
			}
			var forming func(Bar,int64,CandleStreamOrder)
			if h.VendorOHLCV{
				forming=hooks.FormingOrdered
				if forming==nil&&hooks.Forming!=nil{forming=func(b Bar,at int64,_ CandleStreamOrder){hooks.Forming(b,at)}}
			}
			err:=h.hubStreamEventsReadyOrderedForming(hubCtx,symbol,interval,func(b Bar,closed bool,at int64){
				if h.VendorOHLCV {
					if hooks.Activity!=nil{hooks.Activity()}
					return
				}
				hooks.Bar(ChartHub,b,closed,at)
			},repair,correction,integrity,func(){
				if hooks.Connection!=nil{hooks.Connection(ChartHub,true)}
			},forming,hooks.Preview)
			if forming!=nil{forming(Bar{},0,CandleStreamOrder{})}
			if hooks.Connection!=nil{hooks.Connection(ChartHub,false)}
			if hooks.Preview!=nil{hooks.Preview(CandlePricePreview{})}
			if ctx.Err()!=nil{return ctx.Err()}
			if !scope.Current() && hooks.SwitchEpoch != nil {
				if err := switchTo(order...); err != nil { return err }
				continue
			}
			if err==nil || errors.Is(err,errHubResync){return err}
			if hooks.Diagnostic!=nil{hooks.Diagnostic(HubDiagnostic(err))}
			if h.VendorOHLCV {
				// A broken aggregation socket does not disprove the official
				// REST data path. Retain the source and let the chart's single
				// recovery worker continue when a fresh probe succeeds.
				probe,cancel:=context.WithTimeout(hubCtx,8*time.Second)
				rows,probeErr:=h.FreshKlines(probe,symbol,interval,2)
				cancel()
				if probeErr==nil&&len(rows)>0{return errHubResync}
				if hooks.Diagnostic!=nil{hooks.Diagnostic(HubDiagnostic(probeErr))}
				// A cached Hub read proves the route is still serving this
				// series, not that its candles are fresh. Keep the current
				// chart and its stale-data gate; do not replace its OHLCV.
				probe,cancel=context.WithTimeout(hubCtx,5*time.Second)
				rows,probeErr=h.hubKlines(probe,symbol,interval,0,2)
				cancel()
				if probeErr==nil&&len(rows)>0{return errHubResync}
			}
			if !scope.Current() && hooks.SwitchEpoch != nil {
				if err := switchTo(order...); err != nil { return err }
				continue
			}
			fallbacks := order[1:]
			if autoAShare {
				fallbacks = aShareRecoverySources(order, source, false, failed)
			}
			if switchErr:=switchTo(fallbacks...);switchErr!=nil{return err}
		case ChartFallback,ChartSecondary,ChartTDX:
			current:=source
			fallback,cancel:=context.WithTimeout(ctx,30*time.Second)
			streamErr:=h.streamFallbackAt(fallback,symbol,interval,current,func(b Bar,closed bool,at int64){
				if fallback.Err()==nil{hooks.Bar(current,b,closed,at)}
			})
			timedOut:=fallback.Err()!=nil
			cancel()
			if ctx.Err()!=nil{return ctx.Err()}
			if autoAShare {
				candidates := aShareRecoverySources(order, current, timedOut || streamErr == nil, failed)
				if err := switchTo(candidates...); err != nil && !timedOut && streamErr != nil {
					return streamErr
				}
			}else if current==ChartSecondary{
				_ = switchTo(ChartHub,ChartFallback)
			}else if streamErr!=nil&&!timedOut{
				_ = switchTo(ChartHub,ChartSecondary)
			}else{
				_ = switchTo(ChartHub)
			}
			select{case <-ctx.Done():return ctx.Err();case <-time.After(time.Second):}
		default:
			return fmt.Errorf("unknown chart source")
		}
	}
	return ctx.Err()
}
