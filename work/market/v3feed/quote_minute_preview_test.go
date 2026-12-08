package v3feed

import(
	"testing"
	"time"
)
func TestQuoteMinutePreviewNotOHLCV(t *testing.T){
	start:=int64(1800000000000)
	at:=func(ms int64)time.Time{return time.UnixMilli(ms)}
	q:=Quote{Symbol:"AAPL.US",Source:"longbridge",Session:"regular",Quality:"unknown"}
	var p QuoteMinutePreview
	for i,v:=range []string{"100","105","98","103"}{
		q.Last=v;q.EventAt=start+int64(i+1)*1000;q.ReceivedAt=q.EventAt+100
		if !p.Observe(q,at(q.ReceivedAt)){t.Fatal(i,p)}
	}
	if p.First!=100||p.High!=105||p.Low!=98||p.Last!=103||p.Samples!=4{t.Fatal(p)}
	if !p.Observe(q,at(q.ReceivedAt))||p.Samples!=4{t.Fatal("duplicate",p)}
	if p.Visible(q.Symbol,at(q.EventAt+15001))||p.Visible("MSFT.US",at(q.ReceivedAt))||p.Visible(q.Symbol,at(start+60000)){t.Fatal("stale/foreign preview")}
	old:=q;old.EventAt--
	if p.Observe(old,at(q.ReceivedAt))||p.Symbol!=""{t.Fatal("regression",p)}
	q.EventAt=start+61000;q.ReceivedAt=q.EventAt+100;q.Last="101"
	if !p.Observe(q,at(q.ReceivedAt))||p.Samples!=1||p.High!=101||p.Low!=101{t.Fatal("new minute",p)}
	q.Session="overnight"
	if p.Observe(q,at(q.ReceivedAt))||p.Symbol!=""{t.Fatal("overnight",p)}
	q.Session="regular";q.Quality="delayed"
	if p.Observe(q,at(q.ReceivedAt)){t.Fatal("delayed")}
}
