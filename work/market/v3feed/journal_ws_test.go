package v3feed

import (
	"context"
	"errors"
	"os"
	"strconv"
	"testing"
	"time"
)

func journalWSFixture(t *testing.T)(*Journal,*Client,State){
	t.Helper()
	p,_:=factorFixture()
	j,e:=OpenJournal(t.TempDir(),p.Checkpoint.Dataset,p.Checkpoint.Interval,10)
	if e!=nil{t.Fatal(e)}
	d:=journalData{Epoch:p.Epoch,Dataset:p.Checkpoint.Dataset,Interval:p.Checkpoint.Interval,MaxBars:10}
	var r journalReplay
	if e=j.commit(context.Background(),&d,&r,journalRecord{Kind:"snapshot",Snapshot:&p.Checkpoint});e!=nil{t.Fatal(e)}
	return j,&Client{maxBars:10},p
}

func TestJournalWSAckLossAndPageBoundary(t *testing.T){
	ctx:=context.Background()
	j,c,p:=journalWSFixture(t)
	d:=p.Checkpoint.Dataset
	calls:=0
	var peers []*fakeRevision
	dial:=func(_ context.Context,prior Checkpoint)(revisionConnection,error){
		calls++
		f:=&fakeRevision{}
		peers=append(peers,f)
		switch calls{
		case 1:
			if prior.Cursor!=token(d,7){t.Fatal(prior.Cursor)}
			events:=make([]event,wsPageLimit)
			for i:=range events{
				n:=strconv.Itoa(i+8)
				events[i]=event{n,"bar.observed",observation(180000+int64(i),"1",n)}
			}
			f.page=eventPage{Dataset:d,Cursor:token(d,int64(wsPageLimit+7)),Events:events,More:true}
			f.onAck=func(cursor string)error{
				_,r,e:=j.load(ctx)
				if e!=nil||r.frame.Sequence!=2||r.frame.State.Checkpoint.Cursor!=cursor||r.frame.State.Generation!=1||!r.frame.More{t.Fatal(r,e)}
				return errReconnect
			}
		case 2:
			if prior.Cursor!=token(d,int64(wsPageLimit+7)){t.Fatal("lost committed cursor",prior.Cursor)}
			f.page=eventPage{Dataset:d,Cursor:prior.Cursor,Events:[]event{}}
			f.onAck=func(cursor string)error{
				_,r,e:=j.load(ctx)
				if e!=nil||r.frame.Sequence!=3||r.frame.State.Checkpoint.Cursor!=cursor{t.Fatal(r,e)}
				return nil
			}
		default:t.Fatal("too many sessions")
		}
		return f,nil
	}
	v,stats,e:=j.captureWS(ctx,c,2,1,time.Millisecond,dial)
	if e!=nil||stats!=(JournalWSStats{2,2,1})||v.Sequence!=3||v.More{t.Fatal(v,stats,e)}
	for _,f:=range peers{if !f.closed{t.Fatal("socket leaked")}}
	raw,pin,e:=j.Export(ctx)
	if e!=nil{t.Fatal(e)}
	early,e:=ReplayJournal(ctx,raw,pin,2)
	if e!=nil||!early.More||early.Kind!="ws_revision_page"||early.State.Checkpoint.Cursor!=token(d,int64(wsPageLimit+7)){t.Fatal(early,e)}
	_,_,e=j.captureWS(ctx,c,1,1,time.Millisecond,func(context.Context,Checkpoint)(revisionConnection,error){return nil,ErrResync})
	if !errors.Is(e,ErrResync){t.Fatal(e)}
	raw,pin,e=j.Export(ctx)
	if e!=nil{t.Fatal(e)}
	last,e:=ReplayJournal(ctx,raw,pin,0)
	if e!=nil||!last.State.NeedsResync||last.Sequence!=4{t.Fatal(last,e)}
}

func TestJournalWSNoAckOnFailedCommit(t *testing.T){
	ctx:=context.Background()
	j,c,p:=journalWSFixture(t)
	d:=p.Checkpoint.Dataset
	before,pin,e:=j.Export(ctx)
	if e!=nil{t.Fatal(e)}
	calls,acks:=0,0
	dial:=func(context.Context,Checkpoint)(revisionConnection,error){
		calls++
		if e:=os.Rename(j.path,j.path+".backup");e!=nil{t.Fatal(e)}
		if e:=os.Mkdir(j.path,0700);e!=nil{t.Fatal(e)}
		return &fakeRevision{page:eventPage{Dataset:d,Cursor:token(d,8),Events:[]event{{"8","bar.revised",observation(60000,"2","8")}}},onAck:func(string)error{acks++;return nil}},nil
	}
	v,stats,e:=j.captureWS(ctx,c,3,1,time.Millisecond,dial)
	if !errors.Is(e,ErrJournal)||v.Sequence!=0||stats.CommittedRecords!=0||acks!=0||calls!=1{t.Fatal(v,stats,e,acks,calls)}
	if e=os.Remove(j.path);e!=nil{t.Fatal(e)}
	if e=os.Rename(j.path+".backup",j.path);e!=nil{t.Fatal(e)}
	after,hash,e:=j.Export(ctx)
	if e!=nil||hash!=pin||string(after)!=string(before){t.Fatal("failed write altered journal",e)}
}
