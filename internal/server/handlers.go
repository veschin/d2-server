package server

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"d2server/internal/format"
	"d2server/internal/pngmeta"
	"d2server/internal/render"
)

func contentHash(s string) string {
	h := sha256.Sum256([]byte(s))
	return fmt.Sprintf("%x", h[:6])
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	json.NewEncoder(w).Encode(map[string]any{
		"status":     "ok",
		"service":    "d2server",
		"d2_version": render.D2Version,
		"layouts":    []string{"dagre", "elk", "tala"},
	})
}

func (s *Server) handleRender(w http.ResponseWriter, r *http.Request) {
	s.renderWithFormat(w, r, "")
}

func (s *Server) handleSVG(w http.ResponseWriter, r *http.Request) {
	s.renderWithFormat(w, r, "svg")
}

func (s *Server) handlePNG(w http.ResponseWriter, r *http.Request) {
	s.renderWithFormat(w, r, "png")
}

func (s *Server) renderWithFormat(w http.ResponseWriter, r *http.Request, forceFormat string) {
	params := parseParams(r)

	rawD2 := params["d2"]
	if rawD2 == "" {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Content-Type", "text/plain")
		http.Error(w, "Missing d2 parameter", http.StatusBadRequest)
		return
	}

	hash := contentHash(rawD2)

	outputFormat := forceFormat
	if outputFormat == "" {
		outputFormat = params["format"]
	}
	if outputFormat == "" {
		outputFormat = "svg"
	}
	if outputFormat != "svg" && outputFormat != "png" {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Content-Type", "text/plain")
		http.Error(w, fmt.Sprintf("Unsupported format: %q (supported: svg, png)", outputFormat), http.StatusBadRequest)
		return
	}

	d2Code := html.UnescapeString(rawD2)

	var rp render.Params

	if v := params["theme"]; v != "" {
		parsed, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			w.Header().Set("Access-Control-Allow-Origin", "*")
			http.Error(w, fmt.Sprintf("Invalid theme parameter: %q", v), http.StatusBadRequest)
			return
		}
		rp.Theme = &parsed
	} else if !strings.Contains(d2Code, "d2-config") {
		defaultTheme := int64(1)
		rp.Theme = &defaultTheme
	}

	if v := params["dark-theme"]; v != "" {
		parsed, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			w.Header().Set("Access-Control-Allow-Origin", "*")
			http.Error(w, fmt.Sprintf("Invalid dark-theme parameter: %q", v), http.StatusBadRequest)
			return
		}
		rp.DarkTheme = &parsed
	}

	if layout := params["layout"]; layout != "" {
		switch layout {
		case "dagre", "elk", "tala":
			rp.Layout = &layout
		default:
			w.Header().Set("Access-Control-Allow-Origin", "*")
			http.Error(w, fmt.Sprintf("Unsupported layout: %q (supported: dagre, elk, tala)", layout), http.StatusBadRequest)
			return
		}
	}

	if v := params["sketch"]; v != "" {
		b := v == "true"
		rp.Sketch = &b
	}

	if v := params["scale"]; v != "" {
		parsed, err := strconv.ParseFloat(v, 64)
		if err != nil || parsed <= 0 {
			w.Header().Set("Access-Control-Allow-Origin", "*")
			http.Error(w, fmt.Sprintf("Invalid scale parameter: %q", v), http.StatusBadRequest)
			return
		}
		rp.Scale = &parsed
	}

	if v := params["pad"]; v != "" {
		parsed, err := strconv.ParseInt(v, 10, 64)
		if err != nil || parsed < 0 {
			w.Header().Set("Access-Control-Allow-Origin", "*")
			http.Error(w, fmt.Sprintf("Invalid pad parameter: %q", v), http.StatusBadRequest)
			return
		}
		rp.Pad = &parsed
	}

	if v := params["center"]; v != "" {
		b := v == "true"
		rp.Center = &b
	}

	if v := params["sequence-width"]; v != "" {
		parsed, err := strconv.ParseInt(v, 10, 64)
		if err != nil || parsed <= 0 {
			w.Header().Set("Access-Control-Allow-Origin", "*")
			http.Error(w, fmt.Sprintf("Invalid sequence-width parameter: %q", v), http.StatusBadRequest)
			return
		}
		rp.SequenceWidth = &parsed
	}

	if v := params["no-xml-tag"]; v != "" {
		b := v == "true"
		rp.NoXMLTag = &b
	}

	if v := params["salt"]; v != "" {
		rp.Salt = &v
	}

	noDefaultStyles := params["no-default-styles"] == "true"
	preset := params["preset"]

	var presetCode string
	if preset != "" {
		presetCode = s.fetchPreset(r.Context(), preset)
	}

	var parts []string
	if !noDefaultStyles {
		parts = append(parts, s.defaultStyles)
	}
	if presetCode != "" {
		parts = append(parts, presetCode)
	}
	parts = append(parts, d2Code)
	combined := strings.Join(parts, "\n\n")

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	switch outputFormat {
	case "png":
		pngBytes, err := s.renderer.PNG(ctx, combined, rp)
		if err != nil {
			w.Header().Set("Access-Control-Allow-Origin", "*")
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		pngBytes, _ = pngmeta.Embed(pngBytes, rawD2)
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`inline; filename="d2-%s.png"`, hash))
		w.Header().Set("Cache-Control", "public, max-age=3600")
		w.Write(pngBytes)
	default:
		svgBytes, err := s.renderer.SVG(ctx, combined, rp)
		if err != nil {
			w.Header().Set("Access-Control-Allow-Origin", "*")
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`inline; filename="d2-%s.svg"`, hash))
		w.Header().Set("Cache-Control", "public, max-age=3600")
		w.Write(svgBytes)
	}
}

func (s *Server) fetchPreset(ctx context.Context, url string) string {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return ""
	}
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return ""
	}
	return string(body)
}

func (s *Server) handleFormat(w http.ResponseWriter, r *http.Request) {
	params := parseParams(r)
	d2Code := params["d2"]
	if d2Code == "" {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Content-Type", "text/plain")
		http.Error(w, "Missing d2 parameter", http.StatusBadRequest)
		return
	}
	decoded := html.UnescapeString(d2Code)
	formatted, err := format.Format(decoded)
	if err != nil {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Content-Type", "text/plain")
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "text/plain")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Write([]byte(formatted))
}

func (s *Server) handleExtract(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		http.Error(w, "Missing file parameter (multipart upload required)", http.StatusBadRequest)
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		http.Error(w, "Missing file parameter (multipart upload required)", http.StatusBadRequest)
		return
	}
	defer file.Close()

	data, err := io.ReadAll(file)
	if err != nil {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	source, ok := pngmeta.Extract(data)
	if !ok {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		http.Error(w, "No D2 source found in PNG metadata", http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "text/plain")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Write([]byte(source))
}
