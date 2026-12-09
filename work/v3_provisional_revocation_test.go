package main

import(
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"candle/market"
	"candle/market/v3feed"
)
func TestProvisionalSSERevokesWhileHistoryMailboxUnconsumed(t *testing.T){
	for _,mode:=range []string{"revoked","eof","malformed"}{
		t.Run(mode,func(t *testing.T){
			d:=v3feed.Dataset{Symbol:"AAPL.US",Period:"1m",Session:"regular",Adjustment:"none",Source:"longbridge",Scope:"fixture",Basis:"date-v1"}
			now:=time.Now().UnixMilli()
			at:=now/60000*60000
			no:=false
			v:=v3feed.ProvisionalEnvelope{Contract:v3feed.ProvisionalContract,StreamID:strings.Repeat("a",32),Epoch:"1",Reference:d,Dataset:d,Status:"active",AsOf:now,Boundary:at,RetainedFrom:at,CoverageCertified:&no,ProviderVerified:&no,Candles:[]v3feed.ProvisionalCandle{{OpenAt:at,Open:"100",High:"105",Low:"99",Close:"103",Volume:"3",ReceivedAt:now,KnownAt:now,LocalRevision:"1"}}}
			v.Dataset.Basis="trade-minute-v1:fixture"
			proceed:=make(chan struct{})
			srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
				w.Header().Set("Content-Type","text/event-stream")
				raw,_:=json.Marshal(v)
				fmt.Fprintf(w,"id: 1\nevent: provisional\ndata: %s\n\n",raw)
				w.(http.Flusher).Flush()
				select{case <-proceed:case <-r.Context().Done():return}
				switch mode{
				case "revoked":v.Status="revoked";v.Candles=[]v3feed.ProvisionalCandle{};raw,_=json.Marshal(v);fmt.Fprintf(w,"id: 2\nevent: provisional\ndata: %s\n\n",raw)
				case "malformed":fmt.Fprint(w,"invalid frame\n")
				}
			}));defer srv.Close()
			ctx,cancel:=context.WithTimeout(context.Background(),3*time.Second);defer cancel()
			var revoked atomic.Bool
			var budget liveSessionBudget
			notified:=make(chan struct{},1)
			ch,stop:=startProvisionalSSEWithBudget(ctx,v3ChartFeed{base:srv.URL,token:"synthetic-contract-token"},d,&revoked,func(){notified<-struct{}{}},&budget)
			defer stop()
			deadline:=time.After(time.Second)
			// Do not consume the one-slot history mailbox at all.
			for len(ch)!=1{select{case <-deadline:t.Fatal("initial state missing");case <-time.After(time.Millisecond):}}
			if revoked.Load(){t.Fatal("active frame revoked")}
			close(proceed)
			deadline=time.After(time.Second)
			for !revoked.Load(){select{case <-deadline:t.Fatal("revocation waited for history");case <-time.After(time.Millisecond):}}
			select{case <-notified:case <-deadline:t.Fatal("UI wake waited for history")}
			stop()
			select{case <-notified:t.Fatal("duplicate UI wake");default:}
		})
	}
}
func TestProvisionalAtomicVetoRejectsQueuedTicket(t *testing.T){
	t.Setenv("OPENBAR_V3_INTRADAY_ADJUSTMENT","none")
	a:=testApp()
	a.set.HubOff,a.set.HubV2,a.set.StocksETH=false,false,false
	a.set.Chart.Type=""
	a.open("US:AAPL","1m")
	f:=a.share
	at:=int64(1800000000000)
	now:=time.UnixMilli(at+1000)
	bars:=[]market.Bar{{T:at-60000,O:100,H:105,L:98,C:103,V:10}}
	a.publishV3Chart(f.ctx,f,f.feed.(v3ChartFeed),bars,nil)
	ticket:=v3feed.DisplayTicket{Reference:v3feed.Dataset{Symbol:"AAPL.US",Period:"1m",Session:"regular",Adjustment:"none",Source:"longbridge",Scope:"fixture",Basis:"date-v1"},ExpiresAt:at+15000,Candle:v3feed.ProvisionalCandle{OpenAt:at,Open:"103",High:"105",Low:"101",Close:"104",Volume:"9",ReceivedAt:at+999,KnownAt:at+1000,LocalRevision:"1"}}
	a.publishProvisionalTicket(f.ctx,f,ticket)
	if _,ok:=a.provisionalForDraw(a.bars,now);!ok{t.Fatal("fixture inactive")}
	// No history or GUI callback is needed to veto the old ticket.
	f.v3ProvisionalRevoked.Store(true)
	if _,ok:=a.provisionalForDraw(a.bars,now);ok{t.Fatal("revoked ticket visible")}
	a.publishProvisionalTicket(f.ctx,f,ticket)
	if _,ok:=a.provisionalForDraw(a.bars,now);ok||f.v3Provisional.ExpiresAt!=0{t.Fatal("queued ticket resurrected")}
}
