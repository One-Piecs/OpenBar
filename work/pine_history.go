package main

const maxPineHistoryPages = 20

func (c *cell) resetPineHistory() {
	c.pineHistoryFrom, c.pineHistoryPages, c.pineHistoryStopped = 0, 0, false
}

// recoverPineHistory asks for the page before the first bar for an
// indicator whose array ran past its end on the newest bar, up to
// maxPineHistoryPages pages; not in a replay, whose cut counts from the first
// bar, nor on Renko.
func (a *application) recoverPineHistory() {
	if a.replay.active || a.set.Chart.Type == "renko" || a.loading || a.older || len(a.bars) == 0 || a.ctx.Err() != nil || a.pineHistoryStopped {
		return
	}
	before := a.bars[0].T
	if a.pineHistoryFrom == before {
		return
	}
	if a.pineHistoryPages >= maxPineHistoryPages {
		a.pineHistoryStopped = true
		return
	}
	a.pineHistoryFrom, a.older = before, true
	c, ctx, gen, sym, iv, feed := a.cell, a.ctx, a.gen, a.symbol, a.interval, a.barFeed(a.symbol)
	a.spawn(func() {
		got, err := feed.Klines(ctx, sym, iv, before-1, fullPageBars)
		a.postStream(sym, c, func() {
			if gen != c.gen {
				return
			}
			a.on(c, func() {
				a.older = false
				a.pineHistoryPages++
				if ctx.Err() != nil || a.replay.active || a.set.Chart.Type == "renko" || len(a.bars) == 0 || a.bars[0].T != before {
					return
				}
				if err != nil || len(got) < fullPageBars {
					a.pineHistoryStopped = true
				}
				if err != nil {
					return
				}
				a.olderCame(got, nil)
				if a.bars[0].T == before { // nothing before the first bar came
					a.pineHistoryStopped = true
					return
				}
				a.refreshIndicator()
			})
		})
	})
}
