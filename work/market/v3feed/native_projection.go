//go:build openbar_v3_native && hub_native_sdk

package v3feed

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/One-Piecs/longbridge-hub/v3/native"
)

var _ MarketDataClient = (*NativeClient)(nil)

// A Native client is a borrowed facade. Closing a chart must not close
// the shared Engine. Owner cancellation is managed at application level.
func (c *NativeClient) Close()               {}
func (c *NativeClient) ReadOnlyRemote() bool { return false }

type nativeFactorReader interface {
	Factors(context.Context, native.HistoryDataset, string, time.Time) (native.FactorRecord, error)
}

func (c *NativeClient) FetchFactorRecordForSession(ctx context.Context, symbol, period, session string) ([]byte, string, error) {
	if c == nil || ctx == nil || !validFactorRequest(symbol, period, session) {
		return nil, "", ErrInvalid
	}
	r, ok := c.reader.(nativeFactorReader)
	if !ok {
		return nil, "", ErrFactors
	}
	v, err := r.Factors(ctx, native.HistoryDataset{Symbol: symbol, Period: period, Session: session}, "", time.Now())
	if err != nil {
		return nil, "", errors.Join(ErrFactors, nativeReadError(err))
	}
	d := nativeDataset(v.Factors.Raw)
	if !c.accepts(d) || d.Symbol != symbol || d.Period != period || d.Session != session {
		return nil, "", ErrFactors
	}
	raw, err := json.Marshal(v)
	if err != nil || len(raw) > MaxFactorRecordBytes {
		return nil, "", ErrFactors
	}
	return validateFactorReceipt(ctx, symbol, period, session, raw, digest(raw))
}

type nativeRevisionStreamer interface {
	StreamHistoryRevisions(context.Context, native.HistoryDataset, *native.RevisionCursor, func(context.Context, native.RevisionPage) error) error
}

// DrainRevisions adopts a complete bounded drain atomically. A private
// stop sentinel ends the synchronous callback only after a terminal page.
// No checkpoint escapes on timeout, capacity, cancellation or bad data.
func (c *NativeClient) DrainRevisions(ctx context.Context, prior Checkpoint, maxPages int) (Update, error) {
	if ctx == nil || !c.accepts(prior.Dataset) || maxPages < 1 || maxPages > 16 || prior.validate(c.maxBars) != nil {
		return Update{}, ErrInvalid
	}
	r, ok := c.reader.(nativeRevisionStreamer)
	if !ok {
		return Update{}, ErrInvalid
	}
	pin, err := nativeCursor(prior.Dataset, prior.Cursor, false)
	if err != nil {
		return Update{}, err
	}
	d := prior.Dataset
	next := prior
	changed, complete := false, false
	pages := 0
	stop := errors.New("native revision drain complete")
	validator := Client{maxBars: c.maxBars}
	err = r.StreamHistoryRevisions(ctx, native.HistoryDataset{Symbol: d.Symbol, Period: d.Period, Session: d.Session}, &pin.EventCursor, func(life context.Context, p native.RevisionPage) error {
		if err := life.Err(); err != nil {
			return err
		}
		if pages >= maxPages || complete {
			return ErrSessionBudget
		}
		pages++
		v, err := nativeRevisionPage(d, p, wsPageLimit)
		if err != nil {
			return err
		}
		u, err := validator.applyLimit(next, v, wsPageLimit)
		if err != nil {
			return err
		}
		if err = life.Err(); err != nil {
			return err
		}
		next = u.Checkpoint
		changed = changed || u.Invalidate
		if !u.More {
			complete = true
			return stop
		}
		if pages == maxPages {
			return ErrSessionBudget
		}
		return nil
	})
	if err := ctx.Err(); err != nil {
		return Update{}, err
	}
	if errors.Is(err, stop) && complete {
		return Update{Checkpoint: next, Invalidate: changed}, nil
	}
	if err != nil {
		return Update{}, nativeReadError(err)
	}
	return Update{}, ErrSessionBudget
}
func (c *NativeClient) RollRawMinute(ctx context.Context, prior Checkpoint, want Interval) (Checkpoint, error) {
	if ctx == nil || !c.accepts(prior.Dataset) {
		return Checkpoint{}, ErrInvalid
	}
	return rollRawMinute(ctx, c, c.maxBars, prior, want)
}
func (c *NativeClient) RecoverRawMinute(ctx context.Context, prior Checkpoint, want Interval, failure error) (Checkpoint, error) {
	if ctx == nil || !c.accepts(prior.Dataset) {
		return Checkpoint{}, ErrInvalid
	}
	return recoverRawMinute(ctx, c, c.maxBars, prior, want, failure)
}

// FetchProvisional is explicitly unavailable until Native exposes the
// independent trade-minute contract. Revoke any previously admitted view;
// never substitute quote-derived or historical candles.
func (c *NativeClient) FetchProvisional(_ context.Context, s *ProvisionalState, _ Dataset) error {
	if s != nil {
		s.Revoke()
	}
	return ErrInvalid
}
