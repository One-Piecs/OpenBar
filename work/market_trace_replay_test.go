package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"candle/market"
)

func replayMarketProjection(r market.MarketTraceRecord)(market.Bar,bool,error){
	if r.Bar==nil||r.Visual==nil{return market.Bar{},false,fmt.Errorf("projection missing base or visual row")}
	iv,ok:=market.ParseInterval(r.Period)
	if !ok||!iv.Intraday(){return market.Bar{},false,fmt.Errorf("invalid period")}
	rows,changed,_:=marketVendorVisualBars([]market.Bar{*r.Bar},r.Frame,r.ClosedThrough,r.VerifiedAt,iv.Ms(),r.Now,market.IsUSStock(r.Symbol)&&r.ETH)
	last:=rows[len(rows)-1]
	if market.IsUSStock(r.Symbol){
		if b,ok:=marketVendorPricePreview(last,r.Frame,r.Preview,r.ClosedThrough,r.VerifiedAt,iv.Ms(),r.Now,r.ETH);ok{last=b;changed=true}
	}
	return last,changed,nil
}

func TestMarketCapturedProjectionReplay(t *testing.T){
	path:=os.Getenv("OPENBAR_MARKET_REPLAY")
	if path==""{t.Skip("provide a real local capture via OPENBAR_MARKET_REPLAY")}
	file,err:=os.Open(path);if err!=nil{t.Fatal(err)};defer file.Close()
	s:=bufio.NewScanner(file);s.Buffer(make([]byte,64<<10),4<<20)
	counts:=map[string]int{}
	candidate:=os.Getenv("OPENBAR_MARKET_REPLAY_COMPARE")=="1"
	var mismatches,stalled,quotes,divergent,changedProjections int
	var recordedDivergent,recordedStalled int
	var lastRecordedVisual float64
	var longest,recordedLongest,runStart,recordedStart,lastAt int64
	var dropped uint64
	var lastQuote,lastVisual float64
	var havePrevious bool
	// Old traces lack ReceivedAt on the projection snapshot, but record
	// the exact accepted preview callback. Use only matching observations
	// already present in the trace; never infer a time from a quote event.
	receipts:=map[market.CandlePricePreview]int64{}
	for s.Scan(){
		var r market.MarketTraceRecord
		if err:=json.Unmarshal(s.Bytes(),&r);err!=nil{t.Fatal("invalid trace record",err)}
		counts[r.Kind]++
		dropped=max(dropped,r.Dropped)
		if r.Kind=="quote_applied"{quotes++;continue}
		if candidate&&r.Kind=="preview_received"&&r.Preview!=nil&&r.Preview.At>0{
			key:=*r.Preview
			received:=key.ReceivedAt
			if received==0{received=r.At}
			key.ReceivedAt=0
			// Bound the optional legacy observation index; reset on a
			// long capture rather than keep unbounded market history.
			if len(receipts)>=4096{clear(receipts)}
			receipts[key]=received
		}
		if r.Kind!="projection"{continue}
		if candidate&&r.Preview!=nil&&r.Preview.ReceivedAt==0{
			key:=*r.Preview
			if received:=receipts[key];received>0&&received<=r.At{
				key.ReceivedAt=received
				r.Preview=&key
			}
		}
		got,changed,err:=replayMarketProjection(r)
		if err!=nil{t.Fatal(err)}
		if got!=*r.Visual||changed!=r.Changed{mismatches++;changedProjections++}
		if lastAt>0&&r.At-lastAt>1000{runStart,recordedStart=0,0;havePrevious=false}
		validQuote:=r.Price>0&&r.EventAt>0&&r.Session=="Overnight"&&r.EventAt<=r.Now+2000&&r.EventAt>=r.Now-120000
		if validQuote&&r.Price!=got.C{
			divergent++
			if runStart==0{runStart=r.At}
			longest=max(longest,r.At-runStart)
			if havePrevious&&r.Price!=lastQuote&&got.C==lastVisual{stalled++}
		}else{runStart=0}
		if validQuote&&r.Price!=r.Visual.C{
			recordedDivergent++
			if recordedStart==0{recordedStart=r.At}
			recordedLongest=max(recordedLongest,r.At-recordedStart)
			if havePrevious&&r.Price!=lastQuote&&r.Visual.C==lastRecordedVisual{recordedStalled++}
		}else{recordedStart=0}
		if lastAt>r.At{t.Fatal("projection time rewound")}
		lastAt=r.At
		lastRecordedVisual=r.Visual.C
		lastQuote,lastVisual,havePrevious=r.Price,got.C,true
	}
	if err:=s.Err();err!=nil{t.Fatal(err)}
	t.Logf("capture=%v applied_quotes=%d divergent_projections=%d quote_changed_visual_stayed=%d dropped=%d replay_mismatches=%d",counts,quotes,divergent,stalled,dropped,mismatches)
	if counts["projection"]==0||counts["quote_applied"]==0||dropped>0{t.Fatal("inconclusive capture: missing projection/quote evidence or dropped records")}
	if candidate{
		t.Logf("candidate comparison changed=%d recorded_divergent=%d candidate_divergent=%d recorded_stalled=%d candidate_stalled=%d recorded_longest_ms=%d candidate_longest_ms=%d",changedProjections,recordedDivergent,divergent,recordedStalled,stalled,recordedLongest,longest)
	}else if mismatches>0{t.Fatal("recorded visual output differs from replay")}
}

func TestMarketDualChannelSyntheticReplay(t *testing.T){
	// Synthetic reproduction only. Legacy observations lack receive time
	// and retain the conservative guard. A validated preview from the same
	// candle subscription carries a separate local receive timestamp.
	base:=market.Bar{T:60_000,O:35.2,H:35.42,L:35.1,C:35.36,V:1000,Session:"Overnight"}
	forming:=base;forming.C=35.40
	frame:=&marketVendorForming{Bar:forming,At:75_600}
	for _,price:=range []float64{35.37,35.35,35.33}{
		preview:=market.CandlePricePreview{T:60_000,At:75_000,Price:price,Session:"Overnight"}
		r:=market.MarketTraceRecord{Symbol:"US:SOXL",Period:"1m",Bar:&base,Visual:&forming,Frame:frame,Preview:&preview,Now:76_000,VerifiedAt:70_000,ETH:true}
		got,_,err:=replayMarketProjection(r)
		if err!=nil||got.C!=35.40{t.Fatalf("legacy receipt-time gate changed, got %v %v",got,err)}
		preview.ReceivedAt=75_800
		got,_,err=replayMarketProjection(r)
		if err!=nil||got.C!=price{t.Fatalf("later received same-second preview blocked: %v %v",got,err)}
		preview.ReceivedAt=75_500
		got,_,err=replayMarketProjection(r)
		if err!=nil||got.C!=35.40{t.Fatal("older received preview accepted")}
	}
}
