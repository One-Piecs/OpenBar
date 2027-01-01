package market

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// A diff before the book's updates changes nothing; the first after the
// snapshot spans it, the next follow on; one that does not is a gap.
func TestBookApply(t *testing.T) {
	diff := func(first, last, prev int64) DepthDiff {
		return DepthDiff{First: first, Last: last, Prev: prev, Bids: [][2]float64{{float64(last), 1}}}
	}
	for _, tc := range []struct {
		name  string
		perp  bool
		diffs []DepthDiff
		want  []error // Apply's, in turn
		id    int64
	}{
		{"spot", false, []DepthDiff{diff(5, 10, 0), diff(9, 12, 0), diff(13, 15, 0), diff(17, 18, 0)},
			[]error{nil, nil, nil, ErrBookGap}, 15},
		{"spot snapshot too old", false, []DepthDiff{diff(12, 14, 0)}, []error{ErrBookGap}, 10},
		{"perp", true, []DepthDiff{diff(3, 9, 1), diff(8, 12, 7), diff(20, 25, 12), diff(30, 31, 26)},
			[]error{nil, nil, nil, ErrBookGap}, 25},
		{"perp snapshot too old", true, []DepthDiff{diff(11, 14, 9)}, []error{ErrBookGap}, 10},
	} {
		b := &Book{Bids: map[float64]float64{}, Asks: map[float64]float64{}, ID: 10, perp: tc.perp}
		for i, d := range tc.diffs {
			if err := b.Apply(d); err != tc.want[i] {
				t.Fatalf("%s: diff %d: %v, want %v", tc.name, i, err, tc.want[i])
			}
		}
		if b.ID != tc.id {
			t.Fatalf("%s: book at %d, want %d", tc.name, b.ID, tc.id)
		}
	}
	b := &Book{Bids: map[float64]float64{100: 1, 99: 2}, Asks: map[float64]float64{101: 3}, ID: 1}
	b.Apply(DepthDiff{First: 2, Last: 2, Bids: [][2]float64{{100, 0}, {98, 4}}, Asks: [][2]float64{{102, 1}}})
	bids, asks := b.Top(2)
	if fmt.Sprint(bids, asks) != "[{99 2 2} {98 4 6}] [{101 3 3} {102 1 4}]" {
		t.Fatalf("top: %v %v", bids, asks)
	}
}

// The stream's diffs wait for the snapshot asked for once the first comes;
// a gap drops the book till a second snapshot. The perpetual's stream is on
// /public.
func TestStreamBook(t *testing.T) {
	for _, tc := range []struct {
		name, rest, ws, sym string
		feed                func(base, ws string) interface {
			StreamBook(context.Context, string, func(*Book)) error
		}
		diffs []string
		first string // the first book: a perpetual's takes the diff its snapshot ends in
	}{
		{"spot", "/api/v3/depth", "/ws/btcusdt@depth@100ms", "BTCUSDT",
			func(base, ws string) interface {
				StreamBook(context.Context, string, func(*Book)) error
			} {
				return Binance{Base: base, WS: ws}
			},
			[]string{`"U":10,"u":11,"b":[["100","5"]],"a":[]`, `"U":12,"u":13,"b":[],"a":[["101","0"],["102","2"]]`,
				`"U":20,"u":21,"b":[["50","1"]],"a":[]`, `"U":22,"u":23,"b":[["98","1"]],"a":[]`, `"U":24,"u":24,"b":[],"a":[["104","1"]]`},
			"13 map[100:1] map[102:2]"},
		{"perp", "/fapi/v1/depth", "/public/ws/btcusdt@depth@100ms", "BTCUSDT.P",
			func(base, ws string) interface {
				StreamBook(context.Context, string, func(*Book)) error
			} {
				return Perp{Base: base, WS: ws}
			},
			[]string{`"U":10,"u":11,"pu":9,"b":[["100","5"]],"a":[]`, `"U":12,"u":13,"pu":11,"b":[],"a":[["101","0"],["102","2"]]`,
				`"U":20,"u":21,"pu":19,"b":[["50","1"]],"a":[]`, `"U":22,"u":23,"pu":21,"b":[["98","1"]],"a":[]`, `"U":24,"u":24,"pu":23,"b":[],"a":[["104","1"]]`},
			"13 map[100:5] map[102:2]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			snapshots := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == tc.rest {
					mu.Lock()
					snapshots++
					n := snapshots
					mu.Unlock()
					if r.URL.RawQuery != "limit=1000&symbol=BTCUSDT" {
						t.Errorf("asked %s", r.URL.RawQuery)
					}
					if n == 1 {
						fmt.Fprint(w, `{"lastUpdateId":11,"bids":[["100","1"]],"asks":[["101","1"]]}`)
					} else {
						fmt.Fprint(w, `{"lastUpdateId":22,"bids":[["97","1"]],"asks":[["103","1"]]}`)
					}
					return
				}
				if r.URL.Path != tc.ws {
					t.Errorf("stream at %s", r.URL.Path)
					return
				}
				c, err := websocket.Accept(w, r, nil)
				if err != nil {
					return
				}
				defer c.CloseNow()
				for _, d := range tc.diffs {
					time.Sleep(60 * time.Millisecond)
					c.Write(r.Context(), websocket.MessageText, []byte(`{"e":"depthUpdate","E":1,"s":"BTCUSDT",`+d+`}`))
				}
				<-r.Context().Done()
			}))
			defer srv.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			var seen []string
			f := tc.feed(srv.URL, "ws"+strings.TrimPrefix(srv.URL, "http"))
			go f.StreamBook(ctx, tc.sym, func(b *Book) {
				mu.Lock()
				defer mu.Unlock()
				seen = append(seen, fmt.Sprint(b.ID, maps.Collect(maps.All(b.Bids)), maps.Collect(maps.All(b.Asks))))
			})
			// A snapshot may finish before or after the next diff, especially
			// under -race. Both intermediate states are valid, but the
			// complete states at IDs 13 and 24 must appear in order with
			// exactly the expected levels. No state from the gap may leak.
			firstIntermediate := "11 map[100:1] map[101:1]"
			if tc.name == "perp" {
				firstIntermediate = "11 map[100:5] map[101:1]"
			}
			secondIntermediate := "23 map[97:1 98:1] map[103:1]"
			final := "24 map[97:1 98:1] map[103:1 104:1]"
			expected := []string{firstIntermediate, tc.first, secondIntermediate, final}
			for {
				mu.Lock()
				got := append([]string(nil), seen...)
				mu.Unlock()
				next := 0
				for _, state := range got {
					// Only the two intermediate states may be omitted.
					if next == 0 && state == expected[1] {
						next++
					}
					if next == 2 && state == expected[3] {
						next++
					}
					if next >= len(expected) || state != expected[next] {
						t.Fatalf("unexpected book sequence: %v, expected in order %v (intermediate states optional)", got, expected)
					}
					next++
				}
				if next == len(expected) {
					break
				}
				if ctx.Err() != nil {
					t.Fatalf("books: %v, missing required states %s and %s", got, tc.first, final)
				}
				time.Sleep(20 * time.Millisecond)
			}
			mu.Lock()
			defer mu.Unlock()
			if snapshots != 2 {
				t.Fatalf("%d snapshots", snapshots)
			}
		})
	}
}

func TestDepthRejectsInvalidLevels(t *testing.T) {
	for _, tc := range []struct{ price, qty string }{
		{"NaN", "2"}, {"Inf", "2"}, {"-Inf", "2"}, {"0", "2"}, {"-1", "2"},
		{"100", "NaN"}, {"100", "Inf"}, {"100", "-Inf"}, {"100", "-1"},
	} {
		t.Run(tc.price+"/"+tc.qty, func(t *testing.T) {
			rows := fmt.Sprintf(`[[%q,%q]]`, tc.price, tc.qty)
			if b, err := parseBookSnapshot([]byte(`{"lastUpdateId":1,"bids":`+rows+`,"asks":[["101","1"]]}`), false); err == nil {
				t.Errorf("snapshot accepted invalid level: %+v", b)
			}
			if d, err := parseDepthDiff([]byte(`{"e":"depthUpdate","U":2,"u":2,"b":[["99","1"]],"a":` + rows + `}`)); err == nil {
				t.Errorf("diff accepted invalid level: %+v", d)
			}
		})
	}
	// Zero quantity remains a legitimate removal from a local depth book.
	b, err := parseBookSnapshot([]byte(`{"lastUpdateId":1,"bids":[["100","2"]],"asks":[["101","1"]]}`), false)
	if err != nil {
		t.Fatal(err)
	}
	d, err := parseDepthDiff([]byte(`{"e":"depthUpdate","U":2,"u":2,"b":[["100","0"]],"a":[["101","3.5"]]}`))
	if err != nil {
		t.Fatal(err)
	}
	if err = b.Apply(d); err != nil || len(b.Bids) != 0 || b.Asks[101] != 3.5 {
		t.Fatalf("valid diff: book=%+v err=%v", b, err)
	}
}
