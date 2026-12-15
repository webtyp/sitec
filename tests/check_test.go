package sitec_test

import (
	"path/filepath"
	"strings"
	"testing"

	"webtyp.com/sitec"
)

func TestCheck_RefusesBuildTimeCSSInConfig(t *testing.T) {
	base := t.TempDir()
	buildAssetsDir := filepath.Join(base, "buildassets")
	cssDir := filepath.Join(base, "css")
	appDir := filepath.Join(base, "app")

	writeTree(t, buildAssetsDir, map[string]string{
		"go.mod":         "module webtyp.com/buildassets\n\ngo 1.24\n",
		"buildassets.go": "package buildassets\n",
	})
	writeTree(t, cssDir, map[string]string{
		"go.mod": "module webtyp.com/css\n\ngo 1.24\n\nrequire webtyp.com/buildassets v0.0.0\n\nreplace webtyp.com/buildassets => ../buildassets\n",
		"css.go": "package css\n\nimport _ \"webtyp.com/buildassets\"\n\nfunc New() string { return \":root{--brand:teal}\" }\n",
	})
	writeTree(t, appDir, map[string]string{
		"go.mod": "module example.com/app\n\ngo 1.24\n\nrequire (\n\twebtyp.com/buildassets v0.0.0\n\twebtyp.com/css v0.0.0\n)\n\nreplace (\n\twebtyp.com/buildassets => ../buildassets\n\twebtyp.com/css => ../css\n)\n",
		"config/css.go": `package config

import "webtyp.com/css"

func RootCSS() string { return css.New() }
`,
		"web/browser/main.go": `package main

import "example.com/app/config"

func main() { println(config.RootCSS()) }
`,
	})

	_, err := sitec.Check(appDir, t.Log)
	if err == nil || !strings.Contains(err.Error(), "build-time code reached a shipped module") {
		t.Fatalf("Check: err = %v, want error containing %q", err, "build-time code reached a shipped module")
	}
}

func TestCheck_AllowsThemeInBuildAssetsFolder(t *testing.T) {
	base := t.TempDir()
	buildAssetsDir := filepath.Join(base, "buildassets")
	cssDir := filepath.Join(base, "css")
	appDir := filepath.Join(base, "app")

	writeTree(t, buildAssetsDir, map[string]string{
		"go.mod":         "module webtyp.com/buildassets\n\ngo 1.24\n",
		"buildassets.go": "package buildassets\n",
	})
	writeTree(t, cssDir, map[string]string{
		"go.mod": "module webtyp.com/css\n\ngo 1.24\n\nrequire webtyp.com/buildassets v0.0.0\n\nreplace webtyp.com/buildassets => ../buildassets\n",
		"css.go": "package css\n\nimport _ \"webtyp.com/buildassets\"\n\nfunc New() string { return \":root{--brand:teal}\" }\n",
	})
	writeTree(t, appDir, map[string]string{
		"go.mod": "module example.com/app\n\ngo 1.24\n\nrequire (\n\twebtyp.com/buildassets v0.0.0\n\twebtyp.com/css v0.0.0\n)\n\nreplace (\n\twebtyp.com/buildassets => ../buildassets\n\twebtyp.com/css => ../css\n)\n",
		"config/config.go": "package config\n",
		"config/buildassets/css.go": `package buildassets

import "webtyp.com/css"
` + stylesheetHelper + `
func RootCSS() stylesheet {
	_ = css.New()
	return ":root{--brand:teal}"
}
`,
		"web/browser/main.go": `package main

import _ "example.com/app/config"

func main() {}
`,
	})

	if _, err := sitec.Check(appDir, t.Log); err != nil {
		t.Fatalf("Check: unexpected error: %v", err)
	}
}
