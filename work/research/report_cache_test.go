package research

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReportCacheReopenAndCorruption(t *testing.T) {
	dir := t.TempDir()
	c, e := OpenReportCache(dir)
	if e != nil {
		t.Fatal(e)
	}
	k := hash([]byte("key"))
	other := hash([]byte("other"))
	raw := []byte(`{"price":"<1.00>", "id":9007199254740993}`)
	if _, ok, e := c.Load(k); e != nil || ok {
		t.Fatal(ok, e)
	}
	if e = c.Save(k, raw); e != nil {
		t.Fatal(e)
	}
	c, e = OpenReportCache(dir)
	if e != nil {
		t.Fatal(e)
	}
	got, ok, e := c.Load(k)
	if e != nil || !ok || !bytes.Equal(got, raw) {
		t.Fatal(string(got), ok, e)
	}
	got[0] = 0
	got, ok, e = c.Load(k)
	if e != nil || !ok || !bytes.Equal(got, raw) {
		t.Fatal(ok, e)
	}
	if _, ok, e = c.Load(other); e != nil || ok {
		t.Fatal(ok, e)
	}
	if e = c.Save(other, []byte(`{"v":2}`)); e != nil {
		t.Fatal(e)
	}
	if _, ok, e = c.Load(k); e != nil || ok {
		t.Fatal(ok, e)
	}
	data, e := os.ReadFile(c.path)
	if e != nil {
		t.Fatal(e)
	}
	data = bytes.Replace(data, []byte(hash([]byte(`{"v":2}`))), []byte(strings.Repeat("0", 64)), 1)
	if e = os.WriteFile(c.path, data, 0600); e != nil {
		t.Fatal(e)
	}
	if _, ok, e = c.Load(other); e != nil || ok {
		t.Fatal(ok, e)
	}
	if e = os.Truncate(c.path, MaxReportCacheBytes+1); e != nil {
		t.Fatal(e)
	}
	if _, ok, e = c.Load(other); e != nil || ok {
		t.Fatal(ok, e)
	}
	if e = c.Save(other, []byte(`not-json`)); e == nil {
		t.Fatal("invalid JSON")
	}
	if e = os.Remove(c.path); e != nil {
		t.Fatal(e)
	}
	if e = os.Mkdir(c.path, 0700); e != nil {
		t.Fatal(e)
	}
	if _, _, e = c.Load(k); e == nil {
		t.Fatal("directory admitted")
	}
	if e = c.Save(k, raw); e == nil {
		t.Fatal("directory replaced")
	}
	if _, e = OpenReportCache(filepath.Join(dir, "missing")); e == nil {
		t.Fatal("created missing dir")
	}
}
func TestBuildDigest(t *testing.T) {
	a, e := BuildDigest()
	if e != nil || !validDigest(a) {
		t.Fatal(a, e)
	}
	b, e := BuildDigest()
	if e != nil || a != b {
		t.Fatal(a, b, e)
	}
}
