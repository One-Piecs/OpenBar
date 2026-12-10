package market

// Opt-in local diagnostic. Records only market data for one named symbol;
// never serialize an endpoint, request headers, tokens or raw server errors.
import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type MarketTraceRecord struct {
	Kind string
	Symbol string
	Period string `json:",omitempty"`
	At int64
	Connection uint64 `json:",omitempty"`
	Sequence uint64 `json:",omitempty"`
	PreviewCapability bool `json:",omitempty"`
	Session string `json:",omitempty"`
	EventAt int64 `json:",omitempty"`
	Price float64 `json:",omitempty"`
	Bar *Bar `json:",omitempty"`
	Preview *CandlePricePreview `json:",omitempty"`
	Frame *VendorForming `json:",omitempty"`
	Visual *Bar `json:",omitempty"`
	ClosedThrough int64 `json:",omitempty"`
	VerifiedAt int64 `json:",omitempty"`
	Now int64 `json:",omitempty"`
	ETH bool `json:",omitempty"`
	Changed bool `json:",omitempty"`
	Reason string `json:",omitempty"`
	Recovered bool `json:",omitempty"`
	Generation uint64 `json:",omitempty"`
	Dropped uint64 `json:",omitempty"`
}

var traceConfig = struct {
	path, symbol, period string
}{os.Getenv("OPENBAR_MARKET_TRACE_FILE"),os.Getenv("OPENBAR_MARKET_TRACE_SYMBOL"),os.Getenv("OPENBAR_MARKET_TRACE_PERIOD")}
var traceOnce sync.Once
var traceQueue chan MarketTraceRecord
var traceDropped, traceConnections atomic.Uint64
var traceCount atomic.Uint64

func MarketTraceEnabled(symbol, period string) bool {
	return traceConfig.path!=""&&traceConfig.symbol!=""&&symbol==traceConfig.symbol&&
		(period==""||traceConfig.period==""||traceConfig.period==period)
}

func TraceMarket(r MarketTraceRecord){
	if !MarketTraceEnabled(r.Symbol,r.Period){return}
	traceOnce.Do(func(){
		file,err:=os.OpenFile(traceConfig.path,os.O_WRONLY|os.O_CREATE|os.O_EXCL,0600)
		if err!=nil{fmt.Fprintln(os.Stderr,"OpenBar market trace: cannot create new file");return}
		traceQueue=make(chan MarketTraceRecord,2048)
		go func(){
			defer file.Close()
			enc:=json.NewEncoder(file)
			for row:=range traceQueue{
				if err:=enc.Encode(row);err!=nil{fmt.Fprintln(os.Stderr,"OpenBar market trace: write failed");return}
			}
		}()
	})
	if traceQueue==nil{return}
	// Bound diagnostic memory and disk usage. Explicit dropped count lets
	// a replay distinguish an incomplete trace from a quiet data channel.
	if traceCount.Add(1)>100000{traceDropped.Add(1);return}
	if r.At==0{r.At=time.Now().UnixMilli()}
	r.Dropped=traceDropped.Load()
	select{case traceQueue<-r:default:traceDropped.Add(1)}
}

// Called before reliable-wire validation, so a rejected frame can still
// be inspected. No raw payload, identity, account, URL or token is stored.
// The normalized quote and candle fields are enough for price-path replay.
func traceHubFrame(request any, connection uint64, e hubWireEnvelope,msg []byte,at int64){
	if connection==0{return}
	symbol:=traceConfig.symbol
	hs,ok:=hubSymbol(symbol)
	if !ok{return}
	req,ok:=request.(map[string]any)
	if !ok{return}
	period,_:=req["period"].(string)
	r:=MarketTraceRecord{Kind:"wire_"+e.Type,Symbol:symbol,Period:period,At:at,Connection:connection}
	r.Sequence,_=strconv.ParseUint(e.Sequence,10,64)
	switch e.Type{
	case "quote","quote_snapshot":
		v,err:=decodeHubWatchQuote(msg);if err!=nil{return}
		name:=v.Symbol;if name==""{name=v.Data.Symbol}
		if name==""{if names,ok:=req["symbols"].([]string);ok&&len(names)==1{name=names[0]}}
		if name!=hs{return}
		if q,ok:=v.Data.ticker(symbol);ok{r.EventAt,r.Price,r.Session=q.ExchangeTime,q.Last,q.HubSession}else{return}
	case "candlestick","candlesticks_snapshot","candle_price_preview":
		if req["symbol"]!=hs||!MarketTraceEnabled(symbol,period){return}
		var v struct{
			Symbol string `json:"symbol"`
			Period string `json:"period"`
			Candle hubCandle `json:"candlestick"`
			Candles []hubSnapshotCandle `json:"candlesticks"`
			Preview hubPricePreview `json:"preview"`
		}
		if json.Unmarshal(msg,&v)!=nil{return}
		if v.Symbol!=""&&v.Symbol!=hs||v.Period!=""&&v.Period!=period{return}
		in,_:=InstrumentOf(symbol)
		if e.Type=="candle_price_preview"{
			if v.Preview.Symbol!=hs||v.Preview.Period!=period{return}
			p:=v.Preview
			r.Preview=&CandlePricePreview{T:p.BarTime*1000,At:p.EventTime*1000,ReceivedAt:at,Price:p.Price,Session:p.Session,HasTradeActivity:p.HasTradeActivity}
			r.EventAt,r.Price,r.Session=p.EventTime*1000,p.Price,p.Session
		}else{
			c:=v.Candle
			if e.Type=="candlesticks_snapshot"{if len(v.Candles)==0{return};c=v.Candles[len(v.Candles)-1].barData()}
			b:=c.bar(in,period);r.Bar=&b
		}
	case "gap","error","capabilities","ack":
		// Only record controls on a subscription containing this symbol.
		if req["symbol"]!=hs{
			names,_:=req["symbols"].([]string);found:=false
			for _,name:=range names{if name==hs{found=true;break}}
			if !found{return}
		}
		if e.Type=="capabilities"{
			var v struct{Features []string `json:"features"`}
			if json.Unmarshal(msg,&v)==nil{
				for _,feature:=range v.Features{if feature=="candle_price_preview"{r.PreviewCapability=true;break}}
			}
		}
	default:return
	}
	if strings.HasPrefix(r.Kind,"wire_"){TraceMarket(r)}
}
