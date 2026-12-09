package v3feed

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"
)

// The source's current provider adapter supports regular native 1m/1d
// acquisition. The broader chart cache contract is not a fill entitlement.
type SyncResult struct {
	Dataset           Dataset    `json:"dataset"`
	Pages             int        `json:"pages"`
	Missing           []Interval `json:"unverified_ranges"`
	Complete          bool       `json:"coverage_complete"`
	Error             string     `json:"error,omitempty"`
	RefreshPending    []Interval `json:"refresh_pending_ranges"`
	Joined            bool       `json:"joined,omitempty"`
	RetryAfterSeconds int64      `json:"retry_after_seconds,omitempty"`
}
type syncRequest struct {
	Symbol     string `json:"symbol"`
	Period     string `json:"period"`
	Session    string `json:"session"`
	Adjustment string `json:"adjustment"`
	From       int64  `json:"from"`
	To         int64  `json:"to"`
	MaxAge     int64  `json:"max_age_seconds"`
	Priority   string `json:"priority"`
}

func syncScopeValid(s string) bool {
	if len(s) == 0 || len(s) > 128 {
		return false
	}
	for _, c := range s {
		if c < 33 || c > 126 {
			return false
		}
	}
	return true
}
func syncRangesValid(r []Interval, want Interval) bool {
	if len(r) > 10000 {
		return false
	}
	prev := want.Start
	for _, v := range r {
		if v.Start < prev || v.End <= v.Start || v.End > want.End {
			return false
		}
		prev = v.End
	}
	return true
}

// Sync is a one-shot, explicitly invoked mutation; no retry/fallback and no
// automatic chart integration. The Hub owns durable history quotas. Raw
// acquisition is intentionally independent of factor availability.
func (c *Client) Sync(ctx context.Context, d Dataset, i Interval, age int64, priority string) (SyncResult, error) {
	if c == nil || c.ReadOnlyRemote() {
		return SyncResult{}, ErrInvalid
	}
	if !validSyncRequest(d, i, age, priority) {
		return SyncResult{}, ErrInvalid
	}
	caps, e := c.Capabilities(ctx)
	if e != nil {
		return SyncResult{}, e
	}
	if !caps.ExplicitSync || !caps.LocalQuota || !caps.SyncScopeGuard {
		return SyncResult{}, fmt.Errorf("V3 sync requires explicit sync, local quota and scope guard")
	}
	raw, e := json.Marshal(syncRequest{d.Symbol, d.Period, d.Session, d.Adjustment, i.Start, i.End, age, priority})
	if e != nil {
		return SyncResult{}, e
	}
	ctx, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()
	req, e := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/v3/sync", bytes.NewReader(raw))
	if e != nil {
		return SyncResult{}, e
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Hub-Expected-Scope", d.Scope)
	h := *c.http
	h.Timeout = 35 * time.Second
	resp, e := h.Do(req)
	if e != nil {
		return SyncResult{}, e
	}
	defer resp.Body.Close()
	raw, e = io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if e != nil {
		return SyncResult{}, e
	}
	if len(raw) > maxBody {
		return SyncResult{}, ErrLimit
	}
	var v SyncResult
	// Only structured results for an admitted request are accepted. A
	// precondition rejection has no dataset/result and stays an HTTP error.
	if !decodeWire(raw, &v) || !validSyncReceipt(v, d, i) || v.RetryAfterSeconds != 0 {
		return SyncResult{}, fmt.Errorf("invalid V3 sync response (HTTP %d): %w", resp.StatusCode, ErrInvalid)
	}
	switch resp.StatusCode {
	case 200:
		if v.Error != "" && v.Error != "page_budget_exhausted" {
			return SyncResult{}, ErrInvalid
		}
	case 429:
		switch v.Error {
		case "rate_limited":
			n, e := strconv.ParseInt(resp.Header.Get("Retry-After"), 10, 64)
			if e != nil || n < 1 || n > 86400 {
				return SyncResult{}, ErrInvalid
			}
			v.RetryAfterSeconds = n
		case "symbol_budget_exhausted", "busy":
		default:
			return SyncResult{}, ErrInvalid
		}
	case 400, 501, 504, 502:
		want := map[int]string{400: "invalid_request", 501: "unsupported", 504: "sync_cancelled", 502: "sync_failed"}
		if v.Error != want[resp.StatusCode] {
			return SyncResult{}, ErrInvalid
		}
	default:
		return SyncResult{}, ErrInvalid
	}
	if e = ctx.Err(); e != nil {
		return SyncResult{}, e
	}
	// Pages may already be committed on errors. Preserve the receipt; do not
	// equate a successful POST with verified coverage.
	if v.Error != "" {
		return v, fmt.Errorf("V3 sync: %s", v.Error)
	}
	return v, nil
}

func validSyncRequest(d Dataset, i Interval, age int64, priority string) bool {
	return validSyncPlanRequest(d, i, age) && syncScopeValid(d.Scope) && (priority == "interactive" || priority == "prefetch")
}
func validSyncReceipt(v SyncResult, d Dataset, i Interval) bool {
	return v.Dataset == d && v.Pages >= 0 && v.Pages <= 1000 && syncRangesValid(v.Missing, i) && syncRangesValid(v.RefreshPending, i) && (!v.Complete || (v.Error == "" && len(v.Missing) == 0))
}
