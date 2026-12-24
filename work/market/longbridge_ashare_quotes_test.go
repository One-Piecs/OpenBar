package market

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestLongbridgeAShareQuotePriority(t *testing.T) {
	ids := []string{"SSE:600519", "SZSE:000001", "SSE:600795", "SZSE:000002", "SZSE:000001", "HKEX:00700"}
	tdx := newTDXTestServer(t, func(req []byte) []byte {
		n := 0
		for pos := 22; pos+7 <= len(req); pos += 7 {
			n++
			if code := string(req[pos+1 : pos+7]); !slices.Contains([]string{"000001", "000002", "600795"}, code) {
				t.Errorf("unexpected code passed to TDX: %s", code)
			}
		}
		if n != 3 {
			t.Errorf("TDX request contains %d symbols, want 3", n)
		}
		return tdxTestFrame(t, 0x053e, tdxTestQuoteBody([]tdxQuoteSample{{0, "000001", 510, -1}}), false)
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/quote":
			if r.URL.Query().Get("fresh") == "1" {
				http.Error(w, "fresh vendor unavailable", http.StatusServiceUnavailable)
				return
			}
			fmt.Fprint(w, `{"quotes":[{"symbol":"600519.SH","time":1798070400,"lastDone":40.1,"prevClose":40}]}`)
		case "/api/qt/ulist.np/get":
			switch secids := r.URL.Query().Get("secids"); secids {
			case "1.600795,0.000002":
				fmt.Fprint(w, `{"data":{"diff":[{"f12":"600795","f13":1,"f2":6.1,"f18":6}]}}`)
			case "116.00700":
				fmt.Fprint(w, `{"data":{"diff":[{"f12":"00700","f13":116,"f2":8.1,"f18":8}]}}`)
			default:
				t.Errorf("unexpected Eastmoney request secids=%q", secids)
				http.Error(w, "unexpected symbols", http.StatusBadRequest)
			}
		case "/q=sz000002":
			fmt.Fprint(w, `v_sz000002="name~000002~7.1~7";`)
		default:
			t.Errorf("unexpected provider request: %s", r.URL)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	east := Eastmoney{HTTP: srv.Client(), His: srv.URL, Push: srv.URL, Tencent: srv.URL, TDX: tdx}
	h := Longbridge{Base: srv.URL, HTTP: srv.Client(), Fallback: east}
	if rows, err := h.FreshQuotes(t.Context(), ids); len(rows) != 0 || err == nil {
		t.Fatalf("FreshQuotes used a fallback: %+v, %v", rows, err)
	}

	want := map[string]float64{"SSE:600519": 40.1, "SZSE:000001": 5.1, "SSE:600795": 6.1, "SZSE:000002": 7.1, "HKEX:00700": 8.1}
	got, err := h.Quotes(t.Context(), ids)
	if err != nil || len(got) != len(want) {
		t.Fatalf("combined quotes = %+v, %v", got, err)
	}
	for _, row := range got {
		if row.Last != want[row.Symbol] {
			t.Errorf("unexpected quote for %s: %g", row.Symbol, row.Last)
		}
		delete(want, row.Symbol)
	}
}

func TestLongbridgeAShareWatchQuoteFallback(t *testing.T) {
	for _, tc := range []struct {
		name string
		tdx  bool
		want float64
	}{
		{"tdx answers", true, 5.1},
		{"tdx and eastmoney unavailable", false, 7.1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			address := newTDXTestServer(t, func(req []byte) []byte {
				if !bytes.Contains(req, []byte("000001")) {
					t.Errorf("unexpected TDX request: %x", req)
				}
				if !tc.tdx {
					return nil
				}
				return tdxTestFrame(t, 0x053e, tdxTestQuoteBody([]tdxQuoteSample{{0, "000001", 510, -1}}), false)
			})
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case strings.HasPrefix(r.URL.Path, "/v1/"):
					http.Error(w, "Hub unavailable", http.StatusServiceUnavailable)
				case !tc.tdx && r.URL.Path == "/api/qt/ulist.np/get":
					http.Error(w, "Eastmoney unavailable", http.StatusServiceUnavailable)
				case !tc.tdx && r.URL.Path == "/q=sz000001":
					fmt.Fprint(w, `v_sz000001="name~000001~7.1~7";`)
				default:
					t.Errorf("unexpected request: %s", r.URL)
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			h := Longbridge{Base: srv.URL, HTTP: srv.Client(), Fallback: Eastmoney{
				HTTP: srv.Client(), His: srv.URL, Push: srv.URL, Tencent: srv.URL, TDX: address,
			}}
			ctx, stop := context.WithTimeout(t.Context(), 2*time.Second)
			defer stop()
			var got Ticker
			err := h.WatchWithRecovery(ctx, []string{"SZSE:000001"}, func(q Ticker) {
				got = q
				stop()
			}, func(Ticker) {
				t.Error("fallback quote was reported as a recovered Hub quote")
			})
			if !errors.Is(err, context.Canceled) || got.Symbol != "SZSE:000001" || got.Last != tc.want {
				t.Fatalf("stream got %+v, %v", got, err)
			}
		})
	}
}
