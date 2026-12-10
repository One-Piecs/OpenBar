package analysis

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// The new engines may import other explicitly allowed engine/market packages,
// but never application UI, Pine, or runtime orchestration packages.
func TestEngineImportBoundaries(t *testing.T) {
	for _, tc := range []struct {
		dir string
		allowed map[string]bool
	}{
		{".", map[string]bool{"candle/market": true}},
		{"../chanlun", map[string]bool{"candle/market": true, "candle/analysis": true}},
		{"../confluence", map[string]bool{"candle/market": true, "candle/chanlun": true, "candle/wave": true, "candle/analysis": true}},
	} {
		entries, err := os.ReadDir(tc.dir)
		if err != nil { t.Fatal(err) }
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") { continue }
			path := filepath.Join(tc.dir, e.Name())
			file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
			if err != nil { t.Fatal(err) }
			for _, spec := range file.Imports {
				p, err := strconv.Unquote(spec.Path.Value)
				if err != nil { t.Fatal(err) }
				first, _, _ := strings.Cut(p, "/")
				if (strings.Contains(first, ".") || first == "candle") && !tc.allowed[p] {
					t.Errorf("%s imports forbidden dependency %s", path, p)
				}
			}
		}
	}
}
