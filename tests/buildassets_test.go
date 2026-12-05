package sitec_test

import (
	"path/filepath"
	"strings"
	"testing"

	"webtyp.com/modfind"
	"webtyp.com/sitec"
)

// TestExtractAll_BuildAssetsFolderProducerShips (BUILD_DESTINATIONS D27/D30/D34): a component keeps its stylesheet in
// <component>/buildassets/css.go as a package-level RenderCSS, with no build tag; the browser never reaches buildassets/,
// yet its CSS ships because the component that owns it is reached; the app's theme in config/buildassets/css.go ships the
// same way. A buildassets/ of a package the browser does not use stays out.
func TestExtractAll_BuildAssetsFolderProducerShips(t *testing.T) {
	base := t.TempDir()
	appDir, depDir := filepath.Join(base, "app"), filepath.Join(base, "dep")
	writeTree(t, depDir, map[string]string{
		"go.mod":           "module example.com/dep\n\ngo 1.24\n",
		"slider/slider.go": "package slider\n\n// Name is the class the stylesheet styles.\nconst Name = \"slider\"\n",
		"slider/buildassets/css.go": `package buildassets

import "example.com/dep/slider"
` + stylesheetHelper + `
func RenderCSS() stylesheet { return stylesheet("." + slider.Name + "{color:green}") }
`,
		"unused/unused.go": "package unused\n",
		"unused/buildassets/css.go": `package buildassets
` + stylesheetHelper + `
func RenderCSS() stylesheet { return ".unused{color:black}" }
`,
	})
	writeTree(t, appDir, map[string]string{
		"go.mod":           "module example.com/app\n\ngo 1.24\n\nrequire example.com/dep v0.0.0\n\nreplace example.com/dep => ../dep\n",
		"module.go":        "package app\n",
		"config/config.go": "package config\n",
		"config/buildassets/css.go": `package buildassets
` + stylesheetHelper + `
func RootCSS() stylesheet { return ":root{--brand:teal}" }
`,
		"web/browser/main.go": `package main

import (
	_ "example.com/app/config"
	_ "example.com/dep/slider"
)

func main() {}
`,
	})
	e := sitec.New(appDir)
	e.SetLog(t.Log)
	e.SetFinder(fakeModules([]modfind.Module{
		{Path: "example.com/app", Dir: appDir, IsMain: true},
		{Path: "example.com/dep", Dir: depDir},
	}))

	all, err := e.ExtractAll()
	if err != nil {
		t.Fatalf("ExtractAll: %v", err)
	}
	var css, root strings.Builder
	for _, a := range all {
		css.WriteString(a.CSS)
		root.WriteString(a.RootCSS)
	}
	if !strings.Contains(root.String(), "--brand:teal") {
		t.Errorf("the app theme in config/buildassets/css.go did not ship\n  got: %q", root.String())
	}
	if !strings.Contains(css.String(), ".slider{color:green}") {
		t.Errorf("the stylesheet in slider/buildassets/css.go did not ship\n  got: %q", css.String())
	}
	if strings.Contains(css.String(), ".unused{") {
		t.Errorf("the buildassets/ of a package the browser never uses shipped\n  got: %q", css.String())
	}
}
