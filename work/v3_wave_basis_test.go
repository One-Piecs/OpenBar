package main

import(
	"testing"
	"candle/market"
	"candle/pine"
)
func TestV3WaveMixedPriceBasisFailsClosed(t *testing.T){
	a:=testApp()
	a.set.HubOff,a.set.HubV2=false,false
	a.waveFeed=func(string)market.Feed{return v3ChartFeed{}}
	if !a.v3MixedWaveBasis("US:AAPL")||waveAdjustmentForInterval(a,"US:AAPL","1h")!="none"||waveAdjustmentForInterval(a,"US:AAPL","1d")!="forward"{t.Fatal("incorrect basis")}
	bars:=fakeBars(100,60000)
	env,key:=a.attachWaveAlertFullEnv("US:AAPL","1m",bars,pine.Env{},"test")
	if env.WaveMode!="full"||len(env.WaveStates)!=0||key!="test|full=basis_mismatch"{t.Fatal(key)}
	a.waveFeed=func(string)market.Feed{return v3ChartFeed{intradayAdjustment:"forward"}}
	if a.v3MixedWaveBasis("US:AAPL")||waveAdjustmentForInterval(a,"US:AAPL","1h")!="forward"{t.Fatal("explicit forward not preserved")}
	a.waveFeed=func(string)market.Feed{return market.Yahoo{}}
	if a.v3MixedWaveBasis("US:AAPL"){t.Fatal("legacy feed blocked")}
}
