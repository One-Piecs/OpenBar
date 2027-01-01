package main

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testAPK = "OpenBar-v9.9.0-android-arm64.apk"

// apkReleases serves version 9.9.0 with the APK apk, whose checksum it says
// is that of summed, and counts the APK's downloads.
func apkReleases(t *testing.T, apk, summed string) (androidUpdater, *int) {
	downloads := new(int)
	mux := http.NewServeMux()
	mux.Handle("/latest", http.RedirectHandler("/tag/v9.9.0", http.StatusFound))
	mux.HandleFunc("/tag/v9.9.0", func(http.ResponseWriter, *http.Request) {})
	mux.HandleFunc("/download/v9.9.0/SHA256SUMS", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, "%064d  OpenBar.exe\n%x  %s\n", 0, sha256.Sum256([]byte(summed)), testAPK)
	})
	mux.HandleFunc("/download/v9.9.0/"+testAPK, func(w http.ResponseWriter, _ *http.Request) {
		*downloads++
		fmt.Fprint(w, apk)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return androidUpdater{releases: srv.URL, version: "0.20.17", dir: filepath.Join(t.TempDir(), "update"), client: srv.Client()}, downloads
}

// On Android 下载并更新 downloads the APK and opens the system's installer.
// Sent to allow installing first, 安装更新 goes on with the same download.
func TestAndroidUpdateAsksPermissionThenInstalls(t *testing.T) {
	u, downloads := apkReleases(t, "new apk", "new apk")
	os.MkdirAll(u.dir, 0o700)
	os.WriteFile(filepath.Join(u.dir, "OpenBar-v9.8.0-android-arm64.apk"), []byte("old apk"), 0o600)
	allowed, opened := false, 0
	u.install = func(apk string) error {
		if got, err := os.ReadFile(apk); err != nil || string(got) != "new apk" {
			t.Errorf("installs %q, %v", got, err)
		}
		if !allowed {
			return errNeedInstallPermission
		}
		opened++
		return nil
	}
	a, tt := phoneApp(393, 759)
	a.spawn = func(f func()) { f() }
	a.upd = updates{enabled: true, mobileInstall: true, check: u.check, relaunch: func() { t.Error("relaunched") }}
	a.checkUpdate(false)
	tt.Frame()
	click(t, tt, "新版本 9.9.0")
	click(t, tt, "下载并更新")
	if a.upd.stage != updateReady || a.upd.progress != 1 || !tt.HasText("请在系统设置里允许 OpenBar 安装未知应用，回来后点「安装更新」") {
		t.Fatalf("stage %v, progress %v, says %q", a.upd.stage, a.upd.progress, a.upd.err)
	}
	shot(t, tt, "update-android-permission")
	allowed = true
	click(t, tt, "安装更新")
	click(t, tt, "安装更新") // dismissed, the installer opens again
	if opened != 2 || *downloads != 1 || a.upd.err != "" {
		t.Fatalf("opened %d times, downloaded %d, says %q", opened, *downloads, a.upd.err)
	}
	if files, _ := os.ReadDir(u.dir); len(files) != 1 || files[0].Name() != testAPK {
		t.Fatalf("the folder holds %v", files)
	}
}

// An APK that is not the one SHA256SUMS names never reaches the installer,
// and the version already installed is no update.
func TestAndroidUpdateChecksTheDownload(t *testing.T) {
	u, _ := apkReleases(t, "tampered apk", "new apk")
	u.install = func(string) error { t.Error("installs a tampered apk"); return nil }
	found, err := u.check(t.Context())
	if err != nil || found == nil {
		t.Fatal(found, err)
	}
	if err := found.install(t.Context(), func(int64, int64) {}); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("installing a tampered apk: %v", err)
	}
	u.version = "9.9.0"
	if found, err := u.check(t.Context()); found != nil || err != nil {
		t.Fatalf("9.9.0 updates to %v, %v", found, err)
	}
}
