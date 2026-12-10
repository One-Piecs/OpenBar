package chanlun

import (
	"encoding/json"
	"os"
	"testing"
	"candle/market"
)

func TestChanLatestReferenceParity(t *testing.T){
	path:=os.Getenv("CHAN_REFERENCE_FIXTURE")
	if path==""{t.Skip("set CHAN_REFERENCE_FIXTURE to pinned trend-workbench output")}
	type pivot struct{Point [2]float64;Known int;Top bool}
	type leg struct{From,To [2]float64;Known int;Confirmed bool}
	type zone struct{First,Last int;Low,High float64;Broken bool}
	type fixture struct {
		Name, Kind, ReferenceDirection string
		Old bool
		Bars []market.Bar
		Pivots []pivot
		Pens, Segments []leg
		Zones, PenZones []zone
		Factors *[4]int
		BiasLong, StructuralScore int
	}
	var tests []fixture
	raw,err:=os.ReadFile(path);if err!=nil{t.Fatal(err)}
	if err=json.Unmarshal(raw,&tests);err!=nil{t.Fatal(err)}
	baseline := 0
	names := map[string]bool{}
	for _, tc := range tests {
		if names[tc.Name] { t.Fatalf("duplicate fixture: %s", tc.Name) }
		names[tc.Name] = true
		switch tc.Kind {
		case "baseline": baseline++
		case "witness", "captured":
		default: t.Fatalf("unknown fixture kind: %q", tc.Kind)
		}
	}
	if baseline != 20 { t.Fatalf("incomplete reference baseline: %d", baseline) }
	differences := 0
	for _,tc:=range tests{
		t.Run(tc.Name,func(t *testing.T){
			ch:=Analyze(tc.Bars,tc.Old)
			bias := Assess(tc.Bars, ch)
			if tc.Factors == nil { t.Fatal("missing reference factors") }
			if bias.Factors != *tc.Factors || bias.Long != tc.BiasLong {
				t.Errorf("bias: factors %v / long %d != reference %v / %d", bias.Factors, bias.Long, *tc.Factors, tc.BiasLong)
			}
			score := bias.Factors[0]+bias.Factors[1]+bias.Factors[2]
			if score != tc.StructuralScore { t.Errorf("structural score %d != %d", score, tc.StructuralScore) }
			// Explicitly report the currently different rules, without changing
			// the production threshold or treating a known rule gap as parity.
			dir := func(v, threshold int) string {
				if v >= threshold { return "long" }
				if v <= -threshold { return "short" }
				return "neutral"
			}
			if got := dir(score,7); got != tc.ReferenceDirection { t.Errorf("reference direction %s != %s", got,tc.ReferenceDirection) }
			if got := dir(score,1); got != tc.ReferenceDirection {
				differences++
				t.Logf("HIGHER_RULE_DIFFERENCE score=%d factors=%v OpenBar=%s reference=%s",score,bias.Factors,got,tc.ReferenceDirection)
			}
			pt:=func(p Point)[2]float64{return [2]float64{float64(p.Index),p.Price}}
			if len(ch.Pivots)!=len(tc.Pivots){t.Errorf("pivots count %d != %d",len(ch.Pivots),len(tc.Pivots))}
			for i,x:=range ch.Pivots[:min(len(ch.Pivots),len(tc.Pivots))]{if got:=(pivot{pt(x.Point),x.Known,x.Top});got!=tc.Pivots[i]{t.Errorf("pivot %d: %+v != %+v",i,got,tc.Pivots[i]);break}}
			checkLegs:=func(name string,got []Leg,want []leg){
				if len(got)!=len(want){t.Errorf("%s count %d != %d",name,len(got),len(want))}
				for i,x:=range got[:min(len(got),len(want))]{if actual:=(leg{pt(x.From),pt(x.To),x.Known,x.Confirmed});actual!=want[i]{t.Errorf("%s %d: %+v != %+v",name,i,actual,want[i]);break}}
			}
			checkZones:=func(name string,got []Zone,want []zone){
				if len(got)!=len(want){t.Errorf("%s count %d != %d",name,len(got),len(want))}
				for i,x:=range got[:min(len(got),len(want))]{if actual:=(zone{x.First,x.Last,x.Low,x.High,x.Broken});actual!=want[i]{t.Errorf("%s %d: %+v != %+v",name,i,actual,want[i]);break}}
			}
			checkLegs("pens",ch.Pens,tc.Pens);checkLegs("segments",ch.Segments,tc.Segments)
			checkZones("segment zones",ch.SegmentZones,tc.Zones);checkZones("pen zones",ch.PenZones,tc.PenZones)
		})
	}
	t.Logf("higher-direction rule differences: %d/%d closed-input fixtures", differences, len(tests))
}
