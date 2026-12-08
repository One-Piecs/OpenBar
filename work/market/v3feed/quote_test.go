package v3feed

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestExplicitQuotePullContract(t *testing.T){
	var calls,mode atomic.Int32
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		calls.Add(1)
		if r.URL.Path!="/v3/quote"||r.URL.Query().Get("symbols")!="AAPL.US"||r.Header.Get("Authorization")!="Bearer synthetic-token-123"{t.Error("wrong request")}
		at:=time.Now().Add(-time.Second).UnixMilli()
		q:=Quote{Symbol:"AAPL.US",Last:"100.25",PrevClose:"99",EventAt:at,ReceivedAt:at+1,Session:"unknown",Quality:"unknown",Source:"longbridge"}
		switch mode.Load(){case 1:q.Symbol="MSFT.US";case 2:q.Last="0";case 3:q.Quality="demo";case 4:q.ReceivedAt=time.Now().Add(time.Hour).UnixMilli();case 5:_=json.NewEncoder(w).Encode([]Quote{q,q});return;case 6:_=json.NewEncoder(w).Encode([]Quote{});return}
		_=json.NewEncoder(w).Encode([]Quote{q})
	}))
	defer srv.Close()
	c,e:=New(srv.URL,"synthetic-token-123",1)
	if e!=nil{t.Fatal(e)}
	defer c.Close()
	ctx:=context.Background()
	if q,e:=c.FetchQuotes(ctx,[]string{"AAPL.US","AAPL.US"});e==nil||q!=nil||calls.Load()!=0{t.Fatal(q,e)}
	q,e:=c.FetchQuotes(ctx,[]string{"AAPL.US"})
	if e!=nil||len(q)!=1||q[0].Quality!="unknown"{t.Fatal(q,e)}
	for i:=int32(1);i<=5;i++{
		mode.Store(i)
		if q,e=c.FetchQuotes(ctx,[]string{"AAPL.US"});e==nil||q!=nil{t.Fatal(i,q,e)}
	}
	mode.Store(6)
	if q,e=c.FetchQuotes(ctx,[]string{"AAPL.US"});e!=nil||len(q)!=0{t.Fatal(q,e)}
}
