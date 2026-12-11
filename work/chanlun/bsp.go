package chanlun

import "candle/market"

// M2 eligibility only. A record produced here is NOT a confirmed event.
// The causal proof layer must validate first-visible exact identity and
// dependency signatures before public AnalyzeAdvanced exposes BSP results.
// Keeping this private also prevents M1 callers from interpreting unfinished
// historical reconstruction as confirmed signals.
func advancedB1Eligibility(bars []market.Bar,availableAt []int64,pens,segments []Leg,zones []ZoneMeta,h []float64,cfg AdvancedConfig) []BSP {
	return advancedB1EligibilityCached(bars,availableAt,pens,segments,zones,h,cfg,nil)
}
func advancedB1EligibilityCached(bars []market.Bar,availableAt []int64,pens,segments []Leg,zones []ZoneMeta,h []float64,cfg AdvancedConfig,refs advancedLegRefCache) []BSP {
	id,err:=cfg.Identity()
	if err!=nil||len(bars)==0||len(availableAt)!=len(bars)||len(h)!=len(bars){return nil}
	var out []BSP
	// Same confirmed-run partition as M1. Never skip an invalid pen and
	// join its neighbors. Reuse exact owner resolution and stable leg IDs.
	for start:=0;start<len(pens);{
		if !advancedValidLeg(pens[start],len(bars)){start++;continue}
		end:=start+1
		for end<len(pens)&&advancedValidLeg(pens[end],len(bars))&&connectedLegs(pens[end-1],pens[end]){end++}
		run:=make([]advancedLeg,end-start)
		for i,l:=range pens[start:end]{run[i]=advancedLeg{Leg:l,ref:refs.ref(l,bars,"pen"),owner:-1}}
		owners:=advancedOwnersCached(run,segments,bars,refs)
		positions:=make(map[string]int,len(run))
		for i,l:=range run{positions[l.ref.ID]=i}
		for oi,o:=range owners{
			// Last confirmed owner member must be the segment endpoint.
			x:=o.last
			if run[x].owner!=oi||run[x].To!=o.leg.To||advancedUp(run[x].Leg)!=advancedUp(o.leg){continue}
			// Select the latest zone in the actual owner, BEFORE checking
			// B1 qualification: do not skip a later failed/pending zone
			// in order to manufacture a point from an earlier one.
			var selected *ZoneMeta
			for i:=range zones{
				z:=&zones[i]
				f,ok:=positions[z.FirstLeg.ID]
				if !ok||f<o.first||f>x||run[f].owner!=oi||z.OwnerID!=o.id||z.Mode!=cfg.ZoneMode||z.Level!="pen"{continue}
				if selected==nil||z.FirstLeg.From>selected.FirstLeg.From||
					z.FirstLeg.From==selected.FirstLeg.From&&(z.FormedKnown<selected.FormedKnown||
						z.FormedKnown==selected.FormedKnown&&z.ID<selected.ID){selected=z}
			}
			if selected==nil{continue}
			z:=selected
			if z.State!="closed"||z.Exit==nil||z.Enter==nil||z.ClosedKnown==nil||
				z.Exit.ID!=run[x].ref.ID||len(z.SeedIDs)<2||len(z.MemberIDs)<3{continue}
			f,ok:=positions[z.FirstLeg.ID];last,ok2:=positions[z.LastLeg.ID];entry,ok3:=positions[z.Enter.ID]
			if !ok||!ok2||!ok3||entry!=f-1||last!=x-1||x-entry<=2||last-f+1!=len(z.MemberIDs){continue}
			// Recheck exact continuous member identities; references must
			// resolve in the same run, not only by overlapping price range.
			valid:=true
			for j,k:=range z.MemberIDs{if run[f+j].ref.ID!=k{valid=false;break}}
			if !valid||advancedUp(run[entry].Leg)!=advancedUp(run[x].Leg){continue}
			iLeg,xLeg:=run[entry].Leg,run[x].Leg
			up:=advancedUp(xLeg)
			if up {
				if !(xLeg.To.Price>z.ZG&&xLeg.To.Price>iLeg.To.Price&&xLeg.To.Price>z.GG){continue}
			}else if !(xLeg.To.Price<z.ZD&&xLeg.To.Price<iLeg.To.Price&&xLeg.To.Price<z.DD){continue}
			ratio,ok:=advancedMomentumRatio(h,iLeg,xLeg,cfg.Momentum)
			if !ok||ratio>cfg.DivergenceThreshold{continue}
			known:=max(o.leg.Known,iLeg.Known,xLeg.Known,z.FormedKnown,z.UpdatedKnown,*z.ClosedKnown)
			if known<xLeg.To.Index||known>=len(bars)||availableAt[known]<bars[xLeg.To.Index].T{continue}
			kind,side:="B1","buy";if up{kind,side="S1","sell"}
			trend:=false
			for _,prev:=range zones{
				if prev.OwnerID!=o.id||prev.Mode!=cfg.ZoneMode||prev.ID==z.ID||prev.LastLeg.To>=z.FirstLeg.From||
					prev.FormedKnown>known||prev.UpdatedKnown>known||prev.ClosedKnown==nil||*prev.ClosedKnown>known{continue}
				if up&&z.ZD>prev.ZG||!up&&z.ZG<prev.ZD{trend=true;break}
			}
			b:=BSP{Type:kind,Side:side,LegID:run[x].ref.ID,ZoneID:z.ID,OwnerID:o.id,
				EvidenceLegIDs:append(append([]string{run[entry].ref.ID},z.MemberIDs...),run[x].ref.ID),
				ZoneSeedIDs:append([]string(nil),z.SeedIDs...),ZoneZD:z.ZD,ZoneZG:z.ZG,RatioKind:"momentum_ratio",
				Trend:trend,Price:xLeg.To.Price,EndIndex:xLeg.To.Index,KnownIndex:known,
				ConfirmedIndex:-1,EndAt:bars[xLeg.To.Index].T,KnownAt:availableAt[known],
				Status:"candidate",MetricName:cfg.Momentum,Ratio:&ratio}
			b.ID=stableAdvancedHash(struct{Identity AlgorithmIdentity;Level,Type,Side,Leg,Zone,Related string}{
				id,"pen",kind,side,b.LegID,b.ZoneID,b.RelatedBSP})
			out=append(out,b)
		}
		start=end
	}
	return out
}
