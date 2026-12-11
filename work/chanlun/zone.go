package chanlun

// Algorithm semantics: ALGORITHM_SPEC.md advanced-mvp/1.0.0.
// Reference behavior reviewed in chan.py ZS/ZSList.py and ZS/ZS.py at
// 7d123abd085e00a2949667d5fe6abfe4f6c934d7, MIT, Copyright (c) 2022 Memos.
// Independent Go implementation; no upstream code copied.
import "candle/market"

type advancedLeg struct {
	Leg
	ref LegRef
	owner int // index in the confirmed segment list; -1 means unknown/ambiguous
}
type advancedOwner struct {
	leg Leg
	id string
	first,last int // actual contained pen positions
}

func advancedUp(l Leg) bool {return l.To.Price>l.From.Price}

// Cache only the immutable identity within one full analysis. Local index
// and Known belong to the caller's actual snapshot and must never be cached.
type advancedLegIdentity struct {
	Version,Level string
	FromTime,ToTime int64
	FromPrice,ToPrice float64
	Up bool
}
type advancedLegRefCache map[advancedLegIdentity]string

func (cache advancedLegRefCache) ref(l Leg,bars []market.Bar,level string) LegRef {
	key:=advancedLegIdentity{AdvancedAlgorithmVersion,level,bars[l.From.Index].T,bars[l.To.Index].T,l.From.Price,l.To.Price,advancedUp(l)}
	id,ok:=cache[key]
	if !ok {
		id=stableAdvancedHash(key)
		if cache!=nil {cache[key]=id}
	}
	return LegRef{ID:id,Level:level,From:l.From.Index,To:l.To.Index,Known:l.Known}
}
func advancedLegRef(l Leg,bars []market.Bar,level string) LegRef {
	return advancedLegRefCache(nil).ref(l,bars,level)
}

func advancedValidLeg(l Leg,n int) bool {
	return validConfirmedLeg(l)&&l.Known<n&&l.To.Index<n
}

// A segment is an owner only if both endpoint Points match actual pen
// boundaries and all contained members are confirmed, connected and visible
// by the segment's Known index. Overlapping valid segments are ambiguous.
func advancedOwners(run []advancedLeg,segments []Leg,bars []market.Bar) []advancedOwner {
	return advancedOwnersCached(run,segments,bars,nil)
}
func advancedOwnersCached(run []advancedLeg,segments []Leg,bars []market.Bar,refs advancedLegRefCache) []advancedOwner {
	starts:=make(map[Point]int,len(run))
	ends:=make(map[Point]int,len(run))
	for i,l:=range run {starts[l.From]=i;ends[l.To]=i}
	var owners []advancedOwner
	for _,s:=range segments {
		if !advancedValidLeg(s,len(bars)){continue}
		a,ok:=starts[s.From];b,ok2:=ends[s.To]
		if !ok||!ok2||b-a<2||advancedUp(run[a].Leg)!=advancedUp(s)||advancedUp(run[b].Leg)!=advancedUp(s)||run[b].Known>s.Known {continue}
		// An owner contains the complete member range. Every pen lies in
		// this confirmed run, so no filtered boundary can be bridged.
		owner:=advancedOwner{leg:s,id:refs.ref(s,bars,"segment").ID,first:a,last:b}
		owners=append(owners,owner)
	}
	for i:=range run {
		run[i].owner=-1
		for j,o:=range owners {
			if i<o.first||i>o.last {continue}
			if run[i].owner>=0 {run[i].owner=-1;break}
			run[i].owner=j
		}
	}
	return owners
}

func advancedCenters(pens,segments []Leg,bars []market.Bar,id AlgorithmIdentity,mode string) []ZoneMeta {
	return advancedCentersCached(pens,segments,bars,id,mode,nil)
}
// Prepared runs belong to one exact native snapshot, never to a later
// prefix or another analysis. Center formation and BSP eligibility consume
// the same admitted legs/owners; they never mutate that structure.
type advancedPreparedRun struct {
	legs []advancedLeg
	owners []advancedOwner
	positions map[string]int
}
func (r *advancedPreparedRun) positionMap()map[string]int{
	if r.positions==nil{
		r.positions=make(map[string]int,len(r.legs))
		for i,l:=range r.legs{r.positions[l.ref.ID]=i}
	}
	return r.positions
}
func advancedPrepareRuns(pens,segments []Leg,bars []market.Bar,refs advancedLegRefCache) []advancedPreparedRun {
	var out []advancedPreparedRun
	start:=0
	for start<len(pens) {
		if !advancedValidLeg(pens[start],len(bars)){start++;continue}
		end:=start+1
		for end<len(pens)&&advancedValidLeg(pens[end],len(bars))&&connectedLegs(pens[end-1],pens[end]) {end++}
		run:=make([]advancedLeg,end-start)
		for i,l:=range pens[start:end] {run[i]=advancedLeg{Leg:l,ref:refs.ref(l,bars,"pen"),owner:-1}}
		var owners []advancedOwner
		if len(segments)>0{owners=advancedOwnersCached(run,segments,bars,refs)}
		out=append(out,advancedPreparedRun{legs:run,owners:owners})
		start=end
	}
	return out
}
func advancedCentersFromRuns(runs []advancedPreparedRun,id AlgorithmIdentity,mode string)[]ZoneMeta{
	var out []ZoneMeta
	for _,r:=range runs{
		if mode==ZoneNormal {out=append(out,advancedNormal(r.legs,r.owners,id)...)} else {out=append(out,advancedOverSeg(r.legs,r.owners,id)...)}
	}
	return out
}
func advancedCentersCached(pens,segments []Leg,bars []market.Bar,id AlgorithmIdentity,mode string,refs advancedLegRefCache) []ZoneMeta {
	return advancedCentersFromRuns(advancedPrepareRuns(pens,segments,bars,refs),id,mode)
}

func advancedOverlap(l advancedLeg,lo,hi float64)bool {
	return min(hi,l.Span.High.Price)>max(lo,l.Span.Low.Price)
}
func advancedSeed(run []advancedLeg,a,b int,owner advancedOwner,id AlgorithmIdentity,mode string,lo,hi float64) ZoneMeta {
	z:=ZoneMeta{Level:"pen",Mode:mode,OwnerID:owner.id,ZD:lo,ZG:hi,
		DD:run[a].Span.Low.Price,GG:run[a].Span.High.Price,
		FirstLeg:run[a].ref,LastLeg:run[a].ref,State:"formed",
		FormedKnown:max(owner.leg.Known,run[a-1].Known,run[b].Known)}
	entry:=run[a-1].ref
	z.Enter=&entry
	if mode==ZoneNormal {z.SeedIDs=[]string{run[a].ref.ID,run[b].ref.ID}} else {z.SeedIDs=[]string{run[a].ref.ID,run[a+1].ref.ID,run[b].ref.ID}}
	z.ID=stableAdvancedHash(struct{Identity AlgorithmIdentity;Mode,Level,First,Owner string;Seed []string}{
		id,mode,z.Level,z.FirstLeg.ID,z.OwnerID,z.SeedIDs})
	z.UpdatedKnown=z.FormedKnown
	advancedAddMembers(&z,run,a,b,z.FormedKnown)
	return z
}

func advancedAddMembers(z *ZoneMeta,run []advancedLeg,a,b,evidence int) {
	for i:=a;i<=b;i++{
		l:=run[i]
		z.MemberIDs=append(z.MemberIDs,l.ref.ID)
		z.DD=min(z.DD,l.Span.Low.Price)
		z.GG=max(z.GG,l.Span.High.Price)
		z.LastLeg=l.ref
		z.UpdatedKnown=max(z.UpdatedKnown,l.Known,evidence)
	}
}

// A boundary is only a confirmed exit if the first unconsumed confirmed
// neighbor ends strictly outside the frozen core in its actual direction.
// No next member means pending (no fabricated exit). Owner/next decision
// evidence is carried separately from the boundary leg's own Known.
func advancedClose(z *ZoneMeta,run []advancedLeg,next,decision int,pending bool) {
	if next>=len(run) {z.State="pending";return}
	r:=run[next].ref
	z.Neighbor=&r
	if pending {z.State="pending";return}
	l:=run[next]
	k:=max(z.UpdatedKnown,l.Known,decision)
	z.ClosedKnown=&k
	if advancedUp(l.Leg)&&l.To.Price>z.ZG||!advancedUp(l.Leg)&&l.To.Price<z.ZD {
		z.Exit=&r
		z.State="closed"
	}else{z.State="closed_no_exit"}
}

func advancedNormal(run []advancedLeg,owners []advancedOwner,id AlgorithmIdentity) []ZoneMeta {
	var out []ZoneMeta
	// The first run member cannot seed because its entry is unavailable.
	for i:=1;i+2<len(run);{
		o:=run[i].owner
		if o<0||run[i+1].owner!=o||run[i+2].owner!=o||advancedUp(run[i].Leg)==advancedUp(owners[o].leg) {i++;continue}
		lo:=max(run[i].Span.Low.Price,run[i+2].Span.Low.Price)
		hi:=min(run[i].Span.High.Price,run[i+2].Span.High.Price)
		if lo>=hi {i+=2;continue}
		z:=advancedSeed(run,i,i+2,owners[o],id,ZoneNormal,lo,hi)
		last:=i+2
		decision:=owners[o].leg.Known
		for j:=last+2;j<len(run);j+=2 {
			if run[j-1].owner!=o||run[j].owner!=o {break}
			if !advancedOverlap(run[j],lo,hi) {decision=max(decision,run[j].Known);break}
			advancedAddMembers(&z,run,j-1,j,run[j].Known)
			z.State="extending"
			last=j
		}
		advancedClose(&z,run,last+1,decision,false)
		out=append(out,z)
		i=last+1 // next seed never reuses an already-owned member
	}
	return out
}

func advancedOverSeg(run []advancedLeg,owners []advancedOwner,id AlgorithmIdentity) []ZoneMeta {
	var out []ZoneMeta
	for i:=1;i+2<len(run); {
		o:=run[i].owner
		if o<0||advancedUp(run[i].Leg)==advancedUp(owners[o].leg){i++;continue}
		lo,hi:=chanTriple([]Leg{run[i].Leg,run[i+1].Leg,run[i+2].Leg})
		if lo>=hi {i++;continue}
		z:=advancedSeed(run,i,i+2,owners[o],id,ZoneOverSeg,lo,hi)
		j:=i+3
		for j<len(run)&&advancedOverlap(run[j],lo,hi)&&j+1<len(run)&&advancedOverlap(run[j+1],lo,hi){
			// Admission of j depends on the next CONFIRMED pen. Never
			// retroactively assign the extension to j.Known alone.
			advancedAddMembers(&z,run,j,j,run[j+1].Known)
			z.State="extending"
			j++
		}
		decision:=z.UpdatedKnown
		pending:=j<len(run)&&advancedOverlap(run[j],lo,hi)
		if pending&&j+1<len(run) {
			// A confirmed non-overlapping next pen settles the extension
			// decision. The neighbor stays outside the member list; only
			// its actual directional endpoint can prove an exit. Never
			// backdate this decision to the neighbor's own Known.
			l:=run[j].Leg
			if !advancedOverlap(run[j+1],lo,hi)&&(advancedUp(l)&&l.To.Price>hi||!advancedUp(l)&&l.To.Price<lo) {
				decision=max(decision,run[j+1].Known)
				pending=false
			}
		}
		advancedClose(&z,run,j,decision,pending)
		out=append(out,z)
		i=j
	}
	return out
}
