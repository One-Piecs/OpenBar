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
