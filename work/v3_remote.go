package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"

	"candle/market/v3feed"
)

// Only the ordinary read paths opt into remote TLS. CLI sync/research keep
// the original loopback-only constructor. No remote token fallback.
func (v v3ChartFeed) client(maxBars int) (*v3feed.Client, error) {
	if v.owner != nil {
		return nil, v3feed.ErrInvalid
	}
	if !strings.HasPrefix(v.base, "https://") {
		return v3feed.New(v.base, v.token, maxBars)
	}
	if !filepath.IsAbs(v.lanCA) || v.lanToken == "" {
		return nil, v3feed.ErrInvalid
	}
	st, e := os.Lstat(v.lanCA)
	if e != nil || !st.Mode().IsRegular() || st.Size() == 0 || st.Size() > 1<<20 {
		return nil, v3feed.ErrInvalid
	}
	f, e := os.Open(v.lanCA)
	if e != nil {
		return nil, v3feed.ErrInvalid
	}
	defer f.Close()
	now, e := f.Stat()
	if e != nil || !os.SameFile(st, now) {
		return nil, v3feed.ErrInvalid
	}
	pem, e := io.ReadAll(io.LimitReader(f, (1<<20)+1))
	if e != nil || len(pem) > 1<<20 {
		return nil, v3feed.ErrInvalid
	}
	return v3feed.NewRemoteTLS(v.base, v.lanToken, pem, maxBars)
}

func (v v3ChartFeed) marketClient(maxBars int) (v3feed.MarketDataClient, error) {
	if v.owner != nil {
		return v.owner.Client(maxBars)
	}
	return v.client(maxBars)
}
