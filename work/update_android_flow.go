package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
)

var (
	errNoPackage             = errors.New("the release has no package for this device")
	errNeedInstallPermission = errors.New("the system does not let OpenBar install apps yet")
	errOpenInstaller         = errors.New("the system's installer did not open")
)

// androidUpdater finds and downloads OpenBar's APK in the GitHub releases.
// Only installing it is Android's own, so the rest is tested everywhere.
type androidUpdater struct {
	releases string // the page of releases, releasesPage
	version  string // of this copy
	dir      string // keeps the downloaded APK
	client   *http.Client
	install  func(apk string) error // opens the system's installer
}

// check reads the newest version from where releases/latest redirects, which
// unlike GitHub's API has no limit an address shared by many phones runs into.
func (u androidUpdater) check(ctx context.Context) (*release, error) {
	latest, err := u.request(ctx, http.MethodHead, "/latest")
	if err != nil {
		return nil, err
	}
	latest.Body.Close()
	tag := path.Base(latest.Request.URL.Path)
	version, ok := strings.CutPrefix(tag, "v")
	if !ok {
		return nil, errNoPackage
	}
	if mygo.CompareUpdateVersions(version, u.version) <= 0 {
		return nil, nil
	}
	name := "OpenBar-" + tag + "-android-arm64.apk"
	sum, err := u.checksum(ctx, tag, name)
	if err != nil {
		return nil, err
	}
	return &release{Version: version, install: func(ctx context.Context, progress func(done, total int64)) error {
		apk := filepath.Join(u.dir, name)
		if got, err := fileSum(apk); err != nil || got != sum {
			if err := u.download(ctx, "/download/"+tag+"/"+name, apk, sum, progress); err != nil {
				return err
			}
		}
		return u.install(apk)
	}}, nil
}

func (u androidUpdater) request(ctx context.Context, method, page string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, u.releases+page, nil)
	if err != nil {
		return nil, err
	}
	res, err := u.client.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, fmt.Errorf("%s: %s", req.URL, res.Status)
	}
	return res, nil
}

// checksum is the SHA-256 that the release's SHA256SUMS gives for name.
func (u androidUpdater) checksum(ctx context.Context, tag, name string) (string, error) {
	res, err := u.request(ctx, http.MethodGet, "/download/"+tag+"/SHA256SUMS")
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	sums, err := io.ReadAll(res.Body)
	if err != nil {
		return "", err
	}
	for line := range strings.Lines(string(sums)) {
		if f := strings.Fields(line); len(f) == 2 && f[1] == name {
			return f[0], nil
		}
	}
	return "", errNoPackage
}

// download puts the APK at apk once its checksum is right, in place of
// whatever the folder held: older versions and downloads cut short.
func (u androidUpdater) download(ctx context.Context, page, apk, sum string, progress func(done, total int64)) error {
	if err := os.RemoveAll(u.dir); err != nil {
		return err
	}
	if err := os.MkdirAll(u.dir, 0o700); err != nil {
		return err
	}
	res, err := u.request(ctx, http.MethodGet, page)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	part := apk + ".part"
	f, err := os.Create(part)
	if err != nil {
		return err
	}
	_, err = io.Copy(io.MultiWriter(f, &progressWriter{total: res.ContentLength, report: progress}), res.Body)
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	got, err := fileSum(part)
	if err != nil {
		return err
	}
	if got != sum {
		return fmt.Errorf("%s: SHA-256 is %s, want %s", filepath.Base(apk), got, sum)
	}
	return os.Rename(part, apk)
}

type progressWriter struct {
	done, total int64
	report      func(done, total int64)
}

func (w *progressWriter) Write(p []byte) (int, error) {
	w.done += int64(len(p))
	w.report(w.done, w.total)
	return len(p), nil
}

func fileSum(name string) (string, error) {
	f, err := os.Open(name)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
