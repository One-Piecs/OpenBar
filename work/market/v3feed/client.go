// Package v3feed consumes the Hub's cache-only snapshot and revision endpoints.
// It does not own a provider, infer coverage, adjust prices, or select a live feed.
package v3feed

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

var (
	ErrInvalid = errors.New("invalid V3 feed configuration or response")
	ErrResync  = errors.New("V3 feed requires explicit snapshot replacement")
	ErrLimit   = errors.New("V3 feed capacity exceeded")
)

const pageLimit = 256
const maxBody = 2 << 20

// Field order is the Hub storage.Dataset.Key JSON contract.
type Dataset struct {
	Symbol     string `json:"symbol"`
	Period     string `json:"period"`
	Session    string `json:"session"`
	Adjustment string `json:"adjustment"`
	Source     string `json:"source"`
	Scope      string `json:"scope"`
	Basis      string `json:"basis"`
}

type Interval struct {
	Start int64 `json:"start_at"`
	End   int64 `json:"end_at"`
}

type Bar struct {
	OpenAt    int64  `json:"open_at"`
	CloseAt   *int64 `json:"close_at"`
	Open      string `json:"open"`
	High      string `json:"high"`
	Low       string `json:"low"`
	Close     string `json:"close"`
	Volume    int64  `json:"volume"`
	Confirmed *bool  `json:"confirmed"`
}

type Observation struct {
	Bar        Bar    `json:"bar"`
	ReceivedAt int64  `json:"received_at"`
	Revision   string `json:"revision"`
	CommitID   string `json:"commit_id"`
}

// Checkpoint binds the exact observed rows to a dataset/range and cursor.
// Caller owns persistence and must adopt the entire replacement together.
type Checkpoint struct {
	Dataset  Dataset
	Interval Interval
	Cursor   string
	Bars     []Observation
}

// Update describes a page, not historical causal replay. A changed range
// conservatively invalidates every derived analysis of the prior range.
type Update struct {
	Checkpoint Checkpoint
	More       bool
	Invalidate bool
}

var researchSymbolPattern = regexp.MustCompile(`^([A-Z0-9][A-Z0-9.\-]{0,19}\.US|[1-9][0-9]{0,4}\.HK)$`)
var symbolPattern = regexp.MustCompile(`^([A-Z0-9][A-Z0-9.\-]{0,19}\.US|[1-9][0-9]{0,4}\.HK|[0-9]{6}\.(SH|SZ))$`)

// IsResearchSymbol preserves the existing US/HK research archive contract.
// Ordinary charts support additional canonical stock identifiers.
func IsResearchSymbol(symbol string) bool { return researchSymbolPattern.MatchString(symbol) }

var pricePattern = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`)

func (d Dataset) valid() bool {
	return symbolPattern.MatchString(d.Symbol) && (d.Period == "1m" || d.Period == "1d" || longPeriod(d.Period)) && validSession(d.Symbol, d.Period, d.Session) &&
		d.Adjustment == "none" && d.Source == "longbridge" && d.Scope != "" && len(d.Scope) <= 128 &&
		d.Basis != "" && len(d.Basis) <= 128
}
func validSession(symbol, period, session string) bool {
	return session == "regular" || (session == "all" && period == "1m" && strings.HasSuffix(symbol, ".US"))
}
func longPeriod(period string) bool { return period == "1w" || period == "1M" }

func (i Interval) valid() bool {
	return i.validFor(Dataset{Period: "1m"})
}

// Only native daily cache reads can use the wider window. Minute research
// storage and journals still use the original valid() bound.
func (i Interval) validFor(d Dataset) bool {
	days := int64(31)
	if d.Period == "1d" || longPeriod(d.Period) {
		days = 730
	}
	return i.Start >= 0 && i.End > i.Start && i.End-i.Start <= days*24*60*60*1000
}
func number(s string) (int64, bool) {
	n, err := strconv.ParseInt(s, 10, 64)
	return n, err == nil && n >= 0 && strconv.FormatInt(n, 10) == s
}
func hexID(s string, n int) bool {
	if len(s) != 2*n {
		return false
	}
	b, err := hex.DecodeString(s)
	return err == nil && len(b) == n && hex.EncodeToString(b) == s
}

type cursor struct {
	db            string
	event, commit int64
}

func parseCursor(d Dataset, token string, snapshot bool) (cursor, bool) {
	var c cursor
	if len(token) > 160 {
		return c, false
	}
	p := strings.Split(token, ".")
	if (!snapshot && (len(p) != 4 || p[0] != "e1")) ||
		(snapshot && (len(p) != 5 || p[0] != "s1")) {
		return c, false
	}
	key, err := json.Marshal(d)
	h := sha256.Sum256(key)
	if err != nil || !hexID(p[1], 16) || p[2] != hex.EncodeToString(h[:]) {
		return c, false
	}
	n, ok := number(p[3])
	if !ok {
		return c, false
	}
	c.db, c.event = p[1], n
	if snapshot {
		c.commit, ok = number(p[4])
		if !ok || (c.commit == 0) != (c.event == 0) {
			return cursor{}, false
		}
	}
	return c, true
}
func (o Observation) valid() bool {
	b := o.Bar
	r, rok := number(o.Revision)
	c, cok := number(o.CommitID)
	if !rok || !cok || r == 0 || c == 0 || b.OpenAt <= 0 || o.ReceivedAt <= 0 || b.Volume < 0 ||
		(b.CloseAt != nil && *b.CloseAt <= b.OpenAt) ||
		(b.Confirmed != nil && *b.Confirmed && (b.CloseAt == nil || *b.CloseAt > o.ReceivedAt)) {
		return false
	}
	var v [4]*big.Rat
	for i, s := range []string{b.Open, b.High, b.Low, b.Close} {
		if len(s) > 80 || !pricePattern.MatchString(s) {
			return false
		}
		r, ok := new(big.Rat).SetString(s)
		if !ok || r.Sign() <= 0 {
			return false
		}
		v[i] = r
	}
	return v[1].Cmp(v[0]) >= 0 && v[1].Cmp(v[3]) >= 0 && v[2].Cmp(v[0]) <= 0 && v[2].Cmp(v[3]) <= 0
}

// Finality is an explicit raw observation claim, not derived from the wall
// clock or from a higher revision number. A confirmed correction may shrink
// OHLCV; a provisional or unknown update cannot revoke confirmation.
func preservesFinality(before, after Observation) bool {
	return before.Bar.Confirmed == nil || !*before.Bar.Confirmed ||
		(after.Bar.Confirmed != nil && *after.Bar.Confirmed)
}

func clone(o Observation) Observation {
	if o.Bar.CloseAt != nil {
		v := *o.Bar.CloseAt
		o.Bar.CloseAt = &v
	}
	if o.Bar.Confirmed != nil {
		v := *o.Bar.Confirmed
		o.Bar.Confirmed = &v
	}
	return o
}
func (p Checkpoint) validate(maxBars int) error {
	c, ok := parseCursor(p.Dataset, p.Cursor, false)
	if !p.Dataset.valid() || !p.Interval.validFor(p.Dataset) || !ok || p.Bars == nil || (c.event == 0 && len(p.Bars) != 0) {
		return ErrInvalid
	}
	if len(p.Bars) > maxBars {
		return ErrLimit
	}
	prev := int64(-1)
	for _, o := range p.Bars {
		at := o.Bar.OpenAt
		if !o.valid() || at <= prev || at < p.Interval.Start || at >= p.Interval.End {
			return ErrInvalid
		}
		prev = at
	}
	return nil
}

type Client struct {
	base, token string
	http        *http.Client
	maxBars     int
	remote      bool // explicit TLS LAN mode; never permits sync mutations
}

// New requires an explicit HTTP loopback IP, never DNS, proxy or redirects.
// It performs no requests. Token must be supplied by the owner, not logged.
func New(base, token string, maxBars int) (*Client, error) {
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "http" || u.User != nil || (u.Path != "" && u.Path != "/") ||
		u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawPath != "" ||
		len(token) < 16 || strings.ContainsAny(token, "\r\n") || maxBars < 1 || maxBars > 10000 {
		return nil, ErrInvalid
	}
	ip := net.ParseIP(u.Hostname())
	port, err := strconv.Atoi(u.Port())
	if ip == nil || !ip.IsLoopback() || err != nil || port < 1 || port > 65535 {
		return nil, ErrInvalid
	}
	return &Client{base: "http://" + u.Host, token: token, maxBars: maxBars, http: &http.Client{
		Timeout:       5 * time.Second,
		Transport:     &http.Transport{DialContext: (&net.Dialer{Timeout: 2 * time.Second}).DialContext, MaxResponseHeaderBytes: 64 << 10, MaxConnsPerHost: 2, MaxIdleConnsPerHost: 2, IdleConnTimeout: 30 * time.Second},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}
func (c *Client) Close() { c.http.CloseIdleConnections() }
func (c *Client) get(ctx context.Context, path string, q url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+path+"?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == 409 {
		return ErrResync
	}
	if resp.StatusCode != 200 {
		return fmt.Errorf("V3 feed HTTP status %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return err
	}
	if len(raw) > maxBody {
		return ErrLimit
	}
	if !decodeWire(raw, out) {
		return ErrInvalid
	}
	return ctx.Err()
}
func query(d Dataset) url.Values {
	return url.Values{"symbol": {d.Symbol}, "period": {d.Period}, "session": {d.Session}, "adjustment": {d.Adjustment}, "limit": {strconv.Itoa(pageLimit)}}
}

type snapshotPage struct {
	Dataset     Dataset       `json:"dataset"`
	Cursor      string        `json:"cursor"`
	EventCursor string        `json:"event_cursor"`
	Bars        []Observation `json:"bars"`
	NextFrom    *int64        `json:"next_from"`
}
type event struct {
	ID          string      `json:"event_id"`
	Type        string      `json:"type"`
	Observation Observation `json:"observation"`
}
type eventPage struct {
	Dataset Dataset `json:"dataset"`
	Cursor  string  `json:"cursor"`
	Events  []event `json:"events"`
	More    bool    `json:"more"`
}

// Load obtains a complete fixed-range snapshot at one pin. Failed pages
// never expose partially loaded rows. Completeness of market coverage is unknown.
func (c *Client) Load(ctx context.Context, d Dataset, i Interval) (Checkpoint, error) {
	return c.load(ctx, d, i, false)
}

// LoadRawMinute discovers only the scope of the authenticated local owner
// when no scope is supplied. Pin the exact dataset at the first page;
// every later page and revision retains ordinary strict identity validation.
func (c *Client) LoadRawMinute(ctx context.Context, d Dataset, i Interval) (Checkpoint, error) {
	if d.Period != "1m" || d.Basis != "date-v1" || d.Adjustment != "none" {
		return Checkpoint{}, ErrInvalid
	}
	return c.load(ctx, d, i, d.Scope == "")
}
func (c *Client) load(ctx context.Context, d Dataset, i Interval, discover bool) (Checkpoint, error) {
	return loadSnapshotPages(ctx, d, i, discover, c.maxBars, func(ctx context.Context, d Dataset, start, end int64, pin string) (snapshotPage, error) {
		q := query(d)
		q.Set("from", strconv.FormatInt(start, 10))
		q.Set("to", strconv.FormatInt(end, 10))
		if pin != "" {
			q.Set("cursor", pin)
		}
		var p snapshotPage
		err := c.get(ctx, "/v3/snapshot", q, &p)
		return p, err
	})
}

// Both HTTP and Native readers use the same atomic snapshot assembly and
// validation. The reader must return one bounded page at the requested pin.
type snapshotReader func(context.Context, Dataset, int64, int64, string) (snapshotPage, error)

func loadSnapshotPages(ctx context.Context, d Dataset, i Interval, discover bool, maxBars int, read snapshotReader) (Checkpoint, error) {
	if ctx == nil || read == nil || maxBars < 1 || maxBars > 10000 {
		return Checkpoint{}, ErrInvalid
	}
	probe := d
	if discover {
		probe.Scope = "scope-discovery"
	}
	if !probe.valid() || !i.validFor(probe) {
		return Checkpoint{}, ErrInvalid
	}
	out := Checkpoint{Dataset: d, Interval: i, Bars: []Observation{}}
	start := i.Start
	var pin string
	for k := 0; k < 64; k++ {
		if err := ctx.Err(); err != nil {
			return Checkpoint{}, err
		}
		p, err := read(ctx, d, start, i.End, pin)
		if err != nil {
			return Checkpoint{}, err
		}
		if discover && pin == "" {
			candidate := d
			candidate.Scope = p.Dataset.Scope
			if !candidate.valid() || candidate != p.Dataset {
				return Checkpoint{}, ErrInvalid
			}
			d = candidate
			out.Dataset = d
		}
		s, ok := parseCursor(d, p.Cursor, true)
		e, eok := parseCursor(d, p.EventCursor, false)
		if !ok || !eok || s.db != e.db || s.event != e.event || p.Dataset != d || p.Bars == nil || len(p.Bars) > pageLimit ||
			(pin != "" && (pin != p.Cursor || out.Cursor != p.EventCursor)) {
			return Checkpoint{}, ErrInvalid
		}
		if pin == "" {
			pin = p.Cursor
			out.Cursor = p.EventCursor
		}
		prev := start - 1
		for _, o := range p.Bars {
			at := o.Bar.OpenAt
			commit, _ := number(o.CommitID)
			if !o.valid() || at <= prev || at < start || at >= i.End || commit > s.commit {
				return Checkpoint{}, ErrInvalid
			}
			out.Bars = append(out.Bars, o)
			prev = at
			if len(out.Bars) > maxBars {
				return Checkpoint{}, ErrLimit
			}
		}
		if p.NextFrom == nil {
			if err := out.validate(maxBars); err != nil {
				return Checkpoint{}, err
			}
			if err := ctx.Err(); err != nil {
				return Checkpoint{}, err
			}
			return out, nil
		}
		if len(p.Bars) != pageLimit || *p.NextFrom <= prev || *p.NextFrom >= i.End {
			return Checkpoint{}, ErrInvalid
		}
		start = *p.NextFrom
	}
	return Checkpoint{}, ErrLimit
}

// Poll consumes exactly one validated page. No automatic resync, retries,
// subscriptions, backfill or provider calls. A 409 requires explicit Load.
func (c *Client) Poll(ctx context.Context, prior Checkpoint) (Update, error) {
	p, err := c.pollPage(ctx, prior)
	if err != nil {
		return Update{}, err
	}
	return c.apply(prior, p)
}

func (c *Client) pollPage(ctx context.Context, prior Checkpoint) (eventPage, error) {
	if err := prior.validate(c.maxBars); err != nil {
		return eventPage{}, err
	}
	return c.readRevisionPage(ctx, prior.Dataset, prior.Cursor)
}

// Internal caller must already own a validated dataset/cursor.
func (c *Client) readRevisionPage(ctx context.Context, d Dataset, token string) (eventPage, error) {
	q := query(d)
	q.Set("cursor", token)
	var p eventPage
	if err := c.get(ctx, "/v3/revisions", q, &p); err != nil {
		return eventPage{}, err
	}
	return p, nil
}
func (c *Client) apply(prior Checkpoint, p eventPage) (Update, error) {
	return c.applyLimit(prior, p, pageLimit)
}
func (c *Client) applyLimit(prior Checkpoint, p eventPage, limit int) (Update, error) {
	if err := prior.validate(c.maxBars); err != nil {
		return Update{}, err
	}
	old, _ := parseCursor(prior.Dataset, prior.Cursor, false)
	next, ok := parseCursor(prior.Dataset, p.Cursor, false)
	if !ok || next.db != old.db || p.Dataset != prior.Dataset || p.Events == nil || len(p.Events) > limit || (p.More && len(p.Events) != limit) {
		return Update{}, ErrInvalid
	}
	rows := make(map[int64]Observation, len(prior.Bars))
	for _, o := range prior.Bars {
		rows[o.Bar.OpenAt] = clone(o)
	}
	id := old.event
	var lastCommit int64
	changed := false
	for _, ev := range p.Events {
		n, nok := number(ev.ID)
		o := ev.Observation
		rev, _ := number(o.Revision)
		commit, _ := number(o.CommitID)
		if !nok || n <= id || !o.valid() || commit < lastCommit || (ev.Type != "bar.observed" && ev.Type != "bar.revised") ||
			(ev.Type == "bar.observed") != (rev == 1) {
			return Update{}, ErrInvalid
		}
		id, lastCommit = n, commit
		at := o.Bar.OpenAt
		if at < prior.Interval.Start || at >= prior.Interval.End {
			continue
		}
		if before, exists := rows[at]; !validObservationSuccessor(before, exists, o) {
			return Update{}, ErrInvalid
		}
		rows[at] = clone(o)
		changed = true
		if len(rows) > c.maxBars {
			return Update{}, ErrLimit
		}
	}
	if next.event != id {
		return Update{}, ErrInvalid
	}
	out := Checkpoint{Dataset: prior.Dataset, Interval: prior.Interval, Cursor: p.Cursor, Bars: make([]Observation, 0, len(rows))}
	for _, o := range rows {
		out.Bars = append(out.Bars, o)
	}
	sort.Slice(out.Bars, func(i, j int) bool { return out.Bars[i].Bar.OpenAt < out.Bars[j].Bar.OpenAt })
	return Update{Checkpoint: out, More: p.More, Invalidate: changed}, nil
}

// Shared per-row transition for ordinary and rolling revisions. Caller
// has already validated the event's observation shape.
func validObservationSuccessor(before Observation, exists bool, o Observation) bool {
	rev, _ := number(o.Revision)
	if !exists {
		return rev == 1
	}
	r, _ := number(before.Revision)
	commit, _ := number(o.CommitID)
	b, _ := number(before.CommitID)
	return rev > r && rev-r == 1 && commit >= b && o.ReceivedAt >= before.ReceivedAt && preservesFinality(before, o) && (commit != b || o.ReceivedAt > before.ReceivedAt)
}
