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

func TestV3ResearchPreviewExplicitEntry(t *testing.T){
	d,_,rows,r:=nativeV3Fixture(t)
	key,_:=json.Marshal(d)
	cursor:="e1."+strings.Repeat("a",32)+"."+v3TestDigest(key)+".60"
	var requests atomic.Int32
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,q *http.Request){
		if q.Header.Get("Authorization")!="Bearer synthetic-token-123"{t.Error("missing auth")}
		switch requests.Add(1){
		case 1:
			if q.URL.Path!="/v3/snapshot"{t.Error("wrong snapshot route")}
			_ = json.NewEncoder(w).Encode(map[string]any{"dataset":d,"cursor":"s1"+cursor[2:]+".60","event_cursor":cursor,"bars":rows})
		case 2:
			if q.URL.Path!="/v3/revisions"||q.URL.Query().Get("cursor")!=cursor{t.Error("did not resume cursor")}
			_ = json.NewEncoder(w).Encode(map[string]any{"dataset":d,"cursor":cursor,"events":[]any{},"more":false})
		default:
			t.Error("unexpected network call")
			w.WriteHeader(500)
		}
	}))
	defer srv.Close()
	dir:=t.TempDir()
	raw,pin:=v3TestFactors(t,r)
	path:=filepath.Join(t.TempDir(),"factors.json")
	if e:=os.WriteFile(path,raw,0600);e!=nil{t.Fatal(e)}
	args:=[]string{"-hub",srv.URL,"-checkpoint-dir",dir,"-factor-record",path,"-factor-sha256",pin,
		"-symbol",d.Symbol,"-scope",d.Scope,"-from-ms","60000","-to-ms","3660000","-wave-atr","2","-wave-gap","1","-wave-factor","0.5"}
	var out,stderr bytes.Buffer
	run:=func(a []string)error{return runV3ResearchPreview(context.Background(),a,"synthetic-token-123",&out,&stderr)}
	if e:=run(args);e==nil||out.Len()!=0||requests.Load()!=0{t.Fatal("missing persistence authorization",e)}
	args=append(args,"-allow-persist")
	bad:=append([]string(nil),args...)
	bad[7]=strings.Repeat("0",64)
	if e:=run(bad);e==nil||out.Len()!=0||requests.Load()!=0{t.Fatal("bad pin admitted",e)}
	if e:=run(args);e!=nil{t.Fatal(e,stderr.String())}
	var first,second v3NativeReport
	if e:=json.Unmarshal(out.Bytes(),&first);e!=nil||first.Version!=2||first.PineCurrent==nil||first.BarCount!=60{t.Fatal(first,e)}
	out.Reset()
	if e:=run(args);e!=nil{t.Fatal(e)}
	if e:=json.Unmarshal(out.Bytes(),&second);e!=nil||second.Identity!=first.Identity||requests.Load()!=2{t.Fatal(second,e)}
	if strings.Contains(out.String(),"synthetic-token-123"){t.Fatal("token leaked")}
}
