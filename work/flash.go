package main

import (
	"time"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// flashDuration is how long a watchlist price's change flashes: quotes
// flush as fast as every followFlushDelay, so a longer flash stays lit.
const flashDuration = 250 * time.Millisecond

// flashDirection is the tick from old to new: 1 up, -1 down, 0 unchanged.
func flashDirection(old, new float64) int {
	switch {
	case new > old:
		return 1
	case new < old:
		return -1
	}
	return 0
}

// flashSplit returns the prefix oldText and newText share, and newText's
// changed suffix. The cut is at a character boundary.
func flashSplit(oldText, newText string) (prefix, suffix string) {
	oldRunes, newRunes := []rune(oldText), []rune(newText)
	i := 0
	for i < len(oldRunes) && i < len(newRunes) && oldRunes[i] == newRunes[i] {
		i++
	}
	cut := len(string(newRunes[:i]))
	return newText[:cut], newText[cut:]
}

// flashActive reports whether the flash that started at start still runs.
func flashActive(start, now time.Time) bool {
	return now.Sub(start) < flashDuration
}

// priceFlash is one price's flash state: the text it showed last, and the
// running flash of the change since.
type priceFlash struct {
	last           float64
	text           string
	dir            int
	start          time.Time
	prefix, suffix string
}

// note records the price last at text, "" while its quote is gone: a changed
// price starts a flash of the suffix that changed, and a cleared quote
// forgets the last price, so a quote that comes back flashes nothing.
func (f *priceFlash) note(last float64, text string, now time.Time) {
	if text == "" {
		*f = priceFlash{}
		return
	}
	if f.text != "" && f.text != text {
		if dir := flashDirection(f.last, last); dir != 0 {
			f.dir, f.start = dir, now
			f.prefix, f.suffix = flashSplit(f.text, text)
		}
	}
	f.last, f.text = last, text
}

// run is the flash for flashTicks.
func (f priceFlash) run() flashRun { return flashRun{f.start, f.dir} }

// spans is price in ink, its changed suffix in up or down while a flash
// runs, at the frame's time now.
func (f priceFlash) spans(price string, ink, up, down mygostyle.Color, now time.Time) []ui.Span {
	if f.dir == 0 || !flashActive(f.start, now) {
		return []ui.Span{{Text: price, Style: mygostyle.Of(mygostyle.TextColor(ink))}}
	}
	col := down
	if f.dir > 0 {
		col = up
	}
	var spans []ui.Span
	if f.prefix != "" {
		spans = append(spans, ui.Span{Text: f.prefix, Style: mygostyle.Of(mygostyle.TextColor(ink))})
	}
	return append(spans, ui.Span{Text: f.suffix, Style: mygostyle.Of(mygostyle.TextColor(col))})
}

// flashRun is a running flash: its start and direction, comparable for Watch.
type flashRun struct {
	start time.Time
	dir   int
}

// flashTicks makes a signal to read where a flash is painted: it changes
// once a running flash ends, so the paint goes back to the text color. get
// gives the flash's state where the view reads it.
func flashTicks(get func() flashRun) *ui.Signal[int] {
	c := ui.Current()
	tick := ui.NewSignal(0)
	var cancel func()
	ui.OnCleanup(func() {
		if cancel != nil {
			cancel()
		}
	})
	ui.Watch(get, func(f, _ flashRun) {
		if cancel != nil {
			cancel()
			cancel = nil
		}
		if f.dir == 0 {
			return
		}
		if d := f.start.Add(flashDuration).Sub(c.Now()); d > 0 {
			cancel = c.After(d, func() { tick.Update(func(n int) int { return n + 1 }) })
		}
	})
	return tick
}
