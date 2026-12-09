//go:build openbar_v3_native && hub_native_sdk

package v3feed

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/One-Piecs/longbridge-hub/v3/native"
	"github.com/One-Piecs/longbridge-hub/v3/storage"
)

// NativeClient borrows an explicitly started in-process Hub Engine. It owns
// no provider, HTTP client, bearer token or Engine lifetime. Scope is explicit;
// cursor identity independently checks it on every returned page.
type NativeClient struct {
	reader  nativeHistoryReader
	scope   string
	maxBars int
}

type nativeHistoryReader interface {
	HistorySnapshot(context.Context, native.HistoryQuery, int, *native.SnapshotCursor) (native.SnapshotPage, error)
	HistoryRevisions(context.Context, native.HistoryDataset, *native.RevisionCursor, int) (native.RevisionPage, error)
}

// NewNativeClient is an opt-in adapter. It does not start or close the
// Engine or attempt an HTTP/V2 fallback. Owner lifecycle is a separate layer.
func NewNativeClient(engine *native.Engine, scope string, maxBars int) (*NativeClient, error) {
	if engine == nil {
		return nil, ErrInvalid
	}
	return newNativeClient(engine, scope, maxBars)
}
func newNativeClient(reader nativeHistoryReader, scope string, maxBars int) (*NativeClient, error) {
	if reader == nil || !syncScopeValid(scope) || maxBars < 1 || maxBars > 10000 {
		return nil, ErrInvalid
	}
	return &NativeClient{reader: reader, scope: scope, maxBars: maxBars}, nil
}
func (c *NativeClient) accepts(d Dataset) bool {
	return c != nil && d.valid() && d.Scope == c.scope && d.Basis == "date-v1"
}
func nativeCursor(d Dataset, token string, snapshot bool) (native.SnapshotCursor, error) {
	v, ok := parseCursor(d, token, snapshot)
	if !ok {
		return native.SnapshotCursor{}, ErrInvalid
	}
	parts := strings.Split(token, ".")
	return native.SnapshotCursor{EventCursor: native.RevisionCursor{DatabaseID: v.db, DatasetHash: parts[2], EventID: v.event}, CommitID: v.commit}, nil
}
func nativeEventToken(c native.RevisionCursor) string {
	return "e1." + c.DatabaseID + "." + c.DatasetHash + "." + strconv.FormatInt(c.EventID, 10)
}
func nativeSnapshotToken(c native.SnapshotCursor) string {
	return "s1." + nativeEventToken(c.EventCursor)[3:] + "." + strconv.FormatInt(c.CommitID, 10)
}
func nativeObservation(o storage.Observation) Observation {
	b := o.Bar
	return clone(Observation{Bar: Bar{OpenAt: b.OpenAt, CloseAt: b.CloseAt, Open: b.Open, High: b.High, Low: b.Low, Close: b.Close, Volume: b.Volume, Confirmed: b.Confirmed}, ReceivedAt: o.ReceivedAt, Revision: strconv.FormatInt(o.Revision, 10), CommitID: strconv.FormatInt(o.CommitID, 10)})
}
func nativeDataset(d storage.Dataset) Dataset {
	return Dataset{Symbol: d.Symbol, Period: d.Period, Session: d.Session, Adjustment: d.Adjustment, Source: d.Source, Scope: d.Scope, Basis: d.Basis}
}
func nativeReadError(err error) error {
	if errors.Is(err, native.ErrCursor) || errors.Is(err, native.ErrCursorExpired) {
		return errors.Join(ErrResync, err)
	}
	if errors.Is(err, native.ErrCapacity) {
		return errors.Join(ErrLimit, err)
	}
	return err
}
func (c *NativeClient) Load(ctx context.Context, d Dataset, i Interval) (Checkpoint, error) {
	if !c.accepts(d) {
		return Checkpoint{}, ErrInvalid
	}
	return loadSnapshotPages(ctx, d, i, false, c.maxBars, c.readSnapshot)
}
func (c *NativeClient) LoadRawMinute(ctx context.Context, d Dataset, i Interval) (Checkpoint, error) {
	if c == nil || d.Period != "1m" {
		return Checkpoint{}, ErrInvalid
	}
	if d.Scope == "" {
		d.Scope = c.scope
	}
	return c.Load(ctx, d, i)
}
func (c *NativeClient) readSnapshot(ctx context.Context, d Dataset, start, end int64, token string) (snapshotPage, error) {
	var pin *native.SnapshotCursor
	if token != "" {
		p, err := nativeCursor(d, token, true)
		if err != nil {
			return snapshotPage{}, err
		}
		pin = &p
	}
	v, err := c.reader.HistorySnapshot(ctx, native.HistoryQuery{Symbol: d.Symbol, Period: d.Period, Session: d.Session, FromMS: start, ToMS: end}, pageLimit, pin)
	if err != nil {
		return snapshotPage{}, nativeReadError(err)
	}
	out := snapshotPage{Dataset: d, Cursor: nativeSnapshotToken(v.Cursor), EventCursor: nativeEventToken(v.Cursor.EventCursor), Bars: make([]Observation, 0, len(v.Bars)), NextFrom: v.NextFrom}
	if len(v.Bars) > pageLimit {
		return snapshotPage{}, ErrInvalid
	}
	for _, o := range v.Bars {
		out.Bars = append(out.Bars, nativeObservation(o))
	}
	return out, nil
}
func (c *NativeClient) Poll(ctx context.Context, prior Checkpoint) (Update, error) {
	if ctx == nil || !c.accepts(prior.Dataset) {
		return Update{}, ErrInvalid
	}
	if err := prior.validate(c.maxBars); err != nil {
		return Update{}, err
	}
	out, err := c.readRevisionPage(ctx, prior.Dataset, prior.Cursor)
	if err != nil {
		return Update{}, err
	}
	// Use the existing transition validator, not a second checkpoint store.
	validator := Client{maxBars: c.maxBars}
	u, err := validator.apply(prior, out)
	if err != nil {
		return Update{}, err
	}
	if err = ctx.Err(); err != nil {
		return Update{}, err
	}
	return u, nil
}

func (c *NativeClient) readRevisionPage(ctx context.Context, d Dataset, token string) (eventPage, error) {
	if ctx == nil || !c.accepts(d) {
		return eventPage{}, ErrInvalid
	}
	p, err := nativeCursor(d, token, false)
	if err != nil {
		return eventPage{}, err
	}
	v, err := c.reader.HistoryRevisions(ctx, native.HistoryDataset{Symbol: d.Symbol, Period: d.Period, Session: d.Session}, &p.EventCursor, pageLimit)
	if err != nil {
		return eventPage{}, nativeReadError(err)
	}
	return nativeRevisionPage(d, v, pageLimit)
}
func nativeRevisionPage(d Dataset, v native.RevisionPage, limit int) (eventPage, error) {
	if len(v.Events) > limit {
		return eventPage{}, ErrInvalid
	}
	out := eventPage{Dataset: d, Cursor: nativeEventToken(v.Cursor), Events: make([]event, 0, len(v.Events)), More: v.More}
	for _, ev := range v.Events {
		if nativeDataset(ev.Dataset) != d {
			return eventPage{}, ErrInvalid
		}
		out.Events = append(out.Events, event{ID: strconv.FormatInt(ev.ID, 10), Type: ev.Type, Observation: nativeObservation(ev.Observation)})
	}
	return out, nil
}
