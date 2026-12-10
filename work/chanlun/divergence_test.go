package chanlun

import "testing"

func signalLeg(a, b int, p, q float64, known int, confirmed bool) Leg {
	from, to := Point{Index:a, Price:p}, Point{Index:b, Price:q}
	lo, hi := from, to
	if p > q { lo, hi = to, from }
	return Leg{From:from, To:to, Span:Range{Low:lo,High:hi}, Known:known, Confirmed:confirmed}
}

func TestChanDivergenceCandidates(t *testing.T) {
	for _, tc := range []struct{name string; a,b,c,d float64; top bool}{
		{"top",100,120,110,125,true},
		{"bottom",125,105,115,100,false},
	} {
		t.Run(tc.name,func(t *testing.T){
			lines := []Leg{signalLeg(0,2,tc.a,tc.b,3,true),signalLeg(2,4,tc.b,tc.c,5,true),signalLeg(4,6,tc.c,tc.d,8,true)}
			hist := []float64{10,10,10,1,2,2,2,1,1}
			got := divergenceCandidates(hist,lines)
			if len(got)!=1 || got[0].Top!=tc.top || got[0].Trend || got[0].Index!=6 || got[0].Known!=8 || got[0].AreaRatio!=0.2 {
				t.Fatalf("unexpected signals: %+v",got)
			}
			if got := divergenceCandidates(hist[:8],lines);len(got)!=0 {t.Fatalf("future confirmation: %+v",got)}
			lines[2].Confirmed=false
			if got := divergenceCandidates(hist,lines);len(got)!=0 {t.Fatalf("forming segment: %+v",got)}
			lines[2].Confirmed=true
			hist[4],hist[5],hist[6]=8.5,8.5,8.5
			if got := divergenceCandidates(hist,lines);len(got)!=0 {t.Fatalf("85%% boundary must not qualify: %+v",got)}
			hist[4],hist[5],hist[6]=1,1,1
			lines[2].To.Price=tc.b
			if got := divergenceCandidates(hist,lines);len(got)!=0 {t.Fatalf("no new extreme: %+v",got)}
		})
	}
}

func TestChanDivergenceTrendContext(t *testing.T) {
	up := []Zone{{First:0,Last:3,Low:10,High:12},{First:4,Last:7,Low:13,High:15}}
	down := []Zone{{First:0,Last:3,Low:13,High:15},{First:4,Last:7,Low:10,High:12}}
	if !divergenceTrend(up,0,7,true)||!divergenceTrend(down,0,7,false) {t.Fatal("separated centers not recognized")}
	if divergenceTrend(up,0,6,true)||divergenceTrend(up,0,7,false) {t.Fatal("invalid center context")}
	up[1].Low=12
	if divergenceTrend(up,0,7,true) {t.Fatal("touching centers are not separated")}
}
