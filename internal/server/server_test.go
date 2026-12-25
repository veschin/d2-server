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

	"d2server/internal/audit"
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
	c4Bytes, err := os.ReadFile(filepath.Join(root, "resources", "c4-styles.d2"))
	if err != nil {
		t.Fatalf("read c4-styles.d2: %v", err)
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
	s := server.New(r, string(stylesBytes), string(c4Bytes))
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

	t.Run("unsupported style returns 400", func(t *testing.T) {
		rec := postForm(h, "/svg", url.Values{"d2": {"bld_a -> db_b"}, "style": {"neon"}})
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

func TestAuditBadAndHappyPaths(t *testing.T) {
	h := newTestHandler(t)

	badCases := []struct {
		name     string
		d2       string
		wantRule string
	}{
		{
			name:     "hexagon forbidden",
			d2:       "bld_a: \"gw\\n[Blood]\" {shape: hexagon}\nbld_a -> db_pg: \"[PG]\"",
			wantRule: "forbidden_shape",
		},
		{
			name:     "metatext FR- ID forbidden",
			d2:       "bld_a: \"api\\n[Blood]\"\ndb_pg: \"PG\\n[PG 16]\"\nbld_a -> db_pg: \"FR-01\"",
			wantRule: "metatext",
		},
		{
			name:     "missing prefix caught",
			d2:       "api: \"api\\n[Blood]\"\ndb_pg: \"PG\\n[PG 16]\"\napi -> db_pg: \"[PG]\"",
			wantRule: "missing_prefix",
		},
		{
			name:     "single child container caught",
			d2:       "g_wrap: \"Wrap\" {\n  db_pg: \"PG\\n[PG 16]\"\n}\nbld_a: \"api\\n[Blood]\"\nbld_a -> g_wrap.db_pg: \"[PG]\"",
			wantRule: "single_child_container",
		},
		{
			name:     "long single line label caught",
			d2:       "bld_a: \"very-long-unwrapped-service-name\"\ndb_pg: \"PG\\n[PG 16]\"\nbld_a -> db_pg: \"[PG]\"",
			wantRule: "label_line_too_long",
		},
		{
			name:     "mixed color mode without c4 caught",
			d2:       "bld_a: \"api\\n[Blood]\" {class: [base; t_blue]}\ndb_pg: \"PG\\n[PG 16]\"\nbld_a -> db_pg: \"[PG]\"",
			wantRule: "mixed_color_mode",
		},
	}

	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			rec := postForm(h, "/audit", url.Values{"d2": {tc.d2}, "layout": {"tala"}})
			if rec.Code != http.StatusOK {
				t.Fatalf("audit HTTP %d: %s", rec.Code, rec.Body.String())
			}
			var rep audit.Report
			if err := json.Unmarshal(rec.Body.Bytes(), &rep); err != nil {
				t.Fatalf("decode audit json: %v", err)
			}
			if rep.OK {
				t.Fatalf("expected audit fail (%s), got OK=true", tc.wantRule)
			}
			found := false
			for _, d := range rep.Defects {
				if d.Rule == tc.wantRule {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("expected rule %q in defects %+v", tc.wantRule, rep.Defects)
			}
		})
	}

	t.Run("clean c4 auto-trace best-seed diagram passes audit", func(t *testing.T) {
		src := `vars: { d2-config: { layout-engine: tala; pad: 16 } }
direction: down
op_user: "Operator\n[Person]"
gf_sys: "Core" {
  bld_api: "api-service\n[Blood]"
  bld_worker: "worker\n[Blood]"
  db_pg: "PostgreSQL\n[PG 16]"
  bld_api -> bld_worker: "[HTTP]"
  bld_api -> db_pg: "[PG]"
  bld_worker -> db_pg: "[PG]"
}
ex_git: "GitLab\n[Git API]"
op_user -> gf_sys.bld_api: "[HTTP]"
gf_sys.bld_worker -> ex_git: "[HTTPS]"`

		rec := postForm(h, "/audit", url.Values{
			"d2":         {src},
			"style":      {"c4"},
			"auto-trace": {"true"},
			"best-seed":  {"true"},
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("audit HTTP %d: %s", rec.Code, rec.Body.String())
		}
		var rep audit.Report
		if err := json.Unmarshal(rec.Body.Bytes(), &rep); err != nil {
			t.Fatalf("decode audit json: %v", err)
		}
		if !rep.OK {
			t.Fatalf("expected clean audit OK=true, got defects: %+v", rep.Defects)
		}
		if rep.Metrics.Nodes != 5 {
			t.Fatalf("expected 5 leaf nodes, got %d", rep.Metrics.Nodes)
		}
	})

	t.Run("sequence v2 diagram passes audit", func(t *testing.T) {
		src := `layout: sequence
bld_runner: "Runner\n[Blood]"
bld_conn: "Connector\n[Blood]"
db_pg: "PostgreSQL\n[PG 16]"
sync: "1. Sync" {
  shape: edge-group
  bld_conn.s -> db_pg: "UPSERT facts"
  db_pg -> bld_conn.s: "ok" {style.stroke-dash: 3}
}
mutate: "2. Mutate" {
  shape: edge-group
  bld_runner -> bld_conn.m: "POST /op"
  bld_conn.m -> bld_runner: "200" {style.stroke-dash: 3}
}`
		rec := postForm(h, "/audit", url.Values{"d2": {src}})
		if rec.Code != http.StatusOK {
			t.Fatalf("audit HTTP %d: %s", rec.Code, rec.Body.String())
		}
		var rep audit.Report
		if err := json.Unmarshal(rec.Body.Bytes(), &rep); err != nil {
			t.Fatalf("decode audit json: %v", err)
		}
		if !rep.OK {
			t.Fatalf("expected sequence audit OK=true, got defects: %+v", rep.Defects)
		}
	})
}

func TestHealthAndCoreEndpoints(t *testing.T) {
	h := newTestHandler(t)

	t.Run("health reports d2 v0.12.0, tala, and c4 style", func(t *testing.T) {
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

	t.Run("render style=c4 with auto-trace and best-seed", func(t *testing.T) {
		src := `vars: { d2-config: { layout-engine: tala; pad: 16 } }
op_user: "Operator\n[Person]"
bld_orch: "orch\n[Blood]"
bld_git: "gitlab\n[Blood]"
db_pg: "PG\n[PG 16]"
ex_git: "GitLab\n[Git API]"
op_user -> bld_orch: "[HTTP]"
bld_orch -> bld_git: "[HTTP]"
bld_orch -> db_pg: "[PG]"
bld_git -> ex_git: "[HTTPS]"`

		rec := postForm(h, "/svg", url.Values{
			"d2":         {src},
			"style":      {"c4"},
			"auto-trace": {"true"},
			"best-seed":  {"true"},
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("SVG failed (%d): %s", rec.Code, rec.Body.String())
		}
		svg := rec.Body.String()
		if !strings.Contains(svg, "#2395d3") {
			t.Fatalf("expected C4 monochrome fill #2395d3 in SVG")
		}
		if !strings.Contains(svg, "#1d4ed8") {
			t.Fatalf("expected auto-trace color #1d4ed8 in SVG")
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
