package v3feed

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
)

// Small per-owner seam for deterministic filesystem fault tests. Production
// uses the default OS functions. No global hooks or environment-driven faults.
type commitFile interface{
	io.Writer
	Sync() error
	Close() error
	Name() string
}
type fileCommitOps struct{
	create func(string,string)(commitFile,error)
	rename func(string,string)error
}

func realFileCommitOps()fileCommitOps{
	return fileCommitOps{
		create:func(dir,pattern string)(commitFile,error){return os.CreateTemp(dir,pattern)},
		rename:os.Rename,
	}
}

// replaceV3File writes one complete record. A nil return means rename
// succeeded, even if cancellation happened afterwards. This is not a
// filesystem-independent power-loss guarantee (no parent-directory sync).
func replaceV3File(ctx context.Context,path,prefix string,raw []byte,invalid error,ops *fileCommitOps)error{
	if e:=ctx.Err();e!=nil{return e}
	if st,e:=os.Lstat(path);e==nil&&!st.Mode().IsRegular(){return invalid}else if e!=nil&&!errors.Is(e,os.ErrNotExist){return e}
	o:=realFileCommitOps()
	if ops!=nil{o=*ops}
	f,e:=o.create(filepath.Dir(path),prefix)
	if e!=nil{return e}
	defer os.Remove(f.Name())
	defer f.Close()
	n,e:=f.Write(raw)
	if e!=nil{return e}
	if n!=len(raw){return io.ErrShortWrite}
	if e=f.Sync();e!=nil{return e}
	if e=f.Close();e!=nil{return e}
	if e=ctx.Err();e!=nil{return e}
	return o.rename(f.Name(),path)
}
