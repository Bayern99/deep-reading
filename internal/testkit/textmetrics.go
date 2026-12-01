// Package testkit provides purely synthetic DeepRead fixtures and registry
// metadata for the #21–#27 counterexample suite.
//
// Rules for anything in this package:
//   - No real periodical prose, no real images, no private URLs, and no
//     machine-specific paths (checked by scripts/check_distribution.py and by
//     TestCounterexampleRegistryHygiene).
//   - Every fixture goes through the normal bundle/view/translation entry
//     points, so a counterexample exercises the shipped code path rather than a
//     hand-written HTML string.
//   - Fixtures never import internal/export: tests in package export import
//     this package, so the dependency direction must stay one-way.
package testkit

// conservativeEmWidth returns a deliberately generous advance width in em
// units for r. The table exists so a fixture can prove a label overflows its
// viewBox without a browser: it mirrors the conservative measurement policy
// adopted by ADR 0008 §5 (full-width CJK plus Latin metrics, Go-only).
func conservativeEmWidth(r rune) float64 {
	switch {
	case r == ' ':
		return 0.36
	case r >= 0x2E80: // CJK radicals, CJK, kana, hangul, full-width forms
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
	default:
		return 0.62
	}
}

// TextWidthEM returns the conservative total advance width of s in em units.
func TextWidthEM(s string) float64 {
	total := 0.0
	for _, r := range s {
		total += conservativeEmWidth(r)
	}
	return total
}

// TextWidthPX returns the conservative rendered width of s at fontSize pixels.
// A 4% safety margin covers kerning and fallback-font substitution differences.
func TextWidthPX(s string, fontSize float64) float64 {
	return TextWidthEM(s) * fontSize * 1.04
}

// TextFitsViewBox reports whether a single-line label drawn at x with the given
// font size stays inside a viewBox of viewBoxWidth pixels.
func TextFitsViewBox(text string, x, fontSize, viewBoxWidth float64) bool {
	return x >= 0 && x+TextWidthPX(text, fontSize) <= viewBoxWidth
}
