package market

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	lbhub "github.com/One-Piecs/longbridge-hub/v2/hub"
)

// EmbeddedLongbridgeHub manages an optional in-process longbridge-hub instance
// authenticated via OAuth 2.0 when neither a local nor manual hub is available.
type EmbeddedLongbridgeHub struct {
	mu              sync.Mutex
	startMu         sync.Mutex
	disabled        bool  // guarded by startMu
	stopErr         error // guarded by startMu; failed drain requires process restart
	oauthConfigPath string
	region          string
	language        string
	upstreamFactory func(lbhub.HubConfig) lbhub.UpstreamQuoteClient

	running      bool
	base         string
	token        string
	activeRegion string
	activePath   string
	server       *lbhub.HubServer
	upstream     lbhub.UpstreamQuoteClient
}

// NewEmbeddedLongbridgeHub creates an embedded hub controller backed by oauthConfigPath.
func NewEmbeddedLongbridgeHub(oauthConfigPath, region, language string) *EmbeddedLongbridgeHub {
	return &EmbeddedLongbridgeHub{
		oauthConfigPath: strings.TrimSpace(oauthConfigPath),
		region:          normalizeHubRegion(region),
		language:        cmp.Or(strings.TrimSpace(language), "zh-CN"),
	}
}

func normalizeHubRegion(region string) string {
	switch strings.ToLower(strings.TrimSpace(region)) {
	case "cn":
		return "cn"
	default:
		return ""
	}
}

// Configure updates OAuth storage path, region, and SDK language. If running
// with a stale path or region, the active instance is stopped so the next start
// picks up the new settings.
func (h *EmbeddedLongbridgeHub) Configure(oauthConfigPath, region, language string) {
	if h == nil {
		return
	}
	oauthConfigPath = strings.TrimSpace(oauthConfigPath)
	region = normalizeHubRegion(region)
	language = cmp.Or(strings.TrimSpace(language), "zh-CN")

	h.mu.Lock()
	h.oauthConfigPath = oauthConfigPath
	h.region = region
	h.language = language
	needRestart := h.running && (h.activePath != oauthConfigPath || h.activeRegion != region)
	h.mu.Unlock()

	if needRestart {
		_ = h.Stop()
	}
}

// HasSavedAuth reports whether cached OAuth credentials (or an injected test
// upstream) exist for starting the embedded hub without interactive prompts.
func (h *EmbeddedLongbridgeHub) HasSavedAuth() bool {
	if h == nil {
		return false
	}
	h.mu.Lock()
	running := h.running
	hasFactory := h.upstreamFactory != nil
	cfgPath := h.oauthConfigPath
	h.mu.Unlock()
	if running || hasFactory {
		return true
	}
	return cfgPath != "" && lbhub.HasSavedOAuthToken(cfgPath)
}

// IsRunning reports whether the in-process HTTP/WS server is currently active.
func (h *EmbeddedLongbridgeHub) IsRunning() bool {
	if h == nil {
		return false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.running
}

func (h *EmbeddedLongbridgeHub) EnsureStarted(ctx context.Context) (base, token string, meta LongbridgeMeta, err error) {
	if h == nil {
		return "", "", LongbridgeMeta{}, errors.New("embedded longbridge hub: not initialized")
	}
	h.startMu.Lock()
	defer h.startMu.Unlock()
	if h.disabled || h.stopErr != nil {
		return "", "", LongbridgeMeta{}, errors.New("embedded longbridge hub: admission disabled")
	}
	if err = ctx.Err(); err != nil {
		return "", "", LongbridgeMeta{}, err
	}
	h.mu.Lock()
	cfgPath := h.oauthConfigPath
	region := h.region
	language := h.language
	factory := h.upstreamFactory
	running := h.running
	curBase := h.base
	curToken := h.token
	activePath := h.activePath
	activeRegion := h.activeRegion
	h.mu.Unlock()

	if running && activePath == cfgPath && activeRegion == region {
		m, checkErr := Longbridge{
			Base:  curBase,
			Token: curToken,
			HTTP:  &http.Client{Timeout: 3 * time.Second},
		}.Meta(ctx)
		if checkErr == nil && m.Ready {
			return curBase, curToken, m, nil
		}
		if err = h.stopLocked(); err != nil {
			return "", "", LongbridgeMeta{}, err
		}
	} else if running {
		if err = h.stopLocked(); err != nil {
			return "", "", LongbridgeMeta{}, err
		}
	}

	if factory == nil && (cfgPath == "" || !lbhub.HasSavedOAuthToken(cfgPath)) {
		return "", "", LongbridgeMeta{}, errors.New("embedded longbridge hub: oauth login required")
	}

	tok, err := generateHubToken()
	if err != nil {
		return "", "", LongbridgeMeta{}, err
	}
	cfg := lbhub.DefaultConfig(cfgPath)
	cfg.Port = 0
	cfg.APIToken = tok
	cfg.Region = region
	cfg.Language = language

	var upstream lbhub.UpstreamQuoteClient
	if factory != nil {
		upstream = factory(cfg)
	} else {
		upstream = lbhub.NewLongbridgeUpstream(cfg)
	}

	var initMeta lbhub.UpstreamMeta
	if initor, ok := upstream.(interface {
		Init(context.Context) lbhub.UpstreamMeta
	}); ok {
		initMeta = initor.Init(ctx)
	} else {
		var metaErr error
		initMeta, metaErr = upstream.Meta(ctx)
		if metaErr != nil {
			_ = upstream.Close()
			return "", "", LongbridgeMeta{}, metaErr
		}
	}
	if !initMeta.Ready {
		_ = upstream.Close()
		conv := convertHubMeta(initMeta)
		return "", "", conv, fmt.Errorf("embedded longbridge hub: %s", cmp.Or(conv.Reason, conv.Status, "not ready"))
	}

	gateway := lbhub.NewMarketGateway(lbhub.MarketGatewayOptions{
		Upstream: upstream,
		Config:   cfg,
	})
	srv := lbhub.NewHubServer(gateway, cfg)
	addrs, err := srv.Start()
	if err != nil {
		gateway.Close()
		_ = upstream.Close()
		return "", "", LongbridgeMeta{}, err
	}
	if len(addrs) == 0 {
		_ = srv.Stop(context.Background())
		_ = upstream.Close()
		return "", "", LongbridgeMeta{}, errors.New("embedded longbridge hub: no listening address")
	}

	startedBase := fmt.Sprintf("http://%s:%d", addrs[0].Host, addrs[0].Port)
	h.mu.Lock()
	h.running = true
	h.base = startedBase
	h.token = tok
	h.activePath = cfgPath
	h.activeRegion = region
	h.server = srv
	h.upstream = upstream
	h.mu.Unlock()

	return startedBase, tok, convertHubMeta(initMeta), nil
}

// LoginOAuth opens interactive browser OAuth 2.0 authorization, stores credentials,
// and starts the embedded hub immediately on success.
func (h *EmbeddedLongbridgeHub) LoginOAuth(ctx context.Context, onOpenURL func(string)) (LongbridgeMeta, error) {
	if h == nil {
		return LongbridgeMeta{}, errors.New("embedded longbridge hub: not initialized")
	}
	h.mu.Lock()
	cfgPath := h.oauthConfigPath
	region := h.region
	language := h.language
	h.mu.Unlock()

	if cfgPath == "" {
		return LongbridgeMeta{}, errors.New("embedded longbridge hub: oauth config path unavailable")
	}

	cfg := lbhub.DefaultConfig(cfgPath)
	cfg.Region = region
	cfg.Language = language

	o, clientID, err := lbhub.AuthorizeOAuth(ctx, cfg, "OpenBar", onOpenURL)
	if err != nil {
		return LongbridgeMeta{}, err
	}

	tok, err := generateHubToken()
	if err != nil {
		return LongbridgeMeta{}, err
	}

	h.startMu.Lock()
	defer h.startMu.Unlock()
	if h.disabled || h.stopErr != nil {
		return LongbridgeMeta{}, errors.New("embedded longbridge hub: admission disabled")
	}
	if err = ctx.Err(); err != nil {
		return LongbridgeMeta{}, err
	}
	if err = h.stopLocked(); err != nil {
		return LongbridgeMeta{}, err
	}

	h.mu.Lock()
	cfgPath = h.oauthConfigPath
	region = h.region
	language = h.language
	h.mu.Unlock()

	cfg = lbhub.DefaultConfig(cfgPath)
	cfg.Port = 0
	cfg.APIToken = tok
	cfg.OAuthClientID = clientID
	cfg.Region = region
	cfg.Language = language

	upstream := lbhub.NewLongbridgeUpstream(cfg)
	initMeta := upstream.InitWithOAuth(ctx, o)
	if !initMeta.Ready {
		_ = upstream.Close()
		conv := convertHubMeta(initMeta)
		return conv, fmt.Errorf("embedded longbridge hub: %s", cmp.Or(conv.Reason, conv.Status, "not ready"))
	}

	gateway := lbhub.NewMarketGateway(lbhub.MarketGatewayOptions{
		Upstream: upstream,
		Config:   cfg,
	})
	srv := lbhub.NewHubServer(gateway, cfg)
	addrs, err := srv.Start()
	if err != nil {
		gateway.Close()
		_ = upstream.Close()
		return LongbridgeMeta{}, err
	}
	if len(addrs) == 0 {
		_ = srv.Stop(context.Background())
		_ = upstream.Close()
		return LongbridgeMeta{}, errors.New("embedded longbridge hub: no listening address")
	}

	startedBase := fmt.Sprintf("http://%s:%d", addrs[0].Host, addrs[0].Port)
	h.mu.Lock()
	h.running = true
	h.base = startedBase
	h.token = tok
	h.activePath = cfgPath
	h.activeRegion = region
	h.server = srv
	h.upstream = upstream
	h.mu.Unlock()

	return convertHubMeta(initMeta), nil
}

// LogoutOAuth stops any running embedded hub, revokes/clears cached OAuth tokens,
// and removes the saved client config file.
func (h *EmbeddedLongbridgeHub) LogoutOAuth(ctx context.Context) error {
	if h == nil {
		return nil
	}
	_ = h.Stop()
	h.mu.Lock()
	cfgPath := h.oauthConfigPath
	region := h.region
	h.mu.Unlock()
	return lbhub.LogoutOAuth(ctx, cfgPath, 60355, region, "")
}

// Stop shuts down the in-process server and closes the upstream connection.
func (h *EmbeddedLongbridgeHub) Stop() error {
	if h == nil {
		return nil
	}
	h.startMu.Lock()
	defer h.startMu.Unlock()
	return h.stopLocked()
}

// SetEnabled closes admission as well as the current server. Old resolver
// snapshots cannot restart V2 after a desktop route switch.
func (h *EmbeddedLongbridgeHub) SetEnabled(enabled bool) error {
	if h == nil {
		return nil
	}
	h.startMu.Lock()
	defer h.startMu.Unlock()
	h.disabled = !enabled
	if !enabled {
		if err := h.stopLocked(); err != nil {
			return err
		}
	}
	return h.stopErr
}

// Close implements io.Closer for shutting down with the application.
func (h *EmbeddedLongbridgeHub) Close() error {
	return h.Stop()
}

func (h *EmbeddedLongbridgeHub) stopLocked() error {
	h.mu.Lock()
	srv := h.server
	upstream := h.upstream
	h.running = false
	h.base = ""
	h.token = ""
	h.activeRegion = ""
	h.activePath = ""
	h.server = nil
	h.upstream = nil
	h.mu.Unlock()

	var firstErr error
	if srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		if err := srv.Stop(ctx); err != nil {
			firstErr = err
		}
		cancel()
	}
	if upstream != nil {
		if err := upstream.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if firstErr != nil {
		h.stopErr = firstErr
	}
	return h.stopErr
}

func generateHubToken() (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw[:]), nil
}

func convertHubMeta(m lbhub.UpstreamMeta) LongbridgeMeta {
	pkgs := make([]LongbridgePackage, len(m.Packages))
	for i, p := range m.Packages {
		pkgs[i] = LongbridgePackage{
			Key:         p.Key,
			Name:        p.Name,
			Description: p.Description,
			StartAt:     p.StartAt,
			EndAt:       p.EndAt,
		}
	}
	return LongbridgeMeta{
		Ready:      m.Ready,
		Status:     m.Status,
		AuthMode:   m.AuthMode,
		Reason:     m.Reason,
		MemberID:   m.MemberID,
		QuoteLevel: m.QuoteLevel,
		Packages:   pkgs,
	}
}
