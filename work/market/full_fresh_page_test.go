package market

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestMarketFullFreshWitnessOnlyAttestedDirectPage(t *testing.T){
	for _,name:=range []string{"full","short","unverified","duplicate"}{
		t.Run(name,func(t *testing.T){
			n:=1000
			if name=="short"{n=999}
			base:=time.Date(2026,12,9,15,0,0,0,time.UTC).Unix()
			payload:=make([]map[string]any,n)
			for i:=range payload{
				at:=base+int64(i)*60
				if name=="duplicate"&&i==999{at-=60}
				payload[i]=map[string]any{"time":at,"open":100,"high":110,"low":90,"close":101,"volume":20,"session":"Intraday"}
			}
			srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
				if r.URL.Path=="/v1/kline/history"{
					// Supply older rows so even a reconstructed complete
					// 1000-row result cannot impersonate a direct full page.
					_ = json.NewEncoder(w).Encode(map[string]any{"candles":[]map[string]any{{"time":base-60,"open":100,"high":110,"low":90,"close":101,"volume":20,"session":"Intraday"}}})
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"fresh":name!="unverified","source":"upstream","candles":payload})
			}))
			defer srv.Close()
			h:=Longbridge{Base:srv.URL,HTTP:srv.Client(),Session:"all"}
			ctx,witness:=ObserveFullFreshPage(t.Context())
			rows,err:=h.FreshKlines(ctx,"US:AAPL","1m",1000)
			if name=="unverified"{
				if err==nil||witness.Matches(rows){t.Fatal("unverified response attested")}
				return
			}
			if err!=nil{t.Fatal(err)}
			if witness.Matches(rows)!=(name=="full"){t.Fatalf("unexpected witness for %s, rows=%d",name,len(rows))}
			if name=="full"{
				rows[0].C++
				if witness.Matches(rows){t.Fatal("mutated result still attested")}
			}
			if name=="duplicate"&&len(rows)!=1000{t.Fatalf("fixture did not reconstruct full page: %d",len(rows))}
		})
	}
}
