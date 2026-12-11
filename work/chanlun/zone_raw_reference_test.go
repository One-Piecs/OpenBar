package chanlun

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"reflect"
	"testing"
	"candle/market"
)

type m1RawPoint struct{Index int;Price float64}
type m1RawLeg struct{From,To m1RawPoint;Sure bool}
type m1RawZoneShape struct{First,Last int;ZD,ZG,DD,GG float64;Sure bool}
type m1RawZone struct{FirstPen,LastPen int;ZD,ZG,DD,GG float64;Sure bool}
type m1RawSnapshot struct{
	Fractals []struct{Point m1RawPoint;Type string}
	Pens,Segments []m1RawLeg
	Zones []m1RawZone
}
type m1RawShape struct{
	Fractals []struct{Point m1RawPoint;Type string}
	Pens,Segments []m1RawLeg
	Zones []m1RawZoneShape
}
func m1RawShapes(p m1RawSnapshot,g AdvancedResult)(m1RawShape,m1RawShape,error){
	var ref,goShape m1RawShape
	ref.Fractals=p.Fractals
	point:=func(p Point)m1RawPoint{return m1RawPoint{p.Index,p.Price}}
	for _,f:=range g.Chart.Pivots{
		k:="BOTTOM";if f.Top{k="TOP"}
		goShape.Fractals=append(goShape.Fractals,struct{Point m1RawPoint;Type string}{point(f.Point),k})
	}
	leg:=func(l Leg)m1RawLeg{return m1RawLeg{point(l.From),point(l.To),l.Confirmed}}
	ref.Pens,ref.Segments=p.Pens,p.Segments
	for _,l:=range g.Chart.Pens{goShape.Pens=append(goShape.Pens,leg(l))}
	for _,l:=range g.Chart.Segments{goShape.Segments=append(goShape.Segments,leg(l))}
	for _,z:=range p.Zones{
		if z.FirstPen<0||z.LastPen<z.FirstPen||z.LastPen>=len(p.Pens){return ref,goShape,fmt.Errorf("reference zone index invalid")}
		ref.Zones=append(ref.Zones,m1RawZoneShape{
			p.Pens[z.FirstPen].From.Index,p.Pens[z.LastPen].To.Index,z.ZD,z.ZG,z.DD,z.GG,z.Sure})
	}
	for _,z:=range g.Zones{
		goShape.Zones=append(goShape.Zones,m1RawZoneShape{z.FirstLeg.From,z.LastLeg.To,z.ZD,z.ZG,z.DD,z.GG,true})
	}
	return ref,goShape,nil
}
type m1Diff struct{
	Fixture,Config,Rule string
	Prefix int
	Category,Impact string
	Allowed bool
	Reference,Go any
	Test string
}
func m1EqualSlice[T any](a,b []T)bool{
	if len(a)!=len(b){return false}
	for i:=range a{if !reflect.DeepEqual(a[i],b[i]){return false}}
	return true
}
func m1FirstPair[T any](a,b []T)(any,any){
	for i:=0;i<min(len(a),len(b));i++{if !reflect.DeepEqual(a[i],b[i]){return a[i],b[i]}}
	if len(a)>len(b){return a[len(b)],nil}
	if len(b)>len(a){return nil,b[len(a)]}
	return nil,nil
}

// Endpoint comparison is distinct from confirmation. Tolerance applies
// only to golden comparison, never to production price predicates.
func m1PriceEqual(a,b float64)bool{return math.Abs(a-b)<=1e-9+1e-8*math.Abs(b)}
func m1PointEqual(a,b m1RawPoint)bool{return a.Index==b.Index&&m1PriceEqual(a.Price,b.Price)}
func m1LegEqual(a,b m1RawLeg,sure bool)bool{
	return m1PointEqual(a.From,b.From)&&m1PointEqual(a.To,b.To)&&(!sure||a.Sure==b.Sure)
}
func m1LegsEqual(a,b []m1RawLeg,sure bool)bool{
	if len(a)!=len(b){return false}
	for i:=range a{if !m1LegEqual(a[i],b[i],sure){return false}}
	return true
}
func m1SureLegs(a []m1RawLeg)[]m1RawLeg{
	var out []m1RawLeg
	for _,l:=range a{if l.Sure{out=append(out,l)}}
	return out
}
func m1SureZones(a []m1RawZoneShape)[]m1RawZoneShape{
	var out []m1RawZoneShape
	for _,z:=range a{if z.Sure{out=append(out,z)}}
	return out
}
func m1ZonesEqual(a,b []m1RawZoneShape)bool{
	if len(a)!=len(b){return false}
	for i,x:=range a{
		y:=b[i]
		if x.First!=y.First||x.Last!=y.Last||x.Sure!=y.Sure||
			!m1PriceEqual(x.ZD,y.ZD)||!m1PriceEqual(x.ZG,y.ZG)||
			!m1PriceEqual(x.DD,y.DD)||!m1PriceEqual(x.GG,y.GG){return false}
	}
	return true
}
type m1PrefixAudit struct{
	Prefix int
	ObservedPrefixAt int64
	PenEndpoints,SegmentEndpoints bool
	PensWithSure,SegmentsWithSure bool
	ConfirmedPens,ConfirmedSegments bool
	ZonesWithSure,ConfirmedZones bool
	ZoneDomain string
	GoPivots []Pivot
	GoPens,GoSegments []Leg
	GoZones []ZoneMeta
}
type m1CaseAudit struct{
	Fixture,Mode,InputSHA256,ReferenceConfigSHA256,GoConfigSHA256 string
	Prefixes []m1PrefixAudit
}

// Raw comparisons are diagnostics, not an automatic waiver. Only matched
// structural tests are hard parity. Each raw discrepancy is emitted with
// exact first differing values and an explicit review-needed category;
// stage exit requires reviewing the actual evidence, including matched
// upstream structures with different zones.
func TestChanAdvancedRawReferenceReport(t *testing.T){
	path:=os.Getenv("CHAN_ADVANCED_RAW_FIXTURE")
	if path==""{t.Skip("set CHAN_ADVANCED_RAW_FIXTURE to actual pinned Python output")}
	raw,e:=os.ReadFile(path);if e!=nil{t.Fatal(e)}
	var data struct{
		SchemaVersion int
		ReferenceCommit,AlgorithmVersion string
		Cases []struct{
			Name,Kind,ZoneMode,ConfigSHA256,InputSHA256 string
			Bars []struct{T,AvailableAt int64;O,H,L,C,V float64}
			DifferentPrefixes []int
			Prefixes []struct{N int;ObservedPrefixAt int64;Fresh,Step m1RawSnapshot;Equal bool}
		}
	}
	if e=json.Unmarshal(raw,&data);e!=nil{t.Fatal(e)}
	if data.SchemaVersion!=1||data.ReferenceCommit!="7d123abd085e00a2949667d5fe6abfe4f6c934d7"||data.AlgorithmVersion!=AdvancedAlgorithmVersion||len(data.Cases)!=10{t.Fatal("wrong reference manifest")}
	type stat struct{
		Fixture string
		Prefixes int
		Matches map[string]int
		EndpointMatches,ConfirmedMatches,ToleranceMatches,ZoneDomains map[string]int
		PythonStepFreshDifferences int
		Diffs []m1Diff
	}
	var stats []stat
	var audit []m1CaseAudit
	for _,c:=range data.Cases{
		if c.Kind!="synthetic"||len(c.Prefixes)!=len(c.Bars)||len(c.InputSHA256)!=64||len(c.ConfigSHA256)!=64{t.Fatal("invalid input manifest")}
		cfg:=DefaultAdvancedConfig();cfg.ZoneMode=c.ZoneMode
		b:=make([]market.Bar,len(c.Bars));a:=make([]int64,len(b))
		for i,x:=range c.Bars{b[i]=market.Bar{T:x.T,O:x.O,H:x.H,L:x.L,C:x.C,V:x.V};a[i]=x.AvailableAt}
		st:=stat{Fixture:c.Name,Prefixes:len(b),Matches:map[string]int{"fractals":0,"pens":0,"segments":0,"zones":0},
			EndpointMatches:map[string]int{"pens":0,"segments":0},
			ConfirmedMatches:map[string]int{"pens":0,"segments":0,"zones":0},
			ToleranceMatches:map[string]int{"pens":0,"segments":0,"zones":0},
			ZoneDomains:map[string]int{},PythonStepFreshDifferences:len(c.DifferentPrefixes)}
		id,err:=cfg.Identity();if err!=nil{t.Fatal(err)}
		ca:=m1CaseAudit{Fixture:c.Name,Mode:c.ZoneMode,InputSHA256:c.InputSHA256,ReferenceConfigSHA256:c.ConfigSHA256,GoConfigSHA256:id.ConfigHash}
		first:=map[string]bool{}
		for i,p:=range c.Prefixes{
			n:=i+1
			if p.N!=n||p.ObservedPrefixAt!=a[i]{t.Fatal("prefix mapping mismatch")}
			g,e:=AnalyzeAdvanced(b[:n],a[:n],cfg);if e!=nil{t.Fatal(e)}
			r,x,e:=m1RawShapes(p.Fresh,g);if e!=nil{t.Fatal(e)}
			fm,pm,sm,zm:=m1EqualSlice(r.Fractals,x.Fractals),m1EqualSlice(r.Pens,x.Pens),m1EqualSlice(r.Segments,x.Segments),m1EqualSlice(r.Zones,x.Zones)
			pe,se:=m1LegsEqual(r.Pens,x.Pens,false),m1LegsEqual(r.Segments,x.Segments,false)
			pt,stol:=m1LegsEqual(r.Pens,x.Pens,true),m1LegsEqual(r.Segments,x.Segments,true)
			pc,sc:=m1LegsEqual(m1SureLegs(r.Pens),m1SureLegs(x.Pens),true),m1LegsEqual(m1SureLegs(r.Segments),m1SureLegs(x.Segments),true)
			zt,zc:=m1ZonesEqual(r.Zones,x.Zones),m1ZonesEqual(m1SureZones(r.Zones),m1SureZones(x.Zones))
			if pe{st.EndpointMatches["pens"]++};if se{st.EndpointMatches["segments"]++}
			if pt{st.ToleranceMatches["pens"]++};if stol{st.ToleranceMatches["segments"]++};if zt{st.ToleranceMatches["zones"]++}
			if pc{st.ConfirmedMatches["pens"]++};if sc{st.ConfirmedMatches["segments"]++};if zc{st.ConfirmedMatches["zones"]++}
			// Confirmation-only lists are descriptive; filtering can hide
			// continuity/owner differences. Never promote them to matched
			// domain parity without the direct structural fixture.
			domain:="different_base"
			if pt&&stol{domain="full_base_equal"}else if pc&&sc{domain="confirmed_lists_equal"}
			key:=domain+"/zones_different"
			if zt{key=domain+"/zones_equal"}
			st.ZoneDomains[key]++
			ca.Prefixes=append(ca.Prefixes,m1PrefixAudit{
				Prefix:n,ObservedPrefixAt:p.ObservedPrefixAt,PenEndpoints:pe,SegmentEndpoints:se,
				PensWithSure:pt,SegmentsWithSure:stol,ConfirmedPens:pc,ConfirmedSegments:sc,
				ZonesWithSure:zt,ConfirmedZones:zc,ZoneDomain:domain,
				GoPivots:g.Chart.Pivots,GoPens:g.Chart.Pens,GoSegments:g.Chart.Segments,GoZones:g.Zones,
			})
			// A full-base discrepancy is not automatically explained by
			// BASE_PEN_SEG. Fail the review gate when the upstream lists
			// actually match yet the confirmed zone projection disagrees.
			if pt&&stol&&!zc{t.Errorf("unresolved same-base confirmed zone difference: %s prefix=%d",c.Name,n)}
			record:=func(layer,category,impact string,match bool,rv,gv any){
				if match{st.Matches[layer]++;return}
				key:=layer+"/"+category
				if !first[key]{
					first[key]=true
					st.Diffs=append(st.Diffs,m1Diff{c.Name,c.ConfigSHA256,layer,n,category,impact,false,rv,gv,"TestChanAdvancedRawReferenceReport"})
				}
			}
			rv,gv:=m1FirstPair(r.Fractals,x.Fractals);record("fractals","BASE_PEN_SEG","native inclusion/fractal rule or endpoint; review",fm,rv,gv)
			rv,gv=m1FirstPair(r.Pens,x.Pens);record("pens","BASE_PEN_SEG","native pen rule or provisional tail; review",pm,rv,gv)
			rv,gv=m1FirstPair(r.Segments,x.Segments);record("segments","BASE_PEN_SEG","native segment rule or provisional owner; review",sm,rv,gv)
			rv,gv=m1FirstPair(r.Zones,x.Zones)
			category,impact:="DEFECT","upstream endpoints and sure states match; zone difference requires review"
			if !pm||!sm{category="BASE_PEN_SEG";impact="upstream structure differs; downstream center effect requires review"}
			record("zones",category,impact,zm,rv,gv)
		}
		t.Logf("RAW %s prefixes=%d exact matches=%v Python step/fresh diff=%d",st.Fixture,st.Prefixes,st.Matches,st.PythonStepFreshDifferences)
		t.Logf("RAW AUDIT %s endpoints=%v tolerance=%v confirmed=%v domains=%v",st.Fixture,st.EndpointMatches,st.ToleranceMatches,st.ConfirmedMatches,st.ZoneDomains)
		for _,d:=range st.Diffs{q,_:=json.Marshal(d);t.Log(string(q))}
		stats=append(stats,st)
		audit=append(audit,ca)
	}
	if path:=os.Getenv("CHAN_ADVANCED_RAW_AUDIT");path!=""{
		payload:=struct{SchemaVersion int;ReferenceCommit,AlgorithmVersion string;Cases []m1CaseAudit}{
			1,data.ReferenceCommit,data.AlgorithmVersion,audit}
		encoded,e:=json.Marshal(payload);if e!=nil{t.Fatal(e)}
		if e=os.WriteFile(path,encoded,0644);e!=nil{t.Fatal(e)}
	}
	if path:=os.Getenv("CHAN_ADVANCED_RAW_REPORT");path!=""{
		raw,e:=json.MarshalIndent(stats,"","  ");if e!=nil{t.Fatal(e)}
		if e=os.WriteFile(path,raw,0644);e!=nil{t.Fatal(e)}
	}
}
