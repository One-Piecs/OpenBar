// Package v3child supervises an explicitly selected, verified V3 child.
// It never discovers, adopts, authorizes, restarts or replaces another owner.
package v3child

import (
	"context"
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sync"
	"time"
)
const Base = "http://127.0.0.1:44131"
const MaxBinary = 256<<20
var hex64=regexp.MustCompile(`^[0-9a-f]{64}$`)
var hex40=regexp.MustCompile(`^[0-9a-f]{40}$`)

type Options struct{Binary,SHA256,Config,Commit string}
type Child struct{
	token string
	cmd *exec.Cmd
	pipe io.WriteCloser
	done chan struct{}
	once sync.Once
	stopErr error
	waitErr error // written before done is closed
}
func(c *Child) Token()string{return c.token}
func(c *Child) Done()<-chan struct{}{return c.done}

func stage(o Options)(string,string,error){
	if !filepath.IsAbs(o.Config)||!hex40.MatchString(o.Commit){return "","",errors.New("absolute config and pinned source required")}
	if o.Binary==""{
		digest,ok:=BundleDigest()
		if !ok||o.SHA256!=""{return "","",errors.New("verified embedded V3 binary unavailable")}
		return stageReader(bytes.NewReader(bundledBinary),int64(len(bundledBinary)),digest)
	}
	if !filepath.IsAbs(o.Binary)||!hex64.MatchString(o.SHA256){return "","",errors.New("absolute binary path and trusted digest required")}
	st,e:=os.Lstat(o.Binary)
	if e!=nil||!st.Mode().IsRegular()||st.Size()<1||st.Size()>MaxBinary{return "","",errors.New("invalid V3 child binary")}
	in,e:=os.Open(o.Binary);if e!=nil{return "","",errors.New("cannot open V3 child binary")};defer in.Close()
	now,e:=in.Stat();if e!=nil||!os.SameFile(st,now){return "","",errors.New("child binary changed")}
	return stageReader(in,st.Size(),o.SHA256)
}
func stageReader(in io.Reader,size int64,digest string)(string,string,error){
	if size<1||size>MaxBinary||!hex64.MatchString(digest){return "","",errors.New("invalid V3 payload")}
	dir,e:=os.MkdirTemp("","openbar-v3-child-");if e!=nil{return "","",errors.New("cannot create private child directory")}
	ok:=false;defer func(){if !ok{os.RemoveAll(dir)}}()
	name:="longbridge-hub-v3";if runtime.GOOS=="windows"{name+=".exe"}
	dest:=filepath.Join(dir,name)
	out,e:=os.OpenFile(dest,os.O_WRONLY|os.O_CREATE|os.O_EXCL,0600);if e!=nil{return "","",e}
	h:=sha256.New()
	n,e:=io.Copy(io.MultiWriter(out,h),io.LimitReader(in,MaxBinary+1))
	closeErr:=out.Close()
	if e!=nil||closeErr!=nil||n!=size||hex.EncodeToString(h.Sum(nil))!=digest{return "","",errors.New("child binary digest mismatch")}
	if e=os.Chmod(dest,0700);e!=nil{return "","",e}
	ok=true;return dir,dest,nil
}

func validVersion(raw []byte,commit string)bool{
	var v struct{
		Module,Goos,Goarch,Cgo,Commit string
		Schema int
		FactorSchema int `json:"factor_schema"`
		Profile bool `json:"profile_extension"`
		Patch string `json:"profile_patch_sha256"`
	}
	return len(raw)<=16384&&json.Unmarshal(raw,&v)==nil&&v.Module=="github.com/One-Piecs/longbridge-hub/v3/live"&&
		v.Goos==runtime.GOOS&&v.Goarch==runtime.GOARCH&&v.Cgo=="0"&&v.Commit==commit&&
		v.Schema==6&&v.FactorSchema==1&&v.Profile&&hex64.MatchString(v.Patch)
}

func Start(ctx context.Context,o Options)(*Child,error){
	dir,binary,e:=stage(o);if e!=nil{return nil,e}
	owned:=false;defer func(){if !owned{os.RemoveAll(dir)}}()
	verifyCtx,cancel:=context.WithTimeout(ctx,5*time.Second)
	raw,e:=exec.CommandContext(verifyCtx,binary,"version").Output();cancel()
	if e!=nil||!validVersion(raw,o.Commit){return nil,errors.New("V3 child version identity mismatch")}
	if e=ctx.Err();e!=nil{return nil,e}
	var secret [32]byte
	if _,e=rand.Read(secret[:]);e!=nil{return nil,e}
	token:=hex.EncodeToString(secret[:])
	cmd:=exec.Command(binary,"serve-child","--env-file",o.Config)
	// The child gets only its managed config plus the stdin token. Managed
	// keys are cleared by Hub before startup; do not put secrets in argv.
	cmd.Stdout=io.Discard;cmd.Stderr=io.Discard
	c,e:=launch(cmd,token,func(){os.RemoveAll(dir)})
	if e!=nil{return nil,e}
	owned=true
	if e=c.waitReady(ctx,Base);e!=nil{_ = c.Stop();return nil,e}
	return c,nil
}

func launch(cmd *exec.Cmd,token string,cleanup func())(*Child,error){
	pipe,e:=cmd.StdinPipe();if e!=nil{return nil,e}
	if e=cmd.Start();e!=nil{pipe.Close();return nil,e}
	c:=&Child{cmd:cmd,pipe:pipe,token:token,done:make(chan struct{})}
	go func(){c.waitErr=cmd.Wait();cleanup();close(c.done)}()
	if _,e=io.WriteString(pipe,token+"\n");e!=nil{_ = c.Stop();return nil,errors.New("V3 child pipe failed")}
	return c,nil
}

func(c *Child) waitReady(ctx context.Context,base string)error{
	t:=&http.Transport{Proxy:nil}
	defer t.CloseIdleConnections()
	client:=&http.Client{Transport:t,Timeout:750*time.Millisecond,CheckRedirect:func(*http.Request,[]*http.Request)error{return http.ErrUseLastResponse}}
	ticker:=time.NewTicker(150*time.Millisecond);defer ticker.Stop()
	for {
		select{case <-c.done:return errors.New("V3 child exited before readiness");case <-ctx.Done():return errors.New("V3 child startup deadline");default:}
		if ready(ctx,client,base,c.token){
			select{case <-c.done:return errors.New("V3 child exited");default:return nil}
		}
		select{case <-ctx.Done():return errors.New("V3 child startup deadline");case <-c.done:return errors.New("V3 child exited before readiness");case <-ticker.C:}
	}
}
func ready(ctx context.Context,client *http.Client,base,token string)bool{
	read:=func(path string,auth bool)(map[string]json.RawMessage,bool){
		req,e:=http.NewRequestWithContext(ctx,http.MethodGet,base+path,nil);if e!=nil{return nil,false}
		if auth{req.Header.Set("Authorization","Bearer "+token)}
		resp,e:=client.Do(req);if e!=nil{return nil,false};defer resp.Body.Close()
		if resp.StatusCode!=200{return nil,false}
		raw,e:=io.ReadAll(io.LimitReader(resp.Body,16385));if e!=nil||len(raw)>16384{return nil,false}
		var v map[string]json.RawMessage
		if json.Unmarshal(raw,&v)!=nil{return nil,false}
		return v,true
	}
	health,ok:=read("/health",false);if !ok||len(health)!=1{return false}
	var h,s string
	if json.Unmarshal(health["status"],&h)!=nil{return false}
	status,ok:=read("/v3/status",true)
	if !ok||json.Unmarshal(status["status"],&s)!=nil||
		!((h=="running"&&s=="ok")||(h=="auth_required"&&s=="auth_required")){return false}
	for _,k:=range []string{"clients","desired_symbols","upstream_symbols","limit","epoch"}{
		var n int64
		raw:=status[k]
		if len(raw)==0||string(raw)=="null"||json.Unmarshal(raw,&n)!=nil||n<0{return false}
	}
	return true
}

// Close the dedicated parent pipe first. Escalate only if the child fails
// to exit in the bounded graceful shutdown window. No process-name kill.
func(c *Child) Stop()error{
	if c==nil{return nil}
	c.once.Do(func(){
		_ = c.pipe.Close()
		select{case <-c.done:if c.waitErr!=nil{c.stopErr=fmt.Errorf("V3 child exited unsuccessfully")};return;case <-time.After(12*time.Second):}
		_ = c.cmd.Process.Kill()
		select{
		case <-c.done:c.stopErr=fmt.Errorf("V3 child required forced termination")
		case <-time.After(3*time.Second):c.stopErr=fmt.Errorf("V3 child exit not confirmed")
		}
	})
	return c.stopErr
}
