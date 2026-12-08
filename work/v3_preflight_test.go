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
)

func TestV3FactorPreflightNoMarketOrDisk(t *testing.T){
	t.Setenv("OPENBAR_V3_FACTOR_FILE","")
	t.Setenv("OPENBAR_V3_FACTOR_SHA256","")
	_,i,_,r:=nativeV3Fixture(t)
	raw,pin:=v3TestFactors(t,r)
	var calls atomic.Int32
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,q *http.Request){
		calls.Add(1)
		if q.URL.Path!="/v3/factors"{t.Error("unexpected market request");w.WriteHeader(500);return}
		w.Header().Set("X-Factor-SHA256",pin)
		_,_=w.Write(raw)
	}))
	defer srv.Close()
	dir:=filepath.Join(t.TempDir(),"not-created")
	var out,stderr bytes.Buffer
	e:=runV3ResearchPreview(context.Background(),[]string{"-check","-hub",srv.URL,"-symbol","AAPL.US","-checkpoint-dir",dir},"synthetic-token-123",&out,&stderr)
	if e!=nil||calls.Load()!=1{t.Fatal(e,stderr.String())}
	if _,e=os.Stat(dir);!os.IsNotExist(e){t.Fatal("checkpoint created",e)}
	var result struct{
		Mode string `json:"mode"`
		FactorSHA256 string `json:"factor_sha256"`
		MarketChecked bool `json:"market_checked"`
		Interval struct{Start int64 `json:"start_at"`;End int64 `json:"end_at"`} `json:"interval"`
	}
	if e=json.Unmarshal(out.Bytes(),&result);e!=nil||result.Mode!="factor_preflight_only"||result.FactorSHA256!=pin||result.MarketChecked||result.Interval.Start!=i.Start||result.Interval.End!=i.End||strings.Contains(out.String(),"synthetic-token-123"){t.Fatal(result,e)}
}
