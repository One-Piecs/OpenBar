package v3feed

import "context"

// Configured capabilities are not a liveness or provider entitlement proof.
type Capabilities struct {
	Protocol int `json:"protocol"`
	Mode string `json:"mode"`
	Source string `json:"source"`
	Basis string `json:"basis"`
	Snapshot bool `json:"snapshot"`
	RevisionHTTP bool `json:"revision_http"`
	RevisionWS bool `json:"revision_ws"`
	Factors bool `json:"factors"`
	ExplicitSync bool `json:"explicit_sync"`
	SyncScopeGuard bool `json:"sync_scope_guard"`
	LocalQuota bool `json:"local_quota"`
	ProviderStatus string `json:"provider_status"`
	MinuteMaxDays int `json:"minute_max_days"`
	NativeMaxDays int `json:"native_max_days"`
	SyncMaxDays int `json:"sync_max_days"`
}

func (c *Client) Capabilities(ctx context.Context)(Capabilities,error){
	var v Capabilities
	if e:=c.get(ctx,"/v3/capabilities",nil,&v);e!=nil{return Capabilities{},e}
	if v.Protocol!=3||v.Source!="longbridge"||v.Basis!="date-v1"||
		!v.Snapshot||!v.RevisionHTTP||!v.RevisionWS||v.ProviderStatus!="unknown"||
		v.MinuteMaxDays!=31||v.NativeMaxDays!=730||v.SyncMaxDays!=31||
		(v.Mode!="cache_only"&&v.Mode!="explicit_sync")||
		(v.ExplicitSync!=(v.Mode=="explicit_sync")){return Capabilities{},ErrInvalid}
	return v,ctx.Err()
}
