package chanlun

import ("testing";"math")

func TestWilson95(t *testing.T){
	for _,tc:=range []struct{k,n int;low,high float64}{
		{0,0,0,1},{0,10,0,.27754},{10,10,.72246,1},{5,10,.23659,.76341},{50,100,.40383,.59617},
	}{
		l,h:=Wilson95(tc.k,tc.n)
		if math.Abs(l-tc.low)>.0001||math.Abs(h-tc.high)>.0001{t.Fatalf("%d/%d: %f,%f",tc.k,tc.n,l,h)}
	}
}
