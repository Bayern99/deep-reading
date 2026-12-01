package design

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Theme is the resolved chapter visual identity: every optional artDirection
// token filled with the book default, so contrast is always measured on the
// values a reader actually receives.
type Theme struct {
	Paper           string `json:"paper"`
	Surface         string `json:"surface"`
	Ink             string `json:"ink"`
	Muted           string `json:"muted"`
	Accent          string `json:"accent"`
	AccentSoft      string `json:"accentSoft"`
	Density         string `json:"density"`
	Voice           string `json:"voice"`
	HeaderStyle     string `json:"headerStyle"`
	InkOnPaper      string `json:"inkOnPaper"`
	InkOnSurface    string `json:"inkOnSurface"`
	MutedOnPaper    string `json:"mutedOnPaper"`
	AccentOnPaper   string `json:"accentOnPaper"`
	AccentOnSurface string `json:"accentOnSurface"`
}

// Book default tokens. They mirror internal/export/style.go's :root block; a
// chapter brief may override any of them inside the WCAG AA bound.
const (
	DefaultPaper      = "#faf8f5"
	DefaultSurface    = "#f2eee8"
	DefaultInk        = "#1c1b18"
	DefaultMuted      = "#716c63"
	DefaultAccent     = "#866e5d"
	DefaultAccentSoft = "#eadcc6"
)

// WCAG AA contrast thresholds.
const (
	BodyContrastThreshold = 4.5
	UIContrastThreshold   = 3.0
)

// ResolveTheme fills defaults, validates enum tokens and hex colors, and
// returns the resolved theme. Malformed tokens produce INVALID_THEME_TOKEN
// issues instead of silently falling back.
func ResolveTheme(direction ArtDirection) (Theme, []*Issue) {
	issues := []*Issue{}
	theme := Theme{
		Paper:       orDefault(direction.Paper, DefaultPaper),
		Surface:     orDefault(direction.Surface, DefaultSurface),
		Ink:         orDefault(direction.Ink, DefaultInk),
		Muted:       orDefault(direction.Muted, DefaultMuted),
		Accent:      orDefault(direction.Accent, DefaultAccent),
		AccentSoft:  orDefault(direction.AccentSoft, DefaultAccentSoft),
		Density:     orDefault(direction.Density, DensityEditorial),
		Voice:       orDefault(direction.Voice, VoiceSerif),
		HeaderStyle: orDefault(direction.HeaderStyle, HeaderRule),
	}
	for _, token := range []struct {
		name  string
		value string
	}{
		{"artDirection/paper", theme.Paper},
		{"artDirection/surface", theme.Surface},
		{"artDirection/ink", theme.Ink},
		{"artDirection/muted", theme.Muted},
		{"artDirection/accent", theme.Accent},
		{"artDirection/accentSoft", theme.AccentSoft},
	} {
		if _, err := ParseColor(token.value); err != nil {
			issues = append(issues, &Issue{
				Code:    "INVALID_THEME_TOKEN",
				Path:    token.name,
				Message: fmt.Sprintf("%s is not a #rgb or #rrggbb color: %v", token.name, err),
				Hint:    "Use a bounded hex color such as #1c1b18; chapter themes may not use named colors, alpha, or CSS expressions.",
			})
		}
	}
	for _, token := range []struct {
		name    string
		value   string
		allowed []string
	}{
		{"artDirection/density", theme.Density, []string{DensityAiry, DensityEditorial, DensityCompact}},
		{"artDirection/voice", theme.Voice, []string{VoiceSerif, VoiceEditorialSans, VoiceLiterary}},
		{"artDirection/headerStyle", theme.HeaderStyle, []string{HeaderRule, HeaderBanner, HeaderPlain}},
	} {
		if !contains(token.allowed, token.value) {
			issues = append(issues, &Issue{
				Code:    "INVALID_THEME_TOKEN",
				Path:    token.name,
				Message: fmt.Sprintf("%s value %q is outside the bounded set [%s]", token.name, token.value, strings.Join(token.allowed, ", ")),
				Hint:    "Chapter identity may vary only inside the bounded D5 token set.",
			})
		}
	}
	if len(issues) > 0 {
		return theme, issues
	}
	ratios, err := themeRatios(theme)
	if err == nil {
		theme.InkOnPaper = ratios.inkOnPaper
		theme.InkOnSurface = ratios.inkOnSurface
		theme.MutedOnPaper = ratios.mutedOnPaper
		theme.AccentOnPaper = ratios.accentOnPaper
		theme.AccentOnSurface = ratios.accentOnSurface
	}
	return theme, issues
}

// ValidateContrast checks the resolved chapter tokens against WCAG AA. Body ink
// must reach 4.5:1 on paper and surface, muted text 4.5:1 on paper, and the
// accent 3.0:1 on paper and surface for controls and marks.
func ValidateContrast(theme Theme) []*Issue {
	issues := []*Issue{}
	ratios, err := themeRatios(theme)
	if err != nil {
		return []*Issue{{
			Code:    "INVALID_THEME_TOKEN",
			Path:    "artDirection",
			Message: err.Error(),
			Hint:    "Use #rgb or #rrggbb tokens.",
		}}
	}
	check := func(foregroundToken, foreground, backgroundToken, background, ratio string, threshold float64) {
		value, parseErr := strconv.ParseFloat(strings.TrimSuffix(ratio, ":1"), 64)
		if parseErr != nil {
			return
		}
		if value+1e-9 < threshold {
			issues = append(issues, &Issue{
				Code:    "THEME_CONTRAST_TOO_LOW",
				Path:    "artDirection/" + foregroundToken,
				Message: fmt.Sprintf("%s %s on %s %s measures %s, below the required %.1f:1", foregroundToken, foreground, backgroundToken, background, ratio, threshold),
				Hint:    fmt.Sprintf("Adjust the chapter token so %s on %s reaches at least %.1f:1; the book frame and body legibility baseline are immutable.", foregroundToken, backgroundToken, threshold),
			})
		}
	}
	check("ink", theme.Ink, "paper", theme.Paper, ratios.inkOnPaper, BodyContrastThreshold)
	check("ink", theme.Ink, "surface", theme.Surface, ratios.inkOnSurface, BodyContrastThreshold)
	check("muted", theme.Muted, "paper", theme.Paper, ratios.mutedOnPaper, BodyContrastThreshold)
	check("accent", theme.Accent, "paper", theme.Paper, ratios.accentOnPaper, UIContrastThreshold)
	check("accent", theme.Accent, "surface", theme.Surface, ratios.accentOnSurface, UIContrastThreshold)
	return issues
}

// Color is one parsed sRGB color.
type Color struct {
	R, G, B uint8
}

// ParseColor parses #rgb and #rrggbb. Alpha and CSS expressions are rejected:
// the compiler measures exact token pairs, not composited browser output.
func ParseColor(raw string) (Color, error) {
	value := strings.TrimSpace(raw)
	if !strings.HasPrefix(value, "#") {
		return Color{}, fmt.Errorf("missing # prefix")
	}
	digits := value[1:]
	switch len(digits) {
	case 3:
		var expanded strings.Builder
		for _, r := range digits {
			expanded.WriteRune(r)
			expanded.WriteRune(r)
		}
		digits = expanded.String()
	case 6:
	default:
		return Color{}, fmt.Errorf("expected 3 or 6 hex digits, got %d", len(digits))
	}
	parsed, err := strconv.ParseUint(digits, 16, 32)
	if err != nil {
		return Color{}, fmt.Errorf("not hexadecimal")
	}
	return Color{R: uint8(parsed >> 16), G: uint8(parsed >> 8), B: uint8(parsed)}, nil
}

// RelativeLuminance implements WCAG 2.x relative luminance.
func RelativeLuminance(color Color) float64 {
	channel := func(value uint8) float64 {
		ratio := float64(value) / 255
		if ratio <= 0.03928 {
			return ratio / 12.92
		}
		return math.Pow((ratio+0.055)/1.055, 2.4)
	}
	return 0.2126*channel(color.R) + 0.7152*channel(color.G) + 0.0722*channel(color.B)
}

// ContrastRatio returns (lighter + 0.05) / (darker + 0.05).
func ContrastRatio(first, second string) (float64, error) {
	a, err := ParseColor(first)
	if err != nil {
		return 0, err
	}
	b, err := ParseColor(second)
	if err != nil {
		return 0, err
	}
	lighter, darker := RelativeLuminance(a), RelativeLuminance(b)
	if lighter < darker {
		lighter, darker = darker, lighter
	}
	return (lighter + 0.05) / (darker + 0.05), nil
}

// RatioString renders a stable, human-readable ratio such as "15.32:1".
func RatioString(ratio float64) string {
	return strconv.FormatFloat(math.Round(ratio*100)/100, 'f', 2, 64) + ":1"
}

type themeContrast struct {
	inkOnPaper, inkOnSurface, mutedOnPaper, accentOnPaper, accentOnSurface string
}

func themeRatios(theme Theme) (themeContrast, error) {
	pair := func(fg, bg string) (string, error) {
		ratio, err := ContrastRatio(fg, bg)
		if err != nil {
			return "", fmt.Errorf("contrast %s on %s: %w", fg, bg, err)
		}
		return RatioString(ratio), nil
	}
	var out themeContrast
	var err error
	if out.inkOnPaper, err = pair(theme.Ink, theme.Paper); err != nil {
		return themeContrast{}, err
	}
	if out.inkOnSurface, err = pair(theme.Ink, theme.Surface); err != nil {
		return themeContrast{}, err
	}
	if out.mutedOnPaper, err = pair(theme.Muted, theme.Paper); err != nil {
		return themeContrast{}, err
	}
	if out.accentOnPaper, err = pair(theme.Accent, theme.Paper); err != nil {
		return themeContrast{}, err
	}
	if out.accentOnSurface, err = pair(theme.Accent, theme.Surface); err != nil {
		return themeContrast{}, err
	}
	return out, nil
}

func orDefault(value, fallback string) string {
	if trimmed := strings.TrimSpace(value); trimmed != "" {
		return trimmed
	}
	return fallback
}

func contains(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
