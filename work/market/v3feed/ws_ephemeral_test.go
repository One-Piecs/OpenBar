package v3feed

import (
	"context"
	"errors"
	"testing"
)

func TestEphemeralWSDrainAckAndFailure(t *testing.T){
	_,c,p:=wsFixture(t)
	prior:=p.Checkpoint
	for _,fail:=range []bool{false,true}{
		peer:=&fakeRevision{page:eventPage{Dataset:prior.Dataset,Cursor:token(prior.Dataset,2),Events:[]event{{"2","bar.revised",observation(60000,"2","2")}}}}
		acks:=0
		peer.onAck=func(cursor string)error{
			acks++
			if cursor!=token(prior.Dataset,2){t.Fatal(cursor)}
			if fail{return errReconnect}
			return nil
		}
		u,e:=c.drainRevisionWS(context.Background(),prior,4,func(_ context.Context,got Checkpoint)(revisionConnection,error){
			if got.Cursor!=prior.Cursor{t.Fatal(got.Cursor)}
			return peer,nil
		})
		if acks!=1||!peer.closed||prior.Bars[0].Revision!="1"{t.Fatal("mutated input or leaked connection")}
		if fail{
			if !errors.Is(e,errReconnect)||u.Checkpoint.Cursor!=""{t.Fatal(u,e)}
		}else if e!=nil||!u.Invalidate||u.More||u.Checkpoint.Bars[0].Revision!="2"{t.Fatal(u,e)}
	}
}
