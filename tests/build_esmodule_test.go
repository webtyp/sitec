//go:build !wasm

package sitec_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"webtyp.com/sitec"
)

// TestBuildESModule_MinifiedWithLicenseAndMathTrunc builds a Go main to the
// module the page ships: minified, opening with the goesm and Go license
// notice, and with float64 -> int64 still through Math.trunc (a minifier that
// rewrites it to x|0 cuts timestamps to 32 bits).
func TestBuildESModule_MinifiedWithLicenseAndMathTrunc(t *testing.T) {
	dir := t.TempDir()
	write := func(name, src string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.com/page\n\ngo 1.27\n")
	write("main.go", "package main\n\nvar seconds = 1.8e9\n\nfunc main() { println(int64(seconds) * 1000) }\n")

	got, err := sitec.BuildESModule(dir)
	if err != nil {
		t.Fatal(err)
	}
	js := string(got)
	if !strings.HasPrefix(js, "/*!") || !strings.Contains(js, "The Go Authors") {
		t.Errorf("module does not open with the license notice:\n%.300s", js)
	}
	if !strings.Contains(js, "Math.trunc") {
		t.Error("float64 -> int64 lost Math.trunc")
	}
	if strings.Contains(js, "\n\t") {
		t.Error("module is not minified")
	}
}

// TestBuildESModule_RefusesEncodingJSON names the package that brings
// encoding/json into the page: the browser decodes with webtyp.com/json.
func TestBuildESModule_RefusesEncodingJSON(t *testing.T) {
	dir := t.TempDir()
	write := func(name, src string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.com/page\n\ngo 1.27\n")
	write("main.go", "package main\n\nimport \"encoding/json\"\n\nfunc main() { b, _ := json.Marshal(1); println(len(b)) }\n")

	_, err := sitec.BuildESModule(dir)
	if err == nil || !strings.Contains(err.Error(), "encoding/json") || !strings.Contains(err.Error(), "example.com/page") {
		t.Fatalf("err = %v, want it to name encoding/json and example.com/page", err)
	}
}

// TestBrowserScript_NoticeFirst keeps the license notice the first thing in
// script.js, before the webtyp-lang preload.
func TestBrowserScript_NoticeFirst(t *testing.T) {
	got := sitec.BrowserScript([]byte("/*! notice */\nexport const a=1;")).Content
	if !strings.HasPrefix(got, "/*! notice */\n") || !strings.Contains(got, "webtyp-lang") || !strings.HasSuffix(got, "export const a=1;") {
		t.Errorf("BrowserScript = %q", got)
	}
	if !strings.HasPrefix(sitec.BrowserScript([]byte("export const a=1;")).Content, "const __wtLangMeta") {
		t.Error("a module without a notice starts with the preload")
	}
}
