package market

import(
	"context"
	"encoding/base64"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"google.golang.org/protobuf/encoding/protowire"
)
func yahooPricingFixture(at int64,price float32)[]byte{
	b:=protowire.AppendTag(nil,1,protowire.BytesType)
	b=protowire.AppendString(b,"AAPL")
	b=protowire.AppendTag(b,2,protowire.Fixed32Type)
	b=protowire.AppendFixed32(b,math.Float32bits(price))
	b=protowire.AppendTag(b,3,protowire.VarintType)
	b=protowire.AppendVarint(b,protowire.EncodeZigZag(at))
	b=protowire.AppendTag(b,7,protowire.VarintType)
	b=protowire.AppendVarint(b,1)
	b=protowire.AppendTag(b,9,protowire.VarintType)
	return protowire.AppendVarint(b,protowire.EncodeZigZag(10000))
}
func TestYahooPricingWireAndRange(t *testing.T){
	at:=int64(1800000000000)
	now:=time.UnixMilli(at+1000)
	b:=yahooPricingFixture(at,100)
	wrap:=func(b []byte)[]byte{raw,_:=json.Marshal(map[string]string{"type":"pricing","message":base64.StdEncoding.EncodeToString(b)});return raw}
	q,e:=decodeYahooMessage(wrap(b),now)
	if e!=nil||q.Ticker!="AAPL"||q.Price!=100||q.EventAt!=at||q.MarketHours!=1||q.DayVolume==nil||*q.DayVolume!=10000{t.Fatal(q,e)}
	for _,bad:=range [][]byte{b[:len(b)-1],append(append([]byte{},b...),b...),yahooPricingFixture(at,float32(math.NaN())),yahooPricingFixture(at+2000,100)}{
		if _,e=decodeYahooMessage(wrap(bad),now);e==nil{t.Fatal("invalid wire")}
	}
	if _,e=decodeYahooMessage([]byte(`{"message":"a","message":"b"}`),now);e==nil{t.Fatal("duplicate JSON")}
	var p YahooQuoteRange
	for i,v:=range []float64{100,105,98,103}{
		q.Price=v;q.EventAt=at+int64(i)*100;q.ReceivedAt=at+1000+int64(i)
		if !p.Observe(q,time.UnixMilli(q.ReceivedAt)){t.Fatal(p)}
	}
	if p.High!=105||p.Low!=98||p.Last!=103||p.Samples!=4||p.Visible("AAPL",time.UnixMilli(at+16000)){t.Fatal(p)}
	q.MarketHours=2
	if p.Observe(q,time.UnixMilli(q.ReceivedAt))||p.Ticker!=""{t.Fatal("session")}
}
func TestYahooNativeQuoteWebSocketOffline(t *testing.T){
	server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		c,e:=websocket.Accept(w,r,nil);if e!=nil{t.Error(e);return};defer c.CloseNow()
		var sub map[string][]string
		if e=wsjson.Read(r.Context(),c,&sub);e!=nil||len(sub["subscribe"])!=1||sub["subscribe"][0]!="AAPL"{t.Error(sub,e);return}
		raw:=yahooPricingFixture(time.Now().UnixMilli(),105)
		if e=wsjson.Write(r.Context(),c,map[string]string{"type":"pricing","message":base64.StdEncoding.EncodeToString(raw)});e!=nil{t.Error(e);return}
		_ = c.Close(websocket.StatusNormalClosure,"fixture")
	}));defer server.Close()
	ctx,cancel:=context.WithTimeout(context.Background(),5*time.Second);defer cancel()
	count:=0
	e:=(Yahoo{}).watchNativeQuote(ctx,"ws"+strings.TrimPrefix(server.URL,"http"),"AAPL",func(q YahooPriceSample){count++;if q.Price!=105{t.Error(q)}})
	if e==nil||count!=1{t.Fatal(count,e)}
}
