package chanlun

import (
	"encoding/json"
	"os"
	"testing"

	"candle/market"
)

// Independent, deliberately slow, TEST-ONLY history observer. It never
// calls targeted production proof to decide its expected confirmations.
// It observes every raw prefix, exact eligibility and full wire evidence,
// and only promotes a record when its actual first observation proves
// the declared dependency lower bound. Current snapshots are not a ledger.
type m2LoadObserver struct{
	firstSeen map[string]int
	followSeen map[string]int
}

func (o *m2LoadObserver) observe(b []market.Bar,at []int64,cfg AdvancedConfig,id AlgorithmIdentity,h []float64,ch Chart,z []ZoneMeta)([]BSP,map[string]int){
	k:=len(b)-1
	var confirmed []BSP
	anchors:=map[string]string{}
	mismatch:=map[string]int{}
	attest:=func(rows []BSP,seen map[string]int,follow bool){
		for _,p:=range rows{
			anchor:=""
			if follow{anchor=anchors[p.RelatedBSP];if anchor==""{continue}}
			// Original typed canonical encoding, not optimized cache.
			p.EvidenceHash=advancedEvidenceHash(p,ch,z,anchor)
			if p.EvidenceHash==""{continue}
			key:=m2EvidenceKey(p)
			first,ok:=seen[key]
			if !ok{first=k;seen[key]=first}
			if first!=p.KnownIndex{mismatch[p.Type]++;continue}
			p.Status="confirmed";p.ConfirmedIndex=first;p.ConfirmedAt=at[first];p.ProofDiagnostic=""
			confirmed=append(confirmed,p)
			if !follow{anchors[p.ID]=p.EvidenceHash}
		}
	}
	attest(advancedB1Eligibility(b,at,ch.Pens,ch.Segments,z,h,cfg),o.firstSeen,false)
	first:=append([]BSP(nil),confirmed...)
	attest(advancedFollowEligibility(b,at,ch.Pens,z,first,cfg),o.followSeen,true)
	return confirmed,mismatch
}

type m2LoadRecord struct{
	Prefix int
	Point BSP
	Reason string
}
type m2LoadCaseReport struct{
	Dataset string
	Config AdvancedConfig
	InputSHA256 string
	Prefixes,LimitedPrefixes,MissingOccurrences,ConfirmedOccurrences int
	FirstSeenMismatches map[string]int
	MissingByType map[string]int
	FinalExpected,FinalProduction,FinalCappedBaseline []BSP
	FinalProbes,CappedMissing int
	FinalMissing []m2LoadRecord
	FirstMissing []m2LoadRecord
	ProductionDiagnostic,CappedDiagnostic string
}

// 3 frozen high-load cases: the actual production result must now cover
// every independently observable exact point, not just avoid backdating.
// Keep the original capped result separately to reproduce the deficit.
func TestChanAdvancedHighLoadProofAudit(t *testing.T){
	path:=os.Getenv("CHAN_ADVANCED_HIGH_LOAD_REPORT")
	if path==""{t.Skip("high-load audit is an explicit offline gate")}
	var reports []m2LoadCaseReport
	totalMissing:=0
	for _,tc:=range []struct{name,metric string;old bool}{
		{"dense_consolidation",MomentumDirectionalArea,false},
		{"dense_consolidation",MomentumSlope,true},
		{"inclusion_alternation",MomentumDirectionalArea,false},
	}{
		cfg:=DefaultAdvancedConfig();cfg.Old=tc.old;cfg.Momentum=tc.metric
		id,e:=cfg.Identity();if e!=nil{t.Fatal(e)}
		b:=m2BenchFixture(tc.name)
		at:=make([]int64,len(b));for i,x:=range b{at[i]=x.T+60000}
		h,ok:=advancedHistogram(b);if !ok{t.Fatal("invalid histogram")}
		o:=m2LoadObserver{map[string]int{},map[string]int{}}
		report:=m2LoadCaseReport{Dataset:tc.name,Config:cfg,InputSHA256:stableAdvancedHash(b),
			FirstSeenMismatches:map[string]int{},MissingByType:map[string]int{}}
		missingSeen:=map[string]bool{}
		for n:=1;n<=len(b);n++{
			actual,e:=AnalyzeAdvanced(b[:n],at[:n],cfg);if e!=nil{t.Fatal(e)}
			// Independent native chain and centers from the original
			// uncached helpers, not reconstructed from BSP output.
			ch:=Analyze(b[:n],cfg.Old)
			z:=advancedCenters(ch.Pens,ch.Segments,b[:n],id,cfg.ZoneMode)
			expected,mismatch:=o.observe(b[:n],at[:n],cfg,id,h[:n],ch,z)
			for k,v:=range mismatch{report.FirstSeenMismatches[k]+=v}
			exp:=map[string]BSP{}
			for _,p:=range expected{exp[m2EvidenceKey(p)]=p}
			got:=map[string]BSP{}
			for _,p:=range actual.BSPs{
				m2ValidateBSP(t,p,n,at)
				key:=m2EvidenceKey(p)
				got[key]=p
				if p.Status!="confirmed"{continue}
				w,ok:=exp[key]
				if !ok||w.ConfirmedIndex!=p.ConfirmedIndex||w.ConfirmedAt!=p.ConfirmedAt{
					t.Fatalf("%s prefix=%d production confirmation absent or backdated in observer: %+v",tc.name,n,p)
				}
				report.ConfirmedOccurrences++
			}
			if actual.Diagnostic=="historical_probe_budget"{report.LimitedPrefixes++}
			report.Prefixes++
			for _,p:=range expected{
				key:=m2EvidenceKey(p);x,ok:=got[key]
				if ok&&x.Status=="confirmed"{continue}
				reason:="absent"
				if ok{reason=x.ProofDiagnostic}
				if actual.Diagnostic!="historical_probe_budget"&&reason!="dependency_not_reproduced"{
					t.Errorf("%s prefix=%d unexpected missing proof without budget: %s %s",tc.name,n,p.ID,reason)
				}
				record:=m2LoadRecord{n,p,reason}
				report.MissingOccurrences++;report.MissingByType[p.Type]++
				if !missingSeen[key]{missingSeen[key]=true;report.FirstMissing=append(report.FirstMissing,record)}
				if n==len(b){report.FinalMissing=append(report.FinalMissing,record)}
			}
			if n==len(b){
				report.FinalExpected=expected;report.FinalProduction=actual.BSPs;report.ProductionDiagnostic=actual.Diagnostic
				tracked,e:=analyzeAdvancedWithLimit(b,at,cfg,len(b),&report.FinalProbes)
				if e!=nil||stableAdvancedHash(tracked)!=stableAdvancedHash(actual){t.Fatal("tracked production differs")}
				capped,e:=analyzeAdvancedWithLimit(b,at,cfg,advancedHistoricalProbeLimit,nil)
				if e!=nil{t.Fatal(e)}
				report.FinalCappedBaseline=capped.BSPs;report.CappedDiagnostic=capped.Diagnostic
				oldConfirmed:=0
				for _,p:=range capped.BSPs{
					if p.Status!="confirmed"{continue}
					w,ok:=exp[m2EvidenceKey(p)]
					if !ok||w.ConfirmedIndex!=p.ConfirmedIndex{t.Fatalf("old proof not in observer %+v",p)}
					oldConfirmed++
				}
				report.CappedMissing=len(expected)-oldConfirmed
				wantCount:=38;if tc.metric==MomentumSlope{wantCount=26}
				if len(expected)!=wantCount||oldConfirmed!=8||capped.Diagnostic!="historical_probe_budget"{t.Fatal("frozen load witness changed")}
				if report.FinalProbes<=advancedHistoricalProbeLimit||report.FinalProbes>=len(b){t.Fatalf("non-targeted or vacuous proof count %d",report.FinalProbes)}
			}
		}
		totalMissing+=report.MissingOccurrences
		t.Logf("M2 HIGH LOAD %s old=%t metric=%s prefixes=%d limited=%d confirmed observations=%d missing observations=%d final expected=%d missing=%d capped points=%d requested probes=%d first-bound mismatches=%v",
			tc.name,cfg.Old,cfg.Momentum,report.Prefixes,report.LimitedPrefixes,report.ConfirmedOccurrences,report.MissingOccurrences,
			len(report.FinalExpected),len(report.FinalMissing),len(report.FinalCappedBaseline),report.FinalProbes,report.FirstSeenMismatches)
		reports=append(reports,report)
	}
	raw,e:=json.MarshalIndent(map[string]any{"purpose":"exhaustive high-load coverage gate with original capped baseline","cases":reports},"","  ");if e!=nil{t.Fatal(e)}
	if e=os.WriteFile(path,raw,0644);e!=nil{t.Fatal(e)}
	if len(reports)!=3||totalMissing!=0{t.Errorf("high-load proof coverage missing occurrences=%d",totalMissing)}
	for _,r:=range reports{
		if r.LimitedPrefixes!=0||len(r.FirstSeenMismatches)!=0||len(r.FinalMissing)!=0{t.Errorf("high-load coverage not complete: %s",r.Dataset)}
	}
}
