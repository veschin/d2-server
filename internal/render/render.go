package render

import (
	"context"
	"sync"

	"github.com/d2lang/d2/d2graph"
	"github.com/d2lang/d2/d2lib"
	"github.com/d2lang/d2/d2renderers/d2fonts"
	"github.com/d2lang/d2/d2renderers/d2raster"
	"github.com/d2lang/d2/d2renderers/d2svg"
	"github.com/d2lang/d2/d2target"
	"github.com/d2lang/d2/lib/textmeasure"
)

const D2Version = "v0.12.0"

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

func (r *Renderer) compile(ctx context.Context, code string, p Params) (*d2target.Diagram, error) {
	ruler := r.rulerPool.Get().(*textmeasure.Ruler)
	defer r.rulerPool.Put(ruler)

	compileOpts := &d2lib.CompileOptions{
		Ruler:            ruler,
		LayoutResolver:   r.layoutResolver,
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

func (r *Renderer) SVG(ctx context.Context, code string, p Params) ([]byte, error) {
	diagram, err := r.compile(ctx, code, p)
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
	diagram, err := r.compile(ctx, code, p)
	if err != nil {
		return nil, err
	}

	rasterOpts := &d2raster.RenderOpts{
		Scale: p.Scale,
	}

	return d2raster.RenderPNG(ctx, diagram, rasterOpts)
}
