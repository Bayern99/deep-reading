// Package viz is DeepRead's deterministic graphics layer (ADR 0008 §5, §9, §10).
//
// It owns four things, all in 100% pure Go with the standard library only:
//
//   - conservative text measurement for the shipped system font stacks, so a
//     label's bounding box is known before a browser ever opens the file;
//   - a compile-time SVG/figure geometry checker (overflow, overlap, scaled
//     type size, WCAG AA contrast, touch-target size);
//   - the declarative Plot grammar, its comparability/meaning guardrails, and a
//     pure-Go SVG compiler;
//   - a deterministic layered Diagram layout with a dedicated feedback-edge lane,
//     plus AnnotatedImage and faithful multi-column metric tables.
//
// Nothing in this package renders in a browser, calls out to a font server, or
// depends on a C library: the EPL-2.0 elk-go port is deliberately not vendored.
package viz

import (
	"math"
	"strings"
)

// SafetyMargin covers kerning and fallback-font substitution differences. It is
// the same 4% policy the #21–#27 counterexample fixtures are written against.
const SafetyMargin = 1.04

// WidthEM returns the conservative advance width of s in em units.
//
// The table is deliberately generous: a label that fits here fits in every
// system font stack the reader ships (full-width CJK plus proportional Latin).
func WidthEM(s string) float64 {
	total := 0.0
	for _, r := range s {
		total += emWidth(r)
	}
	return total
}

// WidthPX returns the conservative rendered width of s at fontSize pixels.
func WidthPX(s string, fontSize float64) float64 {
	if fontSize <= 0 {
		fontSize = 14
	}
	return WidthEM(s) * fontSize * SafetyMargin
}

func emWidth(r rune) float64 {
	switch {
	case r == ' ' || r == '\t':
		return 0.36
	case r >= 0x2E80 && r <= 0x9FFF: // CJK radicals, CJK, kana, hangul
		return 1.0
	case r >= 'A' && r <= 'Z':
		return 0.72
	case r >= 'a' && r <= 'z':
		return 0.58
	case r >= '0' && r <= '9':
		return 0.6
	case r >= 0x2000 && r <= 0x206F: // general punctuation, quotes, dashes
		return 0.45
	case r >= 0x3000 && r <= 0x303F: // CJK punctuation
		return 1.0
	case r >= 0xFF00 && r <= 0xFFEF: // half/full-width forms
		return 1.0
	case r >= 0xAC00 && r <= 0xD7A3: // hangul syllables
		return 1.0
	default:
		return 0.62
	}
}

// LineHeight is the conservative line box height of one measured line.
func LineHeight(fontSize float64) float64 {
	if fontSize <= 0 {
		fontSize = 14
	}
	return math.Round(fontSize*1.35*100) / 100
}

// Measure describes one text block measured at a font size.
type Measure struct {
	Width  float64
	Height float64
	Lines  []string
}

// MeasureText measures s at fontSize on a single line.
func MeasureText(s string, fontSize float64) Measure {
	return Measure{Width: WidthPX(s, fontSize), Height: LineHeight(fontSize), Lines: []string{s}}
}

// Wrap breaks s so every line stays inside maxWidth at fontSize. Latin text
// breaks on spaces, CJK text breaks between characters, and a single token that
// cannot fit is broken by runes so an overflowing label is impossible.
func Wrap(s string, maxWidth, fontSize float64) []string {
	text := strings.TrimSpace(s)
	if text == "" {
		return nil
	}
	if maxWidth <= 0 {
		return []string{text}
	}
	lines := make([]string, 0, 3)
	current := ""
	flush := func() {
		if strings.TrimSpace(current) != "" {
			lines = append(lines, strings.TrimSpace(current))
		}
		current = ""
	}
	appendToken := func(token string) {
		if current == "" {
			current = token
			return
		}
		separator := " "
		// CJK text wraps between characters without inserting a space, so a
		// wrapped label keeps the reader's wording exactly.
		if endsCJK(current) && startsCJK(token) {
			separator = ""
		}
		candidate := current + separator + token
		if WidthPX(candidate, fontSize) <= maxWidth {
			current = candidate
			return
		}
		flush()
		current = token
	}
	for _, token := range splitWrapTokens(text) {
		if WidthPX(token, fontSize) <= maxWidth {
			appendToken(token)
			continue
		}
		// A token that cannot fit on one line is broken at rune boundaries so a
		// long identifier, URL, or CJK run never overflows its box.
		flush()
		piece := ""
		for _, r := range token {
			if WidthPX(piece+string(r), fontSize) > maxWidth && piece != "" {
				lines = append(lines, piece)
				piece = string(r)
				continue
			}
			piece += string(r)
		}
		current = piece
	}
	flush()
	if len(lines) == 0 {
		return []string{text}
	}
	return lines
}

// splitWrapTokens splits s into wrapping tokens: space-delimited words for Latin
// text, single characters for CJK runs.
func splitWrapTokens(s string) []string {
	tokens := make([]string, 0, 16)
	var latin strings.Builder
	flushLatin := func() {
		if latin.Len() > 0 {
			tokens = append(tokens, latin.String())
			latin.Reset()
		}
	}
	for _, r := range s {
		if isCJK(r) || r == '　' {
			flushLatin()
			tokens = append(tokens, string(r))
			continue
		}
		if r == ' ' || r == '\t' {
			flushLatin()
			continue
		}
		latin.WriteRune(r)
	}
	flushLatin()
	return tokens
}

func startsCJK(s string) bool {
	for _, r := range s {
		return isCJK(r)
	}
	return false
}

func endsCJK(s string) bool {
	runes := []rune(s)
	if len(runes) == 0 {
		return false
	}
	return isCJK(runes[len(runes)-1])
}

func isCJK(r rune) bool {
	return (r >= 0x2E80 && r <= 0x9FFF) || (r >= 0xAC00 && r <= 0xD7A3) || (r >= 0xFF00 && r <= 0xFFEF) || (r >= 0x3000 && r <= 0x303F)
}

// WrapBlocks wraps s into at most maxLines lines, ellipsizing the last line when
// the text still does not fit. It never returns a line wider than maxWidth.
func WrapBlocks(s string, maxWidth, fontSize float64, maxLines int) []string {
	lines := Wrap(s, maxWidth, fontSize)
	if maxLines <= 0 || len(lines) <= maxLines {
		return lines
	}
	kept := append([]string(nil), lines[:maxLines]...)
	kept[maxLines-1] = Ellipsize(strings.Join(lines[maxLines-1:], " "), maxWidth, fontSize)
	return kept
}

// Ellipsize shortens s to maxWidth, appending an ellipsis when it had to cut.
func Ellipsize(s string, maxWidth, fontSize float64) string {
	if WidthPX(s, fontSize) <= maxWidth {
		return s
	}
	ellipsis := "…"
	available := maxWidth - WidthPX(ellipsis, fontSize)
	if available <= 0 {
		return ellipsis
	}
	var out strings.Builder
	for _, r := range s {
		if WidthPX(out.String()+string(r), fontSize) > available {
			break
		}
		out.WriteRune(r)
	}
	return strings.TrimSpace(out.String()) + ellipsis
}

// Fits reports whether a single-line label starting at x stays inside width.
func Fits(text string, x, fontSize, width float64) bool {
	return x >= 0 && x+WidthPX(text, fontSize) <= width
}
