package main

import (
	"os"
	"path/filepath"
)

func selectIOSHome(fixedHome, envHome, tmp string) string {
	for _, candidate := range []string{fixedHome, envHome} {
		if hasIOSLibrary(candidate) {
			return filepath.Clean(candidate)
		}
	}
	tmp = filepath.Clean(tmp)
	if filepath.IsAbs(tmp) {
		if candidate := filepath.Dir(tmp); hasIOSLibrary(candidate) {
			return candidate
		}
	}
	return ""
}

func hasIOSLibrary(path string) bool {
	if !filepath.IsAbs(path) || filepath.Dir(path) == path {
		return false
	}
	info, err := os.Stat(filepath.Join(path, "Library"))
	return err == nil && info.IsDir()
}
