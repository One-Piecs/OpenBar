// v3preflight checks an explicitly selected local Hub without opening a UI,
// starting an owner, acquiring market data or changing OpenBar defaults.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"candle/market/v3feed"
)

func main() {
	if len(os.Args)!=1 {
		fmt.Fprintln(os.Stderr,"usage: v3preflight (configure OPENBAR_V3_HUB_URL and LB_HUB_TOKEN in environment)")
		os.Exit(2)
	}
	base:=os.Getenv("OPENBAR_V3_HUB_URL")
	if base==""{base="http://127.0.0.1:44131"}
	c,e:=v3feed.New(base,os.Getenv("LB_HUB_TOKEN"),10000)
	if e!=nil {fmt.Fprintln(os.Stderr,"invalid V3 loopback configuration");os.Exit(1)}
	defer c.Close()
	ctx,cancel:=context.WithTimeout(context.Background(),6*time.Second)
	defer cancel()
	v,e:=c.ProbeCapabilities(ctx)
	if e!=nil {fmt.Fprintln(os.Stderr,e);os.Exit(1)}
	chartErr:=v.RequireChartCapabilities(os.Getenv("OPENBAR_V3_REVISION_TRANSPORT")=="ws")
	if chartErr==nil {
		history,err:=c.Capabilities(ctx)
		if err!=nil || !history.Factors || !history.ExplicitSync || !history.SyncScopeGuard || !history.LocalQuota {
			chartErr=fmt.Errorf("V3 history capability contract incompatible")
		}
	}
	out:=struct {
		Capabilities v3feed.DeploymentCapabilities `json:"capabilities"`
		ChartTransportCompatible bool `json:"chart_transport_compatible"`
		ProviderChecked bool `json:"provider_checked"`
		DataReady bool `json:"data_ready"`
	}{v,chartErr==nil,false,false}
	if e=json.NewEncoder(os.Stdout).Encode(out);e!=nil{os.Exit(1)}
	if chartErr!=nil{fmt.Fprintln(os.Stderr,chartErr);os.Exit(1)}
}
