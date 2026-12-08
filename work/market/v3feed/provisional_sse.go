package v3feed

import(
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
	"time"
)

const ProvisionalSSELifetime=4*time.Minute
const provisionalSSEFrames=240
const provisionalSSEMaxLine=128<<10+16
var ErrProvisionalStreamEnded=errors.New("V3 provisional SSE ended")

// A strict full-frame grammar. No implicit resume, skipped frame ID,
// multi-line data, or unknown event types. EOF is never a live state.
func parseProvisionalSSE(ctx context.Context,r io.Reader,fn func(ProvisionalEnvelope)error)error{
	sc:=bufio.NewScanner(r)
	sc.Buffer(make([]byte,1024),provisionalSSEMaxLine)
	count,phase:=0,0
	var v ProvisionalEnvelope
	revoked:=false
	for sc.Scan(){
		if e:=ctx.Err();e!=nil{return e}
		if revoked{return ErrInvalid}
		line:=sc.Text()
		switch phase{
		case 0:
			if count>=provisionalSSEFrames||line!="id: "+strconv.Itoa(count+1){return ErrInvalid}
			phase=1
		case 1:
			if line!="event: provisional"{return ErrInvalid}
			phase=2
		case 2:
			if !strings.HasPrefix(line,"data: ")||len(line)-6>128<<10{return ErrInvalid}
			v=ProvisionalEnvelope{}
			if !decodeWire([]byte(strings.TrimPrefix(line,"data: ")),&v){return ErrInvalid}
			phase=3
		case 3:
			if line!=""{return ErrInvalid}
			if e:=fn(v);e!=nil{return e}
			count++
			revoked=v.Status=="revoked"
			phase=0
		}
	}
	if e:=ctx.Err();e!=nil{return e}
	if sc.Err()!=nil||phase!=0||count==0{return ErrInvalid}
	return ErrProvisionalStreamEnded
}

// The callback receives independent immutable state copies. A zero state is
// always sent on exit, including cancellation and malformed/short streams.
// One local connection, no provider request, retries, resume or fallback.
func(c *Client) WatchProvisionalSSE(ctx context.Context,ref Dataset,fn func(ProvisionalState))error{
	if fn==nil{return ErrInvalid}
	defer fn(ProvisionalState{})
	if !ref.valid()||ref.Period!="1m"||ref.Session!="regular"||ref.Basis!="date-v1"||!strings.HasSuffix(ref.Symbol,".US"){return ErrInvalid}
	ctx,cancel:=context.WithTimeout(ctx,ProvisionalSSELifetime)
	defer cancel()
	q:=url.Values{"symbol":{ref.Symbol}}
	req,e:=http.NewRequestWithContext(ctx,http.MethodGet,c.base+"/v3/provisional-minute/events?"+q.Encode(),nil)
	if e!=nil{return e}
	req.Header.Set("Authorization","Bearer "+c.token)
	req.Header.Set("Accept","text/event-stream")
	h:=*c.http;h.Timeout=ProvisionalSSELifetime
	resp,e:=h.Do(req);if e!=nil{return e}
	defer resp.Body.Close()
	if resp.StatusCode!=200{return fmt.Errorf("V3 provisional SSE HTTP status %d",resp.StatusCode)}
	typ,_,e:=mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if e!=nil||typ!="text/event-stream"{return ErrInvalid}
	var state ProvisionalState
	return parseProvisionalSSE(ctx,resp.Body,func(v ProvisionalEnvelope)error{
		if e:=state.Adopt(v,ref,time.Now());e!=nil{return e}
		fn(state)
		return nil
	})
}
