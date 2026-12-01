package viz

import (
	"html"
	"strings"
)

// LegendItem is one legend entry of a compiled figure.
type LegendItem struct {
	Name    string
	Color   string
	ClaimID string
	Dash    bool
}

// Figure is the language-neutral rendered form of one graphics module: the SVG
// (or annotated image body), the accessible tables, the mandatory qualifications
// the record requires beside the figure, and the narrow-screen strategy.
type Figure struct {
	ID             string
	Kind           string // plot | diagram | annotated_image | metric_tables
	Title          string
	Subtitle       string
	Strategy       Strategy
	IntrinsicWidth int
	SVG            string
	WideSVG        string
	WideWidth      int
	Body           string
	Legend         []LegendItem
	Tables         []TableSpec
	Requires       []string
	Summary        string
	Note           string
	Source         string
}

// RenderFigure renders one self-contained, offline, `--no-js` readable figure.
func RenderFigure(figure Figure) string {
	strategy := figure.Strategy
	if strategy == "" {
		strategy = StrategyReflow
	}
	var out strings.Builder
	out.WriteString(`<figure class="dr-fig dr-fig-` + html.EscapeString(figure.Kind) + `" data-dr-figure="` + html.EscapeString(figure.ID) + `" data-dr-strategy="` + string(strategy) + `"`)
	if figure.IntrinsicWidth > 0 {
		out.WriteString(` data-dr-intrinsic="` + itoa(figure.IntrinsicWidth) + `"`)
	}
	out.WriteString(`>`)
	if title := strings.TrimSpace(figure.Title); title != "" {
		out.WriteString(`<figcaption class="dr-fig-title">` + html.EscapeString(title))
		if subtitle := strings.TrimSpace(figure.Subtitle); subtitle != "" {
			out.WriteString(`<span class="dr-fig-subtitle">` + html.EscapeString(subtitle) + `</span>`)
		}
		out.WriteString(`</figcaption>`)
	}
	if len(figure.Legend) > 0 {
		out.WriteString(`<ul class="dr-fig-legend">`)
		for _, item := range figure.Legend {
			out.WriteString(`<li`)
			if strings.TrimSpace(item.ClaimID) != "" {
				out.WriteString(` data-claim="` + html.EscapeString(item.ClaimID) + `"`)
			}
			out.WriteString(`><i class="dr-fig-swatch" style="background:` + html.EscapeString(item.Color) + `"`)
			if item.Dash {
				out.WriteString(` data-dash="true"`)
			}
			out.WriteString(` aria-hidden="true"></i>` + html.EscapeString(item.Name) + `</li>`)
		}
		out.WriteString(`</ul>`)
	}
	if summary := strings.TrimSpace(figure.Summary); summary != "" {
		out.WriteString(`<p class="dr-fig-summary">` + html.EscapeString(summary) + `</p>`)
	}
	if svg := strings.TrimSpace(figure.SVG); svg != "" {
		if strategy.PreservesIntrinsicWidth() {
			width := figure.IntrinsicWidth
			if width <= 0 {
				width = 600
			}
			out.WriteString(`<div class="dr-fig-scroll" style="--dr-fig-min-width:` + itoa(width) + `px">` + svg + `</div>`)
		} else if strings.TrimSpace(figure.WideSVG) != "" {
			// Two measured layouts, one static document: the phone column gets the
			// narrow figure and the desktop column gets the wide one, so type is
			// never scaled below the reading minimum at any width.
			out.WriteString(`<div class="dr-fig-canvas dr-fig-narrow">` + svg + `</div>`)
		} else {
			// A single-layout figure (such as Art) has no wide twin, so it must stay
			// visible across every viewport width instead of hiding at >=600px.
			out.WriteString(`<div class="dr-fig-canvas">` + svg + `</div>`)
		}
	}
	if wide := strings.TrimSpace(figure.WideSVG); wide != "" {
		out.WriteString(`<div class="dr-fig-canvas dr-fig-wide">` + wide + `</div>`)
	}
	if body := strings.TrimSpace(figure.Body); body != "" {
		out.WriteString(body)
	}
	for _, table := range figure.Tables {
		out.WriteString(table.RenderHTML())
	}
	if len(figure.Requires) > 0 {
		out.WriteString(`<ul class="dr-fig-requires">`)
		for _, required := range figure.Requires {
			if strings.TrimSpace(required) == "" {
				continue
			}
			out.WriteString(`<li>` + html.EscapeString(required) + `</li>`)
		}
		out.WriteString(`</ul>`)
	}
	if note := strings.TrimSpace(figure.Note); note != "" {
		out.WriteString(`<p class="dr-fig-note">` + html.EscapeString(note) + `</p>`)
	}
	if source := strings.TrimSpace(figure.Source); source != "" {
		out.WriteString(`<p class="dr-fig-source">` + html.EscapeString(source) + `</p>`)
	}
	out.WriteString(`</figure>`)
	return out.String()
}
