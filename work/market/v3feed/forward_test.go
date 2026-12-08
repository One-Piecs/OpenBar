package v3feed

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func factorFixture()(State,FactorRecord){
	d:=Dataset{"AAPL.US","1m","regular","none","longbridge","test","date-v1"}
	i:=Interval{60000,180000}
	o:=observation(60000,"1","7")
	o.Bar.Open="10.000000000000002"
	o.Bar.High="12"
	o.Bar.Close="11"
	o.Bar.Volume=10
	f:=FactorSet{Raw:d,Interval:i,KnownAt:200000,Source:"synthetic",Evidence:"fixture",Bands:[]FactorBand{{Interval{60000,120000},"0.500"},{Interval{120000,180000},"1.0"}}}
	p:=State{Epoch:strings.Repeat("a",32),Generation:1,Checkpoint:Checkpoint{d,i,token(d,7),[]Observation{o}}}
	return p,FactorRecord{1,"forward-factor-v1:cfa796ce33841f54ea45488e1b779d2131bb8d5a47a4e5b0c523d4acd2dffb69",300000,f}
}
func factorBytes(t *testing.T,r FactorRecord)([]byte,string){
	t.Helper()
	raw,e:=json.Marshal(r)
	if e!=nil{t.Fatal(e)}
	return raw,digest(raw)
}
func TestForwardHubContract(t *testing.T){
	p,r:=factorFixture()
	raw,pin:=factorBytes(t,r)
	v,e:=projectForward(p,raw,pin,300000)
	if e!=nil||len(v.Bars)!=1||v.Dataset.Basis!=r.Basis||v.Dataset.Adjustment!="forward"||v.Coverage!="unknown"{t.Fatal(v,e)}
	b:=v.Bars[0]
	if b.Bar.Open!="5.000000000000001"||b.Bar.High!="6"||b.Bar.Low!="4.5"||b.Bar.Close!="5.5"||b.Bar.Volume!=10||
		b.Bar.Confirmed!=nil||b.Raw.CommitID!="7"||b.KnownAt!=300000||!*b.Raw.Bar.Confirmed{t.Fatal(b)}
	*b.Bar.CloseAt=1
	*b.Raw.Bar.Confirmed=false
	if *p.Checkpoint.Bars[0].Bar.CloseAt!=120000||!*p.Checkpoint.Bars[0].Bar.Confirmed||*b.Raw.Bar.CloseAt!=120000{t.Fatal("pointer alias")}
	r.Factors.Bands[0].Factor="00.50"
	_,basis,e:=normalizeFactors(r.Factors)
	if e!=nil||basis!=r.Basis{t.Fatal(basis,e)}
	// An out-of-range cursor change does not change the analytical identity.
	p.Checkpoint.Cursor=token(p.Checkpoint.Dataset,8)
	w,e:=projectForward(p,raw,pin,300001)
	if e!=nil||w.Identity!=v.Identity{t.Fatal(w,e)}
}
func TestForwardRejections(t *testing.T){
	for _,tc:=range []struct{name string; edit func(*State,*FactorRecord); cutoff int64}{
		{"before registration",func(*State,*FactorRecord){},299999},
		{"wrong scope",func(p *State,r *FactorRecord){p.Checkpoint.Dataset.Scope="other";p.Checkpoint.Cursor=token(p.Checkpoint.Dataset,7)},300000},
		{"gap",func(p *State,r *FactorRecord){r.Factors.Bands[1].Interval.Start++},300000},
		{"anchor",func(p *State,r *FactorRecord){r.Factors.Bands[1].Factor="2"},300000},
		{"future observation",func(p *State,r *FactorRecord){p.Checkpoint.Bars[0].ReceivedAt=300001},300000},
		{"cross band",func(p *State,r *FactorRecord){*p.Checkpoint.Bars[0].Bar.CloseAt=120001},300000},
		{"wrong basis",func(p *State,r *FactorRecord){r.Basis="bad"},300000},
		{"resync",func(p *State,r *FactorRecord){p.NeedsResync=true},300000},
	}{
		t.Run(tc.name,func(t *testing.T){
			p,r:=factorFixture()
			tc.edit(&p,&r)
			raw,pin:=factorBytes(t,r)
			if v,e:=projectForward(p,raw,pin,tc.cutoff);!errors.Is(e,ErrFactors)||v.Bars!=nil{t.Fatal(v,e)}
		})
	}
	p,r:=factorFixture()
	raw,_:=factorBytes(t,r)
	if _,e:=projectForward(p,raw,strings.Repeat("0",64),300000);!errors.Is(e,ErrFactors){t.Fatal(e)}
	if _,e:=multiplyDecimal("0.0000000000000000000000000000000000000001","0.0000000000000000000000000000000000000001");!errors.Is(e,ErrFactors){t.Fatal(e)}
}
func TestForwardSelectionAndPublication(t *testing.T){
	ctx:=context.Background()
	p,r:=factorFixture()
	s,e:=OpenStore(t.TempDir(),p.Checkpoint.Dataset,p.Checkpoint.Interval,10)
	if e!=nil{t.Fatal(e)}
	if e=s.save(ctx,p);e!=nil{t.Fatal(e)}
	raw,pin:=factorBytes(t,r)
	if _,e=s.SelectForward(ctx,raw,pin);!errors.Is(e,ErrStaleAnalysis){t.Fatal(e)}
	// Simulate a successful consumption admission; other tests exercise Step/WS.
	s.ready=true
	a,e:=s.SelectForward(ctx,raw,pin)
	if e!=nil{t.Fatal(e)}
	n:=0
	pub:=func()error{n++;return nil}
	if e=s.PublishForwardIfCurrent(ctx,a.Identity,pub);e!=nil||n!=1{t.Fatal(e,n)}
	r.Factors.Bands[0].Factor="0.4"
	r.Factors.KnownAt++
	r.RegisteredAt++
	r.ID++
	_,r.Basis,e=normalizeFactors(r.Factors)
	if e!=nil{t.Fatal(e)}
	raw,pin=factorBytes(t,r)
	b,e:=s.SelectForward(ctx,raw,pin)
	if e!=nil||a.Identity==b.Identity||a.Identity.Analysis!=b.Identity.Analysis||b.Bars[0].Bar.Close!="4.4"{t.Fatal(b,e)}
	if e=s.PublishForwardIfCurrent(ctx,a.Identity,pub);!errors.Is(e,ErrStaleAnalysis)||n!=1{t.Fatal(e,n)}
	if e=s.PublishForwardIfCurrent(ctx,b.Identity,pub);e!=nil||n!=2{t.Fatal(e,n)}
	if _,e=s.SelectForward(ctx,raw,"wrong");!errors.Is(e,ErrFactors){t.Fatal(e)}
	if e=s.PublishForwardIfCurrent(ctx,b.Identity,pub);!errors.Is(e,ErrStaleAnalysis)||n!=2{t.Fatal(e,n)}
	b,e=s.SelectForward(ctx,raw,pin)
	if e!=nil{t.Fatal(e)}
	p.Generation++
	p.Checkpoint.Bars[0].Revision="2"
	p.Checkpoint.Bars[0].CommitID="8"
	p.Checkpoint.Cursor=token(p.Checkpoint.Dataset,8)
	if e=s.save(ctx,p);e!=nil{t.Fatal(e)}
	if e=s.PublishForwardIfCurrent(ctx,b.Identity,pub);!errors.Is(e,ErrStaleAnalysis)||n!=2{t.Fatal(e,n)}
}
