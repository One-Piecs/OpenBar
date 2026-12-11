package main

import (
	"candle/chanlun"
	"log"
	"math"
)

// Preserve every pre-M0 parameter index. Linked template UI/storage is M3.
const chanLegacyParamCount = 10

const (
	chanParamEngine = chanLegacyParamCount + iota
	chanParamZoneMode
	chanParamMomentum
	chanParamDivergenceThreshold
	chanParamShowBSP
	chanParamShowCandidate
	chanParamCount
)

// Until M3 exposes a real Advanced result, keep reserved inputs out of all
// settings/legend controls. Persisted values are not a runtime mode switch.
func chanVisibleParamDefs(k *indKind) []paramDef {
	if k.key == "chan" {
		return k.params[:min(len(k.params),chanLegacyParamCount)]
	}
	return k.params
}

func chanLegacyParams(params []float64) []float64 {
	return params[:min(len(params),chanLegacyParamCount)]
}

func chanAdvancedParamDefs() []paramDef {
	return []paramDef{
		{name:"CHAN engine",kind:paramChoice,opts:[]option{{"0","Legacy"},{"1","Advanced"}},quiet:true},
		{name:"CHAN zone mode",kind:paramChoice,opts:[]option{{"0","normal"},{"1","over_seg"}},quiet:true},
		{name:"CHAN momentum",kind:paramChoice,opts:[]option{{"0","directional_area"},{"1","peak"},{"2","full_area"},{"3","slope"}},quiet:true},
		{name:"CHAN divergence threshold",def:chanlun.DefaultDivergenceThreshold,lo:chanlun.MinDivergenceThreshold,hi:chanlun.MaxDivergenceThreshold,step:0.01,quiet:true},
		{name:"CHAN show BSP",kind:paramBool,def:1,quiet:true},
		{name:"CHAN show candidate",kind:paramBool,quiet:true},
	}
}

// Generic paramChoice rounds/clamps (e.g. 99 -> Advanced). Validate the
// original tail instead, before the fitted values can select a new mode.
// Missing values are defaults; any invalid tail reverts the mode to Legacy.
// Log a diagnostic only for malformed persisted values; no market data.
func normalizeChanAdvancedParams(raw, fitted []float64) bool {
	if len(fitted)<chanParamCount {return false}
	valid := true
	defs := chanAdvancedParamDefs()
	for i,pd := range defs {
		j:=chanLegacyParamCount+i
		v:=pd.def
		if j<len(raw) {
			x:=raw[j]
			ok:=!math.IsNaN(x)&&!math.IsInf(x,0)
			switch j {
			case chanParamEngine,chanParamZoneMode,chanParamShowBSP,chanParamShowCandidate:
				ok=ok&&(x==0||x==1)
			case chanParamMomentum:
				ok=ok&&x>=0&&x<=3&&math.Trunc(x)==x
			case chanParamDivergenceThreshold:
				ok=ok&&x>=chanlun.MinDivergenceThreshold&&x<=chanlun.MaxDivergenceThreshold
			}
			if ok {v=x} else {valid=false}
		}
		if v==0 {v=0} // canonicalize negative zero for saved enums/bools
		fitted[j]=v
	}
	if !valid {
		fitted[chanParamEngine]=0
		log.Print("CHAN: invalid Advanced settings; restored Legacy mode and invalid-field defaults")
	}
	return valid
}
