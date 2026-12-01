package export

// Executable half of the #21–#27 counterexample registry (ADR 0008 §11).
//
// Every case must describe the failure with structured metadata and then assert
// the baseline behaviour it reproduces on the current commit. Cases that
// characterize still-unfixed defects must NOT fail `go test ./...`: before
// #30–#34 land, a reproduced defect is a recorded observation, not a build
// break. The suite therefore asserts fixture integrity and registry metadata
// strictly, and reports the reader-visible state as confirmed/reproduced/passing
// counters. The fixing slices flip each case to passing by changing the
// observed behaviour, never by deleting the case.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"unicode"

	"deepread/internal/bundle"
	"deepread/internal/testkit"
	"deepread/internal/view"
)

const (
	variantTranslated = "translated"
	variantOriginal   = "original"
	variantBilingual  = "bilingual"
	variantNoJS       = "nojs"
)

type synthBook struct {
	fixture *testkit.Fixture
	html    map[string]string
}

func newSynthBook(t *testing.T) *synthBook {
	t.Helper()
	dir := t.TempDir()
	fixture, err := testkit.BuildBook(dir)
	if err != nil {
		t.Fatalf("build synthetic book: %v", err)
	}
	book := &synthBook{fixture: fixture, html: map[string]string{}}
	for _, variant := range []struct {
		name string
		mode string
		noJS bool
	}{
		{variantTranslated, bundle.ReadModeTranslated, false},
		{variantOriginal, bundle.ReadModeOriginal, false},
		{variantBilingual, bundle.ReadModeBilingual, false},
		{variantNoJS, bundle.ReadModeTranslated, true},
	} {
		path := filepath.Join(dir, "export-"+variant.name+".html")
		if _, err := ExportBook(fixture.BookDir, nil, path, ExportOptions{Mode: variant.mode, NoJS: variant.noJS, Lang: "zh-CN"}); err != nil {
			t.Fatalf("export %s synthetic book: %v", variant.name, err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s export: %v", variant.name, err)
		}
		book.html[variant.name] = string(data)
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
	return chapter.Prefix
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
	return "duplicate ids: " + strings.Join(ids, ", ")
}

// steppingTarget mirrors runtimeJS chapter stepping on the current baseline: a
// chapter() call writes the active id onto <html data-chapter>, and the step
// handler enumerates every [data-chapter] node, so the root element is always
// element 0 and findIndex() returns 0 no matter which chapter is active.
func steppingTarget(chapters []string, active string, delta int) string {
	nodes := append([]string{"<html>"}, chapters...)
	// chapter(active) has just written the id onto <html>, so the first node
	// matching "active" is always the root at index 0.
	current := 0
	target := current + delta
	if target < 0 {
		target = 0
	}
	if target >= len(nodes) {
		target = len(nodes) - 1
	}
	if nodes[target] == "<html>" {
		// Selecting the root resolves its data-chapter attribute, which is the
		// chapter that is already active, so stepping "back" from the first
		// article leaves the reader on the same chapter.
		return active
	}
	return nodes[target]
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

func validationCode(err error) string {
	var validation *view.ValidationError
	if errors.As(err, &validation) {
		return validation.Code
	}
	return "none"
}

// counterexamples returns the registered #21–#27 failure shapes.
func counterexamples(t *testing.T, book *synthBook) []testkit.Counterexample {
	t.Helper()
	return []testkit.Counterexample{
		{
			ID: "CX-21-01", Issue: "#21", Class: "chapter-structure",
			Trigger:  "open the book on a first chapter that has no GenUI view",
			Expected: "a chapter without a canvas opens at readable content and never presents an empty deep-read face",
			Run: func() (testkit.Outcome, error) {
				prefix := book.prefix(t, "cover")
				genui, read := book.mustPanels(t, variantTranslated, prefix)
				blank := strings.TrimSpace(genui) == ""
				detail := fmt.Sprintf("%s genui face %d bytes, read face %d bytes", prefix, len(genui), len(read))
				return testkit.Outcome{Reproduced: blank && len(read) > 0, Passing: !blank, Detail: detail}, nil
			},
		},
		{
			ID: "CX-21-02", Issue: "#21", Class: "content-roles",
			Trigger:  "ingest and export a book whose second chapter is a promotional page",
			Expected: "promotional pages leave the article reading order and never appear as a chapter entry",
			Run: func() (testkit.Outcome, error) {
				doc := book.html[variantTranslated]
				prefix := book.prefix(t, "promo")
				_, isChapter := book.chapter(variantTranslated, prefix)
				tocLink := strings.Contains(doc, `data-chapter-link="`+prefix+`"`)
				roleMetadata := strings.Contains(doc, `data-role=`) || strings.Contains(doc, `data-tier=`)
				detail := fmt.Sprintf("chapter=%v toc=%v roleMetadata=%v", isChapter, tocLink, roleMetadata)
				return testkit.Outcome{Reproduced: isChapter && tocLink && !roleMetadata, Passing: !tocLink, Detail: detail}, nil
			},
		},
		{
			ID: "CX-21-03", Issue: "#21", Class: "chapter-structure",
			Trigger:  "navigate to a section-divider page that has no GenUI view",
			Expected: "a section divider groups articles in the contents instead of opening a blank reading face",
			Run: func() (testkit.Outcome, error) {
				prefix := book.prefix(t, "section-field-notes")
				genui, read := book.mustPanels(t, variantTranslated, prefix)
				blank := strings.TrimSpace(genui) == ""
				return testkit.Outcome{
					Reproduced: blank,
					Passing:    !blank,
					Detail:     fmt.Sprintf("%s genui face %d bytes, read face %d bytes", prefix, len(genui), len(read)),
				}, nil
			},
		},
		{
			ID: "CX-21-04", Issue: "#21", Class: "chapter-structure",
			Trigger:  "open a four-table indicator page that has no GenUI view",
			Expected: "all four indicator tables are on the default reading path, zoomable and printable",
			Run: func() (testkit.Outcome, error) {
				prefix := book.prefix(t, "markets")
				genui, read := book.mustPanels(t, variantTranslated, prefix)
				blank := strings.TrimSpace(genui) == ""
				// The reading face holds both language branches, so four
				// tables appear twice in translated mode.
				tables := strings.Count(read, "<table") / 2
				return testkit.Outcome{
					Reproduced: blank && tables == 4,
					Passing:    !blank,
					Detail:     fmt.Sprintf("%s genui blank=%v, read-face tables=%d", prefix, blank, tables),
				}, nil
			},
		},
		{
			ID: "CX-21-05", Issue: "#21", Class: "reader-navigation",
			Trigger:  "open chapter two, then press next chapter (and previous from chapter three)",
			Expected: "next/previous move exactly one chapter and the initial URL hash selects its chapter",
			Run: func() (testkit.Outcome, error) {
				chapters := chapterPrefixes(book.fixture)
				second, third := chapters[1], chapters[2]
				nextFromTwo := steppingTarget(chapters, second, 1)
				prevFromThree := steppingTarget(chapters, third, -1)
				hashRestore := strings.Contains(runtimeJS, "hashchange") || strings.Contains(runtimeJS, "popstate")
				rootCounted := strings.Contains(runtimeJS, `root.setAttribute('data-chapter'`) && strings.Contains(runtimeJS, `all('[data-chapter]')`)
				reproduced := rootCounted && !hashRestore && nextFromTwo != third
				detail := fmt.Sprintf("next(%s)=%s want %s; prev(%s)=%s want %s; hash/history restore=%v; root counted=%v",
					second, nextFromTwo, third, third, prevFromThree, second, hashRestore, rootCounted)
				return testkit.Outcome{Reproduced: reproduced, Passing: !rootCounted && hashRestore, Detail: detail}, nil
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
			Expected: "all content, images, and evidence stay readable with ordinary links and disclosure controls",
			Run: func() (testkit.Outcome, error) {
				doc := book.html[variantNoJS]
				chapters := strings.Count(doc, `data-chapter="c`)
				noScript := !strings.Contains(doc, "<script")
				prose := strings.Contains(doc, "In March 2024 the riverside observatory") &&
					strings.Contains(doc, "Four indicator tables copied from the synthetic source.")
				passing := noScript && chapters == 7 && prose
				return testkit.Outcome{
					Reproduced: !passing,
					Passing:    passing,
					Detail:     fmt.Sprintf("script-free=%v chapters=%d prose=%v", noScript, chapters, prose),
				}, nil
			},
		},
		{
			ID: "CX-22-01", Issue: "#22", Class: "citation-chain",
			Trigger:  "one module cites three supporting paragraphs",
			Expected: "all three passages are retained, navigable, and shown in the preview",
			Run: func() (testkit.Outcome, error) {
				ids, err := citedBlockIDs(book.fixture, "quiet-rivers",
					"In March 2024 the riverside observatory was founded as a volunteer group.",
					"In July 2026 it published a five-year plan that runs to 2030.",
					"Most of the new funding comes from mandatory membership dues rather than voluntary grants, and the figures rest on limited public information.")
				if err != nil {
					return testkit.Outcome{}, err
				}
				doc := book.html[variantTranslated]
				prefix := book.prefix(t, "quiet-rivers")
				jumpTargets, previews := 0, 0
				for _, id := range ids {
					jumpTargets += strings.Count(doc, fmt.Sprintf(`data-jump-target="#%s-%s"`, prefix, id))
				}
				previews = strings.Count(doc, `class="dr-source-popover" popover id="`+prefix+`-g-m6-preview-`)
				reproduced := jumpTargets == 1 && len(ids) == 3
				return testkit.Outcome{
					Reproduced: reproduced,
					Passing:    jumpTargets == len(ids),
					Detail:     fmt.Sprintf("cited=%d jump-targets=%d previews=%d", len(ids), jumpTargets, previews),
				}, nil
			},
		},
		{
			ID: "CX-22-02", Issue: "#22", Class: "citation-chain",
			Trigger:  "switch the translated export to EN, then press a citation jump",
			Expected: "the jump targets a visible paragraph in the active language branch",
			Run: func() (testkit.Outcome, error) {
				prefix := book.prefix(t, "quiet-rivers")
				chapter, found := book.chapter(variantTranslated, prefix)
				if !found {
					return testkit.Outcome{}, errors.New("no c04 chapter in translated export")
				}
				translatedAt := strings.Index(chapter, `class="dr-translated"`)
				originalAt := strings.Index(chapter, `class="dr-orig"`)
				ids, err := citedBlockIDs(book.fixture, "quiet-rivers",
					"In March 2024 the riverside observatory was founded as a volunteer group.")
				if err != nil {
					return testkit.Outcome{}, err
				}
				anchorAt := strings.Index(chapter, fmt.Sprintf(`id="%s-%s"`, prefix, ids[0]))
				hiddenInEN := translatedAt >= 0 && originalAt > translatedAt && anchorAt > translatedAt && anchorAt < originalAt
				enBranchAnchors := strings.Count(chapter[originalAt:], `id="`+prefix+`-b`)
				cssHidesTranslated := strings.Contains(book.html[variantTranslated], `.dr-js[data-lang-mode="original"] .dr-translated { display: none; }`)
				reproduced := hiddenInEN && enBranchAnchors == 0 && cssHidesTranslated
				return testkit.Outcome{
					Reproduced: reproduced,
					Passing:    anchorAt > originalAt || enBranchAnchors > 0,
					Detail:     fmt.Sprintf("anchor inside translated=%v, EN-branch anchors=%d, EN hides translated=%v", hiddenInEN, enBranchAnchors, cssHidesTranslated),
				}, nil
			},
		},
		{
			ID: "CX-22-03", Issue: "#22", Class: "citation-chain",
			Trigger:  "preview a cited paragraph while reading in zh-CN",
			Expected: "the preview shows the passage in the active reading language",
			Run: func() (testkit.Outcome, error) {
				doc := book.html[variantTranslated]
				open := `class="dr-source-popover" popover id="` + book.prefix(t, "quiet-rivers") + `-g-m6-preview-0">`
				start := strings.Index(doc, open)
				if start < 0 {
					return testkit.Outcome{}, errors.New("no m6 citation preview in translated export")
				}
				start += len(open)
				end := strings.Index(doc[start:], "</span>")
				preview := doc[start : start+end]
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
				doc := book.html[variantTranslated]
				prefix := book.prefix(t, "farewell")
				deadLink := strings.Contains(doc, `href="#`+prefix+`-g-gone"`)
				targetExists := strings.Contains(doc, `id="`+prefix+`-g-gone"`)
				return testkit.Outcome{
					Reproduced: deadLink && !targetExists,
					Passing:    !deadLink || targetExists,
					Detail:     fmt.Sprintf("dead back-link=%v target exists=%v", deadLink, targetExists),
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
			Expected: "the mandatory-dues and limited-information caveat is co-displayed with the claim on the default path",
			Run: func() (testkit.Outcome, error) {
				genui, _ := book.mustPanels(t, variantTranslated, book.prefix(t, "quiet-rivers"))
				claim := strings.Contains(genui, "强制会费")
				caveat := strings.Contains(genui, "有限的公开信息")
				return testkit.Outcome{
					Reproduced: claim && !caveat,
					Passing:    claim && caveat,
					Detail:     fmt.Sprintf("claim on genui path=%v, decisive qualification=%v", claim, caveat),
				}, nil
			},
		},
		{
			ID: "CX-23-03", Issue: "#23", Class: "calculation",
			Trigger:  "chart a precise 49% derived from an unspecified \"further 2%\"",
			Expected: "derived values stay separate from reported values and carry an explicit assumption (49% pp vs 48.06% relative)",
			Run: func() (testkit.Outcome, error) {
				genui, _ := book.mustPanels(t, variantTranslated, book.prefix(t, "quiet-rivers"))
				precise := strings.Contains(genui, ">49<")
				assumption := strings.Contains(genui, "48.06") || strings.Contains(genui, "百分点")
				return testkit.Outcome{
					Reproduced: precise && !assumption,
					Passing:    precise && assumption,
					Detail:     fmt.Sprintf("precise 49%% label=%v, assumption shown=%v (pp=49%%, relative=48.06%%)", precise, assumption),
				}, nil
			},
		},
		{
			ID: "CX-23-04", Issue: "#23", Class: "comparability",
			Trigger:  "plot a one-year national total beside a five-year regional total on one axis",
			Expected: "incomparable geographies, periods, or definitions never share an axis; small multiples or a table is used",
			Run: func() (testkit.Outcome, error) {
				prefix := book.prefix(t, "quiet-rivers")
				genui, _ := book.mustPanels(t, variantTranslated, prefix)
				start := strings.Index(genui, `id="`+prefix+`-g-m3"`)
				if start < 0 {
					return testkit.Outcome{}, errors.New("no m3 chart module in c04")
				}
				end := strings.Index(genui[start:], "</section>")
				module := genui[start : start+end]
				shared := strings.Contains(module, "国家级（单年）") && strings.Contains(module, "地区级（五年）")
				return testkit.Outcome{
					Reproduced: shared,
					Passing:    !shared,
					Detail:     fmt.Sprintf("one chart holds both observation periods=%v", shared),
				}, nil
			},
		},
		{
			ID: "CX-23-05", Issue: "#23", Class: "geometry",
			Trigger:  "render an SVG whose label is wider than its viewBox",
			Expected: "labels are measured in Go and either wrapped, shortened, or rejected before export",
			Run: func() (testkit.Outcome, error) {
				const label = "Estimated cumulative sediment retention by basin (provisional)"
				genui, _ := book.mustPanels(t, variantTranslated, book.prefix(t, "quiet-rivers"))
				rendered := strings.Contains(genui, label) && strings.Contains(genui, `font-size="14"`)
				overflow := !testkit.TextFitsViewBox(label, 4, 14, 220)
				return testkit.Outcome{
					Reproduced: rendered && overflow,
					Passing:    rendered && !overflow,
					Detail: fmt.Sprintf("rendered=%v conservative width=%.1fpx in a 220px viewBox",
						rendered, testkit.TextWidthPX(label, 14)+4),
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
			Expected: "formal export reports every banned generic table and refuses to publish a reviewed delivery",
			Run: func() (testkit.Outcome, error) {
				tables := 0
				for _, slug := range []string{"quiet-rivers", "farewell"} {
					chapter, found := book.chapter(variantTranslated, prefixOf(book, slug))
					if !found {
						return testkit.Outcome{}, fmt.Errorf("no chapter %s in translated export", slug)
					}
					tables += bannedKVTableCount(chapter)
				}
				var strictCodes []string
				for _, slug := range []string{"quiet-rivers", "farewell"} {
					chapter, err := book.fixture.Chapter(slug)
					if err != nil {
						return testkit.Outcome{}, err
					}
					strict := strictValidationError(t, chapter.DocPath)
					if strict == nil {
						strictCodes = append(strictCodes, "strict-accepted")
						continue
					}
					strictCodes = append(strictCodes, validationCode(strict))
				}
				return testkit.Outcome{
					Reproduced: tables == 6,
					Passing:    tables == 0,
					Detail:     fmt.Sprintf("banned tables published=%d; strict validator says %s", tables, strings.Join(strictCodes, ",")),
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
	}
}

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

func chapterPrefixes(fixture *testkit.Fixture) []string {
	prefixes := make([]string, 0, len(fixture.Chapters))
	for _, chapter := range fixture.Chapters {
		prefixes = append(prefixes, chapter.Prefix)
	}
	return prefixes
}

func prefixOf(book *synthBook, slug string) string {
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

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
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
	if report.Passing() == 0 {
		t.Fatalf("registry has no passing case; it cannot distinguish a fixed defect from a broken observation:\n%s", report.String())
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
