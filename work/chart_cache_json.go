package main

import (
	"context"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"candle/market"
)

// chartKlineStore is the persistent cache used by Longbridge ChartFeed seeds,
// source transitions and history pages.
type chartKlineStore interface {
	readLatest(context.Context, sqliteSeriesIdentity, int, bool) ([]market.Bar, error)
	readBefore(context.Context, sqliteSeriesIdentity, int64, int, bool) ([]market.Bar, error)
	upsert(context.Context, sqliteSeriesIdentity, []market.Bar, int, int64, int64) error
}

var (
	_ chartKlineStore = (*sqliteKlineStore)(nil)
	_ chartKlineStore = jsonChartKlineStore{}
)

// jsonChartKlineStore keeps the same ChartFeed cache in the JSON K-line files
// when SQLite is unavailable, as on iOS.
type jsonChartKlineStore struct {
	cache *klineCache
	root  string
}

func (a *application) chartStore() chartKlineStore {
	if a == nil {
		return nil
	}
	a.klines.setLimitMB(a.set.KlineCacheMB)
	if s := a.sqliteStore(); s != nil {
		return s
	}
	if a.icons.dir == "" {
		return nil
	}
	return jsonChartKlineStore{cache: &a.klines, root: filepath.Join(a.icons.dir, "klines")}
}

func jsonChartKlineKey(id sqliteSeriesIdentity) klineCacheKey {
	return klineCacheKey{
		Source: id.Provider, Market: id.Market, Symbol: id.Symbol, Interval: id.Interval,
		Profile: "chart:" + id.Adjustment + ":" + id.Session + ":" + id.Schema,
	}
}

func jsonChartProfile(profile string) (adjustment, session, schema string, ok bool) {
	if !strings.HasPrefix(profile, "chart:") {
		return "", "", "", false
	}
	parts := strings.Split(strings.TrimPrefix(profile, "chart:"), ":")
	if len(parts) != 3 {
		return "", "", "", false
	}
	return parts[0], parts[1], parts[2], true
}

func (s jsonChartKlineStore) snapshot(id sqliteSeriesIdentity) (klineSnapshot, bool) {
	if s.cache == nil || s.root == "" {
		return klineSnapshot{}, false
	}
	key := jsonChartKlineKey(id)
	feed := &cachedBarFeed{cache: s.cache, root: s.root, identity: key, ticket: s.cache.ticket(key.group())}
	return feed.read(key)
}

func (s jsonChartKlineStore) readLatest(ctx context.Context, id sqliteSeriesIdentity, limit int, verified bool) ([]market.Bar, error) {
	if limit <= 0 || s.cache == nil || s.root == "" {
		return nil, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	snapshot, ok := s.snapshot(id)
	if !ok || len(snapshot.Bars) == 0 {
		return nil, nil
	}
	start := max(0, len(snapshot.Bars)-limit)
	bars := snapshot.Bars[start:]
	if verified && !spansCover(snapshot.Coverage, bars[0].T, bars[len(bars)-1].T) {
		return nil, nil
	}
	return slices.Clone(bars), nil
}

func (s jsonChartKlineStore) readBefore(ctx context.Context, id sqliteSeriesIdentity, end int64, limit int, verified bool) ([]market.Bar, error) {
	if limit <= 0 || s.cache == nil || s.root == "" {
		return nil, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	snapshot, ok := s.snapshot(id)
	if !ok || len(snapshot.Bars) < limit {
		return nil, nil
	}
	stop := sort.Search(len(snapshot.Bars), func(i int) bool { return snapshot.Bars[i].T >= end })
	if stop < limit {
		return nil, nil
	}
	bars := snapshot.Bars[stop-limit : stop]
	if verified && !spansCover(snapshot.Coverage, bars[0].T, bars[len(bars)-1].T) {
		return nil, nil
	}
	return slices.Clone(bars), nil
}

func (s jsonChartKlineStore) upsert(ctx context.Context, id sqliteSeriesIdentity, bars []market.Bar, state int, from, to int64) error {
	if len(bars) == 0 || s.cache == nil || s.root == "" {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := validSQLiteBars(bars); err != nil {
		return err
	}
	key := jsonChartKlineKey(id)
	file := key.path(s.root)
	c := s.cache
	ticket := c.ticket(key.group())
	c.disk.Lock()
	if !c.ticketValidLocked(key.group(), ticket) || !c.policy.members[key.Symbol] || c.policy.err != nil {
		c.disk.Unlock()
		return nil
	}
	if err := safeKlinePath(s.root, file); err != nil {
		c.policy.err = err
		c.disk.Unlock()
		return err
	}
	if !c.admitLocked(key.group()) {
		c.disk.Unlock()
		return nil
	}
	c.disk.Unlock()

	lock := c.lock(file)
	lock.Lock()
	defer lock.Unlock()

	c.disk.Lock()
	if !c.ticketValidLocked(key.group(), ticket) || !c.policy.members[key.Symbol] || c.policy.err != nil {
		c.disk.Unlock()
		return nil
	}
	c.disk.Unlock()

	snapshot, ok := c.readLocked(file, key, false)
	if !ok || revisedKlines(snapshot.Bars, bars) || repeatedKlines(key, mergeKlines(snapshot.Bars, bars)) {
		snapshot = klineSnapshot{Version: klineCacheVersion, Key: key}
	}
	snapshot.Key = key
	snapshot.Bars = mergeKlines(snapshot.Bars, bars)
	if state >= cacheVerified && from <= to {
		snapshot.Coverage = mergeKlineCoverage(snapshot.Coverage, klineCoverage{From: from, To: to})
	}
	snapshot, data, err := boundedKlineSnapshot(snapshot, c.maxBytes())
	if err != nil {
		return err
	}
	c.disk.Lock()
	defer c.disk.Unlock()
	if !c.ticketValidLocked(key.group(), ticket) || !c.policy.members[key.Symbol] || c.policy.err != nil {
		return nil
	}
	if int64(len(data)) > c.maxBytes() {
		return nil
	}
	c.writeLocked(file, snapshot, data)
	return nil
}
