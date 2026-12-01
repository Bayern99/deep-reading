package bundle

import (
	"errors"
	"regexp"
	"strings"
)

// ErrHalfTranslated marks unglossed lowercase English mixed into Chinese prose.
var ErrHalfTranslated = errors.New("half-translated text")

var (
	purityCodeSpanRE = regexp.MustCompile("`[^`\\n]*`")
	purityURLRE      = regexp.MustCompile(`(?i)(?:https?://|www\.)\S+|[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`)
	purityGlossRE    = regexp.MustCompile(`\p{Han}[^()（）\n]{0,100}[（(][^()（）\n]{0,160}[）)]`)
	purityMixedRE    = regexp.MustCompile(`(?:\p{Han}[\s\p{P}]*([A-Za-z][A-Za-z0-9-]*)|([A-Za-z][A-Za-z0-9-]*)[\s\p{P}]*\p{Han})`)
)

var purityLowercaseUnits = map[string]bool{
	"g": true, "kg": true, "mg": true, "m": true, "cm": true, "mm": true, "km": true,
	"kb": true, "mb": true, "gb": true, "tb": true, "kw": true, "mw": true, "gw": true,
	"kwh": true, "hz": true, "khz": true, "mhz": true, "ghz": true, "ppm": true,
}

// UnglossedLowercaseLatin returns the first lowercase Latin token directly
// mixed into Han prose without a bilingual parenthetical gloss. Capitalized
// proper nouns, acronyms, alphanumeric names, URLs, code spans, and measurement
// units are intentionally accepted.
func UnglossedLowercaseLatin(text string) string {
	cleaned := purityCodeSpanRE.ReplaceAllString(text, "")
	cleaned = purityURLRE.ReplaceAllString(cleaned, "")
	cleaned = purityGlossRE.ReplaceAllString(cleaned, "")
	for _, match := range purityMixedRE.FindAllStringSubmatch(cleaned, -1) {
		word := match[1]
		if word == "" {
			word = match[2]
		}
		if word != strings.ToLower(word) || purityLowercaseUnits[word] {
			continue
		}
		return word
	}
	return ""
}
