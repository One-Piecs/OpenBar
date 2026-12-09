package v3child

import(
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)
func TestChildStageDigestAndVersion(t *testing.T){
	dir:=t.TempDir()
	p:=filepath.Join(dir,"binary");raw:=[]byte("fixture executable")
	if e:=os.WriteFile(p,raw,0600);e!=nil{t.Fatal(e)}
	h:=sha256.Sum256(raw)
	o:=Options{p,hex.EncodeToString(h[:]),filepath.Join(dir,"config"),strings.Repeat("a",40)}
	stageDir,binary,e:=stage(o);if e!=nil{t.Fatal(e)};defer os.RemoveAll(stageDir)
	got,e:=os.ReadFile(binary);if e!=nil||string(got)!=string(raw){t.Fatal(e)}
	o.SHA256=strings.Repeat("0",64)
	if _,_,e=stage(o);e==nil{t.Fatal("bad digest accepted")}
	v:=map[string]any{"module":"github.com/One-Piecs/longbridge-hub/v3/live","goos":runtime.GOOS,"goarch":runtime.GOARCH,"cgo":"0","commit":o.Commit,"schema":6,"factor_schema":1,"profile_extension":true,"profile_patch_sha256":strings.Repeat("b",64)}
	b,_:=json.Marshal(v);if !validVersion(b,o.Commit){t.Fatal("valid version rejected")}
	v["profile_extension"]=false;b,_=json.Marshal(v);if validVersion(b,o.Commit){t.Fatal("stock build accepted")}
}
func TestChildReadyRequiresIndependentToken(t *testing.T){
	token:=strings.Repeat("a",64)
	s:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		if r.URL.Path=="/health"{io.WriteString(w,`{"status":"auth_required"}`);return}
		if r.Header.Get("Authorization")!="Bearer "+token{w.WriteHeader(401);return}
		io.WriteString(w,`{"status":"auth_required","clients":0,"desired_symbols":0,"upstream_symbols":0,"limit":0,"epoch":0}`)
	}))
	defer s.Close()
	if !ready(context.Background(),s.Client(),s.URL,token)||ready(context.Background(),s.Client(),s.URL,strings.Repeat("b",64)){t.Fatal("readiness identity not enforced")}
}
func TestChildPipeHelper(t *testing.T){
	if os.Getenv("OPENBAR_CHILD_FIXTURE")!="1"{return}
	b:=make([]byte,65);if _,e:=io.ReadFull(os.Stdin,b);e!=nil||string(b)!=strings.Repeat("a",64)+"\n"{os.Exit(3)}
	if _,e:=io.Copy(io.Discard,os.Stdin);e!=nil{os.Exit(4)}
	os.Exit(0)
}
func TestChildSupervisedExit(t *testing.T){
	cmd:=exec.Command(os.Args[0],"-test.run=^TestChildPipeHelper$")
	cmd.Env=append(os.Environ(),"OPENBAR_CHILD_FIXTURE=1")
	c,e:=launch(cmd,strings.Repeat("a",64),func(){});if e!=nil{t.Fatal(e)}
	defer c.Stop()
	select{case <-c.Done():t.Fatal("child exited early");default:}
	if e=c.Stop();e!=nil{t.Fatal(e)}
	select{case <-c.Done():case <-time.After(time.Second):t.Fatal("child not reaped")}
}


func TestBundledPayloadDigest(t *testing.T){
	oldBytes,oldDigest:=bundledBinary,bundledSHA256
	defer func(){bundledBinary,bundledSHA256=oldBytes,oldDigest}()
	bundledBinary=[]byte("embedded test bytes")
	h:=sha256.Sum256(bundledBinary)
	bundledSHA256=hex.EncodeToString(h[:])
	if got,ok:=BundleDigest();!ok||got!=bundledSHA256{t.Fatal("valid payload rejected")}
	o:=Options{Config:filepath.Join(t.TempDir(),"hub.env"),Commit:strings.Repeat("a",40)}
	dir,file,e:=stage(o);if e!=nil{t.Fatal(e)};defer os.RemoveAll(dir)
	b,e:=os.ReadFile(file);if e!=nil||string(b)!=string(bundledBinary){t.Fatal("payload changed",e)}
	bundledBinary[0]^=1
	if _,ok:=BundleDigest();ok{t.Fatal("tampered payload accepted")}
	if _,_,e=stage(o);e==nil{t.Fatal("tampered payload staged")}
}
