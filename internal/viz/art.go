package viz

// Art is DeepRead's sanitized, scoped custom graphic primitive (ADR 0008 S6;
// #38). A host authors a small SVG fragment plus namespaced CSS rules, and Go
// decides whether the fragment is safe enough to ship and whether its text fits
// the measured reading contract. Art never widens the delivery contract: it
// compiles into a valid v3 sidecar (a faithful table of its bound text), every
// factual text run must bind a live claim id, and any external reference,
// script, event handler, or unbound number is rejected at compile time.
//
// The primitive is intentionally smaller than "author any SVG": no <image>,
// no <use>, no <foreignObject>, no <style>, no url(...), no @import, no inline
// style attribute, and no event attribute. What remains is the inert drawing
// subset (shapes, paths, text, gradients, markers) with scoped CSS.

import (
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// Structured Art codes. They are stable: an Agent branches on them, the CLI
// exits 3, and `deepread verify` re-reports them from the rendered HTML.
const (
	CodeArtUnsafeSVG   = "ART_UNSAFE_SVG"
	CodeArtUnsafeCSS   = "ART_UNSAFE_CSS"
	CodeArtUnboundFact = "ART_UNBOUND_FACT"
)

// Art is one sanitized scoped custom graphic declaration.
type Art struct {
	ID       string `json:"id"`
	Title    string `json:"title,omitempty"`
	Subtitle string `json:"subtitle,omitempty"`
	// Width and Height are the authored viewBox in user units. Zero selects the
	// measured narrow reading column (300×200).
	Width  float64 `json:"width,omitempty"`
	Height float64 `json:"height,omitempty"`
	// Strategy selects the narrow-screen behaviour; a reflow Art is designed at
	// the narrow column so its type is never scaled below the reading minimum.
	Strategy Strategy `json:"strategy,omitempty"`
	// Grid asks Go to emit decorative alignment guides in user units. It is a
	// layout helper only: the guides carry no fact and are aria-hidden.
	Grid ArtGrid `json:"grid,omitempty"`
	// Body is the authored SVG fragment (the safe subset only). Go re-serializes
	// it, so what ships is exactly the validated markup, never the raw string.
	Body string `json:"body"`
	// CSS rules are scoped to the figure container and re-serialized by Go.
	CSS []ArtRule `json:"css,omitempty"`
	// TextBindings bind authored factual wording to live claims by exact text.
	TextBindings []ArtTextBinding `json:"textBindings,omitempty"`
	Note         string           `json:"note,omitempty"`
	Source       string           `json:"source,omitempty"`
}

// ArtGrid is the decorative alignment guide budget of one Art.
type ArtGrid struct {
	Columns int `json:"columns,omitempty"`
	Rows    int `json:"rows,omitempty"`
}

// ArtRule is one scoped CSS rule. A selector may start with the figure id or a
// class; Go scopes a class selector to the figure container before shipping it.
type ArtRule struct {
	Selector     string `json:"selector"`
	Declarations string `json:"declarations"`
}

// ArtTextBinding binds one authored text run to a live claim.
type ArtTextBinding struct {
	Text    string `json:"text"`
	ClaimID string `json:"claimId"`
}

// CompiledArt is the deterministic, fully sanitized output of one Art.
type CompiledArt struct {
	FigureID string
	SVG      string
	Width    int
	Height   int
	Strategy Strategy
	CSS      []string
	// Facts is the ordered list of factual text runs and their claim bindings.
	Facts []ArtTextBinding
	Table TableSpec
}

// artAllowedElements is the inert drawing subset. Anything else is rejected
// outright (never silently stripped) so an author learns the contract.
var artAllowedElements = map[string]bool{
	"g": true, "rect": true, "circle": true, "ellipse": true, "line": true,
	"polyline": true, "polygon": true, "path": true, "text": true, "tspan": true,
	"defs": true, "lineargradient": true, "radialgradient": true, "stop": true,
	"clippath": true, "marker": true, "title": true, "desc": true,
}

// artForbiddenElements are named so the diagnostic explains the rejection.
var artForbiddenElements = map[string]string{
	"script":        "a script element",
	"image":         "an image reference (external or data payload)",
	"use":           "a <use> reference",
	"foreignobject": "<foreignObject> HTML islands",
	"style":         "an authored <style> element (declare scoped CSS rules instead)",
	"iframe":        "an embedded frame",
	"a":             "a link element",
	"animate":       "an animation element",
	"set":           "an animation element",
}

// artAllowedAttributes is the attribute allowlist. An attribute outside it is a
// rejection, not a silent drop, so unsafe markup can never reach a delivery.
var artAllowedAttributes = map[string]bool{
	"x": true, "y": true, "x1": true, "y1": true, "x2": true, "y2": true,
	"cx": true, "cy": true, "r": true, "rx": true, "ry": true,
	"width": true, "height": true, "d": true, "points": true,
	"fill": true, "fill-opacity": true, "fill-rule": true, "stroke": true,
	"stroke-width": true, "stroke-opacity": true, "stroke-dasharray": true,
	"stroke-linecap": true, "stroke-linejoin": true, "opacity": true,
	"transform": true, "font-size": true, "font-family": true, "font-weight": true,
	"text-anchor": true, "dominant-baseline": true, "letter-spacing": true,
	"class": true, "id": true, "data-claim": true, "data-mark": true,
	"data-label": true, "title": true, "pointer-events": true,
	"data-dr-strategy": true, "aria-label": true, "role": true, "tabindex": true,
	"vector-effect": true, "marker-end": true, "clip-path": true,
	"offset": true, "stop-color": true, "stop-opacity": true,
	"gradientunits": true, "markerwidth": true, "markerheight": true,
	"refx": true, "refy": true, "orient": true, "viewbox": true,
}

// artForbiddenAttributeValue rejects an attribute value that could load or run
// anything. A same-document fragment reference such as url(#clip) never leaves
// the delivery, so it is the one allowed url() form; the sanitizer later
// namespaces the fragment with the figure id.
func artForbiddenAttributeValue(value string) (string, bool) {
	lower := strings.ToLower(value)
	for _, needle := range []string{
		"javascript:", "@import", "expression(", "data:text/html", "vbscript:",
		"image-set(", "cross-fade(", "element(", "-moz-binding",
	} {
		if strings.Contains(lower, needle) {
			return needle, true
		}
	}
	if strings.Contains(lower, "://") {
		return "://", true
	}
	for rest := lower; ; {
		at := strings.Index(rest, "url(")
		if at < 0 {
			return "", false
		}
		rest = strings.TrimSpace(rest[at+len("url("):])
		if !strings.HasPrefix(rest, "#") {
			return "url(", true
		}
		end := strings.IndexByte(rest, ')')
		if end < 0 {
			return "url(", true
		}
		fragment := rest[1:end]
		if fragment == "" || strings.ContainsAny(fragment, " \t\"'") {
			return "url(", true
		}
		rest = rest[end+1:]
	}
}

// CompileArt validates, sanitizes, measures, and renders one Art declaration.
// bindings may be nil for a pure structural validation pass; a factual text run
// still has to name a claim id either way.
func CompileArt(art Art, bindings Bindings, labels Labels, opts CompileOptions) (CompiledArt, Diagnostics) {
	labels = labels.withDefaults()
	issues := make([]Issue, 0)
	add := func(code, mark, claim, detail, hint string) {
		issues = append(issues, Issue{Code: code, Figure: art.ID, Mark: mark, ClaimID: claim, Detail: detail, Hint: hint})
	}
	strategy := art.Strategy
	if strategy == "" {
		strategy = StrategyReflow
	}
	if parsed, ok := ParseStrategy(string(strategy)); ok {
		strategy = parsed
	} else {
		add(CodeArtUnsafeSVG, "strategy", "", fmt.Sprintf("art %q declares unknown strategy %q", art.ID, art.Strategy),
			"Use reflow or scroll_with_overview; a custom graphic is never scaled below the reading minimum.")
		strategy = StrategyReflow
	}
	width, height := art.Width, art.Height
	if width <= 0 {
		width = 300
	}
	if height <= 0 {
		height = 200
	}
	if width < 120 || height < 60 || width > 900 || height > 900 {
		add(CodeArtUnsafeSVG, "viewbox", "",
			fmt.Sprintf("art %q declares a %g×%g user-unit canvas outside the 120–900 × 60–900 reading budget", art.ID, width, height),
			"Design the artwork inside the measured reading column, or declare a scroll_with_overview figure with an intrinsic width.")
	}
	if strings.TrimSpace(art.Body) == "" {
		add(CodeArtUnsafeSVG, "body", "", fmt.Sprintf("art %q carries no SVG body", art.ID),
			"Author the inert drawing subset (shapes, paths, text, gradients) inside the body.")
	}
	bindingsByText := map[string]string{}
	for _, binding := range art.TextBindings {
		text := strings.Join(strings.Fields(binding.Text), " ")
		if text == "" {
			continue
		}
		bindingsByText[text] = strings.TrimSpace(binding.ClaimID)
	}
	body, css, facts, bodyIssues := sanitizeArt(art.ID, art.Body, art.CSS, bindingsByText)
	issues = append(issues, bodyIssues...)
	for _, fact := range facts {
		if strings.TrimSpace(fact.ClaimID) == "" {
			add(CodeArtUnboundFact, fact.Text, "",
				fmt.Sprintf("art %q prints the factual text %q without a claim binding", art.ID, fact.Text),
				"Attach data-claim=\"<claim-id>\" to the text element, or declare it in textBindings, so the number stays reviewed.")
			continue
		}
		if bindings != nil {
			if _, ok := bindings[fact.ClaimID]; !ok {
				add(CodeArtUnboundFact, fact.Text, fact.ClaimID,
					fmt.Sprintf("art %q binds %q to unknown claim %q", art.ID, fact.Text, fact.ClaimID),
					"Bind the factual text to a live claim id of this chapter.")
			}
		}
	}
	if len(issues) > 0 {
		return CompiledArt{FigureID: art.ID}, Diagnostics{Issues: issues}
	}

	var out strings.Builder
	out.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ` + number(width) + ` ` + number(height) + `"`)
	out.WriteString(` id="` + html.EscapeString(sanitizeArtID(art.ID)) + `"`)
	out.WriteString(` role="img" aria-label="` + html.EscapeString(firstNonEmpty(art.Title, art.ID)) + `"`)
	out.WriteString(` data-dr-figure="` + html.EscapeString(art.ID) + `" data-dr-strategy="` + string(strategy) + `" data-dr-art="true">`)
	if title := strings.TrimSpace(art.Title); title != "" {
		out.WriteString(`<title>` + html.EscapeString(title) + `</title>`)
	}
	if len(css) > 0 {
		out.WriteString(`<style>` + strings.Join(css, "") + `</style>`)
	}
	if art.Grid.Columns > 0 || art.Grid.Rows > 0 {
		out.WriteString(artGrid(width, height, art.Grid))
	}
	out.WriteString(body)
	out.WriteString(artHitTargets(body, width, artHitPlateSize(width, strategy, opts)))
	out.WriteString(`</svg>`)

	compiled := CompiledArt{
		FigureID: art.ID,
		SVG:      out.String(),
		Width:    int(math.Round(width)),
		Height:   int(math.Round(height)),
		Strategy: strategy,
		CSS:      css,
		Facts:    facts,
	}
	compiled.Table = artTable(art, facts, labels)
	if geometry, ok := ParseSVG(compiled.SVG); ok {
		geometry.FigureID = art.ID
		for _, issue := range Check(geometry, figureGeometryOptions(strategy, opts)).Issues {
			issues = append(issues, issue)
		}
	} else {
		add(CodeNoViewBox, "svg", "", fmt.Sprintf("art %q could not be re-measured after sanitization", art.ID),
			"Repair the authored markup so the compiled figure parses as one well-formed SVG.")
	}
	return compiled, Diagnostics{Issues: issues}
}

// artHitPlateSize returns the hit-plate size in user units that still renders at
// the 44px CSS minimum at every measured viewport. A plate authored as exactly 44
// user units would render at 43.7px inside a 300-unit canvas on a 360px phone, so
// the compiler solves the scale instead of leaving the gate to fail.
func artHitPlateSize(canvasWidth float64, strategy Strategy, opts CompileOptions) float64 {
	options := figureGeometryOptions(strategy, opts).withDefaults()
	size := options.MinTouchTarget
	for _, viewport := range options.Viewports {
		scale := EffectiveScaleWithin(strategy, canvasWidth, viewport, options.ContentInset)
		if scale <= 0 {
			continue
		}
		if needed := options.MinTouchTarget / scale; needed > size {
			size = needed
		}
	}
	return math.Ceil(size)
}

// artHitTargets emits one measured hit plate per factual text run, so a bound
// fact is a real pointer target instead of a 14px word. The plates carry the
// same claim binding as the text they cover, and they stay inside the SVG.
func artHitTargets(body string, canvasWidth, plate float64) string {
	var out strings.Builder
	rest := body
	for {
		open := strings.Index(rest, "<text")
		if open < 0 {
			break
		}
		tagEnd := strings.Index(rest[open:], ">")
		closeAt := strings.Index(rest[open:], "</text>")
		if tagEnd < 0 || closeAt < 0 {
			break
		}
		tagEnd += open
		closeAt += open
		tag := rest[open:tagEnd]
		text := strings.TrimSpace(rest[tagEnd+1 : closeAt])
		claim := artAttribute(tag, "data-claim")
		if claim != "" && text != "" {
			x := parseNumber(artAttribute(tag, "x"), 0)
			y := parseNumber(artAttribute(tag, "y"), 0)
			size := parseNumber(artAttribute(tag, "font-size"), 14)
			width := WidthPX(text, size)
			if anchor := strings.ToLower(strings.TrimSpace(artAttribute(tag, "text-anchor"))); anchor == "middle" {
				x -= width / 2
			} else if anchor == "end" {
				x -= width
			}
			plateWidth, plateHeight := math.Max(plate, width+8), plate
			if x+plateWidth > canvasWidth {
				plateWidth = math.Max(plate, canvasWidth-x)
			}
			plateY := math.Max(0, y-size)
			out.WriteString(`<rect class="dr-art-hit" data-dr-hit="true" data-claim="` + html.EscapeString(claim) + `"` +
				` x="` + number(x) + `" y="` + number(plateY) + `" width="` + number(plateWidth) + `" height="` + number(plateHeight) + `" fill="transparent" opacity="0" pointer-events="all"/>`)
		}
		rest = rest[closeAt+len("</text>"):]
	}
	return out.String()
}

// artAttribute reads one attribute from a serialized start tag.
func artAttribute(tag, name string) string {
	needle := name + `="`
	at := strings.Index(tag, needle)
	if at < 0 {
		return ""
	}
	rest := tag[at+len(needle):]
	end := strings.Index(rest, `"`)
	if end < 0 {
		return ""
	}
	return rest[:end]
}

// artGrid renders the decorative alignment guides Go computes in user units.
func artGrid(width, height float64, grid ArtGrid) string {
	var out strings.Builder
	out.WriteString(`<g class="dr-art-grid" aria-hidden="true" data-mark="grid">`)
	columns, rows := grid.Columns, grid.Rows
	if columns < 1 {
		columns = 1
	}
	if rows < 1 {
		rows = 1
	}
	for index := 1; index < columns; index++ {
		x := width * float64(index) / float64(columns)
		out.WriteString(`<line x1="` + number(x) + `" y1="0" x2="` + number(x) + `" y2="` + number(height) + `" stroke="#e5e2dc" stroke-width="1" stroke-dasharray="3 4"/>`)
	}
	for index := 1; index < rows; index++ {
		y := height * float64(index) / float64(rows)
		out.WriteString(`<line x1="0" y1="` + number(y) + `" x2="` + number(width) + `" y2="` + number(y) + `" stroke="#e5e2dc" stroke-width="1" stroke-dasharray="3 4"/>`)
	}
	out.WriteString(`</g>`)
	return out.String()
}

// HasDigit reports whether a text run carries a numeric fact. The delivery gate
// reuses it to prove a shipped custom graphic never prints an unbound number.
func HasDigit(text string) bool { return hasDigit(text) }

// artTable is the faithful v3 fallback: the factual text runs, measured marks,
// and their claim bindings as a real three-column table.
func artTable(art Art, facts []ArtTextBinding, labels Labels) TableSpec {
	table := TableSpec{
		ID:      art.ID + "-facts",
		Title:   firstNonEmpty(art.Title, labels.Figure),
		Note:    art.Note,
		Source:  art.Source,
		Columns: []ColumnSpec{{Label: labels.Figure}, {Label: labels.Value}, {Label: labels.Source}},
	}
	for index, fact := range facts {
		mark := "text-" + itoa(index+1)
		table.Rows = append(table.Rows, TableRow{Cells: []string{mark, fact.Text, fact.ClaimID}, ClaimID: fact.ClaimID})
	}
	if len(table.Rows) == 0 {
		table.Rows = append(table.Rows, TableRow{Cells: []string{labels.Figure, firstNonEmpty(art.Title, art.ID), ""}})
	}
	return table
}

// sanitizeArt parses the authored fragment, rejects everything outside the safe
// inert subset, re-serializes the validated markup, scopes the CSS, and returns
// the factual text runs together with their declared claim bindings.
//
// Three properties are load-bearing for the delivery contract:
//
//   - Every authored character run (text, title, desc, and any stray markup text)
//     and every text-bearing attribute (aria-label, data-label, title) is checked
//     for a factual numeral, including full-width and CJK numerals, so a number
//     can never reach the reader without the reviewed claim that carries it.
//   - Authored ids and same-document url(#…) references are namespaced with the
//     figure id, so an authored id can never collide with a book DOM id (for
//     example an id the constant runtime owns).
//   - The wrapper <svg> the sanitizer skips is never closed early: the measured
//     hit plates the compiler appends stay inside the SVG namespace.
func sanitizeArt(id, body string, rules []ArtRule, bindingsByText map[string]string) (string, []string, []ArtTextBinding, []Issue) {
	issues := make([]Issue, 0)
	add := func(code, mark, claim, detail, hint string) {
		issues = append(issues, Issue{Code: code, Figure: id, Mark: mark, ClaimID: claim, Detail: detail, Hint: hint})
	}
	figureID := sanitizeArtID(id)
	scoped, cssIssues := sanitizeArtCSS(figureID, rules)
	issues = append(issues, cssIssues...)

	wrapped := `<svg xmlns="http://www.w3.org/2000/svg">` + body + `</svg>`
	decoder := xml.NewDecoder(strings.NewReader(wrapped))
	decoder.Strict = false
	var (
		out       strings.Builder
		stack     []string
		wrapper   bool
		depth     int
		textDepth int
		inText    bool
		claim     string
		runText   strings.Builder
	)
	facts := make([]ArtTextBinding, 0, 4)
	seenFact := map[string]bool{}
	bindFact := func(text, elementClaim string) {
		current := strings.Join(strings.Fields(text), " ")
		if current == "" {
			return
		}
		declared := strings.TrimSpace(bindingsByText[current])
		bound := strings.TrimSpace(elementClaim)
		if bound == "" {
			bound = declared
		}
		if bound == "" && !HasFactualNumeral(current) {
			return
		}
		if bound == "" {
			add(CodeArtUnboundFact, current, "",
				fmt.Sprintf("art %q prints the factual text %q without a claim binding", id, current),
				"Attach data-claim=\"<claim-id>\" to the text element, or declare it in textBindings, so the number stays reviewed.")
		}
		if seenFact[current] {
			return
		}
		seenFact[current] = true
		facts = append(facts, ArtTextBinding{Text: current, ClaimID: bound})
	}
	flushText := func() {
		if !inText {
			return
		}
		bindFact(runText.String(), claim)
		inText = false
		claim = ""
		runText.Reset()
	}
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			add(CodeArtUnsafeSVG, "body", "", fmt.Sprintf("art %q is not well-formed SVG: %v", id, err),
				"Author a well-formed inert fragment; Go re-serializes exactly what it validates.")
			return "", scoped, facts, issues
		}
		switch element := token.(type) {
		case xml.StartElement:
			depth++
			name := strings.ToLower(element.Name.Local)
			if name == "svg" && len(stack) == 0 {
				// The wrapper; the compiler emits the real one.
				stack = append(stack, name)
				wrapper = true
				continue
			}
			if reason, forbidden := artForbiddenElements[name]; forbidden {
				add(CodeArtUnsafeSVG, name, "", fmt.Sprintf("art %q uses %s, which the custom graphic contract forbids", id, reason),
					"Use only the inert drawing subset: shapes, paths, text, gradients, markers, clip paths.")
				return "", scoped, facts, issues
			}
			if !artAllowedElements[name] {
				add(CodeArtUnsafeSVG, name, "", fmt.Sprintf("art %q uses unsupported element <%s>", id, name),
					"Use only the inert drawing subset: shapes, paths, text, gradients, markers, clip paths.")
				return "", scoped, facts, issues
			}
			attrs := make([]string, 0, len(element.Attr))
			elementClaim := ""
			labelled := make([]string, 0, 2)
			for _, attr := range element.Attr {
				key := strings.ToLower(attr.Name.Local)
				if attr.Name.Space != "" {
					add(CodeArtUnsafeSVG, name, "", fmt.Sprintf("art %q uses the namespaced attribute %s:%s", id, attr.Name.Space, attr.Name.Local),
						"Namespaced references (xlink:href, xml:base) are never allowed inside a custom graphic.")
					return "", scoped, facts, issues
				}
				if strings.HasPrefix(key, "on") {
					add(CodeArtUnsafeSVG, name, "", fmt.Sprintf("art %q uses the event attribute %q", id, key),
						"An authored figure never runs code; interactivity comes only from the constant runtime and data attributes.")
					return "", scoped, facts, issues
				}
				if strings.Contains(key, "href") {
					add(CodeArtUnsafeSVG, name, "", fmt.Sprintf("art %q uses the reference attribute %q", id, key),
						"No external or data reference is allowed inside a custom graphic.")
					return "", scoped, facts, issues
				}
				if key == "style" {
					add(CodeArtUnsafeSVG, name, "", fmt.Sprintf("art %q uses an inline style attribute", id),
						"Declare a scoped CSS rule instead so the delivery keeps one auditable stylesheet.")
					return "", scoped, facts, issues
				}
				if !artAllowedAttributes[key] {
					add(CodeArtUnsafeSVG, name, "", fmt.Sprintf("art %q uses the unsupported attribute %q", id, key),
						"Stay inside the documented inert attribute allowlist.")
					return "", scoped, facts, issues
				}
				if needle, bad := artForbiddenAttributeValue(attr.Value); bad {
					add(CodeArtUnsafeSVG, name, "", fmt.Sprintf("art %q uses %q inside attribute %q", id, needle, key),
						"url(), @import, expression(), javascript:, and every external reference are rejected.")
					return "", scoped, facts, issues
				}
				value := attr.Value
				switch {
				case key == "data-claim":
					elementClaim = strings.TrimSpace(value)
				case key == "id":
					// Every authored id is figure-namespaced, so it can never
					// shadow a book DOM id such as one the runtime owns.
					value = artNamespaceID(figureID, value)
				case key == "transform":
					if artScalingTransform(value) {
						add(CodeArtUnsafeSVG, name, "", fmt.Sprintf("art %q resizes its own drawing with the transform %q", id, value),
							"Design the artwork at its final size: a scale()/matrix() transform would shrink type below the 12px reading floor without the measured gate seeing it.")
						return "", scoped, facts, issues
					}
				case key == "font-size":
					if name != "text" {
						add(CodeArtUnsafeSVG, name, "", fmt.Sprintf("art %q sets font-size on <%s>, which can bypass text measurement via inheritance", id, name),
							"Set explicit numeric px font-size directly on <text> elements only (never on <g> or <tspan>).")
						return "", scoped, facts, issues
					}
					if !artValidAbsoluteFontSize(value) {
						add(CodeArtUnsafeSVG, name, "", fmt.Sprintf("art %q uses non-px font-size %q on <text>", id, value),
							"Use a positive numeric px font-size (such as 14 or 14px) on <text>, never relative %/em/rem units.")
						return "", scoped, facts, issues
					}
				case key == "letter-spacing":
					if !strings.EqualFold(strings.TrimSpace(value), "normal") && !artValidNonNegativeLength(value) {
						add(CodeArtUnsafeSVG, name, "", fmt.Sprintf("art %q uses invalid or negative letter-spacing %q", id, value),
							"Use \"normal\" or a non-negative plain numeric px letter-spacing (never calc() or negative lengths) so characters do not collapse.")
						return "", scoped, facts, issues
					}
				case key == "aria-label", key == "data-label", key == "title":
					labelled = append(labelled, value)
				}
				attrs = append(attrs, ` `+key+`="`+html.EscapeString(artNamespaceURLRefs(figureID, value))+`"`)
			}
			out.WriteString("<" + name + strings.Join(attrs, "") + ">")
			stack = append(stack, name)
			for _, text := range labelled {
				bindFact(text, elementClaim)
			}
			if textual := name == "text" || name == "title" || name == "desc"; textual && !inText {
				inText = true
				textDepth = depth
				claim = elementClaim
				runText.Reset()
			}
		case xml.EndElement:
			name := strings.ToLower(element.Name.Local)
			if inText && depth == textDepth {
				flushText()
			}
			depth--
			if len(stack) == 0 || stack[len(stack)-1] != name {
				continue
			}
			stack = stack[:len(stack)-1]
			if name == "svg" && len(stack) == 0 && wrapper {
				// Never emit the skipped wrapper's end tag: the compiler closes the
				// real <svg data-dr-art> after the measured hit plates.
				wrapper = false
				continue
			}
			out.WriteString("</" + name + ">")
		case xml.CharData:
			raw := string(element)
			if inText {
				runText.WriteString(raw)
			} else if trimmed := strings.TrimSpace(raw); trimmed != "" {
				// Text outside a text container is still authored wording; SVG never
				// renders it, so it may not carry an unbound number either.
				bindFact(trimmed, "")
			}
			out.WriteString(html.EscapeString(raw))
		case xml.Comment, xml.ProcInst, xml.Directive:
			// Comments and processing instructions never reach a delivery.
		}
	}
	return out.String(), scoped, facts, issues
}

// --- scoped CSS: strict allowlist grammar ---------------------------------

// artCSSAllowedProperties is the closed list of SVG presentation properties a
// scoped Art rule may set. Type size (font-size), layout (display, visibility,
// position, transform), content, painting effects (filter, clip-path), and every
// resource-loading property stay outside the contract, so scoped CSS can never
// shrink text below the reading minimum, hide a mark, or move it.
var artCSSAllowedProperties = map[string]bool{
	"fill": true, "fill-opacity": true, "fill-rule": true,
	"stroke": true, "stroke-width": true, "stroke-opacity": true,
	"stroke-dasharray": true, "stroke-dashoffset": true,
	"stroke-linecap": true, "stroke-linejoin": true,
	"opacity": true, "font-weight": true, "font-style": true,
	"letter-spacing": true, "text-anchor": true, "dominant-baseline": true,
	"paint-order": true, "rx": true, "ry": true,
}

// artCSSColorKeywords is the closed keyword set of a color declaration.
var artCSSColorKeywords = map[string]bool{
	"none": true, "currentcolor": true, "transparent": true,
}

// artCSSKeywords is the closed keyword set of the non-color declarations.
var artCSSKeywords = map[string]bool{
	"none": true, "normal": true, "italic": true, "bold": true,
	"nonzero": true, "evenodd": true,
	"butt": true, "round": true, "square": true, "miter": true, "bevel": true,
	"start": true, "middle": true, "end": true,
	"auto": true, "alphabetic": true, "central": true, "hanging": true,
	"text-before-edge": true, "text-after-edge": true, "ideographic": true, "mathematical": true,
	"fill": true, "stroke": true, "markers": true,
}

// artCSSVariables is the closed set of design tokens a value may read. A host
// may not invent a token, and no token can carry a url() or a function.
var artCSSVariables = map[string]bool{
	"--paper": true, "--surface": true, "--ink": true, "--muted": true,
	"--accent": true, "--accent-soft": true, "--rule": true,
}

// artCSSFunctions is the closed set of value functions. Every one of them takes
// numeric arguments only; url(), image-set(), expression(), attr(), env(), and
// every other function are rejected with ART_UNSAFE_CSS.
var artCSSFunctions = map[string]bool{
	"var": true, "rgb": true, "rgba": true, "hsl": true, "hsla": true,
}

// artCSSBannedRunes can break out of a declaration block or a <style> element,
// escape the grammar, or evaluate code. None of them may appear in a selector or
// a declaration value.
const artCSSBannedRunes = "{}<>;\\@!|/*~+"

// artSelectorTags is the closed tag vocabulary a scoped selector may name.
var artSelectorTags = map[string]bool{
	"g": true, "rect": true, "circle": true, "ellipse": true, "line": true,
	"polyline": true, "polygon": true, "path": true, "text": true, "tspan": true,
	"defs": true, "lineargradient": true, "radialgradient": true, "stop": true,
	"clippath": true, "marker": true, "title": true, "desc": true,
}

// artSelectorPseudoClasses is the closed pseudo-class vocabulary: interaction
// affordances only. :has, :is, :where, :not, :root, and every structural pseudo
// class are rejected.
var artSelectorPseudoClasses = []string{"hover", "focus-visible", "focus", "active"}

// sanitizeArtCSS scopes every rule to the figure container, validates the
// selector against the strict allowlist grammar, and validates every declaration
// against the strict property and value allowlists. Nothing is silently dropped:
// an unsupported construct is a structured ART_UNSAFE_CSS rejection.
func sanitizeArtCSS(figureID string, rules []ArtRule) ([]string, []Issue) {
	issues := make([]Issue, 0)
	out := make([]string, 0, len(rules))
	for _, rule := range rules {
		declarations := strings.TrimSpace(rule.Declarations)
		if declarations == "" {
			continue
		}
		selector, ok := artScopedSelector(figureID, rule.Selector)
		if !ok {
			issues = append(issues, Issue{Code: CodeArtUnsafeCSS, Figure: figureID, Mark: rule.Selector,
				Detail: fmt.Sprintf("art %q scopes the selector %q outside the allowed figure-scoped grammar", figureID, rule.Selector),
				Hint:   "Start every selector with #<figure-id> and follow it only with descendant spaces, SVG tag names, .class, [data-…], or :hover/:focus/:focus-visible/:active."})
			continue
		}
		properties, bad, detail := artCSSDeclarations(declarations)
		if bad {
			issues = append(issues, Issue{Code: CodeArtUnsafeCSS, Figure: figureID, Mark: rule.Selector,
				Detail: fmt.Sprintf("art %q declares %s", figureID, detail),
				Hint:   "Scoped Art CSS sets only the documented SVG presentation properties with plain colors, numbers, keywords, or a documented var(--token)."})
			continue
		}
		out = append(out, selector+"{"+strings.Join(properties, ";")+"}")
	}
	return out, issues
}

// artCSSDeclarations validates one declaration block and returns its canonical
// `property:value` pairs.
func artCSSDeclarations(declarations string) ([]string, bool, string) {
	properties := make([]string, 0, 4)
	for _, raw := range strings.Split(declarations, ";") {
		declaration := strings.TrimSpace(raw)
		if declaration == "" {
			continue
		}
		colon := strings.IndexByte(declaration, ':')
		if colon <= 0 {
			return nil, true, fmt.Sprintf("the malformed declaration %q", declaration)
		}
		property := strings.ToLower(strings.TrimSpace(declaration[:colon]))
		value := strings.TrimSpace(declaration[colon+1:])
		if property == "" || value == "" || strings.ContainsAny(property, artCSSBannedRunes) {
			return nil, true, fmt.Sprintf("the malformed declaration %q", declaration)
		}
		if !artCSSAllowedProperties[property] {
			return nil, true, fmt.Sprintf("the property %q, which is outside the Art styling allowlist", property)
		}
		if reason, unsafe := artCSSUnsafeValue(property, value); unsafe {
			return nil, true, fmt.Sprintf("the value %q for %q (%s)", value, property, reason)
		}
		properties = append(properties, property+":"+value)
	}
	if len(properties) == 0 {
		return nil, true, "no declaration at all"
	}
	return properties, false, ""
}

// artCSSUnsafeValue reports why a declaration value is outside the allowlist.
func artCSSUnsafeValue(property, value string) (string, bool) {
	lower := strings.ToLower(value)
	depth := 0
	for _, r := range value {
		switch {
		case r < 0x20 || r == 0x7f:
			return "a control character", true
		case strings.ContainsRune(artCSSBannedRunes, r):
			return fmt.Sprintf("the character %q", r), true
		case r == '(':
			depth++
		case r == ')':
			depth--
			if depth < 0 {
				return "an unbalanced parenthesis", true
			}
		case r == ',' && depth == 0:
			return "a top-level comma list", true
		}
	}
	if depth != 0 {
		return "an unbalanced parenthesis", true
	}
	if !artCSSFunctionsAllowed(lower) {
		return "a value function outside var()/rgb()/rgba()/hsl()/hsla()", true
	}
	if artCSSIsVar(lower) {
		if artCSSKnownVar(lower) {
			return "", false
		}
		return "an undeclared design token", true
	}
	switch property {
	case "fill", "stroke":
		return "a value that is not a hex color, keyword, or numeric rgb()/hsl()", !artCSSColorValue(lower)
	case "fill-rule":
		return "a value that is not nonzero/evenodd", !artCSSOneOf(lower, "nonzero", "evenodd")
	case "stroke-linecap":
		return "a value that is not butt/round/square", !artCSSOneOf(lower, "butt", "round", "square")
	case "stroke-linejoin":
		return "a value that is not miter/round/bevel", !artCSSOneOf(lower, "miter", "round", "bevel")
	case "font-weight":
		return "a value that is not normal/bold/100–900", !artCSSFontWeight(lower)
	case "font-style":
		return "a value that is not normal/italic", !artCSSOneOf(lower, "normal", "italic")
	case "text-anchor":
		return "a value that is not start/middle/end", !artCSSOneOf(lower, "start", "middle", "end")
	case "dominant-baseline":
		return "a value outside the dominant-baseline keywords", !artCSSOneOf(lower, "auto", "alphabetic", "middle", "central", "hanging",
			"text-before-edge", "text-after-edge", "ideographic", "mathematical")
	case "paint-order":
		return "a value outside the paint-order keywords", !artCSSKeywordList(lower)
	case "stroke-dasharray":
		if lower == "none" {
			return "", false
		}
		return "a dash list that is not plain numbers", !artCSSNumericList(lower)
	case "letter-spacing":
		if lower == "normal" {
			return "", false
		}
		if !artCSSNumericValue(lower) || artNegativeLength(lower) {
			return "a negative or invalid letter-spacing", true
		}
		return "", false
	default:
		return "a value that is not a plain number, percentage, or px length", !artCSSNumericValue(lower)
	}
}

// artValidAbsoluteFontSize accepts only positive plain numbers or px lengths so
// relative units (% / em / rem) cannot shrink text below the 12px floor.
func artValidAbsoluteFontSize(raw string) bool {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	trimmed = strings.TrimSuffix(trimmed, "px")
	trimmed = strings.TrimSpace(trimmed)
	if trimmed == "" || strings.HasPrefix(trimmed, "-") {
		return false
	}
	parsed, err := strconv.ParseFloat(trimmed, 64)
	return err == nil && !math.IsNaN(parsed) && !math.IsInf(parsed, 0) && parsed > 0
}

// artValidNonNegativeLength accepts only non-negative plain numbers or px
// lengths (never functions like calc(), relative units, or negative values).
func artValidNonNegativeLength(raw string) bool {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	trimmed = strings.TrimSuffix(trimmed, "px")
	trimmed = strings.TrimSpace(trimmed)
	if trimmed == "" || strings.HasPrefix(trimmed, "-") || strings.ContainsAny(trimmed, "()") {
		return false
	}
	parsed, err := strconv.ParseFloat(trimmed, 64)
	return err == nil && !math.IsNaN(parsed) && !math.IsInf(parsed, 0) && parsed >= 0
}

// artNegativeLength reports a leading negative sign on a length/spacing value.
func artNegativeLength(raw string) bool {
	return strings.HasPrefix(strings.TrimSpace(raw), "-")
}

// artCSSFunctionsAllowed proves every function call in the value is allowlisted.
func artCSSFunctionsAllowed(lower string) bool {
	for position := 0; position < len(lower); position++ {
		if lower[position] != '(' {
			continue
		}
		start := position
		for start > 0 && artCSSIdentRune(lower[start-1]) {
			start--
		}
		name := lower[start:position]
		if name == "" || !artCSSFunctions[name] {
			return false
		}
	}
	return true
}

func artCSSIdentRune(r byte) bool {
	return r == '-' || r == '_' || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')
}

// artCSSIsVar reports whether the whole value is one var(--token) reference.
func artCSSIsVar(value string) bool {
	return strings.HasPrefix(value, "var(") && strings.HasSuffix(value, ")") && strings.Count(value, "(") == 1
}

func artCSSKnownVar(value string) bool {
	inner := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(value, "var("), ")"))
	return artCSSVariables[inner]
}

func artCSSOneOf(value string, allowed ...string) bool {
	for _, candidate := range allowed {
		if value == candidate {
			return true
		}
	}
	return false
}

// artCSSColorValue validates a fill/stroke value: a hex color, a documented
// keyword, or a numeric-only rgb()/hsl() call.
func artCSSColorValue(value string) bool {
	if strings.HasPrefix(value, "#") {
		digits := value[1:]
		if len(digits) != 3 && len(digits) != 4 && len(digits) != 6 && len(digits) != 8 {
			return false
		}
		for _, r := range digits {
			if !artCSSHexRune(r) {
				return false
			}
		}
		return true
	}
	if artCSSColorKeywords[value] {
		return true
	}
	return artCSSNumericFunction(value)
}

// artCSSNumericFunction validates a numeric-only rgb()/rgba()/hsl()/hsla() call.
func artCSSNumericFunction(value string) bool {
	for _, name := range []string{"rgb", "rgba", "hsl", "hsla"} {
		prefix := name + "("
		if !strings.HasPrefix(value, prefix) || !strings.HasSuffix(value, ")") {
			continue
		}
		inner := strings.TrimSpace(value[len(prefix) : len(value)-1])
		if inner == "" || strings.ContainsAny(inner, "()") {
			return false
		}
		arguments := strings.FieldsFunc(inner, func(r rune) bool {
			return r == ',' || r == ' ' || r == '/' || r == '\t'
		})
		if len(arguments) == 0 {
			return false
		}
		for _, argument := range arguments {
			if !artCSSNumericToken(argument) {
				return false
			}
		}
		return true
	}
	return false
}

// artCSSNumericValue validates a single numeric length, percentage, or number.
func artCSSNumericValue(value string) bool { return artCSSNumericToken(value) }

func artCSSNumericList(value string) bool {
	tokens := strings.FieldsFunc(value, func(r rune) bool {
		return r == ' ' || r == ',' || r == '\t'
	})
	if len(tokens) == 0 {
		return false
	}
	for _, token := range tokens {
		if !artCSSNumericToken(token) {
			return false
		}
	}
	return true
}

// artCSSNumericToken validates one number with an optional %/px/deg unit.
func artCSSNumericToken(token string) bool {
	value := token
	for _, unit := range []string{"px", "%", "deg"} {
		value = strings.TrimSuffix(value, unit)
	}
	if value == "" {
		return false
	}
	digits := 0
	dot := false
	for index, r := range value {
		switch {
		case r >= '0' && r <= '9':
			digits++
		case r == '.':
			if dot || index == 0 || index == len(value)-1 {
				return false
			}
			dot = true
		case r == '-' && index == 0:
		default:
			return false
		}
	}
	return digits > 0
}

func artCSSFontWeight(value string) bool {
	if value == "normal" || value == "bold" {
		return true
	}
	return len(value) == 3 && value[0] >= '1' && value[0] <= '9' && value[1:] == "00"
}

func artCSSKeywordList(value string) bool {
	tokens := strings.Fields(value)
	if len(tokens) == 0 {
		return false
	}
	for _, token := range tokens {
		if !artCSSKeywords[token] {
			return false
		}
	}
	return true
}

func artCSSHexRune(r rune) bool {
	return (r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')
}

// artScopedSelector scopes one authored selector to the figure container and
// validates it against the strict allowlist grammar.
func artScopedSelector(figureID, raw string) (string, bool) {
	selector := strings.TrimSpace(raw)
	if selector == "" || strings.ContainsAny(selector, artCSSBannedRunes) {
		return "", false
	}
	for _, r := range selector {
		if r < 0x20 || r == 0x7f {
			return "", false
		}
	}
	switch selector[0] {
	case '#':
		if !strings.HasPrefix(selector, "#"+figureID) || !artSelectorTailOK(figureID, selector) {
			return "", false
		}
		return selector, true
	case '.', '[':
		if consumed, ok := scanArtSimples(selector); !ok || consumed != len(selector) {
			return "", false
		}
		return "#" + figureID + " " + selector, true
	}
	return "", false
}

// artSelectorTailOK validates everything after `#<figure-id>`: zero or more
// simple selectors attached to the figure element, then descendant compounds
// only. `~`, `+`, `>`, `*`, `,`, `:has`, and `#<figure-id>other` never parse.
func artSelectorTailOK(figureID, selector string) bool {
	rest := selector[len("#"+figureID):]
	if rest == "" {
		return true
	}
	parts := strings.Split(rest, " ")
	if parts[0] != "" {
		if consumed, ok := scanArtSimples(parts[0]); !ok || consumed != len(parts[0]) {
			return false
		}
	}
	for _, part := range parts[1:] {
		if part == "" {
			return false
		}
		if consumed, ok := scanArtCompound(part); !ok || consumed != len(part) {
			return false
		}
	}
	return true
}

// scanArtCompound validates one descendant compound: an optional allowlisted SVG
// tag name followed by zero or more simple selectors, or simple selectors alone.
func scanArtCompound(part string) (int, bool) {
	position := scanArtTagName(part)
	consumed, ok := scanArtSimples(part[position:])
	position += consumed
	if position == 0 || !ok {
		return position, false
	}
	return position, true
}

// scanArtSimples validates a run of `.class`, `[data-…]`, and allowlisted
// pseudo-classes, returning the consumed length.
func scanArtSimples(part string) (int, bool) {
	position := 0
	for position < len(part) {
		switch part[position] {
		case '.':
			next := scanArtIdent(part, position+1)
			if next < 0 {
				return position, false
			}
			position = next
		case '[':
			next := scanArtAttribute(part, position)
			if next < 0 {
				return position, false
			}
			position = next
		case ':':
			next := scanArtPseudo(part, position)
			if next < 0 {
				return position, false
			}
			position = next
		default:
			return position, true
		}
	}
	return position, true
}

func scanArtTagName(part string) int {
	end := 0
	for end < len(part) && ((part[end] >= 'a' && part[end] <= 'z') || (part[end] >= 'A' && part[end] <= 'Z')) {
		end++
	}
	if end == 0 || !artSelectorTags[strings.ToLower(part[:end])] {
		return 0
	}
	return end
}

func scanArtIdent(part string, start int) int {
	if start >= len(part) {
		return -1
	}
	head := part[start]
	if !(head == '_' || (head >= 'a' && head <= 'z') || (head >= 'A' && head <= 'Z')) {
		return -1
	}
	for start < len(part) {
		r := part[start]
		if r == '_' || r == '-' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			start++
			continue
		}
		break
	}
	return start
}

// scanArtAttribute validates `[data-name]`, `[data-name=value]`, and
// `[data-name="value"]`.
func scanArtAttribute(part string, start int) int {
	if !strings.HasPrefix(part[start:], "[data-") {
		return -1
	}
	position := start + len("[data-")
	nameStart := position
	for position < len(part) && artCSSIdentRune(part[position]) {
		position++
	}
	if position == nameStart {
		return -1
	}
	if position < len(part) && part[position] == ']' {
		return position + 1
	}
	if position >= len(part) || part[position] != '=' {
		return -1
	}
	position++
	if position < len(part) && (part[position] == '"' || part[position] == '\'') {
		quote := part[position]
		position++
		valueStart := position
		for position < len(part) && part[position] != quote {
			if !artSelectorValueRune(part[position]) {
				return -1
			}
			position++
		}
		if position == valueStart || position >= len(part) {
			return -1
		}
		position++
	} else {
		valueStart := position
		for position < len(part) && artSelectorValueRune(part[position]) {
			position++
		}
		if position == valueStart {
			return -1
		}
	}
	if position < len(part) && part[position] == ']' {
		return position + 1
	}
	return -1
}

func artSelectorValueRune(r byte) bool {
	return r == '_' || r == '-' || r == '.' || (r >= 'a' && r <= 'z') ||
		(r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
}

func scanArtPseudo(part string, start int) int {
	rest := part[start+1:]
	for _, name := range artSelectorPseudoClasses {
		if strings.HasPrefix(rest, name) {
			return start + 1 + len(name)
		}
	}
	return -1
}

// VerifyArtStylesheet re-validates one delivered `<style>` block against exactly
// the selector and declaration allowlists the compiler enforces, including the
// canonical serialization it emits. `deepread verify` therefore re-proves the
// shipped stylesheet instead of trusting the authored record.
func VerifyArtStylesheet(figureID, css string) []Issue {
	rules, ok := parseArtStylesheet(css)
	if !ok {
		return []Issue{{Code: CodeArtUnsafeCSS, Figure: figureID,
			Detail: fmt.Sprintf("art %q ships a stylesheet that is not a sequence of scoped rules", figureID),
			Hint:   "Re-export the delivery; a scoped Art stylesheet is generated by Go, never hand-edited."}}
	}
	scoped, issues := sanitizeArtCSS(figureID, rules)
	if len(issues) > 0 {
		return issues
	}
	if strings.Join(scoped, "") != strings.TrimSpace(css) {
		return []Issue{{Code: CodeArtUnsafeCSS, Figure: figureID,
			Detail: fmt.Sprintf("art %q ships a stylesheet the compiler did not emit (%q)", figureID, strings.TrimSpace(css)),
			Hint:   "Re-export the delivery; a tampered stylesheet is rejected at the release gate."}}
	}
	return nil
}

// parseArtStylesheet splits a delivered `selector{declarations}` stylesheet back
// into rules so it can be re-validated.
func parseArtStylesheet(css string) ([]ArtRule, bool) {
	rules := make([]ArtRule, 0, 2)
	rest := strings.TrimSpace(css)
	for rest != "" {
		open := strings.IndexByte(rest, '{')
		closeAt := strings.IndexByte(rest, '}')
		if open <= 0 || closeAt < open {
			return nil, false
		}
		selector := strings.TrimSpace(rest[:open])
		declarations := strings.TrimSpace(rest[open+1 : closeAt])
		if selector == "" || declarations == "" {
			return nil, false
		}
		rules = append(rules, ArtRule{Selector: selector, Declarations: declarations})
		rest = strings.TrimSpace(rest[closeAt+1:])
	}
	return rules, len(rules) > 0
}

// artScalingTransform reports whether a transform could resize the drawing, and
// with it the effective type size the measured gate reasons about.
func artScalingTransform(transform string) bool {
	lower := strings.ToLower(transform)
	return strings.Contains(lower, "scale(") || strings.Contains(lower, "matrix(")
}

// artNamespaceID prefixes one authored id with the figure id.
func artNamespaceID(figureID, id string) string {
	return figureID + "-" + sanitizeArtID(id)
}

// artURLRefRE matches one same-document url(#fragment) reference.
var artURLRefRE = regexp.MustCompile(`(?i)url\(\s*#([A-Za-z0-9_:.-]+)\s*\)`)

// artNamespaceURLRefs rewrites every same-document url(#…) reference to the
// figure-namespaced id the sanitizer emitted, so a fragment reference keeps
// working while never resolving to a book DOM id.
func artNamespaceURLRefs(figureID, value string) string {
	if !strings.Contains(strings.ToLower(value), "url(") {
		return value
	}
	return artURLRefRE.ReplaceAllStringFunc(value, func(match string) string {
		parts := artURLRefRE.FindStringSubmatch(match)
		if len(parts) != 2 {
			return match
		}
		return "url(#" + artNamespaceID(figureID, parts[1]) + ")"
	})
}

// HasFactualNumeral reports whether a text run states a number: an ASCII digit,
// any Unicode decimal digit (４２％ or an Arabic-Indic digit), or a CJK numeral
// phrase such as 五十, 四成, 三倍, 两亿, or 百分之一. The Art gate and the release
// gate both use it, so a number in any script needs a live claim binding.
func HasFactualNumeral(text string) bool {
	for _, r := range text {
		if unicode.IsDigit(r) {
			return true
		}
	}
	runes := []rune(text)
	for index := 0; index < len(runes); index++ {
		if !artCJNumeralRune(runes[index]) {
			continue
		}
		start := index
		for index < len(runes) && artCJNumeralRune(runes[index]) {
			index++
		}
		if artCJNumeralPhrase(runes, start, runes[start:index]) {
			return true
		}
		index--
	}
	return false
}

// artCJNumeralRune reports whether r is a CJK numeral (including 两/兩/几/幾).
func artCJNumeralRune(r rune) bool {
	return strings.ContainsRune("零〇一二三四五六七八九十百千万亿兩两幾几俩", r)
}

// artCJNumeralPhrase decides whether one numeral run states a quantity. A run of
// two or more numerals is a number (五十, 两亿, 一百); a single numeral only counts
// when a quantifier follows it (四成, 三倍, 百分之), so an ordinal such as 第一层 or
// a bare 一 in ordinary wording is not treated as a fact.
func artCJNumeralPhrase(runes []rune, start int, run []rune) bool {
	if len(run) >= 2 {
		return true
	}
	next := start + len(run)
	if next < len(runes) {
		return strings.ContainsRune("成倍分个次年月日人元条项位名户家期届岁种套批％%", runes[next])
	}
	return false
}

// sanitizeArtID reduces an authored id to a CSS-safe token.
func sanitizeArtID(id string) string {
	var out strings.Builder
	for index, r := range strings.TrimSpace(id) {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r == '_', r == '-':
			out.WriteRune(r)
		case r >= '0' && r <= '9':
			if index == 0 {
				out.WriteString("art-")
			}
			out.WriteRune(r)
		}
	}
	if out.Len() == 0 {
		return "art"
	}
	return out.String()
}
