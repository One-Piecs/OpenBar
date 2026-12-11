package market

import(
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func TestMarketCapacityRejectionKeepsHealthyResolver(t *testing.T){
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		if r.URL.Path=="/v1/stream"{
			c,err:=websocket.Accept(w,r,nil)
			if err!=nil{return}
			defer c.CloseNow()
			var req map[string]any
			if wsjson.Read(r.Context(),c,&req)!=nil{return}
			_ = wsjson.Write(r.Context(),c,map[string]any{"type":"error","code":"SUBSCRIPTION_LIMIT_REACHED","message":"limit"})
			return
		}
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()
	resolver:=NewLongbridgeResolver(LongbridgeResolverConfig{},nil)
	resolver.active=&LongbridgeEndpoint{Source:LongbridgeSourceLocal,Base:srv.URL}
	resolver.checkedAt=time.Now()
	h:=Longbridge{Resolver:resolver,HTTP:srv.Client()}
	err:=h.stream(t.Context(),map[string]any{"action":"subscribe"},func([]byte)error{return nil})
	if !hubCapacityError(err)||resolver.active==nil{t.Fatalf("scope rejection invalidated endpoint: %v",err)}
	var result any
	if err:=h.get(t.Context(),"/v1/quote",nil,&result);err==nil||resolver.active==nil{t.Fatalf("429 invalidated endpoint: %v",err)}
	if hubScopedStreamError(fmt.Errorf("transport broken")){t.Fatal("transport failure misclassified")}
}

type returningWatchFallback struct{hubFallback}
func(*returningWatchFallback)Watch(context.Context,[]string,func(Ticker))error{return fmt.Errorf("unsupported security")}
func TestMarketWatchFailedSecurityDoesNotCancelPeer(t *testing.T){
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		c,err:=websocket.Accept(w,r,nil)
		if err!=nil{return}
		defer c.CloseNow()
		var req map[string]any
		if wsjson.Read(r.Context(),c,&req)!=nil{return}
		_ = wsjson.Write(r.Context(),c,map[string]any{"type":"quote_snapshot","data":map[string]any{"symbol":"700.HK","lastDone":100,"prevClose":99,"time":time.Now().Unix()}})
		<-r.Context().Done()
	}))
	defer srv.Close()
	h:=Longbridge{Base:srv.URL,HTTP:srv.Client(),Fallback:&returningWatchFallback{}}
	ctx,cancel:=context.WithTimeout(t.Context(),3*time.Second)
	defer cancel()
	got:=make(chan Ticker,1)
	done:=make(chan error,1)
	go func(){done<-h.Watch(ctx,[]string{"unsupported","HKEX:00700"},func(t Ticker){select{case got<-t:default:}})}()
	select{
	case q:=<-got:if q.Symbol!="HKEX:00700"||q.Last!=100{t.Fatalf("peer=%+v",q)}
	case err:=<-done:t.Fatalf("one failure stopped Watch: %v",err)
	case <-ctx.Done():t.Fatal("healthy peer cancelled")
	}
	cancel()
	<-done
}
