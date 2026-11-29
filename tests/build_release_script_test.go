//go:build !wasm

package sitec_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"webtyp.com/sitec"
)

// TestRelease_ScriptWithoutSourceMap keeps the Go source out of what the
// browser downloads: the released script names no source map and no .map
// file is written next to it.
func TestRelease_ScriptWithoutSourceMap(t *testing.T) {
	dir := releaseProject(t, "package main\n\nfunc main() { println(\"hello\") }\n", "")
	if err := sitec.Build(dir, "web/public"); err != nil {
		t.Fatal(err)
	}
	var scripts int
	err := filepath.WalkDir(filepath.Join(dir, "web", "public"), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		switch filepath.Ext(p) {
		case ".map":
			t.Errorf("release wrote a source map: %s", p)
		case ".js":
			scripts++
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			if strings.Contains(string(b), "sourceMappingURL") {
				t.Errorf("%s names a source map", p)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if scripts == 0 {
		t.Fatal("release wrote no script: the check above saw nothing")
	}
}
