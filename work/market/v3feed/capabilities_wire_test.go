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
// Both modes currently lack registered factors and must refuse chart admission.
func TestPinnedDeploymentCapabilities(t *testing.T) {
	path:=os.Getenv("HUB_SYNTHETIC_CAPABILITIES_OUT")
	if path==""{t.Skip("explicit Hub transcript not provided")}
	data,e:=os.ReadFile(path);if e!=nil{t.Fatal(e)}
	var responses map[string]json.RawMessage
	if e=json.Unmarshal(data,&responses);e!=nil{t.Fatal(e)}
	if len(responses)!=2{t.Fatal("unexpected producer modes")}
	for _,mode:=range []string{"live","persistent"}{
		raw:=responses[mode]
		if len(raw)==0{t.Fatal("missing mode")}
		s:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
			if r.URL.Path!="/v3/capabilities"||r.Header.Get("Authorization")!="Bearer synthetic-token-123"{t.Error("unexpected request");w.WriteHeader(401);return}
			_,_=w.Write(raw)
		}))
		c,e:=New(s.URL,"synthetic-token-123",100)
		if e!=nil{s.Close();t.Fatal(e)}
		v,e:=c.ProbeCapabilities(context.Background())
		c.Close();s.Close()
		if e!=nil || *v.Persistence!=(mode=="persistent"){t.Fatal(v,e)}
		if v.RequireChartCapabilities(false)==nil || v.RequireChartCapabilities(true)==nil{t.Fatal("factorless deployment admitted")}
	}
}
