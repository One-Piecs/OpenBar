package market

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

type flowTransport func(*http.Request) (*http.Response, error)

func (f flowTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestBreakoutFlow(t *testing.T) {
	start := int64(1800000000000)
	var rows []string
	closes := []int{99, 101, 102, 101, 103, 104, 105}
	for i, c := range closes {
		timestamp := start + int64(i)*60000
		rows = append(rows, fmt.Sprintf(`[%d,"100","110","90","%d","10",%d,"0",1,"6"]`, timestamp, c, timestamp+59999))
	}
	client := &http.Client{Transport: flowTransport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("[" + strings.Join(rows, ",") + "]")), Header: http.Header{}}, nil
	})}
	b := Binance{HTTP: client}
	flow, err := b.BreakoutFlow(context.Background(), "BTCUSDT", start, start+int64(len(rows))*60000, 100, 105, true)
	if err != nil || flow.Start != start+60000 || flow.Minutes != 5 || flow.Buy != 30 || flow.Total != 50 {
		t.Fatalf("flow=%+v err=%v", flow, err)
	}
	if _, err := b.BreakoutFlow(context.Background(), "BTCUSDT", start, start+int64(len(rows))*60000, 100, 106, true); err == nil {
		t.Fatal("accepted a parent-close mismatch")
	}
}
