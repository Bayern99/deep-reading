package export

// Compile-time figure geometry at the release gate (ADR 0008 §5, §11).
//
// Every delivered `<svg>` figure is re-measured from the rendered HTML itself, so
// `deepread verify` catches an overflowing, overlapping, unreadably scaled,
// low-contrast, or sub-44px figure even on a machine that has no bundle. The
// measurement uses internal/viz, i.e. the same conservative glyph table the
// compiler used, and never a browser.

import (
	"bytes"
	"strings"

	"deepread/internal/viz"

	xhtml "golang.org/x/net/html"
)

// figureGeometryIssues walks every delivered SVG figure and reports the geometry
// gate's findings with chapter, module, figure, mark, label, and claim context.
func figureGeometryIssues(rendered []byte) []VerifyIssue {
	if !bytes.Contains(rendered, []byte("<svg")) {
		return nil
	}
	doc, err := xhtml.Parse(bytes.NewReader(rendered))
	if err != nil {
		return []VerifyIssue{{
			Code:    viz.CodeNoViewBox,
			ID:      "document",
			Message: "the delivered HTML could not be parsed for figure geometry: " + err.Error(),
			Hint:    "Re-export the delivery; a structurally broken document cannot be verified.",
		}}
	}
	issues := make([]VerifyIssue, 0)
	options := figureGeometryOptions()
	var walk func(node *xhtml.Node, chapter, module string)
	walk = func(node *xhtml.Node, chapter, module string) {
		if node.Type == xhtml.ElementNode {
			switch node.Data {
			case "article":
				if value := htmlAttribute(node, "data-chapter"); value != "" {
					chapter = value
				}
			case "section":
				if id := htmlAttribute(node, "id"); strings.Contains(id, "-g-") {
					if at := strings.Index(id, "-g-"); at >= 0 {
						module = id[at+len("-g-"):]
					}
				}
			case "svg":
				var markup strings.Builder
				if renderErr := xhtml.Render(&markup, node); renderErr == nil {
					if geometry, ok := viz.ParseSVG(markup.String()); ok {
						// A figure that declares no strategy keeps its intrinsic
						// width in the shipped CSS (`.dr-chart svg` and `.dr-svg`
						// min-widths), so its type is never scaled down.
						if geometry.Strategy == "" {
							geometry.Strategy = viz.StrategyScrollWithOverview
						}
						geometry.Chapter = chapter
						geometry.Module = module
						if geometry.FigureID == "" {
							geometry.FigureID = module
						}
						for _, issue := range viz.Check(geometry, options).Issues {
							issues = append(issues, VerifyIssue{
								Code:    issue.Code,
								Chapter: firstNonEmptyFigure(issue.Chapter, chapter),
								Module:  firstNonEmptyFigure(issue.Module, module),
								ID:      firstNonEmptyFigure(issue.Figure, module),
								Mark:    issue.Mark,
								Label:   issue.Label,
								Claim:   issue.ClaimID,
								Message: issue.Detail,
								Hint:    issue.Hint,
							})
						}
					}
				}
				return
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child, chapter, module)
		}
	}
	walk(doc, "", "")
	return issues
}

func firstNonEmptyFigure(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func htmlAttribute(node *xhtml.Node, name string) string {
	for _, attr := range node.Attr {
		if strings.EqualFold(attr.Key, name) {
			return attr.Val
		}
	}
	return ""
}
