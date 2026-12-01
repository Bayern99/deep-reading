package export

// Whole-book Issue Map (本期地图) — the book-level reading entrance (ADR 0008 §6;
// #36 S2).
//
// A book is not a flat list of chapters. The entrance groups chapters by their
// section, and gives every flagship chapter its own visual identity before the
// reader opens chapter one: an accent swatch from the chapter's validated
// art direction, a deterministic signature thumbnail (pure inline SVG derived
// from the chapter's signature fingerprint, never an external URL), and the
// reader question the piece answers. Standard and read-only chapters stay
// compact tier entries with the same working, keyboard-navigable links, so the
// unified reader state machine (#21) keeps one navigation contract.

import (
	"crypto/sha256"
	"fmt"
	"strconv"
	"strings"

	"deepread/internal/bundle"
)

type issueMapLabels struct {
	title       string
	lede        string
	flagship    string
	standard    string
	readOnly    string
	question    string
	signature   string
	chapterMark string
}

func issueLabels(lang string) issueMapLabels {
	lower := strings.ToLower(strings.TrimSpace(lang))
	switch {
	case strings.HasPrefix(lower, "zh"):
		return issueMapLabels{
			title: "本期地图", lede: "按栏目分组：先看这一期的结构，再进入任一章。",
			flagship: "旗舰", standard: "标准", readOnly: "仅原文",
			question: "阅读问题", signature: "签名图版", chapterMark: "章",
		}
	case strings.HasPrefix(lower, "ja"):
		return issueMapLabels{
			title: "今号の地図", lede: "セクション別に並べています。構成を見てから、どの章からでも読み始められます。",
			flagship: "看板", standard: "標準", readOnly: "原文のみ",
			question: "読み手の問い", signature: "看板図版", chapterMark: "章",
		}
	default:
		return issueMapLabels{
			title: "Issue map", lede: "Grouped by section: read the shape of this issue first, then open any chapter.",
			flagship: "Flagship", standard: "Standard", readOnly: "Read only",
			question: "Reader question", signature: "Signature", chapterMark: "Ch",
		}
	}
}

func issueTierLabel(tier string, labels issueMapLabels) string {
	switch tier {
	case bundle.TierFlagship:
		return labels.flagship
	case bundle.TierReadOnly:
		return labels.readOnly
	default:
		return labels.standard
	}
}

// renderIssueMap renders the section-grouped Issue Map entrance for a book. A
// single-chapter delivery has no map: the chapter is the book.
func renderIssueMap(chapters []*exportChapter, mode string) string {
	if len(chapters) < 2 {
		return ""
	}
	lang := chapters[0].lang
	labels := issueLabels(lang)
	var out strings.Builder
	out.WriteString(`<section class="dr-issue-map" id="dr-issue-map" aria-labelledby="dr-issue-map-title">`)
	out.WriteString(`<header class="dr-issue-head"><h2 id="dr-issue-map-title">` + htmlAttr(labels.title) + `</h2><span class="dr-issue-lede">` + htmlAttr(labels.lede) + `</span></header>`)
	currentGroup := ""
	groupOpen := false
	for _, chapter := range chapters {
		if !groupOpen || chapter.group != currentGroup {
			if groupOpen {
				out.WriteString(`</ul></section>`)
			}
			currentGroup = chapter.group
			groupOpen = true
			attrs := ` class="dr-issue-group" data-issue-group`
			if currentGroup != "" {
				attrs += ` data-section="` + htmlAttr(currentGroup) + `"`
			}
			out.WriteString(`<section` + attrs + `>`)
			if currentGroup != "" {
				out.WriteString(`<h3>` + htmlAttr(currentGroup) + `</h3>`)
			}
			out.WriteString(`<ul class="dr-issue-list">`)
		}
		out.WriteString(`<li>` + renderIssueEntry(chapter, labels, mode) + `</li>`)
	}
	if groupOpen {
		out.WriteString(`</ul></section>`)
	}
	out.WriteString(`</section>`)
	return out.String()
}

// renderIssueEntry renders one chapter's entrance card. Flagship chapters carry
// their signature thumbnail, accent, and reader question; every entry is a real
// link with the shared chapter-navigation attributes.
func renderIssueEntry(chapter *exportChapter, labels issueMapLabels, mode string) string {
	title := displayChapterTitle(chapter, mode)
	number := strconv.Itoa(chapter.number)
	if chapter.number < 10 {
		number = "0" + number
	}
	if chapter.tier != bundle.TierFlagship {
		var out strings.Builder
		out.WriteString(`<a class="dr-issue-entry" href="#` + chapter.prefix + `" data-chapter-link="` + chapter.prefix + `" data-tier="` + htmlAttr(chapter.tier) + `">`)
		out.WriteString(`<span class="dr-issue-index" aria-hidden="true">` + number + `</span>`)
		out.WriteString(`<span class="dr-issue-entry-title">` + htmlAttr(title) + `</span>`)
		out.WriteString(`<span class="dr-issue-badge">` + htmlAttr(issueTierLabel(chapter.tier, labels)) + `</span>`)
		out.WriteString(`</a>`)
		return out.String()
	}
	accent := "#866e5d"
	surface := "#f2eee8"
	if chapter.theme != nil {
		accent = chapter.theme.Accent
		surface = chapter.theme.Surface
	}
	var out strings.Builder
	out.WriteString(`<a class="dr-issue-flagship" href="#` + chapter.prefix + `" data-chapter-link="` + chapter.prefix + `" data-tier="` + htmlAttr(chapter.tier) + `" data-issue-flagship="true">`)
	out.WriteString(`<span class="dr-issue-thumb" aria-hidden="true">` + issueThumbSVG(chapter.issueSeed(), accent, surface) + `</span>`)
	out.WriteString(`<span class="dr-issue-body">`)
	out.WriteString(`<span class="dr-issue-title">` + htmlAttr(title) + `</span>`)
	if question := strings.TrimSpace(chapter.readerQuestion); question != "" {
		out.WriteString(`<span class="dr-issue-question">` + htmlAttr(question) + `</span>`)
	}
	out.WriteString(`<span class="dr-issue-meta"><span class="dr-issue-badge"><span class="dr-issue-accent" style="--dr-issue-accent:` + htmlAttr(accent) + `" aria-hidden="true"></span>` + htmlAttr(labels.flagship) + `</span>`)
	if kind := strings.TrimSpace(chapter.signatureKind); kind != "" {
		out.WriteString(`<span class="dr-issue-badge">` + htmlAttr(kind) + `</span>`)
	}
	out.WriteString(`<span class="dr-issue-badge">` + htmlAttr(labels.chapterMark) + " " + number + `</span>`)
	out.WriteString(`</span></span></a>`)
	return out.String()
}

// issueSeed returns the deterministic seed of a chapter's signature thumbnail:
// the brief's signature fingerprint when present, otherwise the chapter's
// stable identity. Never a timestamp, so the same book always draws the same
// miniature.
func (c *exportChapter) issueSeed() string {
	if c.brief != nil {
		if seed := strings.TrimSpace(c.brief.Signature.Fingerprint); seed != "" {
			return seed
		}
		seed := strings.TrimSpace(c.brief.Signature.Kind) + "|" + strings.TrimSpace(c.brief.Signature.Description)
		if strings.TrimSpace(seed) != "|" {
			return seed
		}
	}
	for _, part := range []string{c.stableID, c.slug, c.docPath} {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			return trimmed
		}
	}
	return c.prefix
}

// issueThumbSVG draws a small deterministic signature miniature: a paper ground,
// a block of measured bars, and one accent rule. It uses only shapes (no text,
// no external reference), so it never participates in the label-geometry or
// network checks and is safe in print.
func issueThumbSVG(seed, accent, surface string) string {
	sum := sha256.Sum256([]byte(seed))
	bars := 5
	var shapes strings.Builder
	shapes.WriteString(`<rect x="0" y="0" width="96" height="64" fill="` + htmlAttr(surface) + `"/>`)
	width := 8.0
	gap := 4.0
	left := 6.0
	baseline := 54.0
	for index := 0; index < bars; index++ {
		height := 10 + float64(sum[index]%34)
		y := baseline - height
		opacity := 0.45 + float64(int(sum[index+5])%50)/100
		shapes.WriteString(fmt.Sprintf(`<rect x="%s" y="%s" width="%s" height="%s" rx="1.5" fill="%s" opacity="%s"/>`,
			trimFloat(left+float64(index)*(width+gap)), trimFloat(y), trimFloat(width), trimFloat(height),
			htmlAttr(accent), trimFloat(opacity)))
	}
	// One motif line: a measured rule that differs per chapter without any text.
	shapes.WriteString(fmt.Sprintf(`<path d="M %s %s L %s %s L %s %s" fill="none" stroke="%s" stroke-width="2" stroke-linecap="round"/>`,
		trimFloat(left), trimFloat(10+float64(sum[11]%10)),
		trimFloat(48), trimFloat(8+float64(sum[12]%14)),
		trimFloat(88), trimFloat(10+float64(sum[13]%10)),
		htmlAttr(accent)))
	return `<svg viewBox="0 0 96 64" preserveAspectRatio="xMidYMid slice" role="img" aria-hidden="true" focusable="false" data-signature-thumb="true">` + shapes.String() + `</svg>`
}

func trimFloat(value float64) string {
	return strconv.FormatFloat(value, 'f', 2, 64)
}
