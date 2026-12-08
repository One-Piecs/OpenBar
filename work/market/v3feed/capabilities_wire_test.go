package v3feed

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

// The producer is the actual Hub live wrapper, pinned in the Linux workflow.
// Only the actual mounted registry case may admit forward chart transport.
func TestPinnedDeploymentCapabilities(t *testing.T) {
	path:=os.Getenv("HUB_SYNTHETIC_CAPABILITIES_OUT")
	if path==""{t.Skip("explicit Hub transcript not provided")}
	data,e:=os.ReadFile(path);if e!=nil{t.Fatal(e)}
	var responses map[string]json.RawMessage
	if e=json.Unmarshal(data,&responses);e!=nil{t.Fatal(e)}
	if len(responses)!=4{t.Fatal("unexpected producer modes")}
	for _,mode:=range []string{"live","persistent","registered"}{
		raw:=responses[mode]
		if len(raw)==0{t.Fatal("missing mode")}
		s:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
			if (r.URL.Path!="/v3/deployment-capabilities" && r.URL.Path!="/v3/capabilities")||r.Header.Get("Authorization")!="Bearer synthetic-token-123"{t.Error("unexpected request");w.WriteHeader(401);return}
			if r.URL.Path=="/v3/capabilities" { if mode!="registered" {w.WriteHeader(404);return}; _,_=w.Write(responses["history"]);return }
			_,_=w.Write(raw)
		}))
		c,e:=New(s.URL,"synthetic-token-123",100)
		if e!=nil{s.Close();t.Fatal(e)}
		v,e:=c.ProbeCapabilities(context.Background())
		if e!=nil || *v.Persistence!=(mode!="live"){c.Close();s.Close();t.Fatal(v,e)}
		for _,ws:=range []bool{false,true}{if (v.RequireChartCapabilities(ws)==nil)!=(mode=="registered"){t.Fatal("incorrect chart admission",mode)}}
		if mode=="registered" { h,err:=c.Capabilities(context.Background());if err!=nil||!h.Factors||!h.ExplicitSync||!h.LocalQuota||!h.SyncScopeGuard{t.Fatal(h,err)} }
		c.Close();s.Close()
	}
}
