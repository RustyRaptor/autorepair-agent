// Package arch holds tests that defend the architecture, not behavior.
package arch_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// TestFrameworkNeverImportsAnAdapter: internal/** must not know about a target.
// The adapter depends on the framework, never the other way round.
func TestFrameworkNeverImportsAnAdapter(t *testing.T) {
	root := filepath.Join("..", "..")
	checked := 0
	err := filepath.WalkDir(filepath.Join(root, "internal"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") {
			return err
		}
		file, perr := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if perr != nil {
			return perr
		}
		for _, imp := range file.Imports {
			if strings.Contains(imp.Path.Value, "/adapters/") {
				t.Errorf("%s imports an adapter: %s", path, imp.Path.Value)
			}
		}
		checked++
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if checked == 0 {
		t.Fatal("no internal files were checked; the guard is not looking anywhere")
	}
}
