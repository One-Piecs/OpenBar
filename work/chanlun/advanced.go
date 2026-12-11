package chanlun

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"

	"candle/market"
)

// Advanced contracts are separate from the Legacy Chart, Leg and Zone
// layouts. The pure M1 analyzer is not connected to runtime or UI.
type LegRef struct {
	ID, Level string
	From, To, Known int
}

type ZoneMeta struct {
	ID, Level, Mode string
	OwnerID string // confirmed seed owner; required for both modes
	SeedIDs []string
	FirstLeg, LastLeg LegRef
	Enter, Exit *LegRef
	Neighbor *LegRef // observed boundary, not necessarily a valid exit
	MemberIDs []string
	ZG, ZD, GG, DD float64
	FormedKnown, UpdatedKnown int
	ClosedKnown *int
	State string
}

// For an unconfirmed BSP ConfirmedIndex is -1 and ConfirmedAt is zero.
// EndAt is the raw bar open label; KnownAt/ConfirmedAt are availability times.
type BSP struct {
	ID, Type, Side, Variant string
	LegID, ZoneID, RelatedBSP string
	OwnerID string
	EvidenceLegIDs []string
	EvidenceHash string // exact dependency snapshot, independent of confirmation status
	ProofDiagnostic string // empty only when causal proof passed
	ZoneSeedIDs []string // frozen anchor/target seed evidence
	ZoneZD, ZoneZG float64
	RatioKind string // momentum_ratio, retrace_ratio, or empty
	Trend bool // B1/S1 only; never inferred from a single center
	Price float64
	EndIndex, KnownIndex, ConfirmedIndex int
	EndAt, KnownAt, ConfirmedAt int64
	Status, MetricName string
	Ratio *float64
}

// AdvancedResult is a display-only snapshot, never assigned to the original
// series structure/bias/divergence state. No application wiring in M2.
type AdvancedResult struct {
	Identity AlgorithmIdentity
	Chart Chart
	Zones []ZoneMeta
	BSPs []BSP
	Status string
	AsOf int64
	InputFingerprint string
	Diagnostic string
}

 
// stableAdvancedHash uses ordered, typed records with explicit domains.
// Input values are validated before hashing; local IDs do not include a
// chart window index. Application scope is added by M3, not guessed here.
func stableAdvancedHash(v any) string {
	b,err:=json.Marshal(v)
	if err!=nil { panic(err) }
	sum:=sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// Reuse exactly the native structure chain, without generating the Legacy
// pen zones that Advanced immediately replaces. Only the public result
// needs the unchanged Legacy segment zones; proof snapshots need neither.
func advancedNativeStructure(bars []market.Bar,old bool)Chart{
	fs:=Fractals(bars)
	pens:=Pens(fs,old)
	return Chart{Pivots:fs,Pens:pens,Segments:Segments(pens)}
}

func validAdvancedBar(b market.Bar) bool {
	for _,v:=range [...]float64{b.O,b.H,b.L,b.C,b.V} {
		if math.IsNaN(v)||math.IsInf(v,0) {return false}
	}
	return b.T>0&&b.L>0&&b.O>=b.L&&b.C>=b.L&&b.H>=max(b.O,b.C)&&b.V>=0
}

// AnalyzeAdvanced accepts a *verified continuous* original closed-bar slice.
// Calendar/source/continuity admission and cutoff clipping belong to the
// application (M3). Do not infer exchange gaps or closure from wall time here.
// A caller must not pass data across an unverified gap. The core rejects
// invalid rows/availability rather than silently joining or sorting them.
// Historical BSPs require exact dependency evidence at a bounded target prefix.
// If that cannot be proved, keep the eligibility record as candidate.
func AnalyzeAdvanced(bars []market.Bar, availableAt []int64, cfg AdvancedConfig) (AdvancedResult,error) {
	// Distinct requested Known boundaries are finite within this input.
	// Do not drop otherwise provable anchors because eight happened first.
	return analyzeAdvancedWithLimit(bars,availableAt,cfg,len(bars),nil)
}
func analyzeAdvancedWithLimit(bars []market.Bar,availableAt []int64,cfg AdvancedConfig,limit int,probes *int)(AdvancedResult,error){
	id,err:=cfg.Identity()
	if err!=nil {return AdvancedResult{},err}
	if len(bars)==0||len(bars)!=len(availableAt) {
		return AdvancedResult{},fmt.Errorf("advanced: empty or mismatched input")
	}
	for i,b:=range bars {
		if !validAdvancedBar(b)||availableAt[i]<b.T||i>0&&(b.T<=bars[i-1].T||availableAt[i]<=availableAt[i-1]) {
			return AdvancedResult{},fmt.Errorf("advanced: invalid input at raw index %d",i)
		}
	}
	ch:=advancedNativeStructure(bars,cfg.Old)
	ch.SegmentZones=Zones(ch.Segments)
	refs:=make(advancedLegRefCache)
	runs:=advancedPrepareRuns(ch.Pens,ch.Segments,bars,refs)
	zones:=advancedCentersFromRuns(runs,id,cfg.ZoneMode)
	ch.PenZones=nil
	for _,z:=range zones {
		ch.PenZones=append(ch.PenZones,Zone{First:z.FirstLeg.From,Last:z.LastLeg.To,
			Low:z.ZD,High:z.ZG,Broken:z.State=="closed"&&z.Exit!=nil})
	}
	points,diagnostic:=advancedCausalBSPPrepared(bars,availableAt,ch,zones,runs,cfg,id,limit,refs,probes)
	return AdvancedResult{Identity:id,Chart:ch,Zones:zones,BSPs:points,Status:"core_ready",Diagnostic:diagnostic,
		AsOf:availableAt[len(availableAt)-1],
		InputFingerprint:stableAdvancedHash(struct{Bars []market.Bar; AvailableAt []int64}{bars,availableAt})},nil
}
