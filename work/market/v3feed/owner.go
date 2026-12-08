package v3feed

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
)

var ErrOwnerHeld = errors.New("V3 directory owner lock held")
const ownerLockName = "v3-owner.lock"

// OwnerLock is a cooperative, nonblocking OS advisory lock. The persistent
// lock file is never deleted by OpenBar; the OS releases the lease on process
// exit. Only trusted private local directories/filesystems are supported.
// Low-level Store/Journal users must hold the lease for their full ownership
// lifetime; CLI owners do this automatically.
type OwnerLock struct{
	mu sync.Mutex
	f *os.File
}

func AcquireOwner(dir string)(*OwnerLock,error){
	if dir==""{return nil,ErrInvalid}
	abs,e:=filepath.Abs(dir)
	if e!=nil{return nil,e}
	st,e:=os.Lstat(abs)
	if e!=nil{return nil,e}
	if !st.IsDir(){return nil,ErrInvalid}
	path:=filepath.Join(abs,ownerLockName)
	if st,e=os.Lstat(path);e==nil&&!st.Mode().IsRegular(){return nil,ErrInvalid}else if e!=nil&&!errors.Is(e,os.ErrNotExist){return nil,e}
	f,e:=os.OpenFile(path,os.O_CREATE|os.O_RDWR,0600)
	if e!=nil{return nil,e}
	closeOnError:=true
	defer func(){if closeOnError{_ = f.Close()}}()
	actual,e:=f.Stat()
	if e!=nil{return nil,e}
	entry,e:=os.Lstat(path)
	if e!=nil{return nil,e}
	if !entry.Mode().IsRegular()||!actual.Mode().IsRegular()||!os.SameFile(entry,actual){return nil,ErrInvalid}
	if e=tryOwnerLock(f);e!=nil{return nil,e}
	closeOnError=false
	return &OwnerLock{f:f},nil
}

// Release is idempotent and does not unlink the locked inode.
func(l *OwnerLock)Release()error{
	if l==nil{return nil}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f==nil{return nil}
	f:=l.f
	l.f=nil
	unlockOwner(f)
	return f.Close()
}
