package trace

import (
	"fmt"
	"strings"

	"github.com/d2lang/d2/d2ast"
	"github.com/d2lang/d2/d2parser"
)

var tracePalette = []struct {
	className string
	hex       string
}{
	{"t_blue", "#1d4ed8"},
	{"t_olive", "#65a30d"},
	{"t_amber", "#d97706"},
	{"t_coral", "#e11d48"},
	{"t_teal", "#0d9488"},
	{"t_purple", "#7c3aed"},
}

type edgeRef struct {
	src string
	dst string
	idx int
}

func keyPathString(kp *d2ast.KeyPath) string {
	if kp == nil {
		return ""
	}
	parts := make([]string, 0, len(kp.Path))
	for _, p := range kp.Path {
		if p != nil && p.Unbox() != nil {
			parts = append(parts, p.Unbox().ScalarString())
		}
	}
	return strings.Join(parts, ".")
}

func leafName(path string) string {
	if i := strings.LastIndex(path, "."); i >= 0 {
		return path[i+1:]
	}
	return path
}

func isBoundaryOrInfra(name string) bool {
	return strings.HasSuffix(name, "_user") ||
		strings.HasPrefix(name, "ex_") ||
		strings.HasPrefix(name, "cloud_") ||
		strings.HasPrefix(name, "ops_") ||
		strings.HasPrefix(name, "g_") ||
		strings.HasPrefix(name, "gf_") ||
		strings.HasPrefix(name, "db_") ||
		strings.HasPrefix(name, "s3_") ||
		strings.HasPrefix(name, "cfg_")
}

func collectEdges(m *d2ast.Map, prefix string, edges *[]edgeRef, pairCounts map[string]int) {
	if m == nil {
		return
	}
	for _, n := range m.Nodes {
		if n.MapKey == nil {
			continue
		}
		mk := n.MapKey
		if len(mk.Edges) > 0 {
			for _, e := range mk.Edges {
				src := keyPathString(e.Src)
				dst := keyPathString(e.Dst)
				if src == "" || dst == "" {
					continue
				}
				if prefix != "" {
					src = prefix + "." + src
					dst = prefix + "." + dst
				}
				pk := src + "->" + dst
				idx := pairCounts[pk]
				pairCounts[pk] = idx + 1
				*edges = append(*edges, edgeRef{src: src, dst: dst, idx: idx})
			}
		}
		if mk.Key != nil && mk.Value.Map != nil {
			k := keyPathString(mk.Key)
			if k == "vars" || k == "classes" || k == "style" || k == "layout" {
				continue
			}
			nextPrefix := k
			if prefix != "" {
				nextPrefix = prefix + "." + k
			}
			collectEdges(mk.Value.Map, nextPrefix, edges, pairCounts)
		}
	}
}

// GenerateAutoTrace builds a D2 snippet that assigns distinct border and outgoing-edge
// stroke colors to internal nodes with fan-out >= 2 (or connectors fanning out to externals).
func GenerateAutoTrace(d2Code string) string {
	ast, err := d2parser.Parse("", strings.NewReader(d2Code), nil)
	if err != nil {
		return ""
	}
	// Do not inject edge-trace colors into sequence diagrams.
	if strings.Contains(d2Code, "layout: sequence") || strings.Contains(d2Code, "sequence_diagram") {
		return ""
	}

	var edges []edgeRef
	pairCounts := map[string]int{}
	collectEdges(ast, "", &edges, pairCounts)

	outCount := map[string]int{}
	outToExt := map[string]bool{}
	var order []string
	seen := map[string]bool{}
	for _, e := range edges {
		if !seen[e.src] {
			seen[e.src] = true
			order = append(order, e.src)
		}
		outCount[e.src]++
		dstLeaf := leafName(e.dst)
		if strings.HasPrefix(dstLeaf, "ex_") || strings.HasPrefix(dstLeaf, "cloud_") {
			outToExt[e.src] = true
		}
	}

	assigned := map[string]int{}
	colorIdx := 0
	var b strings.Builder
	for _, src := range order {
		leaf := leafName(src)
		if isBoundaryOrInfra(leaf) {
			continue
		}
		if outCount[src] < 2 && !outToExt[src] {
			continue
		}
		pal := tracePalette[colorIdx%len(tracePalette)]
		assigned[src] = colorIdx % len(tracePalette)
		colorIdx++
		fmt.Fprintf(&b, "%s.style.stroke: %q\n", src, pal.hex)
		fmt.Fprintf(&b, "%s.style.stroke-width: 4\n", src)
	}

	for _, e := range edges {
		ci, ok := assigned[e.src]
		if !ok {
			continue
		}
		pal := tracePalette[ci]
		fmt.Fprintf(&b, "(%s -> %s)[%d].style.stroke: %q\n", e.src, e.dst, e.idx, pal.hex)
	}

	return b.String()
}
