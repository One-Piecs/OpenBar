package market

import (
	"sort"
	"strings"
	"sync"
)

const (
	CandleGraceMs = 15_000
	CandleEvidenceLimit = 128
)

type marketCandleEvidence struct {
	session string
	since int64
}

// Evidence belongs to one provider generation, not to a chart's view.
// Never manufacture OHLCV or infer continuity from a later bucket.
type CandleHealth struct{
	mu sync.Mutex
	pending map[int64]marketCandleEvidence
	overflow bool
	notified bool
}

func(h *CandleHealth)Observe(p CandlePricePreview,now int64){
	if !p.HasTradeActivity||p.T<=0||p.Session==""||now<=0{return}
	h.mu.Lock()
	defer h.mu.Unlock()
	if _,exists:=h.pending[p.T];exists{return}
	if len(h.pending)>=CandleEvidenceLimit{h.overflow=true;return}
	if h.pending==nil{h.pending=make(map[int64]marketCandleEvidence)}
	h.pending[p.T]=marketCandleEvidence{session:p.Session,since:now}
}

func(h *CandleHealth)Cover(rows []Bar){
	h.mu.Lock()
	defer h.mu.Unlock()
	for t,p:=range h.pending{
		i:=sort.Search(len(rows),func(i int)bool{return rows[i].T>=t})
		if i<len(rows)&&rows[i].T==t&&strings.EqualFold(rows[i].Session,p.session){
			delete(h.pending,t)
		}
	}
	if len(h.pending)==0&&!h.overflow{h.notified=false}
}

func(h *CandleHealth)overdueLocked(now int64)bool{
	if h.overflow{return true}
	for _,p:=range h.pending{if now-p.since>=CandleGraceMs{return true}}
	return false
}
func(h *CandleHealth)Overdue(now int64)bool{
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.overdueLocked(now)
}

// Notify once per transition, not once per tick while the UI is hidden.
func(h *CandleHealth)Retry(now int64)(pending,notify bool){
	h.mu.Lock()
	defer h.mu.Unlock()
	late:=h.overdueLocked(now)
	notify=late&&!h.notified
	h.notified=late
	return len(h.pending)>0,notify
}


// PendingCount is a synchronized count of uncovered evidence buckets.
func (h *CandleHealth) PendingCount() int { h.mu.Lock(); defer h.mu.Unlock(); return len(h.pending) }
