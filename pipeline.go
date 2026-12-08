package sitec

import (
	"os"
	"path/filepath"
	"strings"
	"sync"

	"webtyp.com/artifacts"
	"webtyp.com/fmt"
	"webtyp.com/js"
	"webtyp.com/modfind"
)

const (
	cssModulePath = "webtyp.com/css"
)

type module struct {
	path string
	dir  string
}

type Extractor struct {
	rootDir        string
	finder         modfind.Discoverer
	log            func(...any)
	cache          *ssrCache
	scanner        *scanner
	AssetLibraries []string
	lister         GraphLister
	toolchain      Toolchain
	// verbose gates low-value-by-default diagnostics (e.g. the "N packages
	// skipped" reachability summary) that are correct but noisy on every
	// cold-cache scan. Off by default; the caller (webtyp/app) wires it to
	// the -debug CLI flag via SetVerbose.
	verbose bool
	mu      sync.Mutex
}

func New(rootDir string) *Extractor {
	return &Extractor{
		rootDir: rootDir,
		log:     func(...any) {},
		cache:   newSSRCache(),
		scanner: newScanner(),
		// La comprobación de productores va ENCENDIDA por defecto. Un paquete
		// que importa la librería de estilos y no declara RenderCSS() no aporta
		// ni una regla: apagarla convierte ese olvido en un fallo silencioso.
		AssetLibraries: []string{cssModulePath},
		toolchain:      NewExecToolchain(),
	}
}

// SetRootDir points the scan at another folder: its module graph and its
// discovered modules replace those of the folder given to New. A module's demo
// needs it — its browser main is generated outside the module, so the packages
// that declare CSS (`layout`, `components`) are only in the graph of that
// folder. Cached results are keyed by the module set, so nothing stale is reused.
func (e *Extractor) SetRootDir(dir string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.rootDir = dir
}

func (e *Extractor) root() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.rootDir
}

func (e *Extractor) SetLog(fn func(...any))         { e.log = fn }
func (e *Extractor) SetVerbose(v bool)              { e.verbose = v }
func (e *Extractor) SetFinder(f modfind.Discoverer) { e.finder = f }
func (e *Extractor) SetGraphLister(l GraphLister)   { e.lister = l }
func (e *Extractor) SetToolchain(t Toolchain)       { e.toolchain = t }

func (e *Extractor) discoverer() modfind.Discoverer {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.finder == nil {
		e.finder = modfind.New()
	}
	return e.finder
}

func (e *Extractor) SetAssetLibraries(libs []string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.AssetLibraries = libs
}

func (e *Extractor) results(projectRoot string, startDir string, modules []module) (map[string]CollectorOutput, error) {
	hashKey, err := computeModuleHashSet(modules)
	if err != nil {
		return nil, fmt.Err("failed to compute module hash", err)
	}

	e.mu.Lock()
	cachedResults, hasCached := e.cache.get(hashKey)
	if !hasCached {
		l := e.lister
		if l == nil {
			l = goListDeps(e.toolchain)
		}
		results, err := invokeSSRExtractorOnce(projectRoot, startDir, modules, e.scanner, e.AssetLibraries, l, e.log, e.toolchain, e.verbose)
		if err != nil {
			e.mu.Unlock()
			return nil, err
		}

		e.cache.set(hashKey, results)
		cachedResults = results
	}
	e.mu.Unlock()

	return cachedResults, nil
}

func (e *Extractor) ExtractModule(moduleDir string) (*Assets, error) {
	scanRoot := e.root()

	var (
		rootDir  string
		startDir string
		modules  []module
		target   module
		matched  bool
	)

	// Prefer the app's own module graph (scanRoot) whenever moduleDir is inside
	// it — including local `replace` modules. Running `go run .ssr_extract` in
	// the replaced module's directory while computing reachability from scanRoot
	// mixes two module graphs and fails with missing go.sum entries for packages
	// that only scanRoot imports.
	if scanRoot != "" {
		if scanMods, err := e.discoverModules(scanRoot); err == nil {
			if m, ok := findOwningModule(moduleDir, scanMods); ok {
				if pr, err := findProjectRoot(scanRoot); err == nil {
					rootDir = pr
				} else {
					rootDir = scanRoot
				}
				startDir = scanRoot
				modules = scanMods
				target = m
				matched = true
			}
		}
	}

	if !matched {
		var err error
		rootDir, err = findProjectRoot(moduleDir)
		if err != nil {
			return nil, fmt.Err("find project root:", err)
		}
		modules, err = e.discoverModules(rootDir)
		if err != nil {
			modules = []module{{path: moduleDir, dir: moduleDir}}
		}
		target = resolveOwningModule(moduleDir, modules)
		startDir = rootDir
	}

	results, err := e.results(rootDir, startDir, modules)
	if err != nil {
		return nil, err
	}

	output, ok, err := MergeResultsFor(target.path, results)
	if err != nil || !ok {
		return nil, err
	}

	scripts := make([]*js.Script, 0, len(output.Scripts))
	for _, s := range output.Scripts {
		scripts = append(scripts, &js.Script{
			Name:                s.Name,
			Content:             s.Content,
			Module:              s.Module,
			BlobWorker:          s.BlobWorker,
			BlobMedia:           s.BlobMedia,
			Camera:              s.Camera,
			CrossOriginIsolated: s.CrossOriginIsolated,
		})
	}

	rootModule := resolveOwningModule(startDir, modules)
	a := &Assets{
		ModuleName:      target.path,
		RootCSS:         output.Root,
		CSS:             output.Render,
		JS:              scripts,
		HTML:            output.HTML,
		Icons:           output.Icons,
		Fonts:           output.Fonts,
		Pages:           output.Pages,
		Site:            output.Site,
		PWA:             output.PWA,
		ArtifactSources: resolveArtifactFiles(target.dir, output.ArtifactSources),
		IsRoot:          target.path == rootModule.path,
		IsFramework:     isFrameworkModule(target.path),
	}
	return a, nil
}

// ModuleBuildError wraps a Go toolchain failure with the directory of the
// module where the command ran, so callers (e.g. automatic `go mod tidy`
// recovery) know which go.mod/go.sum to repair without parsing compiler output.
type ModuleBuildError struct {
	ModuleDir string
	Err       error
}

func (e *ModuleBuildError) Error() string { return e.Err.Error() }
func (e *ModuleBuildError) Unwrap() error { return e.Err }

// ExtractAll extracts assets from all discovered modules. An empty result with
// a nil error means no module declares assets; the caller decides whether that
// is acceptable.
func (e *Extractor) ExtractAll() ([]*Assets, error) {
	scanRoot := e.root()
	modules, err := e.discoverModules(scanRoot)
	if err != nil {
		return nil, &ModuleBuildError{ModuleDir: scanRoot, Err: err}
	}

	rootDir, err := findProjectRoot(scanRoot)
	if err != nil {
		rootDir = scanRoot
	}

	results, err := e.results(rootDir, scanRoot, modules)
	if err != nil {
		return nil, err
	}

	rootModule := resolveOwningModule(scanRoot, modules)

	var all []*Assets
	for _, m := range modules {
		output, ok, err := MergeResultsFor(m.path, results)
		if err != nil {
			return nil, err
		}
		if ok {
			scripts := make([]*js.Script, 0, len(output.Scripts))
			for _, s := range output.Scripts {
				scripts = append(scripts, &js.Script{
					Name:                s.Name,
					Content:             s.Content,
					Module:              s.Module,
					BlobWorker:          s.BlobWorker,
					BlobMedia:           s.BlobMedia,
					Camera:              s.Camera,
					CrossOriginIsolated: s.CrossOriginIsolated,
				})
			}
			a := &Assets{
				ModuleName:      m.path,
				RootCSS:         output.Root,
				CSS:             output.Render,
				JS:              scripts,
				HTML:            output.HTML,
				Icons:           output.Icons,
				Fonts:           output.Fonts,
				Pages:           output.Pages,
				Site:            output.Site,
				PWA:             output.PWA,
				ArtifactSources: resolveArtifactFiles(m.dir, output.ArtifactSources),
				IsRoot:          m.path == rootModule.path,
				IsFramework:     isFrameworkModule(m.path),
			}
			all = append(all, a)
		}
	}

	return all, nil
}

func (e *Extractor) discoverModules(rootDir string) ([]module, error) {
	if e.finder == nil {
		e.finder = modfind.New()
	}
	found, err := e.finder.Discover(rootDir)
	if err != nil {
		return nil, err
	}
	var mods []module
	for _, m := range found {
		mods = append(mods, module{path: m.Path, dir: m.Dir})
	}
	return mods, nil
}

func isFrameworkModule(path string) bool {
	return path == cssModulePath || strings.HasSuffix(path, "/"+cssModulePath)
}

func resolveArtifactFiles(modDir string, srcs []artifacts.Source) []artifacts.Source {
	if len(srcs) == 0 || modDir == "" {
		return srcs
	}
	out := make([]artifacts.Source, len(srcs))
	for i, s := range srcs {
		if s.File != "" && !filepath.IsAbs(s.File) {
			s.File = filepath.Join(modDir, s.File)
		}
		out[i] = s
	}
	return out
}

// findOwningModule returns the discovered module that owns dir (exact match or
// nearest ancestor by path prefix) and true, or (zero, false) if dir is outside
// the discovered module set.
func findOwningModule(dir string, modules []module) (module, bool) {
	cleanDir := filepath.Clean(dir)
	for _, m := range modules {
		if m.dir != "" && filepath.Clean(m.dir) == cleanDir {
			return m, true
		}
	}
	var best module
	var bestLen int
	for _, m := range modules {
		if m.dir == "" {
			continue
		}
		cleanMod := filepath.Clean(m.dir)
		if strings.HasPrefix(cleanDir, cleanMod+string(os.PathSeparator)) && len(cleanMod) > bestLen {
			best = m
			bestLen = len(cleanMod)
		}
	}
	if bestLen > 0 {
		return best, true
	}
	return module{}, false
}

// resolveOwningModule finds which discovered module a directory belongs to:
// an exact match first, then the nearest ancestor by path prefix — a site
// subdirectory with no go.mod of its own (e.g. sites/a/ inside a shared
// module used to build several similarly-themed sites from one CI/CD
// pipeline) resolves to that shared module, exactly like `go list -m` does
// when run from within it. Falls back to a synthetic module{path: dir, dir:
// dir} so callers never see an empty path.
func resolveOwningModule(dir string, modules []module) module {
	if m, ok := findOwningModule(dir, modules); ok {
		return m
	}
	return module{path: dir, dir: dir}
}

// ValidateProject checks if the given directory contains a valid sitec project.
func ValidateProject(dir string) error {
	_, err := findProjectRoot(dir)
	if err != nil {
		return fmt.Err("invalid project: " + err.Error())
	}
	return nil
}
