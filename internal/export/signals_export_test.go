package export

// End-to-end coverage for the declarative interactive signals and the sanitized
// Art primitive (ADR 0008 S5–S6; #38). One synthetic reviewed chapter carries all
// four archetypes; the suite exports it in every language mode plus --no-js and
// asserts the delivery contract: data attributes drive the constant runtime, the
// inert payload is the only other <script>, every interaction stays keyboard
// reachable and 100% readable without scripting, and the compile-time gates
// refuse an invented answer, an incomparable sort, and unsafe custom markup.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"deepread/internal/bundle"
	"deepread/internal/review"
	"deepread/internal/testkit"
	"deepread/internal/view"
	"deepread/internal/viz"

	xhtml "golang.org/x/net/html"
)

func buildSignalFixture(t *testing.T) *testkit.ReviewedFixture {
	t.Helper()
	fixture, err := testkit.BuildSignalChapter(t.TempDir())
	if err != nil {
		t.Fatalf("build signal fixture: %v", err)
	}
	signed := review.Sign(fixture.Record, "synthetic-reviewer", review.VerdictApproved, "signals reviewed", "2026-12-01T00:00:00Z")
	if err := review.Save(fixture.DocPath, signed); err != nil {
		t.Fatalf("save signed signal record: %v", err)
	}
	fixture.Record = signed
	if _, err := fixture.CompileReviewed("zh-CN"); err != nil {
		t.Fatalf("compile reviewed signal chapter: %v", err)
	}
	return fixture
}

func exportSignalHTML(t *testing.T, fixture *testkit.ReviewedFixture, opts ExportOptions) string {
	t.Helper()
	outPath := filepath.Join(t.TempDir(), "signals.html")
	if _, err := Export(fixture.DocPath, outPath, opts); err != nil {
		t.Fatalf("export signal chapter: %v", err)
	}
	payload, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read signal export: %v", err)
	}
	return string(payload)
}

// TestSignalArchetypesDeliverEveryInteraction covers the four archetype suites in
// the shipped reading face.
func TestSignalArchetypesDeliverEveryInteraction(t *testing.T) {
	fixture := buildSignalFixture(t)
	html := exportSignalHTML(t, fixture, ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN"})

	// Archetype 1: funding figure + select drawer + mandatory qualification.
	for _, needle := range []string{
		`class="dr-fig dr-fig-plot"`,
		`data-signal-select="c01-sel-funding"`,
		`data-evidence-target="c01-sel-funding"`,
		`data-claim-id="c-fund-north"`,
		`data-evidence-drawer="c01-sel-funding"`,
		`data-evidence-jump`,
		`data-evidence-return`,
		`dr-fig-requires`,
	} {
		if !strings.Contains(html, needle) {
			t.Fatalf("funding archetype is missing %q", needle)
		}
	}
	// Keyboard access: the claim-bound mark is a real focus target.
	if !strings.Contains(html, `tabindex="0" role="button"`) {
		t.Fatal("claim-bound marks are not keyboard reachable")
	}

	// Archetype 2: dual-assumption scenario + discrete probe + predict reveal.
	for _, needle := range []string{
		`data-signal-scenario="c01-sc-risk"`,
		`data-scenario-frame="0"`,
		`dr-scenario-value`,
		"49",
		"48.06",
		`data-signal-probe="c01-pr-risk"`,
		`data-probe-frame="2"`,
		"原文未报告",
		`data-signal-predict="c01-pd-risk"`,
		`data-predict-choice="0"`,
		`data-predict-answer`,
		`data-predict-static`,
		`data-predict-compare`,
	} {
		if !strings.Contains(html, needle) {
			t.Fatalf("scenario/probe/predict archetype is missing %q", needle)
		}
	}
	if strings.Count(html, `data-signal-scenario=`) != 1 || strings.Count(html, `data-signal-probe=`) != 1 {
		t.Fatal("the two independent reactive views multiplied in the same chapter")
	}

	// Archetype 3: cross-view highlight + step ladder.
	for _, needle := range []string{
		`data-signal-highlight="tier"`,
		`data-signal-step="c01-st-tiers"`,
		`data-step-frame="0"`,
		`aria-current="step"`,
		`data-step-move="-1"`,
		`data-step-status`,
	} {
		if !strings.Contains(html, needle) {
			t.Fatalf("highlight/step archetype is missing %q", needle)
		}
	}
	// The highlight key really does cross views: the diagram/art marks and the
	// step frames both carry tier claims.
	if strings.Count(html, `data-signal-highlight="tier"`) < 6 {
		t.Fatalf("the tier highlight key does not span the figure and step views")
	}

	// Archetype 4: voice filter + sortable table + Art.
	for _, needle := range []string{
		`data-signal-voice="c01-vo-voices"`,
		`data-voice-target="v-worker"`,
		`data-voice-item="v-worker"`,
		`data-signal-sort="c01-srt-regions"`,
		`data-sort-key="1"`,
		`data-signal-filter-input="c01-flt-regions"`,
		`data-dr-sortable="true"`,
		`dr-fig-art`,
		`data-dr-art="true"`,
		`1 intake`,
	} {
		if !strings.Contains(html, needle) {
			t.Fatalf("voice/table/art archetype is missing %q", needle)
		}
	}

	// Exactly one executable script (the constant runtime) plus the inert payload.
	if got := strings.Count(html, "<script>"); got != 1 {
		t.Fatalf("expected exactly one executable script, got %d", got)
	}
	if !strings.Contains(html, `<script type="application/json" data-dr-signals=`) {
		t.Fatal("the inert signal payload is missing")
	}
	// The payload is inert data, not a second code path.
	if strings.Contains(html, "eval(") || strings.Contains(html, "new Function") {
		t.Fatal("the delivery carries a dynamic code path")
	}
}

// TestSignalsStayReadableWithoutJavaScript proves the --no-js contract: no
// script at all, every frame present, and the recorded answer behind a native
// disclosure.
func TestSignalsStayReadableWithoutJavaScript(t *testing.T) {
	fixture := buildSignalFixture(t)
	html := exportSignalHTML(t, fixture, ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN", NoJS: true})
	if strings.Contains(strings.ToLower(html), "<script") {
		t.Fatal("a --no-js export must not contain any script element")
	}
	for _, needle := range []string{
		`data-step-frame="2"`,
		`data-probe-frame="2"`,
		"原文未报告",
		`data-scenario-frame="1"`,
		`<details class="dr-signal-static"`,
		`data-voice-item="v-analyst"`,
		`data-voice-item="v-worker"`,
		`data-signal-select`, // the attribute may stay for the static figure
	} {
		if needle == `data-signal-select` {
			continue
		}
		if !strings.Contains(html, needle) {
			t.Fatalf("--no-js lost %q", needle)
		}
	}
	if strings.Contains(html, "data-evidence-drawer=") || strings.Contains(html, "data-evidence-target=") {
		t.Fatal("a --no-js export must not ship a dead focus target or empty drawer")
	}
	// The faithful tables keep every fact readable.
	if !strings.Contains(html, "dr-metric-table") || !strings.Contains(html, "dr-fig-table") {
		t.Fatal("--no-js lost the faithful tables")
	}
}

// TestSignalLanguagesKeepStateAndLocalizeEvidence covers all three language
// modes: the localized evidence payload is present for both languages, and the
// interactive state lives in attributes rather than in prose.
func TestSignalLanguagesKeepStateAndLocalizeEvidence(t *testing.T) {
	fixture := buildSignalFixture(t)
	for _, mode := range []string{bundle.ReadModeTranslated, bundle.ReadModeOriginal, bundle.ReadModeBilingual} {
		html := exportSignalHTML(t, fixture, ExportOptions{Mode: mode, Lang: "zh-CN"})
		if !strings.Contains(html, `"translated"`) || !strings.Contains(html, `"original"`) {
			t.Fatalf("%s export lost the bilingual evidence payload", mode)
		}
		if !strings.Contains(html, `data-lang-mode="`+mode+`"`) {
			t.Fatalf("%s export does not declare its language mode", mode)
		}
		if !strings.Contains(html, `data-voice-filter="all"`) {
			t.Fatalf("%s export lost the persistent voice-filter state", mode)
		}
	}
}

// TestPerViewIslandsSplitTheStateSpace pins D2: two independent reactive views in
// the same Source no longer multiply each other past the 64-state cap.
func TestPerViewIslandsSplitTheStateSpace(t *testing.T) {
	source := buildPerViewSource(t)
	if got := strings.Count(source, `data-island-region="`); got < 2 {
		t.Fatalf("expected at least two independent island regions, got %d\n%s", got, source)
	}
	if !strings.Contains(source, `data-island-views="2"`) {
		t.Fatalf("the island does not declare its split view count:\n%s", source)
	}
	// Each view keeps a single dimension (2 slider states), so neither view's
	// state product can reach the 64-state cap.
	if strings.Count(source, `<template data-island="`) != 4 {
		t.Fatalf("expected 2 states per independent view (4 templates), got %d", strings.Count(source, `<template data-island="`))
	}
}

// buildPerViewSource renders one Source with two independent 2-state controls in
// two sibling columns, so the compiler proves the views are separable.
func buildPerViewSource(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	doc := filepath.Join(dir, "article.md")
	if err := os.WriteFile(doc, []byte("# Report\n\n## Split\n\nProse.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := bundle.SaveManifest(doc, bundle.Manifest{BundleID: "AA", Profile: bundle.ProfileCanvas}); err != nil {
		t.Fatal(err)
	}
	statements := strings.Join([]string{
		"root = Col([mod])",
		"$x = 0",
		"$y = 0",
		`mod = Source(["s1"], [Col([Slider($x, 0, 1, 1), Text($x == 0 ? "alpha off" : "alpha on")]), Col([Slider($y, 0, 1, 1), Text($y == 0 ? "beta off" : "beta on")])])`,
	}, "\n")
	writeExportView(t, doc, statements, map[string]view.SourceRef{"s1": {Heading: "Split", Occurrence: 1}})
	out := filepath.Join(dir, "out.html")
	if _, err := Export(doc, out, ExportOptions{}); err != nil {
		t.Fatalf("export per-view island source: %v", err)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("read per-view export: %v", err)
	}
	return string(data)
}

// TestPREDICTWithoutRecordedAnswerIsRejected pins the compile-time gate.
func TestPREDICTWithoutRecordedAnswerIsRejected(t *testing.T) {
	fixture := buildSignalFixture(t)
	mutated := fixture.Record
	mutated.Signals = append([]review.Signal(nil), fixture.Record.Signals...)
	for index := range mutated.Signals {
		if mutated.Signals[index].ID == "pd-risk" {
			mutated.Signals[index].Answer = ""
			mutated.Signals[index].AnswerEvidence = ""
		}
	}
	mutated = review.Sign(mutated, "synthetic-reviewer", review.VerdictApproved, "dropped the recorded answer", "2026-12-01T00:00:00Z")
	if err := review.Save(fixture.DocPath, mutated); err != nil {
		t.Fatalf("save mutated record: %v", err)
	}
	_, err := Export(fixture.DocPath, filepath.Join(t.TempDir(), "rejected.html"), ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN"})
	if err == nil {
		t.Fatal("a predict interaction without a recorded source answer must not publish")
	}
	if !strings.Contains(err.Error(), "PREDICT_MISSING_ANSWER") {
		t.Fatalf("expected PREDICT_MISSING_ANSWER, got %v", err)
	}
}

// TestIncomparableSortIsRejected pins the hard sort guardrail.
func TestIncomparableSortIsRejected(t *testing.T) {
	fixture := buildSignalFixture(t)
	mutated := fixture.Record
	mutated.Signals = append([]review.Signal(nil), fixture.Record.Signals...)
	for index := range mutated.Signals {
		if mutated.Signals[index].ID == "srt-regions" {
			mutated.Signals[index].Target = "t-incomparable"
		}
	}
	mutated = review.Sign(mutated, "synthetic-reviewer", review.VerdictApproved, "retargeted the sort", "2026-12-01T00:00:00Z")
	if err := review.Save(fixture.DocPath, mutated); err != nil {
		t.Fatalf("save mutated record: %v", err)
	}
	_, err := Export(fixture.DocPath, filepath.Join(t.TempDir(), "rejected.html"), ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN"})
	if err == nil {
		t.Fatal("sorting a table with mixed measurement axes must not publish")
	}
	if !strings.Contains(err.Error(), "INCOMPARABLE_SORT_FORBIDDEN") {
		t.Fatalf("expected INCOMPARABLE_SORT_FORBIDDEN, got %v", err)
	}
}

// TestDisableArtFallsBackToTheV3Table proves the clean opt-out.
func TestDisableArtFallsBackToTheV3Table(t *testing.T) {
	fixture := buildSignalFixture(t)
	html := exportSignalHTML(t, fixture, ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN", DisableArt: true})
	if strings.Contains(html, `dr-fig-art`) {
		t.Fatal("--disable-art still presented the custom figure")
	}
	if !strings.Contains(html, "-g-graphic_art_tiers") {
		t.Fatal("--disable-art dropped the compiled v3 fallback module instead of keeping it")
	}
	if !strings.Contains(html, "dr-metric-table") {
		t.Fatal("--disable-art lost the faithful table fallback")
	}
}

// TestArtSanitizerRejectsEveryUnsafeShape covers the S6 security regression:
// every unsafe construct is a compile-time rejection with a stable code.
func TestArtSanitizerRejectsEveryUnsafeShape(t *testing.T) {
	base := func() viz.Art {
		return viz.Art{ID: "art-x", Title: "Synthetic", Width: 300, Height: 150,
			Body: `<text x="10" y="40" font-size="14" data-claim="c1">12 units</text>`}
	}
	bindings := viz.Bindings{"c1": {ClaimID: "c1", Kind: "reported"}}
	cases := []struct {
		name string
		edit func(*viz.Art)
		code string
	}{
		{"url()", func(a *viz.Art) {
			a.Body = `<rect x="1" y="1" width="10" height="10" fill="url(https://example.com/x.svg)"/>`
		}, "ART_UNSAFE_SVG"},
		{"@import", func(a *viz.Art) {
			a.CSS = []viz.ArtRule{{Selector: ".p", Declarations: "@import url(https://example.com/x.css)"}}
		}, "ART_UNSAFE_CSS"},
		{"external href", func(a *viz.Art) {
			a.Body = `<image x="1" y="1" width="10" height="10" href="https://example.com/x.png"/>`
		}, "ART_UNSAFE_SVG"},
		{"onclick", func(a *viz.Art) { a.Body = `<rect x="1" y="1" width="10" height="10" onclick="alert(1)"/>` }, "ART_UNSAFE_SVG"},
		{"script", func(a *viz.Art) { a.Body = `<script>alert(1)</script>` }, "ART_UNSAFE_SVG"},
		{"foreignObject", func(a *viz.Art) { a.Body = `<foreignObject x="1" y="1" width="10" height="10"></foreignObject>` }, "ART_UNSAFE_SVG"},
		{"inline style", func(a *viz.Art) { a.Body = `<rect x="1" y="1" width="10" height="10" style="fill:url(#x)"/>` }, "ART_UNSAFE_SVG"},
		{"unbound fact", func(a *viz.Art) { a.Body = `<text x="10" y="40" font-size="14">12 units</text>`; a.TextBindings = nil }, "ART_UNBOUND_FACT"},
		{"overflow", func(a *viz.Art) {
			a.Body = `<text x="280" y="40" font-size="14" data-claim="c1">` + strings.Repeat("wide ", 12) + `</text>`
		}, "SVG_TEXT_OVERFLOW"},
		{"tiny font", func(a *viz.Art) {
			a.Body = `<text x="10" y="40" font-size="5" data-claim="c1">12 units</text>`
			a.Strategy = viz.StrategyReflow
		}, "SVG_FONT_TOO_SMALL"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			art := base()
			testCase.edit(&art)
			_, diagnostics := viz.CompileArt(art, bindings, viz.Labels{}, viz.CompileOptions{})
			if diagnostics.Empty() {
				t.Fatalf("%s was accepted by the Art gate", testCase.name)
			}
			if !diagnostics.Has(testCase.code) {
				t.Fatalf("%s produced %v, want %s", testCase.name, diagnostics.Issues, testCase.code)
			}
		})
	}
	// The safe declaration still compiles, keeps its scoped CSS, and binds facts.
	art := base()
	art.CSS = []viz.ArtRule{{Selector: ".plate", Declarations: "fill:#f2eee8;stroke:#866e5d"}}
	compiled, diagnostics := viz.CompileArt(art, bindings, viz.Labels{}, viz.CompileOptions{})
	if !diagnostics.Empty() {
		t.Fatalf("the safe sanitized declaration was rejected: %v", diagnostics.Issues)
	}
	if !strings.Contains(compiled.SVG, "#art-x .plate{fill:#f2eee8;stroke:#866e5d}") {
		t.Fatalf("the scoped CSS was not rewritten to the figure container: %s", compiled.SVG)
	}
	if len(compiled.Facts) != 1 || compiled.Facts[0].ClaimID != "c1" {
		t.Fatalf("the factual text binding was not preserved: %+v", compiled.Facts)
	}
	if len(compiled.Table.Rows) != 1 {
		t.Fatal("the Art v3 fallback table lost its bound fact")
	}
}

// TestSignalBrowserArtifacts writes the exports the offline browser harness
// checks. It is skipped unless DEEPREAD_SIGNAL_EXPORTS points at a directory, so
// the normal unit run never writes outside its temp dir.
func TestSignalBrowserArtifacts(t *testing.T) {
	dir := strings.TrimSpace(os.Getenv("DEEPREAD_SIGNAL_EXPORTS"))
	if dir == "" {
		t.Skip("set DEEPREAD_SIGNAL_EXPORTS=<dir> to write browser-harness exports")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("create export directory: %v", err)
	}
	fixture := buildSignalFixture(t)
	cases := map[string]ExportOptions{
		"signals-translated.html": {Mode: bundle.ReadModeTranslated, Lang: "zh-CN"},
		"signals-original.html":   {Mode: bundle.ReadModeOriginal},
		"signals-bilingual.html":  {Mode: bundle.ReadModeBilingual, Lang: "zh-CN"},
		"signals-nojs.html":       {Mode: bundle.ReadModeTranslated, Lang: "zh-CN", NoJS: true},
	}
	for name, opts := range cases {
		outPath := filepath.Join(dir, name)
		if _, err := Export(fixture.DocPath, outPath, opts); err != nil {
			t.Fatalf("export %s: %v", name, err)
		}
	}
}

// TestPredictAnswerEvidenceMustSupportBoundClaims pins the answer-binding gate: a
// reveal whose recorded answer lives in an unrelated paragraph (a voices block)
// backs no claim the panel binds, so it is refused instead of staging a fact the
// interaction never restates.
func TestPredictAnswerEvidenceMustSupportBoundClaims(t *testing.T) {
	fixture := buildSignalFixture(t)
	mutated := fixture.Record
	mutated.Signals = append([]review.Signal(nil), fixture.Record.Signals...)
	found := false
	for index := range mutated.Signals {
		if mutated.Signals[index].ID == "pd-risk" {
			mutated.Signals[index].AnswerEvidence = "e-voices"
			found = true
		}
	}
	if !found {
		t.Fatal("synthetic signal record lost its predict interaction")
	}
	mutated = review.Sign(mutated, "synthetic-reviewer", review.VerdictApproved, "moved the answer", "2026-12-01T00:00:00Z")
	if err := review.Save(fixture.DocPath, mutated); err != nil {
		t.Fatalf("save mutated record: %v", err)
	}
	_, err := Export(fixture.DocPath, filepath.Join(t.TempDir(), "unbound-answer.html"), ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN"})
	if err == nil {
		t.Fatal("a predict answer recorded in an unrelated paragraph must not publish")
	}
	if !strings.Contains(err.Error(), "PREDICT_ANSWER_UNBOUND") {
		t.Fatalf("expected PREDICT_ANSWER_UNBOUND, got %v", err)
	}
}

// TestArtHitPlatesStayInsideTheSVGNamespace re-parses the delivered HTML as an
// HTML5 document: the measured 44px hit plates must live in the SVG namespace
// under <svg data-dr-art>, never after the wrapper's end tag where an HTML5 parser
// would turn them into stray HTML elements.
func TestArtHitPlatesStayInsideTheSVGNamespace(t *testing.T) {
	html := exportSignalHTML(t, buildSignalFixture(t), ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN"})
	doc, err := xhtml.Parse(strings.NewReader(html))
	if err != nil {
		t.Fatalf("parse delivered HTML: %v", err)
	}
	inside, outside := 0, 0
	var walk func(node *xhtml.Node, artAncestors int)
	walk = func(node *xhtml.Node, artAncestors int) {
		if node.Type == xhtml.ElementNode {
			if strings.EqualFold(htmlAttribute(node, "data-dr-art"), "true") {
				artAncestors++
			}
			for _, class := range strings.Fields(htmlAttribute(node, "class")) {
				if class != "dr-art-hit" {
					continue
				}
				if artAncestors > 0 && node.Namespace == "svg" {
					inside++
					continue
				}
				outside++
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child, artAncestors)
		}
	}
	walk(doc, 0)
	if inside == 0 {
		t.Fatal("the delivered Art figure lost its measured hit plates")
	}
	if outside != 0 {
		t.Fatalf("%d hit plate(s) were delivered outside <svg data-dr-art>", outside)
	}
}

// TestVerifyRejectsTamperedArtStylesheetAndRemoteSubresource proves the release
// gate re-validates a delivered Art stylesheet against the strict allowlist and
// refuses a remote subresource, so a hand-edited HTML file cannot hide the book or
// fetch a third-party origin when the reader opens it.
func TestVerifyRejectsTamperedArtStylesheetAndRemoteSubresource(t *testing.T) {
	fixture := buildSignalFixture(t)
	outPath := filepath.Join(t.TempDir(), "tampered.html")
	if _, err := Export(fixture.DocPath, outPath, ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN"}); err != nil {
		t.Fatalf("export signal chapter: %v", err)
	}
	raw, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	doc := string(raw)
	honest := `<style>#art-tiers .plate{fill:#f2eee8;stroke:#866e5d;stroke-width:1.2}</style>`
	if !strings.Contains(doc, honest) {
		t.Fatal("compiled Art stylesheet is not present verbatim")
	}
	tampered := strings.Replace(doc, honest,
		`<style>#art-tiers .plate{fill:#f2eee8}; main, body, .dr-document{display:none !important}</style>`+
			`<img src="https://evil.example/x.png" alt="">`, 1)
	tamperedPath := filepath.Join(t.TempDir(), "tampered-dark.html")
	if err := os.WriteFile(tamperedPath, []byte(tampered), 0o644); err != nil {
		t.Fatal(err)
	}
	report, err := Verify(tamperedPath, VerifyOptions{})
	if err == nil {
		t.Fatalf("tampered delivery verified clean: %#v", report)
	}
	joined := err.Error()
	if !strings.Contains(joined, "ART_UNSAFE_CSS") {
		t.Fatalf("tampered Art stylesheet was not rejected: %v", joined)
	}
	if !strings.Contains(joined, "EXTERNAL_RESOURCE_FORBIDDEN") {
		t.Fatalf("remote subresource was not rejected: %v", joined)
	}
}
