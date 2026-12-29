package main

import (
	"crypto/tls"
	"io"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testGoogleNativeRedirect = "com.googleusercontent.apps.x:/oauth2redirect"

func TestGoogleNativeSignInOnPhone(t *testing.T) {
	for _, entry := range []string{"chart header", "sync settings"} {
		t.Run(entry, func(t *testing.T) {
			noSyncDelay(t)
			fake := newFakeGoogle(t)
			machine := fake.machine()
			a, tt := phoneApp(393, 759)
			a.syncer, a.file, a.spawn = machine.syncer, machine.file, machine.spawn
			a.syncer.client.redirect = testGoogleNativeRedirect
			a.openGoogleAuth = func(raw, scheme string, done func(string, error)) error {
				req, err := url.Parse(raw)
				if err != nil || scheme != "com.googleusercontent.apps.x" {
					t.Fatal("expected a native auth URL and callback scheme")
				}
				fake.challenge = req.Query().Get("code_challenge")
				redirect := strings.Replace(testGoogleNativeRedirect, ":/", ":///", 1)
				params := url.Values{"state": {req.Query().Get("state")}, "code": {"the-code"}}
				done(redirect+"?"+params.Encode(), nil)
				done("", nil)
				return nil
			}
			a.publishUI()
			tt.Frame()
			if entry == "chart header" {
				click(t, tt, "谷歌账号")
			} else {
				a.openSettingsPage("同步")
				tt.Frame()
			}
			click(t, tt, "用谷歌账号登录")
			if !tt.HasText("me@example.com") || fake.issued != 1 {
				t.Fatalf("native callback did not sign in once: %q, exchanges %d", a.syncer.googleErr, fake.issued)
			}
			restarted := testApp()
			restarted.file = a.file
			restarted.set = loadSettings(a.file)
			if restarted.googleStatusNow().email != "me@example.com" {
				t.Fatal("signed-in account was unavailable after restart")
			}
		})
	}
}

func TestGoogleNativeCallbackRejectsWrongAndStaleResults(t *testing.T) {
	a := testApp()
	a.syncer.client.redirect = testGoogleNativeRedirect
	var results []func(string, error)
	var workers []func()
	a.spawn = func(fn func()) { workers = append(workers, fn) }
	a.openGoogleAuth = func(_, _ string, done func(string, error)) error {
		results = append(results, done)
		return nil
	}

	a.googleSignIn()
	a.cancelGoogle()
	a.googleSignIn()
	active := a.syncer.login
	params := url.Values{"state": {active.state}, "code": {"the-code"}}
	results[0](testGoogleNativeRedirect+"?"+params.Encode(), nil)
	if a.syncer.login != active || len(active.back) != 0 {
		t.Fatal("the old native session delivered a result to its replacement")
	}

	a.googleBack(testGoogleNativeRedirect + "-wrong?" + params.Encode())
	if len(active.back) != 0 {
		t.Fatal("an app URL with the wrong callback path was accepted")
	}

	results[1](testGoogleNativeRedirect+"-wrong?"+params.Encode(), nil)
	if a.syncer.login != nil || a.syncer.googleErr == "" || len(active.back) != 0 {
		t.Fatal("the current native session's invalid callback did not fail immediately")
	}
	for _, worker := range workers {
		worker()
	}
}

func TestGoogleNativeInterruptedResponse(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		tokenEOF                bool
		profileEOFs             int
		wantProfiles, wantToken int
		wantError               string
	}{
		{
			name: "token exchange is not replayed", tokenEOF: true, wantToken: 1,
			wantError: "令牌交换时连接谷歌中断，请重新登录",
		},
		{
			name: "interrupted profile read recovers", profileEOFs: 1,
			wantProfiles: 2, wantToken: 1,
		},
		{
			name: "profile read retry is bounded", profileEOFs: 2,
			wantProfiles: 2, wantToken: 1, wantError: "读取谷歌账号信息时连接中断，请重新登录",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			noSyncDelay(t)
			fake := newFakeGoogle(t)
			a := fake.machine()
			a.syncer.client.redirect = testGoogleNativeRedirect
			a.openGoogleAuth = func(raw, _ string, done func(string, error)) error {
				req, err := url.Parse(raw)
				if err != nil {
					t.Fatal("expected a native auth URL")
				}
				fake.challenge = req.Query().Get("code_challenge")
				params := url.Values{"state": {req.Query().Get("state")}, "code": {"the-code"}}
				done(testGoogleNativeRedirect+"?"+params.Encode(), nil)
				return nil
			}
			var tokenPosts, profileGets int
			upstream := http.RoundTripper(http.DefaultTransport)
			if configured := a.syncer.http.Transport; configured != nil {
				upstream = configured
			}
			a.syncer.http.Transport = roundTrip(func(req *http.Request) (*http.Response, error) {
				switch req.URL.Path {
				case "/token":
					tokenPosts++
					trace := httptrace.ContextClientTrace(req.Context())
					if trace == nil {
						t.Fatal("native token exchange did not attach tracing")
					}
					trace.DNSStart(httptrace.DNSStartInfo{Host: "must-not-record.example"})
					trace.DNSDone(httptrace.DNSDoneInfo{})
					trace.ConnectStart("tcp", "must-not-record.example:443")
					trace.ConnectDone("tcp", "must-not-record.example:443", nil)
					trace.TLSHandshakeStart()
					trace.TLSHandshakeDone(tls.ConnectionState{}, nil)
					trace.GotConn(httptrace.GotConnInfo{})
					trace.WroteRequest(httptrace.WroteRequestInfo{})
					if tc.tokenEOF {
						return nil, io.EOF
					}
					trace.GotFirstResponseByte()
				case "/drive/about":
					if httptrace.ContextClientTrace(req.Context()) != nil {
						t.Fatal("Drive request should not be traced")
					}
					profileGets++
					if profileGets <= tc.profileEOFs {
						return nil, io.ErrUnexpectedEOF
					}
				}
				return upstream.RoundTrip(req)
			})

			a.googleSignIn()
			path := filepath.Join(filepath.Dir(a.file), "logs", "google-token-http.txt")
			data, err := os.ReadFile(path)
			want := "token HTTP transport=go dns=ok connect=ok tls=ok conn=new write=ok response_started=true\n"
			if tc.tokenEOF {
				want = "token HTTP transport=go dns=ok connect=ok tls=ok conn=new write=ok response_started=false\n"
			}
			if err != nil || string(data) != want {
				t.Fatalf("unexpected diagnostic file: %q, %v", data, err)
			}
			if tokenPosts != tc.wantToken || profileGets != tc.wantProfiles || a.syncer.googleErr != tc.wantError {
				t.Fatalf("token requests=%d profile requests=%d login error=%q", tokenPosts, profileGets, a.syncer.googleErr)
			}
			if got := a.googleStatusNow().email != ""; got != (tc.wantError == "") {
				t.Fatalf("account present=%v", got)
			}
		})
	}
}
