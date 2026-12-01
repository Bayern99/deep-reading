package export

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"deepread/internal/bundle"
	"deepread/internal/design"
	"deepread/internal/review"
	"deepread/internal/testkit"
)

// designBook confirms every chapter as flagship so export, design-context, and
// the review sheet all see the same tier routing.
func designBook(t *testing.T, title string, specs []testkit.ChapterSpec) *testkit.Fixture {
	t.Helper()
	fixture, err := testkit.BuildMiniBook(t.TempDir(), title, specs)
	if err != nil {
		t.Fatalf("build design fixture: %v", err)
	}
	plan := testkit.ConfirmReadingPlan(fixture, func(string) string { return testkit.TierFull })
	if err := testkit.WriteReadingPlan(fixture.BookDir, plan); err != nil {
		t.Fatalf("confirm reading plan: %v", err)
	}
	return fixture
}

func writeChapterBrief(t *testing.T, docPath string, brief design.Brief) {
	t.Helper()
	if err := design.Save(docPath, brief); err != nil {
		t.Fatalf("write design brief: %v", err)
	}
}

func flagshipBrief(genre, spine, kind, accent, voice, density string) design.Brief {
	return design.Brief{
		SchemaVersion:   design.SchemaVersion,
		ReaderQuestions: []string{"What is actually being compared here?"},
		Genre:           genre,
		Spine:           design.Spine{Summary: spine},
		Signature:       design.Signature{Kind: kind, Description: kind + " signature", BoundClaimIDs: []string{"c-1"}},
		Rhythm:          design.Rhythm{Summary: "open tight, slow for the definition, close on the caveat"},
		ArtDirection:    &design.ArtDirection{Accent: accent, Voice: voice, Density: density},
		Avoid:           []string{"pill-tagged bullet list"},
	}
}

func TestDesignTokensAreInjectedPerChapter(t *testing.T) {
	fixture := designBook(t, "Chapter Themes", distinctFlagshipSpecs())
	briefA := flagshipBrief(design.GenreDataBrief, "one dataset, one question", "chart", "#7d5f4c", design.VoiceEditorialSans, design.DensityAiry)
	briefB := flagshipBrief(design.GenreFieldReport, "a place, an observation, a limit", "comparison_table", "#4f687d", design.VoiceSerif, design.DensityCompact)
	briefA.ArtDirection.Paper = "#fbfaf7"
	briefB.ArtDirection.Paper = "#fffefb"
	writeChapterBrief(t, fixture.Chapters[0].DocPath, briefA)
	writeChapterBrief(t, fixture.Chapters[1].DocPath, briefB)
	reviewBriefedChapter(t, fixture.Chapters[0], "c-1", "zh-CN", briefA.PresentationSurface())
	reviewBriefedChapter(t, fixture.Chapters[1], "c-1", "zh-CN", briefB.PresentationSurface())

	out := filepath.Join(t.TempDir(), "themed.html")
	if _, err := ExportBook(fixture.BookDir, nil, out, ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN"}); err != nil {
		t.Fatalf("export themed book: %v", err)
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	doc := string(raw)
	for _, want := range []string{
		`#c01{--paper:#fbfaf7;`, `#c02{--paper:#fffefb;`,
		`data-designed="true"`, `data-voice="editorial-sans"`, `data-density="airy"`,
		`data-header-style="rule"`, `#c01{--serif:var(--sans);}`,
		`#c01 .dr-text`, `#c02 .dr-text`,
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("themed export omits %q", want)
		}
	}
	// The book frame must stay global and immutable.
	if !strings.Contains(doc, ":root {") || !strings.Contains(doc, "--accent: #866e5d;") {
		t.Errorf("book-level :root tokens were replaced by chapter tokens")
	}
	if strings.Contains(doc, "#c01{--paper:#fffefb;") || strings.Contains(doc, "#c02{--paper:#fbfaf7;") {
		t.Errorf("chapter tokens leaked across chapter scopes")
	}
}

func TestIncompleteDesignBriefRejectsDelivery(t *testing.T) {
	fixture := designBook(t, "Incomplete Brief", distinctFlagshipSpecs())
	brief := flagshipBrief(design.GenreDataBrief, "one dataset", "chart", "#7d5f4c", design.VoiceSerif, design.DensityEditorial)
	brief.Avoid = nil
	writeChapterBrief(t, fixture.Chapters[0].DocPath, brief)
	reviewBriefedChapter(t, fixture.Chapters[0], "c-1", "zh-CN", brief.PresentationSurface())
	out := filepath.Join(t.TempDir(), "incomplete.html")
	_, err := ExportBook(fixture.BookDir, nil, out, ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN"})
	if err == nil {
		t.Fatalf("incomplete brief was published")
	}
	if code := structuredCode(err); code != "DESIGN_BRIEF_INCOMPLETE" {
		t.Fatalf("export code = %s (%v), want DESIGN_BRIEF_INCOMPLETE", code, err)
	}
	if _, readErr := os.ReadFile(out); !os.IsNotExist(readErr) {
		t.Fatalf("rejected delivery still wrote HTML")
	}
}

func TestLowContrastThemeRejectsDelivery(t *testing.T) {
	fixture := designBook(t, "Contrast", distinctFlagshipSpecs())
	brief := flagshipBrief(design.GenreDataBrief, "one dataset", "chart", "#dddddd", design.VoiceSerif, design.DensityEditorial)
	brief.ArtDirection.Paper = "#ffffff"
	brief.ArtDirection.Ink = "#bbbbbb"
	brief.ArtDirection.Muted = "#cccccc"
	writeChapterBrief(t, fixture.Chapters[0].DocPath, brief)
	reviewBriefedChapter(t, fixture.Chapters[0], "c-1", "zh-CN", brief.PresentationSurface())
	out := filepath.Join(t.TempDir(), "contrast.html")
	_, err := ExportBook(fixture.BookDir, nil, out, ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN"})
	if err == nil {
		t.Fatalf("low-contrast theme was published")
	}
	if code := structuredCode(err); code != "THEME_CONTRAST_TOO_LOW" {
		t.Fatalf("export code = %s (%v)", code, err)
	}
	if !strings.Contains(err.Error(), ":1") || !strings.Contains(err.Error(), "ink") {
		t.Fatalf("contrast rejection does not report token and ratio: %v", err)
	}
}

func TestSignatureMustBindLiveClaimWhenChapterIsReviewed(t *testing.T) {
	fixture := buildReviewedExportFixture(t)
	mustCompileRecord(t, fixture, "zh-CN")
	brief := flagshipBrief(design.GenreDataBrief, "one dataset", "plot", "#7d5f4c", design.VoiceSerif, design.DensityEditorial)
	brief.Signature.BoundClaimIDs = []string{"c-does-not-exist"}
	writeChapterBrief(t, fixture.DocPath, brief)
	resignReviewedRecord(t, fixture.DocPath, brief.PresentationSurface())
	out := filepath.Join(t.TempDir(), "unbound-signature.html")
	_, err := Export(fixture.DocPath, out, ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN"})
	if err == nil {
		t.Fatalf("signature bound to an unknown claim was published")
	}
	if code := structuredCode(err); code != "SIGNATURE_UNBOUND_CLAIM" {
		t.Fatalf("export code = %s (%v)", code, err)
	}
}

func TestThemeUpdateKeepsSemanticDigest(t *testing.T) {
	fixture := buildReviewedExportFixture(t)
	mustCompileRecord(t, fixture, "zh-CN")
	record := mustLoadRecord(t, fixture.DocPath)
	if len(record.Claims) == 0 {
		t.Fatalf("reviewed fixture has no claims")
	}
	brief := flagshipBrief(design.GenreDataBrief, "one dataset", "plot", "#7d5f4c", design.VoiceSerif, design.DensityEditorial)
	brief.Signature.BoundClaimIDs = []string{record.Claims[0].ID}
	writeChapterBrief(t, fixture.DocPath, brief)
	surfaceA := brief.PresentationSurface()
	resignReviewedRecord(t, fixture.DocPath, surfaceA)

	input := reviewInput(t, fixture.DocPath)
	before, err := review.Compile(record, input, review.CompileOptions{Lang: "zh-CN", PresentationSurface: surfaceA})
	if err != nil {
		t.Fatalf("compile before restyle: %v", err)
	}

	// Presentation-only edit: the chapter look changes, the reviewed facts do not.
	restyled := brief
	restyled.ArtDirection = &design.ArtDirection{Accent: "#4f687d", Density: design.DensityCompact, Voice: design.VoiceEditorialSans, Paper: "#fbfaf7"}
	writeChapterBrief(t, fixture.DocPath, restyled)
	surfaceB := restyled.PresentationSurface()
	if surfaceA == surfaceB {
		t.Fatalf("art direction change did not move the presentation surface")
	}
	after, err := review.Compile(record, input, review.CompileOptions{Lang: "zh-CN", PresentationSurface: surfaceB})
	if err != nil {
		t.Fatalf("compile after restyle: %v", err)
	}
	if before.Report.SemanticDigest != after.Report.SemanticDigest {
		t.Fatalf("theme update invalidated the semantic digest")
	}
	if before.Report.PresentationDigest == after.Report.PresentationDigest {
		t.Fatalf("theme update did not move the presentation digest")
	}
	if after.Report.Status != review.StatusStalePresentation {
		t.Fatalf("theme update status = %q, want stale_presentation", after.Report.Status)
	}
	// Re-approving the presentation keeps the semantic digest byte-identical.
	resignReviewedRecord(t, fixture.DocPath, surfaceB)
	approved, err := review.Validate(mustLoadRecord(t, fixture.DocPath), review.ValidateOptions{Input: input, RequireApproved: true, PresentationSurface: surfaceB})
	if err != nil {
		t.Fatalf("re-approved presentation rejected: %v", err)
	}
	if approved.SemanticDigest != before.Report.SemanticDigest {
		t.Fatalf("re-approval changed the semantic digest")
	}
	out := filepath.Join(t.TempDir(), "restyled.html")
	if _, err := Export(fixture.DocPath, out, ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN"}); err != nil {
		t.Fatalf("export restyled chapter: %v", err)
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `#c01{`) || !strings.Contains(string(raw), `--accent:#4f687d;`) {
		t.Fatalf("restyled chapter tokens were not injected")
	}
}

func TestCrossChapterCollisionsAreReportedAsWarnings(t *testing.T) {
	fixture := designBook(t, "Twinned Briefs", twinnedFlagshipSpecs())
	brief := flagshipBrief(design.GenreDataBrief, "stalled promise → policy failure → who pays", "plot", "#7d5f4c", design.VoiceSerif, design.DensityEditorial)
	for _, chapter := range fixture.Chapters {
		writeChapterBrief(t, chapter.DocPath, brief)
		reviewBriefedChapter(t, chapter, "c-1", "zh-CN", brief.PresentationSurface())
	}
	out := filepath.Join(t.TempDir(), "twinned.html")
	result, err := ExportBook(fixture.BookDir, nil, out, ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN"})
	if err != nil {
		t.Fatalf("twin briefs should warn, not block: %v", err)
	}
	joined := strings.Join(result.Warnings, "\n")
	// A compiled review record renders a prose-only sidecar, so the cross-chapter
	// skeleton collision itself is asserted by internal/design's CollectBook test;
	// here the shared narrative spine still warns instead of blocking.
	for _, want := range []string{"SKELETON_COLLISION:spine", "Review prompt"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("export warnings omit %q:\n%s", want, joined)
		}
	}
}

func TestReviewSheetIsOfflineWithBothViewports(t *testing.T) {
	fixture := designBook(t, "Review Sheet Book", distinctFlagshipSpecs())
	writeChapterBrief(t, fixture.Chapters[0].DocPath,
		flagshipBrief(design.GenreDataBrief, "one dataset, one question", "chart", "#7d5f4c", design.VoiceSerif, design.DensityEditorial))
	writeChapterBrief(t, fixture.Chapters[1].DocPath,
		flagshipBrief(design.GenreFieldReport, "a place, an observation, a limit", "comparison_table", "#4f687d", design.VoiceEditorialSans, design.DensityCompact))
	for _, chapter := range fixture.Chapters {
		brief, found, err := design.Load(chapter.DocPath)
		if err != nil || !found {
			t.Fatalf("load brief for %s: found=%v err=%v", chapter.DocPath, found, err)
		}
		reviewBriefedChapter(t, chapter, "c-1", "zh-CN", brief.PresentationSurface())
	}

	out := filepath.Join(t.TempDir(), "review-sheet.html")
	result, err := ReviewSheet(fixture.BookDir, out, ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN"})
	if err != nil {
		t.Fatalf("generate review sheet: %v", err)
	}
	if !result.Verified || result.ChapterCount != 2 || result.FlagshipCount != 2 || result.PreviewCount != 4 {
		t.Fatalf("unexpected review sheet result: %#v", result)
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	doc := string(raw)
	for _, want := range []string{
		`data-sheet-chapter="c01"`, `data-sheet-chapter="c02"`,
		`data-frame-width="390"`, `data-frame-width="1440"`,
		`<iframe`, `srcdoc="`, `data-token="paper"`, `data-token="accent"`,
		`data-signature-kind="chart"`, `data-signature-kind="comparison_table"`,
		`data_brief`, `Full-book thumbnail grid`,
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("review sheet omits %q", want)
		}
	}
	// The SVG namespace URL is an identifier, never a fetch; every other
	// absolute URL is a real offline violation.
	offline := strings.ReplaceAll(doc, "http://www.w3.org/2000/svg", "")
	for _, banned := range []string{"http://", "https://", "<script", "url(http", "<link "} {
		if index := strings.Index(offline, banned); index >= 0 {
			start := index - 80
			if start < 0 {
				start = 0
			}
			end := index + 80
			if end > len(doc) {
				end = len(doc)
			}
			t.Errorf("review sheet is not offline: contains %q near %q", banned, doc[start:end])
		}
	}
	if err := validateOfflineReviewSheet(doc); err != nil {
		t.Fatalf("review sheet offline self-check failed: %v", err)
	}
}

func TestReviewSheetMarksCollisions(t *testing.T) {
	fixture := designBook(t, "Collision Sheet", twinnedFlagshipSpecs())
	brief := flagshipBrief(design.GenreDataBrief, "stalled promise → policy failure → who pays", "plot", "#7d5f4c", design.VoiceSerif, design.DensityEditorial)
	for _, chapter := range fixture.Chapters {
		writeChapterBrief(t, chapter.DocPath, brief)
		reviewBriefedChapter(t, chapter, "c-1", "zh-CN", brief.PresentationSurface())
	}
	out := filepath.Join(t.TempDir(), "collision-sheet.html")
	result, err := ReviewSheet(fixture.BookDir, out, ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN"})
	if err != nil {
		t.Fatalf("generate collision sheet: %v", err)
	}
	if len(result.Collisions) < 1 {
		t.Fatalf("expected a cross-chapter collision, got %#v", result.Collisions)
	}
	raw, _ := os.ReadFile(out)
	doc := string(raw)
	for _, want := range []string{`data-collision-badge="spine"`, `SKELETON_COLLISION`, "Review prompt"} {
		if !strings.Contains(doc, want) {
			t.Fatalf("collision sheet omits %q", want)
		}
	}
}

func TestLegacyFormComponentsExportWithCompatUpstream(t *testing.T) {
	fixture, err := testkit.BuildMiniBook(t.TempDir(), "Legacy Forms", []testkit.ChapterSpec{{
		Index: 1, Slug: "legacy-forms", Title: "Legacy Forms", Role: testkit.RoleArticle, Lax: true,
		Head: `head = Col([Title("旧版表单", "xl"), Text("合成夹具：旧版表单组件。", "sm")])`,
		Blocks: []testkit.Block{
			{Kind: "h1", EN: "Legacy Forms", ZH: "旧版表单"},
			{Kind: "h2", EN: "Inputs", ZH: "输入"},
			{Kind: "p", EN: "A legacy v3 sidecar still carries form components.", ZH: "旧版视图仍包含表单组件。"},
		},
		Modules: []testkit.Module{{
			Name: "f1", Heading: "Inputs",
			Children: `Title("01 表单", "md"), Form([Input($text, "日期"), TextArea($text, "备注"), DatePicker($text), Timer($number), Celebration($checked)])`,
		}},
		Data: "$text = \"2026-01-01\"\n$number = 5\n$checked = false",
	}})
	if err != nil {
		t.Fatalf("build legacy form fixture: %v", err)
	}
	out := filepath.Join(t.TempDir(), "legacy-forms.html")
	result, err := ExportBook(fixture.BookDir, nil, out, ExportOptions{
		Mode: bundle.ReadModeTranslated, Lang: "zh-CN", CompatUpstream: true,
	})
	if err != nil {
		t.Fatalf("legacy v3 form bundle did not export with --compat-upstream: %v", err)
	}
	if result.ModuleCount != 1 {
		t.Fatalf("legacy form module count = %d, want 1", result.ModuleCount)
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "dr-form") && !strings.Contains(string(raw), "dr-control") {
		t.Fatalf("legacy form components were not rendered")
	}
}

// resignReviewedRecord re-approves a record against the chapter design surface
// after a brief is added or changed.
func resignReviewedRecord(t *testing.T, docPath, surface string) {
	t.Helper()
	record := mustLoadRecord(t, docPath)
	record = review.SignWithSurface(record, "synthetic-visual-reviewer", review.VerdictApproved,
		"approved with chapter design", "2026-12-06T00:00:00Z", surface)
	if err := review.Save(docPath, record); err != nil {
		t.Fatalf("save re-approved record: %v", err)
	}
}

func mustLoadRecord(t *testing.T, docPath string) review.Record {
	t.Helper()
	record, found, err := review.Load(docPath)
	if err != nil || !found {
		t.Fatalf("load reviewed record: found=%v err=%v", found, err)
	}
	return record
}

func reviewInput(t *testing.T, docPath string) review.Input {
	t.Helper()
	docBytes, err := os.ReadFile(docPath)
	if err != nil {
		t.Fatal(err)
	}
	manifest, _, err := bundle.LoadManifest(docPath, docBytes)
	if err != nil {
		t.Fatal(err)
	}
	return review.Input{
		DocBytes:   docBytes,
		Manifest:   manifest,
		Blocks:     bundle.ExtractBlocks(docBytes, manifest),
		ChapterDir: filepath.Dir(docPath),
	}
}

// reviewBriefedChapter turns one briefed fixture chapter into a reviewed chapter:
// a design brief's signature may only declare claim ids a reviewed record
// carries, so the fixture record must exist, be approved, and compile.
func reviewBriefedChapter(t *testing.T, chapter testkit.Chapter, claimID, lang, surface string) {
	t.Helper()
	if err := testkit.AttachBriefedReviewRecord(chapter, claimID, lang, surface); err != nil {
		t.Fatalf("attach briefed review record for %s: %v", chapter.DocPath, err)
	}
}
