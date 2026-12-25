package main

import (
	_ "embed"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"

	"d2server/internal/render"
	"d2server/internal/server"

	"github.com/d2lang/d2/d2graph"
	"github.com/d2lang/d2/d2layouts/d2dagrelayout"
	"github.com/d2lang/d2/d2layouts/d2elklayout"
	"github.com/d2lang/d2/d2layouts/d2talalayout"
	"github.com/d2lang/d2/d2renderers/d2fonts"
)

//go:embed resources/Agave-Regular-slashed.ttf
var agaveFont []byte

//go:embed resources/default-styles.d2
var defaultStyles string

//go:embed resources/c4-styles.d2
var c4Styles string

func main() {
	port := 3000
	if len(os.Args) > 1 {
		p, err := strconv.Atoi(os.Args[1])
		if err != nil {
			log.Fatalf("Invalid port: %s", os.Args[1])
		}
		port = p
	}

	fontFamily, err := d2fonts.AddFontFamily("Agave", agaveFont, agaveFont, agaveFont, agaveFont)
	if err != nil {
		log.Fatalf("Failed to load font: %v", err)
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
			return nil, fmt.Errorf("unsupported layout engine: %q (supported: dagre, elk, tala)", engine)
		}
	}

	renderer := render.NewRenderer(fontFamily, layoutResolver)
	srv := server.New(renderer, defaultStyles, c4Styles)

	addr := fmt.Sprintf(":%d", port)
	fmt.Printf("Starting D2 server (%s) on port %d [layouts: dagre, elk, tala; styles: default, c4]\n", render.D2Version, port)
	fmt.Printf("Endpoints:\n")
	fmt.Printf("  GET  /        - Health check\n")
	fmt.Printf("  */   /render  - Render D2 diagram (format param)\n")
	fmt.Printf("  */   /svg     - Render D2 as SVG\n")
	fmt.Printf("  */   /png     - Render D2 as PNG (native d2raster)\n")
	fmt.Printf("  */   /audit   - Deterministic diagram consistency & geometry audit\n")
	fmt.Printf("  */   /format  - Format D2 code\n")
	fmt.Printf("  POST /extract - Extract D2 from PNG metadata\n")

	log.Fatal(http.ListenAndServe(addr, srv.Handler()))
}
