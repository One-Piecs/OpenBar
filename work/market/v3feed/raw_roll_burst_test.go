package v3feed

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
)

func TestRawRollRevisionBurstAndAtomicBudget(t *testing.T){
	for _,mode:=range []string{"257","1024","1025","expired","cross-page-commit-regression"}{
		t.Run(mode,func(t *testing.T){
			d:=fixture();d.Basis="date-v1"
			count:=257
			if n,e:=strconv.Atoi(mode);e==nil{count=n}
			target:=int64(count+1)
			prior:=Checkpoint{d,Interval{0,180000},token(d,1),[]Observation{observation(60000,"1","1")}}
			events:=make([]event,count)
			for i:=range events{
				id:=int64(i+2)
				o:=observation(60000,strconv.FormatInt(id,10),strconv.FormatInt(id,10))
				o.ReceivedAt+=id
				if mode=="cross-page-commit-regression"&&i==256{o.CommitID="2"}
				events[i]=event{strconv.FormatInt(id,10),"bar.revised",o}
			}
			calls:=0
			srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
				switch r.URL.Path{
				case "/v3/snapshot":
					_=json.NewEncoder(w).Encode(snapshotPage{Dataset:d,Cursor:"s1"+token(d,target)[2:]+"."+strconv.FormatInt(target,10),EventCursor:token(d,target),Bars:[]Observation{}})
				case "/v3/revisions":
					calls++
					if mode=="expired"&&calls==2{w.WriteHeader(409);return}
					cur,ok:=parseCursor(d,r.URL.Query().Get("cursor"),false)
					start:=int(cur.event-1)
					if !ok||start<0||start>=len(events){t.Error("bad cursor",cur);w.WriteHeader(500);return}
					end:=min(start+pageLimit,len(events))
					_=json.NewEncoder(w).Encode(eventPage{Dataset:d,Cursor:token(d,int64(end+1)),Events:events[start:end],More:end<len(events)})
				default:t.Error(r.URL);w.WriteHeader(500)
				}
			}));defer srv.Close()
			c,e:=New(srv.URL,"synthetic-token-123",5);if e!=nil{t.Fatal(e)};defer c.Close()
			out,e:=c.RollRawMinute(context.Background(),prior,Interval{1,240000})
			switch mode{
			case "257","1024":
				if e!=nil||out.Cursor!=token(d,target)||len(out.Bars)!=1||out.Bars[0].Revision!=strconv.FormatInt(target,10)||calls!=(count+255)/256{t.Fatal(out,e,calls)}
				*out.Bars[0].Bar.Confirmed=false
			case "1025":
				if !errors.Is(e,ErrLimit)||out.Bars!=nil||calls!=4{t.Fatal(out,e,calls)}
			case "expired":
				if !errors.Is(e,ErrResync)||out.Bars!=nil||calls!=2{t.Fatal(out,e,calls)}
			default:
				if !errors.Is(e,ErrInvalid)||out.Bars!=nil||calls!=2{t.Fatal(out,e,calls)}
			}
			if prior.Bars[0].Revision!="1"||!*prior.Bars[0].Bar.Confirmed||prior.Cursor!=token(d,1){t.Fatal("prior mutated")}
		})
	}
}

func TestRawRollRecoveryRejectsLostPartialRevision(t *testing.T){
	d:=fixture();d.Basis="date-v1"
	p:=Checkpoint{d,Interval{0,180000},token(d,1),[]Observation{observation(60000,"1","1")}}
	want:=Interval{1,240000}
	events:=make([]event,256)
	for i:=range events{
		id:=int64(i+2);s:=strconv.FormatInt(id,10)
		o:=observation(60000,s,s);o.ReceivedAt+=id
		events[i]=event{s,"bar.revised",o}
	}
	calls:=0
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		calls++
		switch calls{
		case 1:_=json.NewEncoder(w).Encode(snapshotPage{Dataset:d,Cursor:"s1"+token(d,258)[2:]+".258",EventCursor:token(d,258),Bars:[]Observation{}})
		case 2:_=json.NewEncoder(w).Encode(eventPage{Dataset:d,Cursor:token(d,257),Events:events,More:true})
		case 3:w.WriteHeader(409)
		case 4:_=json.NewEncoder(w).Encode(snapshotPage{Dataset:d,Cursor:"s1"+token(d,258)[2:]+".258",EventCursor:token(d,258),Bars:p.Bars})
		default:t.Error("unexpected request");w.WriteHeader(500)
		}
	}));defer srv.Close()
	c,e:=New(srv.URL,"synthetic-token-123",5);if e!=nil{t.Fatal(e)};defer c.Close()
	ctx:=context.Background()
	_,failure:=c.RollRawMinute(ctx,p,want)
	if !RawRollRecoverable(failure){t.Fatal(failure)}
	if out,e:=c.RecoverRawMinute(ctx,p,want,failure);!errors.Is(e,ErrResync)||out.Bars!=nil{t.Fatal(out,e)}
}
