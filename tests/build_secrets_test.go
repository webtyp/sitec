//go:build !wasm

package sitec_test

import (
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

	dir := releaseProject(t, "package main\n\nfunc main() { println(\""+token+"\") }\n", `//go:build deploy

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

	_, err := sitec.BuildWithConfig(sitec.BuildConfig{RootDir: dir, OutputDir: filepath.Join(dir, "web", "public"), Mode: sitec.ModeRelease})
	if err == nil {
		t.Fatal("release built a script that holds a declared secret")
	}
	if msg := err.Error(); !strings.Contains(msg, "downloaded script") || !strings.Contains(msg, "LEAK_API_TOKEN") || strings.Contains(msg, token) {
		t.Fatalf("error must name the key and never the value: %v", err)
	}
}
