package server_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"d2server/internal/render"
	"d2server/internal/server"

	"github.com/d2lang/d2/d2graph"
	"github.com/d2lang/d2/d2layouts/d2dagrelayout"
	"github.com/d2lang/d2/d2layouts/d2elklayout"
	"github.com/d2lang/d2/d2layouts/d2talalayout"
	"github.com/d2lang/d2/d2renderers/d2fonts"
)

func newTestHandler(t *testing.T) http.Handler {
	t.Helper()

	root := filepath.Join("..", "..")
	fontBytes, err := os.ReadFile(filepath.Join(root, "resources", "Agave-Regular-slashed.ttf"))
	if err != nil {
		t.Fatalf("read font: %v", err)
	}
	stylesBytes, err := os.ReadFile(filepath.Join(root, "resources", "default-styles.d2"))
	if err != nil {
		t.Fatalf("read default-styles.d2: %v", err)
	}

	fontFamily, err := d2fonts.AddFontFamily("Agave", fontBytes, fontBytes, fontBytes, fontBytes)
	if err != nil {
		t.Fatalf("add font family: %v", err)
	}

	layoutResolver := func(engine string) (d2graph.LayoutGraph, error) {
		switch engine {
		case "elk":
			return d2elklayout.DefaultLayout, nil
		case "tala":
			return d2talalayout.DefaultLayout, nil
		case "dagre", "":
			return d2dagrelayout.DefaultLayout, nil
		default:
			return nil, fmt.Errorf("unsupported layout: %s", engine)
		}
	}

	r := render.NewRenderer(fontFamily, layoutResolver)
	s := server.New(r, string(stylesBytes))
	return s.Handler()
}

func postForm(h http.Handler, path string, vals url.Values) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(vals.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestBadPaths(t *testing.T) {
	h := newTestHandler(t)

	t.Run("missing d2 parameter", func(t *testing.T) {
		rec := postForm(h, "/svg", url.Values{})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("invalid d2 syntax returns 400", func(t *testing.T) {
		rec := postForm(h, "/svg", url.Values{"d2": {"a -> { unclosed"}})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("unsupported layout returns 400", func(t *testing.T) {
		rec := postForm(h, "/svg", url.Values{"d2": {"a -> b"}, "layout": {"unknown"}})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d", rec.Code)
		}
	})

	t.Run("unsupported format returns 400", func(t *testing.T) {
		rec := postForm(h, "/render", url.Values{"d2": {"a -> b"}, "format": {"bmp"}})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d", rec.Code)
		}
	})

	t.Run("invalid scale returns 400", func(t *testing.T) {
		rec := postForm(h, "/png", url.Values{"d2": {"a -> b"}, "scale": {"-1"}})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d", rec.Code)
		}
	})

	t.Run("format invalid d2 returns 400", func(t *testing.T) {
		rec := postForm(h, "/format", url.Values{"d2": {"a -> { broken"}})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d", rec.Code)
		}
	})
}

func TestHealthAndCoreEndpoints(t *testing.T) {
	h := newTestHandler(t)

	t.Run("health reports d2 v0.12.0 and tala", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}
		var body map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("invalid json: %v", err)
		}
		if body["d2_version"] != render.D2Version {
			t.Fatalf("expected d2_version=%s, got %v", render.D2Version, body["d2_version"])
		}
	})

	t.Run("render all layouts with default styles and cyrillic", func(t *testing.T) {
		src := `direction: down
admin_user: "Администратор\n[Person]"
g_core: "Модуль ядра" {
  j_api: "api-service\n[Java, Spring]"
  db_pg: "PostgreSQL\n[PG 16]"
  j_api -> db_pg: "[JDBC]"
}
admin_user -> g_core.j_api: "[HTTP]"`

		for _, layout := range []string{"dagre", "elk", "tala"} {
			rec := postForm(h, "/svg", url.Values{"d2": {src}, "layout": {layout}})
			if rec.Code != http.StatusOK {
				t.Fatalf("layout %s SVG failed (%d): %s", layout, rec.Code, rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), "<svg") {
				t.Fatalf("layout %s response is not SVG", layout)
			}
		}
	})

	t.Run("native PNG render and /extract round-trip", func(t *testing.T) {
		src := `j_api: "api-service\n[Java]"
db_pg: "pg\n[PG 16]"
j_api -> db_pg: "[JDBC]"`
		rec := postForm(h, "/png", url.Values{"d2": {src}, "layout": {"tala"}})
		if rec.Code != http.StatusOK {
			t.Fatalf("PNG render failed (%d): %s", rec.Code, rec.Body.String())
		}
		cfg, err := png.DecodeConfig(bytes.NewReader(rec.Body.Bytes()))
		if err != nil {
			t.Fatalf("invalid PNG: %v", err)
		}
		if cfg.Width <= 0 || cfg.Height <= 0 {
			t.Fatalf("invalid PNG dims: %dx%d", cfg.Width, cfg.Height)
		}

		var body bytes.Buffer
		w := multipart.NewWriter(&body)
		part, err := w.CreateFormFile("file", "diagram.png")
		if err != nil {
			t.Fatalf("create form file: %v", err)
		}
		part.Write(rec.Body.Bytes())
		w.Close()

		req := httptest.NewRequest(http.MethodPost, "/extract", &body)
		req.Header.Set("Content-Type", w.FormDataContentType())
		extractRec := httptest.NewRecorder()
		h.ServeHTTP(extractRec, req)
		if extractRec.Code != http.StatusOK {
			t.Fatalf("extract failed (%d): %s", extractRec.Code, extractRec.Body.String())
		}
		if extractRec.Body.String() != src {
			t.Fatalf("extracted source mismatch:\ngot:  %q\nwant: %q", extractRec.Body.String(), src)
		}
	})

	t.Run("D2 v0.12 features: sequence v2, grid map, ports, sql-table, d2-config", func(t *testing.T) {
		cases := []struct {
			name string
			src  string
			args url.Values
		}{
			{
				name: "sequence v2 with default styles enabled",
				src: `layout: sequence
dev_user: "Developer"
j_api: "api-service\n[Java, Spring]"
db_pg: "PostgreSQL\n[PG 16]"
dev_user -> j_api.h: "POST /jobs"
j_api.h -> db_pg: "INSERT"
db_pg -> j_api.h: "ok" {style.stroke-dash: 3}
j_api.h -> dev_user: "201" {style.stroke-dash: 3}`,
				args: url.Values{},
			},
			{
				name: "sequence v2 with edge-group and loop",
				src: `layout: sequence
client: "Client"
api: "API"
db: "PG"
client -> api.h: "POST /jobs"
retry: "loop [retryable]" {
  shape: edge-group
  api.h -> db: "UPSERT"
  db -> api.h: "ok" {style.stroke-dash: 3}
}
api.h -> client: "201" {style.stroke-dash: 3}`,
				args: url.Values{"no-default-styles": {"true"}, "sequence-width": {"640"}},
			},
			{
				name: "grid map and named ports with d2-config tala",
				src: `vars: {
  d2-config: {
    layout-engine: tala
    theme: 1
  }
}
direction: right
orders: "Orders" {
  in: "POST" {shape: port {side: left}}
  out: "Event" {shape: port {side: right; icon: tab}}
  in -> validate -> out
}
web -> orders.in
orders.out -> audit`,
				args: url.Values{"no-default-styles": {"true"}},
			},
			{
				name: "sql-table with globs",
				src: `direction: right
*: {shape: sql-table}
org.id: uuid {constraint: primary-key}
contract.org_id: uuid {constraint: foreign-key}
contract.org_id -> org.id`,
				args: url.Values{"no-default-styles": {"true"}, "layout": {"tala"}},
			},
		}

		for _, tc := range cases {
			vals := url.Values{}
			for k, v := range tc.args {
				vals[k] = v
			}
			vals.Set("d2", tc.src)
			rec := postForm(h, "/png", vals)
			if rec.Code != http.StatusOK {
				t.Fatalf("%s PNG failed (%d): %s", tc.name, rec.Code, rec.Body.String())
			}
			if _, err := png.DecodeConfig(bytes.NewReader(rec.Body.Bytes())); err != nil {
				t.Fatalf("%s invalid PNG: %v", tc.name, err)
			}
		}
	})

	t.Run("format endpoint", func(t *testing.T) {
		rec := postForm(h, "/format", url.Values{"d2": {"a->b"}})
		if rec.Code != http.StatusOK {
			t.Fatalf("format failed (%d): %s", rec.Code, rec.Body.String())
		}
		if strings.TrimSpace(rec.Body.String()) != "a -> b" {
			t.Fatalf("unexpected format output: %q", rec.Body.String())
		}
	})
}
