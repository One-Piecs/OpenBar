package v3feed

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// FetchFactorRecord trusts the explicitly configured local Hub owner.
// The response digest pins exact bytes, not independent factor authority.
// The returned record is selected once; callers must not infer freshness
// or automatically substitute a different record during an existing session.
func (c *Client) FetchFactorRecord(ctx context.Context, symbol string) ([]byte, string, error) {
	if !IsResearchSymbol(symbol) {
		return nil, "", ErrInvalid
	}
	return c.FetchFactorRecordForPeriod(ctx, symbol, "1m")
}

// FetchFactorRecordForPeriod requires the response's raw period to match.
// Omit the minute query parameter for backward-compatible research clients.
func (c *Client) FetchFactorRecordForPeriod(ctx context.Context, symbol, period string) ([]byte, string, error) {
	return c.FetchFactorRecordForSession(ctx, symbol, period, "regular")
}

func (c *Client) FetchFactorRecordForSession(ctx context.Context, symbol, period, session string) ([]byte, string, error) {
	if !validFactorRequest(symbol, period, session) {
		return nil, "", ErrInvalid
	}
	q := url.Values{"symbol": {symbol}}
	if period != "1m" {
		q.Set("period", period)
	}
	if session != "regular" {
		q.Set("session", session)
	}
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/v3/factors?"+q.Encode(), nil)
	if e != nil {
		return nil, "", e
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	resp, e := c.http.Do(req)
	if e != nil {
		return nil, "", e
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 200:
	case 404:
		return nil, "", fmt.Errorf("Hub has no registered factor record for the requested dataset (HTTP 404): %w", ErrFactors)
	case 501:
		return nil, "", fmt.Errorf("Hub factor service disabled; configure LB_HUB_FACTOR_SOURCE or supply a pinned local record: %w", ErrFactors)
	default:
		return nil, "", fmt.Errorf("Hub factor lookup HTTP status %d: %w", resp.StatusCode, ErrFactors)
	}
	raw, e := io.ReadAll(io.LimitReader(resp.Body, MaxFactorRecordBytes+1))
	if e != nil {
		return nil, "", e
	}
	pins := resp.Header.Values("X-Factor-SHA256")
	if len(pins) != 1 {
		return nil, "", ErrFactors
	}
	return validateFactorReceipt(ctx, symbol, period, session, raw, pins[0])
}
func validFactorRequest(symbol, period, session string) bool {
	return symbolPattern.MatchString(symbol) && (period == "1m" || period == "1d" || longPeriod(period)) && validSession(symbol, period, session)
}
func validateFactorReceipt(ctx context.Context, symbol, period, session string, raw []byte, pin string) ([]byte, string, error) {
	r, e := readFactors(raw, pin)
	if e != nil || r.Factors.Raw.Symbol != symbol || r.Factors.Raw.Period != period || r.Factors.Raw.Session != session || r.RegisteredAt > time.Now().UnixMilli() {
		return nil, "", ErrFactors
	}
	if e = ctx.Err(); e != nil {
		return nil, "", e
	}
	return raw, pin, nil
}
