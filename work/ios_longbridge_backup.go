package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"runtime"

	lbhub "github.com/One-Piecs/longbridge-hub/v2/hub"
)

func longbridgeTokenPaths(home, config string) (active, backup string) {
	id := lbhub.ReadSavedOAuthClientID(config)
	if home == "" || !filepath.IsLocal(id) || filepath.Base(id) != id {
		return "", ""
	}
	return lbhub.ResolveOAuthTokenPath(id, home), filepath.Join(filepath.Dir(config), "longbridge", "openapi", "tokens", id)
}

func prepareLongbridgeStorage(home, settings, config string) error {
	linkErr := ensureLongbridgeHome(home, settings)
	active, backup := longbridgeTokenPaths(home, config)
	if active == "" {
		return linkErr
	}
	if _, err := os.Stat(active); !errors.Is(err, fs.ErrNotExist) {
		return errors.Join(linkErr, err)
	}
	if _, err := os.Stat(backup); errors.Is(err, fs.ErrNotExist) {
		return linkErr
	} else if err != nil {
		return errors.Join(linkErr, err)
	}
	if err := safeKlinePath(filepath.Dir(config), backup); err != nil {
		return errors.Join(linkErr, err)
	}
	return copyLongbridgeToken(backup, active)
}

func copyLongbridgeToken(src, dst string) error {
	srcInfo, err := os.Stat(src)
	if err != nil {
		return err
	}
	if !srcInfo.Mode().IsRegular() {
		return errors.New("Longbridge token is not a regular file")
	}
	if dstInfo, err := os.Stat(dst); err == nil && os.SameFile(srcInfo, dstInfo) {
		return nil
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	var token struct {
		AccessToken string `json:"access_token"`
		ExpiresAt   int64  `json:"expires_at"`
	}
	if json.Unmarshal(data, &token) != nil || token.AccessToken == "" || token.ExpiresAt <= 0 {
		return errors.New("Longbridge token is incomplete")
	}
	return writeMobileCredential(dst, data)
}

func writeMobileCredential(dst string, data []byte) error {
	dir := filepath.Dir(dst)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".longbridge-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, writeErr := tmp.Write(data)
	if err := errors.Join(writeErr, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), dst)
}

func (a *application) backupMobileLongbridge() {
	if runtime.GOOS != "ios" {
		return
	}
	home, _ := os.UserHomeDir()
	config := a.hubOAuthPath()
	active, backup := longbridgeTokenPaths(home, config)
	if active == "" {
		return
	}
	err := safeKlinePath(filepath.Dir(config), backup)
	if err == nil {
		err = copyLongbridgeToken(active, backup)
	}
	a.longbridgeStorageErr = err != nil
	log.Printf("OpenBar iOS storage: longbridge_backup=%s", storageResult(err))
}

func (a *application) mobileLongbridgeLogoutCleanup() func() {
	if runtime.GOOS != "ios" {
		return func() {}
	}
	home, _ := os.UserHomeDir()
	config := a.hubOAuthPath()
	_, backup := longbridgeTokenPaths(home, config)
	return func() {
		if backup == "" || lbhub.ReadSavedOAuthClientID(config) != "" {
			return
		}
		if err := safeKlinePath(filepath.Dir(config), backup); err != nil {
			log.Printf("OpenBar iOS storage: logout_backup=%s", storageResult(err))
			return
		}
		err := os.Remove(backup)
		a.longbridgeStorageErr = err != nil && !errors.Is(err, fs.ErrNotExist)
	}
}
