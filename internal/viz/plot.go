package viz

import (
	"fmt"
	"html"
	"math"
	"strconv"
	"strings"
)

// Plot is DeepRead's declarative graphics grammar (ADR 0008 §1, §9). A host
// declares data, marks, scales, and composition; Go decides every coordinate,
// label position, and type size, and rejects a figure whose meaning or geometry
// does not survive measurement.
type Plot struct {
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	Subtitle string   `json:"subtitle"`
	Strategy Strategy `json:"strategy"`
	// Height is the authored plot-area height budget in pixels. Zero selects the
	// compiler default.
	Height float64 `json:"height"`
	// Width is the authored intrinsic width budget. Zero selects the strategy
	// default (360px for a responsive figure, 600px when the width is preserved).
	// A responsive figure wider than 360px is rejected: its type would be scaled
	// below the minimum reading size.
	Width       float64            `json:"width"`
	X           PlotAxis           `json:"x"`
	Y           PlotAxis           `json:"y"`
	Series      []PlotSeries       `json:"series"`
	Facets      []Facet            `json:"facets"`
	Rules       []PlotRule         `json:"rules"`
	Annotations []PlotAnnotation   `json:"annotations"`
	Unreported  []UnreportedRegion `json:"unreported"`
	Note        string             `json:"note"`
	Source      string             `json:"source"`
}

// PlotAxis is one scale declaration.
type PlotAxis struct {
	Label string   `json:"label"`
	Scale string   // linear | band | time | ordinal
	Unit  string   `json:"unit"`
	Min   *float64 `json:"min"`
	Max   *float64 `json:"max"`
	Ticks int      `json:"ticks"`
}

// Facet is one small multiple with its own independent axes and an explicit
// geography/period/definition header. Series in different facets are never
// compared on a shared axis, which is exactly how incomparable metrics become
// readable instead of misleading.
type Facet struct {
	ID             string       `json:"id"`
	Header         string       `json:"header"`
	Geography      string       `json:"geography"`
	GeographyLevel string       `json:"geographyLevel"`
	Period         string       `json:"period"`
	Definition     string       `json:"definition"`
	Unit           string       `json:"unit"`
	Series         []PlotSeries `json:"series"`
}

// SeriesMeta is the typed semantic metadata a series carries. Empty fields are
// filled from the bound claim's reviewed Meaning, so a plot can never drift from
// the claim record. MoneyNature distinguishes pledge from valuation from a
// five-year spend commitment (the c80 failure class).
type SeriesMeta struct {
	Unit           string `json:"unit"`
	Geography      string `json:"geography"`
	GeographyLevel string `json:"geographyLevel"`
	Period         string `json:"period"`
	Definition     string `json:"definition"`
	Denominator    string `json:"denominator"`
	Baseline       string `json:"baseline"`
	MoneyNature    string `json:"moneyNature"`
}

// PlotSeries is one mark series.
type PlotSeries struct {
	ID      string     `json:"id"`
	Name    string     `json:"name"`
	ClaimID string     `json:"claimId"`
	Kind    string     // bar | line | area | dot | range | cell
	Meta    SeriesMeta `json:"meta"`
	Points  []Point    `json:"points"`
	Dash    bool       `json:"dash"`
	// Unreported marks the whole series as source-unreported; it is drawn dashed
	// and never interpolated across a gap.
	Unreported bool `json:"unreported"`
}

// Point is one datum. A nil Y is explicitly unreported: the compiler draws a gap
// instead of inventing a value.
type Point struct {
	X          string   `json:"x"`
	Y          *float64 `json:"y"`
	Y2         *float64 `json:"y2"`
	Label      string   `json:"label"`
	ClaimID    string   `json:"claimId"`
	Dash       bool     `json:"dash"`
	Unreported bool     `json:"unreported"`
}

// PlotRule is a reference rule (target line, threshold, baseline).
type PlotRule struct {
	ID      string   `json:"id"`
	Label   string   `json:"label"`
	ClaimID string   `json:"claimId"`
	Y       *float64 `json:"y"`
	Dash    bool     `json:"dash"`
}

// PlotAnnotation is a callout bound to a claim: a text note, a leader arrow, or
// an assumption label beside a conditional curve.
type PlotAnnotation struct {
	ID      string   `json:"id"`
	Text    string   `json:"text"`
	ClaimID string   `json:"claimId"`
	Mark    string   // text | arrow | callout
	X       string   `json:"x"`
	Y       *float64 `json:"y"`
}

// UnreportedRegion is an explicit source-unreported span. It is drawn as a
// dashed region labelled "原文未报告" / "Unreported in source"; a line series never
// bridges it.
type UnreportedRegion struct {
	ID      string  `json:"id"`
	Label   string  `json:"label"`
	ClaimID string  `json:"claimId"`
	From    float64 `json:"from"`
	To      float64 `json:"to"`
}

// Binding is the reviewed claim meaning a plot may pull from. It is supplied by
// the caller (internal/review) so this package never imports the record layer.
type Binding struct {
	ClaimID        string
	Kind           string
	Amount         string
	Unit           string
	UnitLabel      string
	Geography      string
	GeographyLevel string
	Period         string
	Definition     string
	Denominator    string
	Baseline       string
	// MoneyNature names the semantic nature of a money amount (pledge,
	// valuation, spend, revenue, cost). Different natures never share an axis.
	MoneyNature string
	Requires    []string
}

// Bindings maps claim ids to their reviewed meaning.
type Bindings map[string]Binding

// MetaFor fills a series meta from the bound claim's reviewed meaning.
func (b Bindings) MetaFor(claimID string, declared SeriesMeta) SeriesMeta {
	binding, ok := b[claimID]
	if !ok {
		return declared
	}
	merge := func(current, fallback string) string {
		if strings.TrimSpace(current) != "" {
			return current
		}
		return fallback
	}
	return SeriesMeta{
		Unit:           merge(declared.Unit, firstNonEmpty(binding.UnitLabel, binding.Unit)),
		Geography:      merge(declared.Geography, binding.Geography),
		GeographyLevel: merge(declared.GeographyLevel, binding.GeographyLevel),
		Period:         merge(declared.Period, binding.Period),
		Definition:     merge(declared.Definition, binding.Definition),
		Denominator:    merge(declared.Denominator, binding.Denominator),
		Baseline:       merge(declared.Baseline, binding.Baseline),
		MoneyNature:    merge(declared.MoneyNature, moneyNature(binding)),
	}
}

func moneyNature(binding Binding) string {
	if strings.TrimSpace(binding.MoneyNature) != "" {
		return strings.TrimSpace(binding.MoneyNature)
	}
	return classifyMoneyNature(binding.Definition + " " + binding.Unit + " " + binding.Period + " " + binding.Amount)
}

// Labels carries the localized figure vocabulary. A caller that ships a zh-CN
// delivery passes the reviewed Chinese wording; the English defaults keep this
// package usable on its own.
type Labels struct {
	Unreported string
	Unit       string
	Period     string
	Geography  string
	Definition string
	Reported   string
	Computed   string
	Assumption string
	Source     string
	Legend     string
	Table      string
	Series     string
	Value      string
	Note       string
	Comparison string
	Nodes      string
	Edges      string
	From       string
	To         string
	EdgeLabel  string
	NodeLabel  string
	Feedback   string
	Hotspot    string
	Evidence   string
	Figure     string
	Category   string
	// EdgeKinds localizes the relation vocabulary of a Diagram table.
	EdgeKinds map[string]string
}

func (l Labels) withDefaults() Labels {
	set := func(target *string, fallback string) {
		if strings.TrimSpace(*target) == "" {
			*target = fallback
		}
	}
	set(&l.Unreported, "Unreported in source")
	set(&l.Unit, "Unit")
	set(&l.Period, "Period")
	set(&l.Geography, "Geography")
	set(&l.Definition, "Definition")
	set(&l.Reported, "Reported")
	set(&l.Computed, "Computed")
	set(&l.Assumption, "Assumption")
	set(&l.Source, "Source")
	set(&l.Legend, "Legend")
	set(&l.Table, "Data table")
	set(&l.Series, "Series")
	set(&l.Value, "Value")
	set(&l.Note, "Note")
	set(&l.Comparison, "Comparison")
	set(&l.Nodes, "Nodes")
	set(&l.Edges, "Edges")
	set(&l.From, "From")
	set(&l.To, "To")
	set(&l.EdgeLabel, "Relation")
	set(&l.NodeLabel, "Step")
	set(&l.Feedback, "Feedback")
	set(&l.Hotspot, "Callout")
	set(&l.Evidence, "Evidence")
	set(&l.Figure, "Figure")
	set(&l.Category, "Category")
	return l
}

// CompileOptions configures one plot compilation.
type CompileOptions struct {
	Labels Labels
	// Geometry overrides the figure geometry gate. Callers normally leave it
	// empty to run the shipped contract.
	Geometry Options
	// NoTable suppresses the generated data table (a caller that renders its own
	// faithful metric table can set it).
	NoTable bool
	// NarrowWidth and WideWidth override the compiled layout budgets. A
	// responsive figure compiles twice — once for the phone column and once for
	// the desktop column — so type is never scaled below the reading minimum.
	NarrowWidth float64
	WideWidth   float64
}

// CompiledPlot is the deterministic output of one Plot: a self-contained SVG
// wrapped in an accessible figure, the faithful metric table, and the intrinsic
// width a narrow viewport must be told about. A responsive figure also carries a
// separately measured wide layout, so nothing is ever scaled below the minimum
// reading size.
type CompiledPlot struct {
	FigureID   string
	SVG        string
	Table      TableSpec
	Width      int
	Height     int
	Strategy   Strategy
	WideSVG    string
	WideWidth  int
	WideHeight int
	// Legend lists the series the reader must be able to tell apart.
	Legend []LegendItem
	// Columns and Rows hold the localized table used for the v3 compiled
	// fallback, so the v3 sidecar and the rich figure never diverge.
	Columns []string
	Rows    [][]string
}

const (
	// narrowViewBox is the real content width of one figure inside a 360px
	// viewport: 360 − 2rem document padding − 2 × .95rem module padding.
	narrowViewBox = 300.0
	// wideViewBox is the desktop column width the wide layout is designed for.
	wideViewBox = 600.0
)

const (
	plotFontTick   = 13.5
	plotFontData   = 13.5
	plotFontHeader = 15.0
	plotFontAxis   = 13.5
	plotFontNote   = 13.5
)

var (
	colorInk      = "#262c34"
	colorMuted    = "#5d574f"
	colorGrid     = "#e5e2dc"
	colorAxis     = "#a8a29a"
	colorPaperHex = "#faf8f5"
	plotPalette   = []string{"#3b6978", "#a85a44", "#587a5b", "#6c4f8f", "#9d661b", "#866e5d"}
)

type plotRect struct {
	x1, y1, x2, y2 float64
}

func (r plotRect) overlaps(other plotRect, tolerance float64) bool {
	return math.Min(r.x2, other.x2)-math.Max(r.x1, other.x1) > tolerance &&
		math.Min(r.y2, other.y2)-math.Max(r.y1, other.y1) > tolerance
}

type plotBuilder struct {
	out    strings.Builder
	placed []plotRect
	labels Labels
	seen   map[string]bool
}

func (b *plotBuilder) free(rect plotRect) bool {
	for _, existing := range b.placed {
		if existing.overlaps(rect, 1.5) {
			return false
		}
	}
	return true
}

func (b *plotBuilder) mark(rect plotRect) { b.placed = append(b.placed, rect) }

// markText registers the measured bounding box of a label the compiler has
// already emitted, so a later auto-placed label cannot land on top of it.
func (b *plotBuilder) markText(x, y, size float64, anchor, text string) {
	mark := TextMark{X: x, Y: y, Size: size, Anchor: anchor, Text: text}
	x1, y1, x2, y2 := mark.Bounds()
	b.mark(plotRect{x1: x1, y1: y1, x2: x2, y2: y2})
}

// seenText reports whether the identical data label was already emitted at the
// same position, which happens when several series share a reported value.
func (b *plotBuilder) seenText(key string) bool {
	if b.seen == nil {
		b.seen = map[string]bool{}
	}
	if b.seen[key] {
		return true
	}
	b.seen[key] = true
	return false
}

// CompilePlot validates and compiles one declarative Plot. Every rejection is a
// structured Issue; a clean compile is geometry-checked at 360px and 390px (and
// the wide layout at the 600px breakpoint) before it is returned, so a caller can
// never ship an overflowing, overlapping, or unreadably scaled figure.
func CompilePlot(plot Plot, bindings Bindings, opts CompileOptions) (CompiledPlot, Diagnostics) {
	labels := opts.Labels.withDefaults()
	if diagnostics := validatePlot(plot, bindings, labels); !diagnostics.Empty() {
		return CompiledPlot{}, diagnostics
	}
	strategy := plot.Strategy
	if strategy == "" {
		strategy = StrategyReflow
	}
	narrowWidth := opts.NarrowWidth
	if narrowWidth <= 0 {
		narrowWidth = narrowViewBox
	}
	if plot.Width > 0 {
		narrowWidth = plot.Width
	}
	table := plotTable(plot, bindings, labels)
	compiled := CompiledPlot{
		FigureID: plot.ID,
		Legend:   plotLegend(plot, strategy),
		Table:    table,
		Strategy: strategy,
		Columns:  columnsText(table),
		Rows:     rowsText(table),
	}
	narrowSVG, narrowHeight, diagnostics := compilePlotSVG(plot, bindings, labels, strategy, narrowWidth, 0, opts)
	if !diagnostics.Empty() {
		return CompiledPlot{}, diagnostics
	}
	compiled.SVG, compiled.Width, compiled.Height = narrowSVG, int(math.Round(narrowWidth)), int(math.Round(narrowHeight))
	if strategy.PreservesIntrinsicWidth() {
		return compiled, Diagnostics{}
	}
	wideWidth := opts.WideWidth
	if wideWidth <= 0 {
		wideWidth = wideViewBox
	}
	wideSVG, wideHeight, diagnostics := compilePlotSVG(plot, bindings, labels, strategy, wideWidth, 600, opts)
	if !diagnostics.Empty() {
		return CompiledPlot{}, diagnostics
	}
	compiled.WideSVG, compiled.WideWidth, compiled.WideHeight = wideSVG, int(math.Round(wideWidth)), int(math.Round(wideHeight))
	return compiled, Diagnostics{}
}

// compilePlotSVG renders one layout budget and runs the geometry gate on it.
// minViewport > 0 marks a wide layout that is only shown above that breakpoint.
func compilePlotSVG(plot Plot, bindings Bindings, labels Labels, strategy Strategy, width, minViewport float64, opts CompileOptions) (string, float64, Diagnostics) {
	builder := &plotBuilder{labels: labels}
	svg, height, err := builder.renderPlot(plot, strategy, width, minViewport)
	if err != nil {
		return "", 0, Diagnostics{Issues: []Issue{{
			Code: "PLOT_COMPILE_FAILED", Figure: plot.ID, Detail: err.Error(),
			Hint: "Repair the plot declaration; the compiler never guesses a coordinate.",
		}}}
	}
	geometry, ok := ParseSVG(svg)
	if !ok {
		return "", 0, Diagnostics{Issues: []Issue{{
			Code: CodeNoViewBox, Figure: plot.ID,
			Detail: "the compiled figure has no viewBox",
			Hint:   "Recompile the plot; the SVG compiler always declares one.",
		}}}
	}
	geometry.FigureID = plot.ID
	geometry.Strategy = strategy
	geometry.MinViewport = minViewport
	options := figureGeometryOptions(strategy, opts)
	if diagnostics := Check(geometry, options); !diagnostics.Empty() {
		for index := range diagnostics.Issues {
			diagnostics.Issues[index].Figure = plot.ID
		}
		return "", 0, diagnostics
	}
	return svg, height, Diagnostics{}
}

// figureGeometryOptions applies the shipped measurement contract to one figure.
func figureGeometryOptions(strategy Strategy, opts CompileOptions) Options {
	options := opts.Geometry
	options.Background = colorPaperHex
	options.Foreground = colorInk
	if options.Colors == nil {
		options.Colors = map[string]string{}
	}
	options.Colors["ink"] = colorInk
	options.Colors["muted"] = colorMuted
	return options
}

// ---------------------------------------------------------------------------
// Validation
// ---------------------------------------------------------------------------

func validatePlot(plot Plot, bindings Bindings, labels Labels) Diagnostics {
	issues := make([]Issue, 0)
	add := func(code, mark, claim, detail, hint string) {
		issues = append(issues, Issue{Code: code, Figure: plot.ID, Mark: mark, ClaimID: claim, Detail: detail, Hint: hint})
	}
	if strings.TrimSpace(string(plot.Strategy)) != "" {
		if _, ok := ParseStrategy(string(plot.Strategy)); !ok {
			add("PLOT_STRATEGY_INVALID", "strategy", "",
				fmt.Sprintf("narrow-screen strategy %q is not one of reflow, vertical, scroll_with_overview, summary_expand", plot.Strategy),
				"Declare an explicit strategy so the 360/390px rendering is decided in Go, not by the browser.")
		}
	}
	groups := plot.groups()
	total := 0
	values := make([]float64, 0, 8)
	for _, group := range groups {
		if len(group.series) == 0 {
			add("PLOT_EMPTY", group.name, "",
				fmt.Sprintf("axis %q declares no series", group.name),
				"Declare at least one bound series; a figure with no data is not a reading aid.")
			continue
		}
		if group.facet != nil {
			missing := make([]string, 0, 3)
			if strings.TrimSpace(group.facet.Geography) == "" && strings.TrimSpace(group.facet.GeographyLevel) == "" {
				missing = append(missing, labels.Geography)
			}
			if strings.TrimSpace(group.facet.Period) == "" {
				missing = append(missing, labels.Period)
			}
			if strings.TrimSpace(group.facet.Definition) == "" {
				missing = append(missing, labels.Definition)
			}
			if len(missing) > 0 {
				add("FACET_HEADER_INCOMPLETE", group.name, "",
					fmt.Sprintf("facet %q must state its own %s so small multiples are never read as one axis", group.name, strings.Join(missing, ", ")),
					"Give every facet an explicit geography, period, and definition header.")
			}
		}
		metaKeys := map[string][]string{}
		for _, series := range group.series {
			meta := bindings.MetaFor(series.ClaimID, series.Meta)
			if series.Unreported {
				continue
			}
			key := metaKey(meta)
			metaKeys[key] = append(metaKeys[key], series.Name)
			if group.facet != nil && !facetAccepts(group.facet, meta) {
				add("INCOMPARABLE_AXIS", series.Name, series.ClaimID,
					fmt.Sprintf("series %q (%s) does not match its facet header %q", series.Name, describeMeta(meta), group.facet.Header),
					"Keep one meaning per facet: geography, period, unit, and definition must match the facet header.")
			}
		}
		if len(metaKeys) > 1 {
			add(CodeIncomparableAxis, group.name, firstClaimOf(group.series),
				fmt.Sprintf("series on one axis carry different meanings: %s", strings.Join(describeMetaGroups(metaKeys, group.series, bindings), " vs ")),
				"Use small multiples (one facet per meaning) or a table that keeps geography, period, and definition explicit.")
		}
		for _, series := range group.series {
			if strings.TrimSpace(series.Kind) != "" && !validMark(series.Kind) {
				add("PLOT_MARK_UNKNOWN", series.Name, series.ClaimID,
					fmt.Sprintf("mark %q is not one of bar, line, area, dot, rule, text, arrow, range, cell", series.Kind),
					"Use the documented mark vocabulary; the grammar never guesses a rendering.")
			}
			total += len(series.Points)
			seriesBound := strings.TrimSpace(series.ClaimID) != ""
			if len(series.Points) > 0 && !seriesBound {
				pointsBound := false
				for _, point := range series.Points {
					if strings.TrimSpace(point.ClaimID) != "" {
						pointsBound = true
					}
				}
				if !pointsBound {
					add("UNBOUND_PLOT_FACT", series.Name, "",
						fmt.Sprintf("series %q plots numeric data that is bound to no claimId", series.Name),
						"Bind the series (or every point) to the reviewed claimId that carries the number.")
				}
			}
			for _, point := range series.Points {
				if point.Y != nil && !math.IsNaN(*point.Y) && !math.IsInf(*point.Y, 0) {
					values = append(values, *point.Y)
				}
				if hasDigit(point.Label) && !seriesBound && strings.TrimSpace(point.ClaimID) == "" {
					add("UNBOUND_PLOT_FACT", point.X, "", fmt.Sprintf("label %q states a number with no claimId", point.Label),
						"Bind the point or its series to the claim that reports the number.")
				}
				if point.Unreported && point.Y != nil {
					add(CodeUnreportedInterpolated, point.X, firstNonEmpty(point.ClaimID, series.ClaimID),
						fmt.Sprintf("point %q is marked unreported but carries a value", point.X),
						"Leave Y empty for an unreported point; a figure must never interpolate across a source gap.")
				}
			}
		}
	}
	for _, rule := range plot.Rules {
		if hasDigit(rule.Label) && strings.TrimSpace(rule.ClaimID) == "" {
			add("UNBOUND_PLOT_FACT", rule.ID, "", fmt.Sprintf("reference rule %q states a number with no claimId", rule.Label),
				"Bind the rule to the claim that reports the threshold.")
		}
	}
	for _, annotation := range plot.Annotations {
		if hasDigit(annotation.Text) && strings.TrimSpace(annotation.ClaimID) == "" {
			add("UNBOUND_PLOT_FACT", annotation.ID, "", fmt.Sprintf("annotation %q states a number with no claimId", annotation.Text),
				"Bind the annotation to the reviewed claim, including an assumption claim for a conditional value.")
		}
	}
	if total == 0 {
		add("PLOT_EMPTY", plot.ID, "", "the plot contains no plotted datum",
			"Declare at least one point; an empty figure is not a reading aid.")
	}
	if len(values) >= 2 && allEqual(values) {
		add("MEANINGLESS_PLOT", plot.ID, "",
			fmt.Sprintf("every one of the %d plotted values is %s", len(values), formatNumber(values[0])),
			"Plot a comparison that actually varies, or use a table that states the single value in context.")
	}
	if total <= 2 && plot.usesBars() {
		add("MEANINGLESS_PLOT", plot.ID, "",
			fmt.Sprintf("a %d-bar chart has no comparison to show", total),
			"Use a text statement, a metric card, or a figure with enough subjects to compare.")
	}
	return Diagnostics{Issues: issues}
}

const (
	CodeIncomparableAxis       = "INCOMPARABLE_AXIS"
	CodeUnreportedInterpolated = "PLOT_UNREPORTED_INTERPOLATED"
)

type plotGroup struct {
	name   string
	facet  *Facet
	series []PlotSeries
}

func (p Plot) groups() []plotGroup {
	groups := make([]plotGroup, 0, 1+len(p.Facets))
	if len(p.Series) > 0 {
		groups = append(groups, plotGroup{name: "primary", series: append([]PlotSeries(nil), p.Series...)})
	}
	for index := range p.Facets {
		facet := p.Facets[index]
		groups = append(groups, plotGroup{name: facet.ID, facet: &p.Facets[index], series: append([]PlotSeries(nil), facet.Series...)})
	}
	return groups
}

func (p Plot) usesBars() bool {
	for _, series := range p.Series {
		if strings.EqualFold(strings.TrimSpace(series.Kind), "bar") {
			return true
		}
	}
	for _, facet := range p.Facets {
		for _, series := range facet.Series {
			if strings.EqualFold(strings.TrimSpace(series.Kind), "bar") {
				return true
			}
		}
	}
	return false
}

// facetAccepts reports whether a series' declared meaning agrees with its own
// facet header. A field the series leaves empty is supplied by the facet, so a
// host never has to repeat the same geography three times.
func facetAccepts(facet *Facet, meta SeriesMeta) bool {
	compare := func(declared, actual string) bool {
		if strings.TrimSpace(declared) == "" || strings.TrimSpace(actual) == "" {
			return true
		}
		return strings.EqualFold(strings.TrimSpace(declared), strings.TrimSpace(actual))
	}
	return compare(facet.Geography, meta.Geography) &&
		compare(facet.GeographyLevel, meta.GeographyLevel) &&
		compare(facet.Period, meta.Period) &&
		compare(facet.Definition, meta.Definition) &&
		compare(facet.Unit, meta.Unit)
}

func metaKey(meta SeriesMeta) string {
	return strings.Join([]string{
		strings.ToLower(strings.TrimSpace(meta.Unit)),
		strings.ToLower(strings.TrimSpace(meta.Geography)),
		strings.ToLower(strings.TrimSpace(meta.GeographyLevel)),
		strings.ToLower(strings.TrimSpace(meta.Period)),
		strings.ToLower(strings.TrimSpace(meta.Definition)),
		strings.ToLower(strings.TrimSpace(meta.Denominator)),
		strings.ToLower(strings.TrimSpace(meta.MoneyNature)),
	}, "|")
}

func describeMeta(meta SeriesMeta) string {
	parts := make([]string, 0, 5)
	appendIf := func(label, value string) {
		if strings.TrimSpace(value) != "" {
			parts = append(parts, label+"="+value)
		}
	}
	appendIf("unit", meta.Unit)
	appendIf("geography", firstNonEmpty(meta.Geography, meta.GeographyLevel))
	appendIf("period", meta.Period)
	appendIf("definition", meta.Definition)
	appendIf("nature", meta.MoneyNature)
	if len(parts) == 0 {
		return "no declared meaning"
	}
	return strings.Join(parts, ", ")
}

func describeMetaGroups(groups map[string][]string, series []PlotSeries, bindings Bindings) []string {
	out := make([]string, 0, len(groups))
	for key, names := range groups {
		meta := SeriesMeta{}
		for _, candidate := range series {
			if containsName(names, candidate.Name) {
				meta = bindings.MetaFor(candidate.ClaimID, candidate.Meta)
				break
			}
		}
		_ = key
		out = append(out, strings.Join(names, "/")+" ("+describeMeta(meta)+")")
	}
	return out
}

func containsName(names []string, name string) bool {
	for _, candidate := range names {
		if candidate == name {
			return true
		}
	}
	return false
}

func firstClaimOf(series []PlotSeries) string {
	for _, item := range series {
		if strings.TrimSpace(item.ClaimID) != "" {
			return item.ClaimID
		}
	}
	return ""
}

func validMark(kind string) bool {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "bar", "line", "area", "dot", "rule", "text", "arrow", "range", "cell":
		return true
	}
	return false
}

func allEqual(values []float64) bool {
	first := values[0]
	for _, value := range values[1:] {
		if math.Abs(value-first) > 1e-9 {
			return false
		}
	}
	return true
}

func hasDigit(text string) bool {
	for _, r := range text {
		if r >= '0' && r <= '9' {
			return true
		}
	}
	return false
}

func classifyMoneyNature(text string) string {
	lower := strings.ToLower(text)
	switch {
	case containsAny(lower, "pledge", "commitment", "promise", "penned", "承诺", "认捐", " pledged "):
		return "pledge"
	case containsAny(lower, "valuation", "appraisal", "worth", "估值", "市值"):
		return "valuation"
	case containsAny(lower, "spend", "spending", "outlay", "expenditure", "budget", "支出", "投入"):
		return "spend"
	case containsAny(lower, "revenue", "turnover", "receipts", "营收", "收入"):
		return "revenue"
	case containsAny(lower, "cost", "expense", "成本", "费用"):
		return "cost"
	}
	return ""
}

func containsAny(text string, needles ...string) bool {
	for _, needle := range needles {
		if strings.Contains(text, needle) {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// SVG compilation
// ---------------------------------------------------------------------------

func (b *plotBuilder) renderPlot(plot Plot, strategy Strategy, width, minViewport float64) (string, float64, error) {
	groups := plot.groups()
	y := 6.0
	layout := &plotLayout{builder: b, labels: b.labels, width: width}
	for index, group := range groups {
		if len(group.series) == 0 {
			continue
		}
		consumed, err := layout.renderGroup(y, plot, group, index)
		if err != nil {
			return "", 0, err
		}
		y += consumed
	}
	height := math.Max(plot.Height, y+2)
	var out strings.Builder
	out.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ` + number(width) + ` ` + number(height) + `" role="img" data-dr-figure="` + html.EscapeString(plot.ID) + `" data-dr-strategy="` + string(strategy) + `"`)
	if minViewport > 0 {
		out.WriteString(` data-dr-min-viewport="` + number(minViewport) + `"`)
	}
	out.WriteString(` aria-label="` + html.EscapeString(firstNonEmpty(plot.Title, plot.ID)) + `">`)
	out.WriteString(b.out.String())
	out.WriteString(`</svg>`)
	return out.String(), height, nil
}

type plotLayout struct {
	builder *plotBuilder
	labels  Labels
	width   float64
}

type axisScale struct {
	min, max float64
	top      float64
	height   float64
	ticks    []float64
}

func (s axisScale) y(value float64) float64 {
	if s.max == s.min {
		return s.top + s.height/2
	}
	return s.top + (s.max-value)/(s.max-s.min)*s.height
}

func (l *plotLayout) renderGroup(top float64, plot Plot, group plotGroup, groupIndex int) (float64, error) {
	series := group.series
	headers := make([]string, 0, 3)
	if group.facet != nil {
		header := firstNonEmpty(group.facet.Header, group.facet.ID)
		headers = append(headers, header)
		detail := make([]string, 0, 3)
		if geography := firstNonEmpty(group.facet.Geography, group.facet.GeographyLevel); geography != "" {
			detail = append(detail, l.labels.Geography+": "+geography)
		}
		if period := group.facet.Period; period != "" {
			detail = append(detail, l.labels.Period+": "+period)
		}
		if definition := group.facet.Definition; definition != "" {
			detail = append(detail, l.labels.Definition+": "+definition)
		}
		if len(detail) > 0 {
			headers = append(headers, strings.Join(detail, " · "))
		}
	}
	cursor := top
	for _, header := range headers {
		lines := WrapBlocks(header, l.width-8, plotFontHeader, 2)
		for _, line := range lines {
			cursor += LineHeight(plotFontHeader)
			l.builder.out.WriteString(`<text x="0" y="` + number(cursor-plotFontHeader*0.25) + `" font-size="` + number(plotFontHeader) + `" font-weight="bold" data-mark="facet-header" fill="` + colorInk + `">` + html.EscapeString(line) + `</text>`)
		}
		cursor += 4
	}

	// X categories in first-appearance order across the group's series.
	categories := make([]string, 0, 6)
	seen := map[string]bool{}
	for _, item := range series {
		for _, point := range item.Points {
			if !seen[point.X] {
				seen[point.X] = true
				categories = append(categories, point.X)
			}
		}
	}
	if len(categories) == 0 {
		return cursor - top, nil
	}

	scale := axisScale{min: 0, max: 1}
	values := make([]float64, 0, 8)
	for _, item := range series {
		for _, point := range item.Points {
			if point.Y != nil {
				values = append(values, *point.Y)
			}
			if point.Y2 != nil {
				values = append(values, *point.Y2)
			}
		}
	}
	for _, rule := range plot.Rules {
		if rule.Y != nil {
			values = append(values, *rule.Y)
		}
	}
	if plot.Y.Min != nil {
		scale.min = *plot.Y.Min
	} else if len(values) > 0 {
		scale.min = 0
		if minValue := minOf(values); minValue < 0 {
			scale.min = minValue
		}
	}
	if plot.Y.Max != nil {
		scale.max = *plot.Y.Max
	} else {
		scale.max = math.Max(1, maxOf(values))
	}
	scale.ticks = niceTicks(scale.min, scale.max, maxInt(2, plot.Y.Ticks))
	scale.min, scale.max = scale.ticks[0], scale.ticks[len(scale.ticks)-1]

	tickTexts := make([]string, len(scale.ticks))
	maxTickWidth := 0.0
	for index, tick := range scale.ticks {
		tickTexts[index] = formatNumber(tick)
		if width := WidthPX(tickTexts[index], plotFontTick); width > maxTickWidth {
			maxTickWidth = width
		}
	}
	left := maxTickWidth + 10
	right := 10.0
	plotWidth := l.width - left - right
	if plotWidth < 120 {
		return 0, fmt.Errorf("plot area %.1fpx is too narrow for %d ticks", plotWidth, len(scale.ticks))
	}
	bandWidth := plotWidth / float64(len(categories))
	xLabels := make([][]string, len(categories))
	xLabelLines := 1
	for index, category := range categories {
		lines := WrapBlocks(category, math.Max(18, bandWidth-4), plotFontTick, 2)
		xLabels[index] = lines
		if len(lines) > xLabelLines {
			xLabelLines = len(lines)
		}
	}
	yAxisLabel := strings.TrimSpace(plot.Y.Label)
	if yAxisLabel != "" {
		cursor += LineHeight(plotFontAxis)
		yLabelText := Ellipsize(yAxisLabel, l.width-8, plotFontAxis)
		l.builder.out.WriteString(`<text x="0" y="` + number(cursor-plotFontAxis*0.25) + `" font-size="` + number(plotFontAxis) + `" fill="` + colorMuted + `" data-mark="axis-label">` + html.EscapeString(yLabelText) + `</text>`)
		l.builder.markText(0, cursor-plotFontAxis*0.25, plotFontAxis, "start", yLabelText)
	}
	plotTop := cursor + 10
	plotHeight := math.Max(72, 74+18*float64(len(series)))
	scale.top, scale.height = plotTop, plotHeight
	baseY := plotTop + plotHeight

	// Axis grid and tick labels.
	l.builder.out.WriteString(`<g class="dr-fig-axis">`)
	for index, tick := range scale.ticks {
		tickY := scale.y(tick)
		l.builder.out.WriteString(`<line x1="` + number(left) + `" y1="` + number(tickY) + `" x2="` + number(l.width-right) + `" y2="` + number(tickY) + `" stroke="` + colorGrid + `" stroke-width="1"/>`)
		l.builder.out.WriteString(`<text x="` + number(left-6) + `" y="` + number(tickY+plotFontTick*0.32) + `" text-anchor="end" font-size="` + number(plotFontTick) + `" fill="` + colorMuted + `" data-mark="tick">` + html.EscapeString(tickTexts[index]) + `</text>`)
		l.builder.markText(left-6, tickY+plotFontTick*0.32, plotFontTick, "end", tickTexts[index])
	}
	l.builder.out.WriteString(`<line x1="` + number(left) + `" y1="` + number(baseY) + `" x2="` + number(l.width-right) + `" y2="` + number(baseY) + `" stroke="` + colorAxis + `" stroke-width="1"/></g>`)

	// Unreported regions first so marks sit on top.
	for _, region := range plot.Unreported {
		from := left + region.From*bandWidth
		to := left + region.To*bandWidth
		if to < from {
			from, to = to, from
		}
		label := firstNonEmpty(region.Label, l.labels.Unreported)
		l.builder.out.WriteString(`<rect class="dr-fig-unreported" x="` + number(from) + `" y="` + number(plotTop) + `" width="` + number(to-from) + `" height="` + number(plotHeight) + `" fill="` + colorGrid + `" fill-opacity="0.45" stroke="` + colorMuted + `" stroke-width="1" stroke-dasharray="4 3" data-claim="` + html.EscapeString(region.ClaimID) + `"/>`)
		lines := WrapBlocks(label, math.Max(24, to-from-6), plotFontNote, 2)
		labelWidth := 0.0
		for _, line := range lines {
			if measured := WidthPX(line, plotFontNote); measured > labelWidth {
				labelWidth = measured
			}
		}
		for index, line := range lines {
			lineY := plotTop + plotFontNote*(1.5+float64(index)*1.35)
			l.builder.mark(plotRect{x1: (from+to)/2 - labelWidth/2, y1: lineY - plotFontNote, x2: (from+to)/2 + labelWidth/2, y2: lineY + plotFontNote*0.3})
			l.builder.out.WriteString(`<text x="` + number((from+to)/2) + `" y="` + number(lineY) + `" text-anchor="middle" font-size="` + number(plotFontNote) + `" fill="` + colorMuted + `" data-mark="unreported" data-claim="` + html.EscapeString(region.ClaimID) + `">` + html.EscapeString(line) + `</text>`)
		}
	}

	// Rules.
	for _, rule := range plot.Rules {
		if rule.Y == nil {
			continue
		}
		ruleY := scale.y(*rule.Y)
		dash := ` stroke-dasharray="5 3"`
		if rule.Dash {
			dash = ` stroke-dasharray="2 3"`
		}
		l.builder.out.WriteString(`<line class="dr-fig-rule" x1="` + number(left) + `" y1="` + number(ruleY) + `" x2="` + number(l.width-right) + `" y2="` + number(ruleY) + `" stroke="` + colorMuted + `" stroke-width="1.2"` + dash + ` data-claim="` + html.EscapeString(rule.ClaimID) + `"/>`)
		if label := strings.TrimSpace(rule.Label); label != "" {
			text := Ellipsize(label, plotWidth*0.5, plotFontNote)
			l.builder.out.WriteString(`<text x="` + number(l.width-right-2) + `" y="` + number(ruleY-4) + `" text-anchor="end" font-size="` + number(plotFontNote) + `" fill="` + colorMuted + `" data-mark="rule" data-claim="` + html.EscapeString(rule.ClaimID) + `">` + html.EscapeString(text) + `</text>`)
		}
	}

	band := func(category string) (float64, float64) {
		for index, candidate := range categories {
			if candidate == category {
				return left + float64(index)*bandWidth, bandWidth
			}
		}
		return left, bandWidth
	}

	// Marks.
	for seriesIndex, item := range series {
		color := plotPalette[seriesIndex%len(plotPalette)]
		switch strings.ToLower(strings.TrimSpace(item.Kind)) {
		case "bar":
			bars := 0
			for _, candidate := range series {
				if strings.EqualFold(strings.TrimSpace(candidate.Kind), "bar") {
					bars++
				}
			}
			barIndex := 0
			for _, candidate := range series[:seriesIndex] {
				if strings.EqualFold(strings.TrimSpace(candidate.Kind), "bar") {
					barIndex++
				}
			}
			barWidth := math.Max(6, (bandWidth*0.72)/float64(maxInt(1, bars))-3)
			for _, point := range item.Points {
				if point.Y == nil {
					continue
				}
				start, _ := band(point.X)
				x := start + (bandWidth-bandWidth*0.72)/2 + float64(barIndex)*(barWidth+3)
				valueY := scale.y(*point.Y)
				top, height := math.Min(scale.y(0), valueY), math.Abs(scale.y(0)-valueY)
				if height < 1 {
					height = 1
				}
				dash := ""
				if item.Dash || point.Dash || item.Unreported || point.Unreported {
					dash = ` stroke="` + colorMuted + `" stroke-dasharray="3 2"`
				}
				l.builder.out.WriteString(`<rect class="dr-fig-mark" data-mark="` + html.EscapeString(item.Name) + `" data-claim="` + html.EscapeString(firstNonEmpty(point.ClaimID, item.ClaimID)) + `" x="` + number(x) + `" y="` + number(top) + `" width="` + number(barWidth) + `" height="` + number(height) + `" fill="` + color + `" fill-opacity="0.86"` + dash + `/>`)
				l.dataLabel(x+barWidth/2, math.Min(scale.y(0), valueY)-6, point, item, bandWidth)
			}
		case "line", "area":
			l.lineSeries(item, categories, band, bandWidth, scale, color)
		case "range":
			for _, point := range item.Points {
				if point.Y == nil || point.Y2 == nil {
					continue
				}
				start, _ := band(point.X)
				x := start + bandWidth/2
				high, low := scale.y(*point.Y), scale.y(*point.Y2)
				if low < high {
					high, low = low, high
				}
				l.builder.out.WriteString(`<line class="dr-fig-mark" data-mark="` + html.EscapeString(item.Name) + `" data-claim="` + html.EscapeString(firstNonEmpty(point.ClaimID, item.ClaimID)) + `" x1="` + number(x) + `" y1="` + number(high) + `" x2="` + number(x) + `" y2="` + number(low) + `" stroke="` + color + `" stroke-width="6" stroke-linecap="round"/>`)
				l.dataLabel(x, high-6, point, item, bandWidth)
			}
		case "cell":
			for _, point := range item.Points {
				if point.Y == nil {
					continue
				}
				start, width := band(point.X)
				intensity := 0.25
				if scale.max != scale.min {
					intensity = 0.18 + 0.62*(*point.Y-scale.min)/(scale.max-scale.min)
				}
				l.builder.out.WriteString(`<rect class="dr-fig-mark" data-mark="` + html.EscapeString(item.Name) + `" data-claim="` + html.EscapeString(firstNonEmpty(point.ClaimID, item.ClaimID)) + `" x="` + number(start+2) + `" y="` + number(scale.top) + `" width="` + number(width-4) + `" height="` + number(scale.height) + `" fill="` + color + `" fill-opacity="` + number(intensity) + `"/>`)
				l.dataLabel(start+width/2, scale.top+plotFontData+4, point, item, bandWidth)
			}
		default: // dot
			for _, point := range item.Points {
				if point.Y == nil {
					continue
				}
				start, _ := band(point.X)
				x, pointY := start+bandWidth/2, scale.y(*point.Y)
				l.builder.out.WriteString(`<circle class="dr-fig-mark" data-mark="` + html.EscapeString(item.Name) + `" data-claim="` + html.EscapeString(firstNonEmpty(point.ClaimID, item.ClaimID)) + `" cx="` + number(x) + `" cy="` + number(pointY) + `" r="4" fill="` + color + `"/>`)
				l.dataLabel(x, pointY-8-float64(seriesIndex%2)*16, point, item, bandWidth)
			}
		}
	}

	// X tick labels and the axis label.
	cursor = baseY + 6
	for line := 0; line < xLabelLines; line++ {
		cursor += LineHeight(plotFontTick)
		for index, lines := range xLabels {
			if line >= len(lines) {
				continue
			}
			x := left + (float64(index)+0.5)*bandWidth
			l.builder.out.WriteString(`<text x="` + number(x) + `" y="` + number(cursor-plotFontTick*0.25) + `" text-anchor="middle" font-size="` + number(plotFontTick) + `" fill="` + colorMuted + `" data-mark="x-label">` + html.EscapeString(lines[line]) + `</text>`)
			l.builder.markText(x, cursor-plotFontTick*0.25, plotFontTick, "middle", lines[line])
		}
	}
	if label := strings.TrimSpace(plot.X.Label); label != "" {
		cursor += LineHeight(plotFontAxis) + 2
		xLabelText := Ellipsize(label, plotWidth, plotFontAxis)
		l.builder.out.WriteString(`<text x="` + number(left+plotWidth/2) + `" y="` + number(cursor-plotFontAxis*0.25) + `" text-anchor="middle" font-size="` + number(plotFontAxis) + `" fill="` + colorMuted + `" data-mark="axis-label">` + html.EscapeString(xLabelText) + `</text>`)
		l.builder.markText(left+plotWidth/2, cursor-plotFontAxis*0.25, plotFontAxis, "middle", xLabelText)
	}

	// Annotations last: callouts are placed in the remaining space.
	for _, annotation := range plot.Annotations {
		l.annotation(annotation, band, bandWidth, scale)
	}
	_ = groupIndex
	return cursor - top + 10, nil
}

func (l *plotLayout) lineSeries(item PlotSeries, categories []string, band func(string) (float64, float64), bandWidth float64, scale axisScale, color string) {
	dash := ""
	if item.Dash || item.Unreported {
		dash = ` stroke-dasharray="6 4"`
	}
	points := make([][2]float64, 0, len(item.Points))
	segments := make([][][2]float64, 0, 2)
	for _, point := range item.Points {
		if point.Y == nil || point.Unreported {
			if len(points) > 0 {
				segments = append(segments, points)
				points = nil
			}
			continue
		}
		start, _ := band(point.X)
		points = append(points, [2]float64{start + bandWidth/2, scale.y(*point.Y)})
	}
	if len(points) > 0 {
		segments = append(segments, points)
	}
	for _, segment := range segments {
		var path strings.Builder
		for index, point := range segment {
			if index == 0 {
				path.WriteString("M ")
			} else {
				path.WriteString(" L ")
			}
			path.WriteString(number(point[0]) + " " + number(point[1]))
		}
		if strings.EqualFold(strings.TrimSpace(item.Kind), "area") && len(segment) > 1 {
			fill := `fill="` + color + `" fill-opacity="0.14" stroke="none"`
			l.builder.out.WriteString(`<polygon class="dr-fig-area" data-mark="` + html.EscapeString(item.Name) + `" points="` + number(segment[0][0]) + `,` + number(scale.y(scale.min)) + ` ` + polylinePoints(segment) + ` ` + number(segment[len(segment)-1][0]) + `,` + number(scale.y(scale.min)) + `" ` + fill + `/>`)
		}
		l.builder.out.WriteString(`<path class="dr-fig-mark" data-mark="` + html.EscapeString(item.Name) + `" data-claim="` + html.EscapeString(item.ClaimID) + `" d="` + path.String() + `" fill="none" stroke="` + color + `" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round"` + dash + `/>`)
	}
	for index, point := range item.Points {
		if point.Y == nil || point.Unreported {
			continue
		}
		start, _ := band(point.X)
		x, pointY := start+bandWidth/2, scale.y(*point.Y)
		l.builder.out.WriteString(`<circle class="dr-fig-dot" data-mark="` + html.EscapeString(item.Name) + `" data-claim="` + html.EscapeString(firstNonEmpty(point.ClaimID, item.ClaimID)) + `" cx="` + number(x) + `" cy="` + number(pointY) + `" r="3.2" fill="` + colorPaperHex + `" stroke="` + color + `" stroke-width="2"/>`)
		l.dataLabel(x, pointY-8-float64(index%2)*15-float64(len(item.Name)%2)*4, point, item, bandWidth)
	}
}

func polylinePoints(points [][2]float64) string {
	parts := make([]string, 0, len(points))
	for _, point := range points {
		parts = append(parts, number(point[0])+","+number(point[1]))
	}
	return strings.Join(parts, " ")
}

// dataLabel places a direct label on a mark. It tries a short list of offsets so
// labels never collide; when no free slot exists the value stays in the table
// instead of overlapping a neighbour.
func (l *plotLayout) dataLabel(x, y float64, point Point, series PlotSeries, bandWidth float64) {
	text := strings.TrimSpace(point.Label)
	if text == "" && point.Y != nil {
		text = formatNumber(*point.Y)
	}
	if text == "" {
		return
	}
	key := text + "@" + number(x) + "," + number(y)
	if l.builder.seenText(key) {
		return
	}
	size := plotFontData
	width := WidthPX(text, size)
	if width > bandWidth*1.6 {
		text = Ellipsize(text, bandWidth*1.6, size)
		width = WidthPX(text, size)
	}
	rect := plotRect{x1: x - width/2, y1: y - size, x2: x + width/2, y2: y + size*0.3}
	offsets := []float64{0, -15, 16, -30, 31, -45}
	for _, offset := range offsets {
		candidate := plotRect{x1: rect.x1, y1: rect.y1 + offset, x2: rect.x2, y2: rect.y2 + offset}
		if candidate.x1 < 0 || candidate.x2 > l.width || candidate.y1 < 2 || !l.builder.free(candidate) {
			continue
		}
		l.builder.mark(candidate)
		l.builder.out.WriteString(`<text x="` + number(x) + `" y="` + number(y+offset) + `" text-anchor="middle" font-size="` + number(size) + `" fill="` + colorInk + `" data-mark="data-label" data-claim="` + html.EscapeString(firstNonEmpty(point.ClaimID, series.ClaimID)) + `">` + html.EscapeString(text) + `</text>`)
		return
	}
}

func (l *plotLayout) annotation(annotation PlotAnnotation, band func(string) (float64, float64), bandWidth float64, scale axisScale) {
	if strings.TrimSpace(annotation.Text) == "" {
		return
	}
	x := l.width / 2
	if annotation.X != "" {
		start, _ := band(annotation.X)
		x = start + bandWidth/2
	}
	y := scale.top + 12
	if annotation.Y != nil {
		y = scale.y(*annotation.Y) - 12
	}
	kind := strings.ToLower(strings.TrimSpace(annotation.Mark))
	size := plotFontNote
	textWidth := math.Min(150, l.width-8)
	lines := WrapBlocks(annotation.Text, textWidth, size, 2)
	boxWidth := 0.0
	for _, line := range lines {
		if width := WidthPX(line, size); width > boxWidth {
			boxWidth = width
		}
	}
	boxHeight := float64(len(lines)) * LineHeight(size)
	baseLeft := math.Max(2, math.Min(l.width-boxWidth-2, x-boxWidth/2))
	candidates := []plotRect{}
	for _, offset := range []float64{-8, 16, -8 - boxHeight - 8, 16 + boxHeight + 8, -8 - 2*(boxHeight+8)} {
		top := y - boxHeight + offset
		if top < 2 || top+boxHeight > scale.top+scale.height+boxHeight {
			continue
		}
		candidates = append(candidates, plotRect{x1: baseLeft - 2, y1: top - 2, x2: baseLeft + boxWidth + 2, y2: top + boxHeight + 2})
	}
	var chosen plotRect
	found := false
	for _, candidate := range candidates {
		if l.builder.free(candidate) {
			chosen = candidate
			found = true
			break
		}
	}
	if !found {
		return
	}
	left, top := chosen.x1+2, chosen.y1+2
	l.builder.mark(chosen)
	anchorX := x
	if kind == "arrow" || kind == "callout" || kind == "" {
		anchorY := top + boxHeight + 2
		if anchorY < y {
			l.builder.out.WriteString(`<line x1="` + number(anchorX) + `" y1="` + number(anchorY) + `" x2="` + number(x) + `" y2="` + number(y+2) + `" stroke="` + colorMuted + `" stroke-width="1" stroke-dasharray="3 2"/>`)
		}
	}
	l.builder.out.WriteString(`<rect x="` + number(left-2) + `" y="` + number(top-2) + `" width="` + number(boxWidth+4) + `" height="` + number(boxHeight+4) + `" fill="` + colorPaperHex + `" stroke="` + colorGrid + `" stroke-width="1"/>`)
	for index, line := range lines {
		l.builder.out.WriteString(`<text x="` + number(left) + `" y="` + number(top+LineHeight(size)*float64(index+1)-size*0.25) + `" font-size="` + number(size) + `" fill="` + colorInk + `" data-mark="annotation" data-claim="` + html.EscapeString(annotation.ClaimID) + `">` + html.EscapeString(line) + `</text>`)
	}
}

// plotLegend lists the series with the color each mark actually uses.
func plotLegend(plot Plot, strategy Strategy) []LegendItem {
	legend := make([]LegendItem, 0, len(plot.Series))
	index := 0
	appendSeries := func(series PlotSeries) {
		if strings.TrimSpace(series.Name) == "" {
			return
		}
		legend = append(legend, LegendItem{
			Name:    series.Name,
			Color:   plotPalette[index%len(plotPalette)],
			ClaimID: series.ClaimID,
			Dash:    series.Dash || series.Unreported,
		})
		index++
	}
	for _, series := range plot.Series {
		appendSeries(series)
	}
	for _, facet := range plot.Facets {
		for _, series := range facet.Series {
			if len(plot.Facets) == 1 {
				appendSeries(series)
				continue
			}
			appendSeries(PlotSeries{Name: firstNonEmpty(facet.Header, facet.ID) + " · " + series.Name, ClaimID: series.ClaimID, Dash: series.Dash || series.Unreported})
		}
	}
	return legend
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func niceTicks(minValue, maxValue float64, count int) []float64 {
	if maxValue <= minValue {
		maxValue = minValue + 1
	}
	rough := (maxValue - minValue) / float64(maxInt(2, count-1))
	magnitude := math.Pow(10, math.Floor(math.Log10(rough)))
	normalized := rough / magnitude
	step := 10 * magnitude
	switch {
	case normalized <= 1:
		step = magnitude
	case normalized <= 2:
		step = 2 * magnitude
	case normalized <= 2.5:
		step = 2.5 * magnitude
	case normalized <= 5:
		step = 5 * magnitude
	}
	niceMin := math.Floor(minValue/step) * step
	niceMax := math.Ceil(maxValue/step) * step
	ticks := make([]float64, 0, count+2)
	for value := niceMin; value <= niceMax+step*1e-6 && len(ticks) < 12; value += step {
		if math.Abs(value) < step*1e-9 {
			value = 0
		}
		ticks = append(ticks, value)
	}
	if len(ticks) < 2 {
		ticks = []float64{niceMin, niceMax}
	}
	return ticks
}

func formatNumber(value float64) string {
	abs := math.Abs(value)
	decimals := 0
	switch {
	case abs >= 100:
		decimals = 0
	case math.Abs(value-math.Round(value)) < 1e-9:
		decimals = 0
	case abs >= 10:
		decimals = 1
	default:
		decimals = 2
	}
	text := strconv.FormatFloat(value, 'f', decimals, 64)
	parts := strings.SplitN(text, ".", 2)
	sign := ""
	if strings.HasPrefix(parts[0], "-") {
		sign = "-"
		parts[0] = parts[0][1:]
	}
	integer := parts[0]
	for index := len(integer) - 3; index > 0; index -= 3 {
		integer = integer[:index] + "," + integer[index:]
	}
	out := sign + integer
	if len(parts) == 2 {
		out += "." + parts[1]
	}
	return out
}

func number(value float64) string {
	if math.Abs(value-math.Round(value)) < 1e-9 {
		return strconv.FormatFloat(math.Round(value), 'f', -1, 64)
	}
	return strconv.FormatFloat(math.Round(value*100)/100, 'f', -1, 64)
}

func minOf(values []float64) float64 {
	out := values[0]
	for _, value := range values[1:] {
		if value < out {
			out = value
		}
	}
	return out
}

func maxOf(values []float64) float64 {
	out := values[0]
	for _, value := range values[1:] {
		if value > out {
			out = value
		}
	}
	return out
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// FloatPtr returns a pointer to value, so a caller can declare a datum without
// a temporary variable.
func FloatPtr(value float64) *float64 { return &value }

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
