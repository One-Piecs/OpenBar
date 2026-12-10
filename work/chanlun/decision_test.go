package chanlun

import "testing"

func TestCoordinatePlansReference(t *testing.T) {
	for _,tc:=range []struct{long,short string; bias int;state,dir string}{
		{"waiting","waiting",55,"waiting","neutral"},
		{"waiting","waiting",60,"waiting","long"},
		{"waiting","waiting",40,"waiting","short"},
		{"triggered","waiting",10,"tracking","long"},
		{"waiting","triggered",90,"tracking","short"},
		{"triggered","triggered",90,"conflict","neutral"},
		{"invalidated","waiting",90,"waiting","short"},
		{"target","invalidated",90,"unavailable","neutral"},
		{"","",50,"unavailable","neutral"},
	}{
		p:=[2]Plan{{Long:true,Status:tc.long},{Status:tc.short}}
		before:=p
		d:=CoordinatePlans(p,Bias{Long:tc.bias})
		if d.State!=tc.state||d.Direction!=tc.dir||p!=before{t.Fatalf("%+v: %+v",tc,d)}
		if d.Direction=="neutral"&&d.Priority!=[2]string{"balanced","balanced"}{t.Fatal("neutral assigned priority")}
		if d.Direction=="long"&&d.Priority!=[2]string{"primary","alternative"}{t.Fatal("bad long priority")}
		if d.Direction=="short"&&d.Priority!=[2]string{"alternative","primary"}{t.Fatal("bad short priority")}
	}
}
