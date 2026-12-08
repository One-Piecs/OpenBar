package v3feed

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestQuoteSSEValidation(t *testing.T){
	at:=time.Now().Add(-time.Second).UnixMilli()
	q:=Quote{Symbol:"AAPL.US",Last:"100",EventAt:at,ReceivedAt:at,Session:"regular",Quality:"unknown",Source:"longbridge"}
	frame:=func(n uint64,q Quote)string{
		raw,_:=json.Marshal(quoteEvent{Type:"quote",Sequence:n,Quote:q})
		return fmt.Sprintf("id: %d\ndata: %s\n\n",n,raw)
	}
	good:=frame(1,q)
	for _,tc:=range []struct{wire string;count int;err error}{
		{good+": heartbeat\n\n"+frame(4,q),2,ErrQuoteStreamEnded},
		{good+good,1,ErrInvalid},
		{strings.TrimSuffix(good,"\n"),0,ErrInvalid},
		{strings.Replace(good,"id: 1","id: 2",1),0,ErrInvalid},
		{strings.Replace(good,"AAPL.US","MSFT.US",1),0,ErrInvalid},
		{strings.Replace(good,"\"last\":\"100\"","\"last\":\"100\",\"LAST\":\"101\"",1),0,ErrInvalid},
	}{
		n:=0
		e:=parseQuoteSSE(context.Background(),strings.NewReader(tc.wire),"AAPL.US",func(Quote){n++})
		if n!=tc.count||!errors.Is(e,tc.err){t.Fatal(n,e,tc)}
	}
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		if r.URL.Path!="/v3/events"||r.URL.Query().Get("symbol")!="AAPL.US"||r.Header.Get("Authorization")!="Bearer synthetic-token-123"{t.Error("wrong request")}
		w.Header().Set("Content-Type","text/event-stream")
		_,_=fmt.Fprint(w,good)
	}))
	defer srv.Close()
	c,e:=New(srv.URL,"synthetic-token-123",1);if e!=nil{t.Fatal(e)}
	defer c.Close()
	n:=0
	e=c.WatchQuoteSSE(context.Background(),"AAPL.US",func(Quote){n++})
	if n!=1||!errors.Is(e,ErrQuoteStreamEnded){t.Fatal(n,e)}
}

func TestPinnedHubQuoteWireContract(t *testing.T){
	path:=os.Getenv("HUB_SYNTHETIC_QUOTE_OUT")
	if path==""{t.Skip("cross-repository transcript not supplied")}
	raw,e:=os.ReadFile(path);if e!=nil{t.Fatal(e)}
	var transcript struct{Quote,SSE,Budget string}
	if !decodeWire(raw,&transcript){t.Fatal("invalid transcript")}
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		switch r.URL.Path{
		case "/v3/quote":_,_=fmt.Fprint(w,transcript.Quote)
		case "/v3/events":w.Header().Set("Content-Type","text/event-stream");_,_=fmt.Fprint(w,transcript.SSE)
		default:w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	c,e:=New(srv.URL,"synthetic-token-123",1);if e!=nil{t.Fatal(e)}
	defer c.Close()
	ctx:=context.Background()
	got,e:=c.FetchQuotes(ctx,[]string{"AAPL.US"})
	if e!=nil||len(got)!=1||got[0].Last!="123.45"||got[0].Session!="unknown"{t.Fatal(got,e)}
	var events []Quote
	e=c.WatchQuoteSSE(ctx,"AAPL.US",func(q Quote){events=append(events,q)})
	if !errors.Is(e,ErrQuoteStreamEnded)||len(events)!=1||events[0].Last!="124.50"||events[0].SourceSequence!=42||events[0].Quality!="unknown"{t.Fatal(events,e)}
	var budget struct{Mode string `json:"mode"`;ActiveStreams int `json:"active_streams"`;PullsUsed int `json:"pulls_used"`;StartsUsed int `json:"stream_starts_used"`}
	if e=json.Unmarshal([]byte(transcript.Budget),&budget);e!=nil||budget.Mode!="local_process_quote_budget"||budget.ActiveStreams!=0||budget.PullsUsed!=1||budget.StartsUsed!=1{t.Fatal(budget,e)}
}

type quoteInterruptedReader struct{r *strings.Reader}
func(r quoteInterruptedReader)Read(p []byte)(int,error){
	n,e:=r.r.Read(p);if e==io.EOF{return n,io.ErrUnexpectedEOF};return n,e
}
func TestQuoteSSEInterruptOnlyAtCompleteFrameBoundary(t *testing.T){
	at:=time.Now().Add(-time.Second).UnixMilli()
	q:=Quote{Symbol:"AAPL.US",Last:"100",EventAt:at,ReceivedAt:at,Session:"regular",Quality:"unknown",Source:"longbridge"}
	raw,_:=json.Marshal(quoteEvent{Type:"quote",Sequence:1,Quote:q})
	frame:=fmt.Sprintf("id: 1\ndata: %s\n\n",raw)
	for _,v:=range []struct{body string;want error}{
		{frame,ErrQuoteStreamInterrupted},
		{frame+"id: 2\n",ErrInvalid},
		{frame+"id: 2\ndata: {",ErrInvalid},
		{"",ErrInvalid},
	}{
		e:=parseQuoteSSE(context.Background(),quoteInterruptedReader{strings.NewReader(v.body)},"AAPL.US",func(Quote){})
		if !errors.Is(e,v.want){t.Fatal(e,v.want)}
	}
}
