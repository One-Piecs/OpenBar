package main

import (
	"candle/pine"
	"math"
	"reflect"
	"slices"
	"testing"
)

func TestChanAdvancedReservedParams(t *testing.T) {
	k,_:=kindOf("chan")
	if chanLegacyParamCount!=10||chanParamCount!=16||len(k.params)!=chanParamCount {t.Fatal("parameter indices changed")}
	want:=[]float64{0,1,1,1,1,1,1,1,1,0,0,0,0,0.85,1,0}
	ind:=newIndicator(k,7,nil)
	if !slices.Equal(ind.Params,want){t.Fatalf("defaults %v",ind.Params)}
	if len(chanVisibleParamDefs(k))!=10||!slices.Equal(k.switches(),[]int{1,2,3,4,5,6,7,8,9}){t.Fatal("unfinished controls exposed or Legacy switches changed")}
	old:=[]float64{1,0,1,0,1,0,1,0,1,0}
	legacy:=indicator{ID:8,Kind:"chan",Params:slices.Clone(old)}
	if !legacy.fix()||!slices.Equal(legacy.Params[:10],old)||!slices.Equal(legacy.Params[10:],want[10:]){t.Fatal("legacy migration changed")}
	for _,bad:=range []float64{-1,0.5,2,99,math.NaN(),math.Inf(1)}{
		x:=cloneIndicator(ind);x.Params[chanParamEngine]=bad
		if !x.fix()||x.Params[chanParamEngine]!=0||!slices.Equal(x.Params[:10],want[:10]){t.Fatalf("unsafe engine migration: %v",bad)}
	}
	for _,field:=range []int{chanParamZoneMode,chanParamMomentum,chanParamDivergenceThreshold,chanParamShowBSP,chanParamShowCandidate}{
		x:=cloneIndicator(ind);x.Params[chanParamEngine]=1;x.Params[field]=math.Inf(1)
		if !x.fix()||x.Params[chanParamEngine]!=0||x.Params[field]!=want[field]{t.Fatalf("invalid tail %d: %v",field,x.Params)}
	}
	// A valid stored preference round-trips without activating any Advanced UI
	// or engine, which does not exist in this phase.
	x:=cloneIndicator(ind);x.Params[chanParamEngine]=1;x.Params[chanParamZoneMode]=1
	x.Params[chanParamMomentum]=3;x.Params[chanParamDivergenceThreshold]=0.72
	x.Params[chanParamShowBSP]=0;x.Params[chanParamShowCandidate]=1
	expected:=slices.Clone(x.Params)
	if !x.fix()||!slices.Equal(x.Params,expected){t.Fatal("valid preference lost")}
	copyInd:=cloneIndicator(x);copyInd.Params[chanParamEngine]=0
	if x.Params[chanParamEngine]!=1||ind.Params[chanParamEngine]!=0{t.Fatal("clone aliased params")}
	s:=settings{Templates:[]indTemplate{{Name:"legacy",Indicators:[]indicator{{ID:8,Kind:"chan",Params:slices.Clone(old)}}},{Name:"reserved",Indicators:[]indicator{x}}}}
	fixKept(&s)
	if !slices.Equal(s.Templates[0].Indicators[0].Params[:10],old)||!slices.Equal(s.Templates[1].Indicators[0].Params,expected){t.Fatal("template migration failed")}
	if ind.paramText()!=x.paramText(){t.Fatal("reserved settings leaked into legend")}
}

func TestChanAdvancedTailDoesNotInvalidateLegacy(t *testing.T) {
	k,_:=kindOf("chan");ind:=newIndicator(k,1,nil)
	bars:=barsOfCloses(10,11,12,11,10,13,14,12)
	var s series
	s.update(k,ind.Params,"close",bars,1,pine.Env{},"",nil)
	state:=s.chanSeriesState
	structure,bias,div:=s.structure,s.bias,s.divergenceSignals
	oldHash:=s.chanInputHash
	// A marker on the cached value detects a recomputation even if deterministic.
	s.from=-17
	for _,mode:=range []float64{1,0,1,0}{
		ind.Params[chanParamEngine]=mode
		ind.Params[chanParamMomentum]=mode*3
		s.update(k,ind.Params,"close",bars,1,pine.Env{},"",nil)
		if s.from!=-17||s.chanSeriesState!=state||s.chanInputHash!=oldHash||
			!reflect.DeepEqual(s.structure,structure)||s.bias!=bias||!reflect.DeepEqual(s.divergenceSignals,div){
			t.Fatal("Advanced display preference invalidated Legacy")
		}
	}
	bars[2].H+=1
	s.update(k,ind.Params,"close",bars,1,pine.Env{},"",nil)
	if s.from==-17||s.chanInputHash==oldHash{t.Fatal("real historical correction ignored")}
}
