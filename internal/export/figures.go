package export

// Rich rendering of the Reviewed Reading Record's declared graphics (ADR 0008
// §1, §5, §10). The v3 sidecar carries the compiled fallback (a faithful table or
// the original image); the HTML reader shows the Plot, Diagram, or
// AnnotatedImage the compiler laid out in Go, in place of that fallback module.
// A compatibility export keeps the pure v3 face so it can never be presented as
// a reviewed delivery.

import (
	"strings"

	"deepread/internal/bundle"
	"deepread/internal/review"
	"deepread/internal/viz"
)

// applyReviewedFigures replaces each compiled graphic fallback module with its
// measured rich figure. The module footer (citation chips, feedback short code)
// is preserved, so provenance never weakens because a figure got richer.
func applyReviewedFigures(chapter *exportChapter, rendered string, opts ExportOptions) (string, error) {
	if chapter.review == nil || opts.CompatUpstream || len(chapter.review.Record.Graphics) == 0 {
		return rendered, nil
	}
	for _, graphic := range chapter.review.Record.Graphics {
		if opts.DisableArt && strings.EqualFold(strings.TrimSpace(graphic.Kind), review.GraphicArt) {
			// Opt-out: keep the v3 compiled fallback (a faithful table) instead of
			// presenting the custom figure.
			continue
		}
		statement := review.GraphicModuleName(graphic.ID)
		anchor := chapter.prefix + "-g-" + safeAnchorToken(statement)
		open := `<section id="` + anchor + `" class="dr-module">`
		at := strings.Index(rendered, open)
		if at < 0 {
			continue
		}
		end := strings.Index(rendered[at:], "</section>")
		if end < 0 {
			continue
		}
		end += at + len("</section>")
		original := rendered[at:end]
		footer := ""
		if footerAt := strings.Index(original, `<footer class="dr-module-footer">`); footerAt >= 0 {
			footer = original[footerAt : len(original)-len("</section>")]
		}
		figure, err := review.GraphicFigure(chapter.review.Record, graphic, chapter.review.Lang, func(src string) (string, error) {
			if chapter.images == nil {
				return src, nil
			}
			return chapter.images.resolveDestination(src)
		})
		if err != nil {
			return "", err
		}
		figureHTML := addHotspotJumps(chapter, viz.RenderFigure(figure))
		rendered = rendered[:at] + `<section id="` + anchor + `" class="dr-module dr-figure-module">` +
			figureHTML + footer + `</section>` + rendered[end:]
	}
	return rendered, nil
}

// addHotspotJumps wires every numbered callout to the live reading anchor of its
// evidence block, so a hotspot is a real jump (mouse, keyboard, and the constant
// runtime) rather than a decorative dot.
func addHotspotJumps(chapter *exportChapter, figureHTML string) string {
	if !strings.Contains(figureHTML, "data-jump-block=") {
		return figureHTML
	}
	blocks := bundle.ExtractBlocks(chapter.snap.DocBytes, chapter.snap.Manifest)
	live := make(map[string]bool, len(blocks))
	for _, block := range blocks {
		live[block.ID] = true
	}
	var out strings.Builder
	out.Grow(len(figureHTML) + 64)
	rest := figureHTML
	for {
		at := strings.Index(rest, `data-jump-block="`)
		if at < 0 {
			out.WriteString(rest)
			break
		}
		out.WriteString(rest[:at])
		rest = rest[at:]
		end := strings.Index(rest, `"`)
		open := len(`data-jump-block="`)
		if end <= open {
			out.WriteString(rest)
			break
		}
		blockID := rest[open:end]
		out.WriteString(rest[:end+1])
		if live[blockID] {
			out.WriteString(` data-jump-chapter="` + chapter.prefix + `" data-jump-target="#` + chapter.prefix + `-` + blockID + `"`)
		}
		rest = rest[end+1:]
	}
	return out.String()
}

// figureGeometryOptions is the geometry contract the release gate applies to
// every delivered figure. Legacy `<svg>`/`<chart>` figures declare no strategy,
// and the shipped CSS keeps their intrinsic width (`.dr-chart svg` has a 45rem
// min-width and `.dr-svg` uses its viewBox width), so their type is never scaled
// down; a declared Plot or Diagram strategy is measured exactly as authored.
func figureGeometryOptions() viz.Options {
	return viz.Options{
		Viewports:    []float64{360, 390, 600, 768},
		ContentInset: 62,
		Background:   "#faf8f5",
		Foreground:   "#1c1b18",
		Colors: map[string]string{
			"ink":     "#1c1b18",
			"muted":   "#716c63",
			"faint":   "#979086",
			"paper":   "#faf8f5",
			"surface": "#f2eee8",
			"rule":    "#e5e2dc",
			"accent":  "#866e5d",
		},
	}
}
