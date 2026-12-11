package chanlun

import (
	"math"
	"testing"
)

func TestAdvancedConfigIdentity(t *testing.T) {
	c := DefaultAdvancedConfig()
	id, err := c.Identity()
	if err != nil { t.Fatal(err) }
	const want = "80fab0d93d1210b758c13b0377fb1701b4fd70f3a6dd09c55075dd7f76670a46"
	if id.Engine != EngineAdvanced || id.Version != AdvancedAlgorithmVersion || id.ConfigHash != want {
		t.Fatalf("unexpected canonical identity: %+v", id)
	}
	for _, change := range []func(*AdvancedConfig){
		func(x *AdvancedConfig){x.Old=true},
		func(x *AdvancedConfig){x.ZoneMode=ZoneOverSeg},
		func(x *AdvancedConfig){x.Momentum=MomentumPeak},
		func(x *AdvancedConfig){x.Momentum=MomentumFullArea},
		func(x *AdvancedConfig){x.Momentum=MomentumSlope},
		func(x *AdvancedConfig){x.DivergenceThreshold=MinDivergenceThreshold},
		func(x *AdvancedConfig){x.DivergenceThreshold=MaxDivergenceThreshold},
	} {
		x:=c; change(&x)
		got,e:=x.Identity()
		if e!=nil || got.ConfigHash==id.ConfigHash {t.Fatalf("identity did not distinguish %+v: %+v %v",x,got,e)}
		again,e:=x.Identity()
		if e!=nil||again!=got {t.Fatal("identity not deterministic")}
	}
}

func TestAdvancedConfigRejectInvalid(t *testing.T) {
	if _,err:=(AdvancedConfig{}).Identity();err==nil {t.Fatal("zero config accepted")}
	c:=DefaultAdvancedConfig()
	for _,change:=range []func(*AdvancedConfig){
		func(x *AdvancedConfig){x.ZoneMode="auto"},
		func(x *AdvancedConfig){x.Momentum="area"},
		func(x *AdvancedConfig){x.DivergenceThreshold=0.49},
		func(x *AdvancedConfig){x.DivergenceThreshold=0.855},
		func(x *AdvancedConfig){x.DivergenceThreshold=1},
		func(x *AdvancedConfig){x.DivergenceThreshold=math.NaN()},
		func(x *AdvancedConfig){x.DivergenceThreshold=math.Inf(1)},
		func(x *AdvancedConfig){x.DivergenceThreshold=math.Copysign(0,-1)},
		func(x *AdvancedConfig){x.MaxB2Retrace=0},
		func(x *AdvancedConfig){x.MaxB2Retrace=math.NaN()},
		func(x *AdvancedConfig){x.MaxB2Retrace=0.9},
	} {
		x:=c;change(&x)
		id,err:=x.Identity()
		if err==nil||id!=(AlgorithmIdentity{}) {t.Fatalf("invalid config accepted: %+v",x)}
	}
}

func TestChanAdvancedThresholdGrid(t *testing.T) {
	for i:=50;i<=99;i++ {
		x:=float64(i)/100
		if !ValidAdvancedDivergenceThreshold(x){t.Fatalf("rejected legal threshold %.17g",x)}
		if _,e:=(AdvancedConfig{ZoneMode:ZoneNormal,Momentum:MomentumDirectionalArea,DivergenceThreshold:x,MaxB2Retrace:FixedMaxB2Retrace}).Identity();e!=nil{t.Fatal(e)}
	}
	if ValidAdvancedDivergenceThreshold(.855){t.Fatal("accepted off-grid threshold")}
}
