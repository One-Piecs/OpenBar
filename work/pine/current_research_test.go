package pine

import (
	"math"
	"strings"
	"testing"

	"candle/market"
	"candle/market/v3feed"
	"candle/research"
)

func TestCurrentResearchIsolation(t *testing.T){
	id:=v3feed.ProjectionIdentity{Analysis:v3feed.AnalysisIdentity{Epoch:strings.Repeat("a",32),Generation:1},Basis:"forward-factor-v1:"+strings.Repeat("b",64),FactorRecordSHA256:strings.Repeat("c",64),InputSHA256:strings.Repeat("d",64)}
	last:=market.Bar{T:180000,O:10,H:12,L:9,C:11,V:1}
	a:=research.Leg{From:research.Point{OpenAt:60000,Price:9},To:research.Point{OpenAt:180000,Price:12}}
	b:=research.Leg{From:research.Point{OpenAt:120000,Price:11},To:research.Point{OpenAt:180000,Price:9}}
	c,e:=NewCurrentResearchContext(id,"AAPL.US",v3feed.Interval{Start:60000,End:240000},last,250000,&a,&b)
	if e!=nil{t.Fatal(e)}
	a.To.Price=1
	sc,e:=Compile("//@version=6\nindicator(\"current\")\nplot(research.mode() == \"current_geometry\" ? 1 : 0)\nplot(chan.current_direction())\nplot(wave.current_direction())\nplot(fusion.current_relation())\nplot(chan.current_direction()[1])\nplot(chan.archive_direction())")
	if e!=nil{t.Fatal(e)}
	env:=Env{Current:c,Ticker:"AAPL.US",Period:"1",IntervalMs:60000,WaveMode:"unavailable"}
	bars:=[]market.Bar{last}
	m:=sc.Run(nil,bars,nil,0,env)
	if m.Err!=nil||m.Plots[0][0]!=1||m.Plots[1][0]!=1||m.Plots[2][0]!=-1||m.Plots[3][0]!=-1||!math.IsNaN(m.Plots[4][0])||!math.IsNaN(m.Plots[5][0]){t.Fatal(m.Err,m.Plots)}
	no:=env
	no.Current=nil
	m=sc.Run(m,bars,nil,1,no)
	if m.Err!=nil||m.Plots[0][0]!=0||!math.IsNaN(m.Plots[1][0]){t.Fatal(m.Err,m.Plots)}
	m=sc.Run(nil,[]market.Bar{{T:120000,O:9,H:11,L:8,C:10},last},nil,0,env)
	if m.Err!=nil{t.Fatal(m.Err)}
	for i:=range m.Plots[0]{if m.Plots[0][i]!=0||!math.IsNaN(m.Plots[1][i]){t.Fatal(m.Plots)}}
	m=sc.Run(nil,bars,nil,0,env)
	sub:=&Machine{s:sc,env:env,bars:bars,i:0,parent:m}
	if currentResearchAt(sub)!=nil{t.Fatal("nested context")}
	env.Archive=&ArchiveContext{}
	m=sc.Run(nil,bars,nil,0,env)
	if m.Err!=nil||m.Plots[0][0]!=0||!math.IsNaN(m.Plots[1][0]){t.Fatal(m.Err,m.Plots)}
}
