package v3feed

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type PermissionPackage struct {
	Key         string `json:"key"`
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
	StartAt     string `json:"start_at,omitempty"`
	EndAt       string `json:"end_at,omitempty"`
}
type PermissionMarket struct {
	Key      string              `json:"key"`
	Packages []PermissionPackage `json:"packages,omitempty"`
	Warning  string              `json:"warning,omitempty"`
}
type PermissionRate struct {
	Command uint32 `json:"command"`
	Limit   int32  `json:"limit"`
	Burst   int32  `json:"burst"`
}
type PermissionProfile struct {
	State                    string              `json:"state"`
	Source                   string              `json:"source"`
	ObservedAt               string              `json:"observed_at,omitempty"`
	QuoteLevel               string              `json:"quote_level,omitempty"`
	SubscribeLimit           *int32              `json:"subscribe_limit,omitempty"`
	HistoryCandlestickLimit  *int32              `json:"history_candlestick_limit,omitempty"`
	Packages                 []PermissionPackage `json:"packages"`
	Markets                  []PermissionMarket  `json:"markets"`
	RateLimits               []PermissionRate    `json:"rate_limits,omitempty"`
	RawProfileAvailable      bool                `json:"raw_profile_available"`
	RefreshSupported         bool                `json:"refresh_supported"`
	PackageValidityAvailable bool                `json:"package_validity_available"`
	MarketDataVerified       bool                `json:"market_data_verified"`
	ProviderRequestPerformed bool                `json:"provider_request_performed"`
}
type PermissionReport struct {
	Status      string            `json:"status"`
	Permissions PermissionProfile `json:"permissions"`
}

// Local owner-only cached diagnostic. Never refreshes provider permissions,
// never joins ordinary chart startup, and never sends a LAN credential.
func (c *Client) Permissions(ctx context.Context) (PermissionReport, error) {
	var v PermissionReport
	if c == nil || c.ReadOnlyRemote() {
		return v, ErrInvalid
	}
	if e := c.get(ctx, "/health", url.Values{"permissions": {"1"}}, &v); e != nil {
		return PermissionReport{}, e
	}
	return validatePermissionReport(v, false)
}

func validatePermissionReport(v PermissionReport, refreshed bool) (PermissionReport, error) {
	p := v.Permissions
	if p.Packages == nil || p.Markets == nil || p.ProviderRequestPerformed != refreshed || p.MarketDataVerified {
		return PermissionReport{}, ErrInvalid
	}
	if refreshed && (v.Status != "running" || p.State != "profile_reported" || p.Source != "sdk_raw_profile" || !p.RawProfileAvailable || !p.RefreshSupported) {
		return PermissionReport{}, ErrInvalid
	}
	switch p.State {
	case "auth_required":
		if v.Status != "auth_required" || p.Source != "none" || p.RawProfileAvailable || p.RefreshSupported {
			return PermissionReport{}, ErrInvalid
		}
	case "unknown", "profile_reported":
		if v.Status != "running" || (p.Source != "none" && p.Source != "sdk_startup_profile" && p.Source != "sdk_raw_profile") {
			return PermissionReport{}, ErrInvalid
		}
		if p.RawProfileAvailable != (p.Source == "sdk_raw_profile") {
			return PermissionReport{}, ErrInvalid
		}
		if p.State == "profile_reported" {
			if p.Source == "none" {
				return PermissionReport{}, ErrInvalid
			}
			if _, e := time.Parse(time.RFC3339Nano, p.ObservedAt); e != nil {
				return PermissionReport{}, ErrInvalid
			}
		}
	default:
		return PermissionReport{}, ErrInvalid
	}
	return v, nil
}

// Explicit local-only provider profile refresh. The Hub owns its 60-second
// budget and 10-second timeout. Never retry or substitute a cached read.
func (c *Client) RefreshPermissions(ctx context.Context) (PermissionReport, error) {
	var v PermissionReport
	if c == nil || c.ReadOnlyRemote() {
		return v, ErrInvalid
	}
	req, e := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/v3/permissions/refresh", nil)
	if e != nil {
		return v, ErrInvalid
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	client := *c.http
	client.Timeout = 12 * time.Second
	resp, e := client.Do(req)
	if e != nil {
		return v, e
	}
	defer resp.Body.Close()
	if resp.StatusCode == 429 {
		return v, ErrLimit
	}
	if resp.StatusCode != 200 {
		return v, ErrInvalid
	}
	b, e := io.ReadAll(io.LimitReader(resp.Body, 262145))
	if e != nil || len(b) > 262144 || !decodeWire(b, &v) {
		return PermissionReport{}, ErrInvalid
	}
	if e = ctx.Err(); e != nil {
		return PermissionReport{}, e
	}
	return validatePermissionReport(v, true)
}

type PermissionProbeReport struct {
	Symbol            string `json:"symbol"`
	State             string `json:"state"`
	ObservedAt        string `json:"observed_at"`
	QuoteEventAt      int64  `json:"quote_event_at,omitempty"`
	ProviderAttempted bool   `json:"provider_attempted"`
	RealtimeVerified  bool   `json:"realtime_verified"`
}

// Explicit local POST, no automatic retry. Only the caller-selected symbol
// may be checked; no symbol list, subscription or price output.
func (c *Client) ProbePermission(ctx context.Context, symbol string) (PermissionProbeReport, error) {
	var v PermissionProbeReport
	if c == nil || c.ReadOnlyRemote() || !symbolPattern.MatchString(symbol) {
		return v, ErrInvalid
	}
	req, e := http.NewRequestWithContext(ctx, "POST", c.base+"/v3/permissions/probe?"+url.Values{"symbol": {symbol}}.Encode(), strings.NewReader(""))
	if e != nil {
		return v, ErrInvalid
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	resp, e := c.http.Do(req)
	if e != nil {
		return v, e
	}
	defer resp.Body.Close()
	if resp.StatusCode == 429 {
		return v, ErrLimit
	}
	if resp.StatusCode != 200 {
		return v, ErrInvalid
	}
	b, e := io.ReadAll(io.LimitReader(resp.Body, 16385))
	if e != nil || len(b) > 16384 || !decodeWire(b, &v) {
		return PermissionProbeReport{}, ErrInvalid
	}
	return validatePermissionProbe(ctx, symbol, v)
}
func validatePermissionProbe(ctx context.Context, symbol string, v PermissionProbeReport) (PermissionProbeReport, error) {
	if v.Symbol != symbol || !v.ProviderAttempted || v.RealtimeVerified {
		return PermissionProbeReport{}, ErrInvalid
	}
	if _, e := time.Parse(time.RFC3339Nano, v.ObservedAt); e != nil {
		return PermissionProbeReport{}, ErrInvalid
	}
	switch v.State {
	case "quote_access_observed":
		if v.QuoteEventAt <= 0 {
			return PermissionProbeReport{}, ErrInvalid
		}
	case "permission_denied", "symbol_not_found", "unknown":
		if v.QuoteEventAt != 0 {
			return PermissionProbeReport{}, ErrInvalid
		}
	default:
		return PermissionProbeReport{}, ErrInvalid
	}
	return v, ctx.Err()
}
