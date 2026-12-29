package main

import (
	"os"
	"strings"
)

// os.Environ on iOS can carry raw entries without '=' from the host process.
// Longbridge's config reader rejects the whole environment when one exists,
// so drop entries that are not key=value.
func sanitizeGoEnviron() {
	valid, dropped := filterValidEnviron(os.Environ())
	if dropped == 0 {
		return
	}
	os.Clearenv()
	for _, entry := range valid {
		if key, value, ok := strings.Cut(entry, "="); ok && key != "" {
			_ = os.Setenv(key, value)
		}
	}
}

func filterValidEnviron(entries []string) (valid []string, dropped int) {
	valid = make([]string, 0, len(entries))
	for _, entry := range entries {
		sep := strings.IndexByte(entry, '=')
		if sep <= 0 {
			dropped++
			continue
		}
		valid = append(valid, entry)
	}
	return valid, dropped
}
