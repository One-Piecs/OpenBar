package main

import (
	"time"

	"candle/market"
	"candle/wave"
)

// Only an applied Hub generation can attest the primary adjustment/endpoint.
func (a *application) chanListedHigherFeed(symbol,basis string) market.Feed {
	if a.cell == nil || a.symbol != symbol || a.set.HubOff || (basis!="none" && basis!="forward") { return nil }
	epoch := a.cell.marketSource
	if epoch == nil || epoch.source != market.ChartHub || epoch.endpoint == nil || !epoch.endpointCurrent() { return nil }
	if a.cell.share != nil && a.cell.share.marketSource.Load()!=epoch { return nil }
	feed,ok := a.barFeed(symbol).(market.ChartFeed)
	if !ok || feed.ChartAdjustment(symbol,a.interval)!=basis {return nil}
	return market.PinnedHistory{ChartFeed:feed.WithChartAdjustment(basis).WithChartLowPriority(true).WithChartVendorOHLCV(epoch.vendorOHLCV),Source:market.ChartHub,Endpoint:epoch.endpoint}
}

func chanListedClose(symbol,session,interval string,open int64)(int64,bool){
	if open<=0{return 0,false}
	closeAt,_,ok:=wave.ResolveBarCloseTimeForSession(wave.CalendarForSymbol(symbol),session,interval,time.UnixMilli(open))
	if !ok || closeAt.UnixMilli()<=open {return 0,false}
	return closeAt.UnixMilli(),true
}

func chanForecastAvailableAt(symbol,session,source string,b chanForecastBar,interval string)int64{
	if !b.Open && source=="hub" && market.IsListed(symbol) {
		if closeAt,ok:=chanListedClose(symbol,session,interval,b.T);ok{return closeAt}
	}
	return chanBarAvailableAt(b,interval)
}

// Use trading time for intraday freshness, including the existing 23/5
// clock for US extended hours, rather than inventing another calendar.
func chanListedHigherStale(symbol,session,interval string,last,asOf int64)bool{
	if last<=0 || asOf<last{return true}
	iv,ok:=intervalOf(interval)
	if !ok || iv.ms<=0{return true}
	cal:=wave.LookupCalendar(wave.CalendarForSymbol(symbol))
	if cal.Name=="UNSUPPORTED" {return true}
	start,end:=time.UnixMilli(last),time.UnixMilli(asOf)
	if interval=="1w" || interval=="1M" {return asOf-last>2*iv.ms}
	if end.Sub(start)>14*24*time.Hour {return true}
	local:=start.In(cal.Loc)
	first:=time.Date(local.Year(),local.Month(),local.Day(),12,0,0,0,cal.Loc)
	local=end.In(cal.Loc)
	final:=time.Date(local.Year(),local.Month(),local.Day(),12,0,0,0,cal.Loc)
	if interval=="1d" {
		count:=0
		for d:=first;!d.After(final);d=d.AddDate(0,0,1) {
			if w,open:=cal.SessionWindowFor(d);open && w.Close.After(start) && !w.Close.After(end){count++}
		}
		return count>2
	}
	var elapsed time.Duration
	add:=func(lo,hi time.Time){
		if lo.Before(start){lo=start}
		if hi.After(end){hi=end}
		if hi.After(lo){elapsed+=hi.Sub(lo)}
	}
	if cal.Name=="XNYS" && session=="eth" {
		for hour:=start.UTC().Truncate(time.Hour);hour.Before(end);hour=hour.Add(time.Hour){
			closeAt,_,ok:=wave.ResolveBarCloseTimeForSession(cal.Name,session,"1h",hour)
			if ok {add(hour,closeAt)}
		}
	} else {
		for d:=first;!d.After(final);d=d.AddDate(0,0,1){
			w,open:=cal.SessionWindowFor(d)
			if !open {continue}
			if w.HasBreak {add(w.Open,w.BreakStart);add(w.BreakEnd,w.Close)} else {add(w.Open,w.Close)}
		}
	}
	return elapsed.Milliseconds()>2*iv.ms
}

func chanListedHigherResult(rows []market.Bar,symbol,session,interval string,asOf int64,old bool)chanHigher{
	result:=chanHigher{Interval:interval,Status:"insufficient"}
	if asOf<=0{return result}
	bars:=make([]market.Bar,0,len(rows))
	var previous int64
	for _,b:=range rows{
		if !chanBarValidOHLCV(b) || b.T<=previous {return chanHigher{Interval:interval,Status:"error"}}
		previous=b.T
		if b.T>=asOf {break}
		closeAt,ok:=chanListedClose(symbol,session,interval,b.T)
		if !ok {
			bars=bars[:0]
			result.AsOf=0
			continue
		}
		if closeAt>asOf {break}
		bars=append(bars,b)
		result.AsOf=closeAt
	}
	result.Bars=len(bars)
	if len(bars)<35{return result}
	if chanListedHigherStale(symbol,session,interval,result.AsOf,asOf){
		result.Status="stale"
		return result
	}
	b:=assessChan(bars,analyzeChan(bars,old))
	structural:=b.Factors[0]+b.Factors[1]+b.Factors[2]
	if structural>0 {result.Direction=1} else if structural<0 {result.Direction=-1}
	result.Status="ready"
	return result
}
