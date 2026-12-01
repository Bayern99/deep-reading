package design

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"unicode"
)

// FingerprintPrefix marks a short, deterministic design fingerprint.
const FingerprintPrefix = "fp1:"

// Fingerprint hashes normalized parts into a stable short fingerprint. Choosing
// the same narrative spine or the same graphic in two chapters therefore
// produces the same fingerprint, which is exactly the collision we want to see.
func Fingerprint(parts ...string) string {
	normalized := make([]string, 0, len(parts))
	for _, part := range parts {
		normalized = append(normalized, NormalizeText(part))
	}
	sum := sha256.Sum256([]byte(strings.Join(normalized, "\x1f")))
	return FingerprintPrefix + hex.EncodeToString(sum[:8])
}

// NormalizeText lowercases, folds punctuation and whitespace, and strips
// diacritics-independent spacing so two editorial descriptions that differ only
// in formatting still collide honestly.
func NormalizeText(raw string) string {
	var b strings.Builder
	lastSpace := false
	for _, r := range strings.ToLower(strings.TrimSpace(raw)) {
		switch {
		case unicode.IsSpace(r):
			if !lastSpace {
				b.WriteRune(' ')
				lastSpace = true
			}
		case unicode.IsPunct(r), unicode.IsSymbol(r):
			continue
		default:
			b.WriteRune(r)
			lastSpace = false
		}
	}
	return strings.TrimSpace(b.String())
}

// SpineFingerprint returns the declared fingerprint, or a derived one over the
// normalized summary and beats.
func SpineFingerprint(spine Spine) string {
	if value := strings.TrimSpace(spine.Fingerprint); value != "" {
		return value
	}
	parts := append([]string{spine.Summary}, spine.Beats...)
	sum := Fingerprint(parts...)
	if sum == Fingerprint("") {
		return ""
	}
	return sum
}

// SignatureFingerprint returns the declared fingerprint, or a derived one over
// the graphic kind and its editorial description.
func SignatureFingerprint(signature Signature) string {
	if value := strings.TrimSpace(signature.Fingerprint); value != "" {
		return value
	}
	if strings.TrimSpace(signature.Kind) == "" && strings.TrimSpace(signature.Description) == "" {
		return ""
	}
	return Fingerprint(signature.Kind, signature.Description)
}

// SkeletonFingerprint joins one chapter's module skeletons into a stable
// fingerprint. An empty chapter has no fingerprint, so it never collides.
func SkeletonFingerprint(modules []string) string {
	skeletons := make([]string, 0, len(modules))
	for _, module := range modules {
		if trimmed := strings.TrimSpace(module); trimmed != "" {
			skeletons = append(skeletons, trimmed)
		}
	}
	if len(skeletons) == 0 {
		return ""
	}
	return Fingerprint(strings.Join(skeletons, "|"))
}

// PresentationSurface is the deterministic presentation-class surface of one
// brief: the chapter identity tokens and the graphic/rhythm decisions. It feeds
// only the presentation digest, never the semantic digest, so restyling a
// chapter can never invalidate the reviewed facts.
func (b Brief) PresentationSurface() string {
	if b.ArtDirection == nil {
		return ""
	}
	theme, _ := ResolveTheme(*b.ArtDirection)
	surface := struct {
		Paper       string `json:"paper"`
		Surface     string `json:"surface"`
		Ink         string `json:"ink"`
		Muted       string `json:"muted"`
		Accent      string `json:"accent"`
		AccentSoft  string `json:"accentSoft"`
		Density     string `json:"density"`
		Voice       string `json:"voice"`
		HeaderStyle string `json:"headerStyle"`
		Signature   string `json:"signatureKind"`
		Rhythm      string `json:"rhythm"`
		Genre       string `json:"genre"`
	}{
		Paper:       theme.Paper,
		Surface:     theme.Surface,
		Ink:         theme.Ink,
		Muted:       theme.Muted,
		Accent:      theme.Accent,
		AccentSoft:  theme.AccentSoft,
		Density:     theme.Density,
		Voice:       theme.Voice,
		HeaderStyle: theme.HeaderStyle,
		Signature:   NormalizeText(b.Signature.Kind),
		Rhythm:      NormalizeText(rhythmText(b.Rhythm)),
		Genre:       NormalizeText(b.Genre),
	}
	raw, err := json.Marshal(surface)
	if err != nil {
		return ""
	}
	return string(raw)
}

func rhythmText(rhythm Rhythm) string {
	if strings.TrimSpace(rhythm.Summary) != "" {
		return rhythm.Summary
	}
	parts := make([]string, 0, len(rhythm.Sections))
	for _, section := range rhythm.Sections {
		parts = append(parts, strings.Join([]string{section.Heading, section.Pace, section.Medium}, " "))
	}
	return strings.Join(parts, " | ")
}

// ArtDirectionDigest fingerprints the resolved presentation tokens so a visual
// review can record exactly which chapter look it approved.
func ArtDirectionDigest(brief Brief) string {
	if brief.ArtDirection == nil {
		return ""
	}
	theme, _ := ResolveTheme(*brief.ArtDirection)
	sum := sha256.Sum256([]byte(strings.Join([]string{
		theme.Paper, theme.Surface, theme.Ink, theme.Muted, theme.Accent,
		theme.AccentSoft, theme.Density, theme.Voice, theme.HeaderStyle,
	}, "|")))
	return hex.EncodeToString(sum[:8])
}

// ThemeCSS renders the validated chapter tokens scoped strictly to one chapter
// container. Only enum values and parsed hex colors reach the stylesheet, so a
// brief can never inject a URL, an expression, or a declaration.
func ThemeCSS(selector string, theme Theme) string {
	var b strings.Builder
	b.WriteString(selector + "{")
	writeVar := func(name, value string) {
		if _, err := ParseColor(value); err != nil {
			return
		}
		b.WriteString("--" + name + ":" + value + ";")
	}
	writeVar("paper", theme.Paper)
	writeVar("surface", theme.Surface)
	writeVar("ink", theme.Ink)
	writeVar("muted", theme.Muted)
	writeVar("accent", theme.Accent)
	writeVar("accent-soft", theme.AccentSoft)
	b.WriteString("}")
	switch theme.Voice {
	case VoiceEditorialSans:
		b.WriteString(selector + "{--serif:var(--sans);}")
	case VoiceLiterary:
		b.WriteString(selector + " h1," + selector + " h2," + selector + " .dr-quote blockquote{letter-spacing:.01em;}")
	}
	switch theme.Density {
	case DensityAiry:
		b.WriteString(selector + " .dr-text," + selector + " p{line-height:1.95;}")
		b.WriteString(selector + " .dr-module{margin:3.25rem 0 4rem;}")
	case DensityCompact:
		b.WriteString(selector + " .dr-text," + selector + " p{line-height:1.68;}")
		b.WriteString(selector + " .dr-module{margin:2.25rem 0 2.75rem;}")
	}
	switch theme.HeaderStyle {
	case HeaderBanner:
		b.WriteString(selector + " .dr-module-meta{padding:.35rem .6rem;background:var(--surface);border-left:3px solid var(--accent);border-radius:4px;}")
	case HeaderPlain:
		b.WriteString(selector + " .dr-module-meta{color:var(--accent);}")
	}
	return b.String()
}
