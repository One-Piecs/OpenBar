package v3feed

import(
	"context"
	"math/big"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"time"
)

const ProvisionalContract="lbh.provisional.minute.v1"

type ProvisionalCandle struct{
	OpenAt int64 `json:"open_at"`
	Open string `json:"open"`
	High string `json:"high"`
	Low string `json:"low"`
	Close string `json:"close"`
	Volume string `json:"volume"`
	ReceivedAt int64 `json:"received_at"`
	KnownAt int64 `json:"known_at"`
	LocalRevision string `json:"local_revision"`
}
type ProvisionalEnvelope struct{
	Contract string `json:"contract"`
	StreamID string `json:"stream_id"`
	Epoch string `json:"epoch"`
	Reference Dataset `json:"reference"`
	Dataset Dataset `json:"dataset"`
	Status string `json:"status"`
	AsOf int64 `json:"as_of"`
	Boundary int64 `json:"boundary"`
	RetainedFrom int64 `json:"retained_from"`
	CoverageCertified *bool `json:"coverage_certified"`
	ProviderVerified *bool `json:"provider_verified"`
	Candles []ProvisionalCandle `json:"candles"`
}

func provisionalNumber(s string)(uint64,bool){
	n,e:=strconv.ParseUint(s,10,64)
	return n,e==nil&&n>0&&strconv.FormatUint(n,10)==s
}
func validProvisional(v ProvisionalEnvelope,ref Dataset,now time.Time)bool{
	ms:=now.UnixMilli()
	if !ref.valid()||ref.Basis!="date-v1"||ref.Period!="1m"||ref.Session!="regular"||!strings.HasSuffix(ref.Symbol,".US"){return false}
	expected:=ref;expected.Basis=v.Dataset.Basis
	_,epoch:=provisionalNumber(v.Epoch)
	if v.Contract!=ProvisionalContract||!hexID(v.StreamID,16)||!epoch||v.Reference!=ref||v.Dataset!=expected||!v.Dataset.valid()||!strings.HasPrefix(v.Dataset.Basis,"trade-minute-v1:")||len(v.Dataset.Basis)==len("trade-minute-v1:")||v.CoverageCertified==nil||*v.CoverageCertified||v.ProviderVerified==nil||*v.ProviderVerified{return false}
	if v.AsOf<=0||v.AsOf>ms||ms-v.AsOf>15000||v.Boundary<=0||v.Boundary%60000!=0||v.Boundary>v.AsOf/60000*60000+60000||v.RetainedFrom<0||v.RetainedFrom%60000!=0||v.RetainedFrom>v.AsOf/60000*60000||v.AsOf/60000*60000-v.RetainedFrom>119*60000||v.Candles==nil||len(v.Candles)>120{return false}
	switch v.Status{
	case "waiting","revoked":return len(v.Candles)==0
	case "active":if v.AsOf<v.Boundary{return false}
	default:return false
	}
	var prev int64
	for _,c:=range v.Candles{
		n,ok:=number(c.Volume);_,rev:=provisionalNumber(c.LocalRevision)
		if !ok||n<=0||!rev||c.OpenAt<=prev||c.OpenAt%60000!=0||c.OpenAt<v.Boundary||c.OpenAt<v.RetainedFrom||c.OpenAt>v.AsOf||c.ReceivedAt<c.OpenAt||c.KnownAt<c.ReceivedAt||c.KnownAt>v.AsOf{return false}
		// Reuse exact decimal validation without exposing a durable Observation.
		o:=Observation{Bar:Bar{OpenAt:c.OpenAt,Open:c.Open,High:c.High,Low:c.Low,Close:c.Close,Volume:n},ReceivedAt:c.ReceivedAt,Revision:"1",CommitID:"1"}
		if !o.valid(){return false}
		prev=c.OpenAt
	}
	return true
}

// UI-thread owned, independent from Checkpoint. A malformed response, changed
// stream identity, or explicit revocation closes admission until the owner
// constructs a fresh state. No automatic reconnect or history mutation.
type ProvisionalState struct{
	current ProvisionalEnvelope
	admitted,blocked bool
}
// Terminal reports revocation or the zero state delivered at stream exit.
// A valid waiting frame is not terminal.
func(s ProvisionalState) Terminal()bool{return s.blocked||!s.admitted}
func(s *ProvisionalState) Revoke(){s.blocked=true;s.current.Candles=nil}
func(s *ProvisionalState) Adopt(v ProvisionalEnvelope,ref Dataset,now time.Time)error{
	if s.blocked{return ErrResync}
	if !validProvisional(v,ref,now){s.Revoke();return ErrInvalid}
	if s.admitted{
		p:=s.current
		if p.Reference!=v.Reference||p.Dataset!=v.Dataset||p.StreamID!=v.StreamID||p.Epoch!=v.Epoch||p.Boundary!=v.Boundary||v.AsOf<p.AsOf||v.RetainedFrom<p.RetainedFrom||(p.Status=="active"&&v.Status=="waiting"){
			s.Revoke();return ErrResync
		}
		if v.Status=="active"{
			j:=0
			for _,o:=range p.Candles{
				if o.OpenAt<v.RetainedFrom{continue}
				for j<len(v.Candles)&&v.Candles[j].OpenAt<o.OpenAt{j++}
				if j==len(v.Candles)||v.Candles[j].OpenAt!=o.OpenAt{s.Revoke();return ErrResync}
				n:=v.Candles[j];a,_:=provisionalNumber(o.LocalRevision);b,_:=provisionalNumber(n.LocalRevision)
				ov,_:=number(o.Volume);nv,_:=number(n.Volume)
				hi,_:=new(big.Rat).SetString(n.High);oldHi,_:=new(big.Rat).SetString(o.High)
				lo,_:=new(big.Rat).SetString(n.Low);oldLo,_:=new(big.Rat).SetString(o.Low)
				if b<a||n.ReceivedAt<o.ReceivedAt||n.KnownAt<o.KnownAt||(b==a&&!reflect.DeepEqual(o,n))||(b>a&&(nv<=ov||hi.Cmp(oldHi)<0||lo.Cmp(oldLo)>0)){
					s.Revoke();return ErrResync
				}
			}
		}
	}
	if v.Status=="revoked"{s.Revoke();return nil}
	// Clone caller-owned state, including the explicit certification flags.
	v.Candles=append([]ProvisionalCandle{},v.Candles...)
	no:=false;v.CoverageCertified=&no;v.ProviderVerified=&no
	s.current=v;s.admitted=true
	return nil
}

// Fetch performs one authenticated local read only. It cannot create a
// subscription. Any transport/decoding failure revokes the display state.
func(c *Client) FetchProvisional(ctx context.Context,s *ProvisionalState,ref Dataset)error{
	if s==nil||s.blocked{return ErrResync}
	if !ref.valid()||ref.Period!="1m"||ref.Basis!="date-v1"||ref.Session!="regular"{s.Revoke();return ErrInvalid}
	var v ProvisionalEnvelope
	if e:=c.get(ctx,"/v3/provisional-minute",url.Values{"symbol":{ref.Symbol}},&v);e!=nil{s.Revoke();return e}
	return s.Adopt(v,ref,time.Now())
}

// Display returns only a fresh, current-minute raw candle adjacent to the
// accepted historical tail. Any historical observation of that exact label
// wins outright, even if its provider finality is unknown. No OHLCV merge,
// no historical Bar conversion, no synthetic gap filling or persistence.
func(s *ProvisionalState) Display(p Checkpoint,now time.Time)(ProvisionalCandle,bool){
	var zero ProvisionalCandle
	if s==nil||s.blocked||!s.admitted||s.current.Status!="active"||p.Dataset!=s.current.Reference||ValidateRawMinuteCheckpoint(p,now)!=nil||len(p.Bars)==0{return zero,false}
	ms:=now.UnixMilli()
	if s.current.AsOf>ms||ms-s.current.AsOf>15000{return zero,false}
	last:=p.Bars[len(p.Bars)-1].Bar.OpenAt
	for _,c:=range s.current.Candles{
		if c.OpenAt==ms/60000*60000&&c.OpenAt==last+60000&&c.ReceivedAt<=ms&&ms-c.ReceivedAt<=15000{return c,true}
	}
	return zero,false
}

// DisplayTicket is an immutable, short-lived display-only projection. It
// must still be compared with the currently published history tail at paint
// time; a historical publication may have arrived after the local read.
type DisplayTicket struct {
	Reference Dataset
	Candle ProvisionalCandle
	ExpiresAt int64
}
func(s *ProvisionalState) Ticket(p Checkpoint,now time.Time)(DisplayTicket,bool){
	c,ok:=s.Display(p,now)
	if !ok{return DisplayTicket{},false}
	return DisplayTicket{Reference:p.Dataset,Candle:c,ExpiresAt:min(s.current.AsOf,c.ReceivedAt)+15000},true
}
