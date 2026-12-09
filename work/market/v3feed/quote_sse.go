package v3feed

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"syscall"
	"time"
)

var ErrQuoteStreamEnded = errors.New("V3 quote stream ended")
var ErrQuoteStreamInterrupted = errors.New("V3 quote stream interrupted between frames")

const quoteSSEMaxLine = 16 << 10
const quoteSSEMaxEvents = 10000
const QuoteSSELifetime = 4 * time.Minute

type quoteEvent struct {
	Type     string `json:"type"`
	Sequence uint64 `json:"sequence"`
	Quote    Quote  `json:"quote"`
}

// Global sequence gaps are normal; the shared connection sequence must
// increase and each symbol's own event time must not regress.
const MaxQuoteStreamSymbols = 4

func quoteStreamSet(symbols []string) (map[string]bool, error) {
	if len(symbols) < 1 || len(symbols) > MaxQuoteStreamSymbols {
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
func parseQuoteSSE(ctx context.Context, r io.Reader, symbol string, fn func(Quote)) error {
	return parseQuotesSSE(ctx, r, []string{symbol}, fn)
}
func parseQuotesSSE(ctx context.Context, r io.Reader, symbols []string, fn func(Quote)) error {
	want, e := quoteStreamSet(symbols)
	if e != nil || fn == nil {
		return ErrInvalid
	}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1024), quoteSSEMaxLine)
	var id uint64
	var data string
	state := quoteStreamValidator{want: want, prev: map[string]int64{}}
	for sc.Scan() {
		if e := ctx.Err(); e != nil {
			return e
		}
		line := sc.Text()
		switch {
		case line == "":
			if id == 0 && data == "" {
				continue
			}
			var ev quoteEvent
			if id == 0 || data == "" || !decodeWire([]byte(data), &ev) || ev.Sequence != id {
				return ErrInvalid
			}
			if err := state.accept(ev); err != nil {
				return err
			}
			id, data = 0, ""
			fn(ev.Quote)
		case line == ": heartbeat":
			if id != 0 || data != "" {
				return ErrInvalid
			}
		case strings.HasPrefix(line, "id: "):
			if id != 0 || data != "" {
				return ErrInvalid
			}
			n, e := strconv.ParseUint(strings.TrimPrefix(line, "id: "), 10, 64)
			if e != nil || n == 0 || line != "id: "+strconv.FormatUint(n, 10) {
				return ErrInvalid
			}
			id = n
		case strings.HasPrefix(line, "data: "):
			if id == 0 || data != "" {
				return ErrInvalid
			}
			data = strings.TrimPrefix(line, "data: ")
			if data == "" {
				return ErrInvalid
			}
		default:
			return ErrInvalid
		}
	}
	if e := ctx.Err(); e != nil {
		return e
	}
	if id != 0 || data != "" {
		return ErrInvalid
	}
	if e := sc.Err(); e != nil {
		if state.count > 0 && (errors.Is(e, io.ErrUnexpectedEOF) || errors.Is(e, syscall.ECONNRESET)) {
			return ErrQuoteStreamInterrupted
		}
		return ErrInvalid
	}
	return ErrQuoteStreamEnded
}

// WatchQuoteSSE opens one explicitly authorized provider subscription.
// No redirects, resubscribe, quote pulls, or HTTP fallback. Shares the
// loopback-only transport but not its short JSON request timeout.
func (c *Client) WatchQuoteSSE(ctx context.Context, symbol string, fn func(Quote)) error {
	return c.watchQuotesSSE(ctx, []string{symbol}, false, fn)
}

// WatchQuotesSSE is an explicit bounded multiplexed subscription. The caller
// owns authorization and resource budgets. No retries or single-symbol
// fallback on an older Hub. Every session starts with fresh validation state.
func (c *Client) WatchQuotesSSE(ctx context.Context, symbols []string, fn func(Quote)) error {
	return c.watchQuotesSSE(ctx, symbols, true, fn)
}
func (c *Client) watchQuotesSSE(ctx context.Context, symbols []string, multi bool, fn func(Quote)) error {
	if _, e := quoteStreamSet(symbols); e != nil || fn == nil {
		return ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, QuoteSSELifetime)
	defer cancel()
	q := url.Values{"symbol": {symbols[0]}}
	if multi {
		q = url.Values{"symbols": {strings.Join(symbols, ",")}}
	}
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/v3/events?"+q.Encode(), nil)
	if e != nil {
		return e
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "text/event-stream")
	h := *c.http
	h.Timeout = QuoteSSELifetime
	resp, e := h.Do(req)
	if e != nil {
		return e
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("V3 quote SSE HTTP status %d", resp.StatusCode)
	}
	typ, _, e := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if e != nil || typ != "text/event-stream" {
		return ErrInvalid
	}
	return parseQuotesSSE(ctx, resp.Body, symbols, fn)
}

type quoteStreamValidator struct {
	want  map[string]bool
	prev  map[string]int64
	last  uint64
	count int
}

func (s *quoteStreamValidator) accept(ev quoteEvent) error {
	if ev.Sequence == 0 || ev.Sequence <= s.last || ev.Type != "quote" || !s.want[ev.Quote.Symbol] || !ev.Quote.valid(time.Now().UnixMilli()) || ev.Quote.EventAt < s.prev[ev.Quote.Symbol] {
		return ErrInvalid
	}
	if s.count >= quoteSSEMaxEvents {
		return ErrLimit
	}
	s.count++
	s.last = ev.Sequence
	s.prev[ev.Quote.Symbol] = ev.Quote.EventAt
	return nil
}
