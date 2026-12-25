package audit

import (
	"fmt"
	"math"
	"regexp"
	"strings"
	"unicode"

	"github.com/d2lang/d2/d2target"
	"github.com/d2lang/d2/lib/geo"
)

type Defect struct {
	Severity string `json:"severity"` // "fail" or "warn"
	Rule     string `json:"rule"`
	Target   string `json:"target,omitempty"`
	Message  string `json:"message"`
}

type Metrics struct {
	Nodes          int     `json:"nodes"`
	Containers     int     `json:"containers"`
	Edges          int     `json:"edges"`
	MaxDepth       int     `json:"max_depth"`
	Width          int     `json:"width"`
	Height         int     `json:"height"`
	AspectRatio    float64 `json:"aspect_ratio"`
	EdgeCrossings  int     `json:"edge_crossings"`
	EdgeNodeHits   int     `json:"edge_node_hits"`
	GeometryScore  int     `json:"geometry_score"`
}

type Report struct {
	OK       bool     `json:"ok"`
	Metrics  Metrics  `json:"metrics"`
	Defects  []Defect `json:"defects"`
	Warnings []Defect `json:"warnings"`
}

var (
	knownPrefixRe = regexp.MustCompile(`^(ex_|cloud_|ops_|j_|py_|bld_|rs_|go_|ts_|cpp_|mf_|qu_|db_|s3_|dag_|pkg_|cfg_|tbl_|gf_|g_)`)
	reqIDRe       = regexp.MustCompile(`\b(?:FR|NFR)-[A-Z0-9-]+\b`)
	manualDimRe   = regexp.MustCompile(`(?m)^\s*(width|height)\s*:\s*\d+`)
	traceClassRe  = regexp.MustCompile(`\bt_(purple|olive|coral|amber|teal|blue)\b`)
	c4ClassRe     = regexp.MustCompile(`\bc4\b`)
	hexagonRe     = regexp.MustCompile(`(?i)shape\s*:\s*hexagon`)
)

func leafID(id string) string {
	// Strip quotes if any.
	clean := strings.ReplaceAll(id, `"`, "")
	if i := strings.LastIndex(clean, "."); i >= 0 {
		return clean[i+1:]
	}
	return clean
}

func isKnownName(leaf string) bool {
	return knownPrefixRe.MatchString(leaf) || strings.HasSuffix(leaf, "_user")
}

func hasEmoji(s string) bool {
	for _, r := range s {
		if r > 0x2600 && !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsPunct(r) && !unicode.IsSpace(r) {
			return true
		}
	}
	return false
}

// GeometryStats computes deterministic 2D layout quality metrics directly from compiled d2target.Diagram.
func GeometryStats(d *d2target.Diagram) (crossings int, nodeHits int, width int, height int, aspect float64) {
	if d == nil {
		return 0, 0, 0, 0, 1.0
	}
	tl, br := d.NestedBoundingBox()
	width = br.X - tl.X
	height = br.Y - tl.Y
	if height > 0 {
		aspect = math.Round((float64(width)/float64(height))*100) / 100
	}

	// Identify leaf shapes (shapes that are not parents of other shapes).
	parents := map[string]bool{}
	for _, s := range d.Shapes {
		if i := strings.LastIndex(s.ID, "."); i > 0 {
			parents[s.ID[:i]] = true
		}
	}

	type box struct {
		id                 string
		x1, y1, x2, y2 float64
	}
	var leaves []box
	for _, s := range d.Shapes {
		if parents[s.ID] || s.Width <= 0 || s.Height <= 0 {
			continue
		}
		if s.Type == "sequence_diagram" || s.Type == "edge_group" || s.Type == "actor_group" {
			continue
		}
		// Shrink box by 3px margin so touching endpoint borders never counts as a hit.
		leaves = append(leaves, box{
			id: s.ID,
			x1: float64(s.Pos.X) + 3,
			y1: float64(s.Pos.Y) + 3,
			x2: float64(s.Pos.X+s.Width) - 3,
			y2: float64(s.Pos.Y+s.Height) - 3,
		})
	}

	type seg struct {
		connIdx int
		src     string
		dst     string
		a, b    geo.Point
	}
	var segs []seg
	for ci, c := range d.Connections {
		for i := 0; i+1 < len(c.Route); i++ {
			if c.Route[i] == nil || c.Route[i+1] == nil {
				continue
			}
			segs = append(segs, seg{
				connIdx: ci,
				src:     c.Src,
				dst:     c.Dst,
				a:       *c.Route[i],
				b:       *c.Route[i+1],
			})
		}
	}

	// Count pairwise edge crossings between distinct connections.
	for i := 0; i < len(segs); i++ {
		for j := i + 1; j < len(segs); j++ {
			if segs[i].connIdx == segs[j].connIdx {
				continue
			}
			if segs[i].src == segs[j].src || segs[i].dst == segs[j].dst || segs[i].src == segs[j].dst || segs[i].dst == segs[j].src {
				continue
			}
			if segmentsIntersect(segs[i].a, segs[i].b, segs[j].a, segs[j].b) {
				crossings++
			}
		}
	}

	// Count segments crossing through non-endpoint leaf shapes.
	seenHit := map[string]bool{}
	for _, sg := range segs {
		for _, lb := range leaves {
			if lb.id == sg.src || lb.id == sg.dst || strings.HasPrefix(sg.src, lb.id+".") || strings.HasPrefix(sg.dst, lb.id+".") {
				continue
			}
			key := fmt.Sprintf("%d:%s", sg.connIdx, lb.id)
			if seenHit[key] {
				continue
			}
			if segIntersectsRect(sg.a, sg.b, lb.x1, lb.y1, lb.x2, lb.y2) {
				seenHit[key] = true
				nodeHits++
			}
		}
	}

	return crossings, nodeHits, width, height, aspect
}

// ScoreGeometry returns a lower-is-better penalty score for TALA best-seed selection.
func ScoreGeometry(d *d2target.Diagram) int {
	crossings, hits, w, h, aspect := GeometryStats(d)
	score := hits*80 + crossings*15
	if aspect > 2.6 {
		score += int((aspect - 2.6) * 30)
	} else if aspect > 0 && aspect < 0.45 {
		score += int((0.45 - aspect) * 40)
	}
	// Slight compactness tie-breaker (normalized bounding area).
	if w > 0 && h > 0 {
		score += (w * h) / 250000
	}
	return score
}

func Run(userD2 string, styleMode string, d *d2target.Diagram) Report {
	var fails []Defect
	var warns []Defect

	isSeq := strings.Contains(userD2, "layout: sequence") || strings.Contains(userD2, "sequence_diagram")
	isERD := strings.Contains(userD2, "shape: sql_table") || strings.Contains(userD2, "shape: sql-table") || strings.Contains(userD2, "tbl_")

	// Source-level consistency checks.
	if hexagonRe.MatchString(userD2) {
		fails = append(fails, Defect{Severity: "fail", Rule: "forbidden_shape", Message: "hexagon shape is forbidden by the visual library"})
	}
	if !isERD && manualDimRe.MatchString(userD2) {
		fails = append(fails, Defect{Severity: "fail", Rule: "manual_dimensions", Message: "manual width/height forbidden; rely on fixed dimensions from default-styles.d2"})
	}
	if reqIDRe.MatchString(userD2) {
		fails = append(fails, Defect{Severity: "fail", Rule: "metatext", Message: "requirement IDs (FR-/NFR-) are forbidden inside diagrams"})
	}
	if hasEmoji(userD2) {
		fails = append(fails, Defect{Severity: "fail", Rule: "metatext", Message: "emojis / decorative symbols are forbidden inside diagrams"})
	}
	if traceClassRe.MatchString(userD2) && styleMode != "c4" && !c4ClassRe.MatchString(userD2) {
		fails = append(fails, Defect{Severity: "fail", Rule: "mixed_color_mode", Message: "t_* trace classes require style=c4 monochrome mode"})
	}

	// Build parent -> children map from compiled diagram.
	children := map[string][]d2target.Shape{}
	shapeByID := map[string]d2target.Shape{}
	for _, s := range d.Shapes {
		shapeByID[s.ID] = s
		if i := strings.LastIndex(s.ID, "."); i > 0 {
			p := s.ID[:i]
			children[p] = append(children[p], s)
		}
	}

	leafCount := 0
	containerCount := 0
	maxDepth := 0

	for _, s := range d.Shapes {
		if s.Type == "edge_group" || s.Type == "actor_group" || s.Type == "sequence_diagram" || s.Type == "port" {
			continue
		}
		leaf := leafID(s.ID)
		if isSeq {
			// In sequence diagrams, actors are top-level shapes with prefixes;
			// edge-group frames (sync, mutate, guard, retry...) do not require g_* prefixes
			// and actors with activation bars (actor.span) are still leaf actors.
			if strings.Contains(s.ID, ".") {
				continue
			}
			// Check if this top-level shape is a known actor (not a sequence edge-group frame).
			if isKnownName(leaf) {
				leafCount++
				if s.Label != "" {
					lines := strings.Split(s.Label, "\n")
					if len(lines) > 3 {
						fails = append(fails, Defect{Severity: "fail", Rule: "label_too_many_lines", Target: s.ID, Message: fmt.Sprintf("actor label has %d lines (max 3)", len(lines))})
					}
					for _, ln := range lines {
						if len([]rune(strings.TrimSpace(ln))) > 20 {
							fails = append(fails, Defect{Severity: "fail", Rule: "label_line_too_long", Target: s.ID, Message: fmt.Sprintf("line %q > 20 chars; wrap with \\n", ln)})
							break
						}
					}
				}
			}
			continue
		}

		depth := strings.Count(s.ID, ".")
		if depth > maxDepth {
			maxDepth = depth
		}

		isContainer := len(children[s.ID]) > 0 && s.Type != "sql_table"

		if isContainer {
			containerCount++
			if !strings.HasPrefix(leaf, "g_") && !strings.HasPrefix(leaf, "gf_") {
				fails = append(fails, Defect{Severity: "fail", Rule: "missing_prefix", Target: s.ID, Message: "container must use g_* or gf_* prefix"})
			}
			// Count non-port direct children.
			directReal := 0
			childArea := 0.0
			for _, ch := range children[s.ID] {
				if ch.Type == "port" {
					continue
				}
				directReal++
				childArea += float64(ch.Width * ch.Height)
			}
			if directReal == 1 {
				fails = append(fails, Defect{Severity: "fail", Rule: "single_child_container", Target: s.ID, Message: "container wraps only 1 child; remove redundant wrapper"})
			}
			if directReal >= 2 && s.Width > 0 && s.Height > 0 {
				density := childArea / float64(s.Width*s.Height)
				if density < 0.14 {
					fails = append(fails, Defect{
						Severity: "fail",
						Rule:     "container_bloat",
						Target:   s.ID,
						Message:  fmt.Sprintf("container fill density %.0f%% < 14%% (excessive whitespace)", density*100),
					})
				}
			}
			continue
		}

		leafCount++
		if !isKnownName(leaf) {
			fails = append(fails, Defect{Severity: "fail", Rule: "missing_prefix", Target: s.ID, Message: fmt.Sprintf("node %q missing visual library prefix", leaf)})
		}

		// Label strictness (skip sql_table column labels).
		if s.Type != "sql_table" && s.Label != "" {
			lines := strings.Split(s.Label, "\n")
			if len(lines) > 3 {
				fails = append(fails, Defect{Severity: "fail", Rule: "label_too_many_lines", Target: s.ID, Message: fmt.Sprintf("node label has %d lines (max 3)", len(lines))})
			}
			for _, ln := range lines {
				if len([]rune(strings.TrimSpace(ln))) > 20 {
					fails = append(fails, Defect{Severity: "fail", Rule: "label_line_too_long", Target: s.ID, Message: fmt.Sprintf("line %q > 20 chars; wrap with \\n", ln)})
					break
				}
			}
		}
	}

	if !isSeq && maxDepth > 2 {
		fails = append(fails, Defect{Severity: "fail", Rule: "deep_nesting", Message: fmt.Sprintf("container nesting depth %d > 2", maxDepth)})
	}
	if !isSeq && leafCount > 15 {
		fails = append(fails, Defect{Severity: "fail", Rule: "too_many_nodes", Message: fmt.Sprintf("%d leaf nodes (max 15 per board)", leafCount)})
	}

	// Edge label verbosity.
	maxEdgeWords := 3
	if isSeq {
		maxEdgeWords = 6
	}
	for _, c := range d.Connections {
		lbl := strings.TrimSpace(c.Label)
		if lbl == "" {
			continue
		}
		if reqIDRe.MatchString(lbl) {
			fails = append(fails, Defect{Severity: "fail", Rule: "metatext", Target: c.ID, Message: "requirement ID on edge label"})
		}
		words := strings.Fields(strings.ReplaceAll(lbl, "\n", " "))
		if len(words) > maxEdgeWords {
			fails = append(fails, Defect{
				Severity: "fail",
				Rule:     "edge_label_too_verbose",
				Target:   fmt.Sprintf("%s -> %s", c.Src, c.Dst),
				Message:  fmt.Sprintf("edge label %q has %d words (max %d)", lbl, len(words), maxEdgeWords),
			})
		}
	}

	// Soft geometry metrics (informational, never blocks valid complex graphs).
	var crossings, hits, w, h int
	var aspect float64
	if isSeq {
		tl, br := d.NestedBoundingBox()
		w = br.X - tl.X
		h = br.Y - tl.Y
		if h > 0 {
			aspect = math.Round((float64(w)/float64(h))*100) / 100
		}
	} else {
		crossings, hits, w, h, aspect = GeometryStats(d)
		if aspect > 2.8 || (aspect > 0 && aspect < 0.4) {
			warns = append(warns, Defect{Severity: "warn", Rule: "aspect_ratio", Message: fmt.Sprintf("aspect ratio %.2f outside [0.40, 2.80]", aspect)})
		}
		if hits > 0 {
			warns = append(warns, Defect{Severity: "warn", Rule: "edge_node_hits", Message: fmt.Sprintf("%d edge(s) pass over a non-endpoint node box", hits)})
		}
		if crossings > 0 {
			warns = append(warns, Defect{Severity: "warn", Rule: "edge_crossings", Message: fmt.Sprintf("%d edge crossing(s)", crossings)})
		}
	}

	if fails == nil {
		fails = []Defect{}
	}
	if warns == nil {
		warns = []Defect{}
	}

	return Report{
		OK: len(fails) == 0,
		Metrics: Metrics{
			Nodes:         leafCount,
			Containers:    containerCount,
			Edges:         len(d.Connections),
			MaxDepth:      maxDepth,
			Width:         w,
			Height:        h,
			AspectRatio:   aspect,
			EdgeCrossings: crossings,
			EdgeNodeHits:  hits,
			GeometryScore: ScoreGeometry(d),
		},
		Defects:  fails,
		Warnings: warns,
	}
}

func ccw(a, b, c geo.Point) float64 {
	return (b.X-a.X)*(c.Y-a.Y) - (b.Y-a.Y)*(c.X-a.X)
}

func segmentsIntersect(a, b, c, d geo.Point) bool {
	d1 := ccw(a, b, c)
	d2 := ccw(a, b, d)
	d3 := ccw(c, d, a)
	d4 := ccw(c, d, b)
	return ((d1 > 0 && d2 < 0) || (d1 < 0 && d2 > 0)) && ((d3 > 0 && d4 < 0) || (d3 < 0 && d4 > 0))
}

func segIntersectsRect(a, b geo.Point, x1, y1, x2, y2 float64) bool {
	if x2 <= x1 || y2 <= y1 {
		return false
	}
	// Quick bbox reject.
	if math.Max(a.X, b.X) < x1 || math.Min(a.X, b.X) > x2 || math.Max(a.Y, b.Y) < y1 || math.Min(a.Y, b.Y) > y2 {
		return false
	}
	// Endpoint inside rect.
	if (a.X > x1 && a.X < x2 && a.Y > y1 && a.Y < y2) || (b.X > x1 && b.X < x2 && b.Y > y1 && b.Y < y2) {
		return true
	}
	tl := geo.Point{X: x1, Y: y1}
	tr := geo.Point{X: x2, Y: y1}
	br := geo.Point{X: x2, Y: y2}
	bl := geo.Point{X: x1, Y: y2}
	return segmentsIntersect(a, b, tl, tr) ||
		segmentsIntersect(a, b, tr, br) ||
		segmentsIntersect(a, b, br, bl) ||
		segmentsIntersect(a, b, bl, tl)
}
