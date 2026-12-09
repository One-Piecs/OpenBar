package v3feed

import (
	"context"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Quote preserves provider timestamps and quality. It is not a candle,
// nor does an unknown session imply a regular-session close.
type Quote struct {
	Symbol         string `json:"symbol"`
	Last           string `json:"last"`
	PrevClose      string `json:"prev_close,omitempty"`
	EventAt        int64  `json:"event_at"`
	ReceivedAt     int64  `json:"received_at"`
	Session        string `json:"session"`
	Quality        string `json:"quality"`
	Source         string `json:"source"`
	SourceSequence int64  `json:"source_sequence,omitempty"`
}

const MaxQuoteSymbols = 32

func quoteDecimal(v string) bool {
	if len(v) > 80 || !pricePattern.MatchString(v) {
		return false
	}
	f, e := strconv.ParseFloat(v, 64)
	return e == nil && f > 0 && !math.IsInf(f, 0) && !math.IsNaN(f)
}
func (q Quote) valid(now int64) bool {
	if !symbolPattern.MatchString(q.Symbol) || !quoteDecimal(q.Last) ||
		(q.PrevClose != "" && !quoteDecimal(q.PrevClose)) || q.EventAt <= 0 ||
		q.ReceivedAt < q.EventAt || q.ReceivedAt > now || q.Source != "longbridge" || q.SourceSequence < 0 {
		return false
	}
	switch q.Session {
	case "regular", "pre", "post", "overnight", "unknown":
	default:
		return false
	}
	switch q.Quality {
	case "unknown", "delayed", "realtime":
	default:
		return false
	}
	return true
}

// FetchQuotes is an explicit provider pull, unlike Load/Poll. Callers must
// obtain authorization and budget it independently of history. No retries,
// fallback or cache-derived synthetic quote.
func (c *Client) FetchQuotes(ctx context.Context, symbols []string) ([]Quote, error) {
	want, e := quotePullSet(symbols)
	if e != nil {
		return nil, e
	}
	var out []Quote
	if e := c.get(ctx, "/v3/quote", url.Values{"symbols": {strings.Join(symbols, ",")}}, &out); e != nil {
		return nil, e
	}
	return validateQuotePull(ctx, want, out)
}
func quotePullSet(symbols []string) (map[string]bool, error) {
	if len(symbols) < 1 || len(symbols) > MaxQuoteSymbols {
		return nil, ErrInvalid
	}
	want := map[string]bool{}
	for _, s := range symbols {
		if !symbolPattern.MatchString(s) || want[s] {
			return nil, ErrInvalid
		}
		want[s] = true
	}
	return want, nil
}
func validateQuotePull(ctx context.Context, want map[string]bool, out []Quote) ([]Quote, error) {
	if out == nil || len(out) > len(want) {
		return nil, ErrInvalid
	}
	now := time.Now().UnixMilli()
	for _, q := range out {
		if !want[q.Symbol] || !q.valid(now) {
			return nil, ErrInvalid
		}
		delete(want, q.Symbol)
	}
	return out, ctx.Err()
}
