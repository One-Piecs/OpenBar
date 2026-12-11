package chanlun

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"testing"
	"candle/market"
)

type m1RawPoint struct{Index int;Price float64}
type m1RawLeg struct{From,To m1RawPoint;Sure bool}
type m1RawZone struct{FirstPen,LastPen int;ZD,ZG,DD,GG float64;Sure bool}
type m1RawSnapshot struct{
	Fractals []struct{Point m1RawPoint;Type string}
	Pens,Segments []m1RawLeg
	Zones []m1RawZone
}
type m1RawShape struct{
	Fractals []struct{Point m1RawPoint;Type string}
	Pens,Segments []m1RawLeg
	Zones []struct{First,Last int;ZD,ZG,DD,GG float64;Sure bool}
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
		ref.Zones=append(ref.Zones,struct{First,Last int;ZD,ZG,DD,GG float64;Sure bool}{
			p.Pens[z.FirstPen].From.Index,p.Pens[z.LastPen].To.Index,z.ZD,z.ZG,z.DD,z.GG,z.Sure})
	}
	for _,z:=range g.Zones{
		goShape.Zones=append(goShape.Zones,struct{First,Last int;ZD,ZG,DD,GG float64;Sure bool}{z.FirstLeg.From,z.LastLeg.To,z.ZD,z.ZG,z.DD,z.GG,true})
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
	type stat struct{Fixture string;Prefixes int;Matches map[string]int;PythonStepFreshDifferences int;Diffs []m1Diff}
	var stats []stat
	for _,c:=range data.Cases{
		if c.Kind!="synthetic"||len(c.Prefixes)!=len(c.Bars)||len(c.InputSHA256)!=64||len(c.ConfigSHA256)!=64{t.Fatal("invalid input manifest")}
		cfg:=DefaultAdvancedConfig();cfg.ZoneMode=c.ZoneMode
		b:=make([]market.Bar,len(c.Bars));a:=make([]int64,len(b))
		for i,x:=range c.Bars{b[i]=market.Bar{T:x.T,O:x.O,H:x.H,L:x.L,C:x.C,V:x.V};a[i]=x.AvailableAt}
		st:=stat{Fixture:c.Name,Prefixes:len(b),Matches:map[string]int{"fractals":0,"pens":0,"segments":0,"zones":0},PythonStepFreshDifferences:len(c.DifferentPrefixes)}
		first:=map[string]bool{}
		for i,p:=range c.Prefixes{
			n:=i+1
			if p.N!=n||p.ObservedPrefixAt!=a[i]{t.Fatal("prefix mapping mismatch")}
			g,e:=AnalyzeAdvanced(b[:n],a[:n],cfg);if e!=nil{t.Fatal(e)}
			r,x,e:=m1RawShapes(p.Fresh,g);if e!=nil{t.Fatal(e)}
			fm,pm,sm,zm:=m1EqualSlice(r.Fractals,x.Fractals),m1EqualSlice(r.Pens,x.Pens),m1EqualSlice(r.Segments,x.Segments),m1EqualSlice(r.Zones,x.Zones)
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
		for _,d:=range st.Diffs{q,_:=json.Marshal(d);t.Log(string(q))}
		stats=append(stats,st)
	}
	if path:=os.Getenv("CHAN_ADVANCED_RAW_REPORT");path!=""{
		raw,e:=json.MarshalIndent(stats,"","  ");if e!=nil{t.Fatal(e)}
		if e=os.WriteFile(path,raw,0644);e!=nil{t.Fatal(e)}
	}
}
