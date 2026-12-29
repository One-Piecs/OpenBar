//go:build ios

package main

/*
#cgo CFLAGS: -x objective-c
#import <Foundation/Foundation.h>
#include <stdlib.h>
#include <string.h>

static const char *openbar_ios_fixed_home(void) { return getenv("CFFIXED_USER_HOME"); }
static const char *openbar_ios_env_home(void) { return getenv("HOME"); }
static const char *openbar_ios_env_tmp(void) { return getenv("TMPDIR"); }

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

import "os"

func prepareMobilePaths() {
	// The host may set the guest environment after process startup. In
	// LiveContainer the temporary directory can belong to the host.
	fixedHome := C.GoString(C.openbar_ios_fixed_home())
	envHome := C.GoString(C.openbar_ios_env_home())
	tmp := C.GoString(C.openbar_ios_env_tmp())
	if tmp == "" {
		tmp = os.Getenv("TMPDIR")
	}

	sanitizeGoEnviron()
	home := selectIOSHome(fixedHome, envHome, tmp)
	if home == "" {
		home = C.GoString(C.openbar_ios_home())
	}
	if home != "" {
		_ = os.Setenv("HOME", home)
	}
	if tmp == "" {
		tmp = C.GoString(C.openbar_ios_tmp())
	}
	if tmp != "" {
		_ = os.Setenv("TMPDIR", tmp)
	}
}
