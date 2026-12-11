package market

import "sync"

// Each shared chart series owns one recovery loop, not one per visible cell.
// Keep a bounded per-bar revision table so a REST response cannot overwrite a
// stream update received while the request was in flight.
type BarWatermark struct {
	mu sync.Mutex
	rev uint64
	floor uint64
	byTime map[int64]uint64
}

func (w *BarWatermark) Mark(t int64) {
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

func (w *BarWatermark) Version() uint64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.rev
}

func (w *BarWatermark) Safe(got []Bar, since uint64) []Bar {
	w.mu.Lock()
	defer w.mu.Unlock()
	if since < w.floor {
		return nil
	}
	out := make([]Bar, 0, len(got))
	for _, b := range got {
		if w.byTime[b.T] <= since {
			out = append(out, b)
		}
	}
	return out
}

