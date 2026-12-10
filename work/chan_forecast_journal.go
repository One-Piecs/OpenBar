package main

import (
	"fmt"
	"slices"
	"strings"

	"candle/market"
)

const chanJournalProtocol = "forecast-events-1"

// Immutable publication input; rolling checkpoint fields are separate.
type chanPublicationAudit struct {
	Protocol string
	Count int
	First,Last int64
	Hash uint64
}

// Observations carry the original completed parent OHLCV for a later
// read-only minute review. Bar.T is the bar label, not an execution time.
type chanForecastEvent struct {
	Kind, Reason string
	Bar savedChanBar
}

func(s *chanForecastSnapshot) recordForecastEvent(kind,reason string,b market.Bar){
	for _,e:=range s.Events{
		if e.Kind==kind{return}
	}
	// A copied snapshot must not mutate a previously saved event slice.
	s.Events=append(slices.Clone(s.Events),chanForecastEvent{Kind:kind,Reason:reason,Bar:savedBarFrom(b)})
}

func chanForecastCohort(s chanForecastSnapshot)string{
	f:=s.Forecast
	version:=func(v string)string{if v==""{return "legacy-unversioned"};return v}
	protocol:="legacy-partial"
	if s.Audit!=nil&&s.Audit.Protocol!=""{protocol=s.Audit.Protocol}
	return strings.Join([]string{version(f.ModelVersion),version(f.AnalysisVersion),version(f.ParamVersion),version(f.Regime.Version),protocol}," / ")
}

type chanForecastCohortStats struct {
	Version string
	Records,Active,Terminal,Triggered,Target1,Target2,Stopped,Ambiguous,Expired,Missed,BeforeEntry,DataGap,Other,Partial int
}

// Counts model price events only. No execution, P&L or direction hit rate
// can be inferred from this retained, selectively published record set.
func chanForecastCohorts(records []chanForecastSnapshot)[]chanForecastCohortStats{
	groups:=map[string]*chanForecastCohortStats{}
	seen:=map[string]bool{}
	for _,r:=range records{
		id:=fmt.Sprintf("%s|%d|%d",chanForecastSnapshotKey(r.Symbol,r.Interval,r.Old,r.RTH,r.Side,r.Scope),r.Created,r.Forecast.LastClosedTime)
		if seen[id]{continue}
		seen[id]=true
		version:=chanForecastCohort(r)
		g:=groups[version]
		if g==nil{g=&chanForecastCohortStats{Version:version};groups[version]=g}
		g.Records++
		if r.terminal(){g.Terminal++}else{g.Active++}
		if r.Audit==nil{g.Partial++}
		// Do not infer missing historical trigger/target events from terminal flags.
		for _,e:=range r.Events{
			switch e.Kind{
			case "condition-met":g.Triggered++
			case "target1":g.Target1++
			}
		}
		if !r.terminal(){continue}
		switch r.Reason{
		case "target":g.Target2++
		case "stop":g.Stopped++
		case "entry-stop-same-bar","entry-target-same-bar","stop-target-same-bar":g.Ambiguous++
		case "expired":g.Expired++
		case "entry-missed","target-before-entry":g.Missed++
		case "stop-before-entry":g.BeforeEntry++
		case "history-changed","history-unavailable":g.DataGap++
		default:g.Other++
		}
	}
	out:=make([]chanForecastCohortStats,0,len(groups))
	for _,g:=range groups{out=append(out,*g)}
	slices.SortFunc(out,func(a,b chanForecastCohortStats)int{return strings.Compare(a.Version,b.Version)})
	return out
}
