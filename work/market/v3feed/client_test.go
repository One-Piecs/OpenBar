package v3feed

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

func fixture() Dataset {return Dataset{"AAPL.US","1m","regular","none","longbridge","synthetic","raw-v1"}}
func token(d Dataset,id int64) string {
	b,_:=json.Marshal(d);h:=sha256.Sum256(b)
	return "e1."+strings.Repeat("a",32)+"."+hex.EncodeToString(h[:])+"."+strconv.FormatInt(id,10)
}
func observation(at int64,rev,commit string) Observation {
	closeAt:=at+60000
	confirmed:=true
	return Observation{Bar:Bar{OpenAt:at,CloseAt:&closeAt,Open:"10.000000000000000001",High:"11",Low:"9",Close:"10",Volume:9007199254740993,Confirmed:&confirmed},ReceivedAt:closeAt+1,Revision:rev,CommitID:commit}
}
func TestLoadPollAndResync(t *testing.T) {
	d:=fixture();const id int64=9007199254740993
	first:=observation(60000,"1","9007199254740993")
	revised:=observation(60000,"2","9007199254740994");revised.Bar.Close="10.5"
	outside:=observation(180000,"1","9007199254740995")
	calls:=0
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		calls++
		if r.Header.Get("Authorization")!="Bearer synthetic-token-123" || r.Method!="GET" || r.URL.Query().Get("adjustment")!="none" {t.Error("wrong request")}
		switch calls {
		case 1:
			if r.URL.Path!="/v3/snapshot" || r.URL.Query().Get("from")!="0" || r.URL.Query().Get("to")!="120000" {t.Error("wrong snapshot")}
			_ = json.NewEncoder(w).Encode(snapshotPage{Dataset:d,Cursor:"s1"+token(d,id)[2:]+".9007199254740993",EventCursor:token(d,id),Bars:[]Observation{first}})
		case 2:
			if r.URL.Path!="/v3/revisions" || r.URL.Query().Get("cursor")!=token(d,id) {t.Error("wrong poll")}
			_ = json.NewEncoder(w).Encode(eventPage{Dataset:d,Cursor:token(d,id+4),Events:[]event{{strconv.FormatInt(id+4,10),"bar.revised",revised}}})
		case 3:
			_ = json.NewEncoder(w).Encode(eventPage{Dataset:d,Cursor:token(d,id+7),Events:[]event{{strconv.FormatInt(id+7,10),"bar.observed",outside}}})
		case 4:
			w.WriteHeader(409)
		default:
			t.Error("unexpected request")
		}
	}))
	defer srv.Close()
	c,e:=New(srv.URL,"synthetic-token-123",5);if e!=nil{t.Fatal(e)};defer c.Close()
	p,e:=c.Load(context.Background(),d,Interval{0,120000});if e!=nil{t.Fatal(e)}
	u,e:=c.Poll(context.Background(),p);if e!=nil || !u.Invalidate || u.Checkpoint.Bars[0].Bar.Close!="10.5" || p.Bars[0].Bar.Close!="10" {t.Fatal(u,e)}
	*u.Checkpoint.Bars[0].Bar.Confirmed=false
	if !*p.Bars[0].Bar.Confirmed{t.Fatal("pointer alias")}
	v,e:=c.Poll(context.Background(),u.Checkpoint)
	if e!=nil || v.Invalidate || v.Checkpoint.Cursor!=token(d,id+7) || len(v.Checkpoint.Bars)!=1 {t.Fatal(v,e)}
	if _,e=c.Poll(context.Background(),v.Checkpoint);!errors.Is(e,ErrResync){t.Fatal(e)}
}
func TestAtomicPageRejection(t *testing.T){
	d:=fixture();p:=Checkpoint{d,Interval{0,180000},token(d,5),[]Observation{observation(60000,"1","5")}}
	c:=Client{maxBars:2}
	good:=event{"7","bar.revised",observation(60000,"2","7")}
	bad:=event{"8","bar.revised",observation(120000,"2","8")}
	for _,pg:=range []eventPage{
		{d,token(d,8),[]event{good,bad},false},
		{d,token(d,9),[]event{good},false},
		{d,token(d,7),[]event{good},true},
		{d,strings.Replace(token(d,7),strings.Repeat("a",32),strings.Repeat("b",32),1),[]event{good},false},
	}{
		u,e:=c.apply(p,pg);if !errors.Is(e,ErrInvalid)||u.Checkpoint.Bars!=nil||p.Bars[0].Revision!="1"{t.Fatal(u,e)}
	}
}
func TestTransportRestrictions(t *testing.T){
	for _,base:=range []string{"http://localhost:123","https://127.0.0.1:123","http://192.0.2.1:123","http://127.0.0.1:123/path","http://127.0.0.1:123?x=1","http://user@127.0.0.1:123"}{
		if c,e:=New(base,"synthetic-token-123",1);e==nil{c.Close();t.Fatal(base)}
	}
	d:=fixture();d.Adjustment="forward";if d.valid(){t.Fatal("unapproved adjustment")}
}
