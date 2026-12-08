package market

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"regexp"
	"time"
	"unicode/utf8"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"google.golang.org/protobuf/encoding/protowire"
)

const yahooWSURL = "wss://streamer.finance.yahoo.com/?version=2"
const YahooQuoteLifetime = 4*time.Minute
const yahooWSMaxFrame = 32<<10
var ErrYahooQuoteWire=errors.New("invalid Yahoo pricing message")
var yahooWSTicker=regexp.MustCompile(`^[A-Z0-9][A-Z0-9.\-]{0,23}$`)

// YahooPriceSample is a raw quote sample, not an executed trade or candle.
// DayVolume is optional cumulative provider volume, never a minute delta.
type YahooPriceSample struct{
	Ticker string
	Price float64
	EventAt,ReceivedAt int64
	MarketHours uint64
	DayVolume *int64
}

// Decode only fields used by the display experiment; tolerate well-formed
// unknown protobuf fields, reject malformed or duplicate known fields.
// Reference layout: PricingData as observed by Wickline 84084fb.
// This is an unofficial wire format, not a provider support guarantee.
func decodeYahooPricing(raw []byte,received time.Time)(YahooPriceSample,error){
	var out YahooPriceSample
	if len(raw)==0||len(raw)>16<<10{return out,ErrYahooQuoteWire}
	var seen uint32
	for len(raw)>0{
		num,typ,n:=protowire.ConsumeTag(raw)
		if n<0||num<1||num>protowire.MaxValidNumber{return YahooPriceSample{},ErrYahooQuoteWire}
		raw=raw[n:]
		known:=num==1||num==2||num==3||num==7||num==9
		if known{
			bit:=uint32(1)<<uint(num)
			if seen&bit!=0{return YahooPriceSample{},ErrYahooQuoteWire};seen|=bit
		}
		switch num{
		case 1:
			if typ!=protowire.BytesType{return YahooPriceSample{},ErrYahooQuoteWire}
			v,n:=protowire.ConsumeBytes(raw);if n<0||!utf8.Valid(v){return YahooPriceSample{},ErrYahooQuoteWire}
			out.Ticker=string(v);raw=raw[n:]
		case 2:
			if typ!=protowire.Fixed32Type||len(raw)<4{return YahooPriceSample{},ErrYahooQuoteWire}
			out.Price=float64(math.Float32frombits(binary.LittleEndian.Uint32(raw)));raw=raw[4:]
		case 3,7,9:
			if typ!=protowire.VarintType{return YahooPriceSample{},ErrYahooQuoteWire}
			v,n:=protowire.ConsumeVarint(raw);if n<0{return YahooPriceSample{},ErrYahooQuoteWire};raw=raw[n:]
			switch num{case 3:out.EventAt=protowire.DecodeZigZag(v)
			case 7:out.MarketHours=v
			case 9:x:=protowire.DecodeZigZag(v);if x<0{return YahooPriceSample{},ErrYahooQuoteWire};out.DayVolume=&x}
		default:
			// No deprecated protobuf groups; prevent recursive parsing.
			if typ==protowire.StartGroupType||typ==protowire.EndGroupType{return YahooPriceSample{},ErrYahooQuoteWire}
			n:=protowire.ConsumeFieldValue(num,typ,raw);if n<0{return YahooPriceSample{},ErrYahooQuoteWire};raw=raw[n:]
		}
	}
	out.ReceivedAt=received.UnixMilli()
	// MarketHours is a proto3 enum: absent means zero (pre-market).
	// Never interpret a missing session as regular.
	required:=uint32(1<<1|1<<2|1<<3)
	if seen&required!=required||!yahooWSTicker.MatchString(out.Ticker)||out.Price<=0||math.IsNaN(out.Price)||math.IsInf(out.Price,0)||out.EventAt<=0||out.EventAt>out.ReceivedAt{return YahooPriceSample{},ErrYahooQuoteWire}
	return out,nil
}

func decodeYahooMessage(raw []byte,received time.Time)(YahooPriceSample,error){
	if len(raw)==0||len(raw)>yahooWSMaxFrame||!utf8.Valid(raw){return YahooPriceSample{},ErrYahooQuoteWire}
	d:=json.NewDecoder(bytes.NewReader(raw))
	t,e:=d.Token();if e!=nil||t!=json.Delim('{'){return YahooPriceSample{},ErrYahooQuoteWire}
	seen:=map[string]bool{}
	message:=""
	for d.More(){
		k,e:=d.Token();key,ok:=k.(string)
		if e!=nil||!ok||seen[key]{return YahooPriceSample{},ErrYahooQuoteWire};seen[key]=true
		switch key{
		case "message":if e=d.Decode(&message);e!=nil{return YahooPriceSample{},ErrYahooQuoteWire}
		case "type":var kind string;if e=d.Decode(&kind);e!=nil||kind!="pricing"{return YahooPriceSample{},ErrYahooQuoteWire}
		default:return YahooPriceSample{},ErrYahooQuoteWire
		}
	}
	t,e=d.Token();if e!=nil||t!=json.Delim('}'){return YahooPriceSample{},ErrYahooQuoteWire}
	if _,e=d.Token();e!=io.EOF{return YahooPriceSample{},ErrYahooQuoteWire}
	b,e:=base64.StdEncoding.Strict().DecodeString(message);if e!=nil{return YahooPriceSample{},ErrYahooQuoteWire}
	return decodeYahooPricing(b,received)
}

// Single explicit subscription; no retries or fallbacks. The normal HTTP
// bars and legacy quote/alert cache are unaffected. Caller owns the budget.
func(y Yahoo) WatchNativeQuote(ctx context.Context,symbol string,fn func(YahooPriceSample))error{
	in,ok:=InstrumentOf(symbol)
	if !ok||!IsUSStock(symbol)||!yahooWSTicker.MatchString(in.Ticker)||fn==nil{return ErrYahooQuoteWire}
	return y.watchNativeQuote(ctx,yahooWSURL,in.Ticker,fn)
}
func(y Yahoo) watchNativeQuote(ctx context.Context,endpoint,ticker string,fn func(YahooPriceSample))error{
	ctx,cancel:=context.WithTimeout(ctx,YahooQuoteLifetime);defer cancel()
	client:=y.HTTP
	if client==nil{client=http.DefaultClient}
	h:=*client
	h.CheckRedirect=func(*http.Request,[]*http.Request)error{return http.ErrUseLastResponse}
	c,_,e:=websocket.Dial(ctx,endpoint,&websocket.DialOptions{HTTPClient:&h});if e!=nil{return e}
	defer c.CloseNow()
	c.SetReadLimit(yahooWSMaxFrame)
	if e=wsjson.Write(ctx,c,map[string][]string{"subscribe":{ticker}});e!=nil{return e}
	var last int64
	for i:=0;i<10000;i++{
		typ,b,e:=c.Read(ctx);if e!=nil{return e}
		if typ!=websocket.MessageText{return ErrYahooQuoteWire}
		q,e:=decodeYahooMessage(b,time.Now())
		if e!=nil||q.Ticker!=ticker||q.EventAt<last{return ErrYahooQuoteWire}
		last=q.EventAt
		fn(q)
	}
	return ErrYahooQuoteWire
}

// Raw, observed price extrema only. No first-trade or OHLCV claims.
type YahooQuoteRange struct{
	Ticker string
	Minute int64
	First,High,Low,Last float64
	EventAt,ReceivedAt int64
	Samples uint64
}
func(p *YahooQuoteRange) Observe(q YahooPriceSample,now time.Time)bool{
	ms:=now.UnixMilli()
	if q.MarketHours!=1||q.EventAt<=0||q.ReceivedAt<q.EventAt||q.ReceivedAt>ms||ms-q.EventAt>15000||ms-q.ReceivedAt>15000||q.Price<=0||math.IsInf(q.Price,0)||math.IsNaN(q.Price)||q.EventAt/60000!=ms/60000||!yahooWSTicker.MatchString(q.Ticker){
		*p=YahooQuoteRange{};return false
	}
	if p.Ticker!=""&&(q.Ticker!=p.Ticker||q.EventAt<p.EventAt||q.ReceivedAt<p.ReceivedAt){*p=YahooQuoteRange{};return false}
	m:=q.EventAt/60000*60000
	if p.Ticker==""||m!=p.Minute{
		*p=YahooQuoteRange{Ticker:q.Ticker,Minute:m,First:q.Price,High:q.Price,Low:q.Price,Last:q.Price,EventAt:q.EventAt,ReceivedAt:q.ReceivedAt,Samples:1};return true
	}
	if q.EventAt==p.EventAt&&q.Price==p.Last{return true}
	p.High=max(p.High,q.Price);p.Low=min(p.Low,q.Price);p.Last=q.Price;p.EventAt=q.EventAt;p.ReceivedAt=q.ReceivedAt;p.Samples++
	return true
}
func(p YahooQuoteRange) Visible(ticker string,now time.Time)bool{
	ms:=now.UnixMilli()
	return p.Ticker==ticker&&ticker!=""&&p.Samples>0&&p.Minute==ms/60000*60000&&p.EventAt<=p.ReceivedAt&&p.ReceivedAt<=ms&&ms-p.EventAt<=15000&&ms-p.ReceivedAt<=15000
}
