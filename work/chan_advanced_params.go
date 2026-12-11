package main

import (
	"candle/chanlun"
	"log"
	"math"
	"strconv"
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
	chanParamCount // frozen algorithm/display preference boundary (16)
)

// Append storage only; these display choices never enter AlgorithmIdentity.
const (
	chanParamLinkedTemplate = chanParamCount + iota
	chanParamLinkedHigh
	chanParamLinkedMid
	chanParamLinkedLow
	chanParamStorageCount
)

// Stable persisted ordinals. These are the existing native Hub periods,
// not arbitrary durations accepted by the generic custom-interval parser.
// A configured period still needs actual trustworthy source data at runtime.
var chanAdvancedLinkedPeriods = [...]string{
	"1m", "2m", "3m", "5m", "10m", "15m", "20m", "30m",
	"45m", "1h", "2h", "3h", "4h", "1d", "1w", "1M",
}

var chanAdvancedLinkedPresets = [...][3]string{
	{"15m", "5m", "1m"},
	{"1h", "15m", "5m"},
	{"1d", "1h", "15m"},
}

// Missing appended values use the frozen default (scalp). Reject malformed
// and non-descending custom choices before any generic rounding/clamping.
func chanAdvancedLinkedTemplate(p []float64) ([3]string, bool) {
	values := [4]float64{0, 5, 3, 0}
	if len(p) > chanParamLinkedTemplate {
		copy(values[:], p[chanParamLinkedTemplate:])
	}
	for i, v := range values {
		limit := len(chanAdvancedLinkedPeriods)
		if i == 0 { limit = len(chanAdvancedLinkedPresets)+1 }
		if math.IsNaN(v) || math.IsInf(v,0) || v < 0 || v >= float64(limit) || math.Trunc(v) != v {
			return [3]string{}, false
		}
	}
	if values[1] <= values[2] || values[2] <= values[3] {
		return [3]string{}, false
	}
	if int(values[0]) < len(chanAdvancedLinkedPresets) {
		return chanAdvancedLinkedPresets[int(values[0])], true
	}
	return [3]string{
		chanAdvancedLinkedPeriods[int(values[1])],
		chanAdvancedLinkedPeriods[int(values[2])],
		chanAdvancedLinkedPeriods[int(values[3])],
	}, true
}

func chanAdvancedLinkedParamDefs() []paramDef {
	opts := make([]option, len(chanAdvancedLinkedPeriods))
	for i, p := range chanAdvancedLinkedPeriods {
		// paramChoice uses the option position; numeric key is not needed
		// for the hidden controls, but keep the ordinary choice contract.
		opts[i] = option{strconv.Itoa(i), p}
	}
	return []paramDef{
		{name:"CHAN linked template",kind:paramChoice,opts:[]option{{"0","Scalp"},{"1","Intraday"},{"2","Short"},{"3","Custom"}},quiet:true},
		{name:"CHAN linked high",kind:paramChoice,def:5,opts:opts,quiet:true},
		{name:"CHAN linked middle",kind:paramChoice,def:3,opts:opts,quiet:true},
		{name:"CHAN linked low",kind:paramChoice,opts:opts,quiet:true},
	}
}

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
	return append([]paramDef{
		{name:"CHAN engine",kind:paramChoice,opts:[]option{{"0","Legacy"},{"1","Advanced"}},quiet:true},
		{name:"CHAN zone mode",kind:paramChoice,opts:[]option{{"0","normal"},{"1","over_seg"}},quiet:true},
		{name:"CHAN momentum",kind:paramChoice,opts:[]option{{"0","directional_area"},{"1","peak"},{"2","full_area"},{"3","slope"}},quiet:true},
		{name:"CHAN divergence threshold",def:chanlun.DefaultDivergenceThreshold,lo:chanlun.MinDivergenceThreshold,hi:chanlun.MaxDivergenceThreshold,step:0.01,quiet:true},
		{name:"CHAN show BSP",kind:paramBool,def:1,quiet:true},
		{name:"CHAN show candidate",kind:paramBool,quiet:true},
	}, chanAdvancedLinkedParamDefs()...)
}

// Generic paramChoice rounds/clamps (e.g. 99 -> Advanced). Validate the
// original tail instead, before the fitted values can select a new mode.
// Missing values are defaults; any invalid tail reverts the mode to Legacy.
// Log a diagnostic only for malformed persisted values; no market data.
func normalizeChanAdvancedParams(raw, fitted []float64) bool {
	if len(fitted)<chanParamStorageCount {return false}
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
				ok=ok&&chanlun.ValidAdvancedDivergenceThreshold(x)
			case chanParamLinkedTemplate:
				ok=ok&&x>=0&&x<=3&&math.Trunc(x)==x
			case chanParamLinkedHigh,chanParamLinkedMid,chanParamLinkedLow:
				ok=ok&&x>=0&&x<float64(len(chanAdvancedLinkedPeriods))&&math.Trunc(x)==x
			}
			if ok {v=x} else {valid=false}
		}
		if v==0 {v=0} // canonicalize negative zero for saved enums/bools
		fitted[j]=v
	}
	if _, ok := chanAdvancedLinkedTemplate(raw); !ok {
		valid = false
		for i, pd := range chanAdvancedLinkedParamDefs() {
			fitted[chanParamLinkedTemplate+i] = pd.def
		}
	}
	if !valid {
		fitted[chanParamEngine]=0
		log.Print("CHAN: invalid Advanced settings; restored Legacy mode and invalid-field defaults")
	}
	return valid
}
