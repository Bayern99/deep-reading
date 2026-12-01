package export

// Executable half of the #21–#27 counterexample registry (ADR 0008 §11).
//
// Every case must describe the failure with structured metadata and then assert
// the baseline behaviour it reproduces on the current commit. Cases that
// characterize still-unfixed defects must NOT fail `go test ./...`: before
// #30–#34 land, a reproduced defect is a recorded observation, not a build
// break. The suite therefore asserts fixture integrity and registry metadata
// strictly, reports the reader-visible state as confirmed/reproduced/passing
// counters, and locks the exact set of cases allowed to pass today so a
// regression on a passing case fails `go test` immediately.
//
// Two structural rules keep the registry honest as the fixing slices land:
//
//   - Inputs a strict gate is expected to reject (banned key-value tables, a
//     stale clean rule, an unconfirmed large book, a stale citation with no
//     module) live in their own minimal fixtures, never in the shared book, so
//     one future rejection cannot abort the other cases. Each asserts the exact
//     error code it expects (`GENERIC_KV_TABLE`, `STALE_CLEAN_RULES`,
//     `READING_PLAN_REQUIRED`).
//   - Geometry, citation, caveat, and calculation assertions read the exported
//     HTML (or the exported SVG's own `viewBox` and `<text>` values) instead of
//     hard-coded constants, so a fixture edit cannot leave a check vacuous.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"unicode"

	"deepread/internal/bundle"
	"deepread/internal/ingest"
	"deepread/internal/review"
	"deepread/internal/testkit"
	"deepread/internal/view"
	"deepread/internal/viz"

	xhtml "golang.org/x/net/html"
)

const (
	variantTranslated = "translated"
	variantOriginal   = "original"
	variantBilingual  = "bilingual"
	variantNoJS       = "nojs"
)

// Strict-gate error codes the isolated rejection fixtures expect.
const (
	codeGenericKVTable      = "GENERIC_KV_TABLE"
	codeStaleCleanRules     = "STALE_CLEAN_RULES"
	codeReadingPlanRequired = "READING_PLAN_REQUIRED"
	codeUnboundClaim        = "UNBOUND_CLAIM"
)

type variantSpec struct {
	mode string
	noJS bool
}

type synthBook struct {
	fixture  *testkit.Fixture
	html     map[string]string
	prefixes map[string]string
}

func newSynthBook(t *testing.T) *synthBook {
	t.Helper()
	fixture, err := testkit.BuildBook(t.TempDir())
	if err != nil {
		t.Fatalf("build synthetic book: %v", err)
	}
	return exportBook(t, fixture, map[string]variantSpec{
		variantTranslated: {mode: bundle.ReadModeTranslated},
		variantOriginal:   {mode: bundle.ReadModeOriginal},
		variantBilingual:  {mode: bundle.ReadModeBilingual},
		variantNoJS:       {mode: bundle.ReadModeTranslated, noJS: true},
	})
}

// newMiniBook materializes an isolated fixture and exports only the variants a
// case needs.
func newMiniBook(t *testing.T, title string, specs []testkit.ChapterSpec, variants map[string]variantSpec) *synthBook {
	t.Helper()
	fixture, err := testkit.BuildMiniBook(t.TempDir(), title, specs)
	if err != nil {
		t.Fatalf("build mini fixture %q: %v", title, err)
	}
	return exportBook(t, fixture, variants)
}

func exportBook(t *testing.T, fixture *testkit.Fixture, variants map[string]variantSpec) *synthBook {
	t.Helper()
	book := &synthBook{fixture: fixture, html: map[string]string{}, prefixes: map[string]string{}}
	for name, variant := range variants {
		path := filepath.Join(t.TempDir(), "export-"+name+".html")
		result, err := ExportBook(fixture.BookDir, nil, path, ExportOptions{
			Mode: variant.mode, NoJS: variant.noJS, Lang: "zh-CN", AllChapters: true,
		})
		if err != nil {
			t.Fatalf("export %s synthetic book: %v", name, err)
		}
		for index, chapter := range result.Chapters {
			if chapter.StableID != "" {
				book.prefixes[chapter.StableID] = fmt.Sprintf("c%02d", index+1)
			}
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s export: %v", name, err)
		}
		book.html[name] = string(data)
	}
	return book
}

func (b *synthBook) chapter(variant, prefix string) (string, bool) {
	doc := b.html[variant]
	needle := fmt.Sprintf(`id="%s" data-chapter="%s"`, prefix, prefix)
	start := strings.Index(doc, needle)
	if start < 0 {
		return "", false
	}
	end := strings.Index(doc[start:], "</article>")
	if end < 0 {
		return "", false
	}
	return doc[start : start+end], true
}

// panels splits a chapter into its hidden GenUI face and its reading face.
func (b *synthBook) panels(variant, prefix string) (genui, read string, ok bool) {
	chapter, found := b.chapter(variant, prefix)
	if !found {
		return "", "", false
	}
	open := `data-face-panel="genui">`
	start := strings.Index(chapter, open)
	if start < 0 {
		return "", "", false
	}
	start += len(open)
	readAt := strings.Index(chapter[start:], `<div class="dr-face dr-face-read"`)
	if readAt < 0 {
		return strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(chapter[start:]), "</div>")), "", true
	}
	genui = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(chapter[start:start+readAt]), "</div>"))
	return genui, chapter[start+readAt:], true
}

// prefix resolves a fixture chapter's export prefix (c01, c02, ...) so cases
// never hard-code chapter ordering.
func (b *synthBook) prefix(t *testing.T, slug string) string {
	t.Helper()
	chapter, err := b.fixture.Chapter(slug)
	if err != nil {
		t.Fatalf("fixture chapter %s: %v", slug, err)
	}
	if prefix := b.prefixes[slug]; prefix != "" {
		return prefix
	}
	return chapter.Prefix
}

func (b *synthBook) exportedPrefixes() []string {
	prefixes := make([]string, 0, len(b.prefixes))
	for _, chapter := range b.fixture.Chapters {
		if prefix := b.prefixes[chapter.Slug]; prefix != "" {
			prefixes = append(prefixes, prefix)
		}
	}
	return prefixes
}

func (b *synthBook) mustPanels(t *testing.T, variant, prefix string) (string, string) {
	t.Helper()
	genui, read, ok := b.panels(variant, prefix)
	if !ok {
		t.Fatalf("%s export has no chapter %s", variant, prefix)
	}
	return genui, read
}

var htmlIDRE = regexp.MustCompile(`\sid="([^"]+)"`)

func duplicateIDs(doc string) map[string]int {
	counts := map[string]int{}
	for _, match := range htmlIDRE.FindAllStringSubmatch(doc, -1) {
		counts[match[1]]++
	}
	duplicates := map[string]int{}
	for id, count := range counts {
		if count > 1 {
			duplicates[id] = count
		}
	}
	return duplicates
}

func duplicateSummary(duplicates map[string]int) string {
	if len(duplicates) == 0 {
		return "no duplicate ids"
	}
	ids := make([]string, 0, len(duplicates))
	for id := range duplicates {
		ids = append(ids, fmt.Sprintf("%s×%d", id, duplicates[id]))
	}
	sort.Strings(ids)
	return "duplicate ids: " + strings.Join(ids, ", ")
}

// ---------------------------------------------------------------------------
// Reader-visible HTML probes
// ---------------------------------------------------------------------------

// moduleSection returns one rendered module section by its statement name.
func moduleSection(chapter, prefix, name string) (string, bool) {
	idAt := strings.Index(chapter, fmt.Sprintf(`id="%s-g-%s"`, prefix, name))
	if idAt < 0 {
		return "", false
	}
	open := strings.LastIndex(chapter[:idAt], "<section")
	if open < 0 {
		return "", false
	}
	end := strings.Index(chapter[idAt:], "</section>")
	if end < 0 {
		return "", false
	}
	return chapter[open : idAt+end], true
}

func mustModule(t *testing.T, chapter, prefix, name string) string {
	t.Helper()
	module, ok := moduleSection(chapter, prefix, name)
	if !ok {
		t.Fatalf("chapter has no module %s-g-%s", prefix, name)
	}
	return module
}

var (
	legendGroupRE = regexp.MustCompile(`(?s)<g class="dr-chart-legend">(.*?)</g>`)
	svgTextTagRE  = regexp.MustCompile(`(?s)<text([^>]*)>(.*?)</text>`)
	tagRE         = regexp.MustCompile(`(?s)<[^>]+>`)
	attrRE        = func(name string) *regexp.Regexp {
		return regexp.MustCompile(`\b` + name + `="([^"]*)"`)
	}
	popoverRE = regexp.MustCompile(`(?s)<span class="dr-source-popover"[^>]*>(.*?)</span>`)
	detailsRE = regexp.MustCompile(`(?s)<details.*?</details>`)
)

func attrValue(raw, name string) string {
	match := attrRE(name).FindStringSubmatch(raw)
	if len(match) < 2 {
		return ""
	}
	return match[1]
}

func plainText(raw string) string {
	return strings.Join(strings.Fields(tagRE.ReplaceAllString(raw, " ")), " ")
}

// chartLegendLabels returns the legend text of one exported chart.
func chartLegendLabels(module string) []string {
	match := legendGroupRE.FindStringSubmatch(module)
	if len(match) < 2 {
		return nil
	}
	labels := []string{}
	for _, text := range svgTextTagRE.FindAllStringSubmatch(match[1], -1) {
		labels = append(labels, plainText(text[2]))
	}
	return labels
}

// svgFigure is one exported `<svg>` reduced to what a geometry check needs: its
// own declared viewBox and the numbers its `<text>` elements actually carry.
type svgFigure struct {
	ViewBox []float64
	Labels  []svgLabel
}

type svgLabel struct {
	X        float64
	Y        float64
	FontSize float64
	Text     string
}

func parseSVG(module string) (svgFigure, bool) {
	start := strings.Index(module, "<svg")
	if start < 0 {
		return svgFigure{}, false
	}
	end := strings.Index(module[start:], "</svg>")
	if end < 0 {
		return svgFigure{}, false
	}
	tagEnd := strings.Index(module[start:], ">")
	if tagEnd < 0 {
		return svgFigure{}, false
	}
	tag := module[start : start+tagEnd]
	figure := svgFigure{}
	for _, field := range strings.Fields(attrValue(tag, "viewBox")) {
		value, err := strconv.ParseFloat(field, 64)
		if err != nil {
			return svgFigure{}, false
		}
		figure.ViewBox = append(figure.ViewBox, value)
	}
	for _, text := range svgTextTagRE.FindAllStringSubmatch(module[start:start+end], -1) {
		label := svgLabel{Text: plainText(text[2])}
		label.X, _ = strconv.ParseFloat(attrValue(text[1], "x"), 64)
		label.Y, _ = strconv.ParseFloat(attrValue(text[1], "y"), 64)
		label.FontSize, _ = strconv.ParseFloat(attrValue(text[1], "font-size"), 64)
		figure.Labels = append(figure.Labels, label)
	}
	if len(figure.ViewBox) != 4 {
		return svgFigure{}, false
	}
	return figure, true
}

// defaultVisibleText strips everything a reader must open or hover to see: a
// caveat that only lives inside a preview popover or a collapsed disclosure is
// not on the default reading path (ADR 0008 §8).
func defaultVisibleText(module string) string {
	stripped := popoverRE.ReplaceAllString(module, " ")
	stripped = detailsRE.ReplaceAllString(stripped, " ")
	return plainText(stripped)
}

// staticDeadLinks returns `href="#target"` links whose target id does not exist
// in the same document. It is the no-JS check: with scripting disabled nothing
// can repair a dead anchor at read time.
var staticHrefRE = regexp.MustCompile(`href="#([^"]+)"`)

func staticDeadLinks(doc string) []string {
	ids := map[string]bool{}
	for _, match := range htmlIDRE.FindAllStringSubmatch(doc, -1) {
		ids[match[1]] = true
	}
	dead := []string{}
	seen := map[string]bool{}
	for _, match := range staticHrefRE.FindAllStringSubmatch(doc, -1) {
		target := match[1]
		if ids[target] || seen[target] || strings.HasPrefix(target, "dr-") {
			continue
		}
		seen[target] = true
		dead = append(dead, target)
	}
	sort.Strings(dead)
	return dead
}

// componentMarkers classifies the reader-visible component of a module. The
// order is canonical so a fingerprint is stable across renders.
var componentMarkers = []struct {
	kind   string
	marker string
}{
	{"chart", `class="dr-chart `},
	{"image", `class="dr-image"`},
	{"list", `class="dr-list `},
	{"popover", `class="dr-popover"`},
	{"quote", `class="dr-quote"`},
	{"svg", `class="dr-svg"`},
	{"table", `class="dr-table`},
	{"text", `class="dr-text `},
	{"title", `class="dr-title`},
}

// moduleComponents returns the sorted component kinds inside one module.
func moduleComponents(module string) []string {
	kinds := []string{}
	for _, marker := range componentMarkers {
		if strings.Contains(module, marker.marker) {
			kinds = append(kinds, marker.kind)
		}
	}
	return kinds
}

// chapterSkeleton renders one chapter's module-by-module component fingerprint.
// It reads the export, so two chapters share a fingerprint only if the reader
// actually receives the same skeleton.
func chapterSkeleton(chapter, prefix string) []string {
	modules := []string{}
	rest := chapter
	for {
		marker := fmt.Sprintf(`<section id="%s-g-`, prefix)
		start := strings.Index(rest, marker)
		if start < 0 {
			break
		}
		open := start
		end := strings.Index(rest[start:], "</section>")
		if end < 0 {
			modules = append(modules, rest[open:])
			break
		}
		modules = append(modules, rest[open:start+end])
		rest = rest[start+end+len("</section>"):]
	}
	fingerprint := make([]string, 0, len(modules))
	for _, module := range modules {
		fingerprint = append(fingerprint, strings.Join(moduleComponents(module), "+"))
	}
	return fingerprint
}

// identicalSkeletonPairs returns the chapter prefixes whose skeleton repeats.
func identicalSkeletonPairs(prefixes []string, skeletons map[string][]string) [][2]string {
	pairs := [][2]string{}
	for i := 0; i < len(prefixes); i++ {
		for j := i + 1; j < len(prefixes); j++ {
			if len(skeletons[prefixes[i]]) == 0 || len(skeletons[prefixes[j]]) == 0 {
				continue
			}
			if strings.Join(skeletons[prefixes[i]], "|") == strings.Join(skeletons[prefixes[j]], "|") {
				pairs = append(pairs, [2]string{prefixes[i], prefixes[j]})
			}
		}
	}
	return pairs
}

func chapterPrefixes(fixture *testkit.Fixture) []string {
	prefixes := make([]string, 0, len(fixture.Chapters))
	for _, chapter := range fixture.Chapters {
		prefixes = append(prefixes, chapter.Prefix)
	}
	return prefixes
}

func prefixOf(book *synthBook, slug string) string {
	if prefix := book.prefixes[slug]; prefix != "" {
		return prefix
	}
	chapter, err := book.fixture.Chapter(slug)
	if err != nil {
		return ""
	}
	return chapter.Prefix
}

func citedBlockIDs(fixture *testkit.Fixture, slug string, texts ...string) ([]string, error) {
	ids := make([]string, 0, len(texts))
	for _, text := range texts {
		id, err := fixture.BlockID(slug, text)
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// structuredCode extracts the machine-readable code of a rejection so a case
// can assert the exact gate it expects, not just "some error".
func structuredCode(err error) string {
	if err == nil {
		return "none"
	}
	var validation *view.ValidationError
	if errors.As(err, &validation) {
		return validation.Code
	}
	if errors.Is(err, ErrStaleCleanRules) {
		return codeStaleCleanRules
	}
	if errors.Is(err, ErrReadingPlanRequired) {
		return codeReadingPlanRequired
	}
	var coded interface{ ErrorCode() string }
	if errors.As(err, &coded) {
		return coded.ErrorCode()
	}
	text := err.Error()
	if index := strings.Index(text, ":"); index > 0 {
		head := text[:index]
		if head == strings.ToUpper(head) && !strings.ContainsAny(head, " \t") && len(head) > 3 {
			return head
		}
	}
	return "none"
}

// deliveryIssuesOf returns every structured publication diagnostic a formal
// export reported, so a case can assert the whole repair surface.
func deliveryIssuesOf(err error) []VerifyIssue {
	var delivery *DeliveryValidationError
	if errors.As(err, &delivery) {
		return delivery.Issues
	}
	var verification *VerificationError
	if errors.As(err, &verification) {
		return verification.Issues
	}
	return nil
}

// chapterStepTarget reads the adjacent physical chapter rendered into a
// chapter's own navigation control.
func chapterStepTarget(chapter string, delta int) string {
	marker := fmt.Sprintf(`data-chapter-step="%d" data-chapter-target="`, delta)
	start := strings.Index(chapter, marker)
	if start < 0 {
		return ""
	}
	start += len(marker)
	end := strings.Index(chapter[start:], `"`)
	if end < 0 {
		return ""
	}
	return chapter[start : start+end]
}

// expectedStep is the behaviour the reader expects: exactly one chapter each
// way, clamped at the ends.
func expectedStep(chapters []string, active string, delta int) string {
	index := 0
	for position, chapter := range chapters {
		if chapter == active {
			index = position
			break
		}
	}
	index += delta
	if index < 0 {
		index = 0
	}
	if index >= len(chapters) {
		index = len(chapters) - 1
	}
	return chapters[index]
}

func strictValidationError(t *testing.T, docPath string) error {
	t.Helper()
	docBytes, err := os.ReadFile(docPath)
	if err != nil {
		t.Fatalf("read fixture doc: %v", err)
	}
	manifest, _, err := bundle.LoadManifest(docPath, docBytes)
	if err != nil {
		t.Fatalf("load fixture manifest: %v", err)
	}
	raw, err := os.ReadFile(bundle.ViewPath(docPath))
	if err != nil {
		t.Fatalf("read fixture view: %v", err)
	}
	parsed, err := view.ReadView(raw)
	if err != nil {
		t.Fatalf("parse fixture view: %v", err)
	}
	_, err = view.ValidateWithOptions(docPath, docBytes, parsed.Statements, parsed.Envelope.Sources, view.ValidateOptions{
		Profile: manifest.Profile, StrictEditorial: true,
	})
	return err
}

func validationCode(err error) string { return structuredCode(err) }

var (
	renderedTableRE = regexp.MustCompile(`(?s)<table class="dr-table">(.*?)</table>`)
	tableHeaderRE   = regexp.MustCompile(`(?s)<th[^>]*>(.*?)</th>`)
	headerTagRE     = regexp.MustCompile(`<[^>]+>`)
)

// bannedKVPairs mirrors the validator's GENERIC_KV_TABLE list so a published
// table can be classified without trusting the module that produced it.
var bannedKVPairs = map[string]bool{
	"指标|数值": true, "项目|事实": true, "项目|数值": true, "对象|事实": true,
	"案例|事实": true, "项目|原文事实": true, "metric|value": true, "item|fact": true,
	"key|value": true, "fact|detail": true, "indicator|value": true,
}

func normalizeHeader(raw string) string {
	raw = strings.ToLower(headerTagRE.ReplaceAllString(raw, ""))
	var out strings.Builder
	for _, r := range raw {
		if unicode.IsSpace(r) || unicode.IsPunct(r) {
			continue
		}
		out.WriteRune(r)
	}
	return out.String()
}

// bannedKVTableCount counts published two-column key-value tables whose only
// visual is a banned generic pair.
func bannedKVTableCount(doc string) int {
	count := 0
	for _, table := range renderedTableRE.FindAllStringSubmatch(doc, -1) {
		headers := tableHeaderRE.FindAllStringSubmatch(table[1], -1)
		if len(headers) != 2 {
			continue
		}
		if bannedKVPairs[normalizeHeader(headers[0][1])+"|"+normalizeHeader(headers[1][1])] {
			count++
		}
	}
	return count
}

// fundingDimensions are the comparison dimensions a shared axis must match. A
// legend that mixes two of them is an incomparable shared axis (`c80`).
var fundingDimensions = []struct {
	name    string
	markers []string
}{
	{"pledge", []string{"承诺", "pledge", "promised"}},
	{"valuation", []string{"估值", "valuation"}},
	{"spend", []string{"支出", "花费", "spend"}},
}

// sharedIncomparableAxis returns the distinct dimensions a single chart plots.
func sharedIncomparableAxis(module string) []string {
	found := map[string]bool{}
	for _, label := range chartLegendLabels(module) {
		lower := strings.ToLower(label)
		for _, dimension := range fundingDimensions {
			for _, marker := range dimension.markers {
				if strings.Contains(lower, marker) {
					found[dimension.name] = true
				}
			}
		}
	}
	dimensions := make([]string, 0, len(found))
	for name := range found {
		dimensions = append(dimensions, name)
	}
	sort.Strings(dimensions)
	return dimensions
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// ---------------------------------------------------------------------------
// Registry
// ---------------------------------------------------------------------------

// counterexamples returns the registered #21–#27 failure shapes.
func counterexamples(t *testing.T, book *synthBook) []testkit.Counterexample {
	t.Helper()
	return []testkit.Counterexample{
		{
			ID: "CX-21-01", Issue: "#21", Class: "chapter-structure",
			Trigger:  "open an article chapter that has no GenUI view",
			Expected: "a chapter without a canvas opens at readable content and never presents an empty deep-read face",
			Run: func() (testkit.Outcome, error) {
				prefix := book.prefix(t, "generated-headings")
				chapter, found := book.chapter(variantTranslated, prefix)
				if !found {
					return testkit.Outcome{}, fmt.Errorf("no GenUI-less article %s in translated export", prefix)
				}
				hasRead := strings.Contains(chapter, `data-face-panel="read"`)
				hasGenUI := strings.Contains(chapter, `data-face-panel="genui"`)
				passing := hasRead && !hasGenUI && strings.Contains(chapter, `data-has-genui="false"`)
				detail := fmt.Sprintf("%s read face=%v, GenUI face=%v", prefix, hasRead, hasGenUI)
				return testkit.Outcome{Reproduced: !passing, Passing: passing, Detail: detail}, nil
			},
		},
		{
			ID: "CX-21-02", Issue: "#21", Class: "content-roles",
			Trigger:  "ingest and export a book whose second chapter is a promotional page",
			Expected: "promotional pages leave the article reading order and never appear as a chapter entry",
			Run: func() (testkit.Outcome, error) {
				doc := book.html[variantTranslated]
				chapterPresent := strings.Contains(doc, `data-title-original="Featured Tools"`)
				tocLink := strings.Contains(doc, `data-title-original="Featured Tools"`) || strings.Contains(doc, `>Featured Tools</span>`)
				passing := !chapterPresent && !tocLink
				detail := fmt.Sprintf("promotional chapter=%v toc=%v", chapterPresent, tocLink)
				return testkit.Outcome{Reproduced: !passing, Passing: passing, Detail: detail}, nil
			},
		},
		{
			ID: "CX-21-03", Issue: "#21", Class: "chapter-structure",
			Trigger:  "navigate to a section-divider page that has no GenUI view",
			Expected: "a section divider groups articles in the contents instead of opening a blank reading face",
			Run: func() (testkit.Outcome, error) {
				doc := book.html[variantTranslated]
				chapterPresent := strings.Contains(doc, `data-title-original="Section Two · Field Notes"`)
				grouped := strings.Contains(doc, `data-section="Section Two · Field Notes"`) && strings.Contains(doc, `<h2>Section Two · Field Notes</h2>`)
				passing := !chapterPresent && grouped
				return testkit.Outcome{
					Reproduced: !passing,
					Passing:    passing,
					Detail:     fmt.Sprintf("divider chapter=%v, TOC group=%v", chapterPresent, grouped),
				}, nil
			},
		},
		{
			ID: "CX-21-04", Issue: "#21", Class: "chapter-structure",
			Trigger:  "open a four-table indicator page that has no GenUI view",
			Expected: "all four indicator tables are on the default reading path, zoomable and printable",
			Run: func() (testkit.Outcome, error) {
				prefix := book.prefix(t, "markets")
				chapter, found := book.chapter(variantTranslated, prefix)
				if !found {
					return testkit.Outcome{}, fmt.Errorf("no indicator chapter %s in translated export", prefix)
				}
				hasGenUI := strings.Contains(chapter, `data-face-panel="genui"`)
				// The reading face holds both language branches, so four
				// tables appear twice in translated mode.
				tables := strings.Count(chapter, "<table") / 2
				passing := !hasGenUI && tables == 4 && strings.Contains(chapter, `data-tier="read_only"`)
				return testkit.Outcome{
					Reproduced: !passing,
					Passing:    passing,
					Detail:     fmt.Sprintf("%s GenUI face=%v, reading-face tables=%d", prefix, hasGenUI, tables),
				}, nil
			},
		},
		{
			ID: "CX-21-05", Issue: "#21", Class: "reader-navigation",
			Trigger:  "open chapter two, then press next chapter (and previous from chapter three)",
			Expected: "next/previous move exactly one chapter each way, controls belong to the visible chapter, and the URL hash selects its chapter",
			Run: func() (testkit.Outcome, error) {
				chapters := book.exportedPrefixes()
				second, third := chapters[1], chapters[2]
				// True expectations: one chapter each way, never id[0].
				wantNextFromTwo := expectedStep(chapters, second, 1)
				wantPrevFromThree := expectedStep(chapters, third, -1)
				secondChapter, secondFound := book.chapter(variantTranslated, second)
				thirdChapter, thirdFound := book.chapter(variantTranslated, third)
				if !secondFound || !thirdFound {
					return testkit.Outcome{}, fmt.Errorf("adjacent navigation chapters are missing")
				}
				gotNextFromTwo := chapterStepTarget(secondChapter, 1)
				gotPrevFromThree := chapterStepTarget(thirdChapter, -1)
				hashRestore := strings.Contains(runtimeJS, "hashchange") || strings.Contains(runtimeJS, "popstate")
				rootCounted := strings.Contains(runtimeJS, `root.setAttribute('data-chapter'`) && strings.Contains(runtimeJS, `all('[data-chapter]')`)
				// Controls must sit inside the chapter they navigate.
				scoped := 0
				for _, prefix := range chapters {
					chapter, found := book.chapter(variantTranslated, prefix)
					if !found {
						return testkit.Outcome{}, fmt.Errorf("no chapter %s in translated export", prefix)
					}
					if strings.Contains(chapter, `class="dr-chapter-nav"`) &&
						strings.Contains(chapter, `data-chapter-step="1"`) &&
						strings.Contains(chapter, `data-chapter-step="-1"`) {
						scoped++
					}
				}
				reproduced := (!hashRestore || gotNextFromTwo != wantNextFromTwo || gotPrevFromThree != wantPrevFromThree)
				passing := hashRestore && !rootCounted &&
					gotNextFromTwo == wantNextFromTwo && gotPrevFromThree == wantPrevFromThree &&
					scoped == len(chapters)
				detail := fmt.Sprintf(
					"next(%s)=%s want %s; prev(%s)=%s want %s; hash/history restore=%v; root counted=%v; per-chapter controls=%d/%d",
					second, gotNextFromTwo, wantNextFromTwo,
					third, gotPrevFromThree, wantPrevFromThree,
					hashRestore, rootCounted, scoped, len(chapters),
				)
				return testkit.Outcome{Reproduced: reproduced, Passing: passing, Detail: detail}, nil
			},
		},
		{
			ID: "CX-21-06", Issue: "#21", Class: "dom-identity",
			Trigger:  "export two chapters that each contain one Popover",
			Expected: "every DOM id is unique across the whole book, including popover and preview ids",
			Run: func() (testkit.Outcome, error) {
				duplicates := duplicateIDs(book.html[variantTranslated])
				return testkit.Outcome{
					Reproduced: len(duplicates) > 0,
					Passing:    len(duplicates) == 0,
					Detail:     duplicateSummary(duplicates),
				}, nil
			},
		},
		{
			ID: "CX-21-07", Issue: "#21", Class: "no-js-degradation",
			Trigger:  "export with --no-js and open the file offline",
			Expected: "all content, images, and evidence stay readable with ordinary links and disclosure controls, and every static evidence link resolves",
			Run: func() (testkit.Outcome, error) {
				doc := book.html[variantNoJS]
				chapters := strings.Count(doc, `data-chapter="c`)
				noScript := !strings.Contains(doc, "<script")
				prose := strings.Contains(doc, "2024 年 3 月，河畔观测站作为志愿团体成立。") &&
					strings.Contains(doc, "四张来自合成来源的指标表。")
				dead := staticDeadLinks(doc)
				passing := noScript && chapters == 4 && prose && len(dead) == 0
				return testkit.Outcome{
					Reproduced: !passing,
					Passing:    passing,
					Detail: fmt.Sprintf("script-free=%v chapters=%d prose=%v dead static links=%d %v",
						noScript, chapters, prose, len(dead), dead),
				}, nil
			},
		},
		{
			ID: "CX-21-08", Issue: "#21", Class: "chapter-structure",
			Trigger:  "ingest a synthetic EPUB whose indicator chapter carries four PNG tables, then export it",
			Expected: "every source indicator image reaches the delivery as a readable, printable inline image",
			Run: func() (testkit.Outcome, error) {
				root := t.TempDir()
				epubPath, err := testkit.BuildIndicatorEPUB(root)
				if err != nil {
					return testkit.Outcome{}, fmt.Errorf("build synthetic indicator EPUB: %w", err)
				}
				ingested, err := ingest.Ingest(epubPath, filepath.Join(root, "book"), ingest.Options{})
				if err != nil {
					return testkit.Outcome{}, fmt.Errorf("ingest synthetic indicator EPUB: %w", err)
				}
				outPath := filepath.Join(root, "indicator-export.html")
				if _, err := ExportBook(ingested.OutDir, nil, outPath, ExportOptions{Mode: bundle.ReadModeOriginal}); err != nil {
					return testkit.Outcome{}, fmt.Errorf("export synthetic indicator book: %w", err)
				}
				data, err := os.ReadFile(outPath)
				if err != nil {
					return testkit.Outcome{}, err
				}
				doc := string(data)
				images := strings.Count(doc, "<img")
				pngDataURIs := regexp.MustCompile(`<img[^>]+src="data:image/png;base64,`).FindAllString(doc, -1)
				alts := regexp.MustCompile(`<img[^>]+alt="[^"]+"`).FindAllString(doc, -1)
				detail := fmt.Sprintf("ingested images=%d, exported <img>=%d, inline PNG=%d, with alt=%d",
					ingested.ImageCount, images, len(pngDataURIs), len(alts))
				passing := ingested.ImageCount == 4 && len(pngDataURIs) == 4 && len(alts) == 4
				return testkit.Outcome{Reproduced: !passing, Passing: passing, Detail: detail}, nil
			},
		},
		{
			ID: "CX-22-01", Issue: "#22", Class: "citation-chain",
			Trigger:  "one module cites three supporting paragraphs",
			Expected: "all three passages are retained, navigable, previewable, and returnable from that module",
			Run: func() (testkit.Outcome, error) {
				ids, err := citedBlockIDs(book.fixture, "quiet-rivers",
					"In March 2024 the riverside observatory was founded as a volunteer group.",
					"In July 2026 it published a five-year plan that runs to 2030.",
					"Most of the new funding comes from mandatory membership dues rather than voluntary grants, and the figures rest on limited public information.")
				if err != nil {
					return testkit.Outcome{}, err
				}
				prefix := book.prefix(t, "quiet-rivers")
				chapter, found := book.chapter(variantTranslated, prefix)
				if !found {
					return testkit.Outcome{}, errors.New("no quiet-rivers chapter in translated export")
				}
				module := mustModule(t, chapter, prefix, "m6")
				jumps, previews, returns := 0, 0, 0
				for _, id := range ids {
					if strings.Contains(module, fmt.Sprintf(`data-jump-target="#%s-%s"`, prefix, id)) {
						jumps++
					}
					// Preview content must actually hold the cited passage, in
					// either the translated or the original language form.
					variants := passageVariants(chapter, prefix, id)
					for _, popover := range popoverRE.FindAllStringSubmatch(module, -1) {
						if matchesAny(plainText(popover[1]), variants) {
							previews++
							break
						}
					}
					// Return path: the cited paragraph links back to this module.
					if strings.Contains(chapter, fmt.Sprintf(`data-jump-genui="#%s-g-m6"`, prefix)) &&
						strings.Contains(chapter, fmt.Sprintf(`id="%s-%s"`, prefix, id)) {
						returns++
					}
				}
				passing := jumps == len(ids) && previews == len(ids) && returns == len(ids)
				detail := fmt.Sprintf("cited=%d module jumps=%d previews-with-passage=%d returns=%d",
					len(ids), jumps, previews, returns)
				return testkit.Outcome{Reproduced: !passing, Passing: passing, Detail: detail}, nil
			},
		},
		{
			ID: "CX-22-02", Issue: "#22", Class: "citation-chain",
			Trigger:  "switch the translated export to EN, then press a citation jump",
			Expected: "the jump targets the exact cited paragraph as a visible anchor in the active language branch",
			Run: func() (testkit.Outcome, error) {
				prefix := book.prefix(t, "quiet-rivers")
				chapter, found := book.chapter(variantTranslated, prefix)
				if !found {
					return testkit.Outcome{}, errors.New("no quiet-rivers chapter in translated export")
				}
				ids, err := citedBlockIDs(book.fixture, "quiet-rivers",
					"In March 2024 the riverside observatory was founded as a volunteer group.")
				if err != nil {
					return testkit.Outcome{}, err
				}
				anchor := fmt.Sprintf(`id="%s-%s"`, prefix, ids[0])
				originalAnchor := fmt.Sprintf(`id="%s-orig-%s"`, prefix, ids[0])
				translatedAt := strings.Index(chapter, `class="dr-translated"`)
				originalAt := strings.Index(chapter, `class="dr-orig"`)
				anchorAt := strings.Index(chapter, anchor)
				if translatedAt < 0 || originalAt < 0 || anchorAt < 0 {
					return testkit.Outcome{}, fmt.Errorf("chapter lacks the translated/original branches or the cited anchor (anchor=%v)", anchorAt >= 0)
				}
				// Physical IDs are branch-namespaced; the runtime resolves the
				// shared logical data-block-id in the active language.
				enBranch := chapter[originalAt:]
				enAnchor := strings.Contains(enBranch, originalAnchor) && strings.Contains(enBranch, `data-block-id="`+ids[0]+`"`)
				logicalRuntime := strings.Contains(runtimeJS, "function logicalBlockTarget") && strings.Contains(runtimeJS, "opts.blockID")
				passing := enAnchor && logicalRuntime
				return testkit.Outcome{
					Reproduced: !passing,
					Passing:    passing,
					Detail: fmt.Sprintf("cited logical anchor %s has unique EN physical anchor=%v, runtime logical resolver=%v",
						ids[0], enAnchor, logicalRuntime),
				}, nil
			},
		},
		{
			ID: "CX-22-03", Issue: "#22", Class: "citation-chain",
			Trigger:  "preview a cited paragraph while reading in zh-CN",
			Expected: "the preview shows the passage in the active reading language",
			Run: func() (testkit.Outcome, error) {
				prefix := book.prefix(t, "quiet-rivers")
				chapter, found := book.chapter(variantTranslated, prefix)
				if !found {
					return testkit.Outcome{}, errors.New("no quiet-rivers chapter in translated export")
				}
				module := mustModule(t, chapter, prefix, "m6")
				open := `<span class="dr-source-popover" popover id="`
				start := strings.Index(module, open)
				if start < 0 {
					return testkit.Outcome{}, errors.New("no m6 citation preview in translated export")
				}
				start += len(open)
				idEnd := strings.Index(module[start:], `">`)
				if idEnd < 0 {
					return testkit.Outcome{}, errors.New("malformed m6 citation preview")
				}
				start += idEnd + len(`">`)
				end := strings.Index(module[start:], "</span>")
				preview := module[start : start+end]
				hasHan := strings.ContainsFunc(preview, func(r rune) bool { return r >= 0x4E00 && r <= 0x9FFF })
				return testkit.Outcome{
					Reproduced: !hasHan,
					Passing:    hasHan,
					Detail:     fmt.Sprintf("preview=%q", preview),
				}, nil
			},
		},
		{
			ID: "CX-22-04", Issue: "#22", Class: "citation-chain",
			Trigger:  "keep a citation for a module that was deleted, then open the reading face",
			Expected: "stale citations are reported or cleaned, never rendered as a dead back-link",
			Run: func() (testkit.Outcome, error) {
				// A deleted statement is a hard export error, never a published
				// reading face containing a dead ↩ 图解 back-link.
				fixture, err := testkit.BuildMiniBook(t.TempDir(), "Stale Citation", []testkit.ChapterSpec{{
					Index: 1, Slug: "dead-cite", Title: "Dead Cite", Role: testkit.RoleArticle, Lax: true,
					Head: `head = Col([Title("失效引用", "xl"), Text("合成夹具：一条指向已删除模块的引用。", "sm")])`,
					Blocks: []testkit.Block{
						{Kind: "h1", EN: "Dead Cite", ZH: "失效引用页"},
						{Kind: "h2", EN: "Citations", ZH: "引用"},
						{Kind: "p", EN: "This paragraph cites a module that was deleted.", ZH: "这一段引用了一个已被删除的模块。"},
					},
					Modules: []testkit.Module{{
						Name: "n1", Heading: "Citations", Cites: []int{2},
						Children: `Title("01 术语与声音", "md"), Quote("河流记得每一次改道。", "合成档案")`,
					}},
					DeadLinks: map[string][]int{"gone": {2}},
				}})
				if err != nil {
					return testkit.Outcome{}, err
				}
				outPath := filepath.Join(t.TempDir(), "stale-citation.html")
				_, exportErr := ExportBook(fixture.BookDir, nil, outPath, ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN", AllChapters: true})
				code := structuredCode(exportErr)
				_, readErr := os.ReadFile(outPath)
				passing := code == codeUnboundClaim && errors.Is(readErr, os.ErrNotExist)
				return testkit.Outcome{
					Reproduced: exportErr == nil,
					Passing:    passing,
					Detail:     fmt.Sprintf("export code=%s, HTML withheld=%v", code, errors.Is(readErr, os.ErrNotExist)),
				}, nil
			},
		},
		{
			ID: "CX-23-01", Issue: "#23", Class: "fact-binding",
			Trigger:  "bind the 2024 year to the plan-publication event while the source dates it July 2026",
			Expected: "a timeline node's year must follow the event it describes, and a mismatch must be rejected",
			Run: func() (testkit.Outcome, error) {
				genui, read := book.mustPanels(t, variantTranslated, book.prefix(t, "quiet-rivers"))
				node := `dr-list-marker">2024</span>`
				start := strings.Index(genui, node)
				misbound := start >= 0 && strings.Contains(genui[start:minInt(start+220, len(genui))], "计划发布")
				sourceDated := strings.Contains(read, "2026 年 7 月") || strings.Contains(read, "In July 2026")
				return testkit.Outcome{
					Reproduced: misbound && sourceDated,
					Passing:    !misbound,
					Detail:     fmt.Sprintf("2024 bound to plan publication=%v, source dates it 2026=%v", misbound, sourceDated),
				}, nil
			},
		},
		{
			ID: "CX-23-02", Issue: "#23", Class: "fact-binding",
			Trigger:  "render the funding claim without its decisive qualification",
			Expected: "the mandatory-dues and limited-information caveat is co-displayed with the claim on the default visible path",
			Run: func() (testkit.Outcome, error) {
				prefix := book.prefix(t, "quiet-rivers")
				chapter, found := book.chapter(variantTranslated, prefix)
				if !found {
					return testkit.Outcome{}, errors.New("no quiet-rivers chapter in translated export")
				}
				module := mustModule(t, chapter, prefix, "m6")
				visible := defaultVisibleText(module)
				claim := strings.Contains(visible, "强制会费")
				caveatOnPath := strings.Contains(visible, "有限的公开信息")
				// A caveat that only exists inside a preview popover or a
				// collapsed disclosure is explicitly not enough (ADR 0008 §8).
				caveatInPreview := false
				for _, popover := range popoverRE.FindAllStringSubmatch(module, -1) {
					if strings.Contains(popover[1], "有限的公开信息") {
						caveatInPreview = true
					}
				}
				detail := fmt.Sprintf("claim on default path=%v, caveat on default path=%v, caveat only in preview=%v",
					claim, caveatOnPath, caveatInPreview && !caveatOnPath)
				return testkit.Outcome{
					Reproduced: claim && !caveatOnPath,
					Passing:    claim && caveatOnPath,
					Detail:     detail,
				}, nil
			},
		},
		{
			ID: "CX-23-03", Issue: "#23", Class: "calculation",
			Trigger:  "chart a precise 49% derived from an unspecified \"further 2%\"",
			Expected: "reported values, derived result, explicit assumption label, and formula/inputs are all separately visible (49% pp vs 48.06% relative)",
			Run: func() (testkit.Outcome, error) {
				prefix := book.prefix(t, "quiet-rivers")
				chapter, found := book.chapter(variantTranslated, prefix)
				if !found {
					return testkit.Outcome{}, errors.New("no quiet-rivers chapter in translated export")
				}
				module := mustModule(t, chapter, prefix, "m2")
				text := defaultVisibleText(module)
				reported := strings.Contains(text, " 36") || strings.Contains(text, "36%")
				reported = reported && (strings.Contains(text, " 47") || strings.Contains(text, "47%"))
				result := strings.Contains(text, "49")
				assumption := strings.Contains(text, "百分点") || strings.Contains(text, "48.06") ||
					strings.Contains(text, "假设：") || strings.Contains(text, "假定")
				formula := strings.Contains(text, "2,000") || strings.Contains(text, "2000") ||
					(strings.Contains(text, "=") && strings.Count(text, "2") > 0)
				passing := reported && result && assumption && formula
				reproduced := reported && result && (!assumption || !formula)
				detail := fmt.Sprintf("reported values=%v, derived result=%v, explicit assumption label=%v, formula/inputs=%v",
					reported, result, assumption, formula)
				return testkit.Outcome{Reproduced: reproduced, Passing: passing, Detail: detail}, nil
			},
		},
		{
			ID: "CX-23-04", Issue: "#23", Class: "comparability",
			Trigger:  "plot a one-year national total beside a five-year regional total on one axis",
			Expected: "incomparable geographies, periods, or definitions never share an axis; small multiples or a table is used",
			Run: func() (testkit.Outcome, error) {
				prefix := book.prefix(t, "quiet-rivers")
				chapter, found := book.chapter(variantTranslated, prefix)
				if !found {
					return testkit.Outcome{}, errors.New("no quiet-rivers chapter in translated export")
				}
				module := mustModule(t, chapter, prefix, "m3")
				labels := chartLegendLabels(module)
				shared := len(labels) >= 2 && strings.Contains(strings.Join(labels, " "), "单年") &&
					strings.Contains(strings.Join(labels, " "), "五年")
				return testkit.Outcome{
					Reproduced: shared,
					Passing:    !shared,
					Detail:     fmt.Sprintf("one chart plots observation periods %v", labels),
				}, nil
			},
		},
		{
			ID: "CX-23-05", Issue: "#23", Class: "geometry",
			Trigger:  "render an SVG whose label is wider than its own viewBox",
			Expected: "labels are measured in Go and either wrapped, shortened, or rejected before export",
			Run: func() (testkit.Outcome, error) {
				prefix := book.prefix(t, "quiet-rivers")
				chapter, found := book.chapter(variantTranslated, prefix)
				if !found {
					return testkit.Outcome{}, errors.New("no quiet-rivers chapter in translated export")
				}
				module := mustModule(t, chapter, prefix, "m4")
				// Read the geometry the reader actually receives.
				figure, ok := parseSVG(module)
				if !ok {
					return testkit.Outcome{}, errors.New("m4 has no parseable <svg> with a viewBox")
				}
				if len(figure.Labels) == 0 {
					return testkit.Outcome{}, errors.New("m4 <svg> has no <text> geometry")
				}
				overflowing := []string{}
				for _, label := range figure.Labels {
					width := testkit.TextWidthPX(label.Text, label.FontSize)
					if !testkit.TextFitsViewBox(label.Text, label.X, label.FontSize, figure.ViewBox[2]) {
						overflowing = append(overflowing, fmt.Sprintf("x=%.0f size=%.0f width=%.1f>%.1f %q",
							label.X, label.FontSize, label.X+width, figure.ViewBox[2], label.Text))
					}
				}
				detail := fmt.Sprintf("exported viewBox=%v, labels=%d, overflowing=%d %v",
					figure.ViewBox, len(figure.Labels), len(overflowing), overflowing)
				return testkit.Outcome{
					Reproduced: len(overflowing) > 0,
					Passing:    len(overflowing) == 0,
					Detail:     detail,
				}, nil
			},
		},
		{
			ID: "CX-24-01", Issue: "#24", Class: "language-attribution",
			Trigger:  "read a chapter whose generated H2 anchor exists only in the target language, in EN mode",
			Expected: "the original face hides target-language generated headings while keeping their anchors",
			Run: func() (testkit.Outcome, error) {
				chapter, found := book.chapter(variantOriginal, prefixOf(book, "generated-headings"))
				if !found {
					return testkit.Outcome{}, errors.New("no generated-headings chapter in the original export")
				}
				leaked := strings.Contains(chapter, "合成小节")
				return testkit.Outcome{
					Reproduced: leaked,
					Passing:    !leaked,
					Detail:     fmt.Sprintf("EN face renders the target-language generated heading=%v", leaked),
				}, nil
			},
		},
		{
			ID: "CX-25-01", Issue: "#25", Class: "delivery-validation",
			Trigger:  "formally export six modules whose only visual is a banned two-column key-value table",
			Expected: "formal delivery validation reports every banned generic table and refuses to publish, with GENERIC_KV_TABLE",
			Run: func() (testkit.Outcome, error) {
				// Isolated fixture: a banned table must never force the shared
				// book to be rejected once #25 lands.
				specs := []testkit.ChapterSpec{{
					Index: 1, Slug: "banned-tables", Title: "Banned Tables", Role: testkit.RoleArticle, Lax: true,
					Head: `head = Col([Title("禁用的键值表", "xl"), Text("合成夹具：六张被禁用的两列键值表。", "sm")])`,
					Blocks: []testkit.Block{
						{Kind: "h1", EN: "Banned Tables", ZH: "禁用的键值表"},
						{Kind: "h2", EN: "Tables", ZH: "表格"},
						{Kind: "p", EN: "Six banned tables are the only visual in this chapter.", ZH: "六张禁用表是本章唯一的视觉元素。"},
					},
					Modules: []testkit.Module{
						{Name: "t1", Heading: "Tables", Children: `Title("01 指标表", "md"), Table(["指标", "数值"], [["年度降水", "820 毫米"]])`},
						{Name: "t2", Heading: "Tables", Children: `Title("02 项目表", "md"), Table(["项目", "数值"], [["志愿成员", "48 人"]])`},
						{Name: "t3", Heading: "Tables", Children: `Title("03 事实表", "md"), Table(["项目", "事实"], [["退休年份", "2025"]])`},
						{Name: "t4", Heading: "Tables", Children: `Title("04 案例表", "md"), Table(["案例", "事实"], [["桥梁", "12 座"]])`},
						{Name: "t5", Heading: "Tables", Children: `Title("05 键值表", "md"), Table(["key", "value"], [["alpha", "one"]])`},
						{Name: "t6", Heading: "Tables", Children: `Title("06 指标表", "md"), Table(["indicator", "value"], [["flow", "210"]])`},
					},
				}}
				// The fixture is materialized directly: a formal export of a
				// banned table must fail, so newMiniBook would abort the case.
				fixture, err := testkit.BuildMiniBook(t.TempDir(), "Banned Tables Book", specs)
				if err != nil {
					return testkit.Outcome{}, err
				}
				chapter, err := fixture.Chapter("banned-tables")
				if err != nil {
					return testkit.Outcome{}, err
				}
				strict := strictValidationError(t, chapter.DocPath)
				strictCode := validationCode(strict)
				outPath := filepath.Join(t.TempDir(), "formal.html")
				_, exportErr := ExportBook(fixture.BookDir, nil, outPath, ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN"})
				code := structuredCode(exportErr)
				_, readErr := os.ReadFile(outPath)
				withheld := errors.Is(readErr, os.ErrNotExist)
				reported := len(deliveryIssuesOf(exportErr))
				passing := exportErr != nil && code == codeGenericKVTable && strictCode == codeGenericKVTable && withheld && reported == 6
				reproduced := exportErr == nil && !withheld
				detail := fmt.Sprintf("export code=%s, reported banned tables=%d, HTML withheld=%v, strict validator code=%s",
					code, reported, withheld, strictCode)
				return testkit.Outcome{Reproduced: reproduced, Passing: passing, Detail: detail}, nil
			},
		},
		{
			ID: "CX-25-02", Issue: "#25", Class: "delivery-validation",
			Trigger:  "formally export a table that compares real subjects on meaningful dimensions",
			Expected: "a legitimate subject-named comparison table is accepted, so the ban only rejects generic dumps",
			Run: func() (testkit.Outcome, error) {
				isolated := newMiniBook(t, "Comparable Table", []testkit.ChapterSpec{{
					Index: 1, Slug: "comparable", Title: "Comparable", Role: testkit.RoleArticle,
					Head: `head = Col([Title("可比对照", "xl"), Text("合成夹具：一张按主体命名的对照表。", "sm")])`,
					Blocks: []testkit.Block{
						{Kind: "h1", EN: "Comparable", ZH: "可比对照"},
						{Kind: "h2", EN: "Basins", ZH: "流域"},
						{Kind: "p", EN: "Two basins compared on the same dimensions.", ZH: "两条流域在同一组维度上对比。"},
					},
					Modules: []testkit.Module{{
						Name: "t1", Heading: "Basins",
						Children: `Title("01 流域对照", "md"), Table(["水域", "记录条数", "观测期"], [["甲河", "120", "2019-2026"], ["乙河", "90", "2019-2026"]])`,
					}},
				}}, map[string]variantSpec{variantTranslated: {mode: bundle.ReadModeTranslated}})
				chapter, err := isolated.fixture.Chapter("comparable")
				if err != nil {
					return testkit.Outcome{}, err
				}
				strict := strictValidationError(t, chapter.DocPath)
				published := bannedKVTableCount(isolated.html[variantTranslated])
				module := mustModule(t, isolated.html[variantTranslated], isolated.prefix(t, "comparable"), "t1")
				tables := strings.Count(module, "<table")
				passing := strict == nil && published == 0 && tables == 1
				return testkit.Outcome{
					Reproduced: !passing,
					Passing:    passing,
					Detail: fmt.Sprintf("strict validator code=%s, published banned tables=%d, rendered tables=%d",
						validationCode(strict), published, tables),
				}, nil
			},
		},
		{
			ID: "CX-25-03", Issue: "#25", Class: "delivery-validation",
			Trigger:  "export a book whose metadata records an older cleanRulesVersion",
			Expected: "stale clean rules block delivery review and report STALE_CLEAN_RULES",
			Run: func() (testkit.Outcome, error) {
				isolated := newMiniBook(t, "Stale Clean Rule", []testkit.ChapterSpec{{
					Index: 1, Slug: "stale-clean", Title: "Stale Clean", Role: testkit.RoleArticle,
					Blocks: []testkit.Block{
						{Kind: "h1", EN: "Stale Clean", ZH: "陈旧的清理规则"},
						{Kind: "p", EN: "The prepared prose is current before metadata ages.", ZH: "元数据过期前，已准备的正文是最新的。"},
					},
				}}, map[string]variantSpec{variantTranslated: {mode: bundle.ReadModeTranslated}})
				bookPath := filepath.Join(isolated.fixture.BookDir, "book.json")
				raw, err := os.ReadFile(bookPath)
				if err != nil {
					return testkit.Outcome{}, err
				}
				var metadata map[string]any
				if err := json.Unmarshal(raw, &metadata); err != nil {
					return testkit.Outcome{}, err
				}
				metadata["cleanRulesVersion"] = ingest.CurrentCleanRulesVersion - 1
				raw, err = json.Marshal(metadata)
				if err != nil {
					return testkit.Outcome{}, err
				}
				if err := os.WriteFile(bookPath, raw, 0o644); err != nil {
					return testkit.Outcome{}, err
				}
				outPath := filepath.Join(t.TempDir(), "stale.html")
				_, exportErr := ExportBook(isolated.fixture.BookDir, nil, outPath, ExportOptions{Mode: bundle.ReadModeOriginal})
				code := structuredCode(exportErr)
				passing := errors.Is(exportErr, ErrStaleCleanRules) && code == codeStaleCleanRules
				return testkit.Outcome{
					Reproduced: exportErr == nil,
					Passing:    passing,
					Detail:     fmt.Sprintf("export code=%s, stale clean rules rejected=%v", code, errors.Is(exportErr, ErrStaleCleanRules)),
				}, nil
			},
		},
		{
			ID: "CX-25-05", Issue: "#25", Class: "delivery-validation",
			Trigger:  "review a delivery whose claim record cites a statement that no longer exists",
			Expected: "a claim that cannot be bound to a live block rejects the delivery with UNBOUND_CLAIM",
			Run: func() (testkit.Outcome, error) {
				isolated := newMiniBook(t, "Unbound Claim", []testkit.ChapterSpec{{
					Index: 1, Slug: "claim", Title: "Claim", Role: testkit.RoleArticle, Lax: true,
					Head: `head = Col([Title("无法绑定判断", "xl"), Text("合成夹具：引用指向已不存在的陈述。", "sm")])`,
					Blocks: []testkit.Block{
						{Kind: "h1", EN: "Claim", ZH: "无法绑定判断"},
						{Kind: "h2", EN: "Evidence", ZH: "证据"},
						{Kind: "p", EN: "A live paragraph the module may cite.", ZH: "模块可以引用的现存段落。"},
					},
					Modules: []testkit.Module{{
						Name: "n1", Heading: "Evidence", Cites: []int{2},
						Children: `Title("01 判断", "md"), Text("新增资金大多来自强制会费。")`,
					}},
				}}, map[string]variantSpec{variantTranslated: {mode: bundle.ReadModeTranslated}})
				chapter, err := isolated.fixture.Chapter("claim")
				if err != nil {
					return testkit.Outcome{}, err
				}
				citations, err := bundle.LoadCitations(chapter.DocPath)
				if err != nil {
					return testkit.Outcome{}, err
				}
				// A stale claim binding: the statement name is not in the view.
				citations["stale-claim"] = map[string][]string{"s1": {chapter.Blocks[2].ID}}
				if err := bundle.SaveCitations(chapter.DocPath, citations); err != nil {
					return testkit.Outcome{}, err
				}
				outPath := filepath.Join(t.TempDir(), "unbound.html")
				_, exportErr := ExportBook(isolated.fixture.BookDir, nil, outPath, ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN"})
				code := structuredCode(exportErr)
				_, readErr := os.ReadFile(outPath)
				withheld := errors.Is(readErr, os.ErrNotExist)
				dangling := !withheld
				passing := exportErr != nil && code == codeUnboundClaim && withheld
				reproduced := !passing
				return testkit.Outcome{
					Reproduced: reproduced,
					Passing:    passing,
					Detail:     fmt.Sprintf("export code=%s, HTML withheld=%v, published link to a live statement=%v", code, withheld, dangling),
				}, nil
			},
		},
		{
			ID: "CX-25-04", Issue: "#25", Class: "delivery-validation",
			Trigger:  "formally export an untouched prepared chapter",
			Expected: "a genuine delivery whose recorded digest still matches its prose passes the provenance gate",
			Run: func() (testkit.Outcome, error) {
				prefix := book.prefix(t, "quiet-rivers")
				chapter, err := book.fixture.Chapter("quiet-rivers")
				if err != nil {
					return testkit.Outcome{}, err
				}
				docBytes, err := os.ReadFile(chapter.DocPath)
				if err != nil {
					return testkit.Outcome{}, err
				}
				manifest, _, err := bundle.LoadManifest(chapter.DocPath, docBytes)
				if err != nil {
					return testkit.Outcome{}, err
				}
				matches := manifest.SourceDigest == bundle.SHA256Hex(docBytes)
				_, read := book.mustPanels(t, variantTranslated, prefix)
				passing := matches && len(read) > 0
				return testkit.Outcome{
					Reproduced: !passing,
					Passing:    passing,
					Detail:     fmt.Sprintf("recorded digest matches prose=%v, reading face=%d bytes", matches, len(read)),
				}, nil
			},
		},
		{
			ID: "CX-26-01", Issue: "#26", Class: "scope-confirmation",
			Trigger:  "compile a six-chapter book with no confirmed reading plan",
			Expected: "a large multi-chapter scope is refused with READING_PLAN_REQUIRED until the reading plan is confirmed",
			Run: func() (testkit.Outcome, error) {
				isolated := newMiniBook(t, "Unconfirmed Scope", largeBookSpecs(6), map[string]variantSpec{
					variantTranslated: {mode: bundle.ReadModeTranslated},
				})
				plan, exists, err := testkit.LoadReadingPlan(isolated.fixture.BookDir)
				if err != nil {
					return testkit.Outcome{}, err
				}
				outPath := filepath.Join(t.TempDir(), "unconfirmed.html")
				_, exportErr := ExportBook(isolated.fixture.BookDir, nil, outPath, ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN"})
				code := structuredCode(exportErr)
				needsPlan := testkit.NeedsConfirmation(len(isolated.fixture.Chapters))
				passing := needsPlan && exportErr != nil && code == codeReadingPlanRequired
				reproduced := needsPlan && exportErr == nil && !exists
				return testkit.Outcome{
					Reproduced: reproduced,
					Passing:    passing,
					Detail: fmt.Sprintf("chapters=%d needs confirmation=%v, plan present=%v confirmed=%v, export code=%s",
						len(isolated.fixture.Chapters), needsPlan, exists, testkit.FullyConfirmed(plan), code),
				}, nil
			},
		},
		{
			ID: "CX-26-02", Issue: "#26", Class: "scope-confirmation",
			Trigger:  "compile the same six-chapter book with every chapter tier explicitly confirmed",
			Expected: "a confirmed reading plan still compiles, so the scope gate never blocks legitimate work",
			Run: func() (testkit.Outcome, error) {
				isolated := newMiniBook(t, "Confirmed Scope", largeBookSpecs(6), map[string]variantSpec{
					variantTranslated: {mode: bundle.ReadModeTranslated},
				})
				plan := testkit.ConfirmReadingPlan(isolated.fixture, func(slug string) string {
					if slug == "chapter-01" {
						return testkit.TierFull
					}
					return testkit.TierStandard
				})
				if err := testkit.WriteReadingPlan(isolated.fixture.BookDir, plan); err != nil {
					return testkit.Outcome{}, err
				}
				reloaded, exists, err := testkit.LoadReadingPlan(isolated.fixture.BookDir)
				if err != nil {
					return testkit.Outcome{}, err
				}
				outPath := filepath.Join(t.TempDir(), "confirmed.html")
				result, exportErr := ExportBook(isolated.fixture.BookDir, nil, outPath, ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN"})
				passing := exportErr == nil && exists && testkit.FullyConfirmed(reloaded) &&
					result.ChapterCount == len(isolated.fixture.Chapters)
				return testkit.Outcome{
					Reproduced: !passing,
					Passing:    passing,
					Detail: fmt.Sprintf("plan present=%v, fully confirmed=%v, exported chapters=%d, error=%v",
						exists, testkit.FullyConfirmed(reloaded), result.ChapterCount, exportErr),
				}, nil
			},
		},
		{
			ID: "CX-27-01", Issue: "#27", Class: "editorial-design",
			Trigger:  "read the canvas catalog an operator is told to follow",
			Expected: "the catalog describes a design process instead of a copyable 3–6 act List+Quote+Image page skeleton",
			Run: func() (testkit.Outcome, error) {
				catalog, err := view.CatalogTextFor(bundle.ProfileCanvas)
				if err != nil {
					return testkit.Outcome{}, err
				}
				recipe := strings.Contains(catalog, "3–6 sequential narrative Acts") && strings.Contains(catalog, "Full-Page Editorial Patterns")
				return testkit.Outcome{
					Reproduced: recipe,
					Passing:    !recipe,
					Detail:     fmt.Sprintf("fixed act recipe present=%v", recipe),
				}, nil
			},
		},
		{
			ID: "CX-27-02", Issue: "#27", Class: "editorial-design",
			Trigger:  "validate a canvas whose three modules all share the same List+Quote skeleton",
			Expected: "the monotony guardrail notices a repeated non-table skeleton, not only dominant tables or text",
			Run: func() (testkit.Outcome, error) {
				raw := "# Doc\n\n## One\n\nProse one.\n\n## Two\n\nProse two.\n\n## Three\n\nProse three.\n"
				statements := strings.Join([]string{
					"root = Col([m1, m2, m3])",
					`m1 = Source(["s1"], [Title("01 甲", "md"), Quote("引文一", "来源"), List([ListItem("要点一", "说明一", "标签"), ListItem("要点二", "说明二", "标签")], "none")])`,
					`m2 = Source(["s2"], [Title("02 乙", "md"), Quote("引文二", "来源"), List([ListItem("要点三", "说明三", "标签"), ListItem("要点四", "说明四", "标签")], "none")])`,
					`m3 = Source(["s3"], [Title("03 丙", "md"), Quote("引文三", "来源"), List([ListItem("要点五", "说明五", "标签"), ListItem("要点六", "说明六", "标签")], "none")])`,
				}, "\n")
				_, err := view.ValidateWithOptions("", []byte(raw), view.SplitStatementStrings(statements), map[string]view.SourceRef{
					"s1": {Heading: "One", Occurrence: 1},
					"s2": {Heading: "Two", Occurrence: 1},
					"s3": {Heading: "Three", Occurrence: 1},
				}, view.ValidateOptions{Profile: bundle.ProfileCanvas, StrictEditorial: true})
				accepted := err == nil
				return testkit.Outcome{
					Reproduced: accepted,
					Passing:    !accepted,
					Detail:     fmt.Sprintf("strict validator accepted three identical List+Quote modules=%v (code=%s)", accepted, validationCode(err)),
				}, nil
			},
		},
		{
			ID: "CX-27-03", Issue: "#27", Class: "editorial-design",
			Trigger:  "deliver two distinct flagship chapters that share one identical module skeleton",
			Expected: "a cross-chapter skeleton fingerprint collision is reported, not only a repeat inside one chapter",
			Run: func() (testkit.Outcome, error) {
				isolated := newMiniBook(t, "Twinned Flagships",
					twinnedFlagshipSpecs(), map[string]variantSpec{
						variantTranslated: {mode: bundle.ReadModeTranslated},
					})
				prefixes := chapterPrefixes(isolated.fixture)
				skeletons := map[string][]string{}
				for _, prefix := range prefixes {
					chapter, found := isolated.chapter(variantTranslated, prefix)
					if !found {
						return testkit.Outcome{}, fmt.Errorf("no chapter %s in translated export", prefix)
					}
					skeletons[prefix] = chapterSkeleton(chapter, prefix)
				}
				pairs := identicalSkeletonPairs(prefixes, skeletons)
				detail := fmt.Sprintf("skeletons=%v, identical pairs=%v", skeletons, pairs)
				return testkit.Outcome{
					Reproduced: len(pairs) > 0,
					Passing:    len(pairs) == 0,
					Detail:     detail,
				}, nil
			},
		},
		{
			ID: "CX-27-04", Issue: "#27", Class: "editorial-design",
			Trigger:  "deliver two flagship chapters with deliberately different signature graphics",
			Expected: "distinct signatures produce distinct fingerprints, so the collision check is discriminating",
			Run: func() (testkit.Outcome, error) {
				isolated := newMiniBook(t, "Distinct Flagships",
					distinctFlagshipSpecs(), map[string]variantSpec{
						variantTranslated: {mode: bundle.ReadModeTranslated},
					})
				prefixes := chapterPrefixes(isolated.fixture)
				skeletons := map[string][]string{}
				for _, prefix := range prefixes {
					chapter, found := isolated.chapter(variantTranslated, prefix)
					if !found {
						return testkit.Outcome{}, fmt.Errorf("no chapter %s in translated export", prefix)
					}
					skeletons[prefix] = chapterSkeleton(chapter, prefix)
				}
				pairs := identicalSkeletonPairs(prefixes, skeletons)
				nonEmpty := true
				for _, skeleton := range skeletons {
					if len(skeleton) == 0 {
						nonEmpty = false
					}
				}
				passing := nonEmpty && len(pairs) == 0
				return testkit.Outcome{
					Reproduced: !passing,
					Passing:    passing,
					Detail:     fmt.Sprintf("skeletons=%v, identical pairs=%v", skeletons, pairs),
				}, nil
			},
		},
		{
			ID: "CX-80-01", Issue: "#23", Class: "comparability",
			Trigger:  "plot a pledge, a company valuation, and an approximate five-year spend on one axis",
			Expected: "funding amounts with different meanings never share one axis; the shared axis is rejected",
			Run: func() (testkit.Outcome, error) {
				isolated := newMiniBook(t, "Funding Axis", fundingAxisSpecs(true), map[string]variantSpec{
					variantTranslated: {mode: bundle.ReadModeTranslated},
				})
				prefix := isolated.prefix(t, "funding")
				chapter, found := isolated.chapter(variantTranslated, prefix)
				if !found {
					return testkit.Outcome{}, errors.New("no funding chapter in translated export")
				}
				modules := findModules(chapter, prefix)
				if len(modules) == 0 {
					return testkit.Outcome{}, errors.New("funding chapter rendered no modules")
				}
				dimensions := sharedIncomparableAxis(modules[0])
				passing := len(dimensions) < 2
				return testkit.Outcome{
					Reproduced: len(dimensions) >= 2,
					Passing:    passing,
					Detail:     fmt.Sprintf("one axis plots dimensions %v (legend=%v)", dimensions, chartLegendLabels(modules[0])),
				}, nil
			},
		},
		{
			ID: "CX-80-02", Issue: "#23", Class: "comparability",
			Trigger:  "draw the same three funding amounts as separate single-series figures",
			Expected: "small multiples keep each meaning on its own axis, so no chart mixes dimensions",
			Run: func() (testkit.Outcome, error) {
				isolated := newMiniBook(t, "Funding Multiples", fundingAxisSpecs(false), map[string]variantSpec{
					variantTranslated: {mode: bundle.ReadModeTranslated},
				})
				prefix := isolated.prefix(t, "funding")
				chapter, found := isolated.chapter(variantTranslated, prefix)
				if !found {
					return testkit.Outcome{}, errors.New("no funding chapter in translated export")
				}
				modules := findModules(chapter, prefix)
				mixed := 0
				for _, module := range modules {
					if len(sharedIncomparableAxis(module)) >= 2 {
						mixed++
					}
				}
				passing := len(modules) == 3 && mixed == 0
				return testkit.Outcome{
					Reproduced: !passing,
					Passing:    passing,
					Detail:     fmt.Sprintf("figures=%d, figures mixing dimensions=%d", len(modules), mixed),
				}, nil
			},
		},
		{
			ID: "CX-36-01", Issue: "#36", Class: "editorial-design",
			Trigger:  "deliver a reviewed flagship chapter whose layout blocks opt into frameless/minimal chrome",
			Expected: "each claim-bound block carries the lightweight chrome it declared instead of the identical heavy card footer",
			Run: func() (testkit.Outcome, error) {
				isolated := exportBook(t, buildLayoutArchetypeBook(t), map[string]variantSpec{
					variantTranslated: {mode: bundle.ReadModeTranslated},
				})
				prefix := isolated.prefix(t, profileArchetypeSlug)
				chapter, found := isolated.chapter(variantTranslated, prefix)
				if !found {
					return testkit.Outcome{}, fmt.Errorf("no profile chapter %s in translated export", prefix)
				}
				frameless := strings.Count(chapter, `data-chrome="frameless"`)
				heavyFooters := strings.Count(chapter, `class="dr-module-footer"`)
				compactTrails := strings.Count(chapter, `class="dr-citations"`)
				passing := frameless >= 2 && heavyFooters == 0 && compactTrails >= 2
				return testkit.Outcome{
					Reproduced: !passing,
					Passing:    passing,
					Detail:     fmt.Sprintf("frameless blocks=%d, heavy card footers=%d, inline citation trails=%d", frameless, heavyFooters, compactTrails),
				}, nil
			},
		},
		{
			ID: "CX-36-02", Issue: "#36", Class: "editorial-design",
			Trigger:  "open a multi-chapter book whose entrance lists two flagship and two lower-tier chapters",
			Expected: "the Issue Map groups chapters by section and gives each flagship its signature thumbnail and reader question",
			Run: func() (testkit.Outcome, error) {
				isolated := exportBook(t, buildLayoutArchetypeBook(t), map[string]variantSpec{
					variantTranslated: {mode: bundle.ReadModeTranslated},
				})
				doc := isolated.html[variantTranslated]
				start := strings.Index(doc, `<section class="dr-issue-map"`)
				end := strings.Index(doc, `<article class="dr-chapter"`)
				if start < 0 || end <= start {
					return testkit.Outcome{}, errors.New("translated book delivery carries no Issue Map entrance")
				}
				entrance := doc[start:end]
				groups := strings.Count(entrance, `data-issue-group data-section=`)
				flagships := strings.Count(entrance, `data-issue-flagship="true"`)
				thumbs := strings.Count(entrance, `data-signature-thumb="true"`)
				entries := strings.Count(entrance, `class="dr-issue-entry"`)
				questions := strings.Count(entrance, `class="dr-issue-question"`)
				passing := groups == 2 && flagships == 2 && thumbs == 2 && entries == 2 && questions == 2
				return testkit.Outcome{
					Reproduced: !passing,
					Passing:    passing,
					Detail:     fmt.Sprintf("groups=%d, flagship entries=%d, signature thumbnails=%d, compact entries=%d, reader questions=%d", groups, flagships, thumbs, entries, questions),
				}, nil
			},
		},
		{
			ID: "CX-38-01", Issue: "#38", Class: "art-sanitization",
			Trigger:  "author a custom Art figure whose shape carries an inline event handler",
			Expected: "the compile-time sanitizer rejects authored code instead of shipping an event attribute",
			Run: func() (testkit.Outcome, error) {
				art := viz.Art{ID: "art-probe", Title: "Synthetic", Width: 300, Height: 150,
					Body: `<rect x="8" y="8" width="40" height="24" onclick="alert(1)"/>`}
				_, diagnostics := viz.CompileArt(art, viz.Bindings{}, viz.Labels{}, viz.CompileOptions{})
				passing := diagnostics.Has("ART_UNSAFE_SVG")
				return testkit.Outcome{Reproduced: !passing, Passing: passing,
					Detail: fmt.Sprintf("codes=%v", diagnostics.Issues)}, nil
			},
		},
		{
			ID: "CX-38-02", Issue: "#38", Class: "art-sanitization",
			Trigger:  "author a custom Art figure that prints a number with no claim binding",
			Expected: "factual Art text without a live claim binding is refused at compile time",
			Run: func() (testkit.Outcome, error) {
				art := viz.Art{ID: "art-probe", Title: "Synthetic", Width: 300, Height: 150,
					Body: `<text x="10" y="40" font-size="14">47 percent</text>`}
				_, diagnostics := viz.CompileArt(art, viz.Bindings{}, viz.Labels{}, viz.CompileOptions{})
				passing := diagnostics.Has("ART_UNBOUND_FACT")
				return testkit.Outcome{Reproduced: !passing, Passing: passing,
					Detail: fmt.Sprintf("codes=%v", diagnostics.Issues)}, nil
			},
		},
		{
			ID: "CX-38-03", Issue: "#38", Class: "declarative-signals",
			Trigger:  "declare a predict-before-reveal interaction whose source records no answer",
			Expected: "the interaction is refused with PREDICT_MISSING_ANSWER instead of inventing a reveal",
			Run: func() (testkit.Outcome, error) {
				fixture, err := testkit.BuildSignalChapter(t.TempDir())
				if err != nil {
					return testkit.Outcome{}, err
				}
				mutated := fixture.Record
				mutated.Signals = append([]review.Signal(nil), fixture.Record.Signals...)
				for index := range mutated.Signals {
					if mutated.Signals[index].ID == "pd-risk" {
						mutated.Signals[index].Answer = ""
						mutated.Signals[index].AnswerEvidence = ""
					}
				}
				docBytes, err := os.ReadFile(fixture.DocPath)
				if err != nil {
					return testkit.Outcome{}, err
				}
				_, err = review.Validate(mutated, review.ValidateOptions{Input: review.Input{
					DocBytes: docBytes, Manifest: fixture.Manifest, Blocks: fixture.Blocks, ChapterDir: filepath.Dir(fixture.DocPath),
				}})
				passing := err != nil && strings.Contains(err.Error(), "PREDICT_MISSING_ANSWER")
				return testkit.Outcome{Reproduced: !passing, Passing: passing,
					Detail: fmt.Sprintf("validation error=%v", err)}, nil
			},
		},
		{
			ID: "CX-38-04", Issue: "#38", Class: "declarative-signals",
			Trigger:  "enable sorting on a metric table whose rows mix period, geography level, and definition",
			Expected: "the incomparable-axis table may never be sorted; the gate reports INCOMPARABLE_SORT_FORBIDDEN",
			Run: func() (testkit.Outcome, error) {
				fixture, err := testkit.BuildSignalChapter(t.TempDir())
				if err != nil {
					return testkit.Outcome{}, err
				}
				mutated := fixture.Record
				mutated.Signals = append([]review.Signal(nil), fixture.Record.Signals...)
				for index := range mutated.Signals {
					if mutated.Signals[index].ID == "srt-regions" {
						mutated.Signals[index].Target = "t-incomparable"
					}
				}
				docBytes, err := os.ReadFile(fixture.DocPath)
				if err != nil {
					return testkit.Outcome{}, err
				}
				_, err = review.Validate(mutated, review.ValidateOptions{Input: review.Input{
					DocBytes: docBytes, Manifest: fixture.Manifest, Blocks: fixture.Blocks, ChapterDir: filepath.Dir(fixture.DocPath),
				}})
				passing := err != nil && strings.Contains(err.Error(), "INCOMPARABLE_SORT_FORBIDDEN")
				return testkit.Outcome{Reproduced: !passing, Passing: passing,
					Detail: fmt.Sprintf("validation error=%v", err)}, nil
			},
		},
		{
			ID: "CX-38-05", Issue: "#38", Class: "reactive-islands",
			Trigger:  "render one Source with two independent two-state controls in sibling columns",
			Expected: "the state space splits per view, so neither view can multiply the other past the 64-state cap",
			Run: func() (testkit.Outcome, error) {
				dir := t.TempDir()
				doc := filepath.Join(dir, "article.md")
				if err := os.WriteFile(doc, []byte("# Report\n\n## Split\n\nProse.\n"), 0o644); err != nil {
					return testkit.Outcome{}, err
				}
				if err := bundle.SaveManifest(doc, bundle.Manifest{BundleID: "AA", Profile: bundle.ProfileCanvas}); err != nil {
					return testkit.Outcome{}, err
				}
				statements := strings.Join([]string{
					"root = Col([mod])",
					"$x = 0",
					"$y = 0",
					`mod = Source(["s1"], [Col([Slider($x, 0, 1, 1), Text($x == 0 ? "alpha off" : "alpha on")]), Col([Slider($y, 0, 1, 1), Text($y == 0 ? "beta off" : "beta on")])])`,
				}, "\n")
				writeExportView(t, doc, statements, map[string]view.SourceRef{"s1": {Heading: "Split", Occurrence: 1}})
				outPath := filepath.Join(dir, "split.html")
				if _, err := Export(doc, outPath, ExportOptions{}); err != nil {
					return testkit.Outcome{}, err
				}
				payload, err := os.ReadFile(outPath)
				if err != nil {
					return testkit.Outcome{}, err
				}
				rendered := string(payload)
				regions := strings.Count(rendered, `data-island-region="`)
				templates := strings.Count(rendered, `<template data-island="`)
				passing := regions >= 2 && templates == 4 && strings.Contains(rendered, `data-island-views="2"`)
				return testkit.Outcome{Reproduced: !passing, Passing: passing,
					Detail: fmt.Sprintf("island regions=%d, per-view templates=%d", regions, templates)}, nil
			},
		},
		{
			ID: "CX-38-06", Issue: "#38", Class: "art-sanitization",
			Trigger:  "author a scoped Art CSS rule whose value closes the declaration block, hides the book, or injects markup",
			Expected: "the declaration allowlist rejects the value with ART_UNSAFE_CSS instead of shipping a stylesheet that can hide the delivery or load a remote image",
			Run: func() (testkit.Outcome, error) {
				payloads := []string{
					"fill:#f2eee8} main, body, .dr-document{display:none !important",
					`fill:#f2eee8</style><img src="https://evil.example/x.png"/><style>`,
					`fill:\75 rl(https://evil.example/x.png)`,
					`fill:image-set('//evil.example/x.png')`,
				}
				rejected := 0
				for _, declarations := range payloads {
					art := viz.Art{ID: "art-probe", Title: "Synthetic", Width: 300, Height: 150,
						Body: `<text x="10" y="40" font-size="14" data-claim="c1">12 units</text>`,
						CSS:  []viz.ArtRule{{Selector: ".p", Declarations: declarations}}}
					_, diagnostics := viz.CompileArt(art, viz.Bindings{"c1": {ClaimID: "c1"}}, viz.Labels{}, viz.CompileOptions{})
					if diagnostics.Has("ART_UNSAFE_CSS") {
						rejected++
					}
				}
				passing := rejected == len(payloads)
				return testkit.Outcome{Reproduced: !passing, Passing: passing,
					Detail: fmt.Sprintf("breakout/injection payloads rejected=%d/%d", rejected, len(payloads))}, nil
			},
		},
		{
			ID: "CX-38-07", Issue: "#38", Class: "art-sanitization",
			Trigger:  "scope an Art CSS selector with a sibling combinator, a prefix collision, or :has",
			Expected: "every selector must parse as #<figure-id> plus descendant compounds, so the escape is ART_UNSAFE_CSS",
			Run: func() (testkit.Outcome, error) {
				selectors := []string{"#art-probe ~ *", "#art-probe + section", "#art-probe > text", "#art-probeother", "#art-probe:has(*) ~ *"}
				rejected := 0
				for _, selector := range selectors {
					art := viz.Art{ID: "art-probe", Title: "Synthetic", Width: 300, Height: 150,
						Body: `<text x="10" y="40" font-size="14" data-claim="c1">12 units</text>`,
						CSS:  []viz.ArtRule{{Selector: selector, Declarations: "fill:#1c1b18"}}}
					_, diagnostics := viz.CompileArt(art, viz.Bindings{"c1": {ClaimID: "c1"}}, viz.Labels{}, viz.CompileOptions{})
					if diagnostics.Has("ART_UNSAFE_CSS") {
						rejected++
					}
				}
				passing := rejected == len(selectors)
				return testkit.Outcome{Reproduced: !passing, Passing: passing,
					Detail: fmt.Sprintf("selector escapes rejected=%d/%d", rejected, len(selectors))}, nil
			},
		},
		{
			ID: "CX-38-08", Issue: "#38", Class: "art-sanitization",
			Trigger:  "open the delivered Art figure and inspect where its measured 44px hit plates sit",
			Expected: "every .dr-art-hit plate is a child of <svg data-dr-art> in the SVG namespace, never after the wrapper's end tag",
			Run: func() (testkit.Outcome, error) {
				html := exportSignalHTML(t, buildSignalFixture(t), ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN"})
				doc, err := xhtml.Parse(strings.NewReader(html))
				if err != nil {
					return testkit.Outcome{}, err
				}
				inside, outside := 0, 0
				var walk func(node *xhtml.Node, inArt bool)
				walk = func(node *xhtml.Node, inArt bool) {
					if node.Type == xhtml.ElementNode {
						if strings.EqualFold(htmlAttribute(node, "data-dr-art"), "true") {
							inArt = true
						}
						if hasClass(attrNodeMap(node), "dr-art-hit") {
							if inArt && node.Namespace == "svg" {
								inside++
							} else {
								outside++
							}
						}
					}
					for child := node.FirstChild; child != nil; child = child.NextSibling {
						walk(child, inArt)
					}
				}
				walk(doc, false)
				passing := inside > 0 && outside == 0
				return testkit.Outcome{Reproduced: !passing, Passing: passing,
					Detail: fmt.Sprintf("hit plates inside <svg data-dr-art>=%d, outside=%d", inside, outside)}, nil
			},
		},
		{
			ID: "CX-38-09", Issue: "#38", Class: "art-sanitization",
			Trigger:  "print a full-width or CJK numeral, describe the figure in <desc>/aria-label, or shrink the drawing with scale(0.3)",
			Expected: "the fact gate reads every script and every text-bearing surface, and a scaling transform can never shrink type below the 12px floor",
			Run: func() (testkit.Outcome, error) {
				cases := []struct {
					body string
					code string
				}{
					{`<text x="10" y="40" font-size="14">４２％</text>`, "ART_UNBOUND_FACT"},
					{`<text x="10" y="40" font-size="14">四成</text>`, "ART_UNBOUND_FACT"},
					{`<text x="10" y="40" font-size="14">五十</text>`, "ART_UNBOUND_FACT"},
					{`<desc>about 50 units</desc><rect x="1" y="1" width="10" height="10"/>`, "ART_UNBOUND_FACT"},
					{`<rect x="1" y="1" width="10" height="10" aria-label="50 units"/>`, "ART_UNBOUND_FACT"},
					{`<g transform="scale(0.3)"><text x="10" y="40" font-size="14" data-claim="c1">12 units</text></g>`, "ART_UNSAFE_SVG"},
				}
				rejected := 0
				for _, testCase := range cases {
					art := viz.Art{ID: "art-probe", Title: "Synthetic", Width: 300, Height: 150, Body: testCase.body}
					_, diagnostics := viz.CompileArt(art, viz.Bindings{"c1": {ClaimID: "c1"}}, viz.Labels{}, viz.CompileOptions{})
					if diagnostics.Has(testCase.code) {
						rejected++
					}
				}
				passing := rejected == len(cases)
				return testkit.Outcome{Reproduced: !passing, Passing: passing,
					Detail: fmt.Sprintf("unbound numeral / hidden type cases rejected=%d/%d", rejected, len(cases))}, nil
			},
		},
		{
			ID: "CX-38-10", Issue: "#38", Class: "graphic-claim-binding",
			Trigger:  "revise a claim from 240 to 250 while the plot bound to it still plots 240",
			Expected: "the stale datum is refused with GRAPHIC_VALUE_MISMATCH, and patching the figure in the same revision reports both the figure and the signal that hang on the claim",
			Run: func() (testkit.Outcome, error) {
				fixture, err := testkit.BuildSignalChapter(t.TempDir())
				if err != nil {
					return testkit.Outcome{}, err
				}
				claimPatch := json.RawMessage(`{"id":"c-fund-north","meaning":{"value":{"amount":"250"}}}`)
				_, staleErr := review.Revise(fixture.DocPath, review.ReviseOptions{
					Patch:  review.Patch{Claims: []json.RawMessage{claimPatch}},
					DryRun: true, Force: true, Lang: "zh-CN",
				})
				mismatch := staleErr != nil && strings.Contains(staleErr.Error(), "GRAPHIC_VALUE_MISMATCH")
				graphic, found := fixture.Record.GraphicByID("p-funding")
				if !found {
					return testkit.Outcome{}, errors.New("synthetic signal record lost its funding plot")
				}
				plot := *graphic.Plot
				series := append([]viz.PlotSeries(nil), plot.Series...)
				points := append([]viz.Point(nil), series[0].Points...)
				raised := 250.0
				points[0].Y = &raised
				series[0].Points = points
				plot.Series = series
				graphic.Plot = &plot
				rawGraphic, err := json.Marshal(graphic)
				if err != nil {
					return testkit.Outcome{}, err
				}
				dry, err := review.Revise(fixture.DocPath, review.ReviseOptions{
					Patch: review.Patch{
						Claims:   []json.RawMessage{claimPatch},
						Graphics: []json.RawMessage{rawGraphic},
					},
					DryRun: true, Force: true, Lang: "zh-CN",
				})
				if err != nil {
					return testkit.Outcome{Reproduced: true, Detail: fmt.Sprintf("stale mismatch=%v, complete revision error=%v", mismatch, err)}, nil
				}
				impact := dry.Impact
				graphics, signals := []string{}, []string{}
				if impact != nil {
					graphics, signals = impact.AffectedGraphics, impact.AffectedSignals
				}
				named := contains(graphics, "p-funding") && contains(signals, "sel-funding")
				passing := mismatch && named
				return testkit.Outcome{Reproduced: !passing, Passing: passing,
					Detail: fmt.Sprintf("stale datum refused=%v, affected graphics=%v signals=%v", mismatch, graphics, signals)}, nil
			},
		},
	}
}

// findModules returns every rendered module section of one chapter, in order.
func findModules(chapter, prefix string) []string {
	modules := []string{}
	rest := chapter
	marker := fmt.Sprintf(`<section id="%s-g-`, prefix)
	for {
		start := strings.Index(rest, marker)
		if start < 0 {
			break
		}
		end := strings.Index(rest[start:], "</section>")
		if end < 0 {
			modules = append(modules, rest[start:])
			break
		}
		modules = append(modules, rest[start:start+end])
		rest = rest[start+end+len("</section>"):]
	}
	return modules
}

// passageVariants returns the language forms the reading face actually shows
// for one cited block: the translated paragraph text and its inline original.
func passageVariants(chapter, prefix, blockID string) []string {
	at := strings.Index(chapter, fmt.Sprintf(`id="%s-%s"`, prefix, blockID))
	if at < 0 {
		return nil
	}
	end := strings.Index(chapter[at:], "</p>")
	if end < 0 {
		return nil
	}
	if start := strings.LastIndex(chapter[:at], "<p"); start >= 0 {
		end += at - start
		at = start
	}
	paragraph := chapter[at : at+end]
	inlineRE := regexp.MustCompile(`(?s)<span class="dr-orig-inline"[^>]*>(.*?)</span>`)
	reverseRE := regexp.MustCompile(`(?s)<a class="dr-citation-reverse"[^>]*>.*?</a>`)
	var variants []string
	for _, inline := range inlineRE.FindAllStringSubmatch(paragraph, -1) {
		variants = append(variants, plainText(inline[1]))
	}
	paragraph = inlineRE.ReplaceAllString(paragraph, "")
	paragraph = reverseRE.ReplaceAllString(paragraph, "")
	variants = append(variants, plainText(paragraph))
	return variants
}

func matchesAny(haystack string, needles []string) bool {
	collapsed := strings.Join(strings.Fields(haystack), " ")
	for _, needle := range needles {
		candidate := strings.Join(strings.Fields(needle), " ")
		if candidate != "" && strings.Contains(collapsed, candidate) {
			return true
		}
	}
	return false
}

// largeBookSpecs builds an n-chapter book of small articles.
func largeBookSpecs(chapters int) []testkit.ChapterSpec {
	specs := make([]testkit.ChapterSpec, 0, chapters)
	for index := 1; index <= chapters; index++ {
		slug := fmt.Sprintf("chapter-%02d", index)
		specs = append(specs, testkit.ChapterSpec{
			Index: index, Slug: slug, Title: fmt.Sprintf("Chapter %02d", index), Role: testkit.RoleArticle,
			Blocks: []testkit.Block{
				{Kind: "h1", EN: fmt.Sprintf("Chapter %02d", index), ZH: fmt.Sprintf("第 %02d 章", index)},
				{Kind: "p", EN: fmt.Sprintf("Paragraph one of synthetic chapter %02d.", index), ZH: fmt.Sprintf("合成第 %02d 章的第一段。", index)},
				{Kind: "p", EN: fmt.Sprintf("Paragraph two of synthetic chapter %02d.", index), ZH: fmt.Sprintf("合成第 %02d 章的第二段。", index)},
			},
		})
	}
	return specs
}

// flagshipChapters returns two article specs with the given module sequences.
func flagshipChapters(first, second []string) []testkit.ChapterSpec {
	build := func(index int, slug, title, zhTitle string, children []string) testkit.ChapterSpec {
		modules := make([]testkit.Module, 0, len(children))
		for position, child := range children {
			modules = append(modules, testkit.Module{
				Name: fmt.Sprintf("f%d", position+1), Heading: "Notes", Children: child,
			})
		}
		return testkit.ChapterSpec{
			Index: index, Slug: slug, Title: title, Role: testkit.RoleArticle,
			Head: fmt.Sprintf(`head = Col([Title(%q, "xl"), Text("合成旗舰章：两个不同的论证形状。", "sm")])`, zhTitle),
			Blocks: []testkit.Block{
				{Kind: "h1", EN: title, ZH: zhTitle},
				{Kind: "h2", EN: "Notes", ZH: "记录"},
				{Kind: "p", EN: fmt.Sprintf("Prose for the synthetic flagship chapter %s.", slug), ZH: fmt.Sprintf("合成旗舰章 %s 的正文。", zhTitle)},
			},
			Modules: modules,
		}
	}
	listQuote := []string{
		`Title("01 引文", "md"), Quote("合成引文。", "合成来源"), List([ListItem("要点一", "说明一", "标签")], "none")`,
	}
	chartTitle := []string{
		`Title("01 图表", "md"), Chart("bar", flagshipData, "label", ["value"], "number", false, 220, {value: "合成数值"})`,
	}
	tableTitle := []string{
		`Title("01 对照", "md"), Table(["水域", "记录条数"], [["甲河", "120"], ["乙河", "90"]])`,
	}
	if first[0] == "chart" {
		return []testkit.ChapterSpec{
			build(1, "flagship-a", "Flagship A", "旗舰甲", chartTitle),
			build(2, "flagship-b", "Flagship B", "旗舰乙", tableTitle),
		}
	}
	return []testkit.ChapterSpec{
		build(1, "flagship-a", "Flagship A", "旗舰甲", listQuote),
		build(2, "flagship-b", "Flagship B", "旗舰乙", listQuote),
	}
}

func twinnedFlagshipSpecs() []testkit.ChapterSpec {
	specs := flagshipChapters([]string{"list"}, nil)
	specs[0].Blocks = append(specs[0].Blocks, testkit.Block{
		Kind: "p", EN: "Shared flagship data row.", ZH: "共享的旗舰数据行。",
	})
	specs[1].Blocks = append(specs[1].Blocks, testkit.Block{
		Kind: "p", EN: "Shared flagship data row.", ZH: "共享的旗舰数据行。",
	})
	specs[0].Data = "flagshipData = [{label: \"甲\", value: 4}]"
	specs[1].Data = "flagshipData = [{label: \"甲\", value: 4}]"
	return specs
}

func distinctFlagshipSpecs() []testkit.ChapterSpec {
	specs := flagshipChapters([]string{"chart"}, nil)
	specs[0].Data = "flagshipData = [{label: \"甲\", value: 4}]"
	specs[1].Data = "flagshipData = [{label: \"甲\", value: 4}]"
	return specs
}

// fundingAxisSpecs builds one chapter whose three funding amounts either share
// one axis (mixed) or are drawn as three single-series figures.
func fundingAxisSpecs(mixed bool) []testkit.ChapterSpec {
	spec := testkit.ChapterSpec{
		Index: 1, Slug: "funding", Title: "Funding Brief", Role: testkit.RoleArticle,
		Head: `head = Col([Title("资金口径", "xl"), Text("合成夹具：承诺、估值与支出。", "sm")])`,
		Blocks: []testkit.Block{
			{Kind: "h1", EN: "Funding Brief", ZH: "资金简报"},
			{Kind: "h2", EN: "Amounts", ZH: "金额"},
			{Kind: "p", EN: "Three synthetic funding amounts with different meanings.", ZH: "三个含义不同的合成资金数字。"},
		},
	}
	if mixed {
		spec.Modules = []testkit.Module{{
			Name: "f1", Heading: "Amounts",
			Children: `Title("01 资金口径", "md"), Chart("bar", fundMixed, "label", ["pledge", "valuation", "spend"], "number", false, 240, {pledge: "承诺金额（未到账）", valuation: "公司估值", spend: "五年支出（约）"}), Caption("合成数据：三种含义不同的金额共用同一坐标轴。")`,
		}}
		spec.Data = `fundMixed = [{label: "甲", pledge: 20, valuation: 110, spend: 4}]`
		return []testkit.ChapterSpec{spec}
	}
	spec.Modules = []testkit.Module{
		{Name: "f1", Heading: "Amounts", Children: `Title("01 承诺金额", "md"), Chart("bar", pledgeData, "label", ["pledge"], "number", false, 220, {pledge: "承诺金额（未到账）"})`},
		{Name: "f2", Heading: "Amounts", Children: `Title("02 公司估值", "md"), Chart("bar", valuationData, "label", ["valuation"], "number", false, 220, {valuation: "公司估值"})`},
		{Name: "f3", Heading: "Amounts", Children: `Title("03 五年支出", "md"), Chart("bar", spendData, "label", ["spend"], "number", false, 220, {spend: "五年支出（约）"})`},
	}
	spec.Data = "pledgeData = [{label: \"甲\", pledge: 20}]\nvaluationData = [{label: \"甲\", valuation: 110}]\nspendData = [{label: \"甲\", spend: 4}]"
	return []testkit.ChapterSpec{spec}
}

// expectedPassingIDs locks exactly which cases must already pass. Any case that
// regresses out of (or drifts into) this set fails the suite, so a "passing"
// observation can never quietly change.
var expectedPassingIDs = []string{
	"CX-21-01",
	"CX-21-02",
	"CX-21-03",
	"CX-21-04",
	"CX-21-05",
	"CX-21-06",
	"CX-21-07",
	"CX-21-08",
	"CX-22-01",
	"CX-22-02",
	"CX-22-03",
	"CX-22-04",
	// The Go-measured Svg label wrap fixed the overflowing-label class: the
	// fixture's authored 63-character label now wraps inside its 220×80 viewBox.
	"CX-23-05",
	"CX-24-01",
	"CX-25-01",
	"CX-25-02",
	"CX-25-03",
	"CX-25-04",
	"CX-25-05",
	"CX-26-01",
	"CX-26-02",
	// CX-27-01 and CX-27-02 flipped to passing with #35: the canvas catalog no
	// longer teaches a fixed act recipe, and MONOTONE_VIEW rejects a repeated
	// multi-medium skeleton. CX-27-03 stays reproduced on purpose: its fixture
	// carries no design brief and no flagship tier, so the cross-chapter
	// collision is reported by `design-context` and the review sheet rather than
	// hidden behind a rejection of legacy chapters.
	"CX-27-01",
	"CX-27-02",
	"CX-27-04",
	"CX-36-01",
	"CX-36-02",
	"CX-80-02",
	"CX-38-01",
	"CX-38-02",
	"CX-38-03",
	"CX-38-04",
	"CX-38-05",
	"CX-38-06",
	"CX-38-07",
	"CX-38-08",
	"CX-38-09",
	"CX-38-10",
}

func TestCounterexampleRegistry(t *testing.T) {
	book := newSynthBook(t)
	cases := counterexamples(t, book)
	if problems := testkit.ValidateRegistry(cases); len(problems) > 0 {
		t.Fatalf("counterexample registry metadata is incomplete:\n%s", strings.Join(problems, "\n"))
	}
	report := testkit.Run(cases)
	t.Logf("\n%s", report.String())
	if report.Errors() > 0 {
		t.Fatalf("counterexample cases failed to execute:\n%s", report.String())
	}
	// Registry integrity, not product correctness, is the hard assertion here.
	// Every case must classify as reproduced or passing; a "pending" case means
	// its fixture or observation drifted and the case has to be re-derived.
	if pending := report.Pending(); pending > 0 {
		t.Fatalf("%d counterexample case(s) neither reproduce nor pass:\n%s", pending, report.String())
	}
	passing := []string{}
	for _, result := range report.Results {
		if result.Err == nil && result.Outcome.Passing {
			passing = append(passing, result.Case.ID)
		}
	}
	sort.Strings(passing)
	want := append([]string{}, expectedPassingIDs...)
	sort.Strings(want)
	if strings.Join(passing, ",") != strings.Join(want, ",") {
		t.Fatalf("passing counterexample set changed:\n got: %v\nwant: %v\n%s", passing, want, report.String())
	}
}

func TestCounterexampleRegistryHygiene(t *testing.T) {
	dir := t.TempDir()
	if _, err := testkit.BuildBook(dir); err != nil {
		t.Fatalf("build synthetic book: %v", err)
	}
	// Markers are assembled from parts so this guard itself cannot be mistaken
	// for a machine-path leak by scripts/check_distribution.py.
	blockedMarkers := []string{
		strings.Join([]string{"", "Users", ""}, "/"),
		strings.Join([]string{"", "home", "hatch", ""}, "/"),
		strings.Join([]string{"", "opt", "homebrew", ""}, "/"),
		"PILOT" + "-",
		"CASE" + "-B1B2-",
	}
	blockedNames := []string{"Economist", "WSJ", "Wall Street Journal", "Dillard", "fentanyl", "Annie", "Tinker Creek", "c91", "c82"}
	err := filepath.WalkDir(dir, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		text := string(data)
		relative, _ := filepath.Rel(dir, path)
		for _, marker := range blockedMarkers {
			if strings.Contains(text, marker) {
				t.Errorf("fixture file %s contains machine/sample marker %q", relative, marker)
			}
		}
		for _, name := range blockedNames {
			if strings.Contains(text, name) {
				t.Errorf("fixture file %s mentions real sample material %q", relative, name)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk synthetic book: %v", err)
	}
}

// contains reports whether values holds target.
func contains(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

// attrNodeMap projects one parsed element's attributes into a lowercase map, so a
// registry case can read a delivered figure's markers exactly as the gate does.
func attrNodeMap(node *xhtml.Node) map[string]string {
	out := make(map[string]string, len(node.Attr))
	for _, attr := range node.Attr {
		out[strings.ToLower(attr.Key)] = attr.Val
	}
	return out
}
