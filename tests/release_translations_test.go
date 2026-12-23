//go:build !wasm

package sitec_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"webtyp.com/sitec"
)

// TestReleaseShipsTranslations: a release build (BuildWithConfig, the one
// gorelease runs) ships the app's dictionary and names it in the page, as the
// development server does. Without it every screen falls back to the English
// keys even though config/lang.json declares "default": "es". (The app shell
// names the file in <meta name="webtyp-lang">; this fixture has no shell.)
func TestReleaseShipsTranslations(t *testing.T) {
	appDir := t.TempDir()
	write := func(path, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	wcwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	repoRoot := filepath.Dir(wcwd)

	write(filepath.Join(appDir, "go.mod"), `module example.com/app

go 1.25.2

require (
	webtyp.com/html v0.0.17
	webtyp.com/sitec v0.0.0
)

replace webtyp.com/sitec => `+repoRoot+"\n"+webtypReplaces(t))
	write(filepath.Join(appDir, "app.go"), `package app

import "webtyp.com/html"

type PageProducer struct{}

func (p *PageProducer) RenderPages() []html.Page {
	return []html.Page{{Path: "index.html", Doc: html.DocumentOptions{Title: "Fixture"}}}
}
`)
	write(filepath.Join(appDir, "config", "lang.json"), `{
  "default": "es",
  "languages": ["es"],
  "keys": {"Fixture": ["Accesorio"]}
}
`)
	cmd := exec.Command("go", "mod", "tidy")
	cmd.Dir = appDir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go mod tidy failed: %v, output: %s", err, string(out))
	}
	before, err := os.ReadFile(filepath.Join(appDir, "config", "lang.json"))
	if err != nil {
		t.Fatal(err)
	}

	out, err := sitec.BuildWithConfig(sitec.BuildConfig{RootDir: appDir, Mode: sitec.ModeRelease})
	if err != nil {
		t.Fatalf("sitec.BuildWithConfig failed: %v", err)
	}

	var dict string
	for _, a := range out.Artifacts() {
		base := filepath.Base(a.Path)
		if strings.HasPrefix(base, "lang.") && strings.HasSuffix(base, ".json") {
			dict = string(a.Content)
		}
	}
	if dict == "" {
		t.Fatal("a release build must ship the dictionary (lang.<hash>.json); got none")
	}
	if !strings.Contains(dict, "Accesorio") {
		t.Errorf("the shipped dictionary must hold config/lang.json; got %s", dict)
	}
	after, err := os.ReadFile(filepath.Join(appDir, "config", "lang.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Errorf("a release build must not rewrite config/lang.json (gorelease needs a clean tree)")
	}
}
