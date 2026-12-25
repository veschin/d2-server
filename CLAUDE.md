# CLAUDE.md

This file provides guidance to AI agents working with code in this repository.

## What This Is

D2 diagram rendering microservice (Go) built on `github.com/d2lang/d2 v0.12.0` with Confluence user macro integration. Stateless HTTP server that renders SVG (`d2svg`) and PNG (`d2raster`) purely in-process with zero external binaries.

## Commands

```bash
make build            # Compile binary: ./d2server
make run              # Dev server on :3333 (go run . <port>)
make test             # Run tests (go test ./...)
make docker-build     # Build Docker image
make compose-up       # Build & start container on :3333
make compose-down     # Stop container
```

## Architecture

Entry point: `main.go` -- registers embedded `Agave` font and `resources/default-styles.d2`, wires `dagre`, `elk`, and `tala` layout engines, constructs renderer and HTTP server.

Package layout:
- `internal/render` -- D2 `v0.12.0` compile, SVG (`d2svg`) and pure-Go HiDPI PNG (`d2raster`)
- `internal/server` -- HTTP routing, parameter validation, `vars.d2-config` precedence, CORS
- `internal/format` -- D2 AST formatting (`d2parser` + `d2format`)
- `internal/pngmeta` -- PNG `tEXt` (`d2-source`) embed/extract

**Key design decisions**:
- `resources/Agave-Regular-slashed.ttf` and `resources/default-styles.d2` are embedded via `//go:embed`
- Explicit HTTP query/form params (`layout`, `theme`, `sketch`, `pad`, `scale`, `sequence-width`) override `vars.d2-config`; omitting them lets `vars.d2-config` in the D2 source take effect
- Default C4-like prefix styles (`**.py_*`, `**.j_*`, `**.db_*`, `**.mf_*`, `**.ex_*`, `**.ops_*`, `**.cpp_*`, `**.dag_*`, `**.qu_*`, `**.g_*`, `**.*_user`) are prepended unless `no-default-styles=true`
- Bad inputs (missing `d2`, syntax error, unsupported layout/format, invalid numeric param) return `400 Bad Request`
- Unit & HTTP integration tests live in `internal/server/server_test.go` (`go test ./...`)
