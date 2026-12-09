package main

import (
	"context"
	"sort"
	"sync"
	"time"

	"candle/market"
)

// Each shared chart series owns one recovery loop, not one per visible cell.
// Keep a bounded per-bar revision table so a REST response cannot overwrite a
// stream update received while the request was in flight.
type marketBarWatermark struct {
	mu sync.Mutex
	rev uint64
	floor uint64
	byTime map[int64]uint64
}

func (w *marketBarWatermark) mark(t int64) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.rev++
	if w.byTime == nil {
		w.byTime = make(map[int64]uint64)
	}
	w.byTime[t] = w.rev
	if len(w.byTime) > 2048 {
		// Dropping a revision must fail closed for an in-flight recovery.
		clear(w.byTime)
		w.byTime[t] = w.rev
		w.floor = w.rev
	}
}

func (w *marketBarWatermark) version() uint64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.rev
}

func (w *marketBarWatermark) safe(got []market.Bar, since uint64) []market.Bar {
	w.mu.Lock()
	defer w.mu.Unlock()
	if since < w.floor {
		return nil
	}
	out := make([]market.Bar, 0, len(got))
	for _, b := range got {
		if w.byTime[b.T] <= since {
			out = append(out, b)
		}
	}
	return out
}

// A periodic pull catches a missing final push even while the WS stays open.
// Recovery on focus/restore checks the full recent page. Hub owns rate limits.
func (a *application) reconcileMarketBars(ctx context.Context, f *sharedFeed, lb market.Longbridge, sym, iv string, watermark *marketBarWatermark) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	// Keep repairing even when the final preview was the last push.
	healthTick:=time.NewTicker(5*time.Second)
	defer healthTick.Stop()
	var lastAnchor int64
	var lastAnchorAttempt time.Time
	for {
		count := 200
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-healthTick.C:
			if epoch:=f.marketSource.Load();epoch!=nil&&epoch.source==market.ChartHub{
				now:=time.Now().UnixMilli()
				pending,notify:=epoch.candles.retry(now)
				if notify{
					a.post(func(){
						if ctx.Err()!=nil||a.feeds[f.key]!=f||f.marketSource.Load()!=epoch{return}
						if a.share==f&&a.marketCandleMissing(){a.resetTradingChartContext()}
					})
				}
				if pending{f.requestPreviewRecovery(iv,now)}
			}
			continue
		case <-f.recoverMarket:
			count = 1000
		case <-f.previewRecovery:
			count = 5
		}
		sourceEpoch:=f.marketSource.Load()
		if sourceEpoch==nil || sourceEpoch.source!=market.ChartHub{continue}
		rev := watermark.version()
		integrityCut:=f.integrity.version()
		requestedAt:=time.Now().UnixMilli()
		anchor := f.recoveryAnchor.Load()
		timeout := 20*time.Second
		if anchor>0 {
			now:=time.Now()
			// Rapid preview events must not turn an unavailable history
			// entitlement into a five-page retry every few seconds.
			if lastAnchor==anchor && now.Sub(lastAnchorAttempt)<time.Minute {
				continue
			}
			lastAnchor,lastAnchorAttempt=anchor,now
			timeout=45*time.Second
		} else {
			lastAnchor=0
		}
		query, cancel := context.WithTimeout(ctx, timeout)
		var got []market.Bar
		var err error
		if anchor>0 {
			got,err=lb.FreshKlinesTo(query,sym,iv,anchor)
		} else {
			got,err=lb.FreshKlines(query,sym,iv,count)
		}
		cancel()
		if err != nil || len(got) == 0 || ctx.Err() != nil {
			continue
		}
		a.post(func() {
			if ctx.Err() != nil || a.feeds[f.key] != f || f.marketSource.Load()!=sourceEpoch {
				return
			}
			rows := watermark.safe(got, rev)
			if len(rows) == 0 {
				return
			}
			var recovered,latest []market.Bar
			wasUncertain:=f.integrity.uncertain()||f.recoveryAnchor.Load()>0||sourceEpoch.candles.overdue(time.Now().UnixMilli())
			allConnected := true
			a.each(f, func() {
				if a.cell.marketSource!=sourceEpoch{allConnected=false;return}
				before := a.live()
				if len(before)>0 && !marketRecoveryOverlaps(before,got) {
					allConnected=false
					if count<1000 && anchor==0 {
						select { case f.recoverMarket<-struct{}{}:default: }
					} else {
						f.requireMarketAnchor(before[len(before)-1].T)
						if a.cell==a.activeCell(){a.resetTradingChartContext()}
					}
					return
				}
				latest=before
				if !marketRecoveryChanges(before, rows) {
					sourceEpoch.candles.cover(before)
					return
				}
				tailUpdated:=marketRecoveryUpdatesTail(before,rows)
				if a.cell == a.activeCell() {
					at := a.autoState()
					at.Queue, at.resync, at.SignalT = nil, true, 0
				}
				a.addBars(rows)
				recovered = a.live()
				latest=recovered
				sourceEpoch.candles.cover(recovered)
				if tailUpdated{sourceEpoch.lastPollAt=time.Now().UnixMilli()}
			})
			if len(recovered) > 0 {
				a.seedIndicatorAlerts(sym, iv, recovered)
			}
			if anchor>0 && allConnected {
				f.recoveryAnchor.CompareAndSwap(anchor,0)
			}
			if allConnected {
				if period,ok:=market.ParseInterval(iv);ok && period.Intraday(){
					sourceEpoch.vendorClosed.verify(rows,requestedAt,period.Ms())
					f.integrity.verify(rows,integrityCut,requestedAt,period.Ms())
				}
				if wasUncertain&&!f.integrity.uncertain()&&f.recoveryAnchor.Load()==0&&!sourceEpoch.candles.overdue(time.Now().UnixMilli())&&len(latest)>0{
					a.seedIndicatorAlerts(sym,iv,latest)
				}
			}
		})
	}
}

func marketRecoveryChanges(before, got []market.Bar) bool {
	for _, b := range got {
		i := sort.Search(len(before), func(i int) bool { return before[i].T >= b.T })
		if i == len(before) || before[i] != b {
			return true
		}
	}
	return false
}

func marketRecoveryOverlaps(before,got []market.Bar)bool{
	for _,b:=range got {
		i:=sort.Search(len(before),func(i int)bool{return before[i].T>=b.T})
		if i<len(before) && before[i].T==b.T {return true}
	}
	return false
}

func (f *sharedFeed) requireMarketAnchor(anchor int64){
	if anchor<=0{return}
	for {
		old:=f.recoveryAnchor.Load()
		if old!=0 && old<=anchor{return}
		if f.recoveryAnchor.CompareAndSwap(old,anchor){
			select {case f.recoverMarket<-struct{}{}:default:}
			return
		}
	}
}

func (a *application) marketHistoryUncertain()bool{
	return a.share!=nil && (a.share.recoveryAnchor.Load()>0 || a.share.integrity.uncertain() || a.marketSourceDegraded() || a.marketCandleMissing())
}

// Apply Hub history revisions on the UI thread, never through onPrice or
// checkIndicatorAlerts. A newer push received before the UI consumes the
// correction wins, as it does for an in-flight recovery snapshot.
func (a *application) applyHubHistoryCorrections(ctx context.Context,f *sharedFeed,sym,iv string,rows []market.Bar,w *marketBarWatermark){
	sourceEpoch:=f.marketSource.Load()
	if sourceEpoch==nil || sourceEpoch.source!=market.ChartHub{return}
	for _,row:=range rows {w.mark(row.T)}
	rev:=w.version()
	a.post(func(){
		if ctx.Err()!=nil || a.feeds[f.key]!=f || f.marketSource.Load()!=sourceEpoch{return}
		rows:=w.safe(rows,rev)
		if len(rows)==0{return}
		var recovered []market.Bar
		a.each(f,func(){
			if a.cell.marketSource!=sourceEpoch{return}
			before:=a.live()
			if len(before)==0{return}
			// A correction must fit the retained chart; a disjoint extension
			// belongs to the normal anchored-recovery path.
			inside:=make([]market.Bar,0,len(rows))
			for _,b:=range rows {if b.T>=before[0].T && b.T<=before[len(before)-1].T {inside=append(inside,b)}}
			if !marketRecoveryChanges(before,inside){return}
			if a.cell==a.activeCell(){at:=a.autoState();at.Queue,at.resync,at.SignalT=nil,true,0}
			a.addBars(inside)
			sourceEpoch.vendorClosed.correct(inside)
			recovered=a.live()
		})
		if len(recovered)>0 {a.seedIndicatorAlerts(sym,iv,recovered)}
	})
}
