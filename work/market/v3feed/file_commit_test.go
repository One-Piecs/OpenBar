package v3feed

import(
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

var errInjectedCommit=errors.New("injected commit failure")

type faultCommitFile struct{
	commitFile
	stage string
}
func(f faultCommitFile)Write(b []byte)(int,error){
	switch f.stage{
	case "write":
		n,_:=f.commitFile.Write(b[:len(b)/2])
		return n,errInjectedCommit
	case "short_write":
		return f.commitFile.Write(b[:len(b)/2])
	default:return f.commitFile.Write(b)
	}
}
func(f faultCommitFile)Sync()error{
	if f.stage=="sync"{return errInjectedCommit}
	return f.commitFile.Sync()
}
func(f faultCommitFile)Close()error{
	e:=f.commitFile.Close()
	if e==nil&&f.stage=="close"{return errInjectedCommit}
	return e
}
func faultOps(stage string)*fileCommitOps{
	o:=realFileCommitOps()
	create,rename:=o.create,o.rename
	o.create=func(dir,pattern string)(commitFile,error){
		if stage=="create"{return nil,errInjectedCommit}
		f,e:=create(dir,pattern)
		if e!=nil{return nil,e}
		return faultCommitFile{f,stage},nil
	}
	o.rename=func(a,b string)error{
		if stage=="rename"{return errInjectedCommit}
		return rename(a,b)
	}
	return &o
}
func nextCommitFixture(p State)State{
	next:=p
	next.Generation++
	next.Checkpoint.Bars=append([]Observation(nil),p.Checkpoint.Bars...)
	o:=clone(next.Checkpoint.Bars[0])
	o.Revision,o.CommitID="2","8"
	o.Bar.High="14"
	next.Checkpoint.Bars[0]=o
	next.Checkpoint.Cursor=token(p.Checkpoint.Dataset,8)
	return next
}

func TestV3FileCommitFaultMatrix(t *testing.T){
	ctx:=context.Background()
	p,_:=factorFixture()
	d,i:=p.Checkpoint.Dataset,p.Checkpoint.Interval
	for _,stage:=range []string{"create","write","short_write","sync","close","rename"}{
		t.Run(stage,func(t *testing.T){
			s,e:=OpenStore(t.TempDir(),d,i,10)
			if e!=nil{t.Fatal(e)}
			if e=s.save(ctx,p);e!=nil{t.Fatal(e)}
			before,e:=os.ReadFile(s.path)
			if e!=nil{t.Fatal(e)}
			s.commitOps=faultOps(stage)
			want:=errInjectedCommit
			if stage=="short_write"{want=io.ErrShortWrite}
			if e=s.save(ctx,nextCommitFixture(p));!errors.Is(e,want){t.Fatal(e)}
			got,ok,e:=s.Load(ctx)
			if e!=nil||!ok||!reflect.DeepEqual(p,got){t.Fatal(got,e)}
			after,e:=os.ReadFile(s.path)
			if e!=nil||string(before)!=string(after){t.Fatal("checkpoint modified",e)}
			if tmp,e:=filepath.Glob(filepath.Join(filepath.Dir(s.path),".v3-checkpoint-*"));e!=nil||len(tmp)!=0{t.Fatal("temporary leak",tmp,e)}
			s.commitOps=nil
			if e=s.save(ctx,nextCommitFixture(p));e!=nil{t.Fatal(e)}

			j,_,_:=journalWSFixture(t)
			old,hash,e:=j.Export(ctx)
			if e!=nil{t.Fatal(e)}
			j.commitOps=faultOps(stage)
			data,r,e:=j.load(ctx)
			if e!=nil{t.Fatal(e)}
			page:=eventPage{Dataset:d,Cursor:token(d,8),Events:[]event{{"8","bar.revised",nextCommitFixture(p).Checkpoint.Bars[0]}}}
			if e=j.commit(ctx,&data,&r,journalRecord{Kind:"revision_page",Page:&page});!errors.Is(e,want){t.Fatal(e)}
			if r.frame.Sequence!=1||r.frame.State.Checkpoint.Cursor!=p.Checkpoint.Cursor||len(data.Records)!=1{t.Fatal("failed journal adoption")}
			after,fp,e:=j.Export(ctx)
			if e!=nil||hash!=fp||string(old)!=string(after){t.Fatal("journal modified",e)}
			if tmp,e:=filepath.Glob(filepath.Join(filepath.Dir(j.path),".v3-journal-*"));e!=nil||len(tmp)!=0{t.Fatal("temporary leak",tmp,e)}
			j.commitOps=nil
			if e=j.commit(ctx,&data,&r,journalRecord{Kind:"revision_page",Page:&page});e!=nil||r.frame.Sequence!=2{t.Fatal(r,e)}
		})
	}
}

// os.Exit skips all Go defers, modeling abrupt process termination at
// the exact rename boundary (not power loss or disk-controller behavior).
func TestV3CommitProcessExit(t *testing.T){
	ctx:=context.Background()
	p,_:=factorFixture()
	d,i:=p.Checkpoint.Dataset,p.Checkpoint.Interval
	if dir:=os.Getenv("OPENBAR_TEST_COMMIT_DIR");dir!=""{
		owner,e:=AcquireOwner(dir)
		if e!=nil{t.Fatal(e)}
		defer owner.Release()
		ops:=realFileCommitOps()
		rename:=ops.rename
		ops.rename=func(a,b string)error{
			if os.Getenv("OPENBAR_TEST_COMMIT_PHASE")=="before"{os.Exit(73)}
			if e:=rename(a,b);e!=nil{return e}
			os.Exit(73)
			return nil
		}
		if os.Getenv("OPENBAR_TEST_COMMIT_KIND")=="checkpoint"{
			s,e:=OpenStore(dir,d,i,10)
			if e!=nil{t.Fatal(e)}
			s.commitOps=&ops
			if e=s.save(ctx,nextCommitFixture(p));e!=nil{t.Fatal(e)}
		}else{
			j,_,e:=ResumeJournal(ctx,dir)
			if e!=nil{t.Fatal(e)}
			j.commitOps=&ops
			data,r,e:=j.load(ctx)
			if e!=nil{t.Fatal(e)}
			page:=eventPage{Dataset:d,Cursor:token(d,8),Events:[]event{{"8","bar.revised",nextCommitFixture(p).Checkpoint.Bars[0]}}}
			if e=j.commit(ctx,&data,&r,journalRecord{Kind:"revision_page",Page:&page});e!=nil{t.Fatal(e)}
		}
		t.Fatal("exit hook not reached")
	}
	for _,kind:=range []string{"checkpoint","journal"}{
		for _,phase:=range []string{"before","after"}{
			t.Run(kind+"/"+phase,func(t *testing.T){
				dir:=t.TempDir()
				if kind=="checkpoint"{
					s,e:=OpenStore(dir,d,i,10)
					if e!=nil{t.Fatal(e)}
					if e=s.save(ctx,p);e!=nil{t.Fatal(e)}
				}else{
					j,e:=OpenJournal(dir,d,i,10)
					if e!=nil{t.Fatal(e)}
					data:=journalData{Epoch:p.Epoch,Dataset:d,Interval:i,MaxBars:10}
					var r journalReplay
					if e=j.commit(ctx,&data,&r,journalRecord{Kind:"snapshot",Snapshot:&p.Checkpoint});e!=nil{t.Fatal(e)}
				}
				child,cancel:=context.WithTimeout(ctx,20*time.Second)
				defer cancel()
				cmd:=exec.CommandContext(child,os.Args[0],"-test.run=^TestV3CommitProcessExit$")
				cmd.Env=append(os.Environ(),"OPENBAR_TEST_COMMIT_DIR="+dir,"OPENBAR_TEST_COMMIT_KIND="+kind,"OPENBAR_TEST_COMMIT_PHASE="+phase)
				out,e:=cmd.CombinedOutput()
				var exit *exec.ExitError
				if !errors.As(e,&exit)||exit.ExitCode()!=73{t.Fatal(e,string(out))}
				owner,e:=AcquireOwner(dir)
				if e!=nil{t.Fatal("owner not released",e)}
				defer owner.Release()
				want:=p
				if phase=="after"{want=nextCommitFixture(p)}
				if kind=="checkpoint"{
					s,e:=OpenStore(dir,d,i,10)
					if e!=nil{t.Fatal(e)}
					got,ok,e:=s.Load(ctx)
					if e!=nil||!ok||!reflect.DeepEqual(got,want){t.Fatal(got,e)}
				}else{
					_,got,_,_,e:=ReadJournalSnapshot(ctx,dir)
					if e!=nil||got.Sequence!=int(want.Generation)||!reflect.DeepEqual(got.State,want){t.Fatal(got,e)}
				}
			})
		}
	}
}
