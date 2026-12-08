package v3feed

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPinnedPaginationAndCapacity(t *testing.T) {
	d := fixture()
	const end = 1000
	ec := token(d, 5)
	sc := "s1" + ec[2:] + ".5"
	next := int64(257)
	rows := make([]Observation, pageLimit)
	for i := range rows {
		rows[i] = observation(int64(i+1), "1", "5")
	}
	for _, tc := range []struct {
		name string
		max int
		wrongPin bool
		want error
	}{
		{"success", 257, false, nil},
		{"capacity", 256, false, ErrLimit},
		{"changed pin", 257, true, ErrInvalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Query().Get("from") {
				case "0":
					if r.URL.Query().Get("cursor") != "" {
						t.Error("unexpected initial cursor")
					}
					_ = json.NewEncoder(w).Encode(snapshotPage{Dataset: d, Cursor: sc, EventCursor: ec, Bars: rows, NextFrom: &next})
				case "257":
					if r.URL.Query().Get("cursor") != sc {
						t.Error("snapshot pin not carried")
					}
					pin, eventCursor := sc, ec
					if tc.wrongPin {
						eventCursor = token(d, 6)
						pin = "s1" + eventCursor[2:] + ".6"
					}
					_ = json.NewEncoder(w).Encode(snapshotPage{Dataset: d, Cursor: pin, EventCursor: eventCursor, Bars: []Observation{observation(next, "1", "5")}})
				default:
					t.Error("unexpected page")
					w.WriteHeader(400)
				}
			}))
			defer srv.Close()
			c, err := New(srv.URL, "synthetic-token-123", tc.max)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			p, err := c.Load(context.Background(), d, Interval{0, end})
			if tc.want != nil {
				if !errors.Is(err, tc.want) || p.Bars != nil || p.Cursor != "" {
					t.Fatal(p, err)
				}
			} else if err != nil || len(p.Bars) != 257 || p.Cursor != ec {
				t.Fatal(len(p.Bars), err)
			}
		})
	}
}

func TestPollEmptyAndScopeMismatch(t *testing.T) {
	d := fixture()
	p := Checkpoint{d, Interval{0, 120000}, token(d, 5), []Observation{observation(60000, "1", "5")}}
	c := Client{maxBars: 1}
	u, err := c.apply(p, eventPage{Dataset: d, Cursor: p.Cursor, Events: []event{}})
	if err != nil || u.Invalidate || u.More || u.Checkpoint.Cursor != p.Cursor {
		t.Fatal(u, err)
	}
	*u.Checkpoint.Bars[0].Bar.CloseAt = 999
	if *p.Bars[0].Bar.CloseAt != 120000 {
		t.Fatal("checkpoint alias")
	}
	d.Scope = "other"
	if _, err := c.apply(p, eventPage{Dataset: d, Cursor: token(d, 5), Events: []event{}}); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
}

func TestNoRedirect(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("redirect followed")
		w.WriteHeader(500)
	}))
	defer target.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer srv.Close()
	c, err := New(srv.URL, "synthetic-token-123", 1)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	p, err := c.Load(context.Background(), fixture(), Interval{0, 1})
	if err == nil || p.Cursor != "" || p.Bars != nil {
		t.Fatal(p, err)
	}
}
