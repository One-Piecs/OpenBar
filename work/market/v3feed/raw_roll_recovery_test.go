package v3feed

import(
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)
func TestRawRollRecoveryPermitAndMonotoneFloor(t *testing.T){
	d:=fixture();d.Basis="date-v1"
	p:=Checkpoint{d,Interval{0,180000},token(d,5),[]Observation{observation(60000,"1","1")}}
	want:=Interval{1,240000}
	for _,mode:=range []string{"ok","behind-tail","foreign","lost-row","bad-page","capacity","tail-409"}{
		t.Run(mode,func(t *testing.T){
			calls:=0
			srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
				calls++
				switch calls{
				case 1:
					if mode=="tail-409"{w.WriteHeader(409);return}
					rows:=[]Observation{}
					if mode=="capacity"{rows=[]Observation{observation(180000,"1","7"),observation(181000,"1","8")}}
					_=json.NewEncoder(w).Encode(snapshotPage{Dataset:d,Cursor:"s1"+token(d,8)[2:]+".8",EventCursor:token(d,8),Bars:rows})
				case 2:
					if mode=="bad-page"{_=json.NewEncoder(w).Encode(eventPage{Dataset:d,Cursor:token(d,8),Events:[]event{}});return}
					w.WriteHeader(409)
				case 3:
					id:=int64(8);cur:=token(d,id);rows:=p.Bars
					switch mode{
					case "behind-tail":id=7;cur=token(d,id)
					case "foreign":cur=strings.Replace(cur,strings.Repeat("a",32),strings.Repeat("b",32),1)
					case "lost-row":rows=[]Observation{}
					}
					_=json.NewEncoder(w).Encode(snapshotPage{Dataset:d,Cursor:"s1"+cur[2:]+"."+map[bool]string{true:"7",false:"8"}[id==7],EventCursor:cur,Bars:rows})
				default:t.Error("unexpected request");w.WriteHeader(500)
				}
			}));defer srv.Close()
			c,e:=New(srv.URL,"synthetic-token-123",1);if e!=nil{t.Fatal(e)};defer c.Close()
			ctx:=context.Background()
			out,failure:=c.RollRawMinute(ctx,p,want)
			if failure==nil||out.Bars!=nil{t.Fatal(out,failure)}
			switch mode{
			case "bad-page","capacity","tail-409":
				if RawRollRecoverable(failure){t.Fatal("integrity/capacity error authorized recovery",failure)}
				before:=calls
				if _,e=c.RecoverRawMinute(ctx,p,want,failure);!errors.Is(e,ErrInvalid)||calls!=before{t.Fatal(e,calls)}
			default:
				if !RawRollRecoverable(failure)||!errors.Is(failure,ErrResync){t.Fatal(failure)}
				if _,e=c.RecoverRawMinute(ctx,p,Interval{2,240000},failure);!errors.Is(e,ErrInvalid)||calls!=2{t.Fatal("permit reused",e,calls)}
				out,e=c.RecoverRawMinute(ctx,p,want,failure)
				if mode=="ok"{if e!=nil||out.Cursor!=token(d,8)||len(out.Bars)!=1{t.Fatal(out,e)}}else if !errors.Is(e,ErrResync)||out.Bars!=nil{t.Fatal(out,e)}
			}
			if p.Cursor!=token(d,5)||p.Bars[0].Revision!="1"{t.Fatal("prior mutated")}
		})
	}
}

func TestRawRollRecoveryPreservesAdmittedTail(t *testing.T){
	d:=fixture();d.Basis="date-v1"
	p:=Checkpoint{d,Interval{0,180000},token(d,5),[]Observation{observation(60000,"1","1")}}
	want:=Interval{1,240000}
	tail:=observation(180000,"2","8")
	for _,mode:=range []string{"same","newer","missing","regressed","changed","extra-at-pin"}{
		t.Run(mode,func(t *testing.T){
			calls:=0
			srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
				calls++
				switch calls{
				case 1:
					_=json.NewEncoder(w).Encode(snapshotPage{Dataset:d,Cursor:"s1"+token(d,8)[2:]+".8",EventCursor:token(d,8),Bars:[]Observation{tail}})
				case 2:w.WriteHeader(409)
				case 3:
					id:=int64(8);rows:=[]Observation{p.Bars[0],clone(tail)}
					switch mode{
					case "newer":id=9;rows[1].Revision="3";rows[1].CommitID="9";rows[1].ReceivedAt++;rows[1].Bar.High="12"
					case "missing":id=9;rows=rows[:1]
					case "regressed":id=9;rows[1].Revision="1"
					case "changed":rows[1].Bar.High="12"
					case "extra-at-pin":rows=append(rows,observation(200000,"1","8"))
					}
					_=json.NewEncoder(w).Encode(snapshotPage{Dataset:d,Cursor:"s1"+token(d,id)[2:]+"."+strconv.FormatInt(id,10),EventCursor:token(d,id),Bars:rows})
				default:t.Error("unexpected request");w.WriteHeader(500)
				}
			}));defer srv.Close()
			c,e:=New(srv.URL,"synthetic-token-123",4);if e!=nil{t.Fatal(e)};defer c.Close()
			ctx:=context.Background()
			_,failure:=c.RollRawMinute(ctx,p,want)
			if !RawRollRecoverable(failure){t.Fatal(failure)}
			out,e:=c.RecoverRawMinute(ctx,p,want,failure)
			if mode=="same"||mode=="newer"{if e!=nil||len(out.Bars)!=2{t.Fatal(out,e)}}else if !errors.Is(e,ErrResync)||out.Bars!=nil{t.Fatal(out,e)}
		})
	}
}
