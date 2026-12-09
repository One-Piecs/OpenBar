package v3feed

import (
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"regexp"
	"time"
)

var remoteTokenPattern = regexp.MustCompile(`^[A-Za-z0-9._~+/-]{32,256}$`)

var privateLAN = []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"),netip.MustParsePrefix("172.16.0.0/12"),netip.MustParsePrefix("192.168.0.0/16")}

func isPrivateLAN(ip netip.Addr)bool{
	if !ip.Is4(){return false}
	for _,p:=range privateLAN{if p.Contains(ip){return true}}
	return false
}

// NewRemoteTLS is deliberately separate from the HTTP loopback constructor.
// Explicit trust roots only, literal private IPv4, no proxy/redirect/fallback.
// The server certificate must validate for the exact IP. This client is
// read-only even if the destination would permit a sync request.
func NewRemoteTLS(base,token string,caPEM []byte,maxBars int)(*Client,error){
	u,e:=url.Parse(base)
	if e!=nil||u.Scheme!="https"||u.User!=nil||(u.Path!=""&&u.Path!="/")||
		u.RawQuery!=""||u.ForceQuery||u.Fragment!=""||u.RawPath!=""||
		!remoteTokenPattern.MatchString(token)||
		maxBars<1||maxBars>10000||len(caPEM)==0||len(caPEM)>1<<20{return nil,ErrInvalid}
	ip,e:=netip.ParseAddr(u.Hostname());if e!=nil||!isPrivateLAN(ip){return nil,ErrInvalid}
	port,e:=strconv.Atoi(u.Port());if e!=nil||port<1024||port>65535{return nil,ErrInvalid}
	roots:=x509.NewCertPool()
	if !roots.AppendCertsFromPEM(caPEM){return nil,ErrInvalid}
	return &Client{base:"https://"+u.Host,token:token,maxBars:maxBars,remote:true,http:&http.Client{
		Timeout:5*time.Second,
		Transport:&http.Transport{Proxy:nil,DialContext:(&net.Dialer{Timeout:2*time.Second}).DialContext,
			TLSClientConfig:&tls.Config{RootCAs:roots,MinVersion:tls.VersionTLS12},
			TLSHandshakeTimeout:3*time.Second,MaxResponseHeaderBytes:64<<10,MaxConnsPerHost:2,MaxIdleConnsPerHost:2,IdleConnTimeout:30*time.Second},
		CheckRedirect:func(*http.Request,[]*http.Request)error{return http.ErrUseLastResponse},
	}},nil
}

func(c *Client) ReadOnlyRemote()bool{return c!=nil&&c.remote}
