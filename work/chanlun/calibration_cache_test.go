package chanlun

import (
	"slices"
	"testing"
)

func TestCalibrationAppendMatchesFull(t *testing.T){
	bars:=benchmarkHistory(600)
	for _,old:=range []bool{false,true}{
		var cache CalibrationCache
		previous:=bars[:0]
		for _,n:=range []int{0,59,71,72,73,83,84,100,240,241,252,480,600,600,200,600}{
			input:=bars[:n]
			current:=Assess(input,Analyze(input,old))
			got,next:=CalibrateAppend(input,old,current,cache,previous)
			if want:=Calibrate(input,old,current);got!=want{t.Fatalf("old=%t n=%d got=%+v want=%+v",old,n,got,want)}
			cache,previous=next,input
		}
		corrected:=slices.Clone(bars)
		corrected[30].C+=.125
		current:=Assess(corrected,Analyze(corrected,old))
		got,next:=CalibrateAppend(corrected,old,current,cache,previous)
		if got!=Calibrate(corrected,old,current){t.Fatal("historical correction reused old observations")}
		got,_=CalibrateAppend(corrected,!old,Assess(corrected,Analyze(corrected,!old)),next,corrected)
		if got!=Calibrate(corrected,!old,Assess(corrected,Analyze(corrected,!old))){t.Fatal("pen mode leaked into cache")}
	}
}

func BenchmarkChanCalibrationAppend(b *testing.B){
	bars:=benchmarkHistory(2400)
	prior:=bars[:2388]
	current:=Assess(bars,Analyze(bars,false))
	_,cache:=CalibrateAppend(prior,false,Assess(prior,Analyze(prior,false)),CalibrationCache{},nil)
	b.Run("Full",func(b *testing.B){
		b.ReportAllocs()
		for i:=0;i<b.N;i++{_ = Calibrate(bars,false,current)}
	})
	b.Run("Append12",func(b *testing.B){
		b.ReportAllocs()
		for i:=0;i<b.N;i++{_,_=CalibrateAppend(bars,false,current,cache,prior)}
	})
	b.Run("Unchanged",func(b *testing.B){
		_,ready:=CalibrateAppend(bars,false,current,cache,prior)
		b.ReportAllocs()
		b.ResetTimer()
		for i:=0;i<b.N;i++{_,_=CalibrateAppend(bars,false,current,ready,bars)}
	})
}
