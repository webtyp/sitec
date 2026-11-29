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

// TestRelease_RefusesDeclaredSecretInScript stops a release whose browser
// script holds the value of a secret config/deploy.go declares, naming the
// Key, never the value. The value comes from an environment variable named as
// the Key, as a CI job receives it.
func TestRelease_RefusesDeclaredSecretInScript(t *testing.T) {
	const token = "tok_5e4d3c2b1a09f8e7" // throwaway, generated for this test
	t.Setenv("LEAK_API_TOKEN", token)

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
	// A site needs a module that contributes assets: the consumer fixture's css.go.
	css, err := os.ReadFile("../testdata/consumer/css.go")
	if err != nil {
		t.Fatal(err)
	}
	write("css.go", string(css))
	write("go.mod", "module example.com/leak\n\ngo 1.27\n\nrequire webtyp.com/css v0.4.15\n\n"+webtypReplaces(t))
	tidy := exec.Command("go", "mod", "tidy")
	tidy.Dir = dir
	if out, err := tidy.CombinedOutput(); err != nil {
		t.Fatalf("go mod tidy: %v\n%s", err, out)
	}
	write("web/browser/main.go", "package main\n\nfunc main() { println(\""+token+"\") }\n")
	write("config/deploy.go", `//go:build deploy

package config

import (
	"webtyp.com/deploy"
	"webtyp.com/github"
	"webtyp.com/goflare"
)

func Deploy() deploy.Plan {
	return deploy.Plan{
		Name:   "leak",
		Target: goflare.Worker,
		CI:     github.Actions,
		Secrets: []deploy.Secret{
			{Key: "LEAK_API_TOKEN", What: "the token of the API", Source: deploy.Random, To: []deploy.Place{deploy.ToRuntime}},
		},
	}
}
`)

	_, err = sitec.BuildWithConfig(sitec.BuildConfig{RootDir: dir, OutputDir: filepath.Join(dir, "web", "public"), Mode: sitec.ModeRelease})
	if err == nil {
		t.Fatal("release built a script that holds a declared secret")
	}
	if msg := err.Error(); !strings.Contains(msg, "browser script") || !strings.Contains(msg, "LEAK_API_TOKEN") || strings.Contains(msg, token) {
		t.Fatalf("error must name the key and never the value: %v", err)
	}
}
