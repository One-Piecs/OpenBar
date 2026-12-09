//go:build openbar_v3_native && hub_native_sdk

package v3feed

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/One-Piecs/longbridge-hub/v3/native"
	"github.com/One-Piecs/longbridge-hub/v3/storage"
)

type nativeProjectionFixture struct {
	nativeHistoryReader
	record native.FactorRecord
	pages  []native.RevisionPage
}

func (f *nativeProjectionFixture) Factors(context.Context, native.HistoryDataset, string, time.Time) (native.FactorRecord, error) {
	return f.record, nil
}
func (f *nativeProjectionFixture) StreamHistoryRevisions(ctx context.Context, _ native.HistoryDataset, _ *native.RevisionCursor, consume func(context.Context, native.RevisionPage) error) error {
	for _, p := range f.pages {
		if err := consume(ctx, p); err != nil {
			return err
		}
	}
	return nil
}
func TestNativeFactorReceiptAndDrain(t *testing.T) {
	state, rec := factorFixture()
	raw, pin := factorBytes(t, rec)
	f := &nativeProjectionFixture{}
	if err := json.Unmarshal(raw, &f.record); err != nil {
		t.Fatal(err)
	}
	d := state.Checkpoint.Dataset
	c, err := newNativeClient(f, d.Scope, 1000)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	got, hash, err := c.FetchFactorRecordForSession(ctx, d.Symbol, d.Period, d.Session)
	if err != nil || hash != pin || string(got) != string(raw) {
		t.Fatal(hash, pin, err)
	}
	f.record.Factors.Raw.Scope = "other"
	if _, _, err = c.FetchFactorRecordForSession(ctx, d.Symbol, d.Period, d.Session); !errors.Is(err, ErrFactors) {
		t.Fatal(err)
	}
	p := state.Checkpoint
	cur, err := nativeCursor(d, p.Cursor, false)
	if err != nil {
		t.Fatal(err)
	}
	next := cur.EventCursor
	next.EventID++
	var bar storage.Observation
	if err = json.Unmarshal([]byte(`{"bar":{"open_at":60000,"close_at":120000,"open":"10","high":"12","low":"9","close":"10","volume":10,"confirmed":true},"received_at":150000,"revision":2,"commit_id":8}`), &bar); err != nil {
		t.Fatal(err)
	}
	bar.ReceivedAt = max(bar.ReceivedAt, p.Bars[0].ReceivedAt+1)
	f.pages = []native.RevisionPage{{Cursor: next, Events: []storage.Event{{ID: next.EventID, Type: "bar.revised", Dataset: storage.Dataset(d), Observation: bar}}}}
	u, err := c.DrainRevisions(ctx, p, 1)
	if err != nil || !u.Invalidate || u.Checkpoint.Cursor != nativeEventToken(next) || u.Checkpoint.Bars[0].Bar.Close != "10" || p.Bars[0].Bar.Close != "11" {
		t.Fatal(u, err)
	}
	f.pages = nil
	if u, err = c.DrainRevisions(ctx, p, 1); !errors.Is(err, ErrSessionBudget) || u.Checkpoint.Bars != nil {
		t.Fatal(u, err)
	}
}
