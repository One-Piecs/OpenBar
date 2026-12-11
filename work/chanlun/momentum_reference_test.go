package chanlun

import (
	"encoding/json"
	"os"
	"testing"
	"candle/market"
)

// Independently generated actual pinned Python CMACD and endpoint formulas
// from the existing raw-reference fixture. No Go-derived expected values.
// Python FULL_AREA is directional_area + floor; Python PEAK may include
// merged endpoint tails and floor, so the endpoint oracle is authoritative
// for the frozen Go peak. Python AREA/half is deliberately not mapped.
func TestChanAdvancedMomentumPythonReference(t *testing.T){
	path:=os.Getenv("CHAN_ADVANCED_RAW_FIXTURE")
	if path==""{t.Skip("set CHAN_ADVANCED_RAW_FIXTURE")}
	raw,e:=os.ReadFile(path);if e!=nil{t.Fatal(e)}
	var d struct{
		ReferenceCommit string
		Cases []struct{
			Name string
			Bars []struct{C float64}
			Prefixes []struct{
				N int
				Fresh struct{
					MACD []float64
					Pens []struct{
						From,To m1RawPoint
						EndpointMetrics map[string]json.RawMessage
						ReferenceMetrics map[string]float64
					}
				}
			}
		}
	}
	if e=json.Unmarshal(raw,&d);e!=nil{t.Fatal(e)}
	if d.ReferenceCommit!="7d123abd085e00a2949667d5fe6abfe4f6c934d7"||len(d.Cases)!=10{t.Fatal("wrong reference manifest")}
	hcount,mcount,fullcount,warmcount,peakDiff,peakFloor,peakOther:=0,0,0,0,0,0,0
	for _,c:=range d.Cases{
		b:=make([]market.Bar,len(c.Bars))
		for i,x:=range c.Bars{b[i].C=x.C}
		h,ok:=advancedHistogram(b);if !ok{t.Fatal(c.Name)}
		if len(c.Prefixes)!=len(b){t.Fatal("prefix count")}
		for i,p:=range c.Prefixes{
			if p.N!=i+1||len(p.Fresh.MACD)!=p.N{t.Fatal("MACD index")}
			for j,w:=range p.Fresh.MACD{if !m1PriceEqual(h[j],w){t.Fatalf("%s prefix=%d H[%d] %g != %g",c.Name,p.N,j,h[j],w)};hcount++}
			for _,x:=range p.Fresh.Pens{
				l:=m2Leg(x.From.Index,x.To.Index,x.From.Price,x.To.Price)
				if l.To.Index>=p.N{t.Fatal("future endpoint")}
				for _,mode:=range []string{MomentumDirectionalArea,MomentumPeak,MomentumFullArea,MomentumSlope}{
					var w float64
					if e=json.Unmarshal(x.EndpointMetrics[mode],&w);e!=nil{t.Fatal(e)}
					got,ok:=advancedLegMetric(h[:p.N],l,mode)
					if !ok||!m1PriceEqual(got,w){t.Fatalf("%s prefix %d metric %s got %.12g ref %.12g",c.Name,p.N,mode,got,w)}
					mcount++
					if mode==MomentumDirectionalArea{
						ref,ok:=x.ReferenceMetrics["full_area"];if !ok||!m1PriceEqual(got+1e-7,ref){t.Fatalf("Python FULL_AREA floor mapping %g != %g",got+1e-7,ref)}
						fullcount++
					}
					if mode==MomentumPeak&&!m1PriceEqual(got,x.ReferenceMetrics["peak"]){
						peakDiff++
						if m1PriceEqual(max(got,1e-7),x.ReferenceMetrics["peak"]){peakFloor++}else{
							peakOther++
							t.Errorf("unclassified PEAK mapping %s prefix=%d endpoints=%d..%d actual=%g python=%g",c.Name,p.N,l.From.Index,l.To.Index,got,x.ReferenceMetrics["peak"])
						}
					}
				}
				if l.From.Index>=34{warmcount++}
			}
		}
	}
	if hcount==0||mcount==0||fullcount==0||warmcount==0{t.Fatal("vacuous metric reference")}
	t.Logf("M2 metric reference H=%d endpoint metrics=%d Python FULL_AREA floor=%d warmup-eligible legs=%d Python PEAK mapped differences=%d floor=%d unclassified=%d",hcount,mcount,fullcount,warmcount,peakDiff,peakFloor,peakOther)
}
