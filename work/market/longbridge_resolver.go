package market

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

// LongbridgeSource identifies which hub tier served a request.
type LongbridgeSource string

const (
	LongbridgeSourceNone     LongbridgeSource = ""
	LongbridgeSourceLocal    LongbridgeSource = "local"
	LongbridgeSourceManual   LongbridgeSource = "manual"
	LongbridgeSourceEmbedded LongbridgeSource = "embedded"
)

// LongbridgeEndpoint is a resolved, ready Longbridge Hub endpoint with its tier metadata.
type LongbridgeEndpoint struct {
	Source LongbridgeSource
	Base   string
	Token  string
	Meta   LongbridgeMeta
	generation uint64
}

// LongbridgeResolverConfig defines how tiers are discovered and prioritized:
// Local service > Manual URL/Token > OAuth embedded service.
type LongbridgeResolverConfig struct {
	ManualURL       string
	ManualToken     string
	EmbeddedEnabled bool
	LocalURL        string // optional test override; empty reads OPENBAR_LONGBRIDGE_HUB_URL or http://127.0.0.1:44130
	LocalToken      string // optional test override when LocalTokenSet is true
	LocalTokenSet   bool
}

const defaultHubProbeTTL = 15 * time.Second

// LongbridgeResolver dynamically resolves the highest-priority healthy hub tier
// and stops the embedded hub whenever a higher tier is active.
type LongbridgeResolver struct {
	mu         sync.Mutex
	probeMu    sync.Mutex
	cfg        LongbridgeResolverConfig
	embedded   *EmbeddedLongbridgeHub
	httpClient *http.Client
	probeTTL   time.Duration
	active     *LongbridgeEndpoint
	checkedAt  time.Time
	generation uint64
	references hubReferenceCache
}

// NewLongbridgeResolver creates a priority resolver with optional embedded hub fallback.
func NewLongbridgeResolver(cfg LongbridgeResolverConfig, embedded *EmbeddedLongbridgeHub) *LongbridgeResolver {
	return &LongbridgeResolver{
		cfg:        cfg,
		embedded:   embedded,
		httpClient: &http.Client{Timeout: 3 * time.Second},
		probeTTL:   defaultHubProbeTTL,
	}
}

func (r *LongbridgeResolver) Configure(cfg LongbridgeResolverConfig) {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.cfg = cfg
	r.generation++
	r.active = nil
	r.checkedAt = time.Time{}
	r.mu.Unlock()
}

func (r *LongbridgeResolver) Invalidate() {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.generation++
	r.active = nil
	r.checkedAt = time.Time{}
	r.mu.Unlock()
}

func (r *LongbridgeResolver) ReportFailure(ep LongbridgeEndpoint) {
	if r == nil {
		return
	}
	r.mu.Lock()
	if r.active != nil && hubEndpointScope(*r.active)==hubEndpointScope(ep) {
		r.generation++
		r.active = nil
		r.checkedAt = time.Time{}
	}
	r.mu.Unlock()
}

func (r *LongbridgeResolver) snapshotCfg() LongbridgeResolverConfig {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.cfg
}

// Resolve returns a cached healthy endpoint if still fresh, otherwise probes in priority order.
func (r *LongbridgeResolver) Resolve(ctx context.Context) (LongbridgeEndpoint, error) {
	if r == nil {
		return LongbridgeEndpoint{}, errors.New("longbridge hub: resolver unavailable")
	}
	r.mu.Lock()
	if r.active != nil && time.Since(r.checkedAt) < r.probeTTL {
		ep := *r.active
		r.mu.Unlock()
		return ep, nil
	}
	r.mu.Unlock()

	return r.ResolveFresh(ctx, LongbridgeSourceNone)
}

// ResolveFresh forces a priority probe, optionally skipping a just-failed tier.
func (r *LongbridgeResolver) ResolveFresh(ctx context.Context, skip LongbridgeSource) (LongbridgeEndpoint, error) {
	if r == nil {
		return LongbridgeEndpoint{}, errors.New("longbridge hub: resolver unavailable")
	}
	r.probeMu.Lock()
	defer r.probeMu.Unlock()

	if skip == LongbridgeSourceNone {
		r.mu.Lock()
		if r.active != nil && time.Since(r.checkedAt) < r.probeTTL {
			ep := *r.active
			r.mu.Unlock()
			return ep, nil
		}
		r.mu.Unlock()
	}

	r.mu.Lock()
	cfg, generation := r.cfg, r.generation
	r.mu.Unlock()
	ep, err := probeHubPriority(ctx, r.httpClient, cfg, r.embedded, skip)
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cfg != cfg || r.generation != generation {
		return LongbridgeEndpoint{}, errHubResync
	}
	// A caller-local deadline is not a failed service probe. Preserve a
	// previously selected endpoint and let the next live caller retry.
	if ctx.Err()!=nil{return LongbridgeEndpoint{},ctx.Err()}
	if err == nil {
		if r.active == nil || !sameHubEndpointIdentity(*r.active, ep) {
			r.generation++
		}
		ep.generation = r.generation
		cp := ep
		r.active = &cp
		r.checkedAt = time.Now()
	} else {
		if r.active != nil {r.generation++}
		r.active = nil
		r.checkedAt = time.Time{}
	}
	return ep, err
}

// ResolveLongbridgeMeta probes tiers in priority order with an explicit config
// snapshot without mutating a live resolver's saved settings.
func ResolveLongbridgeMeta(ctx context.Context, cfg LongbridgeResolverConfig, embedded *EmbeddedLongbridgeHub) (LongbridgeEndpoint, error) {
	return probeHubPriority(ctx, &http.Client{Timeout: 3 * time.Second}, cfg, embedded, LongbridgeSourceNone)
}

func resolveLocalPair(cfg LongbridgeResolverConfig) (base, token string) {
	base, token = resolveLocalHubConfig()
	if b := normalizeHubBase(cfg.LocalURL); b != "" {
		base = b
	}
	if cfg.LocalTokenSet {
		token = strings.TrimSpace(cfg.LocalToken)
	}
	return base, token
}

func resolveManualPair(cfg LongbridgeResolverConfig, fallbackBase string) (base, token string, configured bool) {
	u := strings.TrimSpace(cfg.ManualURL)
	tok := strings.TrimSpace(cfg.ManualToken)
	if u == "" && tok == "" {
		return "", "", false
	}
	if u == "" {
		u = fallbackBase
	}
	return normalizeHubBase(u), tok, true
}

func probeHubMeta(ctx context.Context, httpCli *http.Client, base, token string, timeout time.Duration) (LongbridgeMeta, error) {
	pctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var meta LongbridgeMeta
	err := Longbridge{Base: base, Token: token, HTTP: httpCli}.getOnce(pctx, base, token, "/v1/meta", nil, &meta)
	if err != nil {
		return LongbridgeMeta{}, err
	}
	if !meta.Ready {
		return meta, fmt.Errorf("longbridge hub: %s", cmp.Or(meta.Reason, meta.Status, "not ready"))
	}
	return meta, nil
}

func probeHubPriority(ctx context.Context, httpCli *http.Client, cfg LongbridgeResolverConfig, embedded *EmbeddedLongbridgeHub, skip LongbridgeSource) (LongbridgeEndpoint, error) {
	localBase, localToken := resolveLocalPair(cfg)
	var localErr, manualErr, embErr error

	// Priority 1: Local service.
	if skip != LongbridgeSourceLocal {
		var meta LongbridgeMeta
		meta, localErr = probeHubMeta(ctx, httpCli, localBase, localToken, 2*time.Second)
		if localErr == nil {
			if embedded != nil {
				_ = embedded.Stop()
			}
			return LongbridgeEndpoint{
				Source: LongbridgeSourceLocal,
				Base:   localBase,
				Token:  localToken,
				Meta:   meta,
			}, nil
		}
	}

	// Priority 2: Manual URL / token.
	if manualBase, manualToken, hasManual := resolveManualPair(cfg, localBase); hasManual && skip != LongbridgeSourceManual {
		if skip != LongbridgeSourceLocal && manualBase == localBase && manualToken == localToken && localErr != nil {
			manualErr = localErr
		} else {
			var meta LongbridgeMeta
			meta, manualErr = probeHubMeta(ctx, httpCli, manualBase, manualToken, 3*time.Second)
			if manualErr == nil {
				if embedded != nil {
					_ = embedded.Stop()
				}
				return LongbridgeEndpoint{
					Source: LongbridgeSourceManual,
					Base:   manualBase,
					Token:  manualToken,
					Meta:   meta,
				}, nil
			}
		}
	}

	// Priority 3: OAuth embedded service.
	if cfg.EmbeddedEnabled && embedded != nil && skip != LongbridgeSourceEmbedded {
		if embedded.HasSavedAuth() {
			ectx, cancel := context.WithTimeout(ctx, 15*time.Second)
			embBase, embToken, meta, err := embedded.EnsureStarted(ectx)
			cancel()
			if err == nil && meta.Ready {
				return LongbridgeEndpoint{
					Source: LongbridgeSourceEmbedded,
					Base:   embBase,
					Token:  embToken,
					Meta:   meta,
				}, nil
			}
			embErr = err
			if embErr == nil {
				embErr = fmt.Errorf("embedded longbridge hub: %s", cmp.Or(meta.Reason, meta.Status, "not ready"))
			}
		}
	}

	switch {
	case manualErr != nil:
		return LongbridgeEndpoint{}, manualErr
	case embErr != nil:
		return LongbridgeEndpoint{}, embErr
	case localErr != nil:
		return LongbridgeEndpoint{}, localErr
	default:
		return LongbridgeEndpoint{}, errors.New("longbridge hub: unavailable")
	}
}

// SelectedSource returns the resolver's currently selected tier, without
// network I/O or exposing the URL, token, or account details to the UI.
// It is a routing diagnostic, not attestation of a specific candle.
func(r *LongbridgeResolver)SelectedSource()LongbridgeSource{
	if r==nil{return LongbridgeSourceNone}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.active==nil{return LongbridgeSourceNone}
	return r.active.Source
}
