//go:build ios

package main

/*
#cgo CFLAGS: -x objective-c
#import <Foundation/Foundation.h>
#include <stdlib.h>
#include <string.h>

static char openbarIOSHome[4096];
static char openbarIOSTmp[4096];

static const char *openbar_ios_home(void) {
	@autoreleasepool {
		const char *p = [NSHomeDirectory() fileSystemRepresentation];
		if (!p) return NULL;
		strlcpy(openbarIOSHome, p, sizeof(openbarIOSHome));
		return openbarIOSHome;
	}
}

static const char *openbar_ios_tmp(void) {
	@autoreleasepool {
		const char *p = [NSTemporaryDirectory() fileSystemRepresentation];
		if (!p) return NULL;
		strlcpy(openbarIOSTmp, p, sizeof(openbarIOSTmp));
		return openbarIOSTmp;
	}
}
*/
import "C"

import (
	"os"
	"path/filepath"
)

// prepareMobilePaths gives Go the sandbox's home and temporary directories.
// The iOS host does not export HOME to the process, which leaves
// os.UserConfigDir, the Longbridge OAuth token path and the SQLite cache
// without a directory.
func prepareMobilePaths() {
	sanitizeGoEnviron()
	if home, ok := homeFromTempDir(); ok {
		_ = os.Setenv("HOME", home)
		return
	}
	setPathFromC("HOME", C.openbar_ios_home())
	setPathFromC("TMPDIR", C.openbar_ios_tmp())
}

// homeFromTempDir derives the app container from TMPDIR, when the host sets
// it to <container>/tmp. It avoids Objective-C on the common path.
func homeFromTempDir() (string, bool) {
	tmp := filepath.Clean(os.Getenv("TMPDIR"))
	if !filepath.IsAbs(tmp) || tmp == string(filepath.Separator) {
		return "", false
	}
	home := filepath.Dir(tmp)
	if home == string(filepath.Separator) || home == tmp {
		return "", false
	}
	if info, err := os.Stat(filepath.Join(home, "Library")); err != nil || !info.IsDir() {
		return "", false
	}
	return home, true
}

func setPathFromC(name string, value *C.char) {
	if value == nil {
		return
	}
	if dir := C.GoString(value); dir != "" {
		_ = os.Setenv(name, dir)
	}
}
