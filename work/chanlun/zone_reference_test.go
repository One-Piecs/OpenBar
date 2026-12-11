package chanlun

import (
	"encoding/json"
	"math"
	"os"
	"testing"
)

// Real pinned Python CZSList outputs, not expectations derived from Go.
// These selected fixtures have exactly matching structure and core fields.
// State/exit/causal semantics are validated independently by native tests.
func TestChanAdvancedMatchedCenters(t *testing.T) {
	path:=os.Getenv("CHAN_ADVANCED_MATCHED_FIXTURE")
	if path=="" {t.Skip("set CHAN_ADVANCED_MATCHED_FIXTURE to actual pinned Python output")}
	raw,e:=os.ReadFile(path);if e!=nil{t.Fatal(e)}
	var data struct{
		SchemaVersion int
		ReferenceCommit,AlgorithmVersion,Kind string
		Cases []struct{
			Name,Mode,ConfigSHA256 string
			Prices []float64
			Ends []int
			Expected []struct{First,Last int;ZD,ZG,DD,GG float64;Sure bool}
		}
	}
	if e=json.Unmarshal(raw,&data);e!=nil{t.Fatal(e)}
	if data.SchemaVersion!=1||data.ReferenceCommit!="7d123abd085e00a2949667d5fe6abfe4f6c934d7"||
		data.AlgorithmVersion!=AdvancedAlgorithmVersion||len(data.Cases)!=6 {t.Fatal("invalid matched fixture manifest")}
	positive:=map[string]int{}
	eq:=func(a,b float64)bool{return math.Abs(a-b)<=1e-9+1e-8*math.Abs(b)}
	for _,c:=range data.Cases{
		t.Run(c.Name,func(t *testing.T){
			b,p,s:=m1Structure(c.Prices,c.Ends)
			zs:=m1Zones(t,b,p,s,c.Mode)
			if len(zs)!=len(c.Expected){t.Fatalf("count got %d reference %d",len(zs),len(c.Expected))}
			for i,z:=range zs {
				w:=c.Expected[i]
				if !w.Sure||z.FirstLeg.From!=w.First||z.LastLeg.To!=w.Last||!eq(z.ZD,w.ZD)||!eq(z.ZG,w.ZG)||!eq(z.DD,w.DD)||!eq(z.GG,w.GG){
					t.Fatalf("zone %d actual %+v reference %+v",i,z,w)
				}
				positive[c.Mode]++
			}
		})
	}
	if positive[ZoneNormal]==0||positive[ZoneOverSeg]==0{t.Fatal("missing positive matched reference")}
	t.Logf("matched reference cases=%d positive zones normal=%d over_seg=%d",len(data.Cases),positive[ZoneNormal],positive[ZoneOverSeg])
}
