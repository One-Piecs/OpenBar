package v3feed

import (
	"context"
	"errors"
	"reflect"
	"sort"
	"strconv"
)

const maxRollingRevisionPages = 4

// RollRawMinute loads only the newly admitted right-hand interval at a
// pinned snapshot cursor, then replays the old range up to precisely that
// cursor. A prior poll may have consumed events outside its fixed interval;
// the independently pinned tail recovers those rows too. Nothing is adopted
// until both halves agree on the same dataset and event boundary.
//
// The provider cache's outbox is append-only within an epoch, and pinned
// snapshot reads are consistent with the last event of their commit. This
// method relies on that existing Hub contract; it does not prove completeness.
func (c *Client) RollRawMinute(ctx context.Context, prior Checkpoint, want Interval) (Checkpoint, error) {
	return rollRawMinute(ctx, c, c.maxBars, prior, want)
}

type rollingReader interface {
	Load(context.Context, Dataset, Interval) (Checkpoint, error)
	readRevisionPage(context.Context, Dataset, string) (eventPage, error)
}

func rollRawMinute(ctx context.Context, c rollingReader, maxBars int, prior Checkpoint, want Interval) (Checkpoint, error) {
	if e := prior.validate(maxBars); e != nil {
		return Checkpoint{}, e
	}
	d := prior.Dataset
	if d.Period != "1m" || d.Basis != "date-v1" || d.Adjustment != "none" || !want.validFor(d) || want.Start < prior.Interval.Start || want.Start >= prior.Interval.End || want.End <= prior.Interval.End {
		return Checkpoint{}, ErrInvalid
	}
	tail, e := c.Load(ctx, d, Interval{Start: prior.Interval.End, End: want.End})
	if e != nil {
		return Checkpoint{}, e
	}
	old, _ := parseCursor(d, prior.Cursor, false)
	target, _ := parseCursor(d, tail.Cursor, false)
	if old.db != target.db || target.event < old.event {
		return Checkpoint{}, ErrResync
	}

	// Own one private map for all revision pages. The original rows were
	// validated once at entry; every incoming event is validated at the
	// page boundary before application. No intermediate checkpoint escapes.
	rows := make(map[int64]Observation, len(prior.Bars))
	for _, o := range prior.Bars {
		if o.Bar.OpenAt >= want.Start {
			rows[o.Bar.OpenAt] = o
		}
	}
	work := Checkpoint{Dataset: d, Interval: Interval{Start: want.Start, End: prior.Interval.End}, Cursor: prior.Cursor}
	// Bind recovery to every observation already admitted during this attempt.
	// Only build the partial checkpoint when recovery becomes necessary.
	recoveryError := func(cause error) error {
		partial := work
		partial.Bars = make([]Observation, 0, len(rows))
		for _, o := range rows {
			partial.Bars = append(partial.Bars, clone(o))
		}
		sort.Slice(partial.Bars, func(i, j int) bool { return partial.Bars[i].Bar.OpenAt < partial.Bars[j].Bar.OpenAt })
		return &rawRollRecoveryError{cause: cause, dataset: d, prior: prior.Cursor, previous: prior.Interval, want: want, tail: tail, partial: partial}
	}
	var lastCommit int64
	for n := 0; work.Cursor != tail.Cursor; n++ {
		if n >= maxRollingRevisionPages {
			return Checkpoint{}, recoveryError(ErrLimit)
		}
		page, e := c.readRevisionPage(ctx, d, work.Cursor)
		if e != nil {
			if errors.Is(e, ErrResync) {
				return Checkpoint{}, recoveryError(e)
			}
			return Checkpoint{}, e
		}
		page, e = rollingPagePrefix(work, page, tail.Cursor)
		if e != nil {
			return Checkpoint{}, e
		}
		for _, ev := range page.Events {
			o := ev.Observation
			commit, _ := number(o.CommitID)
			if commit < lastCommit {
				return Checkpoint{}, ErrInvalid
			}
			lastCommit = commit
			at := o.Bar.OpenAt
			if at < work.Interval.Start || at >= work.Interval.End {
				continue
			}
			if before, exists := rows[at]; !validObservationSuccessor(before, exists, o) {
				return Checkpoint{}, ErrInvalid
			}
			rows[at] = o
			if len(rows) > maxBars {
				return Checkpoint{}, ErrLimit
			}
		}
		work.Cursor = page.Cursor
	}
	if len(rows)+len(tail.Bars) > maxBars {
		return Checkpoint{}, ErrLimit
	}
	work.Interval = want
	work.Bars = make([]Observation, 0, len(rows)+len(tail.Bars))
	for _, o := range rows {
		work.Bars = append(work.Bars, clone(o))
	}
	sort.Slice(work.Bars, func(i, j int) bool { return work.Bars[i].Bar.OpenAt < work.Bars[j].Bar.OpenAt })
	for _, o := range tail.Bars {
		work.Bars = append(work.Bars, clone(o))
	}
	if e = work.validate(maxBars); e != nil {
		return Checkpoint{}, e
	}
	if e = validateRollingOverlap(prior, work); e != nil {
		return Checkpoint{}, e
	}
	if e = ctx.Err(); e != nil {
		return Checkpoint{}, e
	}
	return work, nil
}

// A revision page may include writes after the tail's pinned cursor.
// Validate the complete page's envelope and event ordering, then take
// only a prefix ending at an actually delivered target ID. Never synthesize
// an advancement across an absent ID, or consume a suffix prematurely.
func rollingPagePrefix(prior Checkpoint, p eventPage, targetToken string) (eventPage, error) {
	d := prior.Dataset
	old, ok := parseCursor(d, prior.Cursor, false)
	target, tok := parseCursor(d, targetToken, false)
	end, eok := parseCursor(d, p.Cursor, false)
	if !ok || !tok || !eok || target.db != old.db || end.db != old.db || target.event <= old.event || p.Dataset != d || p.Events == nil || len(p.Events) > pageLimit || (p.More && len(p.Events) != pageLimit) {
		return eventPage{}, ErrInvalid
	}
	id := old.event
	var commit int64
	for _, ev := range p.Events {
		n, nok := number(ev.ID)
		r, _ := number(ev.Observation.Revision)
		c, _ := number(ev.Observation.CommitID)
		if !nok || n <= id || !ev.Observation.valid() || c < commit || (ev.Type != "bar.observed" && ev.Type != "bar.revised") || (ev.Type == "bar.observed") != (r == 1) {
			return eventPage{}, ErrInvalid
		}
		id, commit = n, c
	}
	if end.event != id || id <= old.event {
		return eventPage{}, ErrResync
	}
	if end.event < target.event {
		if !p.More {
			return eventPage{}, ErrResync
		}
		return p, nil
	}
	i := sort.Search(len(p.Events), func(i int) bool {
		n, _ := number(p.Events[i].ID)
		return n >= target.event
	})
	if i == len(p.Events) || p.Events[i].ID != strconv.FormatInt(target.event, 10) {
		return eventPage{}, ErrResync
	}
	p.Events = p.Events[:i+1]
	p.Cursor = targetToken
	p.More = false
	return p, nil
}

// Only an actual revision HTTP 409 or revision-page budget exhaustion
// after a valid tail pin is eligible. Generic ErrResync/ErrLimit also
// represent integrity failures and capacity errors, not recovery permits.
type rawRollRecoveryError struct {
	cause          error
	dataset        Dataset
	prior          string
	previous, want Interval
	tail, partial  Checkpoint
}

func (e *rawRollRecoveryError) Error() string {
	return "raw rolling revision recovery required: " + e.cause.Error()
}
func (e *rawRollRecoveryError) Unwrap() error { return e.cause }
func RawRollRecoverable(err error) bool {
	var e *rawRollRecoveryError
	return errors.As(err, &e)
}

// RecoverRawMinute is an explicit full local cache read bound to the
// failed rolling attempt. Caller owns the recovery budget. Never
// accept a replacement behind even the tail pin already observed.
func (c *Client) RecoverRawMinute(ctx context.Context, prior Checkpoint, want Interval, failure error) (Checkpoint, error) {
	return recoverRawMinute(ctx, c, c.maxBars, prior, want, failure)
}
func recoverRawMinute(ctx context.Context, c rollingReader, maxBars int, prior Checkpoint, want Interval, failure error) (Checkpoint, error) {
	var r *rawRollRecoveryError
	if !errors.As(failure, &r) || r.dataset != prior.Dataset || r.prior != prior.Cursor || r.previous != prior.Interval || r.want != want {
		return Checkpoint{}, ErrInvalid
	}
	if e := prior.validate(maxBars); e != nil {
		return Checkpoint{}, e
	}
	if e := ctx.Err(); e != nil {
		return Checkpoint{}, e
	}
	next, e := c.Load(ctx, prior.Dataset, want)
	if e != nil {
		return Checkpoint{}, e
	}
	floor, ok := parseCursor(prior.Dataset, r.tail.Cursor, false)
	n, valid := parseCursor(prior.Dataset, next.Cursor, false)
	if !ok || !valid || n.db != floor.db || n.event < floor.event {
		return Checkpoint{}, ErrResync
	}
	if e = ValidateRollingSnapshot(prior, next); e != nil {
		return Checkpoint{}, e
	}
	if e = ValidateRollingSnapshot(r.partial, next); e != nil {
		return Checkpoint{}, e
	}
	if e = ValidateRollingSnapshot(r.tail, next); e != nil {
		return Checkpoint{}, e
	}
	// At the exact same pin, the newly admitted range must be identical,
	// including absence of rows. Later revisions may legitimately add rows.
	if next.Cursor == r.tail.Cursor {
		i := sort.Search(len(next.Bars), func(i int) bool { return next.Bars[i].Bar.OpenAt >= r.tail.Interval.Start })
		if len(next.Bars)-i != len(r.tail.Bars) {
			return Checkpoint{}, ErrResync
		}
		for j, o := range r.tail.Bars {
			if !reflect.DeepEqual(o, next.Bars[i+j]) {
				return Checkpoint{}, ErrResync
			}
		}
	}
	if e = ctx.Err(); e != nil {
		return Checkpoint{}, e
	}
	return next, nil
}
