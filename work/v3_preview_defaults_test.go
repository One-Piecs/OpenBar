package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"candle/market/v3feed"
)

func TestV3PreviewOmittedParameters(t *testing.T){
	d,i,rows,r:=nativeV3Fixture(t)
	key,_:=json.Marshal(d)
	cursor:="e1."+strings.Repeat("a",32)+"."+v3TestDigest(key)+".60"
	var calls atomic.Int32
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,q *http.Request){
		calls.Add(1)
		if q.URL.Path!="/v3/snapshot"||q.URL.Query().Get("from")!="60000"||q.URL.Query().Get("to")!="3660000"||q.URL.Query().Get("symbol")!=d.Symbol{t.Error("wrong derived query",q.URL)}
		_ = json.NewEncoder(w).Encode(map[string]any{"dataset":d,"cursor":"s1"+cursor[2:]+".60","event_cursor":cursor,"bars":rows})
	}))
	defer srv.Close()
	raw,pin:=v3TestFactors(t,r)
	path:=filepath.Join(t.TempDir(),"factors.json")
	if e:=os.WriteFile(path,raw,0600);e!=nil{t.Fatal(e)}
	t.Setenv("OPENBAR_V3_FACTOR_FILE",path)
	t.Setenv("OPENBAR_V3_FACTOR_SHA256",pin)
	args:=[]string{"-hub",srv.URL,"-allow-persist","-checkpoint-dir",t.TempDir(),"-from-ms","","-to-ms","","-scope",""}
	var out,stderr bytes.Buffer
	run:=func(a []string)error{return runV3ResearchPreview(context.Background(),a,"synthetic-token-123",&out,&stderr)}
	for _,extra:=range [][]string{{"-from-ms","bad"},{"-scope","other"},{"-symbol","MSFT.US"},{"-to-ms","3660001"},{"-factor-sha256",strings.Repeat("0",64)}}{
		if e:=run(append(append([]string{},args...),extra...));e==nil||calls.Load()!=0||out.Len()!=0{t.Fatal(extra,e)}
	}
	if e:=run(args);e!=nil{t.Fatal(e,stderr.String())}
	var report v3NativeReport
	if e:=json.Unmarshal(out.Bytes(),&report);e!=nil||report.Interval!=i||report.Dataset.Scope!=d.Scope||report.Dataset.Symbol!=d.Symbol||calls.Load()!=1{t.Fatal(report,e)}
}
func TestV3DerivedCheckpointPath(t *testing.T){
	root:=t.TempDir()
	t.Setenv("XDG_CONFIG_HOME",root)
	t.Setenv("HOME",root)
	t.Setenv("AppData",root)
	d,i,_,_:=nativeV3Fixture(t)
	a,e:=defaultV3CheckpointDir(d,i)
	if e!=nil{t.Fatal(e)}
	b,e:=defaultV3CheckpointDir(d,i)
	if e!=nil||a!=b{t.Fatal(a,b,e)}
	d.Scope="other"
	b,e=defaultV3CheckpointDir(d,i)
	if e!=nil||a==b{t.Fatal(a,b,e)}
	c,e:=defaultV3CheckpointDir(d,v3feed.Interval{Start:i.Start+1,End:i.End})
	if e!=nil||c==b{t.Fatal(b,c,e)}
}
