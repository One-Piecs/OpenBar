package main

import (
	"path/filepath"
	"slices"
	"testing"
	"candle/market"
	"candle/pine"
)

func TestMarketChanInteriorRevisionInvalidatesStructure(t *testing.T){
	bars:=closedTestBars(120,60_000)
	k,_:=kindOf(forkChanKind)
	var s series
	s.update(k,[]float64{0},"close",bars,1,pine.Env{},"",nil)
	before:=s.chanInputHash
	bars[10].H+=100
	s.update(k,[]float64{0},"close",bars,1,pine.Env{},"",nil)
	if s.chanInputHash==before||s.from!=0{t.Fatal("interior revision did not force full structure rebuild")}
	bars[10].Session="Pre"
	s.update(k,[]float64{0},"close",bars,1,pine.Env{},"",nil)
	if s.from!=0{t.Fatal("session correction did not rebuild")}
}

func TestMarketChanScopedPlanAndForecastPersistence(t *testing.T){
	bars:=closedTestBars(120,60_000)
	path:=filepath.Join(t.TempDir(),"plans.json")
	var store chanPlanStore
	p:=rebuildChanPlans(bars,false)
	if err:=store.put(path,"US:AAPL","1m",false,false,p,bars,"hub-none");err!=nil{t.Fatal(err)}
	var restored chanPlanStore
	if _,ok:=restored.get(path,"US:AAPL","1m",false,false);ok{t.Fatal("Hub checkpoint leaked into legacy source")}
	if _,ok:=restored.get(path,"US:AAPL","1m",false,false,"hub-forward");ok{t.Fatal("raw checkpoint leaked into adjusted scope")}
	e,ok:=restored.get(path,"US:AAPL","1m",false,false,"hub-none")
	if !ok||!chanCheckpointMatches(bars,e.InputFirst,e.Last.T,e.InputCount,e.InputHash){t.Fatal("scoped checkpoint lost")}
	changed:=slices.Clone(bars)
	changed[5].H+=100
	if chanCheckpointMatches(changed,e.InputFirst,e.Last.T,e.InputCount,e.InputHash){t.Fatal("deep correction accepted")}
	if chanCheckpointMatches(bars[1:],e.InputFirst,e.Last.T,e.InputCount,e.InputHash){t.Fatal("unverifiable truncated window accepted")}

	snap,b:=snapshotFixture(t,"long","close-above")
	snap.Scope="hub-none"
	var f chanForecastSnapshotStore
	fpath:=filepath.Join(t.TempDir(),"forecasts.json")
	f.load(fpath)
	key:=chanForecastSnapshotKey(snap.Symbol,snap.Interval,snap.Old,snap.RTH,snap.Side,snap.Scope)
	if err:=f.put(key,snap);err!=nil{t.Fatal(err)}
	var restoredF chanForecastSnapshotStore
	restoredF.load(fpath)
	if restoredF.loadErr!=nil||len(restoredF.entries)!=1{t.Fatalf("scoped forecast restore failed: %v",restoredF.loadErr)}
	if got:=restoredF.entries[key];got.Scope!="hub-none"||!chanCheckpointMatches(b,got.InputFirst,got.Through,got.InputCount,got.InputHash){t.Fatal("forecast checkpoint lost")}
}

func TestMarketChanSourceSwitchRejectsInFlightPlan(t *testing.T){
	a:=newPlanTestApp(filepath.Join(t.TempDir(),"settings.json"),"US:AAPL","1h")
	a.bars=closedTestBars(120,3_600_000)
	a.cell.marketSource=a.share.beginMarketSource(market.ChartHub)
	var jobs []func()
	a.spawn=func(fn func()){jobs=append(jobs,fn)}
	s:=a.seriesFor(&a.indicators[0])
	if len(jobs)!=1||!s.planBusy{t.Fatalf("expected one plan worker, got %d",len(jobs))}
	a.cell.marketSource=a.share.beginMarketSource(market.ChartFallback)
	jobs[0]()
	if s.planReady||s.planBusy{t.Fatal("old Hub plan survived source switch")}
	if a.chanDataFresh(){t.Fatal("fallback marked trusted")}
	if _,ok:=a.planStore.get(a.chanPlansPath(),a.symbol,a.interval,false,a.chanRTH(),"hub-none");ok{t.Fatal("stale worker persisted")}
}
