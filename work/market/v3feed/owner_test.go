package v3feed

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestOwnerLockProcessExit(t *testing.T){
	if dir:=os.Getenv("OPENBAR_TEST_OWNER_CHILD");dir!=""{
		l,e:=AcquireOwner(dir)
		if e!=nil{t.Fatal(e)}
		defer l.Release()
		fmt.Println("owner-ready")
		time.Sleep(time.Minute)
		return
	}
	dir:=t.TempDir()
	cmd:=exec.Command(os.Args[0],"-test.run=^TestOwnerLockProcessExit$")
	cmd.Env=append(os.Environ(),"OPENBAR_TEST_OWNER_CHILD="+dir)
	pipe,e:=cmd.StdoutPipe()
	if e!=nil{t.Fatal(e)}
	cmd.Stderr=os.Stderr
	if e=cmd.Start();e!=nil{t.Fatal(e)}
	waited:=false
	defer func(){if !waited{_ = cmd.Process.Kill();_ = cmd.Wait()}}()
	ready:=make(chan string,1)
	go func(){s:=bufio.NewScanner(pipe);if s.Scan(){ready<-s.Text()}else{ready<-""}}()
	select{case line:=<-ready:if line!="owner-ready"{t.Fatal(line)};case <-time.After(10*time.Second):t.Fatal("child not ready")}
	if l,e:=AcquireOwner(dir);!errors.Is(e,ErrOwnerHeld){if l!=nil{l.Release()};t.Fatal("second owner admitted",e)}
	if e=cmd.Process.Kill();e!=nil{t.Fatal(e)}
	_ = cmd.Wait()
	waited=true
	l,e:=AcquireOwner(dir)
	if e!=nil{t.Fatal("OS did not release on exit",e)}
	if other,e:=AcquireOwner(dir);!errors.Is(e,ErrOwnerHeld){if other!=nil{other.Release()};t.Fatal(e)}
	if e=l.Release();e!=nil{t.Fatal(e)}
	if e=l.Release();e!=nil{t.Fatal(e)}
	if _,e=os.Stat(filepath.Join(dir,ownerLockName));e!=nil{t.Fatal("lock inode removed",e)}
	l,e=AcquireOwner(dir)
	if e!=nil{t.Fatal(e)}
	defer l.Release()
}

func TestOwnerLockRejectsNonregular(t *testing.T){
	dir:=t.TempDir()
	if e:=os.Mkdir(filepath.Join(dir,ownerLockName),0700);e!=nil{t.Fatal(e)}
	if l,e:=AcquireOwner(dir);e==nil||l!=nil{t.Fatal(l,e)}
}
