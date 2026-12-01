package review

// Declarative graphics wiring (ADR 0008 §1, §5, §9, §10).
//
// A reviewed chapter may carry Plot, Diagram, AnnotatedImage, and faithful metric
// table declarations. They live in the Reviewed Reading Record, pull their units,
// periods, geographies, definitions, and denominators from the bound claims, and
// compile in 100% pure Go into the rich reader plus a pure v3 fallback. Nothing
// here measures text in a browser or imports a host layout engine.

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"deepread/internal/viz"
)

// Graphic kinds.
const (
	GraphicPlot           = "plot"
	GraphicDiagram        = "diagram"
	GraphicAnnotatedImage = "annotated_image"
	GraphicMetricTables   = "metric_tables"
	// GraphicArt is the sanitized scoped custom graphic primitive (ADR 0008 S6;
	// #38). It ships only after the inert-subset sanitizer, the claim binding of
	// every factual text run, and the measured geometry gate all pass.
	GraphicArt = "art"
)

// Graphic is one declared editorial graphic of a reviewed chapter.
type Graphic struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Title    string `json:"title,omitempty"`
	TitleID  string `json:"titleId,omitempty"`
	Subtitle string `json:"subtitle,omitempty"`
	Note     string `json:"note,omitempty"`
	Source   string `json:"source,omitempty"`
	// Requires lists the claims whose mandatory qualification must be displayed
	// beside this figure on the default reading path (ADR 0008 §8).
	Requires []string            `json:"requires,omitempty"`
	Plot     *viz.Plot           `json:"plot,omitempty"`
	Diagram  *viz.Diagram        `json:"diagram,omitempty"`
	Image    *viz.AnnotatedImage `json:"image,omitempty"`
	Art      *viz.Art            `json:"art,omitempty"`
	Tables   []viz.TableSpec     `json:"tables,omitempty"`
}

// GraphicModuleName is the v3 statement name the fallback compiles into.
func GraphicModuleName(id string) string {
	name := sanitizeIdentifier(id)
	if name == "" {
		name = "graphic"
	}
	return "graphic_" + name
}

// GraphicByID returns the declared graphic with the given id.
func (r Record) GraphicByID(id string) (Graphic, bool) {
	for _, graphic := range r.Graphics {
		if graphic.ID == strings.TrimSpace(id) {
			return graphic, true
		}
	}
	return Graphic{}, false
}

// GraphicBindings exposes the reviewed claim meanings a graphic may pull from.
// It is the only bridge between the record layer and the graphics layer, so viz
// never imports review.
func GraphicBindings(record Record) viz.Bindings {
	bindings := make(viz.Bindings, len(record.Claims))
	for _, claim := range record.Claims {
		binding := viz.Binding{
			ClaimID:        claim.ID,
			Kind:           claim.Kind,
			Unit:           claim.Meaning.Unit,
			Geography:      claim.Meaning.Geography,
			GeographyLevel: claim.Meaning.GeographyLevel,
			Period:         claim.Meaning.Period,
			Definition:     claim.Meaning.Definition,
			Denominator:    claim.Meaning.Denominator,
			Baseline:       claim.Meaning.Baseline,
			Requires:       append([]string(nil), claim.Requires...),
		}
		if claim.Meaning.Value != nil {
			binding.Amount = claim.Meaning.Value.Amount
			if strings.TrimSpace(binding.Unit) == "" {
				binding.Unit = claim.Meaning.Value.Unit
			}
		}
		bindings[claim.ID] = binding
	}
	return bindings
}

// VizLabels returns the localized figure vocabulary for lang.
func VizLabels(lang string) viz.Labels {
	return viz.Labels{
		Unreported: Label(lang, "unreported"),
		Unit:       Label(lang, "unit"),
		Period:     Label(lang, "period"),
		Geography:  Label(lang, "geography"),
		Definition: Label(lang, "definition"),
		Reported:   Label(lang, "reported"),
		Computed:   Label(lang, "computed"),
		Assumption: Label(lang, "assumption"),
		Source:     Label(lang, "source"),
		Legend:     Label(lang, "legend"),
		Table:      Label(lang, "table"),
		Series:     Label(lang, "series"),
		Value:      Label(lang, "value"),
		Category:   Label(lang, "category"),
		Note:       Label(lang, "caption"),
		Comparison: Label(lang, "comparison"),
		Nodes:      Label(lang, "nodes"),
		Edges:      Label(lang, "edges"),
		From:       Label(lang, "from"),
		To:         Label(lang, "to"),
		EdgeLabel:  Label(lang, "edge"),
		NodeLabel:  Label(lang, "node"),
		Feedback:   Label(lang, "feedback"),
		Hotspot:    Label(lang, "hotspot"),
		Evidence:   Label(lang, "evidence"),
		Figure:     Label(lang, "figure"),
		EdgeKinds: map[string]string{
			"sequence":     Label(lang, "sequence"),
			"causal":       Label(lang, "causal"),
			"feedback":     Label(lang, "feedback"),
			"composition":  Label(lang, "composition"),
			"contrast":     Label(lang, "contrast"),
			"before_after": Label(lang, "before_after"),
			"flow":         Label(lang, "flow"),
		},
	}
}

// GraphicFigure compiles one declared graphic into its rendered figure. The
// resolveImage callback rewrites a chapter-relative asset path for the delivery
// (inline data URI or external asset); it may be nil for a pure validation pass.
func GraphicFigure(record Record, graphic Graphic, lang string, resolveImage func(string) (string, error)) (viz.Figure, error) {
	labels := VizLabels(lang)
	bindings := GraphicBindings(record)
	title := graphicTitle(record, graphic, lang)
	figure := viz.Figure{
		ID:       graphic.ID,
		Kind:     graphic.Kind,
		Title:    title,
		Subtitle: graphic.Subtitle,
		Note:     graphic.Note,
		Source:   graphic.Source,
	}
	for _, requiredID := range graphic.Requires {
		required, ok := record.ClaimByID(requiredID)
		if !ok {
			continue
		}
		text := required.Meaning.Subject
		if text == "" {
			text = requiredID
		}
		figure.Requires = append(figure.Requires, Label(lang, "requires")+labelJoiner(lang)+text)
	}
	switch strings.ToLower(strings.TrimSpace(graphic.Kind)) {
	case GraphicPlot:
		compiled, diagnostics := viz.CompilePlot(*graphic.Plot, bindings, viz.CompileOptions{Labels: labels})
		if !diagnostics.Empty() {
			return viz.Figure{}, &graphicError{diagnostics: diagnostics}
		}
		figure.SVG = compiled.SVG
		figure.WideSVG = compiled.WideSVG
		figure.WideWidth = compiled.WideWidth
		figure.Strategy = compiled.Strategy
		figure.IntrinsicWidth = compiled.Width
		figure.Tables = append([]viz.TableSpec{compiled.Table}, graphic.Tables...)
		figure.Legend = compiled.Legend
	case GraphicDiagram:
		compiled, diagnostics := viz.CompileDiagram(*graphic.Diagram, labels, viz.CompileOptions{})
		if !diagnostics.Empty() {
			return viz.Figure{}, &graphicError{diagnostics: diagnostics}
		}
		figure.SVG = compiled.SVG
		figure.WideSVG = compiled.WideSVG
		figure.WideWidth = compiled.WideWidth
		figure.Strategy = compiled.Strategy
		figure.IntrinsicWidth = compiled.Width
		figure.Tables = append([]viz.TableSpec{compiled.Table}, graphic.Tables...)
	case GraphicAnnotatedImage:
		spec := *graphic.Image
		if resolveImage != nil {
			resolved, err := resolveImage(spec.Src)
			if err != nil {
				return viz.Figure{}, err
			}
			spec.Src = resolved
		}
		compiled, diagnostics := viz.CompileAnnotatedImage(spec, labels, viz.CompileOptions{})
		if !diagnostics.Empty() {
			return viz.Figure{}, &graphicError{diagnostics: diagnostics}
		}
		figure.Body = compiled.Body
		figure.Strategy = compiled.Strategy
		figure.Tables = append([]viz.TableSpec{compiled.Table}, graphic.Tables...)
	case GraphicArt:
		compiled, diagnostics := viz.CompileArt(*graphic.Art, bindings, labels, viz.CompileOptions{})
		if !diagnostics.Empty() {
			return viz.Figure{}, &graphicError{diagnostics: diagnostics}
		}
		figure.SVG = compiled.SVG
		figure.Strategy = compiled.Strategy
		figure.IntrinsicWidth = compiled.Width
		figure.Tables = append([]viz.TableSpec{compiled.Table}, graphic.Tables...)
	case GraphicMetricTables:
		figure.Tables = append([]viz.TableSpec(nil), graphic.Tables...)
	default:
		return viz.Figure{}, newError("GRAPHIC_KIND_UNKNOWN", "graphics/"+graphic.ID,
			fmt.Sprintf("graphic kind %q is not one of plot, diagram, annotated_image, metric_tables, art", graphic.Kind),
			"Declare a graphic kind the deterministic compiler understands.")
	}
	return figure, nil
}

// graphicError carries compiled graphics diagnostics into the record error path.
type graphicError struct {
	diagnostics viz.Diagnostics
}

func (e *graphicError) Error() string { return e.diagnostics.Error() }

func graphicTitle(record Record, graphic Graphic, lang string) string {
	if strings.TrimSpace(graphic.TitleID) != "" {
		if expression, ok := record.ExpressionFor(graphic.TitleID); ok {
			if text, ok := expression.Langs[lang]; ok && strings.TrimSpace(text.Text) != "" {
				return text.Text
			}
			for _, text := range expression.Langs {
				if strings.TrimSpace(text.Text) != "" {
					return text.Text
				}
			}
		}
	}
	return graphic.Title
}

// checkGraphics validates every declared graphic against its bound claims and the
// compile-time geometry gate.
func checkGraphics(record Record, lang string, findings *collector) {
	if lang == "" {
		lang = record.PrimaryLang()
	}
	for _, graphic := range record.Graphics {
		path := "graphics/" + strings.TrimSpace(graphic.ID)
		switch strings.ToLower(strings.TrimSpace(graphic.Kind)) {
		case GraphicPlot:
			if graphic.Plot == nil {
				findings.add("GRAPHIC_SPEC_MISSING", path, fmt.Sprintf("graphic %q is a plot but declares no plot spec", graphic.ID),
					"Add the declarative plot spec: scales, series, marks, and annotations.")
				continue
			}
		case GraphicDiagram:
			if graphic.Diagram == nil {
				findings.add("GRAPHIC_SPEC_MISSING", path, fmt.Sprintf("graphic %q is a diagram but declares no diagram spec", graphic.ID),
					"Add nodes, edges, and groups; host coordinates are not accepted.")
				continue
			}
		case GraphicAnnotatedImage:
			if graphic.Image == nil {
				findings.add("GRAPHIC_SPEC_MISSING", path, fmt.Sprintf("graphic %q is an annotated image but declares no image spec", graphic.ID),
					"Add the original raster asset, alt text, and numbered callouts.")
				continue
			}
		case GraphicArt:
			if graphic.Art == nil {
				findings.add("GRAPHIC_SPEC_MISSING", path, fmt.Sprintf("graphic %q is an art figure but declares no art spec", graphic.ID),
					"Add the inert SVG body, scoped CSS rules, and the claim binding of every factual text run.")
				continue
			}
		case GraphicMetricTables:
			if len(graphic.Tables) == 0 {
				findings.add("GRAPHIC_SPEC_MISSING", path, fmt.Sprintf("graphic %q declares no metric table", graphic.ID),
					"Add at least one faithful multi-column metric table.")
				continue
			}
		default:
			findings.add("GRAPHIC_KIND_UNKNOWN", path,
				fmt.Sprintf("graphic kind %q is not one of plot, diagram, annotated_image, metric_tables, art", graphic.Kind),
				"Declare a graphic kind the deterministic compiler understands.")
			continue
		}
		for _, requiredID := range graphic.Requires {
			if _, ok := record.ClaimByID(requiredID); !ok {
				findings.add("GRAPHIC_REQUIRE_UNKNOWN", path+"/requires",
					fmt.Sprintf("graphic %q requires unknown claim %q", graphic.ID, requiredID),
					"Reference a declared claim so its qualification can be displayed beside the figure.")
			}
		}
		for index, table := range graphic.Tables {
			checkMetricTable(table, fmt.Sprintf("%s/tables/%d", path, index), findings)
		}
		if figure, err := GraphicFigure(record, graphic, lang, nil); err != nil {
			if compiled, ok := err.(*graphicError); ok {
				for _, issue := range compiled.diagnostics.Issues {
					hint := issue.Hint
					switch {
					case issue.ClaimID != "" && issue.Mark != "":
						hint = strings.TrimSpace(hint + " (mark " + issue.Mark + ", claim " + issue.ClaimID + ")")
					case issue.ClaimID != "":
						hint = strings.TrimSpace(hint + " (claim " + issue.ClaimID + ")")
					case issue.Mark != "":
						hint = strings.TrimSpace(hint + " (mark " + issue.Mark + ")")
					}
					detail := issue.Detail
					if issue.Label != "" && !strings.Contains(detail, issue.Label) {
						detail = detail + " [" + issue.Label + "]"
					}
					findings.add(issue.Code, path, detail, hint)
				}
				continue
			}
			if structured, ok := err.(*Error); ok {
				findings.items = append(findings.items, structured)
				continue
			}
			findings.add("GRAPHIC_COMPILE_FAILED", path, err.Error(),
				"Repair the graphic declaration; the compiler never guesses geometry.")
			continue
		} else {
			for index, table := range figure.Tables {
				checkMetricTable(table, fmt.Sprintf("%s/compiled-tables/%d", path, index), findings)
			}
		}
	}
}

// checkMetricTable keeps a faithful table faithful: it needs at least three
// columns (a two-column key-value dump is banned by GENERIC_KV_TABLE), labelled
// headers, and at least one row of real metrics.
func checkMetricTable(table viz.TableSpec, path string, findings *collector) {
	if len(table.Columns) < 3 {
		findings.add("METRIC_TABLE_TOO_NARROW", path,
			fmt.Sprintf("table %q has %d column(s); a faithful metric table keeps the subject and at least two explicit metric dimensions", table.ID, len(table.Columns)),
			"Add the value column plus its unit, period, geography, or definition so the table cannot read as a key-value dump.")
	}
	if len(table.Rows) == 0 {
		findings.add("METRIC_TABLE_EMPTY", path, fmt.Sprintf("table %q has no row", table.ID),
			"Add the metrics the original figure reports.")
	}
	for index, column := range table.Columns {
		if strings.TrimSpace(column.Label) == "" {
			findings.add("METRIC_TABLE_COLUMN_UNLABELLED", path,
				fmt.Sprintf("table %q column %d has no header", table.ID, index),
				"Label every column so a screen reader can announce it.")
		}
	}
	for index, row := range table.Rows {
		if len(row.Cells) != len(table.Columns) {
			findings.add("METRIC_TABLE_ROW_MISMATCH", path,
				fmt.Sprintf("table %q row %d has %d cell(s) for %d column(s)", table.ID, index, len(row.Cells), len(table.Columns)),
				"Keep every row aligned with the declared columns.")
		}
	}
}

// graphicsDigestKey renders the graphic declarations for the semantic digest: a
// figure carries facts, so changing one must invalidate the review.
func graphicsDigestKey(graphics []Graphic) []string {
	ordered := append([]Graphic(nil), graphics...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].ID < ordered[j].ID })
	out := make([]string, 0, len(ordered))
	for _, graphic := range ordered {
		raw, err := json.Marshal(graphic)
		if err != nil {
			raw = []byte(graphic.ID)
		}
		out = append(out, string(raw))
	}
	return out
}
