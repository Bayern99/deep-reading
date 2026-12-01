package export

// Studio layout containers and optional module chrome on the rich reading face
// (ADR 0008 §1, §6, D6; #36 S2).
//
// The reviewed record already organizes its claims into five container
// primitives (opener, spread, margin, split, steps), and the deterministic
// compiler emits one Mark Go Go v3 module per container cell. The exporter maps
// those modules back onto real editorial containers with pure CSS, so the same
// delivery is a full-bleed spread on a wide screen, a stacked sequential read on
// a 360px phone, and a plain linear article when scripting is off. No layout
// decision is measured or applied in JavaScript.

import (
	"strings"

	"deepread/internal/openuilang"
	"deepread/internal/review"
	"deepread/internal/view"
)

// layoutPlacement binds one compiled module statement to its container.
type layoutPlacement struct {
	Block review.LayoutBlock
}

// layoutBlocks returns the chapter's Studio layout containers in reading order.
func (c *exportChapter) layoutBlocks() []review.LayoutBlock {
	if c == nil || c.review == nil {
		return nil
	}
	return c.review.Record.Layout
}

// layoutPlacements indexes every compiled layout module by statement name. The
// index is computed once per chapter: rendering asks for it per module.
func (c *exportChapter) layoutPlacements() map[string]layoutPlacement {
	if c.layoutIndex != nil {
		return c.layoutIndex
	}
	index := map[string]layoutPlacement{}
	for _, block := range c.layoutBlocks() {
		for _, name := range review.LayoutModuleNames(block) {
			index[name] = layoutPlacement{Block: block}
		}
	}
	c.layoutIndex = index
	return index
}

// layoutChromeFor resolves the module chrome a statement opts into. A module
// that belongs to no layout container keeps the legacy card frame, so a v0.3
// bundle renders exactly as it did before #36.
func layoutChromeFor(chapter *exportChapter, statement string) string {
	if placement, ok := chapter.layoutPlacements()[statement]; ok {
		return review.ChromeFor(placement.Block)
	}
	return review.DefaultChrome
}

// layoutLabel localizes the small structural labels the containers need.
func layoutLabel(kind, lang string) string {
	lower := strings.ToLower(strings.TrimSpace(lang))
	zh := strings.HasPrefix(lower, "zh")
	ja := strings.HasPrefix(lower, "ja")
	switch kind {
	case "margin":
		if zh {
			return "旁注 · 时间与限定"
		}
		if ja {
			return "傍注・年表と限定"
		}
		return "Marginalia"
	case "split":
		if zh {
			return "逐项对照"
		}
		if ja {
			return "項目別对照"
		}
		return "Comparison"
	case "steps-stage":
		if zh {
			return "视觉主线"
		}
		if ja {
			return "図解の軸"
		}
		return "Visual spine"
	case "steps":
		if zh {
			return "分步阅读"
		}
		if ja {
			return "段階的な読み"
		}
		return "Step by step"
	}
	return kind
}

// renderLayoutContainer assembles one container from its already-rendered cells.
// The DOM carries the container semantic as data attributes so the CSS (and the
// verification harness) can treat each primitive as itself.
func renderLayoutContainer(chapter *exportChapter, block review.LayoutBlock, cells []string) string {
	if len(cells) == 0 {
		return ""
	}
	filled := false
	for _, cell := range cells {
		if strings.TrimSpace(cell) != "" {
			filled = true
			break
		}
	}
	if !filled {
		return ""
	}
	kind := block.Kind
	chrome := review.ChromeFor(block)
	attrs := ` class="dr-layout dr-layout-` + safeClassToken(kind, "flow") + `"` +
		` data-layout="` + htmlAttr(block.ID) + `"` +
		` data-layout-kind="` + safeClassToken(kind, "flow") + `"` +
		` data-chrome="` + safeClassToken(chrome, review.DefaultChrome) + `"`
	if block.DropCap {
		attrs += ` data-drop-cap="true"`
	}
	var inner strings.Builder
	switch kind {
	case review.LayoutMargin:
		inner.WriteString(`<div class="dr-layout-main">` + cellAt(cells, 0) + `</div>`)
		inner.WriteString(`<aside class="dr-layout-rail" aria-label="` + htmlAttr(layoutLabel("margin", chapter.lang)) + `">` + cellAt(cells, 1) + `</aside>`)
	case review.LayoutSplit:
		inner.WriteString(`<div class="dr-layout-pane dr-layout-pane-a">` + cellAt(cells, 0) + `</div>`)
		inner.WriteString(`<div class="dr-layout-pane dr-layout-pane-b">` + cellAt(cells, 1) + `</div>`)
	case review.LayoutSteps:
		inner.WriteString(`<div class="dr-layout-stage" aria-label="` + htmlAttr(layoutLabel("steps-stage", chapter.lang)) + `">` + cellAt(cells, 0) + `</div>`)
		inner.WriteString(`<div class="dr-layout-ladder" aria-label="` + htmlAttr(layoutLabel("steps", chapter.lang)) + `">` + cellAt(cells, 1) + `</div>`)
	default:
		for _, cell := range cells {
			inner.WriteString(cell)
		}
	}
	return `<div` + attrs + `>` + inner.String() + `</div>` + "\n"
}

func cellAt(cells []string, index int) string {
	if index < 0 || index >= len(cells) {
		return ""
	}
	return cells[index]
}

// htmlAttr escapes one attribute value.
func htmlAttr(value string) string {
	replacer := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#39;")
	return replacer.Replace(value)
}

// renderChapterLayout renders the chapter's GenUI face through its Studio
// containers: the head, then each container in the composed order.
func renderChapterLayout(chapter *exportChapter, renderer *genuiRenderer, moduleByStatement map[string]view.ValidatedModule, opts ExportOptions, islands *int, warnings *[]string, popoverSeq *int) (string, error) {
	var out strings.Builder
	// The chapter head (title and any framing the compiler emitted outside a
	// container) renders first. Every compiled module is rendered below through
	// its container, so it is skipped here even when it carries no Source.
	if children, ok := chapter.root.Props.Values["children"].([]any); ok {
		for _, child := range children {
			element, ok := child.(*openuilang.Element)
			if ok && element != nil {
				if _, isModule := moduleByStatement[element.StatementID]; isModule {
					continue
				}
			}
			rendered, err := renderer.renderNode(child, false)
			if err != nil {
				return "", err
			}
			out.WriteString(rendered)
		}
	}
	for _, block := range chapter.layoutBlocks() {
		names := review.LayoutModuleNames(block)
		cells := make([]string, 0, len(names))
		for _, name := range names {
			source := findStatementElement(chapter.root, name)
			if source == nil {
				cells = append(cells, "")
				continue
			}
			rendered, err := renderSourceElement(chapter, source, moduleByStatement, opts, islands, warnings, popoverSeq)
			if err != nil {
				return "", err
			}
			cells = append(cells, rendered)
		}
		out.WriteString(renderLayoutContainer(chapter, block, cells))
	}
	// Any residual module (claims the layout did not place) still renders.
	for _, module := range chapter.validated.Modules {
		if _, placed := chapter.layoutPlacements()[module.Statement]; placed {
			continue
		}
		source := findStatementElement(chapter.root, module.Statement)
		if source == nil {
			continue
		}
		rendered, err := renderSourceElement(chapter, source, moduleByStatement, opts, islands, warnings, popoverSeq)
		if err != nil {
			return "", err
		}
		out.WriteString(rendered)
	}
	return out.String(), nil
}

// findStatementElement resolves any compiled root statement by name, so a
// layout cell is found whether the compiler emitted it as a Source or as a Col.
func findStatementElement(value any, statement string) *openuilang.Element {
	var found *openuilang.Element
	walkIslandElements(value, func(el *openuilang.Element) {
		if found == nil && el.StatementID == statement {
			found = el
		}
	})
	return found
}
