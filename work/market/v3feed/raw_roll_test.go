package v3feed

import(
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)
func TestRollRawMinutePinsTailAndReplaysExactPrefix(t *testing.T){
	d:=fixture();d.Basis="date-v1"
	// Event 5 for the right-hand tail has already been consumed by the
	// old fixed interval. Event 6 revises an old row, 8 adds a tail row,
	// and 9 arrives after the tail pin. Only events through 8 are adopted.
	old:=observation(120000,"1","2")
	already:=observation(180000,"1","5")
	revised:=observation(120000,"2","6");revised.Bar.High="10.5";revised.ReceivedAt++
	newRow:=observation(240000,"1","8")
	future:=observation(240000,"2","9");future.Bar.High="12";future.ReceivedAt++
	prior:=Checkpoint{Dataset:d,Interval:Interval{0,180000},Cursor:token(d,5),Bars:[]Observation{observation(60000,"1","1"),old}}
	calls:=0
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		calls++
		if r.Method!="GET"||r.Header.Get("Authorization")!="Bearer synthetic-token-123"{t.Error("request")}
		switch r.URL.Path{
		case "/v3/snapshot":
			if r.URL.Query().Get("from")!="180000"||r.URL.Query().Get("to")!="300000"{t.Error("full reload",r.URL)}
			_=json.NewEncoder(w).Encode(snapshotPage{Dataset:d,Cursor:"s1"+token(d,8)[2:]+".8",EventCursor:token(d,8),Bars:[]Observation{already,newRow}})
		case "/v3/revisions":
			switch r.URL.Query().Get("cursor"){
			case token(d,5):
				_=json.NewEncoder(w).Encode(eventPage{Dataset:d,Cursor:token(d,9),Events:[]event{{"6","bar.revised",revised},{"8","bar.observed",newRow},{"9","bar.revised",future}}})
			case token(d,8):
				_=json.NewEncoder(w).Encode(eventPage{Dataset:d,Cursor:token(d,9),Events:[]event{{"9","bar.revised",future}}})
			default:t.Error("wrong revision cursor",r.URL)
			}
		default:t.Error("unexpected",r.URL);w.WriteHeader(500)
		}
	}));defer srv.Close()
	c,e:=New(srv.URL,"synthetic-token-123",3);if e!=nil{t.Fatal(e)};defer c.Close()
	ctx:=context.Background()
	p,e:=c.RollRawMinute(ctx,prior,Interval{120000,300000})
	if e!=nil||calls!=2||p.Cursor!=token(d,8)||!reflect.DeepEqual(p.Bars,[]Observation{revised,already,newRow}){t.Fatal(p,e,calls)}
	if prior.Bars[1].Bar.High!="11"{t.Fatal("old state changed")}
	u,e:=c.Poll(ctx,p)
	if e!=nil||u.Checkpoint.Bars[2].Bar.High!="12"||u.Checkpoint.Cursor!=token(d,9)||p.Bars[2].Bar.High!="11"{t.Fatal(u,e)}
	*u.Checkpoint.Bars[0].Bar.Confirmed=false
	if !*prior.Bars[1].Bar.Confirmed||!*p.Bars[0].Bar.Confirmed{t.Fatal("alias")}
}
func TestRollRawMinuteRejectsUnreachablePinAndForeignEpoch(t *testing.T){
	d:=fixture();d.Basis="date-v1"
	p:=Checkpoint{d,Interval{0,180000},token(d,5),[]Observation{observation(60000,"1","1")}}
	for _,mode:=range []string{"missing","short","epoch","revision","empty"}{
		t.Run(mode,func(t *testing.T){
			cur:=token(d,8)
			if mode=="epoch"{cur=strings.Replace(cur,strings.Repeat("a",32),strings.Repeat("b",32),1)}
			srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
				if r.URL.Path=="/v3/snapshot"{
					_=json.NewEncoder(w).Encode(snapshotPage{Dataset:d,Cursor:"s1"+cur[2:]+".8",EventCursor:cur,Bars:[]Observation{}})
					return
				}
				o:=observation(60000,"2","7")
				events:=[]event{{"7","bar.revised",o}}
				end:=int64(7)
				switch mode{
				case "missing":events=append(events,event{"9","bar.observed",observation(180000,"1","9")});end=9
				case "revision":o.Revision="3";events=[]event{{"8","bar.revised",o}};end=8
				case "empty":events=[]event{};end=5
				}
				_=json.NewEncoder(w).Encode(eventPage{Dataset:d,Cursor:token(d,end),Events:events})
			}));defer srv.Close()
			c,e:=New(srv.URL,"synthetic-token-123",10);if e!=nil{t.Fatal(e)};defer c.Close()
			out,e:=c.RollRawMinute(context.Background(),p,Interval{1,240000})
			if e==nil||out.Bars!=nil||p.Bars[0].Revision!="1"{t.Fatal(out,e)}
		})
	}
}
func TestRollRawMinuteSameCursorAndBound(t *testing.T){
	d:=fixture();d.Basis="date-v1"
	p:=Checkpoint{d,Interval{0,180000},token(d,5),[]Observation{observation(60000,"1","1")}}
	calls:=0
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		calls++
		if r.URL.Path!="/v3/snapshot"{t.Error(r.URL)}
		_=json.NewEncoder(w).Encode(snapshotPage{Dataset:d,Cursor:"s1"+token(d,5)[2:]+".5",EventCursor:token(d,5),Bars:[]Observation{observation(180000,"1","4")}})
	}));defer srv.Close()
	c,e:=New(srv.URL,"synthetic-token-123",1);if e!=nil{t.Fatal(e)};defer c.Close()
	if x,e:=c.RollRawMinute(context.Background(),p,Interval{60001,240000});e!=nil||len(x.Bars)!=1||calls!=1{t.Fatal(x,e,calls)}
	if x,e:=c.RollRawMinute(context.Background(),p,Interval{1,240000});!errors.Is(e,ErrLimit)||x.Bars!=nil{t.Fatal(x,e)}
}
