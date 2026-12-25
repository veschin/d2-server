# D2 Server

Stateless Go microservice for rendering D2 (`v0.12.0`) diagrams in-process. Includes native pure-Go PNG rasterization (`d2raster`), TALA/ELK/Dagre layout engines, embedded C4-like default styles, PNG source embedding/extraction, and Confluence user macro (`macro.vtl`).

## Quick Start

```bash
make compose-up   # build + start on localhost:3333
```

## API Endpoints

| Method | Path | Description |
|--------|------|-------------|
| GET | / | Health check (`d2_version`, supported `layouts`) |
| GET, POST | /svg | Render SVG |
| GET, POST | /png | Render PNG (native `d2raster`, embeds D2 source in `tEXt` chunk) |
| GET, POST | /render | Render (`format=svg\|png`) |
| GET, POST | /format | Format D2 code |
| POST | /extract | Extract embedded D2 source from PNG metadata |

## Render Parameters

| Parameter | Type | Default | Description |
|-----------|------|---------|-------------|
| `d2` | string | required | D2 diagram source |
| `format` | enum | `svg` | Output format: `svg`, `png` |
| `theme` | int | `1` (unless `vars.d2-config` sets one) | D2 theme ID |
| `dark-theme` | int | - | Optional D2 dark theme ID |
| `layout` | enum | from `vars.d2-config` or `dagre` | Layout engine: `dagre`, `elk`, `tala` |
| `sketch` | bool | `false` | Sketch rendering mode |
| `scale` | float | `1.0` (SVG) / `2.0` (PNG) | Scale factor (> 0) |
| `pad` | int | D2 default (`24` standalone sequence) | Padding in px (>= 0) |
| `center` | bool | - | Center SVG output |
| `sequence-width` | int | - | Max width in px for standalone v2 sequences |
| `no-xml-tag` | bool | `false` | Omit XML header for inline SVG |
| `salt` | string | - | CSS/ID salt for multi-SVG pages |
| `preset` | string | - | URL to preset D2 snippet |
| `no-default-styles` | bool | `false` | Disable embedded prefix styles (`resources/default-styles.d2`) |

## Development

```bash
make run     # Dev server on :3333
make test    # go test ./...
make build   # Compile binary
```

## Architecture

| Package | Responsibility |
|---------|---------------|
| `main.go` | Entrypoint, embedded Agave font & default styles, layout resolver (`dagre`, `elk`, `tala`) |
| `internal/render` | In-process D2 `v0.12.0` compiler + `d2svg` + pure-Go `d2raster` PNG |
| `internal/server` | HTTP handlers, parameter validation, CORS, `tEXt` metadata embedding |
| `internal/format` | D2 AST parser + formatter |
| `internal/pngmeta` | PNG `tEXt` (`d2-source`) embed/extract |

Zero external runtime binaries required (`rsvg-convert` removed in favor of native `d2raster`).
