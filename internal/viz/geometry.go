package viz

import (
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
)

// Structured geometry codes. They are stable: an Agent branches on them, the
// CLI exits 3, and `deepread verify` reports them like every other gate.
const (
	CodeTextOverflow  = "SVG_TEXT_OVERFLOW"
	CodeTextOverlap   = "SVG_TEXT_OVERLAP"
	CodeFontTooSmall  = "SVG_FONT_TOO_SMALL"
	CodeLowContrast   = "SVG_LOW_CONTRAST"
	CodeTouchTooSmall = "SVG_TOUCH_TARGET_TOO_SMALL"
	CodeNoViewBox     = "SVG_NO_VIEWBOX"
)

// Strategy is the declared narrow-screen behaviour of one figure. A figure that
// preserves its intrinsic width may rely on horizontal scrolling (with the
// overview kept beside it); every other strategy must be designed at 360px so no
// label is scaled below the minimum reading size.
type Strategy string

const (
	// StrategyReflow keeps the artwork responsive at 360–390px.
	StrategyReflow Strategy = "reflow"
	// StrategyVertical stacks marks vertically on narrow screens.
	StrategyVertical Strategy = "vertical"
	// StrategyScrollWithOverview keeps the intrinsic width and scrolls, so type
	// is never scaled down.
	StrategyScrollWithOverview Strategy = "scroll_with_overview"
	// StrategySummaryExpand shows a compact summary first and the full figure on
	// demand, keeping every value readable at 360px.
	StrategySummaryExpand Strategy = "summary_expand"
)

// ParseStrategy validates a declared strategy.
func ParseStrategy(raw string) (Strategy, bool) {
	switch Strategy(strings.TrimSpace(strings.ToLower(raw))) {
	case StrategyReflow:
		return StrategyReflow, true
	case StrategyVertical:
		return StrategyVertical, true
	case StrategyScrollWithOverview:
		return StrategyScrollWithOverview, true
	case StrategySummaryExpand:
		return StrategySummaryExpand, true
	default:
		return "", false
	}
}

// PreservesIntrinsicWidth reports whether the strategy keeps labels at their
// authored pixel size on a narrow viewport.
func (s Strategy) PreservesIntrinsicWidth() bool {
	return s == StrategyScrollWithOverview
}

// Issue is one structured figure diagnostic. It names the chapter, module,
// figure, mark/label, and claim so a repair is a targeted edit rather than a
// hunt through rendered HTML.
type Issue struct {
	Code    string `json:"code"`
	Chapter string `json:"chapter,omitempty"`
	Module  string `json:"module,omitempty"`
	Figure  string `json:"figure,omitempty"`
	Mark    string `json:"mark,omitempty"`
	Label   string `json:"label,omitempty"`
	ClaimID string `json:"claimId,omitempty"`
	Detail  string `json:"detail"`
	Hint    string `json:"hint,omitempty"`
}

func (i Issue) String() string {
	location := make([]string, 0, 5)
	if i.Chapter != "" {
		location = append(location, "chapter="+i.Chapter)
	}
	if i.Module != "" {
		location = append(location, "module="+i.Module)
	}
	if i.Figure != "" {
		location = append(location, "figure="+i.Figure)
	}
	if i.Mark != "" {
		location = append(location, "mark="+i.Mark)
	}
	if i.ClaimID != "" {
		location = append(location, "claim="+i.ClaimID)
	}
	prefix := i.Code
	if len(location) > 0 {
		prefix += " [" + strings.Join(location, " ") + "]"
	}
	return prefix + ": " + i.Detail
}

// Diagnostics aggregates the findings of one figure so a single run reports the
// whole repair surface.
type Diagnostics struct {
	Issues []Issue
}

func (d Diagnostics) Empty() bool { return len(d.Issues) == 0 }

func (d Diagnostics) Error() string {
	parts := make([]string, 0, len(d.Issues))
	for _, issue := range d.Issues {
		parts = append(parts, issue.String())
	}
	return strings.Join(parts, "; ")
}

// Has reports whether the diagnostics contain code.
func (d Diagnostics) Has(code string) bool {
	for _, issue := range d.Issues {
		if issue.Code == code {
			return true
		}
	}
	return false
}

// Options configures the geometry checker. Every zero field falls back to the
// shipped reading contract, so a caller can pass an empty struct to get the
// real gate.
type Options struct {
	// Viewports are the narrow screen widths the figure must survive.
	Viewports []float64
	// ContentInset is the horizontal chrome (document gutters plus module
	// padding) between the viewport edge and the figure's content box, so a
	// 360px phone really gives a responsive figure ~298px.
	ContentInset float64
	// MinFontSize is the smallest effective type size allowed at any viewport.
	MinFontSize float64
	// MinTouchTarget is the smallest interactive hit target in CSS pixels.
	MinTouchTarget float64
	// MinContrast is the WCAG AA ratio for normal-size text.
	MinContrast float64
	// Background is the plate a label is drawn on.
	Background string
	// Foreground resolves `currentColor` and an inherited fill.
	Foreground string
	// Colors resolves semantic tokens such as "ink" or "muted" to hex.
	Colors map[string]string
	// OverlapTolerance is the allowed anti-aliasing contact in CSS pixels.
	OverlapTolerance float64
	// EdgeTolerance is the allowed contact with the viewBox edge.
	EdgeTolerance float64
}

func (o Options) withDefaults() Options {
	if len(o.Viewports) == 0 {
		o.Viewports = []float64{360, 390}
	}
	if o.MinFontSize <= 0 {
		o.MinFontSize = 12
	}
	if o.ContentInset <= 0 {
		o.ContentInset = 62
	}
	if o.MinTouchTarget <= 0 {
		o.MinTouchTarget = 44
	}
	if o.MinContrast <= 0 {
		o.MinContrast = 4.5
	}
	if o.Background == "" {
		o.Background = "#faf8f5"
	}
	if o.Foreground == "" {
		o.Foreground = "#262c34"
	}
	if o.OverlapTolerance <= 0 {
		o.OverlapTolerance = 1.5
	}
	if o.EdgeTolerance <= 0 {
		o.EdgeTolerance = 0.75
	}
	if o.Colors == nil {
		o.Colors = map[string]string{}
	}
	return o
}

// ResolveColor resolves one paint value to a hex color. It returns "" when the
// value cannot be resolved, and an unresolvable paint is never a failure: the
// checker only rejects a contrast it can actually compute.
func (o Options) ResolveColor(raw string) string {
	value := strings.TrimSpace(strings.ToLower(raw))
	if value == "" {
		return ""
	}
	if value == "currentcolor" || value == "inherit" {
		return o.Foreground
	}
	if mapped, ok := o.Colors[value]; ok {
		return strings.ToLower(mapped)
	}
	if strings.HasPrefix(value, "#") {
		if _, ok := parseHexColor(value); ok {
			return value
		}
		return ""
	}
	if strings.HasPrefix(value, "rgb(") {
		return parseRGBColor(value)
	}
	if named, ok := namedColors[value]; ok {
		return named
	}
	return ""
}

var namedColors = map[string]string{
	"black": "#000000", "white": "#ffffff", "gray": "#808080", "grey": "#808080",
	"red": "#ff0000", "green": "#008000", "blue": "#0000ff", "currentcolor": "",
}

// TextMark is one rendered `<text>` element reduced to its geometry.
type TextMark struct {
	MarkID   string
	X        float64
	Y        float64
	Size     float64
	Anchor   string
	Bold     bool
	Fill     string
	Text     string
	ClaimID  string
	Rotation float64
}

// Box is one interactive hotspot or plate element.
type Box struct {
	MarkID      string
	Label       string
	X           float64
	Y           float64
	Width       float64
	Height      float64
	Fill        string
	Interactive bool
	ClaimID     string
}

// Geometry is one parsed SVG figure: its own viewBox, its declared narrow-screen
// strategy, and the marks a geometry gate can reason about.
type Geometry struct {
	FigureID   string
	Chapter    string
	Module     string
	Label      string
	ViewBox    [4]float64
	HasViewBox bool
	Strategy   Strategy
	// MinViewport marks a layout that is only displayed from that viewport width
	// up (a desktop companion of a reflowed figure), so narrower widths are not
	// measured against it.
	MinViewport float64
	Texts       []TextMark
	Boxes       []Box
}

// Bounds returns the axis-aligned bounding box of one text mark.
func (t TextMark) Bounds() (x1, y1, x2, y2 float64) {
	width := WidthPX(t.Text, t.Size)
	switch strings.ToLower(strings.TrimSpace(t.Anchor)) {
	case "middle":
		x1 = t.X - width/2
	case "end":
		x1 = t.X - width
	default:
		x1 = t.X
	}
	x2 = x1 + width
	// Vertical extents follow the shipped reading contract closely enough to
	// detect a real collision without flagging a dropped descender.
	height := t.Size
	y1 = t.Y - height*0.78
	y2 = t.Y + height*0.22
	return x1, y1, x2, y2
}

// ParseSVG reads one rendered `<svg>` element. It accepts a full figure wrapper
// and returns false when no viewBox can be found.
func ParseSVG(markup string) (Geometry, bool) {
	geo := Geometry{}
	open := strings.Index(markup, "<svg")
	if open < 0 {
		return Geometry{}, false
	}
	close := strings.Index(markup[open:], "</svg>")
	if close < 0 {
		return Geometry{}, false
	}
	fragment := markup[open : open+close+len("</svg>")]
	decoder := xml.NewDecoder(strings.NewReader(fragment))
	decoder.Strict = false
	var (
		inText    bool
		current   TextMark
		textBuf   strings.Builder
		depth     int
		textDepth int
	)
	// scales tracks the cumulative scale()/matrix() factor of the open element
	// chain, and fontSizes tracks inherited font-size (resolving %, em, rem, pt,
	// px) so <g font-size="4"><text> or <tspan font-size="20%"> can never slip
	// past the 12px reading floor.
	scales := []float64{1}
	fontSizes := []float64{14}
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return Geometry{}, false
		}
		switch element := token.(type) {
		case xml.StartElement:
			depth++
			name := strings.ToLower(element.Name.Local)
			attrs := attributeMap(element.Attr)
			parentScale := scales[len(scales)-1]
			if name == "svg" && parentScale == 0 {
				parentScale = 1
			}
			scale := parentScale * transformScale(attrs["transform"])
			if scale <= 0 {
				// A zero or negative scale makes the drawing invisible or mirrored;
				// clamp to a value the font gate always rejects instead of dropping
				// the text from the measurement.
				scale = 1e-6
			}
			scales = append(scales, scale)
			parentFont := fontSizes[len(fontSizes)-1]
			fontSize := parseFontSize(attrs["font-size"], parentFont)
			fontSizes = append(fontSizes, fontSize)
			switch name {
			case "svg":
				if geo.HasViewBox {
					continue
				}
				fields := strings.FieldsFunc(attrs["viewbox"], func(r rune) bool { return r == ' ' || r == ',' })
				if len(fields) != 4 {
					continue
				}
				var values [4]float64
				ok := true
				for i, field := range fields {
					parsed, convErr := strconv.ParseFloat(field, 64)
					if convErr != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) {
						ok = false
						break
					}
					values[i] = parsed
				}
				if !ok {
					continue
				}
				geo.ViewBox = values
				geo.HasViewBox = true
				geo.FigureID = firstNonEmpty(attrs["data-dr-figure"], attrs["id"])
				geo.Label = firstNonEmpty(attrs["aria-label"], attrs["data-label"])
				if strategy, ok := ParseStrategy(attrs["data-dr-strategy"]); ok {
					geo.Strategy = strategy
				}
				geo.MinViewport = parseNumber(attrs["data-dr-min-viewport"], 0)
			case "text":
				inText = true
				textDepth = depth
				textBuf.Reset()
				current = TextMark{
					MarkID:  firstNonEmpty(attrs["data-mark"], attrs["id"], attrs["class"]),
					Size:    fontSize * scale,
					Anchor:  attrs["text-anchor"],
					Bold:    strings.EqualFold(attrs["font-weight"], "bold") || parseNumber(attrs["font-weight"], 0) >= 600,
					Fill:    attrs["fill"],
					ClaimID: attrs["data-claim"],
				}
				current.X = parseNumber(attrs["x"], 0)
				current.Y = parseNumber(attrs["y"], 0)
				if transform := attrs["transform"]; transform != "" {
					current.Rotation = parseRotation(transform)
				}
			case "tspan":
				if inText {
					if spanSize := fontSize * scale; spanSize > 0 && (current.Size == 0 || spanSize < current.Size) {
						current.Size = spanSize
					}
					continue
				}
			case "rect", "circle", "ellipse":
				box := Box{
					MarkID:      firstNonEmpty(attrs["data-mark"], attrs["id"], attrs["class"]),
					Label:       attrs["data-label"],
					Fill:        attrs["fill"],
					Interactive: strings.Contains(attrs["class"], "dr-hotspot") || strings.EqualFold(attrs["data-dr-hit"], "true"),
					ClaimID:     attrs["data-claim"],
				}
				switch name {
				case "rect":
					box.X = parseNumber(attrs["x"], 0)
					box.Y = parseNumber(attrs["y"], 0)
					box.Width = parseNumber(attrs["width"], 0)
					box.Height = parseNumber(attrs["height"], 0)
				case "circle":
					radius := parseNumber(attrs["r"], 0)
					box.X = parseNumber(attrs["cx"], 0) - radius
					box.Y = parseNumber(attrs["cy"], 0) - radius
					box.Width, box.Height = radius*2, radius*2
				case "ellipse":
					rx, ry := parseNumber(attrs["rx"], 0), parseNumber(attrs["ry"], 0)
					box.X = parseNumber(attrs["cx"], 0) - rx
					box.Y = parseNumber(attrs["cy"], 0) - ry
					box.Width, box.Height = rx*2, ry*2
				}
				if box.Width > 0 && box.Height > 0 {
					geo.Boxes = append(geo.Boxes, box)
				}
			case "g":
				if strategy, ok := ParseStrategy(attrs["data-dr-strategy"]); ok && geo.Strategy == "" {
					geo.Strategy = strategy
				}
			}
		case xml.EndElement:
			if len(scales) > 1 {
				scales = scales[:len(scales)-1]
			}
			if len(fontSizes) > 1 {
				fontSizes = fontSizes[:len(fontSizes)-1]
			}
			if inText && depth == textDepth {
				current.Text = strings.Join(strings.Fields(textBuf.String()), " ")
				if current.Text != "" && current.Size > 0 {
					geo.Texts = append(geo.Texts, current)
				}
				inText = false
			}
			depth--
		case xml.CharData:
			if inText {
				textBuf.Write([]byte(element))
			}
		}
	}
	return geo, geo.HasViewBox
}

func attributeMap(attrs []xml.Attr) map[string]string {
	out := make(map[string]string, len(attrs))
	for _, attr := range attrs {
		out[strings.ToLower(attr.Name.Local)] = attr.Value
	}
	return out
}

func parseNumber(raw string, fallback float64) float64 {
	value := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(raw), "px"))
	if value == "" {
		return fallback
	}
	parsed, err := strconv.ParseFloat(value, 64)
	if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) {
		return fallback
	}
	return parsed
}

// parseFontSize resolves an SVG font-size attribute against its inherited
// parent size, handling px, %, em, rem, and pt units.
func parseFontSize(raw string, parent float64) float64 {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if trimmed == "" || trimmed == "inherit" {
		return parent
	}
	switch {
	case strings.HasSuffix(trimmed, "%"):
		if v, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(trimmed, "%")), 64); err == nil && !math.IsNaN(v) && !math.IsInf(v, 0) {
			if v <= 0 {
				return 1e-6
			}
			return parent * (v / 100.0)
		}
	case strings.HasSuffix(trimmed, "rem"):
		if v, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(trimmed, "rem")), 64); err == nil && !math.IsNaN(v) && !math.IsInf(v, 0) {
			if v <= 0 {
				return 1e-6
			}
			return 16.0 * v
		}
	case strings.HasSuffix(trimmed, "em"):
		if v, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(trimmed, "em")), 64); err == nil && !math.IsNaN(v) && !math.IsInf(v, 0) {
			if v <= 0 {
				return 1e-6
			}
			return parent * v
		}
	case strings.HasSuffix(trimmed, "pt"):
		if v, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(trimmed, "pt")), 64); err == nil && !math.IsNaN(v) && !math.IsInf(v, 0) {
			if v <= 0 {
				return 1e-6
			}
			return v * (4.0 / 3.0)
		}
	case strings.HasSuffix(trimmed, "px"):
		if v, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(trimmed, "px")), 64); err == nil && !math.IsNaN(v) && !math.IsInf(v, 0) {
			if v <= 0 {
				return 1e-6
			}
			return v
		}
	default:
		if v, err := strconv.ParseFloat(trimmed, 64); err == nil && !math.IsNaN(v) && !math.IsInf(v, 0) {
			if v <= 0 {
				return 1e-6
			}
			return v
		}
	}
	return parent
}

// transformScale multiplies every scale() factor and every matrix() axis scale in
// one transform attribute. Rotations and translations leave it at 1.
func transformScale(transform string) float64 {
	lower := strings.ToLower(strings.TrimSpace(transform))
	if lower == "" {
		return 1
	}
	factor := 1.0
	for _, call := range []string{"scale(", "matrix("} {
		rest := lower
		for {
			at := strings.Index(rest, call)
			if at < 0 {
				break
			}
			rest = rest[at+len(call):]
			end := strings.Index(rest, ")")
			if end < 0 {
				break
			}
			fields := strings.FieldsFunc(rest[:end], func(r rune) bool { return r == ' ' || r == ',' })
			if call == "scale(" {
				if len(fields) == 0 {
					break
				}
				first := math.Abs(parseNumber(fields[0], 1))
				second := first
				if len(fields) > 1 {
					second = math.Abs(parseNumber(fields[1], 1))
				}
				factor *= math.Min(first, second)
				continue
			}
			// matrix(a b c d e f): a and d are the axis scales.
			if len(fields) < 4 {
				break
			}
			factor *= math.Min(math.Abs(parseNumber(fields[0], 1)), math.Abs(parseNumber(fields[3], 1)))
		}
	}
	return factor
}

// parseRotation reads the angle of a `rotate(a[,cx,cy])` transform, which is the
// only transform that changes a label's bounding box.
func parseRotation(transform string) float64 {
	at := strings.Index(transform, "rotate(")
	if at < 0 {
		return 0
	}
	rest := transform[at+len("rotate("):]
	end := strings.Index(rest, ")")
	if end < 0 {
		return 0
	}
	fields := strings.FieldsFunc(rest[:end], func(r rune) bool { return r == ' ' || r == ',' })
	if len(fields) == 0 {
		return 0
	}
	return parseNumber(fields[0], 0)
}

// EffectiveScale is the factor the figure's type is scaled by at one viewport,
// ignoring page chrome. Use Options.ContentInset for the delivered value.
func EffectiveScale(strategy Strategy, intrinsicWidth, viewport float64) float64 {
	return EffectiveScaleWithin(strategy, intrinsicWidth, viewport, 0)
}

// EffectiveScaleWithin is EffectiveScale minus the horizontal page chrome the
// figure's content box sits inside.
func EffectiveScaleWithin(strategy Strategy, intrinsicWidth, viewport, inset float64) float64 {
	if intrinsicWidth <= 0 || viewport <= 0 {
		return 1
	}
	if strategy.PreservesIntrinsicWidth() {
		return 1
	}
	available := viewport - inset
	if available <= 0 {
		return 0
	}
	if available >= intrinsicWidth {
		return 1
	}
	return available / intrinsicWidth
}

// Check runs every geometry gate over one parsed figure.
func Check(geo Geometry, opts Options) Diagnostics {
	options := opts.withDefaults()
	diagnostics := Diagnostics{}
	if !geo.HasViewBox || geo.ViewBox[2] <= 0 || geo.ViewBox[3] <= 0 {
		diagnostics.Issues = append(diagnostics.Issues, Issue{
			Code: CodeNoViewBox, Chapter: geo.Chapter, Module: geo.Module, Figure: geo.FigureID,
			Detail: "the figure declares no usable viewBox, so no label geometry can be verified",
			Hint:   "Declare viewBox=\"0 0 <width> <height>\" in user units so Go can measure every label.",
		})
		return diagnostics
	}
	width, height := geo.ViewBox[2], geo.ViewBox[3]
	diagnostics.Issues = append(diagnostics.Issues, checkOverflow(geo, options, width, height)...)
	diagnostics.Issues = append(diagnostics.Issues, checkOverlap(geo, options)...)
	diagnostics.Issues = append(diagnostics.Issues, checkFontScale(geo, options)...)
	diagnostics.Issues = append(diagnostics.Issues, checkContrast(geo, options)...)
	diagnostics.Issues = append(diagnostics.Issues, checkTouchTargets(geo, options)...)
	sort.SliceStable(diagnostics.Issues, func(i, j int) bool {
		if diagnostics.Issues[i].Code != diagnostics.Issues[j].Code {
			return diagnostics.Issues[i].Code < diagnostics.Issues[j].Code
		}
		return diagnostics.Issues[i].Detail < diagnostics.Issues[j].Detail
	})
	return diagnostics
}

func checkOverflow(geo Geometry, opts Options, width, height float64) []Issue {
	issues := make([]Issue, 0)
	for _, text := range geo.Texts {
		x1, y1, x2, y2 := text.Bounds()
		switch {
		case x1 < -opts.EdgeTolerance:
			issues = append(issues, overflowIssue(geo, text, fmt.Sprintf("starts %.1fpx left of the viewBox (%q)", -x1, text.Text)))
		case x2 > width+opts.EdgeTolerance:
			issues = append(issues, overflowIssue(geo, text, fmt.Sprintf("ends at %.1fpx but the viewBox is %.1fpx wide (%q)", x2, width, text.Text)))
		case y1 < -opts.EdgeTolerance:
			issues = append(issues, overflowIssue(geo, text, fmt.Sprintf("starts %.1fpx above the viewBox (%q)", -y1, text.Text)))
		case y2 > height+opts.EdgeTolerance:
			issues = append(issues, overflowIssue(geo, text, fmt.Sprintf("baseline %.1f leaves the %.1fpx-tall viewBox (%q)", y2, height, text.Text)))
		}
	}
	return issues
}

func overflowIssue(geo Geometry, text TextMark, detail string) Issue {
	return Issue{
		Code: CodeTextOverflow, Chapter: geo.Chapter, Module: geo.Module, Figure: geo.FigureID,
		Mark: text.MarkID, Label: text.Text, ClaimID: text.ClaimID, Detail: detail,
		Hint: "Wrap, shorten, or re-place the label; every figure label is measured in Go before export.",
	}
}

func checkOverlap(geo Geometry, opts Options) []Issue {
	issues := make([]Issue, 0)
	boxes := make([][4]float64, len(geo.Texts))
	for i, text := range geo.Texts {
		x1, y1, x2, y2 := text.Bounds()
		boxes[i] = [4]float64{x1, y1, x2, y2}
	}
	tolerance := opts.OverlapTolerance
	for i := 0; i < len(geo.Texts); i++ {
		for j := i + 1; j < len(geo.Texts); j++ {
			overlapX := math.Min(boxes[i][2], boxes[j][2]) - math.Max(boxes[i][0], boxes[j][0])
			overlapY := math.Min(boxes[i][3], boxes[j][3]) - math.Max(boxes[i][1], boxes[j][1])
			if overlapX <= tolerance || overlapY <= tolerance {
				continue
			}
			issues = append(issues, Issue{
				Code: CodeTextOverlap, Chapter: geo.Chapter, Module: geo.Module, Figure: geo.FigureID,
				Mark:    geo.Texts[i].MarkID + "," + geo.Texts[j].MarkID,
				Label:   geo.Texts[i].Text + " ∩ " + geo.Texts[j].Text,
				ClaimID: firstNonEmpty(geo.Texts[i].ClaimID, geo.Texts[j].ClaimID),
				Detail: fmt.Sprintf("%q and %q overlap by %.1f×%.1fpx",
					geo.Texts[i].Text, geo.Texts[j].Text, overlapX, overlapY),
				Hint: "Re-place, wrap, or drop one label so two readers' labels never collide.",
			})
		}
	}
	return issues
}

func checkFontScale(geo Geometry, opts Options) []Issue {
	issues := make([]Issue, 0)
	intrinsic := geo.ViewBox[2]
	for _, viewport := range opts.Viewports {
		if geo.MinViewport > 0 && viewport < geo.MinViewport {
			continue
		}
		scale := EffectiveScaleWithin(geo.Strategy, intrinsic, viewport, opts.ContentInset)
		effective := opts.MinFontSize / scale
		for _, text := range geo.Texts {
			if text.Size >= effective-1e-9 {
				continue
			}
			issues = append(issues, Issue{
				Code: CodeFontTooSmall, Chapter: geo.Chapter, Module: geo.Module, Figure: geo.FigureID,
				Mark: text.MarkID, Label: text.Text, ClaimID: text.ClaimID,
				Detail: fmt.Sprintf("font-size %.1fpx on a %.0fpx viewBox renders at %.1fpx at a %.0fpx viewport (minimum %.0fpx)",
					text.Size, intrinsic, text.Size*scale, viewport, opts.MinFontSize),
				Hint: "Design the figure at the narrow width, or declare data-dr-strategy=\"scroll_with_overview\" so its type is never scaled down.",
			})
			break
		}
	}
	return issues
}

func checkContrast(geo Geometry, opts Options) []Issue {
	issues := make([]Issue, 0)
	background := opts.ResolveColor(opts.Background)
	if background == "" {
		return issues
	}
	for _, text := range geo.Texts {
		fill := opts.ResolveColor(text.Fill)
		if fill == "" {
			continue
		}
		ratio, ok := contrastRatio(fill, background)
		if !ok {
			continue
		}
		required := opts.MinContrast
		if text.Size >= 18.66 || (text.Bold && text.Size >= 14) {
			required = 3.0
		}
		if ratio+1e-9 >= required {
			continue
		}
		issues = append(issues, Issue{
			Code: CodeLowContrast, Chapter: geo.Chapter, Module: geo.Module, Figure: geo.FigureID,
			Mark: text.MarkID, Label: text.Text, ClaimID: text.ClaimID,
			Detail: fmt.Sprintf("%s on %s is %.2f:1, below the %.2f:1 WCAG AA floor (%q)", fill, background, ratio, required, text.Text),
			Hint:   "Use the ink or muted-ink token; the shipped palette keeps every figure label above WCAG AA.",
		})
	}
	return issues
}

func checkTouchTargets(geo Geometry, opts Options) []Issue {
	issues := make([]Issue, 0)
	for _, viewport := range opts.Viewports {
		if geo.MinViewport > 0 && viewport < geo.MinViewport {
			continue
		}
		scale := EffectiveScaleWithin(geo.Strategy, geo.ViewBox[2], viewport, opts.ContentInset)
		for _, box := range geo.Boxes {
			if !box.Interactive {
				continue
			}
			width, height := box.Width*scale, box.Height*scale
			if width+1e-9 >= opts.MinTouchTarget && height+1e-9 >= opts.MinTouchTarget {
				continue
			}
			issues = append(issues, Issue{
				Code: CodeTouchTooSmall, Chapter: geo.Chapter, Module: geo.Module, Figure: geo.FigureID,
				Mark: box.MarkID, Label: box.Label, ClaimID: box.ClaimID,
				Detail: fmt.Sprintf("hit target %.1f×%.1fpx at a %.0fpx viewport is below %.0fpx", width, height, viewport, opts.MinTouchTarget),
				Hint:   "Give every hotspot at least a 44×44px interactive box.",
			})
			break
		}
	}
	return issues
}

func parseHexColor(raw string) (string, bool) {
	value := strings.TrimSpace(strings.ToLower(raw))
	if !strings.HasPrefix(value, "#") {
		return "", false
	}
	hex := value[1:]
	switch len(hex) {
	case 3:
		return "#" + hex[:1] + hex[:1] + hex[1:2] + hex[1:2] + hex[2:3] + hex[2:3], true
	case 6:
		return value, true
	default:
		return "", false
	}
}

func parseRGBColor(raw string) string {
	inner := strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(raw), "rgb("), ")")
	fields := strings.FieldsFunc(inner, func(r rune) bool { return r == ',' || r == ' ' || r == '/' })
	if len(fields) < 3 {
		return ""
	}
	values := make([]int, 3)
	for i := 0; i < 3; i++ {
		parsed, err := strconv.ParseFloat(strings.TrimSpace(fields[i]), 64)
		if err != nil {
			return ""
		}
		values[i] = int(math.Round(math.Max(0, math.Min(255, parsed))))
	}
	return fmt.Sprintf("#%02x%02x%02x", values[0], values[1], values[2])
}

func contrastRatio(foreground, background string) (float64, bool) {
	fg, ok := relativeLuminance(foreground)
	if !ok {
		return 0, false
	}
	bg, ok := relativeLuminance(background)
	if !ok {
		return 0, false
	}
	high, low := math.Max(fg, bg), math.Min(fg, bg)
	return (high + 0.05) / (low + 0.05), true
}

func relativeLuminance(raw string) (float64, bool) {
	normalized, ok := parseHexColor(raw)
	if !ok {
		return 0, false
	}
	hex := normalized[1:]
	channels := make([]float64, 3)
	for i := 0; i < 3; i++ {
		value, err := strconv.ParseInt(hex[i*2:i*2+2], 16, 32)
		if err != nil {
			return 0, false
		}
		channel := float64(value) / 255
		if channel <= 0.03928 {
			channel /= 12.92
		} else {
			channel = math.Pow((channel+0.055)/1.055, 2.4)
		}
		channels[i] = channel
	}
	return 0.2126*channels[0] + 0.7152*channels[1] + 0.0722*channels[2], true
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}
