//go:build openbar_v3_native && hub_native_sdk

package v3feed

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/One-Piecs/longbridge-hub/v3/hub"
	"github.com/One-Piecs/longbridge-hub/v3/native"
	"github.com/One-Piecs/longbridge-hub/v3/storage"
)

type nativePages struct {
	snapshot  func(context.Context, native.HistoryQuery, int, *native.SnapshotCursor) (native.SnapshotPage, error)
	revisions func(context.Context, native.HistoryDataset, *native.RevisionCursor, int) (native.RevisionPage, error)
}

func (f nativePages) HistorySnapshot(c context.Context, q native.HistoryQuery, n int, p *native.SnapshotCursor) (native.SnapshotPage, error) {
	return f.snapshot(c, q, n, p)
}
func (f nativePages) HistoryRevisions(c context.Context, q native.HistoryDataset, p *native.RevisionCursor, n int) (native.RevisionPage, error) {
	return f.revisions(c, q, p, n)
}

func TestNativeClientSnapshotRevision(t *testing.T) {
	d := Dataset{Symbol: "AAPL.US", Period: "1m", Session: "regular", Adjustment: "none", Source: "longbridge", Scope: "fixture", Basis: "date-v1"}
	start := int64(1700000040000)
	i := Interval{Start: start, End: start + int64(pageLimit+1)*60000}
	raw, _ := json.Marshal(d)
	hash := sha256.Sum256(raw)
	cursor := native.RevisionCursor{DatabaseID: "0123456789abcdef0123456789abcdef", DatasetHash: hex.EncodeToString(hash[:]), EventID: 300}
	pin := native.SnapshotCursor{EventCursor: cursor, CommitID: 1}
	rows := make([]storage.Observation, pageLimit+1)
	for k := range rows {
		at := start + int64(k)*60000
		rows[k] = storage.Observation{Bar: hub.Bar{OpenAt: at, Open: "10", High: "11", Low: "9", Close: "10", Volume: 2}, ReceivedAt: at + 60000, Revision: 1, CommitID: 1}
	}
	calls, reads := 0, 0
	fixture := nativePages{snapshot: func(_ context.Context, q native.HistoryQuery, n int, p *native.SnapshotCursor) (native.SnapshotPage, error) {
		calls++
		if n != pageLimit || q.Symbol != d.Symbol || q.ToMS != i.End {
			t.Fatal(q, n)
		}
		next := rows[pageLimit].Bar.OpenAt
		if calls == 1 {
			if p != nil || q.FromMS != start {
				t.Fatal(p, q)
			}
			return native.SnapshotPage{Cursor: pin, Bars: rows[:pageLimit], NextFrom: &next}, nil
		}
		if p == nil || *p != pin || q.FromMS != next {
			t.Fatal(p, q)
		}
		return native.SnapshotPage{Cursor: pin, Bars: rows[pageLimit:]}, nil
	}, revisions: func(_ context.Context, q native.HistoryDataset, p *native.RevisionCursor, n int) (native.RevisionPage, error) {
		reads++
		if p == nil || *p != cursor || n != pageLimit || q.Symbol != d.Symbol {
			t.Fatal(p, n, q)
		}
		o := rows[0]
		o.Bar.Close = "9"
		o.Revision = 2
		o.CommitID = 2
		o.ReceivedAt++
		next := cursor
		next.EventID++
		return native.RevisionPage{Cursor: next, Events: []storage.Event{{ID: next.EventID, Dataset: storage.Dataset{Symbol: d.Symbol, Period: d.Period, Session: d.Session, Adjustment: d.Adjustment, Source: d.Source, Scope: d.Scope, Basis: d.Basis}, Type: "bar.revised", Observation: o}}}, nil
	}}
	c, err := newNativeClient(fixture, d.Scope, 1000)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	wrong := d
	wrong.Scope = "other"
	if _, err = c.Load(ctx, wrong, i); !errors.Is(err, ErrInvalid) || calls != 0 {
		t.Fatal(err, calls)
	}
	cp, err := c.Load(ctx, d, i)
	if err != nil || len(cp.Bars) != pageLimit+1 || calls != 2 || cp.Cursor != nativeEventToken(cursor) {
		t.Fatal(err, calls, len(cp.Bars))
	}
	u, err := c.Poll(ctx, cp)
	if err != nil || !u.Invalidate || u.More || reads != 1 || u.Checkpoint.Bars[0].Bar.Close != "9" || cp.Bars[0].Bar.Close != "10" {
		t.Fatal(err, u.Invalidate, reads)
	}
	fixture.revisions = func(context.Context, native.HistoryDataset, *native.RevisionCursor, int) (native.RevisionPage, error) {
		return native.RevisionPage{}, native.ErrCursorExpired
	}
	c.reader = fixture
	if _, err = c.Poll(ctx, cp); !errors.Is(err, ErrResync) {
		t.Fatal(err)
	}
}

func TestNativeClientRealEngineAuthRequired(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	e, err := native.New(native.Config{DataDir: filepath.Join(home, "market")})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	defer e.Close(context.Background())
	if err = e.Start(ctx); err != nil {
		t.Fatal(err)
	}
	c, err := NewNativeClient(e, "fixture", 1000)
	if err != nil {
		t.Fatal(err)
	}
	d := Dataset{Symbol: "AAPL.US", Period: "1m", Session: "regular", Adjustment: "none", Source: "longbridge", Scope: "fixture", Basis: "date-v1"}
	if _, err = c.Load(ctx, d, Interval{Start: 1700000040000, End: 1700000100000}); !errors.Is(err, native.ErrAuthRequired) {
		t.Fatal(err)
	}
	if err = e.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err = c.Load(ctx, d, Interval{Start: 1700000040000, End: 1700000100000}); !errors.Is(err, native.ErrClosed) {
		t.Fatal(err)
	}
}
