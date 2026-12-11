package chanlun

import (
	"math"
	"slices"

	"candle/market"
)

// The caller must supply proof-verified first points, not mere eligibility.
// This private stage revalidates current anchor evidence and never promotes
// a candidate. M2 causal proof integration is a separate step.
func advancedFollowEligibility(bars []market.Bar, availableAt []int64, pens []Leg, zones []ZoneMeta, anchors []BSP, cfg AdvancedConfig) []BSP {
	return advancedFollowEligibilityCached(bars,availableAt,pens,zones,anchors,cfg,nil)
}
func advancedFollowEligibilityCached(bars []market.Bar, availableAt []int64, pens []Leg, zones []ZoneMeta, anchors []BSP, cfg AdvancedConfig,refs advancedLegRefCache) []BSP {
	id,err:=cfg.Identity()
	if err!=nil||len(bars)==0||len(bars)!=len(availableAt){return nil}
	return advancedFollowEligibilityPrepared(bars,availableAt,advancedPrepareRuns(pens,nil,bars,refs),zones,anchors,cfg,id)
}
func advancedFollowEligibilityPrepared(bars []market.Bar,availableAt []int64,runs []advancedPreparedRun,zones []ZoneMeta,anchors []BSP,cfg AdvancedConfig,id AlgorithmIdentity)[]BSP{
	if len(bars)==0||len(bars)!=len(availableAt)||len(anchors)==0{return nil}
	var out []BSP
	for i:=range runs{
		r:=&runs[i]
		run,positions:=r.legs,r.positionMap()
		for _,anchor:=range anchors{
			x,ok:=positions[anchor.LegID]
			if !ok||!advancedAnchorValid(anchor,run[x],bars,availableAt,id){continue}
			az:=advancedAnchorZone(anchor,zones,run,positions,cfg)
			if az==nil{continue}
			if q,ok:=advancedSecond(anchor,x,run,bars,availableAt,id,cfg);ok{out=append(out,q)}
			// 3b uses the immutable core of the anchor zone. Revalidate
			// its actual identity and never substitute a later center.
			if u:=advancedFirstBreak(run,x+1,anchor.Side,az);u>=0{
				if q,ok:=advancedThird(anchor,az,"3b",u,run,bars,availableAt,id);ok{out=append(out,q)}
			}
			// 3a: select the first subsequent structurally valid zone,
			// before testing its breakout/retest. Never skip failure.
			var first *ZoneMeta
			for i:=range zones{
				z:=&zones[i]
				f,ok:=positions[z.FirstLeg.ID]
				if !ok||f<=x||z.ID==az.ID||z.Mode!=cfg.ZoneMode||!advancedZoneInRun(z,run,positions){continue}
				if first==nil||z.FirstLeg.From<first.FirstLeg.From||
					z.FirstLeg.From==first.FirstLeg.From&&(z.FormedKnown<first.FormedKnown||
						z.FormedKnown==first.FormedKnown&&z.ID<first.ID){first=z}
			}
			if first==nil||first.FormedKnown<anchor.ConfirmedIndex||first.State!="closed"||first.Exit==nil||first.ClosedKnown==nil{continue}
			last:=positions[first.LastLeg.ID]
			u,ok:=positions[first.Exit.ID]
			if !ok||u!=last+1||u<=x||advancedFirstBreak(run,u,anchor.Side,first)!=u{continue}
			if q,ok:=advancedThird(anchor,first,"3a",u,run,bars,availableAt,id);ok{out=append(out,q)}
		}
	}
	return advancedChooseFollow(out,zones)
}

func advancedPointID(id AlgorithmIdentity,b BSP)string{
	return stableAdvancedHash(struct{Identity AlgorithmIdentity;Level,Type,Side,Leg,Zone,Related string}{
		id,"pen",b.Type,b.Side,b.LegID,b.ZoneID,b.RelatedBSP})
}
func advancedAnchorValid(a BSP,x advancedLeg,bars []market.Bar,at []int64,id AlgorithmIdentity)bool{
	return a.Status=="confirmed"&&a.ConfirmedIndex>=a.KnownIndex&&a.KnownIndex>=x.Known&&a.ConfirmedIndex<len(bars)&&
		a.EndIndex==x.To.Index&&a.EndAt==bars[x.To.Index].T&&a.Price==x.To.Price&&
		a.KnownAt==at[a.KnownIndex]&&a.ConfirmedAt==at[a.ConfirmedIndex]&&a.ConfirmedAt>=a.KnownAt&&
		a.ID==advancedPointID(id,a)&&a.RelatedBSP==""&&a.OwnerID!=""&&
		((a.Type=="B1"&&a.Side=="buy"&&!advancedUp(x.Leg))||(a.Type=="S1"&&a.Side=="sell"&&advancedUp(x.Leg)))
}

// Check exact adjacent continuous membership and the seed core. No new
// inferred zone, and no extension across a missing or provisional pen.
func advancedZoneInRun(z *ZoneMeta,run []advancedLeg,pos map[string]int)bool{
	f,ok:=pos[z.FirstLeg.ID];l,ok2:=pos[z.LastLeg.ID]
	if !ok||!ok2||l<f||l-f+1!=len(z.MemberIDs)||len(z.MemberIDs)<3||z.OwnerID==""||
		len(z.SeedIDs)<2||!advancedFinite(z.ZD)||!advancedFinite(z.ZG)||!(z.ZD<z.ZG){return false}
	if z.Enter==nil||f==0||run[f-1].ref.ID!=z.Enter.ID{return false}
	for i,k:=range z.MemberIDs{if k!=run[f+i].ref.ID{return false}}
	return true
}
func advancedAnchorZone(a BSP,zones []ZoneMeta,run []advancedLeg,pos map[string]int,cfg AdvancedConfig)*ZoneMeta{
	for i:=range zones{
		z:=&zones[i]
		if z.ID==a.ZoneID&&z.OwnerID==a.OwnerID&&z.Mode==cfg.ZoneMode&&
			z.ZD==a.ZoneZD&&z.ZG==a.ZoneZG&&slices.Equal(z.SeedIDs,a.ZoneSeedIDs)&&
			z.State=="closed"&&z.Exit!=nil&&z.Exit.ID==a.LegID&&z.ClosedKnown!=nil&&
			*z.ClosedKnown<=a.ConfirmedIndex&&advancedZoneInRun(z,run,pos){return z}
	}
	return nil
}

func advancedFollowPoint(a BSP,zid,owner string,seeds []string,lo,hi float64,l advancedLeg,
	kind,variant string,known int,evidence []string,bars []market.Bar,at []int64,id AlgorithmIdentity)(BSP,bool){
	if known<l.Known||known>=len(bars)||known<l.To.Index||at[known]<bars[l.To.Index].T{return BSP{},false}
	b:=BSP{Type:kind,Side:a.Side,Variant:variant,LegID:l.ref.ID,ZoneID:zid,RelatedBSP:a.ID,OwnerID:owner,
		EvidenceLegIDs:slices.Clone(evidence),ZoneSeedIDs:slices.Clone(seeds),ZoneZD:lo,ZoneZG:hi,
		Price:l.To.Price,EndIndex:l.To.Index,KnownIndex:known,ConfirmedIndex:-1,
		EndAt:bars[l.To.Index].T,KnownAt:at[known],Status:"candidate"}
	b.ID=advancedPointID(id,b)
	return b,true
}

func advancedSecond(a BSP,x int,run []advancedLeg,bars []market.Bar,at []int64,id AlgorithmIdentity,cfg AdvancedConfig)(BSP,bool){
	if x+2>=len(run){return BSP{},false}
	r,p:=run[x+1],run[x+2]
	buy:=a.Side=="buy"
	if advancedUp(r.Leg)!=buy||advancedUp(p.Leg)==buy{return BSP{},false}
	if buy&&(p.To.Price<=a.Price||p.Span.Low.Price<=a.Price)||!buy&&(p.To.Price>=a.Price||p.Span.High.Price>=a.Price){return BSP{},false}
	amp:=math.Abs(r.To.Price-r.From.Price)
	if amp<=0||!advancedFinite(amp){return BSP{},false}
	ratio:=math.Abs(p.To.Price-p.From.Price)/amp
	if !advancedFinite(ratio)||ratio>cfg.MaxB2Retrace{return BSP{},false}
	kind:="S2";if buy{kind="B2"}
	b,ok:=advancedFollowPoint(a,a.ZoneID,a.OwnerID,a.ZoneSeedIDs,a.ZoneZD,a.ZoneZG,p,kind,"",
		max(a.ConfirmedIndex,r.Known,p.Known),[]string{a.LegID,r.ref.ID,p.ref.ID},bars,at,id)
	if !ok{return BSP{},false}
	b.Ratio=&ratio;b.RatioKind="retrace_ratio"
	return b,true
}

// The first directional out-of-core end after start is decisive. If it
// starts already outside (rather than crossing the frozen core boundary),
// fail the search; never use a later crossing to hide the earlier break.
func advancedFirstBreak(run []advancedLeg,start int,side string,z *ZoneMeta)int{
	buy:=side=="buy"
	for i:=start;i<len(run);i++{
		l:=run[i].Leg
		if advancedUp(l)!=buy{continue}
		if buy&&l.To.Price>z.ZG{
			if l.From.Price<=z.ZG{return i};return -1
		}
		if !buy&&l.To.Price<z.ZD{
			if l.From.Price>=z.ZD{return i};return -1
		}
	}
	return -1
}
func advancedThird(a BSP,z *ZoneMeta,variant string,u int,run []advancedLeg,bars []market.Bar,at []int64,id AlgorithmIdentity)(BSP,bool){
	if u+1>=len(run)||z.ClosedKnown==nil{return BSP{},false}
	b,r:=run[u],run[u+1]
	buy:=a.Side=="buy"
	if advancedUp(b.Leg)!=buy||advancedUp(r.Leg)==buy||b.From.Index<a.EndIndex||
		(buy&&(b.From.Price>z.ZG||b.To.Price<=z.ZG||r.Span.Low.Price<z.ZG))||
		(!buy&&(b.From.Price<z.ZD||b.To.Price>=z.ZD||r.Span.High.Price>z.ZD)){return BSP{},false}
	// The zone must exist structurally before this break (no future
	// seed). Its later confirmation may be a dependency of the point.
	if z.FirstLeg.From>=b.From.Index||z.LastLeg.To>b.From.Index{return BSP{},false}
	kind:="S3";if buy{kind="B3"}
	evidence:=append([]string{a.LegID,z.Enter.ID},z.MemberIDs...)
	evidence=append(evidence,b.ref.ID,r.ref.ID)
	return advancedFollowPoint(a,z.ID,z.OwnerID,z.SeedIDs,z.ZD,z.ZG,r,kind,variant,
		max(a.ConfirmedIndex,z.FormedKnown,z.UpdatedKnown,*z.ClosedKnown,b.Known,r.Known),evidence,bars,at,id)
}

// Same type and endpoint choose latest eligible seed, then earliest Known,
// then lexical ID. Different types at the same endpoint coexist.
func advancedChooseFollow(points []BSP,zones []ZoneMeta)[]BSP{
	seed:=map[string]int{}
	for _,z:=range zones{seed[z.ID]=z.FirstLeg.From}
	type key struct{Type,Leg string}
	chosen:=map[key]int{}
	var out []BSP
	for _,p:=range points{
		k:=key{p.Type,p.LegID}
		if i,ok:=chosen[k];ok{
			q:=out[i]
			if seed[p.ZoneID]>seed[q.ZoneID]||seed[p.ZoneID]==seed[q.ZoneID]&&
				(p.KnownIndex<q.KnownIndex||p.KnownIndex==q.KnownIndex&&p.ID<q.ID){out[i]=p}
		}else{chosen[k]=len(out);out=append(out,p)}
	}
	return out
}
