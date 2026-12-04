---
PLAN: "fix: el extractor SSR generado tolera versiones anteriores y reporta el desfase con un error tipado"
EXECUTOR: local
REVIEWER: none
---

> Leer AGENTS.md en la raíz del repo antes de cualquier cambio.
> Repos: `webtyp/sitec` (etapas 1–3) y `webtyp/app` (etapa 4).

# Plan — extractor SSR y desfase de versiones herramienta ↔ proyecto

## Síntoma (traza real, 2026-12-04)

`mjosefa-cms` arrancado con `webtyp` (binario con `sitec v0.2.118` + `js v0.1.10`) sirve
`/style.css` con 200 y **0 bytes**. Log ASSETS:

```
./main.go:1744:116: scr.BlobWorker undefined (type *js.Script has no field or method BlobWorker)
BUILD: the project or a dependency does not compile — SSR is blocked until this is fixed.
```

## Causa

`invokeSSRExtractorOnce` (`extract.go`) genera `.ssr_extract/main.go` **dentro del módulo del
proyecto** y lo ejecuta con `go run`: compila contra las versiones del grafo del proyecto
(`js v0.1.9`), no contra las del binario. Desde `9620579` (v0.2.118) la plantilla copia
`scr.BlobWorker`/`scr.CrossOriginIsolated`, que solo existen desde `js v0.1.10`.

## Los huecos (bug-fix-flow §2)

1. **La plantilla nombra campos de structs ajenos** (`script` ← `js.Script`, `siteWire` ← `Site`):
   cada campo nuevo rompe a los proyectos con una versión anterior, y duplica el tipo. Se cierra
   pasando el valor tal cual a `encoding/json` (`any`): el programa generado ya no importa ni nombra
   la API de `js`; un campo que el proyecto no tiene llega en su valor cero.
2. **Nadie distingue «el código generado por sitec no compila» de «el proyecto no compila»**: el
   mensaje de app culpa a las dependencias del proyecto y nada se repara. Se cierra con un error
   tipado en sitec (lo usan `webtyp/app`, `goflare` y `cmd/sitec`; en CI el mismo error sirve) y la
   reparación en app, el único binario que puede tocar el `go.mod` del desarrollador.

## Design gate (api-design) — `sitec.ExtractorSkewError`

1. **Prior art:** `ModuleBuildError` (mismo paquete); `ensureImports` de app (`go get` de imports
   ausentes, no compara versiones); `TidyModuleIfNeeded` de devflow (solo `go mod tidy`).
2. **Nombre:** `ExtractorSkewError` — el extractor y el proyecto están desfasados.
3. **Complejidad:** un tipo + `Target()`; la regla usa la versión de `webtyp.com/sitec`: el `go.mod`
   de sitec ya declara las versiones mínimas que su código necesita, así que subir sitec en el
   proyecto sube por MVS todo lo demás (aquí `js` → v0.1.10). Sin listas de módulos.
4. **Dónde:** sitec detecta (dueño del código generado); quien llama decide si repara (app en
   desarrollo) o falla con el comando exacto (goflare/CI, cmd/sitec).
5. **Qué borra:** los tipos espejo `script` y `siteWire`; el mensaje falso de app.

## Etapa 1 — test que falla (`sitec/tests/extract_version_skew_test.go`)

Fixture `t.TempDir()` **sin** `webtypReplaces` (subiría js a HEAD): `go.mod` con
`require webtyp.com/js v0.1.9`; `config/js.go` (`//go:build !wasm`) con un tipo cuyo
`RenderJS() []*js.Script` devuelve `{Name: "w.js", Content: "1"}`; `go mod tidy`;
`sitec.New(root).ExtractModule(root)` → sin error y `w.js` en `assets`. `testing.Short()` lo salta.

## Etapa 2 — plantilla sin campos ajenos (`sitec/extract.go`)

- Borrar los tipos `script` y `siteWire` de la plantilla; en `ssr`: `Scripts []any`, `Site any`.
- `{{if .HasJS}}`: `for _, scr := range X.RenderJS() { s.Scripts = append(s.Scripts, scr) }`.
- `{{if .HasSite}}`: `s.Site = X.RenderSite()`.
- `ScriptOutput`: sin etiquetas `json` (las claves son los nombres de campo de `js.Script`).

## Etapa 3 — `ExtractorSkewError` (`sitec/extractor_skew.go`)

Si `go run` falla y la salida contiene `# command-line-arguments` (el fallo es el `main.go`
generado): versión de sitec en ejecución (`debug.ReadBuildInfo`; vacía si es `(devel)` o
`replace`) contra la que resuelve el proyecto (`go list -m -f {{.Version}} webtyp.com/sitec`; vacía
si no está en el grafo). Proyecto menor o ausente → `*ExtractorSkewError`; si no → `ModuleBuildError`
con «sitec bug: the generated SSR extractor does not compile». Test raíz justificado de la regla.

## Etapa 4 — app repara (`webtyp/app`)

- `AssetsHandler.SetModuleUpgrader(func(moduleDir, target string) error)`, por defecto `go get
  <target>` en `RootDir`. En `ScheduleSSRLoad`: ante `*sitec.ExtractorSkewError`, una vez,
  `go get <Target()>`, log `SSR: go get <target> — the project lagged behind webtyp`, reintento.
- Mensaje BUILD sin la frase falsa «not anything in SSR/sitec».
- Test en `tests/gomod_autorepair_test.go`: extractor falso que devuelve el skew → upgrader llamado
  con `webtyp.com/sitec@v9.9.9`, 2 llamadas a `ExtractAll`, `InitialLoadFailed() == false`.

## Etapa 5 — 503 en vez de 200 vacío (decidido por el dueño, 2026-12-04)

- `sitec/serve`: capacidad opcional `Blocked(url) (reason, blocked)` del FS (mismo patrón que
  `LargeFile`) → `503`, `text/plain`, `no-store`, cuerpo = motivo. Test `tests/serve_blocked_test.go`.
- `webtyp/app`: `AssetsHandler.Blocked` bloquea `GetCSSURLPath()` con `lastBuildErr` mientras
  `initialLoadFailed` (no con «ningún módulo declara assets aún»); la rama FATAL también guarda el error.

## Entrega

`gotest` verde en sitec y app; `replace webtyp.com/sitec => ../sitec` en app, `goinstall`, reiniciar
`mjosefa-cms` **sin tocar su `go.mod`**: log sin `scr.BlobWorker undefined`, `style.css` > 0 bytes.
Luego `gopush` en sitec y en app.
