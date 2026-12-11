package main

import (
	"context"
	"testing"
	"fmt"
	"time"
	"candle/market"
)

// Real rendering regression: without a dedicated preview the candle body
// must move with the price, rather than only the horizontal price marker.
func TestQuoteCandleOffscreen(t *testing.T){testLiveCandleOffscreen(t,false,false)}
func TestVendorCandleOffscreen(t *testing.T){testLiveCandleOffscreen(t,true,false)}

// The retained-layer path must receive the same actual delivery notifications,
// not merely pass a direct-painter test or a coincident quote repaint.
func TestMarketRetainedCandleOffscreen(t *testing.T) {
	t.Run("quote",func(t *testing.T){testLiveCandleOffscreen(t,false,true)})
	t.Run("vendor",func(t *testing.T){testLiveCandleOffscreen(t,true,true)})
}

func testLiveCandleOffscreen(t *testing.T,vendor,cache bool){
	previous:=testChartCanvas
	testChartCanvas=cache
	defer func(){testChartCanvas=previous}()
	loc,err:=time.LoadLocation("America/New_York")
	if err!=nil{t.Fatal(err)}
	for _,tc:=range []struct{hour int;session string;eth bool}{{10,"Intraday",false},{10,"Intraday",true},{8,"Pre",true},{17,"Post",true},{21,"Overnight",true}}{
		t.Run(fmt.Sprintf("%s/ETH=%t",tc.session,tc.eth),func(t *testing.T){
			a:=testApp()
			a.set.HubOff=false
			a.set.StocksETH=tc.eth
			a.open("US:AAPL","1m")
			a.set.Chart.Type="candle"
			at:=time.Date(2026,12,9,tc.hour,15,0,0,loc).UnixMilli()
			a.clock=at+15_000-time.Now().UnixMilli()
			a.loading=false
			a.stream=live
			a.cell.marketSource=a.share.beginMarketSource(market.ChartHub,vendor)
			a.bars=[]market.Bar{{T:at-60_000,O:101,H:102,L:100,C:101,V:20,Session:tc.session},{T:at,O:101,H:102,L:100,C:101,V:20,Session:tc.session}}
			a.view.offset=a.home()
			a.view.spacing=24
			a.scale=prices{lo:95,hi:110,manual:true}
			a.set.Chart.LastPrice="line"
			a.quotes[a.symbol]=market.Ticker{Symbol:a.symbol,Last:101,ExchangeTime:at+10_000,HubSession:tc.session}
			tt:=newTester(a,false)
			defer tt.Close()
			if cache {
				tt.Frame()
				tt.Frame()
				state:=a.renderState()
				if !state.active||state.paints==0{t.Fatal("retained chart never activated")}
			}
			paintBefore:=a.renderState().paints
			before:=tt.Image()
			bounds:=before.Bounds()
			pixels:=append([]byte(nil),before.Pix...)
			if vendor{
				e:=a.cell.marketSource
				e.vendorTailChangedAt=at+10_000
				e.lastVendorAt=at+14_000
				b:=a.bars[1]
				b.H,b.C,b.V=104,104,10 // vendor/Hub volume cut is independent
				a.publishVendorForming(context.Background(),a.share,e,b,at+11_000)
			}else{
				a.applyMarketQuotes(map[string]market.Ticker{a.symbol:{Symbol:a.symbol,Last:104,ExchangeTime:at+11_000,HubSession:tc.session}})
			}
			tt.Frame()
			if cache{
				tt.Frame()
				state:=a.renderState()
				if !state.active||state.paints<=paintBefore{t.Fatal("retained base stayed stale after delivery")}
			}
			after:=tt.Image()
			changedRows:=0
			for y:=max(bounds.Min.Y,int(chartTop(a))+4);y<min(bounds.Max.Y,int(chartTop(a)+a.plotH*.76));y++{
				changed:=0
				for x:=max(bounds.Min.X,int(chartLeft(a))+4);x<min(bounds.Max.X,int(chartLeft(a)+a.plotW)-4);x++{
					i:=before.PixOffset(x,y)
					j:=after.PixOffset(x,y)
					if pixels[i]!=after.Pix[j]||pixels[i+1]!=after.Pix[j+1]||pixels[i+2]!=after.Pix[j+2]{changed++}
				}
				if changed>=3{changedRows++}
			}
			if changedRows<10{t.Fatalf("only price line moved; changed plot rows=%d",changedRows)}
			if a.bars[1].C!=101||a.bars[1].V!=20{t.Fatal("preview mutated authoritative data")}
		})
	}
}
