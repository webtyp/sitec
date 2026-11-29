//go:build !wasm

package sitec_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// releaseProject writes a project a release build accepts: go.mod with the
// local webtyp checkouts, the consumer fixture's css.go (a site needs a module
// that contributes assets), web/browser/main.go and, when deployGo is not "",
// config/deploy.go. It returns the project root.
func releaseProject(t *testing.T, browserMain, deployGo string) string {
	t.Helper()
	dir := t.TempDir()
	write := func(name, src string) {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	css, err := os.ReadFile("../testdata/consumer/css.go")
	if err != nil {
		t.Fatal(err)
	}
	write("css.go", string(css))
	write("go.mod", "module example.com/release\n\ngo 1.27\n\nrequire webtyp.com/css v0.4.15\n\n"+webtypReplaces(t))
	tidy := exec.Command("go", "mod", "tidy")
	tidy.Dir = dir
	if out, err := tidy.CombinedOutput(); err != nil {
		t.Fatalf("go mod tidy: %v\n%s", err, out)
	}
	write("web/browser/main.go", browserMain)
	if deployGo != "" {
		write("config/deploy.go", deployGo)
	}
	return dir
}
