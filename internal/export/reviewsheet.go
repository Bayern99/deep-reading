package export

// Offline visual review sheet (ADR 0008 §1, #35 S1).
//
// `deepread export --review-sheet <book-dir>` produces one single-file HTML
// sheet an editor can open offline: a full-book thumbnail grid of every
// flagship chapter (title, genre, spine, theme swatches, signature graphic,
// skeleton collision badges) and side-by-side 390px and 1440px framed previews
// of each chapter's opener and signature graphic. The previews are real
// rendered chapter fragments embedded through `<iframe srcdoc>` so the CSS
// viewport, media queries, and type scale behave exactly as in the reader.
//
// The sheet never launches a browser and never references an external URL. It
// is a review artifact, not a delivery: it carries no runtime script (the sheet
// CSP forbids one) and its own verifier rejects every external attribute.

import (
	"fmt"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"deepread/internal/bundle"
	"deepread/internal/design"
)

// ReviewSheetResult reports one generated visual review sheet.
type ReviewSheetResult struct {
	BookDir       string             `json:"bookDir"`
	OutPath       string             `json:"outPath"`
	Bytes         int                `json:"bytes"`
	ChapterCount  int                `json:"chapterCount"`
	FlagshipCount int                `json:"flagshipCount"`
	PreviewCount  int                `json:"previewCount"`
	Collisions    []design.Collision `json:"collisions,omitempty"`
	Issues        []*design.Issue    `json:"issues,omitempty"`
	Warnings      []string           `json:"warnings,omitempty"`
	Verified      bool               `json:"verified"`
}

// reviewSheetCSP keeps the sheet offline and script-free. Shadow (srcdoc) frames
// inherit this policy, so a preview can only use inline styles and data images.
const reviewSheetCSP = "default-src 'none'; style-src 'unsafe-inline'; img-src data:; frame-src 'self' data:; base-uri 'none'; form-action 'none'"

var (
	previewIDAttrRE    = regexp.MustCompile(`\sid="[^"]*"`)
	previewExternalRE  = regexp.MustCompile(`(?i)\s(href|src)="((https?|mailto):)?//[^"]*"`)
	externalAttrScanRE = regexp.MustCompile(`(?i)(href|src)\s*=\s*["']?(https?:)?//`)
	scriptScanRE       = regexp.MustCompile(`(?i)<script[\s>]`)
	cssExternalScanRE  = regexp.MustCompile(`(?i)@import|url\(\s*["']?(https?:)?//`)
)

func writeReviewSheet(bookDir, outPath string, opts ExportOptions) (ReviewSheetResult, error) {
	if strings.TrimSpace(outPath) == "" {
		return ReviewSheetResult{}, fmt.Errorf("review sheet output path is required")
	}
	absBook, err := filepath.Abs(bookDir)
	if err != nil {
		return ReviewSheetResult{}, fmt.Errorf("resolve book directory: %w", err)
	}
	if err := ensureSafeReviewSheetPath(absBook, outPath); err != nil {
		return ReviewSheetResult{}, err
	}
	// Export the book once into a private staging file: the preview frames are
	// the real rendered chapter fragments, so what the editor reviews is what
	// the reader will get.
	exportOpts := opts
	exportOpts.AllChapters = true
	exportOpts.ExternalAssets = false
	exportOpts.NoJS = true
	if strings.TrimSpace(exportOpts.Face) == "" {
		exportOpts.Face = "dual"
	}
	stagingDir, err := os.MkdirTemp("", "deepread-review-sheet-*")
	if err != nil {
		return ReviewSheetResult{}, fmt.Errorf("create review sheet staging directory: %w", err)
	}
	defer os.RemoveAll(stagingDir)
	stagedHTML := filepath.Join(stagingDir, "book.html")
	if _, err := ExportBook(absBook, nil, stagedHTML, exportOpts); err != nil {
		return ReviewSheetResult{}, err
	}
	raw, err := os.ReadFile(stagedHTML)
	if err != nil {
		return ReviewSheetResult{}, fmt.Errorf("read staged book export: %w", err)
	}
	delivery := string(raw)
	context, err := design.CollectBook(absBook)
	if err != nil {
		return ReviewSheetResult{}, err
	}
	sheets := buildSheetChapters(context, delivery)
	body := renderReviewSheet(context, sheets)
	result := ReviewSheetResult{
		BookDir:      absBook,
		OutPath:      outPath,
		ChapterCount: len(sheets),
		Collisions:   context.Collisions,
		Issues:       context.Issues,
		Warnings:     sheetWarnings(context),
	}
	for _, sheet := range sheets {
		if sheet.brief != nil {
			result.FlagshipCount++
		}
		result.PreviewCount += len(sheet.frames())
	}
	document := "<!doctype html>\n<html lang=\"en\">\n<head>\n<meta charset=\"utf-8\">\n<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n<meta http-equiv=\"Content-Security-Policy\" content=\"" + reviewSheetCSP + "\">\n<title>" + html.EscapeString(sheetTitle(context)) + " · Visual Review Sheet</title>\n<style>" + documentCSS + reviewSheetCSS + "</style>\n</head>\n<body class=\"dr-review-sheet\">\n" + body + "\n</body>\n</html>\n"
	if err := validateOfflineReviewSheet(document); err != nil {
		return ReviewSheetResult{}, err
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return ReviewSheetResult{}, fmt.Errorf("create review sheet directory: %w", err)
	}
	if err := bundle.WriteFileAtomic(outPath, []byte(document), 0o644); err != nil {
		return ReviewSheetResult{}, err
	}
	result.Bytes = len(document)
	result.Verified = true
	return result, nil
}

// sheetWarnings renders design issues as human-readable review notes.
func sheetWarnings(context design.BookContext) []string {
	out := make([]string, 0, len(context.Issues))
	for _, issue := range context.Issues {
		out = append(out, issue.Error())
	}
	return out
}

func ensureSafeReviewSheetPath(bookDir, outPath string) error {
	canon := canonicalProspectivePath
	outCanon, err := canon(outPath)
	if err != nil {
		return fmt.Errorf("resolve review sheet output path: %w", err)
	}
	protected := []string{
		filepath.Join(bookDir, "book.json"),
		filepath.Join(bookDir, "index.md"),
		filepath.Join(bookDir, ".deepread"),
	}
	for _, candidate := range protected {
		candidateCanon, err := canon(candidate)
		if err != nil {
			continue
		}
		if strings.EqualFold(outCanon, candidateCanon) || pathWithinOrEqual(outCanon, candidateCanon) {
			return fmt.Errorf("refusing to write the visual review sheet inside protected book path %q", candidate)
		}
	}
	// Never overwrite a chapter bundle's prose or sidecars: the review sheet is
	// an artifact beside the book, not another file inside its source tree.
	if chaptersCanon, err := canon(filepath.Join(bookDir, "chapters")); err == nil && pathWithinOrEqual(outCanon, chaptersCanon) {
		return fmt.Errorf("refusing to write the visual review sheet inside the book's chapter directory %q", filepath.Join(bookDir, "chapters"))
	}
	return nil
}

type sheetChapter struct {
	context design.ChapterContext
	brief   *design.Brief
	theme   *design.Theme
	preview string
}

func (s sheetChapter) frames() []string {
	if s.preview == "" {
		return nil
	}
	return []string{"390", "1440"}
}

// buildSheetChapters pairs the design context with the real rendered chapter
// fragments. Only content chapters appear; excluded promo and divider pages are
// not part of the editorial review surface.
func buildSheetChapters(context design.BookContext, delivery string) []sheetChapter {
	out := make([]sheetChapter, 0, len(context.Chapters))
	for _, chapter := range context.Chapters {
		if chapter.Tier == bundle.TierExclude || chapter.Role == "promo" || chapter.Role == "section_divider" || chapter.Role == "cover" {
			continue
		}
		sheet := sheetChapter{context: chapter, theme: chapter.Theme}
		if chapter.HasBrief {
			brief := design.Brief{
				SchemaVersion:   design.SchemaVersion,
				ReaderQuestions: chapter.ReaderQuestions,
				Genre:           chapter.Genre,
				Avoid:           chapter.Avoid,
			}
			if chapter.Spine != nil {
				brief.Spine = *chapter.Spine
			}
			if chapter.Signature != nil {
				brief.Signature = *chapter.Signature
			}
			if chapter.Rhythm != nil {
				brief.Rhythm = *chapter.Rhythm
			}
			brief.ArtDirection = chapter.ArtDirection
			sheet.brief = &brief
		}
		sheet.preview = extractChapterPreview(delivery, chapter.Prefix)
		out = append(out, sheet)
	}
	return out
}

// extractChapterPreview pulls one chapter's GenUI face module (its signature
// graphic) out of the rendered delivery. The fragment keeps the real markup and
// styles, but drops ids so the same chapter can be framed twice.
func extractChapterPreview(delivery, prefix string) string {
	marker := fmt.Sprintf(`id="%s" data-chapter="%s"`, prefix, prefix)
	at := strings.Index(delivery, marker)
	if at < 0 {
		return ""
	}
	open := strings.LastIndex(delivery[:at], "<article")
	if open < 0 {
		return ""
	}
	end := strings.Index(delivery[at:], "</article>")
	if end < 0 {
		return ""
	}
	article := delivery[open : at+end]
	module := ""
	if start := strings.Index(article, `<section id="`+prefix+`-g-`); start >= 0 {
		if close := strings.Index(article[start:], "</section>"); close >= 0 {
			module = article[start : start+close+len("</section>")]
		}
	}
	if module == "" {
		// Read-only chapters have no GenUI module; the opener prose is the
		// above-the-fold surface worth reviewing.
		if start := strings.Index(article, "<p"); start >= 0 {
			if close := strings.Index(article[start:], "</p>"); close >= 0 {
				module = article[start : start+close+len("</p>")]
			}
		}
	}
	return sanitizePreviewFragment(module)
}

func sanitizePreviewFragment(fragment string) string {
	if fragment == "" {
		return ""
	}
	fragment = previewExternalRE.ReplaceAllString(fragment, ` $1="#"`)
	fragment = previewIDAttrRE.ReplaceAllString(fragment, "")
	fragment = strings.ReplaceAll(fragment, "<script", "&lt;script")
	return fragment
}

func renderReviewSheet(context design.BookContext, sheets []sheetChapter) string {
	var b strings.Builder
	title := sheetTitle(context)
	collisions := context.Collisions
	b.WriteString(`<header class="dr-rs-header"><p class="dr-rs-kicker">DeepRead · Editorial Studio</p><h1>` + html.EscapeString(title) + `</h1><p class="dr-rs-lede">Offline visual review sheet · ` + fmt.Sprintf("%d chapters · %d drawn with a design brief · zero external requests", len(sheets), countBriefs(sheets)) + `</p>`)
	switch context.Status {
	case design.StatusInvalid:
		b.WriteString(`<p class="dr-rs-status dr-rs-status-bad">Design briefs need repair: ` + fmt.Sprintf("%d issue(s) below.", len(context.Issues)) + `</p>`)
	case design.StatusCollisions:
		b.WriteString(`<p class="dr-rs-status dr-rs-status-warn">` + fmt.Sprintf("%d cross-chapter collision(s) need an editorial decision.", len(collisions)) + `</p>`)
	default:
		b.WriteString(`<p class="dr-rs-status dr-rs-status-ok">No cross-chapter spine or skeleton collision detected.</p>`)
	}
	b.WriteString(`</header>`)

	b.WriteString(`<section class="dr-rs-panel" aria-labelledby="dr-rs-collisions"><h2 id="dr-rs-collisions">Review prompts</h2>`)
	if len(collisions) == 0 && len(context.Issues) == 0 {
		b.WriteString(`<p class="dr-rs-muted">No collision. Each flagship chapter below carries its own spine and module skeleton.</p>`)
	}
	if len(collisions) > 0 {
		b.WriteString(`<ul class="dr-rs-prompts">`)
		for _, collision := range collisions {
			b.WriteString(`<li data-collision-kind="` + html.EscapeString(collision.Kind) + `" data-collision-chapters="` + html.EscapeString(strings.Join(collision.Chapters, ",")) + `"><span class="dr-rs-badge dr-rs-badge-warn">` + html.EscapeString(collision.Code) + ` · ` + html.EscapeString(collision.Kind) + `</span><strong>` + html.EscapeString(strings.Join(collision.Chapters, " + ")) + `</strong><p>` + html.EscapeString(collision.Message) + `</p><p class="dr-rs-prompt">` + html.EscapeString(collision.Prompt) + `</p></li>`)
		}
		b.WriteString(`</ul>`)
	}
	if len(context.Issues) > 0 {
		b.WriteString(`<ul class="dr-rs-prompts">`)
		for _, issue := range context.Issues {
			b.WriteString(`<li data-design-issue="` + html.EscapeString(issue.Code) + `"><span class="dr-rs-badge dr-rs-badge-bad">` + html.EscapeString(issue.Code) + `</span><p>` + html.EscapeString(issue.Error()) + `</p><p class="dr-rs-prompt">` + html.EscapeString(issue.Hint) + `</p></li>`)
		}
		b.WriteString(`</ul>`)
	}
	b.WriteString(`</section>`)

	b.WriteString(`<section class="dr-rs-grid-section" aria-labelledby="dr-rs-grid"><h2 id="dr-rs-grid">Full-book thumbnail grid</h2><div class="dr-rs-grid">`)
	for _, sheet := range sheets {
		b.WriteString(renderSheetCard(sheet, collisions))
	}
	b.WriteString(`</div></section>`)

	b.WriteString(`<section class="dr-rs-frames-section" aria-labelledby="dr-rs-frames"><h2 id="dr-rs-frames">Opener and signature graphic at 390px and 1440px</h2>`)
	for _, sheet := range sheets {
		b.WriteString(renderSheetFrames(sheet))
	}
	b.WriteString(`</section>`)
	return b.String()
}

func countBriefs(sheets []sheetChapter) int {
	count := 0
	for _, sheet := range sheets {
		if sheet.brief != nil {
			count++
		}
	}
	return count
}

func sheetTitle(context design.BookContext) string {
	if strings.TrimSpace(context.Title) != "" {
		return context.Title
	}
	return "DeepRead Book"
}

func renderSheetCard(sheet sheetChapter, collisions []design.Collision) string {
	chapter := sheet.context
	theme := sheet.theme
	if theme == nil {
		resolved, _ := design.ResolveTheme(design.ArtDirection{})
		theme = &resolved
	}
	var b strings.Builder
	b.WriteString(`<article class="dr-rs-card" data-sheet-chapter="` + chapter.Prefix + `" data-tier="` + html.EscapeString(chapter.Tier) + `" data-has-brief="` + fmt.Sprintf("%v", chapter.HasBrief) + `">`)
	b.WriteString(`<header class="dr-rs-card-head"><span class="dr-rs-index">` + chapter.Prefix + `</span><span class="dr-rs-tier">` + html.EscapeString(chapter.Tier) + `</span>`)
	for _, collision := range collisions {
		for _, label := range collision.Chapters {
			if label == chapter.Prefix {
				b.WriteString(`<span class="dr-rs-badge dr-rs-badge-warn" data-collision-badge="` + html.EscapeString(collision.Kind) + `">` + html.EscapeString(collision.Code) + ` · ` + html.EscapeString(collision.Kind) + `</span>`)
			}
		}
	}
	b.WriteString(`</header>`)
	b.WriteString(`<h3 class="dr-rs-card-title">` + html.EscapeString(chapter.Title) + `</h3>`)
	if sheet.brief == nil {
		b.WriteString(`<p class="dr-rs-muted">No design brief. This chapter is not a designed flagship and uses the book frame unchanged.</p>`)
	} else {
		b.WriteString(`<p class="dr-rs-genre"><span>Genre</span> ` + html.EscapeString(chapter.Genre) + `</p>`)
		if chapter.Spine != nil {
			b.WriteString(`<p class="dr-rs-spine"><span>Spine</span> ` + html.EscapeString(chapter.Spine.Summary) + `</p>`)
		}
		if len(chapter.ReaderQuestions) > 0 {
			b.WriteString(`<p class="dr-rs-question"><span>Reader question</span> ` + html.EscapeString(chapter.ReaderQuestions[0]) + `</p>`)
		}
	}
	b.WriteString(`<div class="dr-rs-swatches" aria-label="Chapter theme tokens">`)
	for _, token := range []struct{ name, value string }{
		{"paper", theme.Paper}, {"surface", theme.Surface}, {"ink", theme.Ink},
		{"muted", theme.Muted}, {"accent", theme.Accent}, {"accent-soft", theme.AccentSoft},
	} {
		b.WriteString(`<span class="dr-rs-swatch" data-token="` + token.name + `" style="background:` + token.value + `" title="` + token.name + ` ` + token.value + `"></span>`)
	}
	b.WriteString(`</div>`)
	if sheet.brief != nil {
		b.WriteString(`<figure class="dr-rs-signature" data-signature-kind="` + html.EscapeString(sheet.brief.Signature.Kind) + `">` + signaturePreviewSVG(sheet.brief.Signature.Kind, chapter.Title, theme) + `<figcaption>` + html.EscapeString(sheet.brief.Signature.Kind) + ` · bound to ` + html.EscapeString(strings.Join(sheet.brief.Signature.BoundClaimIDs, ", ")) + `</figcaption></figure>`)
	}
	b.WriteString(`<p class="dr-rs-skeleton"><span>Skeleton</span> ` + html.EscapeString(design.DescribeSkeleton(chapter.Skeleton)) + `</p>`)
	b.WriteString(`</article>`)
	return b.String()
}

func renderSheetFrames(sheet sheetChapter) string {
	if sheet.preview == "" {
		return ""
	}
	chapter := sheet.context
	theme := sheet.theme
	if theme == nil {
		resolved, _ := design.ResolveTheme(design.ArtDirection{})
		theme = &resolved
	}
	themeCSS := design.ThemeCSS(":root", *theme)
	opener := renderPreviewOpener(sheet)
	previewDoc := "<!doctype html><html lang=\"en\"><head><meta charset=\"utf-8\"><style>" + documentCSS + themeCSS + previewDocumentCSS + "</style></head><body><div class=\"dr-chapter dr-preview-chapter\" data-chapter=\"" + chapter.Prefix + "\">" + opener + sheet.preview + "</div></body></html>"
	escaped := html.EscapeString(previewDoc)
	var b strings.Builder
	b.WriteString(`<section class="dr-rs-frames" data-sheet-chapter="` + chapter.Prefix + `"><header class="dr-rs-frames-head"><h3>` + chapter.Prefix + ` · ` + html.EscapeString(chapter.Title) + `</h3><p class="dr-rs-muted">` + html.EscapeString(chapter.Genre) + ` · ` + html.EscapeString(design.DescribeSkeleton(chapter.Skeleton)) + `</p></header><div class="dr-rs-frame-row">`)
	for _, width := range []string{"390", "1440"} {
		label := "390px · mobile"
		if width == "1440" {
			label = "1440px · desktop"
		}
		b.WriteString(`<figure class="dr-rs-viewport-card"><figcaption>` + label + `</figcaption><div class="dr-rs-viewport" data-frame-width="` + width + `"><iframe title="` + html.EscapeString(chapter.Prefix+" "+chapter.Title+" at "+width+"px") + `" data-frame-width="` + width + `" width="` + width + `" height="` + framePixelHeight(width) + `" srcdoc="` + escaped + `"></iframe></div></figure>`)
	}
	b.WriteString(`</div></section>`)
	return b.String()
}

func framePixelHeight(width string) string {
	if width == "390" {
		return "844"
	}
	return "900"
}

func renderPreviewOpener(sheet sheetChapter) string {
	chapter := sheet.context
	var b strings.Builder
	b.WriteString(`<header class="dr-preview-opener">`)
	if sheet.brief != nil {
		b.WriteString(`<p class="dr-preview-kicker">` + html.EscapeString(chapter.Genre) + `</p>`)
	}
	b.WriteString(`<h1 class="dr-preview-title">` + html.EscapeString(chapter.Title) + `</h1>`)
	if chapter.Spine != nil && strings.TrimSpace(chapter.Spine.Summary) != "" {
		b.WriteString(`<p class="dr-preview-spine">` + html.EscapeString(chapter.Spine.Summary) + `</p>`)
	}
	b.WriteString(`</header>`)
	return b.String()
}

// signaturePreviewSVG draws a deterministic, token-colored schematic of the
// signature graphic kind. It is illustrative, not the compiled figure: the
// review sheet's job is to make the chapter's design decision visible at a
// glance so an editor can compare chapters.
func signaturePreviewSVG(kind, title string, theme *design.Theme) string {
	paper, surface, accent, muted := design.DefaultPaper, design.DefaultSurface, design.DefaultAccent, design.DefaultMuted
	if theme != nil {
		paper, surface, accent, muted = theme.Paper, theme.Surface, theme.Accent, theme.Muted
	}
	var shapes strings.Builder
	shapes.WriteString(`<rect x="0" y="0" width="240" height="96" fill="` + paper + `"/>`)
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "plot", "chart", "data_chart":
		bars := []struct {
			x, h float64
		}{{24, 34}, {68, 56}, {112, 42}, {156, 70}, {200, 50}}
		shapes.WriteString(`<line x1="14" y1="82" x2="228" y2="82" stroke="` + muted + `" stroke-width="1"/>`)
		for _, bar := range bars {
			shapes.WriteString(fmt.Sprintf(`<rect x="%.0f" y="%.0f" width="24" height="%.0f" rx="3" fill="%s"/>`, bar.x, 82-bar.h, bar.h, accent))
		}
	case "diagram", "mechanism":
		shapes.WriteString(`<rect x="18" y="26" width="72" height="44" rx="6" fill="` + surface + `" stroke="` + accent + `" stroke-width="2"/>`)
		shapes.WriteString(`<rect x="150" y="26" width="72" height="44" rx="6" fill="` + surface + `" stroke="` + accent + `" stroke-width="2"/>`)
		shapes.WriteString(`<path d="M 92 48 L 146 48" stroke="` + muted + `" stroke-width="2" fill="none"/>`)
		shapes.WriteString(`<path d="M 140 43 L 148 48 L 140 53" stroke="` + muted + `" stroke-width="2" fill="none"/>`)
		shapes.WriteString(`<circle cx="120" cy="48" r="4" fill="` + accent + `"/>`)
	case "annotated_image", "image", "photo":
		shapes.WriteString(`<rect x="24" y="18" width="132" height="60" rx="4" fill="` + surface + `" stroke="` + muted + `" stroke-width="1"/>`)
		shapes.WriteString(`<circle cx="60" cy="40" r="10" fill="` + accent + `" opacity=".55"/>`)
		shapes.WriteString(`<path d="M 156 30 L 196 30 L 196 18" stroke="` + accent + `" stroke-width="2" fill="none"/>`)
		shapes.WriteString(`<rect x="172" y="54" width="52" height="24" rx="4" fill="` + surface + `" stroke="` + accent + `" stroke-width="1"/>`)
	case "comparison_table", "table":
		for row := 0; row < 3; row++ {
			for col := 0; col < 4; col++ {
				fill := surface
				if row == 0 {
					fill = accent
				}
				shapes.WriteString(fmt.Sprintf(`<rect x="%d" y="%d" width="46" height="16" rx="2" fill="%s"/>`, 18+col*50, 20+row*20, fill))
			}
		}
	case "timeline", "chronology":
		shapes.WriteString(`<line x1="24" y1="48" x2="216" y2="48" stroke="` + muted + `" stroke-width="2"/>`)
		for _, x := range []float64{36, 84, 132, 180, 214} {
			shapes.WriteString(fmt.Sprintf(`<circle cx="%.0f" cy="48" r="6" fill="%s" stroke="%s" stroke-width="2"/>`, x, accent, paper))
		}
	case "map":
		shapes.WriteString(`<path d="M 30 70 L 60 24 L 108 36 L 150 18 L 210 44 L 196 76 L 130 66 L 82 84 Z" fill="` + surface + `" stroke="` + accent + `" stroke-width="2"/>`)
		shapes.WriteString(`<circle cx="112" cy="46" r="5" fill="` + accent + `"/>`)
	default:
		shapes.WriteString(`<circle cx="120" cy="48" r="30" fill="none" stroke="` + accent + `" stroke-width="2"/>`)
		shapes.WriteString(`<circle cx="120" cy="48" r="16" fill="none" stroke="` + muted + `" stroke-width="1"/>`)
		shapes.WriteString(`<line x1="120" y1="12" x2="120" y2="84" stroke="` + muted + `" stroke-width="1"/>`)
		shapes.WriteString(`<line x1="84" y1="48" x2="156" y2="48" stroke="` + muted + `" stroke-width="1"/>`)
	}
	return `<svg class="dr-rs-signature-svg" viewBox="0 0 240 96" role="img" aria-label="` + html.EscapeString(kind+" preview for "+title) + `">` + shapes.String() + `</svg>`
}

// validateOfflineReviewSheet rejects a generated sheet that could reach the
// network, script, or import an external resource. The sheet must stay a single
// offline file with no runtime.
func validateOfflineReviewSheet(document string) error {
	problems := []string{}
	if match := externalAttrScanRE.FindString(document); match != "" {
		problems = append(problems, "external attribute "+match)
	}
	if scriptScanRE.MatchString(document) {
		problems = append(problems, "script element")
	}
	if match := cssExternalScanRE.FindString(document); match != "" {
		problems = append(problems, "external CSS reference "+match)
	}
	if strings.Contains(document, `src="http`) || strings.Contains(document, `href="http`) {
		problems = append(problems, "http attribute")
	}
	if len(problems) > 0 {
		return &VerificationError{
			Code:    "REVIEW_SHEET_NOT_OFFLINE",
			Message: "the visual review sheet would reach the network: " + strings.Join(problems, "; "),
			Hint:    "Keep the sheet a single offline file with inline styles and data: images only.",
		}
	}
	return nil
}

// reviewSheetCSS styles the review chrome only. documentCSS supplies the real
// reading styles, so preview frames look like the delivery they review.
const reviewSheetCSS = `
.dr-review-sheet { --sheet-warn: #8a632e; --sheet-bad: #944f49; --sheet-ok: #476b58; width: min(calc(100% - 2rem), 80rem); margin: 0 auto; padding: 1.25rem 0 4rem; }
.dr-rs-header { margin: 2rem 0 2.5rem; }
.dr-rs-kicker { margin: 0 0 .4rem; color: var(--accent); font-family: var(--sans); font-size: .8rem; letter-spacing: .12em; text-transform: uppercase; }
.dr-rs-header h1 { margin: 0 0 .8rem; }
.dr-rs-lede { max-width: 42rem; margin: 0 0 .9rem; color: var(--muted); font-family: var(--sans); font-size: .95rem; }
.dr-rs-status { display: inline-block; margin: 0; padding: .35rem .8rem; border-radius: 999px; font-family: var(--sans); font-size: .85rem; }
.dr-rs-status-ok { background: color-mix(in srgb, #476b58 14%, var(--paper)); color: #476b58; }
.dr-rs-status-warn { background: color-mix(in srgb, #8a632e 16%, var(--paper)); color: #8a632e; }
.dr-rs-status-bad { background: color-mix(in srgb, #944f49 14%, var(--paper)); color: #944f49; }
.dr-rs-panel, .dr-rs-grid-section, .dr-rs-frames-section { margin: 0 0 3rem; }
.dr-rs-panel h2, .dr-rs-grid-section h2, .dr-rs-frames-section h2 { font-family: var(--sans); font-size: 1.05rem; letter-spacing: .04em; text-transform: uppercase; color: var(--muted); margin: 0 0 1rem; }
.dr-rs-prompts { margin: 0; padding: 0; list-style: none; display: grid; gap: .9rem; }
.dr-rs-prompts li { padding: 1rem 1.1rem; border: 1px solid var(--rule); border-left: 3px solid var(--sheet-warn); border-radius: 10px; background: var(--surface); }
.dr-rs-prompts p { margin: .4rem 0 0; font-size: .95rem; }
.dr-rs-prompt { color: var(--muted); }
.dr-rs-muted { color: var(--muted); font-family: var(--sans); font-size: .9rem; }
.dr-rs-badge { display: inline-block; margin: 0 .35rem .35rem 0; padding: .1rem .5rem; border-radius: 999px; font-family: var(--sans); font-size: .72rem; font-weight: 600; letter-spacing: .04em; }
.dr-rs-badge-warn { background: color-mix(in srgb, #8a632e 18%, var(--paper)); color: #8a632e; }
.dr-rs-badge-bad { background: color-mix(in srgb, #944f49 16%, var(--paper)); color: #944f49; }
.dr-rs-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(15rem, 1fr)); gap: 1rem; }
.dr-rs-card { display: flex; flex-direction: column; gap: .45rem; padding: 1rem; border: 1px solid var(--rule); border-radius: 12px; background: var(--paper); }
.dr-rs-card-head { display: flex; flex-wrap: wrap; align-items: center; gap: .4rem; }
.dr-rs-index { font-family: var(--sans); font-size: .78rem; font-weight: 600; color: var(--accent); }
.dr-rs-tier { color: var(--muted); font-family: var(--sans); font-size: .72rem; letter-spacing: .05em; text-transform: uppercase; }
.dr-rs-card-title { margin: .2rem 0 .1rem; font-size: 1.15rem; line-height: 1.35; }
.dr-rs-card p { margin: 0; font-family: var(--sans); font-size: .86rem; line-height: 1.55; }
.dr-rs-card p span { color: var(--muted); font-size: .72rem; letter-spacing: .05em; text-transform: uppercase; margin-right: .35rem; }
.dr-rs-swatches { display: flex; gap: .3rem; margin: .35rem 0 .2rem; }
.dr-rs-swatch { width: 1.5rem; height: 1.5rem; border: 1px solid var(--rule); border-radius: 5px; }
.dr-rs-signature { margin: .3rem 0 0; }
.dr-rs-signature-svg { display: block; width: 100%; height: auto; border: 1px solid var(--rule); border-radius: 8px; }
.dr-rs-signature figcaption { margin-top: .35rem; color: var(--muted); font-family: var(--sans); font-size: .75rem; }
.dr-rs-frames { margin: 0 0 2.5rem; padding: 1.2rem; border: 1px solid var(--rule); border-radius: 14px; background: var(--surface); }
.dr-rs-frames-head h3 { margin: 0 0 .2rem; font-size: 1.1rem; }
.dr-rs-frames-head p { margin: 0 0 1rem; }
.dr-rs-frame-row { display: grid; grid-template-columns: repeat(auto-fit, minmax(16rem, 1fr)); gap: 1rem; }
.dr-rs-viewport-card { margin: 0; padding: .6rem; border: 1px solid var(--rule); border-radius: 10px; background: var(--paper); }
.dr-rs-viewport-card figcaption { margin-bottom: .45rem; color: var(--muted); font-family: var(--sans); font-size: .74rem; letter-spacing: .05em; text-transform: uppercase; }
.dr-rs-viewport { position: relative; height: 340px; overflow: hidden; border: 1px solid var(--rule); border-radius: 8px; background: var(--paper); }
.dr-rs-viewport iframe { display: block; border: 0; background: var(--paper); transform-origin: top left; }
.dr-rs-viewport[data-frame-width="390"] iframe { transform: scale(.62); }
.dr-rs-viewport[data-frame-width="1440"] iframe { transform: scale(.18); }
.dr-preview-chapter { width: min(calc(100% - 2rem), 48rem); margin: 0 auto; padding: 1.4rem 0; }
.dr-preview-opener { margin: 0 0 1.4rem; }
.dr-preview-kicker { margin: 0 0 .3rem; color: var(--accent); font-family: var(--sans); font-size: .8rem; letter-spacing: .1em; text-transform: uppercase; }
.dr-preview-title { margin: 0 0 .5rem; font-size: clamp(1.8rem, 6vw, 2.8rem); line-height: 1.2; }
.dr-preview-spine { margin: 0; color: var(--muted); font-family: var(--sans); font-size: .95rem; }
`

const previewDocumentCSS = `
html, body { background: var(--paper); color: var(--ink); }
body { margin: 0; font-family: var(--serif); font-size: 18px; line-height: 1.8; }
`
