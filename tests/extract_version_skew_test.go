//go:build !wasm

package sitec_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"webtyp.com/sitec"
)

// A project may resolve an older webtyp.com/js than the sitec that extracts
// it. The generated extractor must still compile: it never names fields of
// js.Script, so a field the project's version lacks arrives as its zero value.
func TestExtract_ProjectOnOlderJS_StillExtractsScripts(t *testing.T) {
	if testing.Short() {
		t.Skip("spawns `go run`; skipped with -short")
	}
	root := t.TempDir()

	// No webtypReplaces: a local replace would lift js to HEAD and hide the skew.
	goMod := "module example.com/app\n\ngo 1.25.2\n\nrequire webtyp.com/js v0.1.9\n"
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte(goMod), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "config"), 0755); err != nil {
		t.Fatal(err)
	}
	jsGo := `//go:build !wasm

package config

import "webtyp.com/js"

type Widget struct{}

func (w *Widget) RenderJS() []*js.Script {
	return []*js.Script{{Name: "w.js", Content: "1"}}
}
`
	if err := os.WriteFile(filepath.Join(root, "config", "js.go"), []byte(jsGo), 0644); err != nil {
		t.Fatal(err)
	}
	tidy := exec.Command("go", "mod", "tidy")
	tidy.Dir = root
	if out, err := tidy.CombinedOutput(); err != nil {
		t.Fatalf("go mod tidy: %v\n%s", err, out)
	}

	assets, err := sitec.New(root).ExtractModule(root)
	if err != nil {
		t.Fatalf("extraction against js v0.1.9 failed: %v", err)
	}
	if assets == nil {
		t.Fatal("expected non-nil assets")
	}
	for _, s := range assets.JS {
		if s.Name == "w.js" {
			return
		}
	}
	t.Fatalf("expected script w.js in assets, got %+v", assets.JS)
}
