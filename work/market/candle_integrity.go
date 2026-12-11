package market

import (
	"math"
	"sync"

)

// Per-source generation, independent of the window event queue. New notices cannot be
// cleared by an older in-flight HTTP response.
type CandleIntegrity struct {
	mu sync.Mutex
	generation uint64
	pending map[int64]uint64
	unknown bool
}

// Return true only on the transition into uncertainty. Repeat notices
// still advance the verification watermark, but need no extra UI work.
func(s *CandleIntegrity)Note(n CandleIntegrityNotice)bool{
	s.mu.Lock()
	defer s.mu.Unlock()
	was:=s.unknown||len(s.pending)>0
	s.generation++
	s.unknown=s.unknown||n.Unknown
	if s.pending==nil{s.pending=make(map[int64]uint64)}
	for _,t:=range n.Times{
		if t<=0 {s.unknown=true;continue}
		if _,ok:=s.pending[t];!ok && len(s.pending)>=2048 {s.unknown=true;continue}
		s.pending[t]=s.generation
	}
	return !was&&(s.unknown||len(s.pending)>0)
}

func(s *CandleIntegrity)Version()uint64{
	s.mu.Lock();defer s.mu.Unlock();return s.generation
}
func(s *CandleIntegrity)Uncertain()bool{
	s.mu.Lock();defer s.mu.Unlock();return s.unknown||len(s.pending)>0
}

// Called only after an attested fresh page was applied with the push
// watermark. A current/open row or a missing row cannot clear uncertainty.
func(s *CandleIntegrity)Verify(rows []Bar,cut uint64,requestedAt,period int64){
	s.mu.Lock();defer s.mu.Unlock()
	if period<=0{return}
	for _,b:=range rows{
		g,ok:=s.pending[b.T]
		if !ok || g>cut || b.T>requestedAt-period-15_000 {continue}
		if b.O<=0||b.C<=0||b.L<=0||b.L>min(b.O,b.C)||b.H<max(b.O,b.C)||b.V<0 {continue}
		valid:=true
		for _,v:=range []float64{b.O,b.H,b.L,b.C,b.V}{if math.IsNaN(v)||math.IsInf(v,0){valid=false}}
		if valid{delete(s.pending,b.T)}
	}
}
