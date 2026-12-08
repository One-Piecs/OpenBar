package v3feed

import(
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)
func TestMultiQuoteSSEPerSymbolTimeAndGlobalSequence(t *testing.T){
	now:=time.Now().Add(-time.Second).UnixMilli()
	frame:=func(id uint64,symbol string,at int64)string{
		q:=Quote{Symbol:symbol,Last:"100",EventAt:at,ReceivedAt:now,Session:"regular",Quality:"unknown",Source:"longbridge"}
		b,_:=json.Marshal(quoteEvent{Type:"quote",Sequence:id,Quote:q})
		return fmt.Sprintf("id: %d\ndata: %s\n\n",id,b)
	}
	ss:=[]string{"AAPL.US","MSFT.US"}
	base:=frame(1,ss[0],now)+frame(3,ss[1],now-100)
	for _,v:=range []struct{suffix string;count int;want error}{
		{frame(4,ss[1],now),3,ErrQuoteStreamEnded},
		{frame(4,ss[0],now-1),2,ErrInvalid},
		{frame(3,ss[1],now),2,ErrInvalid},
		{frame(4,"NVDA.US",now),2,ErrInvalid},
	}{
		n:=0
		e:=parseQuotesSSE(context.Background(),strings.NewReader(base+v.suffix),ss,func(Quote){n++})
		if n!=v.count||!errors.Is(e,v.want){t.Fatal(n,e,v)}
	}
	for _,symbols:=range [][]string{nil,{"AAPL.US","AAPL.US"},{"AAPL.US","MSFT.US","NVDA.US","TSLA.US","700.HK"}}{
		if _,e:=quoteStreamSet(symbols);!errors.Is(e,ErrInvalid){t.Fatal(symbols,e)}
	}
}
func TestPinnedHubMultiQuoteWireContract(t *testing.T){
	path:=os.Getenv("HUB_SYNTHETIC_MULTI_QUOTE_OUT")
	if path==""{t.Skip("cross-repository transcript not supplied")}
	raw,e:=os.ReadFile(path);if e!=nil{t.Fatal(e)}
	var v struct{SSE string `json:"sse"`}
	if !decodeWire(raw,&v)||v.SSE==""{t.Fatal("invalid transcript")}
	calls:=0
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		calls++
		if r.Method!="GET"||r.URL.Path!="/v3/events"||len(r.URL.Query())!=1||r.URL.Query().Get("symbols")!="AAPL.US,MSFT.US"||r.Header.Get("Authorization")!="Bearer synthetic-token-123"||r.Header.Get("Last-Event-ID")!=""{t.Error("unexpected request",r.URL)}
		w.Header().Set("Content-Type","text/event-stream")
		_,_=fmt.Fprint(w,v.SSE)
	}));defer srv.Close()
	c,e:=New(srv.URL,"synthetic-token-123",1);if e!=nil{t.Fatal(e)};defer c.Close()
	var got []Quote
	e=c.WatchQuotesSSE(context.Background(),[]string{"AAPL.US","MSFT.US"},func(q Quote){got=append(got,q)})
	if !errors.Is(e,ErrQuoteStreamEnded)||len(got)!=2||got[0].Symbol!="AAPL.US"||got[1].Symbol!="MSFT.US"||got[0].Last!="124.50"||got[1].SourceSequence!=42||calls!=1{t.Fatal(got,e,calls)}
}
