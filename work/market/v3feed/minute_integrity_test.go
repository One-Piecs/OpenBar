package v3feed

import (
	"errors"
	"testing"
)

// The same raw revision gate serves HTTP polling and WebSocket drains.
// A whole page is rejected before any insertion/correction becomes visible.
func TestMinuteIntegrityRevisionAndRollingSnapshot(t *testing.T){
	d:=fixture()
	old:=observation(60000,"1","5")
	p:=Checkpoint{d,Interval{0,180000},token(d,5),[]Observation{old}}
	c:=Client{maxBars:10}
	add:=observation(120000,"1","6")
	for _,flag:=range []*bool{nil,new(bool)}{
		bad:=clone(old)
		bad.Revision,bad.CommitID="2","7"
		bad.ReceivedAt++
		bad.Bar.Confirmed=flag
		bad.Bar.Volume=1
		u,e:=c.apply(p,eventPage{d,token(d,7),[]event{{"6","bar.observed",add},{"7","bar.revised",bad}},false})
		if !errors.Is(e,ErrInvalid)||u.Checkpoint.Bars!=nil||len(p.Bars)!=1||p.Bars[0].Revision!="1"{t.Fatal(u,e)}
		n:=Checkpoint{d,Interval{0,240000},token(d,7),[]Observation{bad,add}}
		if !errors.Is(ValidateRollingSnapshot(p,n),ErrResync){t.Fatal("rolling downgrade admitted")}
	}
	correction:=clone(old)
	correction.Revision,correction.CommitID="2","7"
	correction.ReceivedAt++
	correction.Bar.High="10.5"
	correction.Bar.Low="9.5"
	correction.Bar.Volume=1
	u,e:=c.apply(p,eventPage{d,token(d,7),[]event{{"6","bar.observed",add},{"7","bar.revised",correction}},false})
	if e!=nil||len(u.Checkpoint.Bars)!=2||u.Checkpoint.Bars[0].Bar.Volume!=1||u.Checkpoint.Bars[0].Bar.High!="10.5"{t.Fatal(u,e)}
	n:=u.Checkpoint;n.Interval.End=240000
	if e=ValidateRollingSnapshot(p,n);e!=nil{t.Fatal(e)}
	// A later snapshot may not drop a row from its overlapping interval.
	n.Bars=n.Bars[1:]
	if !errors.Is(ValidateRollingSnapshot(p,n),ErrResync){t.Fatal("shortened history admitted")}
	// Higher version numbers alone cannot make an earlier receipt current.
	stale:=clone(correction);stale.ReceivedAt=old.ReceivedAt-1
	if _,e=c.apply(p,eventPage{d,token(d,7),[]event{{"7","bar.revised",stale}},false});!errors.Is(e,ErrInvalid){t.Fatal(e)}
}
