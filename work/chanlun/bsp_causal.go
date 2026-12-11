package chanlun

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"hash"
	"reflect"
	"sort"

	"candle/market"
)

// Retain the original eight-probe path for explicit regression tests.
// Production visits only requested distinct dependency boundaries (at
// most len(bars) unique indices), never enumerates every raw prefix.
// A missing or changed exact dependency still cannot be confirmed.
const advancedHistoricalProbeLimit = 8

type advancedProofSnapshot struct {
	chart                       Chart
	zones                       []ZoneMeta
	runs                        []advancedPreparedRun
	first                       []BSP
	firstReady                  bool
	proved                      []BSP
	provedReady, provedComplete bool
	follow                      []BSP
	followReady, followComplete bool
}
type advancedProofContext struct {
	bars          []market.Bar
	at            []int64
	h             []float64
	cfg           AdvancedConfig
	id            AlgorithmIdentity
	snapshots     map[int]*advancedProofSnapshot
	refs          advancedLegRefCache           // local to one AnalyzeAdvanced call
	evidence      advancedEvidenceEncodingCache // exact full Leg records, including Known
	memo          map[advancedEvidenceMemoKey]advancedEvidenceMemoValue
	probes, limit int
	limited       bool
	// Frozen merge/pivot prefix index for this analysis. Reusing it keeps
	// every snapshot's fractals byte-identical to Fractals(bars[:k+1])
	// instead of recomputing the whole prefix per probe.
	frac *chanFractalPrefixIndex
}

func (c *advancedProofContext) snapshot(k int) *advancedProofSnapshot {
	if k < 0 || k >= len(c.bars) {
		return nil
	}
	if s := c.snapshots[k]; s != nil {
		return s
	}
	if c.probes >= c.limit {
		c.limited = true
		return nil
	}
	c.probes++
	b := c.bars[:k+1]
	if c.frac == nil {
		c.frac = newChanFractalPrefixIndex(c.bars)
	}
	fs := c.frac.prefix(k)
	pens := Pens(fs, c.cfg.Old)
	ch := Chart{Pivots: fs, Pens: pens, Segments: Segments(pens)}
	runs := advancedPrepareRuns(ch.Pens, ch.Segments, b, c.refs)
	s := &advancedProofSnapshot{chart: ch, runs: runs, zones: advancedCentersFromRuns(runs, c.id, c.cfg.ZoneMode)}
	c.snapshots[k] = s
	return s
}

// Include the exact confirmed raw leg/owner records through the lower
// bound, full target zone (members/core/entry/exit/next decision), earlier
// same-owner closed zones used for trend, and the anchor's proof identity.
// This is deliberately stricter than just equal ID or prices. No current
// aggregate Known is part of the signature; dependency Known values ARE.
// Extra historical revisions may cause a conservative candidate.
type advancedEvidenceRecord struct {
	Point          BSP
	Pens, Segments []Leg
	Zones          []ZoneMeta
	Anchor         string
}

// The previous typed JSON encoding remains the test oracle. Both encoders
// use the identical field order and nil-list semantics. Do not narrow the
// proof dependency domain to just the named member IDs.
func advancedEvidenceRecordFor(p BSP, ch Chart, zones []ZoneMeta, anchorHash string) (advancedEvidenceRecord, bool) {
	pens := advancedVisibleLegs(ch.Pens, p.KnownIndex)
	segments := advancedVisibleLegs(ch.Segments, p.KnownIndex)
	point, deps, ok := advancedEvidencePointZones(p, zones, anchorHash)
	if !ok {
		return advancedEvidenceRecord{}, false
	}
	return advancedEvidenceRecord{point, pens, segments, deps, anchorHash}, true
}

func advancedVisibleLegs(legs []Leg, k int) []Leg {
	var out []Leg
	for _, l := range legs {
		if l.Confirmed && l.Known <= k {
			out = append(out, l)
		}
	}
	return out
}

// Shared point/zone selection; the reference encoder still materializes
// the entire filtered leg lists. The optimized encoder streams them.
func advancedEvidencePointZones(p BSP, zones []ZoneMeta, anchorHash string) (BSP, []ZoneMeta, bool) {
	k := p.KnownIndex
	var deps []ZoneMeta
	found := false
	for _, z := range zones {
		if z.ID == p.ZoneID {
			deps = append(deps, z)
			found = true
			continue
		}
		if (p.Type == "B1" || p.Type == "S1") && p.Trend && z.OwnerID == p.OwnerID &&
			z.LastLeg.To < p.EndIndex && z.FormedKnown <= k && z.UpdatedKnown <= k && z.ClosedKnown != nil && *z.ClosedKnown <= k {
			deps = append(deps, z)
		}
	}
	if !found || p.RelatedBSP != "" && anchorHash == "" {
		return BSP{}, nil, false
	}
	p.KnownIndex = 0
	p.KnownAt = 0
	p.ConfirmedIndex = -1
	p.ConfirmedAt = 0
	p.Status = "candidate"
	p.EvidenceHash = ""
	p.ProofDiagnostic = ""
	return p, deps, true
}
func advancedEvidenceHash(p BSP, ch Chart, zones []ZoneMeta, anchorHash string) string {
	r, ok := advancedEvidenceRecordFor(p, ch, zones, anchorHash)
	if !ok {
		return ""
	}
	return stableAdvancedHash(r)
}

// Exact canonical encoding of individual confirmed raw Leg values. Cache
// includes full points, span, Known and confirmation, not merely LegID.
// Its lifetime is one call, including all bounded historical snapshots.
type advancedEvidenceEncodingCache map[Leg][]byte

func advancedEvidenceJSON(v any) []byte {
	b, e := json.Marshal(v)
	if e != nil {
		panic(e)
	}
	return b
}

// Stream the filtered original lists directly, preserving native order
// and the previous encoder's nil (not empty-array) representation. No
// temporary []Leg copy or per-member delimiter allocation.
func (c advancedEvidenceEncodingCache) writeVisibleLegs(h hash.Hash, legs []Leg, k int) {
	open, comma, close, null := []byte("["), []byte(","), []byte("]"), []byte("null")
	any := false
	for _, l := range legs {
		if !l.Confirmed || l.Known > k {
			continue
		}
		if any {
			h.Write(comma)
		} else {
			h.Write(open)
			any = true
		}
		b, ok := c[l]
		if !ok {
			b = advancedEvidenceJSON(l)
			if c != nil {
				c[l] = b
			}
		}
		h.Write(b)
	}
	if any {
		h.Write(close)
	} else {
		h.Write(null)
	}
}
func advancedEvidenceHashCached(p BSP, ch Chart, zones []ZoneMeta, anchorHash string, c advancedEvidenceEncodingCache) string {
	if c == nil {
		return advancedEvidenceHash(p, ch, zones, anchorHash)
	}
	point, deps, ok := advancedEvidencePointZones(p, zones, anchorHash)
	if !ok {
		return ""
	}
	h := sha256.New()
	h.Write([]byte(`{"Point":`))
	h.Write(advancedEvidenceJSON(point))
	h.Write([]byte(`,"Pens":`))
	c.writeVisibleLegs(h, ch.Pens, p.KnownIndex)
	h.Write([]byte(`,"Segments":`))
	c.writeVisibleLegs(h, ch.Segments, p.KnownIndex)
	h.Write([]byte(`,"Zones":`))
	h.Write(advancedEvidenceJSON(deps))
	h.Write([]byte(`,"Anchor":`))
	h.Write(advancedEvidenceJSON(anchorHash))
	h.Write([]byte("}"))
	return hex.EncodeToString(h.Sum(nil))
}

// Reuse a previous complete signature only after comparing the actual
// current normalized point, selected zone records and BOTH full filtered
// native leg sequences. Same ID alone is never sufficient. Memo lives
// inside one immutable input/config/availability call.
type advancedEvidenceMemoKey struct {
	ID, Anchor string
	Known      int
	KnownAt    int64
}
type advancedEvidenceMemoValue struct {
	point BSP
	zones []ZoneMeta
	chart Chart
	hash  string
}

func advancedEqualVisibleLegs(a, b []Leg, k int) bool {
	i, j := 0, 0
	for {
		for i < len(a) && (!a[i].Confirmed || a[i].Known > k) {
			i++
		}
		for j < len(b) && (!b[j].Confirmed || b[j].Known > k) {
			j++
		}
		if i == len(a) || j == len(b) {
			return i == len(a) && j == len(b)
		}
		if a[i] != b[j] {
			return false
		}
		i++
		j++
	}
}
func (c *advancedProofContext) evidenceFor(p BSP, s *advancedProofSnapshot, anchor string) string {
	if c.memo == nil {
		return advancedEvidenceHashCached(p, s.chart, s.zones, anchor, c.evidence)
	}
	key := advancedEvidenceMemoKey{p.ID, anchor, p.KnownIndex, p.KnownAt}
	point, zones, ok := advancedEvidencePointZones(p, s.zones, anchor)
	if !ok {
		return ""
	}
	if old, found := c.memo[key]; found &&
		reflect.DeepEqual(point, old.point) && reflect.DeepEqual(zones, old.zones) &&
		advancedEqualVisibleLegs(s.chart.Pens, old.chart.Pens, p.KnownIndex) &&
		advancedEqualVisibleLegs(s.chart.Segments, old.chart.Segments, p.KnownIndex) {
		return old.hash
	}
	hash := advancedEvidenceHashCached(p, s.chart, s.zones, anchor, c.evidence)
	c.memo[key] = advancedEvidenceMemoValue{point, zones, s.chart, hash}
	return hash
}

func (c *advancedProofContext) firstEligibility(k int, s *advancedProofSnapshot) []BSP {
	if s.firstReady {
		return s.first
	}
	s.firstReady = true
	s.first = advancedB1EligibilityPrepared(c.bars[:k+1], c.at[:k+1], s.runs, s.zones, c.h[:k+1], c.cfg, c.id)
	// Do not serialize every unrelated historical point just to check
	// whether a single requested dependency is present in this prefix.
	// Deterministic order independent of caller map order.
	sort.Slice(s.first, func(i, j int) bool {
		a, b := s.first[i], s.first[j]
		if a.KnownIndex != b.KnownIndex {
			return a.KnownIndex < b.KnownIndex
		}
		return a.ID < b.ID
	})
	return s.first
}

// Preserve the exact existing wire hash and full dependency set. Only
// move computation after the cheap identity/time filter. No hash is
// reused between different snapshots, owners or Known boundaries.
func (c *advancedProofContext) firstEvidence(s *advancedProofSnapshot, i int) BSP {
	p := &s.first[i]
	if p.EvidenceHash == "" {
		p.EvidenceHash = c.evidenceFor(*p, s, "")
	}
	return *p
}
func (c *advancedProofContext) matchFirstEvidence(p BSP, k int, s *advancedProofSnapshot) bool {
	if p.EvidenceHash == "" {
		return false
	}
	for i, x := range c.firstEligibility(k, s) {
		if x.ID == p.ID && x.KnownIndex == p.KnownIndex && x.KnownAt == p.KnownAt && c.firstEvidence(s, i).EvidenceHash == p.EvidenceHash {
			return true
		}
	}
	return false
}
func advancedMatchEvidence(p BSP, rows []BSP) bool {
	if p.EvidenceHash == "" {
		return false
	}
	for _, x := range rows {
		if x.ID == p.ID && x.EvidenceHash == p.EvidenceHash && x.KnownIndex == p.KnownIndex && x.KnownAt == p.KnownAt {
			return true
		}
	}
	return false
}

func (c *advancedProofContext) proveFirst(k int, s *advancedProofSnapshot) ([]BSP, bool) {
	if s.provedReady {
		return s.proved, s.provedComplete
	}
	s.provedReady = true
	s.provedComplete = true
	for i := range c.firstEligibility(k, s) {
		p := c.firstEvidence(s, i)
		bound := p.KnownIndex
		target := c.snapshot(bound)
		p.ProofDiagnostic = "dependency_not_reproduced"
		if target == nil {
			p.ProofDiagnostic = "historical_probe_budget"
			s.provedComplete = false
		} else if bound <= k && c.matchFirstEvidence(p, bound, target) {
			// All exact dependencies carry Known<=bound, including at
			// least one at bound. The independent native prefix actually
			// reproduces the same complete signature and winner there.
			// Earlier prefixes cannot contain those same dependencies.
			p.Status = "confirmed"
			p.ConfirmedIndex = bound
			p.ConfirmedAt = c.at[bound]
			p.ProofDiagnostic = ""
		}
		s.proved = append(s.proved, p)
	}
	return s.proved, s.provedComplete
}

func (c *advancedProofContext) followEligibility(k int, s *advancedProofSnapshot) ([]BSP, bool) {
	if s.followReady {
		return s.follow, s.followComplete
	}
	s.followReady = true
	anchors, complete := c.proveFirst(k, s)
	s.followComplete = complete
	// An unresolved budget could conceal a competing anchor/zone winner.
	// Do not publish a follow proof using a partial anchor search.
	if !complete {
		return nil, false
	}
	hashes := map[string]string{}
	for _, p := range anchors {
		if p.Status == "confirmed" {
			hashes[p.ID] = p.EvidenceHash
		}
	}
	s.follow = advancedFollowEligibilityPrepared(c.bars[:k+1], c.at[:k+1], s.runs, s.zones, anchors, c.cfg, c.id)
	for i := range s.follow {
		p := &s.follow[i]
		p.EvidenceHash = c.evidenceFor(*p, s, hashes[p.RelatedBSP])
	}
	sort.Slice(s.follow, func(i, j int) bool {
		a, b := s.follow[i], s.follow[j]
		if a.KnownIndex != b.KnownIndex {
			return a.KnownIndex < b.KnownIndex
		}
		return a.ID < b.ID
	})
	return s.follow, true
}

func advancedCausalBSP(bars []market.Bar, at []int64, ch Chart, zones []ZoneMeta, cfg AdvancedConfig, id AlgorithmIdentity) ([]BSP, string) {
	return advancedCausalBSPWithLimit(bars, at, ch, zones, cfg, id, len(bars))
}
func advancedCausalBSPWithLimit(bars []market.Bar, at []int64, ch Chart, zones []ZoneMeta, cfg AdvancedConfig, id AlgorithmIdentity, limit int) ([]BSP, string) {
	return advancedCausalBSPCached(bars, at, ch, zones, cfg, id, limit, make(advancedLegRefCache))
}
func advancedCausalBSPCached(bars []market.Bar, at []int64, ch Chart, zones []ZoneMeta, cfg AdvancedConfig, id AlgorithmIdentity, limit int, refs advancedLegRefCache) ([]BSP, string) {
	return advancedCausalBSPTracked(bars, at, ch, zones, cfg, id, limit, refs, nil)
}
func advancedCausalBSPTracked(bars []market.Bar, at []int64, ch Chart, zones []ZoneMeta, cfg AdvancedConfig, id AlgorithmIdentity, limit int, refs advancedLegRefCache, probes *int) ([]BSP, string) {
	if len(zones) == 0 || len(bars) < advancedMomentumWarmup {
		if probes != nil {
			*probes = 0
		}
		return nil, ""
	}
	return advancedCausalBSPPrepared(bars, at, ch, zones, advancedPrepareRuns(ch.Pens, ch.Segments, bars, refs), cfg, id, limit, refs, probes)
}
func advancedCausalBSPPrepared(bars []market.Bar, at []int64, ch Chart, zones []ZoneMeta, runs []advancedPreparedRun, cfg AdvancedConfig, id AlgorithmIdentity, limit int, refs advancedLegRefCache, probes *int) ([]BSP, string) {
	if probes != nil {
		*probes = 0
	}
	if len(zones) == 0 || len(bars) < advancedMomentumWarmup {
		return nil, ""
	}
	h, ok := advancedHistogram(bars)
	if !ok {
		return nil, "invalid_advanced_momentum"
	}
	k := len(bars) - 1
	s := &advancedProofSnapshot{chart: ch, zones: zones, runs: runs}
	c := advancedProofContext{bars: bars, at: at, h: h, cfg: cfg, id: id, limit: max(0, limit),
		snapshots: map[int]*advancedProofSnapshot{k: s}, refs: refs}
	if refs != nil {
		c.evidence = make(advancedEvidenceEncodingCache)
		c.memo = make(map[advancedEvidenceMemoKey]advancedEvidenceMemoValue)
	}
	first, _ := c.proveFirst(k, s)
	out := append([]BSP(nil), first...)
	follow, _ := c.followEligibility(k, s)
	for _, p := range follow {
		bound := p.KnownIndex
		target := c.snapshot(bound)
		p.ProofDiagnostic = "dependency_not_reproduced"
		if target == nil {
			p.ProofDiagnostic = "historical_probe_budget"
		} else if bound <= k {
			rows, complete := c.followEligibility(bound, target)
			if !complete {
				p.ProofDiagnostic = "historical_probe_budget"
			} else if advancedMatchEvidence(p, rows) {
				p.Status = "confirmed"
				p.ConfirmedIndex = bound
				p.ConfirmedAt = c.at[bound]
				p.ProofDiagnostic = ""
			}
		}
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.EndIndex != b.EndIndex {
			return a.EndIndex < b.EndIndex
		}
		if a.Type != b.Type {
			return a.Type < b.Type
		}
		return a.ID < b.ID
	})
	diagnostic := ""
	if c.limited {
		diagnostic = "historical_probe_budget"
	}
	if probes != nil {
		*probes = c.probes
	}
	return out, diagnostic
}
