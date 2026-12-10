package market

import "testing"

// The normal forming-tick hot path must never mutate the canonical series.
// An unchanged frame returns the original slice without copying it.
func TestMarketVisualProjectionNoopAllocation(t *testing.T) {
	rows := []Bar{{T:60_000,O:100,H:102,L:99,C:101,V:20,Session:"Intraday"}}
	frame:=&VendorForming{Bar:rows[0],At:72_000}
	got,changed,_:=VendorVisualBars(rows,frame,0,70_000,60_000,73_000,false)
	if changed||len(got)!=1||&got[0]!=&rows[0]{t.Fatal("unchanged frame copied or mutated history")}
	if n:=testing.AllocsPerRun(100,func(){VendorVisualBars(rows,frame,0,70_000,60_000,73_000,false)});n!=0{t.Fatalf("unchanged projection allocated %g",n)}
}

// Offline microbenchmark; this measures projection only, not network,
// window scheduling, GPU presentation or actual vendor latency.
func BenchmarkMarketVendorVisualBars(b *testing.B) {
	for _,session:=range []string{"Intraday","Pre","Post","Overnight"}{
		b.Run(session,func(b *testing.B){
			rows:=make([]Bar,3000)
			for i:=range rows{rows[i]=Bar{T:int64(i+1)*60_000,O:100,H:102,L:99,C:101,V:20,Session:session}}
			last:=rows[len(rows)-1]
			updated:=last;updated.C=102;updated.V=25
			frame:=&VendorForming{Bar:updated,At:last.T+12_000}
			b.ReportAllocs()
			for i:=0;i<b.N;i++{
				got,changed,_:=VendorVisualBars(rows,frame,last.T-60_000,last.T+10_000,60_000,last.T+13_000,session!="Intraday")
				if !changed||got[len(got)-1]!=updated||rows[len(rows)-1]!=last{b.Fatal("forming projection changed canonical history")}
			}
		})
	}
}
