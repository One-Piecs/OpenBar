package v3feed

import(
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)
func TestPinnedHubOwnedEpochSSEContract(t *testing.T){
	path:=os.Getenv("HUB_SYNTHETIC_OWNED_EPOCH_OUT")
	if path==""{t.Skip("cross-repository fixture not supplied")}
	raw,e:=os.ReadFile(path);if e!=nil{t.Fatal(e)}
	var streams []string
	if e=json.Unmarshal(raw,&streams);e!=nil||len(streams)!=2{t.Fatal(e,len(streams))}
	var active [2]ProvisionalEnvelope
	for i,body:=range streams{
		var s ProvisionalState
		var ref Dataset
		count,ends:=0,0
		e=parseProvisionalSSE(context.Background(),strings.NewReader(body),func(v ProvisionalEnvelope)error{
			if ref.Symbol==""{ref=v.Reference}
			if e:=s.Adopt(v,ref,time.UnixMilli(v.AsOf));e!=nil{return e}
			switch v.Status{
			case "active":
				if len(v.Candles)!=1||v.Candles[0].Volume!=[]string{"3","4"}[i]||s.Terminal(){t.Fatal(v)}
				active[i]=v;count++
			case "revoked":
				if !s.Terminal()||len(v.Candles)!=0{t.Fatal(v)};ends++
			default:t.Fatal(v)
			}
			return nil
		})
		if !errors.Is(e,ErrProvisionalStreamEnded)||count!=1||ends!=1||!s.Terminal(){t.Fatal(e,count,ends)}
		if e=s.Adopt(active[i],ref,time.UnixMilli(active[i].AsOf));!errors.Is(e,ErrResync){t.Fatal("revived epoch",e)}
	}
	if active[0].StreamID==active[1].StreamID||active[0].Epoch!="1"||active[1].Epoch!="2"||active[0].Reference!=active[1].Reference{t.Fatal(active)}
	// Combine actual active frames, changing only the transport frame number.
	// Identity must not be silently replaced even if frame sequence is legal.
	first:=strings.SplitN(streams[0],"\n\n",2)[0]+"\n\n"
	second:=strings.SplitN(streams[1],"\n\n",2)[0]+"\n\n"
	mixed:=first+strings.Replace(second,"id: 1\n","id: 2\n",1)
	var s ProvisionalState
	e=parseProvisionalSSE(context.Background(),strings.NewReader(mixed),func(v ProvisionalEnvelope)error{return s.Adopt(v,active[0].Reference,time.UnixMilli(v.AsOf))})
	if !errors.Is(e,ErrResync)||!s.Terminal(){t.Fatal("mixed epochs admitted",e)}
}
