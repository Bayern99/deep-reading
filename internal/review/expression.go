package review

import (
	"regexp"
	"sort"
	"strings"

	"deepread/internal/bundle"
)

// Slots let one expression table drive every language, the compiled v3
// fallback, and the citation map from one figure. A corrected claim therefore
// updates every wording that quotes it.
var slotRE = regexp.MustCompile(`\{\{\s*(claim|calc|evidence|media|relation|title|value)\s*:\s*([A-Za-z0-9_.:+-]+)\s*\}\}`)

const maxSlotDepth = 6

// ResolveContext resolves one record's expressions in one language. Wording that
// quotes a computed value or a corrected figure is expanded from the Go-computed
// value, never retyped by hand.
type ResolveContext struct {
	Record       Record
	Lang         string
	Blocks       map[string]bundle.Block
	Computations map[string]Computed
}

// NewResolveContext builds a resolver for lang over an already-validated record.
func NewResolveContext(record Record, lang string, blocks []bundle.Block, computations []Computed) ResolveContext {
	byID := make(map[string]bundle.Block, len(blocks))
	for _, block := range blocks {
		byID[block.ID] = block
	}
	computed := make(map[string]Computed, len(computations))
	for _, item := range computations {
		computed[item.ID] = item
	}
	if strings.TrimSpace(lang) == "" {
		lang = record.PrimaryLang()
	}
	return ResolveContext{Record: record, Lang: lang, Blocks: byID, Computations: computed}
}

// Text resolves id in the context language, expanding slots. The second result
// reports whether anything resolvable was found.
func (c ResolveContext) Text(id string) (string, bool) {
	return c.text(id, 0)
}

func (c ResolveContext) text(id string, depth int) (string, bool) {
	if depth > maxSlotDepth {
		return "", false
	}
	expression, ok := c.Record.ExpressionFor(id)
	if !ok {
		return "", false
	}
	lang, entry, found := pickLang(expression, c.Lang, c.Record.PrimaryLang())
	if !found {
		return "", false
	}
	_ = lang
	raw := strings.TrimSpace(entry.Text)
	if raw == "" && strings.TrimSpace(entry.BlockRef) != "" {
		if block, exists := c.Blocks[strings.TrimSpace(entry.BlockRef)]; exists {
			raw = block.Text
		}
	}
	if raw == "" {
		raw = strings.TrimSpace(entry.Template)
	}
	if raw == "" {
		return "", false
	}
	return c.expand(raw, depth), true
}

// TextOr resolves id, falling back to the supplied literal.
func (c ResolveContext) TextOr(id, fallback string) string {
	if text, ok := c.Text(id); ok && strings.TrimSpace(text) != "" {
		return text
	}
	return fallback
}

func (c ResolveContext) expand(raw string, depth int) string {
	return slotRE.ReplaceAllStringFunc(raw, func(match string) string {
		groups := slotRE.FindStringSubmatch(match)
		if len(groups) != 3 {
			return match
		}
		kind := groups[1]
		ref := strings.TrimSpace(groups[2])
		switch kind {
		case "claim":
			if text, ok := c.text("claim:"+ref, depth+1); ok {
				return text
			}
			if claim, ok := c.Record.ClaimByID(ref); ok {
				return firstNonEmpty(claim.Meaning.Subject, ref)
			}
		case "calc":
			if computed, ok := c.Computations[ref]; ok {
				return computed.Display
			}
		case "evidence":
			if evidence, ok := c.Record.EvidenceByID(ref); ok {
				if strings.TrimSpace(evidence.Excerpt) != "" {
					return evidence.Excerpt
				}
				if block, ok := c.Blocks[evidence.BlockID]; ok {
					return block.Text
				}
			}
		case "media":
			if text, ok := c.text("media:"+ref, depth+1); ok {
				return text
			}
		case "relation":
			if text, ok := c.text("relation:"+ref, depth+1); ok {
				return text
			}
		case "title":
			if text, ok := c.text("title:"+ref, depth+1); ok {
				return text
			}
		case "value":
			if claim, ok := c.Record.ClaimByID(ref); ok {
				if value := ClaimValueDisplay(claim, c.Lang); value != "" {
					return value
				}
			}
		}
		return match
	})
}

// UnresolvedSlots returns every slot reference in id's expression that cannot be
// resolved, so a typo is reported instead of rendering a literal `{{...}}`.
func (c ResolveContext) UnresolvedSlots(id string) []string {
	expression, ok := c.Record.ExpressionFor(id)
	if !ok {
		return nil
	}
	_, entry, found := pickLang(expression, c.Lang, c.Record.PrimaryLang())
	if !found {
		return nil
	}
	raw := entry.Text
	if strings.TrimSpace(raw) == "" {
		raw = entry.Template
	}
	var missing []string
	for _, match := range slotRE.FindAllStringSubmatch(raw, -1) {
		kind, ref := match[1], strings.TrimSpace(match[2])
		resolved := false
		switch kind {
		case "claim", "relation", "title", "media":
			_, resolved = c.text(kind+":"+ref, 1)
		case "calc":
			_, resolved = c.Computations[ref]
		case "evidence":
			_, resolved = c.Record.EvidenceByID(ref)
		case "value":
			if claim, ok := c.Record.ClaimByID(ref); ok {
				resolved = ClaimValueDisplay(claim, c.Lang) != ""
			}
		}
		if !resolved {
			missing = append(missing, match[0])
		}
	}
	return missing
}

// pickLang applies the deterministic language fallback chain: exact tag, base
// language, record primary, English, then any declared language in sorted order.
func pickLang(expression Expression, wanted, primary string) (string, ExpressionText, bool) {
	if len(expression.Langs) == 0 {
		return "", ExpressionText{}, false
	}
	candidates := []string{wanted}
	if base := baseLang(wanted); base != "" && base != wanted {
		candidates = append(candidates, base)
	}
	if primary != "" && primary != wanted {
		candidates = append(candidates, primary)
	}
	candidates = append(candidates, "en")
	for _, candidate := range candidates {
		if candidate == "" {
			continue
		}
		if entry, ok := expression.Langs[candidate]; ok {
			return candidate, entry, true
		}
		for lang, entry := range expression.Langs {
			if strings.EqualFold(lang, candidate) {
				return lang, entry, true
			}
		}
	}
	langs := expression.DeclaredLangList()
	if len(langs) == 0 {
		return "", ExpressionText{}, false
	}
	return langs[0], expression.Langs[langs[0]], true
}

func baseLang(lang string) string {
	if index := strings.IndexAny(lang, "-_"); index > 0 {
		return lang[:index]
	}
	return lang
}

// DeclaredLangList returns the expression's languages in sorted order.
func (e Expression) DeclaredLangList() []string {
	out := make([]string, 0, len(e.Langs))
	for lang := range e.Langs {
		out = append(out, lang)
	}
	sort.Strings(out)
	return out
}
