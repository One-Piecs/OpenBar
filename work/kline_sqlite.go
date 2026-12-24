package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"candle/market"
)

const (
	sqliteCacheSchemaVersion = 1
	cachePreview             = 1
	cachePending             = 2
	cacheVerified            = 3
	cacheCorrected           = 4
)

// sqliteSeriesIdentity is the complete cache identity. Provider is kept as a
// concrete source name so a fallback cannot share rows with Longbridge.
type sqliteSeriesIdentity struct {
	Provider, Market, Symbol, Interval, Adjustment, Session, Schema string
}

type sqliteCacheStats struct {
	Series, Candles, VerifiedCandles, PendingCandles int64
	Bytes, WALBytes, SHMBytes                        int64
	Oldest, Newest                                   int64
	LastError                                        string
}

type sqliteKlineStore struct {
	db      *sql.DB
	path    string
	lastErr error
	closed  bool
}

func (a *application) sqliteStore() *sqliteKlineStore {
	if a == nil || !a.set.KlineCacheSQLite {
		return nil
	}
	return a.sqliteKlines
}

func chartLongbridge(feed market.Feed) (market.Longbridge, bool) {
	switch h := feed.(type) {
	case market.Longbridge:
		return h, true
	case *market.Longbridge:
		if h != nil {
			return *h, true
		}
	}
	return market.Longbridge{}, false
}

func chartSQLiteIdentity(feed market.Feed, symbol, interval string, source market.ChartSource) (sqliteSeriesIdentity, bool) {
	h, ok := chartLongbridge(feed)
	if !ok {
		return sqliteSeriesIdentity{}, false
	}
	schema := "bar-v1"
	adjustment := h.ChartAdjustment(symbol, interval)
	provider := ""
	switch source {
	case market.ChartHub:
		provider = "LongbridgeHub"
	case market.ChartTDX:
		if !slices.Contains(h.ChartSourceOrder(symbol, interval), market.ChartTDX) {
			return sqliteSeriesIdentity{}, false
		}
		provider, adjustment = "TDX", "none"
	case market.ChartFallback:
		switch h.Fallback.(type) {
		case market.Yahoo:
			provider = "Yahoo"
		case market.Eastmoney:
			provider = "Eastmoney"
			if market.IsAShare(symbol) {
				schema = "bar-v2" // Earlier versions could include older TDX bars.
			}
		default:
			provider = "LongbridgeFallback"
		}
	case market.ChartSecondary:
		switch h.Fallback.(type) {
		case market.Yahoo:
			y := h.Fallback.(market.Yahoo)
			if named, ok := y.Backup.(interface{ Provider(string) string }); ok {
				provider = named.Provider(symbol)
			}
		case market.Eastmoney:
			provider = "Tencent"
		default:
			provider = "LongbridgeSecondary"
		}
	}
	if provider == "" {
		return sqliteSeriesIdentity{}, false
	}
	marketName := ""
	if parts := strings.SplitN(symbol, ":", 2); len(parts) == 2 {
		marketName = strings.ToLower(parts[0])
	}
	if marketName == "" {
		marketName = "equity"
	}
	return sqliteSeriesIdentity{
		Provider: provider, Market: marketName, Symbol: symbol, Interval: interval,
		Adjustment: adjustment, Session: h.Session, Schema: schema,
	}, true
}

func chartSQLiteCandidates(feed market.Feed, symbol, interval string) []sqliteSeriesIdentity {
	h, ok := chartLongbridge(feed)
	if !ok {
		return nil
	}
	var out []sqliteSeriesIdentity
	for _, source := range h.ChartSourceOrder(symbol, interval) {
		if id, ok := chartSQLiteIdentity(feed, symbol, interval, source); ok {
			out = append(out, id)
		}
	}
	return out
}

func marketDataPath(settingsFile string) string {
	if settingsFile != "" {
		return filepath.Join(filepath.Dir(settingsFile), "market-data.sqlite3")
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "market-data.sqlite3"
	}
	return filepath.Join(appDir(base), "market-data.sqlite3")
}

func openSQLiteKlineStore(path string) (*sqliteKlineStore, error) {
	if path == "" {
		return nil, errors.New("empty market data path")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	s := &sqliteKlineStore{db: db, path: path}
	if err := s.initialize(context.Background()); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func (s *sqliteKlineStore) initialize(ctx context.Context) error {
	statements := []string{
		"PRAGMA journal_mode=WAL",
		"PRAGMA synchronous=NORMAL",
		"PRAGMA busy_timeout=2500",
		`CREATE TABLE IF NOT EXISTS schema_migrations (version INTEGER PRIMARY KEY, applied_at INTEGER NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS series (
			series_id INTEGER PRIMARY KEY,
			provider TEXT NOT NULL, market TEXT NOT NULL, symbol TEXT NOT NULL,
			interval TEXT NOT NULL, adjustment TEXT NOT NULL, session TEXT NOT NULL,
			schema_version TEXT NOT NULL, last_access INTEGER NOT NULL,
			removed_at INTEGER NOT NULL DEFAULT 0,
			UNIQUE(provider, market, symbol, interval, adjustment, session, schema_version)
		)`,
		`CREATE TABLE IF NOT EXISTS candles (
			series_id INTEGER NOT NULL REFERENCES series(series_id) ON DELETE CASCADE,
			bar_ts INTEGER NOT NULL, open REAL NOT NULL, high REAL NOT NULL,
			low REAL NOT NULL, close REAL NOT NULL, volume REAL NOT NULL,
			buy REAL NOT NULL, state INTEGER NOT NULL, updated_at INTEGER NOT NULL,
			PRIMARY KEY(series_id, bar_ts)
		)`,
		`CREATE INDEX IF NOT EXISTS candles_series_ts_desc ON candles(series_id, bar_ts DESC)`,
		`CREATE TABLE IF NOT EXISTS coverage (
			series_id INTEGER NOT NULL REFERENCES series(series_id) ON DELETE CASCADE,
			from_ts INTEGER NOT NULL, to_ts INTEGER NOT NULL, state INTEGER NOT NULL,
			checked_at INTEGER NOT NULL, missing TEXT NOT NULL DEFAULT '',
			CHECK(from_ts <= to_ts)
		)`,
		`CREATE INDEX IF NOT EXISTS coverage_series_range ON coverage(series_id, from_ts, to_ts)`,
		`CREATE TABLE IF NOT EXISTS migration_state (
			path TEXT PRIMARY KEY, fingerprint TEXT NOT NULL, imported_at INTEGER NOT NULL,
			status TEXT NOT NULL, detail TEXT NOT NULL DEFAULT ''
		)`,
	}
	for _, statement := range statements {
		if _, err := s.db.ExecContext(ctx, statement); err != nil {
			s.lastErr = err
			return err
		}
	}
	_, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO schema_migrations(version, applied_at) VALUES(?, ?)`, sqliteCacheSchemaVersion, time.Now().UnixMilli())
	s.lastErr = err
	return err
}

// migrateLegacyJSON imports old snapshots as pending rows. Their coverage is
// intentionally omitted until the provider performs a fresh verification.
func (s *sqliteKlineStore) migrateLegacyJSON(ctx context.Context, root string) error {
	if root == "" {
		return nil
	}
	return filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || entry.Name() != "data.json" {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		digest := sha256.Sum256(data)
		fingerprint := hex.EncodeToString(digest[:])
		var previous string
		if err := s.db.QueryRowContext(ctx, `SELECT fingerprint FROM migration_state WHERE path=?`, path).Scan(&previous); err == nil && previous == fingerprint {
			return nil
		}
		var snapshot klineSnapshot
		if err := json.Unmarshal(data, &snapshot); err != nil || snapshot.Version != klineCacheVersion || snapshot.Key.Source == "" || snapshot.Key.Market == "" || snapshot.Key.Symbol == "" || !validCacheBars(snapshot.Bars) {
			_, _ = s.db.ExecContext(ctx, `INSERT INTO migration_state(path, fingerprint, imported_at, status, detail) VALUES(?, ?, ?, ?, ?) ON CONFLICT(path) DO UPDATE SET fingerprint=excluded.fingerprint, imported_at=excluded.imported_at, status=excluded.status, detail=excluded.detail`, path, fingerprint, time.Now().UnixMilli(), "skipped", "invalid JSON cache")
			return nil
		}
		id := sqliteIdentity(snapshot.Key)
		if err := s.upsert(ctx, id, snapshot.Bars, cachePending, 0, 0); err != nil {
			return err
		}
		_, err = s.db.ExecContext(ctx, `INSERT INTO migration_state(path, fingerprint, imported_at, status, detail) VALUES(?, ?, ?, ?, ?) ON CONFLICT(path) DO UPDATE SET fingerprint=excluded.fingerprint, imported_at=excluded.imported_at, status=excluded.status, detail=excluded.detail`, path, fingerprint, time.Now().UnixMilli(), "imported", "pending provider verification")
		return err
	})
}

func (s *sqliteKlineStore) seriesID(ctx context.Context, tx *sql.Tx, id sqliteSeriesIdentity) (int64, error) {
	if id.Provider == "" || id.Market == "" || id.Symbol == "" || id.Interval == "" || id.Schema == "" {
		return 0, errors.New("incomplete cache series identity")
	}
	now := time.Now().UnixMilli()
	_, err := tx.ExecContext(ctx, `INSERT INTO series(provider, market, symbol, interval, adjustment, session, schema_version, last_access)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(provider, market, symbol, interval, adjustment, session, schema_version)
		DO UPDATE SET last_access=excluded.last_access`, id.Provider, id.Market, id.Symbol, id.Interval, id.Adjustment, id.Session, id.Schema, now)
	if err != nil {
		return 0, err
	}
	var seriesID int64
	err = tx.QueryRowContext(ctx, `SELECT series_id FROM series WHERE provider=? AND market=? AND symbol=? AND interval=? AND adjustment=? AND session=? AND schema_version=?`, id.Provider, id.Market, id.Symbol, id.Interval, id.Adjustment, id.Session, id.Schema).Scan(&seriesID)
	return seriesID, err
}

func validSQLiteBars(bars []market.Bar) error {
	for i, b := range bars {
		if b.T <= 0 || math.IsNaN(b.O) || math.IsNaN(b.H) || math.IsNaN(b.L) || math.IsNaN(b.C) || math.IsNaN(b.V) || math.IsNaN(b.Buy) || math.IsInf(b.O, 0) || math.IsInf(b.H, 0) || math.IsInf(b.L, 0) || math.IsInf(b.C, 0) || math.IsInf(b.V, 0) || math.IsInf(b.Buy, 0) || b.H < max(b.O, b.C) || b.L > min(b.O, b.C) || b.L > b.H || b.V < 0 || i > 0 && bars[i-1].T >= b.T {
			return fmt.Errorf("invalid candle at index %d", i)
		}
	}
	return nil
}

func (s *sqliteKlineStore) upsert(ctx context.Context, id sqliteSeriesIdentity, bars []market.Bar, state int, from, to int64) error {
	if len(bars) == 0 {
		return nil
	}
	if err := validSQLiteBars(bars); err != nil {
		s.lastErr = err
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		s.lastErr = err
		return err
	}
	seriesID, err := s.seriesID(ctx, tx, id)
	if err == nil {
		stamp := time.Now().UnixMilli()
		for _, b := range bars {
			_, err = tx.ExecContext(ctx, `INSERT INTO candles(series_id, bar_ts, open, high, low, close, volume, buy, state, updated_at)
				VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
				ON CONFLICT(series_id, bar_ts) DO UPDATE SET open=excluded.open, high=excluded.high, low=excluded.low, close=excluded.close, volume=excluded.volume, buy=excluded.buy, state=CASE WHEN excluded.state >= candles.state THEN excluded.state ELSE candles.state END, updated_at=CASE WHEN excluded.state >= candles.state THEN excluded.updated_at ELSE candles.updated_at END`, seriesID, b.T, b.O, b.H, b.L, b.C, b.V, b.Buy, state, stamp)
			if err != nil {
				break
			}
		}
	}
	if err == nil && state >= cacheVerified && from <= to {
		_, err = tx.ExecContext(ctx, `INSERT INTO coverage(series_id, from_ts, to_ts, state, checked_at) VALUES(?, ?, ?, ?, ?)`, seriesID, from, to, state, time.Now().UnixMilli())
	}
	if err != nil {
		_ = tx.Rollback()
		s.lastErr = err
		return err
	}
	if err := tx.Commit(); err != nil {
		s.lastErr = err
		return err
	}
	s.lastErr = nil
	return nil
}

func (s *sqliteKlineStore) query(ctx context.Context, id sqliteSeriesIdentity, end int64, limit int, verified bool) ([]market.Bar, error) {
	if limit <= 0 {
		return nil, nil
	}
	state := 0
	if verified {
		state = cacheVerified
	}
	args := []any{id.Provider, id.Market, id.Symbol, id.Interval, id.Adjustment, id.Session, id.Schema}
	where := `s.provider=? AND s.market=? AND s.symbol=? AND s.interval=? AND s.adjustment=? AND s.session=? AND s.schema_version=? AND c.state>=?`
	args = append(args, state)
	order := "DESC"
	if end > 0 {
		where += " AND c.bar_ts < ?"
		args = append(args, end)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT c.bar_ts,c.open,c.high,c.low,c.close,c.volume,c.buy FROM candles c JOIN series s ON s.series_id=c.series_id WHERE `+where+` ORDER BY c.bar_ts `+order+` LIMIT ?`, append(args, limit)...)
	if err != nil {
		s.lastErr = err
		return nil, err
	}
	defer rows.Close()
	var out []market.Bar
	for rows.Next() {
		var b market.Bar
		if err := rows.Scan(&b.T, &b.O, &b.H, &b.L, &b.C, &b.V, &b.Buy); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	slices.Reverse(out)
	if verified && len(out) == limit {
		covered, err := s.coverageCovers(ctx, id, out[0].T, out[len(out)-1].T)
		if err != nil {
			return nil, err
		}
		if !covered {
			return nil, nil
		}
	}
	return out, nil
}

func (s *sqliteKlineStore) coverageCovers(ctx context.Context, id sqliteSeriesIdentity, from, to int64) (bool, error) {
	var covered int
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM coverage c JOIN series s ON s.series_id=c.series_id WHERE s.provider=? AND s.market=? AND s.symbol=? AND s.interval=? AND s.adjustment=? AND s.session=? AND s.schema_version=? AND c.state>=? AND c.from_ts<=? AND c.to_ts>=?)`, id.Provider, id.Market, id.Symbol, id.Interval, id.Adjustment, id.Session, id.Schema, cacheVerified, from, to).Scan(&covered)
	return covered != 0, err
}

func (s *sqliteKlineStore) readLatest(ctx context.Context, id sqliteSeriesIdentity, limit int, verified bool) ([]market.Bar, error) {
	return s.query(ctx, id, 0, limit, verified)
}

func (s *sqliteKlineStore) readBefore(ctx context.Context, id sqliteSeriesIdentity, end int64, limit int, verified bool) ([]market.Bar, error) {
	return s.query(ctx, id, end, limit, verified)
}

func (s *sqliteKlineStore) close() error {
	if s == nil || s.db == nil || s.closed {
		return nil
	}
	s.closed = true
	return s.db.Close()
}

func (s *sqliteKlineStore) deleteSeries(ctx context.Context, id sqliteSeriesIdentity) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM series WHERE provider=? AND market=? AND symbol=? AND interval=? AND adjustment=? AND session=? AND schema_version=?`, id.Provider, id.Market, id.Symbol, id.Interval, id.Adjustment, id.Session, id.Schema)
	if err != nil {
		s.lastErr = err
	}
	return err
}

func (s *sqliteKlineStore) deleteGroup(ctx context.Context, symbol, provider, marketName string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM series WHERE symbol=? AND provider=? AND market=?`, symbol, provider, marketName)
	if err != nil {
		s.lastErr = err
	}
	return err
}

func (s *sqliteKlineStore) deleteAll(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM series`); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

func (s *sqliteKlineStore) stats(ctx context.Context) (sqliteCacheStats, error) {
	var out sqliteCacheStats
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM series`).Scan(&out.Series)
	if err == nil {
		err = s.db.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(MIN(bar_ts),0), COALESCE(MAX(bar_ts),0) FROM candles`).Scan(&out.Candles, &out.Oldest, &out.Newest)
	}
	if err == nil {
		err = s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(CASE WHEN state>=? THEN 1 ELSE 0 END),0), COALESCE(SUM(CASE WHEN state<? THEN 1 ELSE 0 END),0) FROM candles`, cacheVerified, cacheVerified).Scan(&out.VerifiedCandles, &out.PendingCandles)
	}
	if info, statErr := os.Stat(s.path); statErr == nil {
		out.Bytes = info.Size()
	}
	if info, statErr := os.Stat(s.path + "-wal"); statErr == nil {
		out.WALBytes = info.Size()
	}
	if info, statErr := os.Stat(s.path + "-shm"); statErr == nil {
		out.SHMBytes = info.Size()
	}
	if s.lastErr != nil {
		out.LastError = s.lastErr.Error()
	}
	return out, err
}
