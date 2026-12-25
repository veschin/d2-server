package render

import (
	"context"
	"strings"
	"sync"

	"d2server/internal/audit"

	"github.com/d2lang/d2/d2graph"
	"github.com/d2lang/d2/d2layouts/d2talalayout"
	"github.com/d2lang/d2/d2lib"
	"github.com/d2lang/d2/d2renderers/d2fonts"
	"github.com/d2lang/d2/d2renderers/d2raster"
	"github.com/d2lang/d2/d2renderers/d2svg"
	"github.com/d2lang/d2/d2target"
	"github.com/d2lang/d2/lib/textmeasure"
)

const D2Version = "v0.12.0"

var candidateTALASeeds = []int64{1, 2, 3, 4}

type Params struct {
	Theme         *int64
	DarkTheme     *int64
	Layout        *string
	Sketch        *bool
	Scale         *float64
	Pad           *int64
	Center        *bool
	SequenceWidth *int64
	NoXMLTag      *bool
	Salt          *string
	BestSeed      bool
}

type Renderer struct {
	fontFamily     *d2fonts.FontFamily
	layoutResolver func(string) (d2graph.LayoutGraph, error)
	rulerPool      sync.Pool
}

func NewRenderer(fontFamily *d2fonts.FontFamily, layoutResolver func(string) (d2graph.LayoutGraph, error)) *Renderer {
	r := &Renderer{
		fontFamily:     fontFamily,
		layoutResolver: layoutResolver,
	}
	r.rulerPool.New = func() any {
		ruler, _ := textmeasure.NewRuler()
		return ruler
	}
	return r
}

func (r *Renderer) compileWithResolver(ctx context.Context, code string, p Params, resolver func(string) (d2graph.LayoutGraph, error)) (*d2target.Diagram, error) {
	ruler := r.rulerPool.Get().(*textmeasure.Ruler)
	defer r.rulerPool.Put(ruler)

	compileOpts := &d2lib.CompileOptions{
		Ruler:            ruler,
		LayoutResolver:   resolver,
		Layout:           p.Layout,
		ThemeID:          p.Theme,
		DarkThemeID:      p.DarkTheme,
		Sketch:           p.Sketch,
		Scale:            p.Scale,
		Pad:              p.Pad,
		Center:           p.Center,
		SequenceWidth:    p.SequenceWidth,
		FontFamily:       r.fontFamily,
		MaxGlobExpansion: 1_000_000,
	}

	diagram, _, err := d2lib.Compile(ctx, code, compileOpts)
	if err != nil {
		return nil, err
	}
	return diagram, nil
}

func usesTALA(code string, p Params) bool {
	if strings.Contains(code, "layout: sequence") || strings.Contains(code, "sequence_diagram") {
		return false
	}
	if p.Layout != nil {
		return *p.Layout == "tala"
	}
	return strings.Contains(code, "layout-engine: tala")
}

// Compile compiles D2 source into a d2target.Diagram.
// When BestSeed is true on a TALA diagram, it tries deterministic candidate seeds
// and returns the layout with the lowest geometry penalty score.
func (r *Renderer) Compile(ctx context.Context, code string, p Params) (*d2target.Diagram, error) {
	if !p.BestSeed || !usesTALA(code, p) {
		return r.compileWithResolver(ctx, code, p, r.layoutResolver)
	}

	var best *d2target.Diagram
	bestScore := 1 << 30
	for _, seed := range candidateTALASeeds {
		s := seed
		seededResolver := func(engine string) (d2graph.LayoutGraph, error) {
			if engine == "tala" {
				return func(lctx context.Context, g *d2graph.Graph) error {
					return d2talalayout.Layout(lctx, g, &d2talalayout.Options{
						Seeds:          []int64{s},
						MaxConcurrency: 1,
					})
				}, nil
			}
			return r.layoutResolver(engine)
		}
		d, err := r.compileWithResolver(ctx, code, p, seededResolver)
		if err != nil {
			return nil, err
		}
		sc := audit.ScoreGeometry(d)
		if best == nil || sc < bestScore {
			best = d
			bestScore = sc
		}
	}
	return best, nil
}

func (r *Renderer) SVG(ctx context.Context, code string, p Params) ([]byte, error) {
	diagram, err := r.Compile(ctx, code, p)
	if err != nil {
		return nil, err
	}

	renderOpts := &d2svg.RenderOpts{
		NoXMLTag: p.NoXMLTag,
		Salt:     p.Salt,
	}

	return d2svg.Render(diagram, renderOpts)
}

func (r *Renderer) PNG(ctx context.Context, code string, p Params) ([]byte, error) {
	diagram, err := r.Compile(ctx, code, p)
	if err != nil {
		return nil, err
	}

	rasterOpts := &d2raster.RenderOpts{
		Scale: p.Scale,
	}

	return d2raster.RenderPNG(ctx, diagram, rasterOpts)
}
