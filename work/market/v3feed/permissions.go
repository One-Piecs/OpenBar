package v3feed

import(
	"context"
	"net/url"
	"time"
)

type PermissionPackage struct{
	Key string `json:"key"`
	Name string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
	StartAt string `json:"start_at,omitempty"`
	EndAt string `json:"end_at,omitempty"`
}
type PermissionMarket struct{
	Key string `json:"key"`
	Packages []PermissionPackage `json:"packages,omitempty"`
	Warning string `json:"warning,omitempty"`
}
type PermissionRate struct{
	Command uint32 `json:"command"`
	Limit int32 `json:"limit"`
	Burst int32 `json:"burst"`
}
type PermissionProfile struct{
	State string `json:"state"`
	Source string `json:"source"`
	ObservedAt string `json:"observed_at,omitempty"`
	QuoteLevel string `json:"quote_level,omitempty"`
	SubscribeLimit *int32 `json:"subscribe_limit,omitempty"`
	HistoryCandlestickLimit *int32 `json:"history_candlestick_limit,omitempty"`
	Packages []PermissionPackage `json:"packages"`
	Markets []PermissionMarket `json:"markets"`
	RateLimits []PermissionRate `json:"rate_limits,omitempty"`
	RawProfileAvailable bool `json:"raw_profile_available"`
	RefreshSupported bool `json:"refresh_supported"`
	PackageValidityAvailable bool `json:"package_validity_available"`
	MarketDataVerified bool `json:"market_data_verified"`
	ProviderRequestPerformed bool `json:"provider_request_performed"`
}
type PermissionReport struct{
	Status string `json:"status"`
	Permissions PermissionProfile `json:"permissions"`
}

// Local owner-only cached diagnostic. Never refreshes provider permissions,
// never joins ordinary chart startup, and never sends a LAN credential.
func(c *Client) Permissions(ctx context.Context)(PermissionReport,error){
	var v PermissionReport
	if c==nil||c.ReadOnlyRemote(){return v,ErrInvalid}
	if e:=c.get(ctx,"/health",url.Values{"permissions":{"1"}},&v);e!=nil{return PermissionReport{},e}
	p:=v.Permissions
	if p.Packages==nil||p.Markets==nil||p.ProviderRequestPerformed||p.MarketDataVerified{return PermissionReport{},ErrInvalid}
	switch p.State{
	case "auth_required":
		if v.Status!="auth_required"||p.Source!="none"||p.RawProfileAvailable||p.RefreshSupported{return PermissionReport{},ErrInvalid}
	case "unknown","profile_reported":
		if v.Status!="running"||(p.Source!="none"&&p.Source!="sdk_startup_profile"&&p.Source!="sdk_raw_profile"){return PermissionReport{},ErrInvalid}
		if p.RawProfileAvailable!=(p.Source=="sdk_raw_profile"){return PermissionReport{},ErrInvalid}
		if p.State=="profile_reported"{
			if p.Source=="none"{return PermissionReport{},ErrInvalid}
			if _,e:=time.Parse(time.RFC3339Nano,p.ObservedAt);e!=nil{return PermissionReport{},ErrInvalid}
		}
	default:return PermissionReport{},ErrInvalid
	}
	return v,nil
}
