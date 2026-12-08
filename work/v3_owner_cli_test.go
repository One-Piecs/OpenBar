package main

import(
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"candle/market/v3feed"
)

func TestV3JournalOwnerContentionBeforeMarket(t *testing.T){
	dir:=t.TempDir()
	owner,e:=v3feed.AcquireOwner(dir)
	if e!=nil{t.Fatal(e)}
	defer owner.Release()
	var calls atomic.Int32
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){calls.Add(1);w.WriteHeader(500)}))
	defer srv.Close()
	var out,stderr bytes.Buffer
	e=runV3Journal(context.Background(),[]string{"-journal-dir",dir,"-hub",srv.URL,"-allow-persist","-symbol","AAPL.US","-scope","fixture","-from-ms","60000","-to-ms","120000"},"synthetic-token-123",&out,&stderr)
	if !errors.Is(e,v3feed.ErrOwnerHeld)||calls.Load()!=0||out.Len()!=0{t.Fatal(e,calls.Load())}
}
