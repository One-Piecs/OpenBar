package v3feed

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestExplicitRemoteTLS(t *testing.T){
	key,e:=ecdsa.GenerateKey(elliptic.P256(),rand.Reader);if e!=nil{t.Fatal(e)}
	now:=time.Now()
	template:=&x509.Certificate{SerialNumber:big.NewInt(1),NotBefore:now.Add(-time.Hour),NotAfter:now.Add(time.Hour),IPAddresses:[]net.IP{net.ParseIP("192.168.4.5")},KeyUsage:x509.KeyUsageDigitalSignature|x509.KeyUsageCertSign,ExtKeyUsage:[]x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},IsCA:true,BasicConstraintsValid:true}
	raw,e:=x509.CreateCertificate(rand.Reader,template,template,&key.PublicKey,key);if e!=nil{t.Fatal(e)}
	pemBytes:=pem.EncodeToMemory(&pem.Block{Type:"CERTIFICATE",Bytes:raw})
	token:=strings.Repeat("r",32)
	var calls atomic.Int32
	s:=httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		calls.Add(1)
		if r.Header.Get("Authorization")!="Bearer "+token{t.Error("missing independent LAN token")}
		if r.URL.Path=="/v3/revision-ws"{
			conn,e:=websocket.Accept(w,r,&websocket.AcceptOptions{Subprotocols:[]string{revisionProtocol}})
			if e!=nil{t.Error("TLS WebSocket acceptance",e);return}
			defer conn.CloseNow()
			ctx,cancel:=context.WithTimeout(r.Context(),5*time.Second);defer cancel()
			_,_,_ = conn.Read(ctx)
			return
		}
		if r.URL.Path=="/redirect"{http.Redirect(w,r,"http://127.0.0.1:1/health",http.StatusFound);return}
		w.Header().Set("Content-Type","application/json")
		w.Write([]byte("{}"))
	}))
	s.TLS=&tls.Config{Certificates:[]tls.Certificate{{Certificate:[][]byte{raw},PrivateKey:key}}}
	s.StartTLS();defer s.Close()
	for _,base:=range []string{"http://192.168.4.5:44431","https://localhost:44431","https://127.0.0.1:44431","https://8.8.8.8:44431","https://192.168.4.5:44431/path","https://user@192.168.4.5:44431","https://192.168.4.5:80"}{
		if c,e:=NewRemoteTLS(base,token,pemBytes,10);e==nil{c.Close();t.Fatal("invalid LAN base",base)}
	}
	if c,e:=New("https://192.168.4.5:44431",token,10);e==nil{c.Close();t.Fatal("old constructor widened")}
	if c,e:=NewRemoteTLS("https://192.168.4.5:44431",token,nil,10);e==nil{c.Close();t.Fatal("missing CA admitted")}
	c,e:=NewRemoteTLS("https://192.168.4.5:44431",token,pemBytes,10);if e!=nil{t.Fatal(e)};defer c.Close()
	// Test-only dial override keeps all traffic on the fixture while
	// exercising the original private IP certificate identity check.
	dial:=func(ctx context.Context,_,_ string)(net.Conn,error){return (&net.Dialer{}).DialContext(ctx,"tcp",s.Listener.Addr().String())}
	c.http.Transport.(*http.Transport).DialContext=dial
	var out map[string]any
	if e=c.get(context.Background(),"/health",nil,&out);e!=nil||calls.Load()!=1{t.Fatal(e,calls.Load())}
	if !c.ReadOnlyRemote(){t.Fatal("not read-only")}
	if _,e=c.Sync(context.Background(),Dataset{},Interval{},0,"interactive");e==nil||calls.Load()!=1{t.Fatal("remote mutation sent")}
	bad,e:=NewRemoteTLS("https://192.168.4.6:44431",token,pemBytes,10);if e!=nil{t.Fatal(e)};defer bad.Close()
	bad.http.Transport.(*http.Transport).DialContext=dial
	if e=bad.get(context.Background(),"/health",nil,&out);e==nil||calls.Load()!=1{t.Fatal("wrong TLS identity admitted")}
	conn,e:=c.dialRevision(context.Background(),Checkpoint{})
	if e!=nil{t.Fatal("remote WSS handshake failed",e)}
	conn.close()
	if calls.Load()!=2{t.Fatal("missing WSS request")}
	if e=c.get(context.Background(),"/redirect",nil,&out);e==nil||calls.Load()!=3{t.Fatal("unexpected redirect result")}
}
