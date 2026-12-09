package v3feed

import (
	"context"
	"net/url"
	"strconv"
	"time"
)

// Plan is a current local coverage sample, not a pinned snapshot, proof
// of missing trading bars, provider quota reservation or entitlement.
type SyncPlan struct {
	Dataset        Dataset    `json:"dataset"`
	Interval       Interval   `json:"interval"`
	AsOf           int64      `json:"as_of"`
	MaxAgeSeconds  int64      `json:"max_age_seconds"`
	Unverified     []Interval `json:"unverified_ranges"`
	RefreshPending []Interval `json:"refresh_pending_ranges"`
	Complete       bool       `json:"coverage_complete"`
}

func (c *Client) PlanSync(ctx context.Context, d Dataset, i Interval, age int64) (SyncPlan, error) {
	if !validSyncPlanRequest(d, i, age) {
		return SyncPlan{}, ErrInvalid
	}
	q := url.Values{"symbol": {d.Symbol}, "period": {d.Period}, "session": {d.Session}, "adjustment": {d.Adjustment},
		"from": {strconv.FormatInt(i.Start, 10)}, "to": {strconv.FormatInt(i.End, 10)}, "max_age_seconds": {strconv.FormatInt(age, 10)}}
	var v SyncPlan
	if e := c.get(ctx, "/v3/sync-plan", q, &v); e != nil {
		return SyncPlan{}, e
	}
	return validateSyncPlan(ctx, d, i, age, v)
}
func validSyncPlanRequest(d Dataset, i Interval, age int64) bool {
	return d.valid() && d.Basis == "date-v1" && d.Session == "regular" && (d.Period == "1m" || d.Period == "1d") && i.valid() && i.End <= time.Now().UnixMilli() && age >= 0 && age <= 86400
}
func validateSyncPlan(ctx context.Context, d Dataset, i Interval, age int64, v SyncPlan) (SyncPlan, error) {
	now := time.Now().UnixMilli()
	if v.Dataset != d || v.Interval != i || v.MaxAgeSeconds != age || v.AsOf < i.End ||
		v.AsOf > now+5000 || now-v.AsOf > 30000 || v.Unverified == nil || v.RefreshPending == nil ||
		v.Complete != (len(v.Unverified) == 0) || !syncRangesValid(v.Unverified, i) || !syncRangesValid(v.RefreshPending, i) {
		return SyncPlan{}, ErrInvalid
	}
	// Refresh work must be a subset of the unverified complement.
	at := 0
	for _, r := range v.RefreshPending {
		for at < len(v.Unverified) && v.Unverified[at].End <= r.Start {
			at++
		}
		if at == len(v.Unverified) || v.Unverified[at].Start > r.Start || v.Unverified[at].End < r.End {
			return SyncPlan{}, ErrInvalid
		}
	}
	return v, ctx.Err()
}
