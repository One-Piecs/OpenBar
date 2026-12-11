package chanlun

import (
	"encoding/json"
	"os"
	"testing"
)

// The fixture is generated independently by the pinned Python public
// CZS/CBSPointList adapter. These are legal abstract structural inputs,
// not replay confirmation and not raw OHLCV positives. Raw causal oracle
// remains independently mandatory.
func TestChanAdvancedMatchedBSPReference(t *testing.T){
	path:=os.Getenv("CHAN_ADVANCED_MATCHED_BSP_FIXTURE")
	if path==""{t.Skip("set CHAN_ADVANCED_MATCHED_BSP_FIXTURE")}
	raw,e:=os.ReadFile(path);if e!=nil{t.Fatal(e)}
	type point struct{End int;Related *int}
	type zone struct{First,Last,Entry,Exit int;ZD,ZG,DD,GG float64}
	var d struct{
		ReferenceCommit,AlgorithmVersion string
		Cases []struct{
			Name,Mode,Side,Target,InputSHA256,ConfigSHA256,Difference string
			Prices,Histogram []float64
			Ends []int
			Offset int
			Zones []zone
			Expected,Reference []point
		}
	}
	if e=json.Unmarshal(raw,&d);e!=nil{t.Fatal(e)}
	if d.ReferenceCommit!="7d123abd085e00a2949667d5fe6abfe4f6c934d7"||d.AlgorithmVersion!=AdvancedAlgorithmVersion||len(d.Cases)!=40{t.Fatalf("wrong BSP reference manifest %d",len(d.Cases))}
	positive,negative,differences:=map[string]int{},map[string]int{},map[string]int{}
	for _,c:=range d.Cases{
		t.Run(c.Name,func(t *testing.T){
			if len(c.InputSHA256)!=64||len(c.ConfigSHA256)!=64||c.Offset!=40{t.Fatal("invalid reference identity")}
			b,a,p,s,_,_,cfg:=m2FirstFixture(t,c.Prices,c.Ends,false,c.Offset,0)
			if len(c.Histogram)!=len(b){t.Fatal("histogram length")}
			cfg.ZoneMode=c.Mode
			id,e:=cfg.Identity();if e!=nil{t.Fatal(e)}
			z:=advancedCenters(p,s,b,id,c.Mode)
			// All specified target centers must exactly match the shared
			// structural input and actual reference core/extrema.
			if len(z)<len(c.Zones){t.Fatalf("missing matched center %+v",z)}
			for i,w:=range c.Zones{
				x:=z[i]
				if x.FirstLeg.From!=w.First||x.LastLeg.To!=w.Last||x.Enter==nil||x.Exit==nil||
					x.Enter.From!=c.Offset+w.Entry*5||x.Exit.From!=c.Offset+w.Exit*5||
					!m1PriceEqual(x.ZD,w.ZD)||!m1PriceEqual(x.ZG,w.ZG)||!m1PriceEqual(x.DD,w.DD)||!m1PriceEqual(x.GG,w.GG){
					t.Fatalf("center mismatch %+v vs %+v",x,w)
				}
			}
			first:=advancedB1Eligibility(b,a,p,s,z,c.Histogram,cfg)
			kind:="S";if c.Side=="buy"{kind="B"}
			typ,variant:=kind+c.Target,""
			if c.Target=="3a"||c.Target=="3b"{typ=kind+"3";variant=c.Target}
			var rows []BSP
			anchorEnd:=c.Offset+35
			if c.Target=="1"{rows=first}else{
				var anchors []BSP
				for _,x:=range first{if x.EndIndex==anchorEnd&&x.Type==kind+"1"{
					// This is only the structural test's attested anchor;
					// historical confirmation is not claimed by this fixture.
					x.Status="confirmed";x.ConfirmedIndex=x.KnownIndex;x.ConfirmedAt=x.KnownAt
					anchors=append(anchors,x)
				}}
				if len(anchors)!=1{t.Fatalf("missing matched anchor %+v",first)}
				rows=advancedFollowEligibility(b,a,p,z,anchors,cfg)
				for _,x:=range rows{if x.Type==typ&&x.Variant==variant&&x.RelatedBSP!=anchors[0].ID{t.Fatal("bad related ID")}}
			}
			rows=m2Select(rows,typ,variant)
			if len(rows)!=len(c.Expected){t.Fatalf("expected %v got %+v reference=%v difference=%s",c.Expected,rows,c.Reference,c.Difference)}
			for i,x:=range rows{
				w:=c.Expected[i]
				if x.EndIndex!=w.End||x.Side!=c.Side||x.Status!="candidate"||x.ConfirmedIndex!=-1||x.ConfirmedAt!=0{t.Fatalf("BSP field mismatch %+v vs %+v",x,w)}
				if (w.Related==nil)!=(x.RelatedBSP==""){t.Fatal("related presence mismatch")}
				if w.Related!=nil&&*w.Related!=anchorEnd{t.Fatal("wrong expected anchor endpoint")}
				if c.Target=="1"{
					if x.Ratio==nil||!m1PriceEqual(*x.Ratio,absMatched(c.Histogram[c.Offset+30])/absMatched(c.Histogram[c.Offset])){t.Fatal("momentum ratio mismatch")}
				}else if c.Target=="2"{
					want:=absMatched(p[8].To.Price-p[8].From.Price)/absMatched(p[7].To.Price-p[7].From.Price)
					if x.Ratio==nil||!m1PriceEqual(*x.Ratio,want){t.Fatal("retrace ratio mismatch")}
				}else if x.Ratio!=nil{t.Fatal("unexpected third-point ratio")}
			}
			if len(rows)>0{positive[typ]++}else{negative[typ]++}
			if c.Difference!=""{differences[c.Difference]++}
		})
	}
	for _,kind:=range []string{"B1","S1","B2","S2","B3","S3"}{
		if positive[kind]<2||negative[kind]<2{t.Errorf("missing matched +/- coverage %s %d/%d",kind,positive[kind],negative[kind])}
	}
	t.Logf("M2 matched BSP cases=%d positive=%v negative=%v actual allowed differences=%v",len(d.Cases),positive,negative,differences)
}
func absMatched(v float64)float64{if v<0{return -v};return v}
