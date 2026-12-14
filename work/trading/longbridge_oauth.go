package trading

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/longbridge/openapi-go/oauth"
	"golang.org/x/oauth2"
)

// LongbridgeOAuthCallbackPort is distinct from Quote Hub's 60355 so both OAuth
// flows can authorize independently without local port collisions.
const LongbridgeOAuthCallbackPort = 60356

const (
	longbridgeGlobalEndpoint = "https://openapi.longbridge.com"
	longbridgeCNEndpoint     = "https://openapi.longbridge.cn"
)

type LongbridgeOAuthOptions struct {
	Region       string
	ClientID     string
	BaseURL      string
	CallbackPort int
	HTTP         *http.Client
	OnOpenURL    func(string)
}

type cachedLongbridgeOAuth struct {
	baseURL string
	client  *oauth.OAuth
}

var (
	lbOAuthMu    sync.Mutex
	lbOAuthCache = map[string]cachedLongbridgeOAuth{}
)

func longbridgeEndpoint(region, override string) string {
	if strings.TrimSpace(override) != "" {
		return strings.TrimRight(strings.TrimSpace(override), "/")
	}
	if region == "cn" {
		return longbridgeCNEndpoint
	}
	return longbridgeGlobalEndpoint
}

func LongbridgeOAuthTokenPath(clientID string) (string, error) {
	clientID = strings.TrimSpace(clientID)
	if clientID == "" || clientID == "." || strings.ContainsAny(clientID, "/\\") || strings.Contains(clientID, "..") {
		return "", errors.New("Invalid Longbridge OAuth client ID")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("Cannot resolve home directory: %w", err)
	}
	return filepath.Join(home, ".longbridge", "openapi", "tokens", clientID), nil
}

func HasLongbridgeOAuthToken(clientID string) bool {
	p, err := LongbridgeOAuthTokenPath(clientID)
	if err != nil {
		return false
	}
	info, err := os.Stat(p)
	return err == nil && info.Mode().IsRegular()
}

func withOAuthHTTP(ctx context.Context, h *http.Client) context.Context {
	if h == nil {
		return ctx
	}
	return context.WithValue(ctx, oauth2.HTTPClient, h)
}

func cloneOAuthHTTPClient(h *http.Client, timeout time.Duration) *http.Client {
	if h == nil {
		return &http.Client{Timeout: timeout}
	}
	cp := *h
	if cp.Timeout == 0 {
		cp.Timeout = timeout
	}
	return &cp
}

func evictLongbridgeOAuth(clientID string) {
	lbOAuthMu.Lock()
	delete(lbOAuthCache, clientID)
	lbOAuthMu.Unlock()
}

func loadLongbridgeOAuth(ctx context.Context, baseURL, clientID string, h *http.Client) (*oauth.OAuth, error) {
	baseURL = strings.TrimRight(baseURL, "/")
	if !HasLongbridgeOAuthToken(clientID) {
		evictLongbridgeOAuth(clientID)
		return nil, errors.New("Longbridge OAuth is not authorized; sign in from account settings first")
	}
	lbOAuthMu.Lock()
	cached := lbOAuthCache[clientID]
	lbOAuthMu.Unlock()
	if cached.client != nil && cached.baseURL == baseURL {
		if _, err := cached.client.AccessToken(withOAuthHTTP(ctx, h)); err == nil {
			return cached.client, nil
		}
		evictLongbridgeOAuth(clientID)
	}

	buildCtx, cancel := context.WithTimeout(withOAuthHTTP(ctx, h), 15*time.Second)
	defer cancel()
	authNeeded := false
	o := oauth.NewWithBaseURL(clientID, baseURL).
		WithCallbackPort(LongbridgeOAuthCallbackPort).
		OnOpenURL(func(string) {
			authNeeded = true
			cancel()
		})
	if err := o.Build(buildCtx); err != nil {
		if authNeeded {
			return nil, errors.New("Longbridge OAuth token expired or missing; sign in again")
		}
		return nil, err
	}
	lbOAuthMu.Lock()
	lbOAuthCache[clientID] = cachedLongbridgeOAuth{baseURL: baseURL, client: o}
	lbOAuthMu.Unlock()
	return o, nil
}

func registerLongbridgeOAuthClient(ctx context.Context, baseURL string, callbackPort int, h *http.Client) (string, error) {
	hostname, err := os.Hostname()
	if err != nil || strings.TrimSpace(hostname) == "" {
		hostname = "localhost"
	}
	payload := map[string]any{
		"client_name":   fmt.Sprintf("OpenBar Paper Trading (%s)", hostname),
		"redirect_uris": []string{fmt.Sprintf("http://localhost:%d/callback", callbackPort)},
		"grant_types":   []string{"authorization_code", "refresh_token"},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/oauth2/register", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	client := cloneOAuthHTTPClient(h, 30*time.Second)
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if err != nil {
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("Longbridge OAuth registration failed (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	var parsed struct {
		ClientID string `json:"client_id"`
	}
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return "", err
	}
	if strings.TrimSpace(parsed.ClientID) == "" {
		return "", errors.New("Longbridge OAuth registration response is missing client_id")
	}
	return parsed.ClientID, nil
}

// AuthorizeLongbridgeOAuth ensures a public PKCE OAuth client exists, runs interactive
// browser authorization (or loads a valid saved token), verifies it does not belong
// to a US account, and returns the client ID.
func AuthorizeLongbridgeOAuth(ctx context.Context, opts LongbridgeOAuthOptions) (string, error) {
	baseURL := longbridgeEndpoint(opts.Region, opts.BaseURL)
	port := cmp.Or(opts.CallbackPort, LongbridgeOAuthCallbackPort)
	h := cloneOAuthHTTPClient(opts.HTTP, 30*time.Second)

	clientID := strings.TrimSpace(opts.ClientID)
	if clientID == "" {
		registered, err := registerLongbridgeOAuthClient(ctx, baseURL, port, h)
		if err != nil {
			return "", err
		}
		clientID = registered
	}
	evictLongbridgeOAuth(clientID)

	o := oauth.NewWithBaseURL(clientID, baseURL).WithCallbackPort(port)
	if opts.OnOpenURL != nil {
		o = o.OnOpenURL(opts.OnOpenURL)
	}
	if err := o.Build(withOAuthHTTP(ctx, h)); err != nil {
		return "", err
	}
	tok, err := o.AccessToken(withOAuthHTTP(ctx, h))
	if err != nil {
		return "", err
	}
	if isLongbridgeUSCredential(tok) {
		rctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = o.Revoke(withOAuthHTTP(rctx, h))
		cancel()
		_ = o.Clear()
		return "", errors.New("Longbridge US accounts do not support paper trading; sign in with an HK/SG paper account")
	}

	lbOAuthMu.Lock()
	lbOAuthCache[clientID] = cachedLongbridgeOAuth{baseURL: strings.TrimRight(baseURL, "/"), client: o}
	lbOAuthMu.Unlock()
	return clientID, nil
}

// LogoutLongbridgeOAuth revokes (best-effort) and clears any cached OAuth token
// for ClientID in memory and on disk.
func LogoutLongbridgeOAuth(ctx context.Context, opts LongbridgeOAuthOptions) error {
	clientID := strings.TrimSpace(opts.ClientID)
	if clientID == "" {
		return nil
	}
	baseURL := longbridgeEndpoint(opts.Region, opts.BaseURL)
	h := cloneOAuthHTTPClient(opts.HTTP, 30*time.Second)
	o, err := loadLongbridgeOAuth(ctx, baseURL, clientID, h)
	if err == nil && o != nil {
		rctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		_ = o.Revoke(withOAuthHTTP(rctx, h))
		cancel()
		clearErr := o.Clear()
		evictLongbridgeOAuth(clientID)
		return clearErr
	}
	clearErr := oauth.NewWithBaseURL(clientID, baseURL).Clear()
	evictLongbridgeOAuth(clientID)
	return clearErr
}
