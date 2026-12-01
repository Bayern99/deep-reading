package export

// End-to-end coverage for the editorial graphics layer (ADR 0008 S3–S4): a
// reviewed synthetic chapter declares a Plot, a cyclic Diagram, an AnnotatedImage,
// and four faithful metric tables, exports to one offline HTML file, and keeps the
// v3 sidecar a 100% compatible compiled fallback.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"deepread/internal/bundle"
	"deepread/internal/review"
	"deepread/internal/testkit"
	"deepread/internal/viz"
)

func buildApprovedGraphicsFixture(t *testing.T) *testkit.ReviewedFixture {
	t.Helper()
	fixture, err := testkit.BuildGraphicChapter(t.TempDir())
	if err != nil {
		t.Fatalf("build graphics fixture: %v", err)
	}
	signed := review.Sign(fixture.Record, "synthetic-reviewer", review.VerdictApproved, "graphics reviewed", "2026-12-01T00:00:00Z")
	if err := review.Save(fixture.DocPath, signed); err != nil {
		t.Fatalf("save signed graphics record: %v", err)
	}
	fixture.Record = signed
	if _, err := fixture.CompileReviewed("zh-CN"); err != nil {
		t.Fatalf("compile reviewed graphics chapter: %v", err)
	}
	return fixture
}

func exportGraphicsHTML(t *testing.T, fixture *testkit.ReviewedFixture, opts ExportOptions) string {
	t.Helper()
	outPath := filepath.Join(t.TempDir(), "graphics.html")
	if _, err := Export(fixture.DocPath, outPath, opts); err != nil {
		t.Fatalf("export graphics chapter: %v", err)
	}
	payload, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read export: %v", err)
	}
	return string(payload)
}

func TestGraphicsRenderAsRichFiguresWithVF3Fallback(t *testing.T) {
	fixture := buildApprovedGraphicsFixture(t)
	html := exportGraphicsHTML(t, fixture, ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN"})

	for _, needle := range []string{
		`class="dr-module dr-figure-module"`,
		`class="dr-fig dr-fig-plot"`,
		`data-dr-strategy="reflow"`,
		`class="dr-fig dr-fig-diagram"`,
		`class="dr-fig dr-fig-annotated_image"`,
		"dr-hotspot",
		"dr-hotspot-legend",
		"原文未报告",
		"反馈修正",
		"dr-metric-table",
		"dr-fig-table",
		"限定：",
	} {
		if !strings.Contains(html, needle) {
			t.Fatalf("exported reader is missing %q", needle)
		}
	}
	// The original raster figure is still a real <img> with alt text. Its payload
	// is either inlined directly or cached once and hydrated by the constant
	// runtime, so a repeated asset never doubles the file size.
	annotatedAt := strings.Index(html, `class="dr-annotated-image"`)
	if annotatedAt < 0 {
		t.Fatal("annotated original figure is not rendered as a real <img>")
	}
	annotatedTag := html[annotatedAt:]
	if end := strings.Index(annotatedTag, ">"); end > 0 {
		annotatedTag = annotatedTag[:end]
	}
	if !strings.Contains(annotatedTag, `alt="合成河道总览图"`) {
		t.Fatalf("annotated original figure lost its alt text: %s", annotatedTag)
	}
	if !strings.Contains(annotatedTag, "data-img-hash=") && !strings.Contains(annotatedTag, "src=\"data:image/png;base64,") {
		t.Fatalf("annotated original figure has no inline payload: %s", annotatedTag)
	}
	// Every hotspot declares a 44×44px hit target.
	if strings.Count(html, "width:44px;height:44px") < 2 {
		t.Fatal("hotspots do not declare 44×44px targets")
	}
	// The v3 sidecar keeps the compiled fallback, never a coordinate figure.
	viewRaw, err := os.ReadFile(fixture.TranslatedSidecarPath())
	if err != nil {
		t.Fatalf("read v3 sidecar: %v", err)
	}
	sidecar := string(viewRaw)
	if !strings.Contains(sidecar, "graphic_p_risk") {
		t.Fatalf("v3 sidecar carries no compiled graphic fallback:\n%s", sidecar)
	}
	if strings.Contains(sidecar, "Plot(") || strings.Contains(sidecar, "Diagram(") {
		t.Fatal("v3 sidecar must stay inside the Mark Go Go catalog")
	}
}

// TestInlineFaceKeepsRichFigures covers the paragraph-interleaved faces: a
// reviewed chapter's figures render there too, not only in the dual canvas.
func TestInlineFaceKeepsRichFigures(t *testing.T) {
	fixture := buildApprovedGraphicsFixture(t)
	html := exportGraphicsHTML(t, fixture, ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN", Face: "inline"})
	for _, needle := range []string{"dr-fig-plot", "dr-fig-diagram", "dr-hotspot-legend", "dr-metric-table"} {
		if !strings.Contains(html, needle) {
			t.Fatalf("inline face dropped %q", needle)
		}
	}
}

func TestGraphicsStayReadableWithoutJavaScript(t *testing.T) {
	fixture := buildApprovedGraphicsFixture(t)
	html := exportGraphicsHTML(t, fixture, ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN", NoJS: true})
	if strings.Contains(html, "<script") {
		t.Fatal("a --no-js delivery may not ship the constant runtime")
	}
	for _, needle := range []string{"dr-fig-plot", "dr-hotspot-legend", "dr-metric-table", "原文未报告", `src="data:image/png;base64,`} {
		if !strings.Contains(html, needle) {
			t.Fatalf("static --no-js delivery dropped %q", needle)
		}
	}
}

func TestCompatibilityExportKeepsThePureVF3Face(t *testing.T) {
	fixture := buildApprovedGraphicsFixture(t)
	html := exportGraphicsHTML(t, fixture, ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN", CompatUpstream: true})
	if strings.Contains(html, `class="dr-fig dr-fig-plot"`) {
		t.Fatal("a compatibility export may not present rich graphics as a reviewed figure")
	}
	if !strings.Contains(html, "-g-graphic_p_risk") {
		t.Fatal("a compatibility export must keep the compiled v3 fallback module")
	}
}

// TestFormalExportRejectsAnIncomparableFigure pins the delivery gate: a record
// whose core figure mixes meanings never publishes, and the rejection names the
// stable code.
func TestFormalExportRejectsAnIncomparableFigure(t *testing.T) {
	fixture := buildApprovedGraphicsFixture(t)
	mutated := fixture.Record
	mutated.Graphics = append([]review.Graphic(nil), fixture.Record.Graphics...)
	point := func(value float64) *float64 { return &value }
	// Give the reviewed plot a second series with a different money nature on the
	// same axis: the compiler must refuse the shared scale.
	plot := *mutated.Graphics[0].Plot
	plot.Series = append(append([]viz.PlotSeries(nil), plot.Series...), viz.PlotSeries{
		ID: "spend", Name: "五年支出", ClaimID: "c-money", Kind: "bar",
		Meta:   viz.SeriesMeta{Unit: "百万合成信用单位", Period: "2024-2029", Definition: "五年支出"},
		Points: []viz.Point{{X: "4000", Y: point(640)}, {X: "7000", Y: point(700)}},
	})
	mutated.Graphics[0].Plot = &plot
	mutated.Claims = append(append([]review.Claim(nil), mutated.Claims...), review.Claim{
		ID: "c-money", Kind: review.KindReported, Evidence: []string{"e-table"},
		Meaning: review.Meaning{Subject: "五年支出", Unit: "百万合成信用单位", Period: "2024-2029", Definition: "五年支出"},
	})
	mutated = review.Sign(mutated, "synthetic-reviewer", review.VerdictApproved, "mutated", "2026-12-01T00:00:00Z")
	if err := review.Save(fixture.DocPath, mutated); err != nil {
		t.Fatalf("save mutated record: %v", err)
	}
	outPath := filepath.Join(t.TempDir(), "rejected.html")
	_, err := Export(fixture.DocPath, outPath, ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN"})
	if err == nil {
		t.Fatal("a figure that mixes meanings on one axis must not publish")
	}
	if !strings.Contains(err.Error(), "INCOMPARABLE_AXIS") {
		t.Fatalf("expected INCOMPARABLE_AXIS, got %v", err)
	}
	if _, statErr := os.Stat(outPath); statErr == nil {
		t.Fatal("a rejected delivery must not leave a published file")
	}
}

// TestVerifyRejectsAnOverflowingFigure tamper-proves the geometry gate: a figure
// whose label leaves its viewBox blocks publication and re-verification.
func TestVerifyRejectsAnOverflowingFigure(t *testing.T) {
	fixture := buildApprovedGraphicsFixture(t)
	outPath := filepath.Join(t.TempDir(), "graphics.html")
	if _, err := Export(fixture.DocPath, outPath, ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN"}); err != nil {
		t.Fatalf("export graphics chapter: %v", err)
	}
	payload, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read export: %v", err)
	}
	tampered := strings.Replace(string(payload),
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 360 215`,
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 360 215`,
		1)
	tampered = strings.Replace(tampered, `data-dr-figure="p-risk"`,
		`data-dr-figure="p-risk" data-tampered="true"`, 1)
	overflow := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 200 100" data-dr-strategy="reflow"><text x="10" y="40" font-size="16" fill="#1c1b18">一个明显超出画框宽度的很长很长的标签</text></svg>`
	tampered = strings.Replace(tampered, `</main>`, overflow+`</main>`, 1)
	if err := os.WriteFile(outPath, []byte(tampered), 0o644); err != nil {
		t.Fatalf("write tampered export: %v", err)
	}
	_, err = Verify(outPath, VerifyOptions{})
	if err == nil {
		t.Fatal("verify must reject a label that leaves its viewBox")
	}
	verification, ok := err.(*VerificationError)
	if !ok {
		t.Fatalf("expected a structured verification error, got %v", err)
	}
	found := false
	for _, issue := range verification.Issues {
		if issue.Code == viz.CodeTextOverflow {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected %s, got %v", viz.CodeTextOverflow, verification.Issues)
	}
}

func TestFigureGeometryChecksChartLabelsAndTouchTargets(t *testing.T) {
	good := `<article data-chapter="c01"><section id="c01-g-m1" class="dr-module"><svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 600 240"><text x="20" y="40" font-size="12.5" fill="#716c63">标签</text></svg></section></article>`
	if issues := figureGeometryIssues([]byte(good)); len(issues) != 0 {
		t.Fatalf("a clean chart figure must pass, got %v", issues)
	}
	lowContrast := strings.Replace(good, `fill="#716c63"`, `fill="#b58b45"`, 1)
	if issues := figureGeometryIssues([]byte(lowContrast)); len(issues) == 0 || issues[0].Code != viz.CodeLowContrast {
		t.Fatalf("expected a WCAG AA contrast finding, got %v", issues)
	}
	overlap := `<article data-chapter="c02"><section id="c02-g-m1" class="dr-module"><svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 600 240" data-dr-strategy="reflow"><text x="20" y="40" font-size="14" fill="#1c1b18">第一个标签</text><text x="26" y="42" font-size="14" fill="#1c1b18">第二个标签</text></svg></section></article>`
	issues := figureGeometryIssues([]byte(overlap))
	hasOverlap := false
	for _, issue := range issues {
		if issue.Code == viz.CodeTextOverlap {
			hasOverlap = true
		}
		if issue.Chapter != "c02" {
			t.Fatalf("geometry finding lost its chapter context: %v", issue)
		}
	}
	if !hasOverlap {
		t.Fatalf("expected an overlap finding, got %v", issues)
	}
	smallTarget := `<article data-chapter="c03"><section id="c03-g-m1" class="dr-module"><svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 600 240"><rect class="dr-hotspot" x="10" y="10" width="20" height="20" data-claim="c1"/></svg></section></article>`
	issues = figureGeometryIssues([]byte(smallTarget))
	if len(issues) == 0 || issues[0].Code != viz.CodeTouchTooSmall {
		t.Fatalf("expected a 44px touch-target finding, got %v", issues)
	}
}
