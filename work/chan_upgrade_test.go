package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"candle/market"
)

// The formal f007a136 release uses eight CHAN parameters and right docks.
// Exercise the real settings parser and writer, not just indicator.fix.
func TestChanUpgradeFromV017Settings(t *testing.T) {
	const legacy = `{"ChanPricePane":true,"ChanPriceW":312,"WavePane":true,"WavePaneW":320,"Charts":[{"Symbol":"BTCUSDT","Interval":"1h","Indicators":[{"ID":7,"Kind":"chan","Params":[1,0,1,0,1,0,1,0]}]}]}`
	s:=parseSettings([]byte(legacy))
	check:=func(s settings) {
		t.Helper()
		if !s.ChanPricePane||!s.WavePane||s.ChanPriceBottom||s.WavePaneBottom||s.ChanPriceW!=312||s.WavePaneW!=320{
			t.Fatal("legacy dock configuration changed")
		}
		if len(s.Charts)!=1||len(s.Charts[0].Indicators)!=1{t.Fatal("legacy indicator missing")}
		ind:=s.Charts[0].Indicators[0]
		if ind.ID!=7||ind.Kind!="chan"||len(ind.Params)!=chanParamStorageCount||
			!slices.Equal(ind.Params[:chanParamCount],[]float64{1,0,1,0,1,0,1,0,1,0,0,0,0,0.85,1,0}){
			t.Fatalf("legacy indicator changed: %+v",ind)
		}
		if !slices.Equal(ind.Params[chanParamCount:],[]float64{0,5,3,0}) {
			t.Fatalf("linked defaults changed: %v",ind.Params)
		}
	}
	check(s)
	path:=filepath.Join(t.TempDir(),"settings.json")
	if err:=saveSettings(path,s);err!=nil{t.Fatal(err)}
	check(loadSettings(path))
}

// Verify actual settings-file persistence, not only the in-memory clone/fix
// path. Template changes must not overwrite the original CHAN preference.
func TestChanAdvancedLinkedSettingsRoundTrip(t *testing.T) {
	const legacy = `{"ChanPricePane":true,"ChanPriceW":312,"Charts":[{"Symbol":"BTCUSDT","Interval":"1h","Indicators":[{"ID":7,"Kind":"chan","Params":[1,0,1,0,1,0,1,0,1,0,1,1,3,0.72,0,1]}]}]}`
	s:=parseSettings([]byte(legacy))
	p:=s.Charts[0].Indicators[0].Params
	wantOriginal:=[]float64{1,0,1,0,1,0,1,0,1,0,1,1,3,0.72,0,1}
	if len(p)!=chanParamStorageCount||!slices.Equal(p[:chanParamCount],wantOriginal)||
		!slices.Equal(p[chanParamCount:],[]float64{0,5,3,0}) {t.Fatalf("16-field migration: %v",p)}
	p[chanParamLinkedTemplate]=3
	p[chanParamLinkedHigh],p[chanParamLinkedMid],p[chanParamLinkedLow]=12,9,3
	want:=slices.Clone(p)
	path:=filepath.Join(t.TempDir(),"settings.json")
	if err:=saveSettings(path,s);err!=nil{t.Fatal(err)}
	restored:=loadSettings(path)
	got:=restored.Charts[0].Indicators[0].Params
	if !slices.Equal(got,want) || !restored.ChanPricePane || restored.ChanPriceW!=312 {
		t.Fatalf("custom settings persistence: %v",got)
	}
	if periods,ok:=chanAdvancedLinkedTemplate(got);!ok||periods!=([3]string{"4h","1h","5m"}) {
		t.Fatalf("custom period round trip: %v",periods)
	}
}

// Version-one files from the formal release contain neither publication
// audit nor event arrays nor direction books. No retrospective events
// may be fabricated when such a record is loaded or saved.
func TestChanUpgradeFromV017ForecastFile(t *testing.T) {
	s,bars:=snapshotFixture(t,"long","close-above")
	key:=chanForecastSnapshotKey(s.Symbol,s.Interval,s.Old,s.RTH,s.Side)
	raw,err:=json.Marshal(s)
	if err!=nil{t.Fatal(err)}
	var record map[string]json.RawMessage
	if err=json.Unmarshal(raw,&record);err!=nil{t.Fatal(err)}
	delete(record,"Audit")
	delete(record,"Events")
	ended:=s
	ended.end("stop",s.Last.toMarketBar(),"invalidated")
	raw,err=json.Marshal(ended)
	if err!=nil{t.Fatal(err)}
	var historical map[string]json.RawMessage
	if err=json.Unmarshal(raw,&historical);err!=nil{t.Fatal(err)}
	delete(historical,"Audit")
	delete(historical,"Events")
	file:=map[string]any{"version":1,"entries":map[string]any{key:record},"history":map[string]any{key:[]any{historical}}}
	raw,err=json.Marshal(file)
	if err!=nil{t.Fatal(err)}
	path:=filepath.Join(t.TempDir(),"snapshots.json")
	if err=os.WriteFile(path,raw,0600);err!=nil{t.Fatal(err)}
	var store chanForecastSnapshotStore
	store.load(path)
	if store.loadErr!=nil{t.Fatal(store.loadErr)}
	got:=store.entries[key]
	if got.Audit!=nil||len(got.Events)!=0||len(store.directionBooks)!=0||len(store.history[key])!=1||
		!reflect.DeepEqual(got.selectedSide(),s.selectedSide())||got.Status!=s.Status||got.Through!=s.Through{t.Fatal("legacy snapshot changed")}
	bars=append(bars,market.Bar{T:2000,O:100,H:103,L:99,C:102,V:1})
	if !got.resume(bars)||got.Status!="triggered"||len(got.Events)!=1||got.Events[0].Kind!="condition-met"{
		t.Fatal("legacy snapshot cannot advance normally")
	}
	if err=store.put(key,got);err!=nil{t.Fatal(err)}
	var restored chanForecastSnapshotStore
	restored.load(path)
	if restored.loadErr!=nil{t.Fatal(restored.loadErr)}
	current:=restored.entries[key]
	if current.Audit!=nil||len(current.Events)!=1||len(restored.history[key])!=1||len(restored.history[key][0].Events)!=0{
		t.Fatal("new write fabricated legacy audit or lost history")
	}
}
