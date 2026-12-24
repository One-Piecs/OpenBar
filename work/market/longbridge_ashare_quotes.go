package market

import (
	"context"
	"errors"
	"slices"
)

// Only a Longbridge quote fallback adds TDX ahead of Eastmoney's auto route.
// The copy keeps Hub-off, manual source selections and K-line routing separate.
func (h Longbridge) quoteFallback() Feed {
	if e, ok := h.Fallback.(Eastmoney); ok && e.hasTDX() && e.AShareSource.Normalized() == AShareAuto {
		e.hubQuoteTDXFirst = true
		return e
	}
	return h.Fallback
}

func (e Eastmoney) hubFallbackQuotes(ctx context.Context, ids []string) ([]Ticker, error) {
	var pending, other []string
	missing := make(map[string]bool, len(ids))
	for _, id := range ids {
		if missing[id] {
			continue
		}
		missing[id] = true
		if IsAShare(id) {
			pending = append(pending, id)
		} else {
			other = append(other, id)
		}
	}

	var out []Ticker
	accept := func(rows []Ticker) {
		for _, q := range rows {
			if missing[q.Symbol] {
				out = append(out, q)
				delete(missing, q.Symbol)
			}
		}
	}

	providers := []func(context.Context, []string) ([]Ticker, error){
		func(ctx context.Context, ids []string) ([]Ticker, error) {
			ctx, cancel := context.WithTimeout(ctx, tdxTimeout)
			defer cancel()
			return e.tdxQuotes(ctx, ids)
		},
		e.eastQuotes,
	}
	if _, base := e.tencent(); base != "" {
		providers = append(providers, e.tencentQuotes)
	}

	var failures error
	for _, provider := range providers {
		if len(pending) == 0 || ctx.Err() != nil {
			break
		}
		rows, err := provider(ctx, pending)
		accept(rows)
		failures = errors.Join(failures, err)
		pending = slices.DeleteFunc(pending, func(id string) bool { return !missing[id] })
	}
	if len(other) > 0 && ctx.Err() == nil {
		rows, err := e.Quotes(ctx, other)
		accept(rows)
		failures = errors.Join(failures, err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(out) > 0 {
		return out, nil
	}
	return nil, failures
}
