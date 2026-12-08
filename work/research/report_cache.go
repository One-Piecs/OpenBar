package research

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
)

const MaxReportCacheBytes = 16 << 20
const cacheName = "research-report-v1.json"

// ReportCache is one disposable slot in a trusted, private, existing directory.
// It is not an archive or a source of authoritative observations. One caller
// owns the directory; no cross-process locking or retention policy is implied.
type ReportCache struct{ path string }
type cacheRecord struct {
	Version int    `json:"version"`
	Key     string `json:"key"`
	SHA256  string `json:"sha256"`
	Report  []byte `json:"report"`
}

func hash(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
func validDigest(s string) bool {
	b, e := hex.DecodeString(s)
	return e == nil && len(b) == 32 && hex.EncodeToString(b) == s
}

func OpenReportCache(dir string) (*ReportCache, error) {
	if dir == "" {
		return nil, errors.New("empty cache directory")
	}
	st, e := os.Stat(dir)
	if e != nil {
		return nil, e
	}
	if !st.IsDir() {
		return nil, errors.New("cache requires existing private directory")
	}
	return &ReportCache{filepath.Join(dir, cacheName)}, nil
}

// BuildDigest binds the exact executable bytes, including toolchain and local
// modifications. The executable and directory must remain trusted and stable.
func BuildDigest() (string, error) {
	path, e := os.Executable()
	if e != nil {
		return "", e
	}
	f, e := os.Open(path)
	if e != nil {
		return "", e
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil {
		return "", e
	}
	const maxBinary = 512 << 20
	if !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > maxBinary {
		return "", errors.New("unsupported executable size")
	}
	h := sha256.New()
	n, e := io.Copy(h, io.LimitReader(f, maxBinary+1))
	if e != nil {
		return "", e
	}
	if n != st.Size() {
		return "", errors.New("executable changed during hashing")
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Load treats missing, malformed, oversized, or wrong-key records as misses.
// Other I/O errors remain visible. A checksum protects against accidental
// corruption, not an adversary who can rewrite the private cache directory.
func (c *ReportCache) Load(key string) ([]byte, bool, error) {
	if !validDigest(key) {
		return nil, false, errors.New("invalid cache key")
	}
	st, e := os.Lstat(c.path)
	if errors.Is(e, os.ErrNotExist) {
		return nil, false, nil
	}
	if e != nil {
		return nil, false, e
	}
	if !st.Mode().IsRegular() {
		return nil, false, errors.New("cache slot must be a regular file")
	}
	if st.Size() > MaxReportCacheBytes {
		return nil, false, nil
	}
	f, e := os.Open(c.path)
	if e != nil {
		return nil, false, e
	}
	defer f.Close()
	st, e = f.Stat()
	if e != nil {
		return nil, false, e
	}
	if !st.Mode().IsRegular() {
		return nil, false, errors.New("invalid cache slot")
	}
	raw, e := io.ReadAll(io.LimitReader(f, MaxReportCacheBytes+1))
	if e != nil {
		return nil, false, e
	}
	if len(raw) > MaxReportCacheBytes {
		return nil, false, nil
	}
	var r cacheRecord
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&r) != nil || d.Decode(new(any)) != io.EOF || r.Version != 1 || r.Key != key || len(r.Report) == 0 || !json.Valid(r.Report) || hash(r.Report) != r.SHA256 {
		return nil, false, nil
	}
	return bytes.Clone(r.Report), true, nil
}

// Save writes one bounded checksummed record, syncs and closes the temporary
// file before rename. No guarantee of atomic replacement on every filesystem;
// after interruption a missing or corrupt cache is a miss, not lost evidence.
func (c *ReportCache) Save(key string, report []byte) error {
	if !validDigest(key) || len(report) == 0 || len(report) > MaxReportCacheBytes || !json.Valid(report) {
		return errors.New("invalid cache report")
	}
	raw, e := json.Marshal(cacheRecord{1, key, hash(report), report})
	if e != nil {
		return e
	}
	if len(raw) > MaxReportCacheBytes {
		return errors.New("cache record too large")
	}
	st, e := os.Lstat(c.path)
	if e == nil && !st.Mode().IsRegular() {
		return errors.New("cache slot must be a regular file")
	}
	if e != nil && !errors.Is(e, os.ErrNotExist) {
		return e
	}
	f, e := os.CreateTemp(filepath.Dir(c.path), ".research-report-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if _, e = f.Write(raw); e != nil {
		return e
	}
	if e = f.Sync(); e != nil {
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	return os.Rename(f.Name(), c.path)
}
