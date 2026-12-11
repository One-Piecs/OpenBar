package chanlun

import (
	"reflect"
	"testing"

	"candle/market"
)

func TestChanAdvancedLegIdentityCache(t *testing.T){
	b,p,_:=m1Structure([]float64{90,120,95,110,100,123,102,135},[]int{6})
	cache:=make(advancedLegRefCache)
	l:=p[1]
	ref:=cache.ref(l,b,"pen")
	// Use the exact pre-optimization wire, independently of the new key type.
	want:=stableAdvancedHash(struct{
		Version,Level string
		FromTime,ToTime int64
		FromPrice,ToPrice float64
		Up bool
	}{AdvancedAlgorithmVersion,"pen",b[l.From.Index].T,b[l.To.Index].T,l.From.Price,l.To.Price,advancedUp(l)})
	if ref.ID!=want||len(cache)!=1{t.Fatal("wire identity changed")}
	revised:=l;revised.Known++
	got:=cache.ref(revised,b,"pen")
	if got.ID!=ref.ID||got.Known!=revised.Known||len(cache)!=1{t.Fatal("cached stale Known")}
	if got:=cache.ref(l,b,"segment");got.ID==ref.ID{t.Fatal("level alias")}
	corrected:=l;corrected.To.Price+=.1
	if got:=cache.ref(corrected,b,"pen");got.ID==ref.ID{t.Fatal("endpoint revision alias")}
	shift:=append([]market.Bar{{T:b[0].T-60000}},b...)
	moved:=l;moved.From.Index++;moved.To.Index++;moved.Known++
	got=cache.ref(moved,shift,"pen")
	if got.ID!=ref.ID||got.From!=moved.From.Index||got.To!=moved.To.Index||got.Known!=moved.Known{t.Fatal("cached stale local indices")}
}
func TestChanAdvancedCachedAndUncachedCoreDependencies(t *testing.T){
	for _,name:=range []string{"trend_dense","waves","reversals"}{
		b,a:=m1OracleBars(name,360)
		h,ok:=advancedHistogram(b);if !ok{t.Fatal("histogram")}
		for _,mode:=range []string{ZoneNormal,ZoneOverSeg}{
			cfg:=DefaultAdvancedConfig();cfg.ZoneMode=mode
			id,e:=cfg.Identity();if e!=nil{t.Fatal(e)}
			refs:=make(advancedLegRefCache)
			for _,n:=range []int{146,230,360}{
				ch:=Analyze(b[:n],cfg.Old)
				z:=advancedCenters(ch.Pens,ch.Segments,b[:n],id,mode)
				fast:=advancedCentersCached(ch.Pens,ch.Segments,b[:n],id,mode,refs)
				if !reflect.DeepEqual(z,fast){t.Fatal("center cache divergence")}
				x:=advancedB1Eligibility(b[:n],a[:n],ch.Pens,ch.Segments,z,h[:n],cfg)
				y:=advancedB1EligibilityCached(b[:n],a[:n],ch.Pens,ch.Segments,fast,h[:n],cfg,refs)
				if !reflect.DeepEqual(x,y){t.Fatal("first eligibility cache divergence")}
				cached,cd:=advancedCausalBSPCached(b[:n],a[:n],ch,fast,cfg,id,advancedHistoricalProbeLimit,refs)
				uncached,ud:=advancedCausalBSPCached(b[:n],a[:n],ch,z,cfg,id,advancedHistoricalProbeLimit,nil)
				if cd!=ud||!reflect.DeepEqual(cached,uncached){t.Fatal("causal cache divergence")}
			}
		}
	}
}


func TestChanAdvancedEvidenceWireCache(t *testing.T){
	// A real native structural candidate supplies the full zone and pen
	// records; compare exact wire SHA against the pre-optimization typed
	// JSON oracle, not just ID or rounded prices.
	b,a:=m1OracleBars("trend_dense",360)
	cfg:=DefaultAdvancedConfig()
	id,e:=cfg.Identity();if e!=nil{t.Fatal(e)}
	h,ok:=advancedHistogram(b);if !ok{t.Fatal("histogram")}
	c:=make(advancedEvidenceEncodingCache)
	count:=0
	for _,n:=range []int{146,230,360}{
		ch:=Analyze(b[:n],cfg.Old)
		z:=advancedCenters(ch.Pens,ch.Segments,b[:n],id,cfg.ZoneMode)
		for _,p:=range advancedB1Eligibility(b[:n],a[:n],ch.Pens,ch.Segments,z,h[:n],cfg){
			want:=advancedEvidenceHash(p,ch,z,"")
			if got:=advancedEvidenceHashCached(p,ch,z,"",c);got==""||got!=want{t.Fatalf("changed canonical evidence %s",got)}
			count++
			// Cache key must distinguish exact Known and span revisions.
			revised:=ch
			revised.Pens=append([]Leg(nil),ch.Pens...)
			for i,l:=range revised.Pens{
				if l.Confirmed&&l.Known<=p.KnownIndex{
					revised.Pens[i].Span.High.Price+=.01
					break
				}
			}
			w:=advancedEvidenceHash(p,revised,z,"")
			if g:=advancedEvidenceHashCached(p,revised,z,"",c);g!=w||g==want{t.Fatal("span revision reused stale evidence")}
			// nil lists preserve wire null; unknown related anchor is rejected.
			empty:=Chart{}
			if g,w:=advancedEvidenceHashCached(p,empty,z,"",c),advancedEvidenceHash(p,empty,z,"");g!=w{t.Fatal("nil list wire mismatch")}
			follow:=p;follow.RelatedBSP="anchor"
			if g:=advancedEvidenceHashCached(follow,ch,z,"",c);g!=""{t.Fatal("missing anchor accepted")}
			if g,w:=advancedEvidenceHashCached(follow,ch,z,"abc",c),advancedEvidenceHash(follow,ch,z,"abc");g!=w{t.Fatal("anchor wire mismatch")}
		}
	}
	if count==0||len(c)==0{t.Fatal("vacuous cache test")}
}


func TestChanAdvancedNativeChainReuse(t *testing.T){
	for _,name:=range []string{"trend","dense_consolidation","inclusion_alternation"}{
		b:=m2BenchFixture(name)
		for _,old:=range []bool{false,true}{
			for _,n:=range []int{1,35,146,360,2400}{
				want:=Analyze(b[:n],old)
				got:=advancedNativeStructure(b[:n],old)
				got.SegmentZones=Zones(got.Segments)
				want.PenZones=nil
				if !reflect.DeepEqual(got,want){t.Fatalf("native chain differs %s old=%t n=%d",name,old,n)}
			}
		}
	}
}


func TestChanAdvancedProofMemoRevision(t *testing.T){
	b,a:=m1OracleBars("trend_dense",360)
	cfg:=DefaultAdvancedConfig();id,e:=cfg.Identity();if e!=nil{t.Fatal(e)}
	h,ok:=advancedHistogram(b);if !ok{t.Fatal("histogram")}
	ch:=Analyze(b,cfg.Old);z:=advancedCenters(ch.Pens,ch.Segments,b,id,cfg.ZoneMode)
	c:=advancedProofContext{evidence:make(advancedEvidenceEncodingCache),memo:make(map[advancedEvidenceMemoKey]advancedEvidenceMemoValue)}
	s:=&advancedProofSnapshot{chart:ch,zones:z}
	rows:=advancedB1Eligibility(b,a,ch.Pens,ch.Segments,z,h,cfg)
	if len(rows)==0{t.Fatal("no native proof fixture")}
	p:=rows[0]
	want:=advancedEvidenceHash(p,ch,z,"")
	if got:=c.evidenceFor(p,s,"");got!=want||got==""{t.Fatal("initial proof memo")}
	if got:=c.evidenceFor(p,s,"");got!=want{t.Fatal("same evidence memo")}
	// Deliberately change an actual confirmed leg's span, with the same
	// point identity and Known. This must NOT inherit the earlier hash.
	revised:=ch;revised.Pens=append([]Leg(nil),ch.Pens...)
	changed:=false
	for i,l:=range revised.Pens{if l.Confirmed&&l.Known<=p.KnownIndex{revised.Pens[i].Span.High.Price+=.01;changed=true;break}}
	if !changed{t.Fatal("vacuous revision")}
	x:=&advancedProofSnapshot{chart:revised,zones:z}
	if got,w:=c.evidenceFor(p,x,""),advancedEvidenceHash(p,revised,z,"");got!=w||got==want{t.Fatal("memo reused revised evidence")}
	if got:=c.evidenceFor(p,s,"");got!=want{t.Fatal("memo failed original snapshot recovery")}
}


// One immutable snapshot can share the prepared runs, but cannot share
// them with another input cutoff. Include disconnected/provisional pens
// and ambiguous owners, not only the common single-run case.
func TestChanAdvancedPreparedRunReuse(t *testing.T){
	b,p,s:=m1Structure([]float64{90,120,95,110,100,123,102,135,130,140},[]int{6})
	for _,variant:=range []string{"full","unconfirmed","gap","ambiguous","no-owner"}{
		pens:=append([]Leg(nil),p...)
		segs:=append([]Leg(nil),s...)
		switch variant{
		case "unconfirmed":pens[3].Confirmed=false
		case "gap":pens[3].From.Index++
		case "ambiguous":segs=append(segs,segs[0])
		case "no-owner":segs=nil
		}
		refs:=make(advancedLegRefCache)
		runs:=advancedPrepareRuns(pens,segs,b,refs)
		cfg:=DefaultAdvancedConfig();id,e:=cfg.Identity();if e!=nil{t.Fatal(e)}
		for _,mode:=range []string{ZoneNormal,ZoneOverSeg}{
			cfg.ZoneMode=mode;id,e=cfg.Identity();if e!=nil{t.Fatal(e)}
			got:=advancedCentersFromRuns(runs,id,mode)
			want:=advancedCenters(pens,segs,b,id,mode)
			if !reflect.DeepEqual(got,want){t.Fatalf("center reuse %s %s",variant,mode)}
			a:=make([]int64,len(b));for i,x:=range b{a[i]=x.T+60000}
			h,ok:=advancedHistogram(b);if !ok{t.Fatal("histogram")}
			x:=advancedB1EligibilityPrepared(b,a,runs,got,h,cfg,id)
			y:=advancedB1Eligibility(b,a,pens,segs,want,h,cfg)
			if !reflect.DeepEqual(x,y){t.Fatalf("first reuse %s %s",variant,mode)}
			ch:=Chart{Pens:pens,Segments:segs}
			x,d:=advancedCausalBSPPrepared(b,a,ch,got,runs,cfg,id,len(b),refs,nil)
			y,f:=advancedCausalBSPWithLimit(b,a,ch,want,cfg,id,len(b))
			if d!=f||!reflect.DeepEqual(x,y){t.Fatalf("causal reuse %s %s",variant,mode)}
		}
	}
}
