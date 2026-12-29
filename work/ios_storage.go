package main

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"runtime"

	lbhub "github.com/One-Piecs/longbridge-hub/v2/hub"
)

type mobileStorage struct {
	longbridgeStorageErr bool
	cacheStorageErr      bool
}

func (a *application) prepareMobileStorage() {
	a.icons.dir = iconDir()
	if runtime.GOOS != "ios" {
		return
	}
	home, homeErr := os.UserHomeDir()
	if homeErr != nil || a.file == "" {
		a.longbridgeStorageErr, a.cacheStorageErr = true, true
		log.Print("OpenBar iOS storage: container or settings path unavailable")
		return
	}

	target := filepath.Join(filepath.Dir(a.file), "longbridge")
	a.logIOSStorage(home, target, a.icons.dir, "before")
	hubErr := prepareLongbridgeStorage(home, a.file, a.hubOAuthPath())
	cacheDir, cacheErr := migrateMobileCache(a.icons.dir, a.file)
	a.icons.dir = cacheDir
	a.longbridgeStorageErr, a.cacheStorageErr = hubErr != nil, cacheErr != nil
	log.Printf("OpenBar iOS storage: longbridge_migration=%s cache_migration=%s", storageResult(hubErr), storageResult(cacheErr))
	a.logIOSStorage(home, target, a.icons.dir, "after")
}

func ensureLongbridgeHome(home, settingsFile string) error {
	link := filepath.Join(home, ".longbridge")
	target := filepath.Join(filepath.Dir(settingsFile), "longbridge")
	if err := os.MkdirAll(target, 0o700); err != nil {
		return err
	}
	for _, dir := range []string{target, filepath.Join(target, "openapi"), filepath.Join(target, "openapi", "tokens")} {
		if info, err := os.Lstat(dir); err == nil && !info.IsDir() {
			return fmt.Errorf("unexpected Longbridge storage directory type: %s", info.Mode().Type())
		} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	relative, err := filepath.Rel(home, target)
	if err != nil {
		return err
	}
	info, err := os.Lstat(link)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return os.Symlink(relative, link)
	case err != nil:
		return err
	case info.Mode()&os.ModeSymlink != 0:
		if dest, err := os.Readlink(link); err == nil && dest == relative {
			return nil
		}
		stage, err := os.MkdirTemp(home, ".openbar-link-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(stage)
		stagedLink := filepath.Join(stage, "link")
		if err := os.Symlink(relative, stagedLink); err != nil {
			return err
		}
		return os.Rename(stagedLink, link)
	case !info.IsDir():
		return fmt.Errorf("unexpected Longbridge storage type: %s", info.Mode().Type())
	}

	if err := copyLegacyLongbridge(link, target); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(home, ".openbar-migration-")
	if err != nil {
		return err
	}
	backup := filepath.Join(stage, "longbridge")
	if err := os.Rename(link, backup); err != nil {
		os.Remove(stage)
		return err
	}
	if err := os.Symlink(relative, link); err != nil {
		restoreErr := os.Rename(backup, link)
		os.Remove(stage)
		return errors.Join(err, restoreErr)
	}
	return os.RemoveAll(stage)
}

func copyLegacyLongbridge(src, dst string) error {
	return filepath.WalkDir(src, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		out := filepath.Join(dst, relative)
		if entry.IsDir() {
			if info, err := os.Lstat(out); err == nil && !info.IsDir() {
				return fmt.Errorf("unexpected Longbridge storage directory type: %s", info.Mode().Type())
			}
			return os.MkdirAll(out, 0o700)
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("unexpected legacy Longbridge entry type: %s", entry.Type())
		}
		return copyLongbridgeFile(path, out)
	})
}

func copyLongbridgeFile(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if info, err := os.Lstat(dst); err == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("unexpected Longbridge storage file type: %s", info.Mode().Type())
		}
		existing, err := os.ReadFile(dst)
		if err != nil {
			return err
		}
		if !bytes.Equal(existing, data) {
			return errors.New("Longbridge credential migration conflict")
		}
		return nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return writeMobileCredential(dst, data)
}

func migrateMobileCache(old, settingsFile string) (string, error) {
	target := filepath.Join(filepath.Dir(settingsFile), "cache")
	if old == "" || old == target {
		return target, nil
	}
	if info, err := os.Stat(target); err == nil {
		if !info.IsDir() {
			return target, errors.New("iOS cache destination is not a directory")
		}
		if err := moveLegacyKlineCache(old, target); err != nil {
			return old, err
		}
		return target, nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return target, err
	}
	info, err := os.Lstat(old)
	if errors.Is(err, fs.ErrNotExist) {
		return target, nil
	}
	if err != nil {
		return target, err
	}
	if !info.IsDir() {
		return target, errors.New("legacy iOS cache is not a directory")
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return old, err
	}
	if err := os.Rename(old, target); err != nil {
		return old, err
	}
	return target, nil
}

func moveLegacyKlineCache(old, target string) error {
	src, dst := filepath.Join(old, "klines"), filepath.Join(target, "klines")
	dstInfo, err := os.Lstat(dst)
	if err == nil {
		if !dstInfo.IsDir() {
			return errors.New("iOS K-line cache destination is not a directory")
		}
		entries, err := os.ReadDir(dst)
		if err != nil || len(entries) != 0 {
			return err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	info, err := os.Lstat(src)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("legacy iOS K-line cache is not a directory")
	}
	if dstInfo != nil {
		if err := os.Remove(dst); err != nil {
			return err
		}
	}
	return os.Rename(src, dst)
}

func (a *application) logIOSStorage(home, longbridge, cache, stage string) {
	cfg := a.hubOAuthPath()
	log.Printf("OpenBar iOS storage %s: settings=%q %s oauth_config=%s", stage, a.file, storageFileStatus(a.file), storageFileStatus(cfg))
	link := filepath.Join(home, ".longbridge")
	dest, err := os.Readlink(link)
	id := lbhub.ReadSavedOAuthClientID(cfg)
	sdkToken, persistentToken := "no_client", "no_client"
	if id != "" && filepath.IsLocal(id) && filepath.Base(id) == id {
		sdkToken = storageFileStatus(lbhub.ResolveOAuthTokenPath(id, home))
		persistentToken = storageFileStatus(filepath.Join(longbridge, "openapi", "tokens", id))
	}
	log.Printf("OpenBar iOS storage %s: longbridge_link=%q %s sdk_token=%s persistent_token=%s", stage, dest, storageResult(err), sdkToken, persistentToken)
	if cache != "" {
		root := filepath.Join(cache, "klines")
		size, count := int64(0), 0
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.Name() == "data.json" && entry.Type().IsRegular() {
				info, err := entry.Info()
				if err != nil {
					return err
				}
				size += info.Size()
				count++
			}
			return nil
		})
		log.Printf("OpenBar iOS storage %s: cache=%q policy=%s data_files=%d data_bytes=%d inventory=%s", stage, root, storageFileStatus(filepath.Join(root, "policy.json")), count, size, storageResult(err))
	}
}

func storageFileStatus(path string) string {
	info, err := os.Stat(path)
	if err != nil {
		return storageResult(err)
	}
	if !info.Mode().IsRegular() {
		return "not_regular"
	}
	return fmt.Sprintf("present:%d", info.Size())
}

func storageResult(err error) string {
	switch {
	case err == nil:
		return "ok"
	case errors.Is(err, fs.ErrNotExist):
		return "missing"
	case errors.Is(err, fs.ErrPermission):
		return "permission"
	default:
		var pathErr *fs.PathError
		if errors.As(err, &pathErr) {
			return fmt.Sprintf("%s:%v", pathErr.Op, pathErr.Err)
		}
		var linkErr *os.LinkError
		if errors.As(err, &linkErr) {
			return fmt.Sprintf("%s:%v", linkErr.Op, linkErr.Err)
		}
		return "error"
	}
}
