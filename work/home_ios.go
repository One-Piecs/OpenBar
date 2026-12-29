//go:build ios

package main

/*
#cgo CFLAGS: -x objective-c
#import <Foundation/Foundation.h>
#include <stdlib.h>

static char *openbar_ios_home(void) {
	return strdup([NSHomeDirectory() fileSystemRepresentation]);
}

static char *openbar_ios_tmp(void) {
	return strdup([NSTemporaryDirectory() fileSystemRepresentation]);
}
*/
import "C"

import (
	"os"
	"unsafe"
)

// init gives Go the sandbox's home and temporary directories. The iOS host
// does not export HOME to the process, which leaves os.UserConfigDir, the
// Longbridge OAuth token path and the SQLite cache without a directory.
func init() {
	setPathFromC("HOME", C.openbar_ios_home())
	setPathFromC("TMPDIR", C.openbar_ios_tmp())
}

func setPathFromC(name string, value *C.char) {
	if value == nil {
		return
	}
	defer C.free(unsafe.Pointer(value))
	if dir := C.GoString(value); dir != "" {
		_ = os.Setenv(name, dir)
	}
}
