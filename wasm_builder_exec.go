package sitec

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"webtyp.com/fmt"
	"webtyp.com/font"
	"webtyp.com/goesm"
	"webtyp.com/js"
	"webtyp.com/minify/v2"
	jsmin "webtyp.com/minify/v2/js"
	pwabuild "webtyp.com/pwa/buildassets"
	"webtyp.com/tinygo"
)

// defaultBrowserEntry is the browser main, relative to the project root: one
// main per folder, the folder is the binary. It always compiles to an ES Module
// with goesm (BuildESModule); WebAssembly is only for Web Workers and the edge.
const (
	defaultBrowserEntry = "web/browser/main.go"
	defaultEdgeEntry    = "web/edge/main.go"
)

// localPackagePrefix marks a WasmBuildOptions.Package inside the project
// ("./web/edge"); anything else is an import path ("webtyp.com/pdf/webworker").
const localPackagePrefix = "./"

// WasmBuildOptions selects what to compile, with which compiler, and what to call the result.
// Only Web Workers are WebAssembly: the page and the edge compile to ES Modules with goesm.
type WasmBuildOptions struct {
	// Package is the Go package to compile, resolved against the project's go.mod:
	// "./web/edge" or "./web/webworkers/<name>" for the project's own mains, an import
	// path such as "webtyp.com/pdf/webworker" for a library's Web Worker.
	Package string
	// OutputName is the artifact name without the .wasm extension.
	OutputName string
	// Runtime is the compiler: js.RuntimeTinyGo or js.RuntimeGo, as the package's main.go
	// declares it (WorkerRuntime).
	Runtime js.Runtime

	// SIMD builds with TinyGo +simd128 and -opt=2 (Web Workers that run models); TinyGo only:
	// Go has no WebAssembly SIMD (GOWASM accepts satconv, signext). SIMD implies Speed.
	SIMD bool
	// Speed builds TinyGo with -opt=2 (Web Workers are compiled for speed).
	Speed bool
	// HashName hashes the content and uses it in the output name.
	HashName bool
	// AppFamily is the family the app declares in Fonts(), linked into the binary for
	// font.AppFamily (-ldflags "-X font.AppFamilySymbol=<family>"); empty links nothing.
	AppFamily font.Family
}

// linkFlags are the -ldflags of the build: the app's font family, when it declares one.
func (o WasmBuildOptions) linkFlags() []string {
	if o.AppFamily == "" {
		return nil
	}
	return []string{"-ldflags", "-X " + font.AppFamilySymbol + "=" + string(o.AppFamily)}
}

type defaultWasmBuilder struct {
	opts WasmBuildOptions
}

// NewWasmBuilder compiles opts.Package with opts.Runtime to <OutputName>.wasm (content-hashed
// when opts.HashName). Package, OutputName and Runtime are required.
//
// Example: sitec.NewWasmBuilder(sitec.WasmBuildOptions{Package: "webtyp.com/pdf/webworker", OutputName: "pdf", Runtime: js.RuntimeTinyGo})
func NewWasmBuilder(opts WasmBuildOptions) WasmBuilder {
	return &defaultWasmBuilder{opts: opts}
}

const simdTargetJSON = `{"inherits":["wasm"],"features":"+bulk-memory,+bulk-memory-opt,+call-indirect-overlong,+mutable-globals,+nontrapping-fptoint,+sign-ext,-multivalue,-reference-types,+simd128","cflags":["-msimd128"]}`

var execCommand = exec.Command

func (w *defaultWasmBuilder) Build(dir string) (WasmOutput, error) {
	if w.opts.Package == "" || w.opts.OutputName == "" {
		return WasmOutput{}, fmt.Err(msgWasmOptionsRequired)
	}
	if w.opts.Runtime != js.RuntimeTinyGo && w.opts.Runtime != js.RuntimeGo {
		return WasmOutput{}, fmt.Err(msgWasmRuntimeRequired)
	}
	if w.opts.Runtime == js.RuntimeGo && w.opts.SIMD {
		return WasmOutput{}, fmt.Err(msgGoHasNoWasmSIMD)
	}
	if strings.HasPrefix(w.opts.Package, localPackagePrefix) {
		mainPath := filepath.Join(dir, filepath.FromSlash(w.opts.Package), mainFile)
		if _, err := os.Stat(mainPath); err != nil {
			return WasmOutput{}, fmt.Err("input file not found: ", filepath.Join(w.opts.Package, mainFile), " must exist")
		}
	}

	wasmFilename := w.opts.OutputName + wasmExt
	tmpOutDir, err := os.MkdirTemp("", "sitec_wasm_*")
	if err != nil {
		return WasmOutput{}, err
	}
	defer os.RemoveAll(tmpOutDir)
	tmpOutPath := filepath.Join(tmpOutDir, wasmFilename)

	var cmd *exec.Cmd
	if w.opts.Runtime == js.RuntimeGo {
		args := append(append([]string{"build"}, w.opts.linkFlags()...), "-o", tmpOutPath, w.opts.Package)
		cmd = execCommand("go", args...)
		cmd.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm")
	} else {
		if _, err := tinygo.EnsureInstalled(); err != nil {
			return WasmOutput{}, fmt.Err("cannot install TinyGo: ", err)
		}
		args, err := w.tinyGoArgs(tmpOutDir, tmpOutPath)
		if err != nil {
			return WasmOutput{}, err
		}
		cmd = execCommand("tinygo", args...)
		cmd.Env = append(tinygo.GetEnv(), "GOOS=js", "GOARCH=wasm")
	}
	// dir is the project root for the project's own mains, and the library's module
	// directory for a library's Web Worker (WebWorker.Dir).
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		return WasmOutput{}, fmt.Err("compilation failed: ", string(out), err)
	}

	binary, err := os.ReadFile(tmpOutPath)
	if err != nil {
		return WasmOutput{}, err
	}
	if w.opts.HashName {
		wasmFilename = pwabuild.HashedName(wasmFilename, binary)
	}
	return WasmOutput{Binary: binary, Filename: wasmFilename}, nil
}

// tinyGoArgs are the TinyGo build arguments: the SIMD target or plain wasm, -opt=2 for speed.
func (w *defaultWasmBuilder) tinyGoArgs(tmpOutDir, tmpOutPath string) ([]string, error) {
	args := []string{"build"}
	if w.opts.SIMD {
		targetPath := filepath.Join(tmpOutDir, "wasm-simd.json")
		if err := os.WriteFile(targetPath, []byte(simdTargetJSON), 0644); err != nil {
			return nil, err
		}
		args = append(args, "-target", targetPath, "-opt=2")
	} else {
		args = append(args, "-target", "wasm")
		if w.opts.Speed {
			args = append(args, "-opt=2")
		}
	}
	// -no-debug: a shipped web binary is never a source-level debug target —
	// DWARF info alone is the difference between ~99 KiB and ~456 KiB for a
	// minimal binary.
	args = append(args, w.opts.linkFlags()...)
	return append(args, "-no-debug", "-o", tmpOutPath, w.opts.Package), nil
}

const (
	mainFile = "main.go"
	wasmExt  = ".wasm"

	msgWasmOptionsRequired = "sitec: give WasmBuildOptions a Package and an OutputName"
	msgWasmRuntimeRequired = "sitec: choose the Runtime of WasmBuildOptions (js.RuntimeTinyGo or js.RuntimeGo)"
	msgGoHasNoWasmSIMD     = "sitec: SIMD needs TinyGo: Go has no WebAssembly SIMD"
	msgBrowserEncodingJSON = "sitec: encoding/json reached the page (use webtyp.com/json); it comes from"
	msgBrowserServerOnly   = "sitec: a server-only package reached the page:"
	msgImportedBy          = "imported by:"
	msgBackendInBrowser    = "sitec: backend code reached the browser:"
	msgBuildAssetsShipped  = "sitec: build-time code reached a shipped module:"
)

// The elements of an import path that mark a side (BUILD_DESTINATIONS D25, D34): a package under backend/ is server and
// edge code and never enters the page; a package under buildassets/ runs only while sitec builds (asset producers, the
// geometry of icons) and enters no shipped module. A whole build-time library (webtyp.com/css, webtyp.com/widgetstyle)
// imports the marker webtyp.com/buildassets, whose path carries the same element, so one check covers both.
const (
	backendFolder     = "backend"
	buildAssetsFolder = "buildassets"
)

// serverOnly are the standard library packages every server library reaches
// (sockets, SQL drivers, processes) and no browser code needs: a browser
// graph that holds one of them is pulling a server library into the page.
var serverOnly = []string{"net", "net/http", "database/sql", "os/exec"}

// fileSystemOnly are the standard library packages that reach the disk. TinyGo compiles them for wasm with empty
// bodies, so a server function left in a shared package would ship and fail at run time instead of at build time.
// Only a direct import counts: the standard library itself reaches os on wasm (crypto/sha256 does), and that is
// not server code.
var fileSystemOnly = []string{"os", "io/fs", "path/filepath"}

// langPreload loads the webtyp-lang dictionary the page's meta names before
// the module runs.
const langPreload = "const __wtLangMeta=document.querySelector('meta[name=\"webtyp-lang\"]');if(__wtLangMeta&&__wtLangMeta.content){try{const __r=await fetch(__wtLangMeta.content);if(__r.ok)self.__webtypLang=await __r.json();}catch{}}\n"

// BrowserScript is the one <script type="module"> the page ships: the
// license notice the module opens with (/*! */, see BuildESModule), the
// webtyp-lang dictionary preload, then the rest of the module, so everything
// is one SRI-verified script under a strict CSP and the notice stays its
// first line.
func BrowserScript(module []byte) *js.Script {
	code := string(module)
	notice := ""
	if strings.HasPrefix(code, "/*!") {
		if end := strings.Index(code, "*/"); end >= 0 {
			notice, code = code[:end+2]+"\n", strings.TrimPrefix(code[end+2:], "\n")
		}
	}
	return &js.Script{Content: notice + langPreload + code, Module: true}
}

// BuildESModule compiles the Go main package in pkgDir into one minified ES
// Module with goesm. The edge (web/edge) ships it; the page uses
// BuildBrowserModule. The module starts with the license notice of goesm and
// Go (/*! */), which the minifier keeps.
func BuildESModule(pkgDir string) ([]byte, error) {
	res, err := buildModule(pkgDir)
	if err != nil {
		return nil, err
	}
	return minifyModule(res.JS)
}

// BuildBrowserModule is BuildESModule for the page (web/browser): it also
// fails when the browser graph reaches a server-only package (net, net/http,
// database/sql, os/exec; os, io/fs and path/filepath when a non-standard package imports them itself), naming the library that brings it, so no server
// library needs a build tag to stay out of the page.
func BuildBrowserModule(pkgDir string) ([]byte, error) {
	res, err := buildModule(pkgDir)
	if err != nil {
		return nil, err
	}
	for _, pkg := range serverOnly {
		if by := importers(res.ImportedBy, pkg); len(by) > 0 {
			return nil, fmt.Err(msgBrowserServerOnly, pkg, msgImportedBy, strings.Join(by, ", "))
		}
	}
	for _, pkg := range fileSystemOnly {
		if by := directImporters(res.ImportedBy, pkg); len(by) > 0 {
			return nil, fmt.Err(msgBrowserServerOnly, pkg, msgImportedBy, strings.Join(by, ", "))
		}
	}
	if chain := folderChain(res.ImportedBy, backendFolder); chain != "" {
		return nil, fmt.Err(msgBackendInBrowser, chain)
	}
	return minifyModule(res.JS)
}

func buildModule(pkgDir string) (*goesm.Result, error) {
	res, err := goesm.Build(goesm.Options{Dir: pkgDir, ShortNames: true})
	if err != nil {
		return nil, fmt.Err("sitec: goesm could not build the page script:", err)
	}
	// The browser and the edge decode with webtyp.com/json: encoding/json
	// brings reflect and the standard library's decoder into the module.
	if by := importers(res.ImportedBy, "encoding/json"); len(by) > 0 {
		return nil, fmt.Err(msgBrowserEncodingJSON, strings.Join(by, ", "))
	}
	if chain := folderChain(res.ImportedBy, buildAssetsFolder); chain != "" {
		return nil, fmt.Err(msgBuildAssetsShipped, chain)
	}
	return res, nil
}

func minifyModule(code []byte) ([]byte, error) {
	var b bytes.Buffer
	if err := jsmin.Minify(minify.New(), &b, bytes.NewReader(code), nil); err != nil {
		return nil, fmt.Err("sitec: the page script could not be minified:", err)
	}
	return b.Bytes(), nil
}

// importers walks up from pkg through the standard library and returns the
// first packages outside it that import it (net is imported by net/http, the
// error names the library that imports net/http).
func importers(importedBy map[string][]string, pkg string) []string {
	var out []string
	seen := []string{pkg}
	queue := []string{pkg}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, by := range importedBy[cur] {
			if slices.Contains(seen, by) {
				continue
			}
			seen = append(seen, by)
			if isStdlib(by) {
				queue = append(queue, by)
				continue
			}
			out = append(out, by)
		}
	}
	sort.Strings(out)
	return out
}

// directImporters are the packages outside the standard library that import pkg themselves, sorted.
func directImporters(importedBy map[string][]string, pkg string) []string {
	var out []string
	for _, by := range importedBy[pkg] {
		if !isStdlib(by) {
			out = append(out, by)
		}
	}
	sort.Strings(out)
	return out
}

// isStdlib: standard library import paths have no dot in their first element.
func isStdlib(path string) bool {
	first, _, _ := strings.Cut(path, "/")
	return !strings.Contains(first, ".")
}

// folderChain returns "<package> ← <importer> ← … ← <main>" for the first package of the graph (sorted) with element
// in its path, or "" when the graph has none. It follows the first importer of each package, enough to show the
// developer where that code comes in.
func folderChain(importedBy map[string][]string, element string) string {
	var pkgs []string
	for pkg := range importedBy {
		if hasElement(pkg, element) {
			pkgs = append(pkgs, pkg)
		}
	}
	if len(pkgs) == 0 {
		return ""
	}
	sort.Strings(pkgs)
	chain := []string{pkgs[0]}
	cur := pkgs[0]
	for {
		by := importedBy[cur]
		if len(by) == 0 || slices.Contains(chain, by[0]) {
			break
		}
		cur = by[0]
		chain = append(chain, cur)
	}
	return strings.Join(chain, " ← ")
}

func hasElement(path, element string) bool {
	for _, el := range strings.Split(path, "/") {
		if el == element {
			return true
		}
	}
	return false
}
