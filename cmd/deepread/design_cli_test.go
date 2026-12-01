package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"deepread/internal/design"
	"deepread/internal/export"
	"deepread/internal/review"
	"deepread/internal/testkit"
)

func cliDesignBook(t *testing.T, twinned bool) *testkit.Fixture {
	t.Helper()
	chartModule := func(name string) testkit.Module {
		return testkit.Module{
			Name: name, Heading: "Notes",
			Children: `Title("01 图表", "md"), Chart("bar", cliData, "label", ["value"], "number", false, 220, {value: "数值"})`,
		}
	}
	tableModule := testkit.Module{
		Name: "b1", Heading: "Notes",
		Children: `Title("01 对照", "md"), Table(["水域", "记录条数"], [["甲河", "120"], ["乙河", "90"]])`,
	}
	second := tableModule
	if twinned {
		second = chartModule("b2")
	}
	specs := []testkit.ChapterSpec{
		{
			Index: 1, Slug: "alpha", Title: "Alpha", Role: testkit.RoleArticle, Lax: true,
			Head: `head = Col([Title("甲简报", "xl"), Text("合成夹具：命令行设计测试。", "sm")])`,
			Blocks: []testkit.Block{
				{Kind: "h1", EN: "Alpha", ZH: "甲简报"},
				{Kind: "h2", EN: "Notes", ZH: "记录"},
				{Kind: "p", EN: "First synthetic paragraph for the CLI design test.", ZH: "命令行设计测试的第一段合成正文。"},
			},
			Modules: []testkit.Module{chartModule("a1")},
			Data:    `cliData = [{label: "甲", value: 4}]`,
		},
		{
			Index: 2, Slug: "beta", Title: "Beta", Role: testkit.RoleArticle, Lax: true,
			Head: `head = Col([Title("乙简报", "xl"), Text("合成夹具：命令行设计测试第二章。", "sm")])`,
			Blocks: []testkit.Block{
				{Kind: "h1", EN: "Beta", ZH: "乙简报"},
				{Kind: "h2", EN: "Notes", ZH: "记录"},
				{Kind: "p", EN: "Second synthetic paragraph for the CLI design test.", ZH: "命令行设计测试的第二段合成正文。"},
			},
			Modules: []testkit.Module{second},
			Data:    `cliData = [{label: "甲", value: 4}]`,
		},
	}
	fixture, err := testkit.BuildMiniBook(t.TempDir(), "CLI Design", specs)
	if err != nil {
		t.Fatalf("build CLI design fixture: %v", err)
	}
	plan := testkit.ConfirmReadingPlan(fixture, func(string) string { return testkit.TierFull })
	if err := testkit.WriteReadingPlan(fixture.BookDir, plan); err != nil {
		t.Fatalf("confirm CLI design plan: %v", err)
	}
	// A flagship brief may only declare claim ids its reviewed record carries, so
	// every fixture chapter is reviewed before a brief names one.
	for _, chapter := range fixture.Chapters {
		record := review.Record{
			SchemaVersion: review.SchemaVersion,
			ChapterID:     chapter.Slug,
			Claims: []review.Claim{{
				ID: "c-1", Kind: review.KindReported, Meaning: review.Meaning{Subject: "经审阅的合成主张"},
			}},
		}
		if err := review.Save(chapter.DocPath, record); err != nil {
			t.Fatalf("write CLI design review record: %v", err)
		}
	}
	return fixture
}

func cliBrief(genre, spine, kind, accent string) design.Brief {
	return design.Brief{
		SchemaVersion:   design.SchemaVersion,
		ReaderQuestions: []string{"What does the evidence establish?"},
		Genre:           genre,
		Spine:           design.Spine{Summary: spine},
		Signature:       design.Signature{Kind: kind, BoundClaimIDs: []string{"c-1"}},
		Rhythm:          design.Rhythm{Summary: "slow evidence, fast turn, explicit qualification"},
		ArtDirection:    &design.ArtDirection{Accent: accent},
		Avoid:           []string{"pill-tagged bullet list"},
	}
}

func TestCLIDesignContextReportsCollisions(t *testing.T) {
	fixture := cliDesignBook(t, true)
	for _, chapter := range fixture.Chapters {
		if err := design.Save(chapter.DocPath, cliBrief(design.GenreDataBrief, "stalled promise → policy failure → who pays", "plot", "#7d5f4c")); err != nil {
			t.Fatal(err)
		}
	}
	raw := mustRun(t, "", "design-context", "--book", fixture.BookDir, "--json")
	var context design.BookContext
	if err := json.Unmarshal([]byte(raw), &context); err != nil {
		t.Fatalf("decode design-context: %v\n%s", err, raw)
	}
	if context.Status != design.StatusCollisions {
		t.Fatalf("design-context status = %q", context.Status)
	}
	kinds := map[string]bool{}
	for _, collision := range context.Collisions {
		kinds[collision.Kind] = true
	}
	if !kinds["spine"] || !kinds["skeleton"] {
		t.Fatalf("design-context collisions = %#v", context.Collisions)
	}
	text := mustRun(t, "", "design-context", "--book", fixture.BookDir)
	if !strings.Contains(text, "SKELETON_COLLISION") || !strings.Contains(text, "Review prompt") {
		t.Fatalf("text report omits review prompts:\n%s", text)
	}
}

func TestCLIDesignContextRejectsInvalidBrief(t *testing.T) {
	fixture := cliDesignBook(t, false)
	brief := cliBrief(design.GenreDataBrief, "one dataset", "plot", "#7d5f4c")
	brief.Avoid = nil
	if err := design.Save(fixture.Chapters[0].DocPath, brief); err != nil {
		t.Fatal(err)
	}
	_, stderr, code := runCLI(t, "", "design-context", "--book", fixture.BookDir)
	if code != 3 {
		t.Fatalf("design-context exit = %d, want 3 (stderr=%s)", code, stderr)
	}
	if !strings.Contains(stderr, "DESIGN_BRIEF_INCOMPLETE") {
		t.Fatalf("stderr omits the structured code: %s", stderr)
	}
}

func TestCLIReviewSheetBothFlagForms(t *testing.T) {
	fixture := cliDesignBook(t, false)
	if err := design.Save(fixture.Chapters[0].DocPath,
		cliBrief(design.GenreDataBrief, "one dataset, one question", "plot", "#7d5f4c")); err != nil {
		t.Fatal(err)
	}
	if err := design.Save(fixture.Chapters[1].DocPath,
		cliBrief(design.GenreFieldReport, "a place, an observation, a limit", "comparison_table", "#4f687d")); err != nil {
		t.Fatal(err)
	}
	// The review sheet compiles every delivered chapter, so each briefed chapter
	// carries a reviewed, approved record for the design surface it just declared.
	for _, chapter := range fixture.Chapters {
		brief, found, err := design.Load(chapter.DocPath)
		if err != nil || !found {
			t.Fatalf("load CLI brief: found=%v err=%v", found, err)
		}
		if err := testkit.AttachBriefedReviewRecord(chapter, "c-1", "zh-CN", brief.PresentationSurface()); err != nil {
			t.Fatalf("attach CLI briefed record: %v", err)
		}
	}
	outA := filepath.Join(t.TempDir(), "sheet-a.html")
	raw := mustRun(t, "", "export", "--review-sheet", fixture.BookDir, "--mode", "translated", "--lang", "zh-CN", "-o", outA)
	var result export.ReviewSheetResult
	if err := json.Unmarshal([]byte(raw), &result); err != nil {
		t.Fatalf("decode review sheet result: %v\n%s", err, raw)
	}
	if !result.Verified || result.ChapterCount != 2 || result.PreviewCount != 4 {
		t.Fatalf("unexpected review sheet result: %#v", result)
	}
	sheet, err := os.ReadFile(outA)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(sheet), `data-frame-width="390"`) || !strings.Contains(string(sheet), `data-frame-width="1440"`) {
		t.Fatalf("review sheet lacks the 390/1440 frames")
	}
	// The bare flag form resolves the book from --book.
	outB := filepath.Join(t.TempDir(), "sheet-b.html")
	mustRun(t, "", "export", "--book", fixture.BookDir, "--review-sheet", "--mode", "translated", "--lang", "zh-CN", "-o", outB)
	if _, err := os.Stat(outB); err != nil {
		t.Fatalf("bare --review-sheet did not write: %v", err)
	}
	// A bare flag without a book is a usage error (exit 2).
	_, _, code := runCLI(t, "", "export", "--review-sheet", "-o", filepath.Join(t.TempDir(), "x.html"))
	if code != 2 {
		t.Fatalf("bare --review-sheet without --book exit = %d, want 2", code)
	}
}

func TestCLIThemeContrastRejectsWithExit3(t *testing.T) {
	fixture := cliDesignBook(t, false)
	brief := cliBrief(design.GenreDataBrief, "one dataset", "plot", "#dddddd")
	brief.ArtDirection = &design.ArtDirection{Paper: "#ffffff", Ink: "#bbbbbb", Muted: "#cccccc", Accent: "#dddddd"}
	if err := design.Save(fixture.Chapters[0].DocPath, brief); err != nil {
		t.Fatal(err)
	}
	if err := testkit.AttachBriefedReviewRecord(fixture.Chapters[0], "c-1", "zh-CN", brief.PresentationSurface()); err != nil {
		t.Fatalf("attach CLI briefed record: %v", err)
	}
	_, stderr, code := runCLI(t, "", "export", "--book", fixture.BookDir, "--mode", "translated", "--lang", "zh-CN", "-o", filepath.Join(t.TempDir(), "bad.html"))
	if code != 3 {
		t.Fatalf("low-contrast export exit = %d, want 3 (stderr=%s)", code, stderr)
	}
	if !strings.Contains(stderr, "THEME_CONTRAST_TOO_LOW") || !strings.Contains(stderr, ":1") {
		t.Fatalf("stderr omits the contrast code and ratio: %s", stderr)
	}
}
