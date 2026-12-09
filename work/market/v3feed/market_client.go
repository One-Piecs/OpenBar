package v3feed

import "context"

// ChartClient is the transport-neutral cache and explicit synchronization
// contract. Close releases a client lease, not necessarily the provider.
type ChartClient interface {
	Load(context.Context, Dataset, Interval) (Checkpoint, error)
	LoadRawMinute(context.Context, Dataset, Interval) (Checkpoint, error)
	Poll(context.Context, Checkpoint) (Update, error)
	DrainRevisions(context.Context, Checkpoint, int) (Update, error)
	RollRawMinute(context.Context, Checkpoint, Interval) (Checkpoint, error)
	RecoverRawMinute(context.Context, Checkpoint, Interval, error) (Checkpoint, error)
	FetchFactorRecordForSession(context.Context, string, string, string) ([]byte, string, error)
	PlanSync(context.Context, Dataset, Interval, int64) (SyncPlan, error)
	Sync(context.Context, Dataset, Interval, int64, string) (SyncResult, error)
	FetchProvisional(context.Context, *ProvisionalState, Dataset) error
	ReadOnlyRemote() bool
	Close()
}

// MarketDataClient adds display-only quote and explicit permission operations.
// No transport-specific wire diagnostics or research-store mutation here.
type MarketDataClient interface {
	ChartClient
	FetchQuotes(context.Context, []string) ([]Quote, error)
	WatchQuotes(context.Context, []string, func(Quote)) error
	Permissions(context.Context) (PermissionReport, error)
	RefreshPermissions(context.Context) (PermissionReport, error)
	ProbePermission(context.Context, string) (PermissionProbeReport, error)
}

var _ MarketDataClient = (*Client)(nil)

func (c *Client) DrainRevisions(ctx context.Context, p Checkpoint, maxPages int) (Update, error) {
	return c.DrainRevisionWS(ctx, p, maxPages)
}
func (c *Client) WatchQuotes(ctx context.Context, symbols []string, fn func(Quote)) error {
	if len(symbols) == 1 {
		return c.WatchQuoteSSE(ctx, symbols[0], fn)
	}
	return c.WatchQuotesSSE(ctx, symbols, fn)
}
