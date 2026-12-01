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
	"strings"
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
	"data-dr-strategy": true, "aria-label": true, "role": true, "tabindex": true,
	"vector-effect": true, "marker-end": true, "clip-path": true,
	"offset": true, "stop-color": true, "stop-opacity": true,
	"gradientunits": true, "markerwidth": true, "markerheight": true,
	"refx": true, "refy": true, "orient": true, "viewbox": true,
}

// artForbiddenAttributeValue rejects an attribute value that could load or run
// anything.
func artForbiddenAttributeValue(value string) (string, bool) {
	lower := strings.ToLower(value)
	for _, needle := range []string{"url(", "javascript:", "@import", "expression(", "data:text/html", "vbscript:"} {
		if strings.Contains(lower, needle) {
			return needle, true
		}
	}
	if strings.Contains(lower, "://") {
		return "://", true
	}
	// A same-document fragment reference (url(#dr-arrow)) never leaves the
	// delivery, so it is the one allowed url() form.
	for rest := lower; ; {
		at := strings.Index(rest, "url(")
		if at < 0 {
			return "", false
		}
		rest = strings.TrimSpace(rest[at+len("url("):])
		if !strings.HasPrefix(rest, "#") {
			return "url(", true
		}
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
	out.WriteString(artHitTargets(body, width))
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

// artHitTargets emits one measured 44px hit plate per factual text run, so a
// bound fact is a real pointer target instead of a 14px word. The plates carry
// the same claim binding as the text they cover.
func artHitTargets(body string, canvasWidth float64) string {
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
			plateWidth, plateHeight := math.Max(44, width+8), 44.0
			if x+plateWidth > canvasWidth {
				plateWidth = math.Max(44, canvasWidth-x)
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
		out     strings.Builder
		stack   []string
		inText  bool
		runText strings.Builder
		claim   string
	)
	facts := make([]ArtTextBinding, 0, 4)
	flushText := func() {
		if !inText {
			return
		}
		current := strings.Join(strings.Fields(runText.String()), " ")
		if strings.TrimSpace(current) != "" {
			declared := bindingsByText[current]
			if hasDigit(current) || claim != "" || strings.TrimSpace(declared) != "" {
				bound := claim
				if bound == "" {
					bound = declared
				}
				if bound == "" {
					add(CodeArtUnboundFact, current, "",
						fmt.Sprintf("art %q prints the factual text %q without a claim binding", id, current),
						"Attach data-claim=\"<claim-id>\" to the text element, or declare it in textBindings, so the number stays reviewed.")
				}
				facts = append(facts, ArtTextBinding{Text: current, ClaimID: bound})
			}
		}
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
			name := strings.ToLower(element.Name.Local)
			if name == "svg" && len(stack) == 0 {
				stack = append(stack, name)
				continue // the wrapper; the compiler emits the real one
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
				if key == "data-claim" {
					elementClaim = strings.TrimSpace(attr.Value)
				}
				attrs = append(attrs, ` `+key+`="`+html.EscapeString(attr.Value)+`"`)
			}
			out.WriteString("<" + name + strings.Join(attrs, "") + ">")
			stack = append(stack, name)
			if name == "text" {
				inText = true
				claim = elementClaim
				runText.Reset()
			}
		case xml.EndElement:
			name := strings.ToLower(element.Name.Local)
			if len(stack) == 0 {
				continue
			}
			if name == "text" {
				flushText()
			}
			if len(stack) > 0 && stack[len(stack)-1] == name {
				out.WriteString("</" + name + ">")
				stack = stack[:len(stack)-1]
			}
		case xml.CharData:
			if inText {
				runText.Write([]byte(element))
			}
			out.WriteString(html.EscapeString(string(element)))
		case xml.Comment, xml.ProcInst, xml.Directive:
			// Comments and processing instructions never reach a delivery.
		}
	}
	return out.String(), scoped, facts, issues
}

// sanitizeArtCSS scopes every rule to the figure container and rejects any
// construct that could load a resource or run code.
func sanitizeArtCSS(figureID string, rules []ArtRule) ([]string, []Issue) {
	issues := make([]Issue, 0)
	out := make([]string, 0, len(rules))
	for _, rule := range rules {
		declarations := strings.TrimSpace(rule.Declarations)
		if declarations == "" {
			continue
		}
		lower := strings.ToLower(declarations)
		rejected := ""
		for _, needle := range []string{"url(", "@import", "expression(", "behavior:", "-moz-binding", "javascript:", "content:"} {
			if strings.Contains(lower, needle) {
				rejected = needle
				break
			}
		}
		if rejected != "" {
			issues = append(issues, Issue{Code: CodeArtUnsafeCSS, Figure: figureID, Mark: rule.Selector,
				Detail: fmt.Sprintf("art %q scopes a rule that uses %q", figureID, rejected),
				Hint:   "A custom graphic styles itself with plain declarations; it never loads, imports, or evaluates anything."})
			continue
		}
		selectors := make([]string, 0, 2)
		bad := false
		for _, part := range strings.Split(rule.Selector, ",") {
			selector := strings.TrimSpace(part)
			if selector == "" {
				bad = true
				break
			}
			switch {
			case strings.HasPrefix(selector, "#"):
				if !strings.HasPrefix(selector, "#"+figureID) {
					bad = true
					continue
				}
			case strings.HasPrefix(selector, "."), strings.HasPrefix(selector, "["):
				selector = "#" + figureID + " " + selector
			default:
				bad = true
			}
			if bad {
				break
			}
			if strings.ContainsAny(selector, "{}<>;") {
				bad = true
				break
			}
			selectors = append(selectors, selector)
		}
		if bad || len(selectors) == 0 {
			issues = append(issues, Issue{Code: CodeArtUnsafeCSS, Figure: figureID, Mark: rule.Selector,
				Detail: fmt.Sprintf("art %q scopes the selector %q outside its own figure container", figureID, rule.Selector),
				Hint:   "Every rule starts with the figure id or a class; CSS never leaks into the rest of the delivery."})
			continue
		}
		properties := make([]string, 0, 4)
		valid := true
		for _, declaration := range strings.Split(declarations, ";") {
			declaration = strings.TrimSpace(declaration)
			if declaration == "" {
				continue
			}
			colon := strings.IndexByte(declaration, ':')
			if colon <= 0 {
				valid = false
				break
			}
			property := strings.ToLower(strings.TrimSpace(declaration[:colon]))
			value := strings.TrimSpace(declaration[colon+1:])
			if property == "" || value == "" || strings.ContainsAny(property, "{}<>") {
				valid = false
				break
			}
			properties = append(properties, property+":"+value)
		}
		if !valid {
			issues = append(issues, Issue{Code: CodeArtUnsafeCSS, Figure: figureID, Mark: rule.Selector,
				Detail: fmt.Sprintf("art %q declares a malformed CSS rule %q", figureID, rule.Declarations),
				Hint:   "Write plain `property: value` declarations so the scoped stylesheet stays auditable."})
			continue
		}
		out = append(out, strings.Join(selectors, ",")+"{"+strings.Join(properties, ";")+"}")
	}
	return out, issues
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
