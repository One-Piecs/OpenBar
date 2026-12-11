package chanlun

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"reflect"
	"testing"

	"candle/market"
)

type m2RawCase struct{
	Name string
	Bars []market.Bar
	At []int64
	Config AdvancedConfig
}
func m2RawMirrored(b []market.Bar)[]market.Bar{
	out:=append([]market.Bar(nil),b...)
	// This test generator uses only positive prices below 250.
	for i,x:=range b{out[i].O=250-x.O;out[i].C=250-x.C;out[i].H=250-x.L;out[i].L=250-x.H}
	return out
}

// Preserve the actual dense B1 witness through anchor and first rebound.
// The original low at raw 120 is 112.70 (inside/below the core); raise
// only the following retest trough by four, taper to unchanged pivots
// 108 and 132. This is explicitly synthetic, no observed market altered.
func m2DenseRetest(laterCenter bool)([]market.Bar,[]int64){
	b,a:=m1OracleBars("trend_dense",360)
	for i:=109;i<132;i++{
		d:=4.0*float64(min(i-108,132-i))/12
		b[i].O+=d;b[i].H+=d;b[i].L+=d;b[i].C+=d
	}
	if laterCenter {
		// Try a distinct subsequent normal center with an up owner,
		// then a high retest and strong subsequent down feature.
		// Still only raw OHLCV; no hand-injected structures.
		turns:=[]float64{b[132].C,118.5,133.5,127.5,129.5,112.5,124.5,110.5,122.5,108.5,120.5,106.5,118.5,104.5,116.5,102.5,114.5,101.5,113.5,100.5}
		for i:=133;i<len(b);i++{
			j:=min((i-132)/12,len(turns)-2)
			f:=float64(i-132-j*12)/12
			c:=turns[j]+(turns[j+1]-turns[j])*f
			b[i].O,b[i].C,b[i].H,b[i].L=c,c,c+.5,c-.5
		}
	}
	return b,a
}

func m2RawCases()[]m2RawCase{
	var out []m2RawCase
	// Prior actual native evidence contains B1 structural eligibility
	// in this fixed dense sequence. Use both directions and both modes.
	b,a:=m1OracleBars("trend_dense",360)
	for _,mode:=range []string{ZoneNormal,ZoneOverSeg}{
		for _,mirror:=range []bool{false,true}{
			cfg:=DefaultAdvancedConfig();cfg.ZoneMode=mode
			bars:=b;if mirror{bars=m2RawMirrored(b)}
			out=append(out,m2RawCase{fmt.Sprintf("dense/%s/%t",mode,mirror),bars,a,cfg})
		}
	}
	for _,laterCenter:=range []bool{false,true}{
		b,a:=m2DenseRetest(laterCenter)
		for _,mirror:=range []bool{false,true}{
			bars:=b;if mirror{bars=m2RawMirrored(b)}
			out=append(out,m2RawCase{fmt.Sprintf("dense-retest/later-center=%t/mirror=%t",laterCenter,mirror),bars,a,DefaultAdvancedConfig()})
		}
	}
	// Retest variants are explicit synthetic OHLCV paths, not captured
	// data or hand-injected legs/owners. No expected BSP is read from Go.
	for j,prices:=range [][]float64{
		{125,100,124,107,118,101,120,104,135,117,125,106,114,102,122,107,128,109,132,110},
		{120,99,128,108,123,101,118,105,135,117,125,108,114,101,123,109,130,116,137,115},
		{105,90,120,95,110,100,123,102,135,130,140,110,120,90,112,83,101,76,111,94},
	}{
		b,a:=m1DirectedBars(prices)
		for _,mirror:=range []bool{false,true}{
			cfg:=DefaultAdvancedConfig();cfg.Momentum=MomentumSlope
			bars:=b;if mirror{bars=m2RawMirrored(b)}
			out=append(out,m2RawCase{fmt.Sprintf("directed%d/%t",j,mirror),bars,a,cfg})
		}
	}
	// Fixed-seed discovery only. Witnesses are subsequently re-run
	// through every raw prefix, not declared correct from discovery.
	for seed:=int64(1);seed<=48;seed++{
		rng:=rand.New(rand.NewSource(seed))
		prices:=make([]float64,49)
		for i:=range prices{
			if i%2==0{prices[i]=100+float64(rng.Intn(25))}else{prices[i]=125+float64(rng.Intn(30))}
		}
		b,a:=m1DirectedBars(prices)
		cfg:=DefaultAdvancedConfig()
		if seed%2==0{cfg.ZoneMode=ZoneOverSeg}
		cfg.Momentum=MomentumSlope
		for _,mirror:=range []bool{false,true}{
			bars:=b;if mirror{bars=m2RawMirrored(b)}
			out=append(out,m2RawCase{fmt.Sprintf("synthetic-seed%d/%t",seed,mirror),bars,a,cfg})
		}
	}
	return out
}

func m2EvidenceKey(p BSP)string{return p.ID+"/"+p.EvidenceHash}
func m2ValidateBSP(t *testing.T,p BSP,n int,at []int64){
	t.Helper()
	if p.ID==""||p.EvidenceHash==""||p.EndIndex<0||p.EndIndex>p.KnownIndex||p.KnownIndex>=n||p.KnownAt!=at[p.KnownIndex]||p.EndAt>p.KnownAt{t.Fatalf("bad BSP dependency %+v",p)}
	switch p.Status{
	case "candidate":
		if p.ConfirmedIndex!=-1||p.ConfirmedAt!=0||p.ProofDiagnostic==""{t.Fatalf("candidate carries historical confirmation: %+v",p)}
	case "confirmed":
		if p.ConfirmedIndex<p.KnownIndex||p.ConfirmedIndex>=n||p.ConfirmedAt!=at[p.ConfirmedIndex]||p.ConfirmedAt<p.KnownAt||p.ProofDiagnostic!=""{t.Fatalf("invalid confirmed point %+v",p)}
	default:t.Fatalf("unknown status %s",p.Status)
	}
}

// Exhaustive oracle in tests only. Track first appearance of the exact
// identity + signature, independent of production's claimed time. Require
// the actual production prefix to contain a confirmed exact point there.
type m2PrefixEvidence struct{
	Prefix int
	Points []BSP
	Diagnostic string
	// Preserve the actual native raw structures at each prefix; no
	// reconstructed owner or seed from final BSP output. Needed to
	// distinguish base differences from a genuine BSP rule difference.
	Pens, Segments []Leg
	Zones []ZoneMeta
}
func m2CheckOracle(t *testing.T,c m2RawCase)(map[string]int,int,[]m2PrefixEvidence){
	t.Helper()
	seen:=map[string]int{}
	confirmedAt:=map[string]int{}
	types:=map[string]int{}
	n:=len(c.Bars)
	trace:=make([]m2PrefixEvidence,0,n)
	for k:=1;k<=n;k++{
		r,e:=AnalyzeAdvanced(c.Bars[:k],c.At[:k],c.Config);if e!=nil{t.Fatal(e)}
		trace=append(trace,m2PrefixEvidence{
			Prefix:k,Points:r.BSPs,Diagnostic:r.Diagnostic,
			Pens:r.Chart.Pens,Segments:r.Chart.Segments,Zones:r.Zones,
		})
		anchors:=map[string]BSP{}
		for _,p:=range r.BSPs{if p.Status=="confirmed"&&(p.Type=="B1"||p.Type=="S1"){anchors[p.ID]=p}}
		for _,p:=range r.BSPs{
			m2ValidateBSP(t,p,k,c.At)
			key:=m2EvidenceKey(p)
			if _,ok:=seen[key];!ok{seen[key]=k-1}
			if p.Status!="confirmed"{continue}
			if p.RelatedBSP!=""{
				a,ok:=anchors[p.RelatedBSP];if !ok||a.ConfirmedIndex>p.KnownIndex{t.Fatal("unproved anchor")}
			}
			if first,ok:=confirmedAt[key];ok{
				if first!=p.ConfirmedIndex{t.Errorf("%s %s revised confirmation %d -> %d",c.Name,p.Type,first,p.ConfirmedIndex)}
			}else{
				confirmedAt[key]=k-1
				if seen[key]!=p.ConfirmedIndex||k-1!=p.ConfirmedIndex{
					t.Errorf("%s %s identity %s first eligibility=%d first confirmed=%d claimed=%d",c.Name,p.Type,p.ID[:12],seen[key],k-1,p.ConfirmedIndex)
				}
				types[p.Type]++
				if p.Variant!=""{types[p.Type+"/"+p.Variant]++}
			}
		}
	}
	// Future mutation outside the exact cutoff must not change output.
	cut:=n*3/4
	before,_:=AnalyzeAdvanced(c.Bars[:cut],c.At[:cut],c.Config)
	future:=append([]market.Bar(nil),c.Bars...)
	future[cut].H+=50
	after,_:=AnalyzeAdvanced(future[:cut],c.At[:cut],c.Config)
	if !reflect.DeepEqual(before,after){t.Fatal("future mutation changed prefix")}
	return types,n,trace
}
func TestChanAdvancedBSPCausalRawOracle(t *testing.T){
	cases:=m2RawCases()
	witness:=map[string]bool{}
	selected:=[]m2RawCase{}
	// Always run dense/explicit paths. Discover additional witnesses
	// by deterministic full-input scan, then independently check prefixes.
	for i,c:=range cases{
		r,e:=AnalyzeAdvanced(c.Bars,c.At,c.Config);if e!=nil{t.Fatal(e)}
		use:=i<14
		for _,p:=range r.BSPs{
			if p.Status!="confirmed"{continue}
			key:=p.Type;if p.Variant!=""{key+="/"+p.Variant}
			if !witness[key]{witness[key]=true;use=true}
		}
		if use{selected=append(selected,c)}
	}
	coverage:=map[string]int{}
	prefixes:=0
	type evidenceCase struct{Name string;Config AdvancedConfig;Prefixes int;Coverage map[string]int;Bars []market.Bar;At []int64;Trace []m2PrefixEvidence}
	var evidence []evidenceCase
	for _,c:=range selected{
		t.Run(c.Name,func(t *testing.T){
			m,n,trace:=m2CheckOracle(t,c)
			for key,v:=range m{coverage[key]+=v}
			prefixes+=n
			t.Logf("raw causal %s prefixes=%d confirmed=%v",c.Name,n,m)
			evidence=append(evidence,evidenceCase{c.Name,c.Config,n,m,c.Bars,c.At,trace})
		})
	}
	t.Logf("M2 raw discovery inputs=%d selected=%d prefixes=%d confirmed=%v",len(cases),len(selected),prefixes,coverage)
	if path:=os.Getenv("CHAN_ADVANCED_BSP_REPORT");path!=""{
		raw,e:=json.MarshalIndent(evidence,"","  ");if e!=nil{t.Fatal(e)}
		if e=os.WriteFile(path,raw,0644);e!=nil{t.Fatal(e)}
	}
	// G2 cannot pass by downgrading all candidates. Each type must have
	// a real synthetic raw-OHLCV positive in the production prefix oracle.
	for _,kind:=range []string{"B1","S1","B2","S2","B3","S3"}{
		if coverage[kind]==0{t.Errorf("missing raw end-to-end confirmed positive %s",kind)}
	}
}

func TestChanAdvancedBSPProofBudget(t *testing.T){
	cfg:=DefaultAdvancedConfig()
	id,e:=cfg.Identity();if e!=nil{t.Fatal(e)}
	b,a:=m1OracleBars("trend_dense",360)
	ch:=Analyze(b,cfg.Old);z:=advancedCenters(ch.Pens,ch.Segments,b,id,cfg.ZoneMode)
	p,d:=advancedCausalBSPWithLimit(b,a,ch,z,cfg,id,0)
	if d!="historical_probe_budget"{t.Fatalf("expected budget diagnostic %q",d)}
	if len(p)==0{t.Fatal("vacuous budget test")}
	for _,x:=range p{
		if x.KnownIndex<len(b)-1&&(x.Status!="candidate"||x.ConfirmedIndex!=-1||x.ConfirmedAt!=0){t.Fatalf("budget backfilled history %+v",x)}
	}
}


// Counterfactual pair: same raw anchor and rebound; the only changed
// retest trough must cause a 3b difference. Compare actual proof-verified
// results, not merely structural eligibility. This is an additional hard
// gate; the all-six-types raw oracle is retained unchanged.
func TestChanAdvancedThirdPointRawRetestPair(t *testing.T){
	for _,mirror:=range []bool{false,true}{
		b,a:=m1OracleBars("trend_dense",360)
		good,ga:=m2DenseRetest(false)
		if mirror{b=m2RawMirrored(b);good=m2RawMirrored(good)}
		cfg:=DefaultAdvancedConfig()
		badResult,e:=AnalyzeAdvanced(b,a,cfg);if e!=nil{t.Fatal(e)}
		goodResult,e:=AnalyzeAdvanced(good,ga,cfg);if e!=nil{t.Fatal(e)}
		first,third:="B1","B3";if mirror{first,third="S1","S3"}
		var anchorBad,anchorGood *BSP
		for i:=range badResult.BSPs{p:=&badResult.BSPs[i];if p.Type==first&&p.EndIndex==96&&p.Status=="confirmed"{anchorBad=p}}
		for i:=range goodResult.BSPs{p:=&goodResult.BSPs[i];if p.Type==first&&p.EndIndex==96&&p.Status=="confirmed"{anchorGood=p}}
		if anchorBad==nil||anchorGood==nil||anchorBad.ID!=anchorGood.ID{t.Fatalf("changed original anchor mirror=%t",mirror)}
		var got *BSP
		for i:=range goodResult.BSPs{
			p:=&goodResult.BSPs[i]
			if p.Type==third&&p.Variant=="3b"&&p.RelatedBSP==anchorGood.ID&&p.EndIndex==120&&p.Status=="confirmed"{got=p}
		}
		if got==nil{t.Fatalf("missing raw first-retest proof mirror=%t points=%+v",mirror,goodResult.BSPs)}
		for _,p:=range badResult.BSPs{
			if p.Type==third&&p.Variant=="3b"&&p.RelatedBSP==anchorBad.ID{t.Fatalf("failed first retest was skipped: %+v",p)}
		}
		before,e:=AnalyzeAdvanced(good[:got.ConfirmedIndex],ga[:got.ConfirmedIndex],cfg);if e!=nil{t.Fatal(e)}
		for _,p:=range before.BSPs{
			if p.ID==got.ID&&p.Status=="confirmed"{t.Fatal("third point before claimed proof")}
		}
		at,e:=AnalyzeAdvanced(good[:got.ConfirmedIndex+1],ga[:got.ConfirmedIndex+1],cfg);if e!=nil{t.Fatal(e)}
		seen:=false;for _,p:=range at.BSPs{if p.ID==got.ID&&p.EvidenceHash==got.EvidenceHash&&p.Status=="confirmed"{seen=true}}
		if !seen{t.Fatal("third point missing at claimed proof")}
		t.Logf("raw 3b mirror=%t anchor=%d retest=%d confirmed=%d",mirror,anchorGood.EndIndex,got.EndIndex,got.ConfirmedIndex)
	}
}
