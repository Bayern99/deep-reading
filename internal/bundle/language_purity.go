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
	purityMixedRE    = regexp.MustCompile(`(?:\p{Han}[\s\p{Zs}\p{P}]*([A-Za-z][A-Za-z0-9-]*)|([A-Za-z][A-Za-z0-9-]*)[\s\p{Zs}\p{P}]*\p{Han})`)
	// A number followed by a Latin word inside Chinese prose is the canonical
	// half-translation shape ("20 million credits", including NBSP or glued
	// digits): the Latin word is separated from the Han text by digits and
	// optional Unicode spaces, so the adjacency rule above never sees it.
	purityDigitPhraseRE = regexp.MustCompile(`[0-9][0-9.,_]*[\s\p{Zs}]*([A-Za-z][A-Za-z0-9-]*)`)
	purityHanRE         = regexp.MustCompile(`\p{Han}`)
)

// purityLowercaseUnits are measurement and storage units that legitimately stay
// in Latin form inside Chinese prose.
var purityLowercaseUnits = map[string]bool{
	"g": true, "kg": true, "mg": true, "m": true, "cm": true, "mm": true, "km": true,
	"kb": true, "mb": true, "gb": true, "tb": true, "kw": true, "mw": true, "gw": true,
	"kwh": true, "hz": true, "khz": true, "mhz": true, "ghz": true, "ppm": true,
	"px": true, "pt": true, "em": true, "rem": true, "ms": true, "ns": true, "bis": true,
	"dpi": true, "fps": true, "mbps": true, "gbps": true, "kbps": true, "ml": true,
	"cl": true, "dl": true, "ha": true, "kgf": true, "sqft": true,
}

// purityShortCodes are lowercase or mixed-case technical tokens that are neither
// English prose nor units: a specification name or file format stays as-is.
var purityShortCodes = map[string]bool{
	"sha": true, "md5": true, "sha256": true, "sha512": true, "utf": true, "ascii": true,
	"css": true, "svg": true, "html": true, "json": true, "yaml": true, "toml": true,
	"http": true, "https": true, "url": true, "uri": true, "xml": true, "csv": true,
	"pdf": true, "epub": true, "api": true, "cpu": true, "gpu": true, "ssd": true,
	"id": true, "uuid": true, "q": true,
}

// UnglossedLowercaseLatin returns the first lowercase Latin token directly
// mixed into Han prose without a bilingual parenthetical gloss. Capitalized
// proper nouns, acronyms, alphanumeric names, URLs, code spans, measurement
// units, short technical codes, and English words that carry no Han context are
// intentionally accepted.
func UnglossedLowercaseLatin(text string) string {
	cleaned := purityCodeSpanRE.ReplaceAllString(text, "")
	cleaned = purityURLRE.ReplaceAllString(cleaned, "")
	cleaned = purityGlossRE.ReplaceAllString(cleaned, "")
	for _, match := range purityMixedRE.FindAllStringSubmatch(cleaned, -1) {
		word := match[1]
		if word == "" {
			word = match[2]
		}
		if word != strings.ToLower(word) || purityLowercaseUnits[word] || purityShortCodes[word] {
			continue
		}
		// A hyphenated technical token such as sha-256 is named by its stem.
		if stem, _, ok := strings.Cut(word, "-"); ok && (purityShortCodes[stem] || purityLowercaseUnits[stem]) {
			continue
		}
		return word
	}
	// Digit-separated English inside Han prose: "经审阅的承诺总额为 20 million
	// credits。" A text without Han is an original English quotation or a code
	// value, not a half translation, so the digit rule never fires there.
	if !purityHanRE.MatchString(cleaned) {
		return ""
	}
	for _, match := range purityDigitPhraseRE.FindAllStringSubmatch(cleaned, -1) {
		word := match[1]
		if len(word) < 3 || word != strings.ToLower(word) {
			continue
		}
		if purityLowercaseUnits[word] || purityShortCodes[word] {
			continue
		}
		return word
	}
	return ""
}
