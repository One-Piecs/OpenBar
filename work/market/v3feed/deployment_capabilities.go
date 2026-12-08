package v3feed

import (
	"context"
	"errors"
	"fmt"
	"net/url"
)

var ErrCapabilities = errors.New("V3 deployment capability contract incompatible")

// Pointer fields distinguish an explicitly false/zero claim from a missing
// claim. Capability flags are not provider entitlements or data authority.
type DeploymentCapabilities struct {
	Contract string `json:"contract"`
	APIMajor int `json:"api_major"`
	Channel string `json:"channel"`
	Mode string `json:"mode"`
	Persistence *bool `json:"persistence"`
	SchemaVersion *int `json:"schema_version"`
	HistoryBasis *string `json:"history_basis"`
	RevisionProtocol *string `json:"revision_protocol"`
	Routes []string `json:"routes"`
	MinuteMaxDays *int `json:"minute_max_days"`
	NativeMaxDays *int `json:"native_max_days"`
	V2DropIn *bool `json:"v2_drop_in"`
	ProviderPermissionsVerified *bool `json:"provider_permissions_verified"`
	CoverageCertified *bool `json:"coverage_certified"`
	ConfirmedBarsCertified *bool `json:"confirmed_bars_certified"`
	ProductionReady *bool `json:"production_ready"`
	AutomaticFallback *bool `json:"automatic_fallback"`
}

func falseClaim(v *bool) bool { return v != nil && !*v }

func (v DeploymentCapabilities) has(route string) bool {
	for _, r := range v.Routes {
		if r == route { return true }
	}
	return false
}

// ProbeCapabilities performs one authenticated loopback GET, with existing
// transport limits and no redirects, fallback, provider queries or retries.
// Older alpha endpoints and offline cache servers are not this contract.
func (c *Client) ProbeCapabilities(ctx context.Context) (DeploymentCapabilities,error) {
	var v DeploymentCapabilities
	if err := c.get(ctx,"/v3/deployment-capabilities",url.Values{},&v); err != nil {
		return DeploymentCapabilities{},fmt.Errorf("%w: capability request failed",ErrCapabilities)
	}
	if v.Contract!="lbh.capabilities.v1" || v.APIMajor!=3 || v.Channel!="alpha" || v.Mode!="live" ||
		v.MinuteMaxDays==nil || v.NativeMaxDays==nil || v.Persistence==nil || v.SchemaVersion==nil || v.HistoryBasis==nil || v.RevisionProtocol==nil ||
		!falseClaim(v.V2DropIn) || !falseClaim(v.ProviderPermissionsVerified) || !falseClaim(v.CoverageCertified) ||
		!falseClaim(v.ConfirmedBarsCertified) || !falseClaim(v.ProductionReady) || !falseClaim(v.AutomaticFallback) ||
		len(v.Routes)==0 || len(v.Routes)>64 {
		return DeploymentCapabilities{},ErrCapabilities
	}
	seen := make(map[string]bool)
	for _, r := range v.Routes {
		if r=="" || len(r)>64 || seen[r] { return DeploymentCapabilities{},ErrCapabilities }
		seen[r]=true
	}
	if !v.has("quote") || !v.has("quote_sse") { return DeploymentCapabilities{},ErrCapabilities }
	if *v.Persistence {
		if *v.MinuteMaxDays!=31 || *v.NativeMaxDays!=730 || *v.SchemaVersion!=6 || *v.HistoryBasis!="date-v1" || *v.RevisionProtocol!="lbh.revisions.v1" ||
			!v.has("pinned_snapshot") || v.has("provider_kline") {
			return DeploymentCapabilities{},ErrCapabilities
		}
	} else if *v.MinuteMaxDays!=0 || *v.NativeMaxDays!=0 || *v.SchemaVersion!=0 || *v.HistoryBasis!="" || *v.RevisionProtocol!="" ||
		!v.has("provider_kline") || v.has("pinned_snapshot") || v.has("registered_factors") {
		return DeploymentCapabilities{},ErrCapabilities
	}
	return v,nil
}

// RequireChartCapabilities is deliberately stricter than raw-cache admission:
// the chart's forward projection requires an explicitly advertised registered
// factor route. No raw substitution or fallback to V2 is permitted.
// This is explicit deployment preflight, not ordinary chart admission.
func (v DeploymentCapabilities) RequireChartCapabilities(websocket bool) error {
	if v.Persistence==nil || !*v.Persistence || !v.has("pinned_snapshot") {
		return fmt.Errorf("%w: persistent pinned snapshots unavailable",ErrCapabilities)
	}
	if v.MinuteMaxDays==nil || v.NativeMaxDays==nil || *v.MinuteMaxDays!=31 || *v.NativeMaxDays!=730 || !v.has("registered_factors") {
		return fmt.Errorf("%w: registered forward factors unavailable",ErrCapabilities)
	}
	route:="revision_poll"
	if websocket { route="revision_ws" }
	if !v.has(route) {
		return fmt.Errorf("%w: required revision transport unavailable",ErrCapabilities)
	}
	return nil
}
