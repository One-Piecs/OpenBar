package market

import "context"

// ChartFeed is an optional capability for providers that replace the whole
// chart seed on a source transition and offer independently verified history.
// The original Feed contract and ordinary providers need no changes.
type ChartFeed interface {
	Feed
	UseVendorOHLCV(symbol, interval string) bool
	ChartVendorOHLCV() bool
	WithChartVendorOHLCV(bool) ChartFeed
	WithChartLowPriority(bool) ChartFeed
	ChartAdjustment(symbol, interval string) string
	WithChartAdjustment(string) ChartFeed
	ChartSeed(context.Context, string, string) ([]Bar, ChartSource, error)
	ChartSeedWithStatus(context.Context, string, string, ...func(string)) ([]Bar, ChartSource, bool, error)
	ChartKlinesAt(context.Context, string, string, int64, int, ChartSource) ([]Bar, error)
	StreamChart(context.Context, string, string, ChartSource, ChartStreamHooks) error
	FreshChartSeed(context.Context, string, string, int) ([]Bar, error)
	FreshKlines(context.Context, string, string, int) ([]Bar, error)
	FreshKlinesTo(context.Context, string, string, int64) ([]Bar, error)
}

// RecoveringQuoteFeed distinguishes live ticks from recovery snapshots.
type RecoveringQuoteFeed interface {
	Feed
	WatchWithRecovery(context.Context, []string, func(Ticker), func(Ticker)) error
	FreshQuotes(context.Context, []string) ([]Ticker, error)
}

var (
	_ ChartFeed = Longbridge{}
	_ RecoveringQuoteFeed = Longbridge{}
)

func (h Longbridge) ChartVendorOHLCV() bool { return h.VendorOHLCV }

// Return chart/request-local copies: never modify a shared quote feed.
func (h Longbridge) WithChartVendorOHLCV(v bool) ChartFeed {
	h.VendorOHLCV = v
	return h
}

func (h Longbridge) WithChartLowPriority(v bool) ChartFeed {
	h.LowPriority = v
	return h
}

// ChartAdjustment exposes the existing analysis basis for routed charts.
// Keep the previous US intraday default even for an unconfigured adapter.
func (h Longbridge) ChartAdjustment(symbol, interval string) string {
	if h.rawAShareChart(symbol, interval) {
		return "none"
	}
	if h.Adjust != "" {
		return h.Adjust
	}
	if IsUSStock(symbol) {
		if iv, ok := ParseInterval(interval); ok && iv.Intraday() {
			return "none"
		}
	}
	return "forward"
}

func (h Longbridge) WithChartAdjustment(adjust string) ChartFeed {
	h.Adjust = adjust
	return h
}

// PinnedHistory retains the Feed contract without permitting silent source
// fallback in historical requests. Other methods retain the provider policy.
type PinnedHistory struct {
	ChartFeed
	Source ChartSource
	Endpoint *ChartEndpointScope
}

func (h PinnedHistory) Klines(ctx context.Context, symbol, interval string, end int64, limit int) ([]Bar, error) {
	return h.ChartKlinesAt(h.Endpoint.Context(ctx), symbol, interval, end, limit, h.Source)
}

var _ Feed = PinnedHistory{}
