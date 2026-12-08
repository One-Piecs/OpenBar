package v3feed

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"syscall"
	"time"
)

var ErrQuoteStreamEnded = errors.New("V3 quote stream ended")
var ErrQuoteStreamInterrupted = errors.New("V3 quote stream interrupted between frames")
const quoteSSEMaxLine=16<<10
const quoteSSEMaxEvents=10000
const QuoteSSELifetime=4*time.Minute

type quoteEvent struct{
	Type string `json:"type"`
	Sequence uint64 `json:"sequence"`
	Quote Quote `json:"quote"`
}

// Consume only the Hub's explicit single-symbol SSE grammar. Global sequence
// gaps are normal across symbols; within this connection it must increase.
// A sequence reset is not accepted until an explicitly new session.
func parseQuoteSSE(ctx context.Context,r io.Reader,symbol string,fn func(Quote))error{
	sc:=bufio.NewScanner(r)
	sc.Buffer(make([]byte,1024),quoteSSEMaxLine)
	var id,last uint64
	var data string
	var prev Quote
	count:=0
	for sc.Scan(){
		if e:=ctx.Err();e!=nil{return e}
		line:=sc.Text()
		switch{
		case line=="":
			if id==0&&data==""{continue}
			var ev quoteEvent
			if id==0||id<=last||data==""||!decodeWire([]byte(data),&ev)||
				ev.Type!="quote"||ev.Sequence!=id||ev.Quote.Symbol!=symbol||
				!ev.Quote.valid(time.Now().UnixMilli())||
				(prev.EventAt>0&&ev.Quote.EventAt<prev.EventAt){return ErrInvalid}
			count++
			if count>quoteSSEMaxEvents{return ErrLimit}
			last,prev=id,ev.Quote
			id,data=0,""
			fn(ev.Quote)
		case line==": heartbeat":
			if id!=0||data!=""{return ErrInvalid}
		case strings.HasPrefix(line,"id: "):
			if id!=0||data!=""{return ErrInvalid}
			n,e:=strconv.ParseUint(strings.TrimPrefix(line,"id: "),10,64)
			if e!=nil||n==0||line!="id: "+strconv.FormatUint(n,10){return ErrInvalid}
			id=n
		case strings.HasPrefix(line,"data: "):
			if id==0||data!=""{return ErrInvalid}
			data=strings.TrimPrefix(line,"data: ")
			if data==""{return ErrInvalid}
		default:return ErrInvalid
		}
	}
	if e:=ctx.Err();e!=nil{return e}
	if id!=0||data!=""{return ErrInvalid}
	if e:=sc.Err();e!=nil{
		if count>0&&(errors.Is(e,io.ErrUnexpectedEOF)||errors.Is(e,syscall.ECONNRESET)){return ErrQuoteStreamInterrupted}
		return ErrInvalid
	}
	return ErrQuoteStreamEnded
}

// WatchQuoteSSE opens one explicitly authorized provider subscription.
// No redirects, resubscribe, quote pulls, or HTTP fallback. Shares the
// loopback-only transport but not its short JSON request timeout.
func (c *Client) WatchQuoteSSE(ctx context.Context,symbol string,fn func(Quote))error{
	if !symbolPattern.MatchString(symbol)||fn==nil{return ErrInvalid}
	ctx,cancel:=context.WithTimeout(ctx,QuoteSSELifetime)
	defer cancel()
	q:=url.Values{"symbol":{symbol}}
	req,e:=http.NewRequestWithContext(ctx,http.MethodGet,c.base+"/v3/events?"+q.Encode(),nil)
	if e!=nil{return e}
	req.Header.Set("Authorization","Bearer "+c.token)
	req.Header.Set("Accept","text/event-stream")
	h:=*c.http
	h.Timeout=QuoteSSELifetime
	resp,e:=h.Do(req)
	if e!=nil{return e}
	defer resp.Body.Close()
	if resp.StatusCode!=200{return fmt.Errorf("V3 quote SSE HTTP status %d",resp.StatusCode)}
	typ,_,e:=mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if e!=nil||typ!="text/event-stream"{return ErrInvalid}
	return parseQuoteSSE(ctx,resp.Body,symbol,fn)
}
