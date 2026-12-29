package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
)

// ensureLongbridgeStorage keeps the Longbridge OAuth token directory inside
// Application Support. openapi-go hardcodes ~/.longbridge, but iOS can drop
// files at the data container root on an IPA update while Library survives.
// A symlink lets the SDK keep using its path.
func ensureLongbridgeStorage(settingsFile string) {
	if runtime.GOOS != "ios" || settingsFile == "" {
		return
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return
	}
	_ = ensureLongbridgeHome(home, settingsFile)
}

func ensureLongbridgeHome(home, settingsFile string) error {
	if home == "" || settingsFile == "" {
		return nil
	}
	link := filepath.Join(home, ".longbridge")
	target := filepath.Join(filepath.Dir(settingsFile), "longbridge")
	if err := os.MkdirAll(target, 0o700); err != nil {
		return err
	}
	if fi, err := os.Lstat(link); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 {
			if dest, err := os.Readlink(link); err == nil && dest == target {
				return nil
			}
			if err := os.Remove(link); err != nil {
				return err
			}
		} else if fi.IsDir() {
			if err := mergeMoveDir(link, target); err != nil {
				return err
			}
			if err := os.RemoveAll(link); err != nil {
				return err
			}
		} else if err := os.Remove(link); err != nil {
			return err
		}
	}
	return os.Symlink(target, link)
}

func mergeMoveDir(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, err := filepath.Rel(src, path)
		if err != nil || rel == "." {
			return nil
		}
		out := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(out, 0o700)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		if _, err := os.Lstat(out); err == nil {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		if err := os.MkdirAll(filepath.Dir(out), 0o700); err != nil {
			return err
		}
		return writeAtomic(out, data, 0o600)
	})
}

// mobileCacheDir keeps K-line and symbol caches in Application Support on iOS
// so an IPA update does not clear them with Library/Caches.
func mobileCacheDir(settingsFile string) string {
	old := iconDir()
	if runtime.GOOS != "ios" || settingsFile == "" {
		return old
	}
	dir := filepath.Join(filepath.Dir(settingsFile), "cache")
	if old != "" && old != dir {
		if _, err := os.Stat(old); err == nil {
			if _, err := os.Stat(dir); err != nil {
				_ = os.MkdirAll(filepath.Dir(dir), 0o700)
				if os.Rename(old, dir) == nil {
					return dir
				}
			}
		}
	}
	return dir
}
