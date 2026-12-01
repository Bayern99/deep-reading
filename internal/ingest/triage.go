package ingest

import (
	"fmt"
	"regexp"
	"strings"
)

// Content roles persisted in book.json. They describe editorial routing, not
// destructive rewrite rules; the cleaned source Markdown remains available in
// every retained chapter bundle.
const (
	RoleCover          = "cover"
	RolePromo          = "promo"
	RoleSectionDivider = "section_divider"
	RoleBrief          = "brief"
	RoleIndicatorTable = "indicator_table"
	RoleArticle        = "article"
)

type chapterRole struct {
	role   string
	reason string
}

var (
	markdownImageRE  = regexp.MustCompile(`!\[[^\]\n]*\]\([^\n)]*\)`)
	markdownLinkRE   = regexp.MustCompile(`\[([^\]\n]+)\]\([^\n)]*\)`)
	markdownRefDefRE = regexp.MustCompile(`^\s*\[[^]]+\]:\s*\S+.*$`)
	coverTitleRE     = regexp.MustCompile(`(^|[^a-z0-9])cover([^a-z0-9]|$)`)
)

// postCleanWordCount counts visible words in the exact cleaned Markdown that
// will be persisted. Image destinations and reference definitions are excluded;
// link labels, headings, list items, and table cells remain visible prose.
func postCleanWordCount(markdown string) int {
	var visible []string
	for _, line := range strings.Split(strings.ReplaceAll(markdown, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || markdownRefDefRE.MatchString(line) || isMarkdownTableRule(trimmed) {
			continue
		}
		line = markdownImageRE.ReplaceAllString(line, "")
		line = markdownLinkRE.ReplaceAllString(line, "$1")
		visible = append(visible, line)
	}
	return plainWordCount(strings.Join(visible, " "))
}

func isMarkdownTableRule(line string) bool {
	if !strings.Contains(line, "|") || !strings.Contains(line, "-") {
		return false
	}
	for _, r := range line {
		switch r {
		case '|', '-', ':', ' ', '\t':
		default:
			return false
		}
	}
	return true
}

func chapterBodyWithoutTitle(markdown string) string {
	lines := strings.Split(strings.ReplaceAll(markdown, "\r\n", "\n"), "\n")
	for i, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "# ") {
			lines = append(lines[:i], lines[i+1:]...)
			break
		}
	}
	return strings.Join(lines, "\n")
}

// classifyChapter applies deliberately conservative, explainable heuristics.
// In particular, commercial names in a genuine news article do not make it a
// promo: without a promotional title, a page must be short and contain both
// multiple product markers and an explicit call to action.
func classifyChapter(title, markdown string, wordCount, imageOccurrences, tableCount, spineIndex int, tocHasChildren bool) chapterRole {
	return classifyChapterWithCover(title, markdown, wordCount, imageOccurrences, tableCount, spineIndex, tocHasChildren, false)
}

func classifyChapterWithCover(title, markdown string, wordCount, imageOccurrences, tableCount, spineIndex int, tocHasChildren, explicitCover bool) chapterRole {
	body := chapterBodyWithoutTitle(markdown)
	bodyWords := postCleanWordCount(body)
	normalizedTitle := strings.ToLower(strings.Join(strings.Fields(title), " "))
	normalizedAll := strings.ToLower(strings.Join(strings.Fields(markdown), " "))
	coverTitle := coverTitleRE.MatchString(normalizedTitle) || strings.Contains(normalizedTitle, "封面")
	// Data-bearing pages are editorial content even when they occur first or
	// carry a misleading title. Explicit cover metadata wins only for pages
	// that are not multi-image/table indicator layouts.
	dataBearing := tableCount > 0 || imageOccurrences >= 2
	if explicitCover && !dataBearing {
		return chapterRole{RoleCover, "explicit EPUB cover metadata, guide, or landmark"}
	}

	if !dataBearing && spineIndex == 0 && bodyWords <= 20 && (coverTitle || (imageOccurrences > 0 && bodyWords <= 4)) {
		return chapterRole{RoleCover, "first spine item is a titled cover or image-only cover"}
	}
	if !dataBearing && coverTitle && bodyWords <= 20 {
		return chapterRole{RoleCover, "short page has an explicit cover title"}
	}
	if isPromotionalPage(normalizedTitle, normalizedAll, bodyWords) {
		return chapterRole{RolePromo, "explicit promotional title or short multi-product call-to-action page"}
	}
	indicatorTitle := strings.Contains(normalizedTitle, "indicator") || strings.Contains(normalizedTitle, "指标")
	if tableCount > 0 && bodyWords < 300 || imageOccurrences >= 2 && bodyWords < 180 || indicatorTitle && (tableCount > 0 || imageOccurrences >= 2 || bodyWords < 80) {
		return chapterRole{RoleIndicatorTable, fmt.Sprintf("data-bearing page: %d table(s), %d image occurrence(s), %d body words", tableCount, imageOccurrences, bodyWords)}
	}
	if bodyWords <= 4 && tableCount == 0 && imageOccurrences <= 1 && (tocHasChildren || isKnownSectionTitle(normalizedTitle)) {
		return chapterRole{RoleSectionDivider, "title-only page is a TOC parent or recognized periodical section"}
	}
	if wordCount < 220 {
		return chapterRole{RoleBrief, "cleaned chapter contains fewer than 220 words"}
	}
	return chapterRole{RoleArticle, "substantive cleaned prose with no stronger structural role"}
}

func isPromotionalPage(title, all string, bodyWords int) bool {
	promoTitles := []string{"优质app推荐", "优质 app 推荐", "app推荐", "app 推荐", "recommended apps", "app recommendations", "sponsored content", "advertisement", "推广专区"}
	for _, marker := range promoTitles {
		// An exact promo label is a strong structural signal. Substring title
		// matching turns reporting such as "How political advertisements
		// change elections" into false-positive advertising.
		if strings.TrimSpace(title) == marker {
			return true
		}
	}
	if bodyWords <= 0 || bodyWords > 160 {
		return false
	}
	// Editorial reporting about products is not an advertisement merely because
	// it quotes a download call to action. Strong newsroom signals veto the
	// non-title promo heuristic.
	for _, marker := range []string{" according to ", " reported ", " regulators ", " interview ", " analysis ", " company responded ", " published evidence ", " reuters ", " associated press "} {
		if strings.Contains(all, marker) {
			return false
		}
	}
	products := []string{"duolingo", "notability", "英阅", "app store", "google play", "notion", "微信读书"}
	productHits := 0
	for _, marker := range products {
		if strings.Contains(all, marker) {
			productHits++
		}
	}
	callsToAction := []string{"download the app", "download now", "扫码下载", "立即下载", "限时优惠", "subscribe now", "buy now", "点击购买"}
	cta := false
	for _, marker := range callsToAction {
		if strings.Contains(all, marker) {
			cta = true
			break
		}
	}
	return productHits >= 2 && cta
}

func isKnownSectionTitle(title string) bool {
	switch strings.TrimSpace(title) {
	case "leaders", "briefing", "united states", "the americas", "asia", "china", "middle east & africa", "middle east and africa", "europe", "britain", "international", "business", "finance & economics", "finance and economics", "science & technology", "science and technology", "culture", "books & arts", "books and arts", "economic & financial indicators", "economic and financial indicators", "obituary", "special report", "社论", "商业", "金融与经济", "科学与技术", "文化", "讣告":
		return true
	}
	return false
}

// retainChapter preserves every substantive or media-bearing page. Empty
// one-line stubs and conventional cover files are still omitted for backwards
// compatibility, while indicators, promos, and true TOC dividers survive.
func retainChapter(info ChapterInfo, chapterCount int) bool {
	if chapterCount <= 1 {
		return true
	}
	if info.Role == RoleCover {
		return false
	}
	if info.WordCount >= 8 {
		return true
	}
	if info.ImageCount > 0 || info.TableCount > 0 || info.Role == RolePromo || info.Role == RoleSectionDivider || info.Role == RoleIndicatorTable {
		return true
	}
	return false
}
