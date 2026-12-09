package main

import(
	"context"
	"math"
	"strconv"
	"time"

	"candle/market"
	"candle/market/v3feed"
	"github.com/egoist/mygo/ui"
)

func(s *v3ChartSession)readProvisionalTicket(ctx context.Context,state *v3feed.ProvisionalState)(v3feed.DisplayTicket,error){
	if !s.rawMinute||s.interval!="1m"||s.prior.Dataset.Session!="regular"{return v3feed.DisplayTicket{},v3feed.ErrInvalid}
	if e:=s.client.FetchProvisional(ctx,state,s.prior.Dataset);e!=nil{return v3feed.DisplayTicket{},e}
	ticket,_:=state.Ticket(s.prior,time.Now())
	return ticket,nil
}

func(a *application)publishProvisionalTicket(ctx context.Context,f *sharedFeed,t v3feed.DisplayTicket){
	a.post(func(){
		if ctx.Err()!=nil||a.feeds[f.key]!=f{return}
		if f.v3ProvisionalRevoked.Load(){f.v3Provisional=v3feed.DisplayTicket{};return}
		f.v3Provisional=t
	})
}

// No change to ordinary bars, generation, scale, hit testing or indicators.
func(a *application)provisionalForDraw(bars []market.Bar,now time.Time)(v3feed.ProvisionalCandle,bool){
	var zero v3feed.ProvisionalCandle
	if !a.v3SnapshotChart()||!a.liveOverlayAllowed(bars){return zero,false}
	f:=a.share
	if f.ctx.Err()!=nil||f.v3ProvisionalRevoked.Load()||a.feeds[f.key]!=f||len(f.v3Bars)==0||!a.useV3Hub(a.symbol){return zero,false}
	v:=f.feed.(v3ChartFeed)
	if v.intradayAdjustment=="forward"{return zero,false}
	t:=f.v3Provisional
	sym,e:=v3ChartSymbol(a.symbol)
	if e!=nil||t.Reference.Symbol!=sym||t.Reference.Basis!="date-v1"||t.Reference.Adjustment!="none"||t.Reference.Period!="1m"||t.Reference.Session!="regular"||t.Reference.Source!="longbridge"||t.Reference.Scope==""{return zero,false}
	if v.expectedScope!=""&&t.Reference.Scope!=v.expectedScope{return zero,false}
	ms:=now.UnixMilli()
	c:=t.Candle
	last:=f.v3Bars[len(f.v3Bars)-1].T
	if t.ExpiresAt<=ms||c.ReceivedAt>ms||ms-c.ReceivedAt>15000||c.OpenAt!=ms/60000*60000||c.OpenAt!=last+60000||bars[len(bars)-1].T!=last{return zero,false}
	if f.v3ProvisionalRevoked.Load(){return zero,false}
	return c,true
}

func(a *application)drawV3Provisional(p *ui.Painter,r ui.Rect,k palette,bars []market.Bar,x func(int)float32,y func(float64)float32,bw,px float32)bool{
	c,ok:=a.provisionalForDraw(bars,time.Now())
	if !ok{return false}
	var values [4]float64
	for i,s:=range []string{c.Open,c.High,c.Low,c.Close}{
		v,e:=strconv.ParseFloat(s,64)
		if e!=nil||v<=0||math.IsNaN(v)||math.IsInf(v,0){return false}
		values[i]=v
	}
	o,h,l,close:=values[0],values[1],values[2],values[3]
	if !validLivePriceRange(o,h,l,close){return false}
	xx:=x(len(bars))
	w:=max(3*px,min(bw,12))
	top,bot:=y(h),y(l)
	if !finiteDisplayCoord(xx)||!finiteDisplayCoord(w)||!finiteDisplayCoord(top)||!finiteDisplayCoord(bot)||top>bot||xx-w/2<r.X||xx+w/2>r.X+r.W||top<r.Y+10||bot>r.Y+r.H-10{return false}
	col:=k.amber
	p.Line(xx,top,xx,bot,px,col)
	t,b:=y(max(o,close)),y(min(o,close))
	if !finiteDisplayCoord(t)||!finiteDisplayCoord(b)||t<top||b>bot||t>b{return false}
	box:=ui.Rect{X:xx-w/2,Y:t,W:w,H:max(px,b-t)}
	p.Fill(box,col.Alpha(0.15),0)
	outline(p,box,px,col)
	label(p,xx,min(r.Y+r.H-10,max(r.Y+10,top-10)),span("Provisional",10,col,600),alignCenter)
	return true
}
