package design

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"deepread/internal/review"
	"deepread/internal/testkit"
)

func writeBrief(t *testing.T, docPath string, brief Brief) {
	t.Helper()
	if err := Save(docPath, brief); err != nil {
		t.Fatalf("write design brief: %v", err)
	}
}

func flagshipPair(t *testing.T, chartChart bool) *testkit.Fixture {
	t.Helper()
	chart := func(name string) testkit.Module {
		return testkit.Module{
			Name: name, Heading: "Notes",
			Children: `Title("01 图表", "md"), Chart("bar", designData, "label", ["value"], "number", false, 220, {value: "数值"})`,
		}
	}
	table := testkit.Module{
		Name: "b1", Heading: "Notes",
		Children: `Title("01 对照", "md"), Table(["水域", "记录条数"], [["甲河", "120"], ["乙河", "90"]])`,
	}
	second := table
	if chartChart {
		second = chart("b2")
	}
	specs := []testkit.ChapterSpec{
		{
			Index: 1, Slug: "alpha", Title: "Alpha Brief", Role: testkit.RoleArticle, Lax: true,
			Head: `head = Col([Title("甲简报", "xl"), Text("合成夹具：旗舰章的设计简报。", "sm")])`,
			Blocks: []testkit.Block{
				{Kind: "h1", EN: "Alpha Brief", ZH: "甲简报"},
				{Kind: "h2", EN: "Notes", ZH: "记录"},
				{Kind: "p", EN: "A synthetic flagship paragraph.", ZH: "一段合成旗舰正文。"},
			},
			Modules: []testkit.Module{chart("a1")},
			Data:    `designData = [{label: "甲", value: 4}]`,
		},
		{
			Index: 2, Slug: "beta", Title: "Beta Brief", Role: testkit.RoleArticle, Lax: true,
			Head: `head = Col([Title("乙简报", "xl"), Text("合成夹具：第二篇旗舰章。", "sm")])`,
			Blocks: []testkit.Block{
				{Kind: "h1", EN: "Beta Brief", ZH: "乙简报"},
				{Kind: "h2", EN: "Notes", ZH: "记录"},
				{Kind: "p", EN: "A second synthetic flagship paragraph.", ZH: "第二段合成旗舰正文。"},
			},
			Modules: []testkit.Module{second},
			Data:    `designData = [{label: "甲", value: 4}]`,
		},
	}
	fixture, err := testkit.BuildMiniBook(t.TempDir(), "Design Briefs", specs)
	if err != nil {
		t.Fatalf("build design fixture: %v", err)
	}
	plan := testkit.ConfirmReadingPlan(fixture, func(string) string { return testkit.TierFull })
	if err := testkit.WriteReadingPlan(fixture.BookDir, plan); err != nil {
		t.Fatalf("confirm reading plan: %v", err)
	}
	// A flagship design brief may only declare claim ids its reviewed record
	// carries: a signature that names a claim no record proves cannot be read as
	// reviewed. CollectBook only parses the record, so a parseable claim set is
	// enough here.
	for _, chapter := range fixture.Chapters {
		record := review.Record{
			SchemaVersion: review.SchemaVersion,
			ChapterID:     chapter.Slug,
			Claims: []review.Claim{{
				ID: "c-alpha", Kind: review.KindReported, Meaning: review.Meaning{Subject: "经审阅的合成主张"},
			}},
		}
		if err := review.Save(chapter.DocPath, record); err != nil {
			t.Fatalf("write fixture review record: %v", err)
		}
	}
	return fixture
}

func briefFor(genre, spine, signature, note string) Brief {
	return Brief{
		SchemaVersion:   SchemaVersion,
		ReaderQuestions: []string{"What does the record actually establish?"},
		Genre:           genre,
		Spine:           Spine{Summary: spine},
		Signature:       Signature{Kind: signature, Description: note, BoundClaimIDs: []string{"c-alpha"}},
		Rhythm:          Rhythm{Summary: "slow evidence, fast turn, explicit qualification"},
		ArtDirection:    &ArtDirection{Accent: "#7d5f4c"},
		Avoid:           []string{"pill-tagged bullet list"},
	}
}

func TestCollectBookReportsTwinSpineAndSkeletonCollisions(t *testing.T) {
	fixture := flagshipPair(t, true)
	for _, chapter := range fixture.Chapters {
		writeBrief(t, chapter.DocPath, briefFor(GenreDataBrief,
			"stalled promise → policy failure → who pays",
			"plot", "one dominant chart"))
	}
	context, err := CollectBook(fixture.BookDir)
	if err != nil {
		t.Fatalf("collect book: %v", err)
	}
	if context.Status != StatusCollisions {
		t.Fatalf("status = %q, want collisions (%v)", context.Status, context.Issues)
	}
	kinds := map[string]bool{}
	for _, collision := range context.Collisions {
		if collision.Code != "SKELETON_COLLISION" {
			t.Fatalf("unexpected collision code %q", collision.Code)
		}
		kinds[collision.Kind] = true
		if len(collision.Chapters) != 2 || collision.Prompt == "" || collision.Message == "" {
			t.Fatalf("collision is not actionable: %#v", collision)
		}
	}
	if !kinds["spine"] || !kinds["skeleton"] {
		t.Fatalf("expected spine and skeleton collisions, got %v", kinds)
	}
	for _, chapter := range context.Chapters {
		if !chapter.Flagship || chapter.Tier != "flagship" || !chapter.HasBrief {
			t.Fatalf("chapter routing not resolved: %#v", chapter)
		}
		if chapter.Theme == nil || chapter.Theme.Accent != "#7d5f4c" {
			t.Fatalf("theme tokens not resolved: %#v", chapter.Theme)
		}
		if chapter.SkeletonFingerprint == "" || chapter.SpineFingerprint == "" {
			t.Fatalf("fingerprints missing: %#v", chapter)
		}
	}
}

func TestCollectBookKeepsDistinctBriefsClean(t *testing.T) {
	fixture := flagshipPair(t, false)
	genres := []string{GenreDataBrief, GenreFieldReport}
	spines := []string{"one dataset, one question", "a place, an observation, a limit"}
	signatures := []string{"plot", "comparison_table"}
	for i, chapter := range fixture.Chapters {
		writeBrief(t, chapter.DocPath, briefFor(genres[i], spines[i], signatures[i], "distinct signature"))
	}
	context, err := CollectBook(fixture.BookDir)
	if err != nil {
		t.Fatalf("collect book: %v", err)
	}
	if context.Status != StatusOK || len(context.Collisions) != 0 {
		t.Fatalf("distinct briefs collided: status=%s collisions=%v", context.Status, context.Collisions)
	}
}

func TestCollectBookRejectsSignatureBoundToUnknownClaim(t *testing.T) {
	fixture := flagshipPair(t, true)
	alpha := fixture.Chapters[0]
	writeBrief(t, alpha.DocPath, briefFor(GenreDataBrief, "a spine", "plot", "signature"))
	record := review.Record{
		SchemaVersion: review.SchemaVersion,
		ChapterID:     "alpha",
		Claims: []review.Claim{{
			ID: "c1", Kind: review.KindReported,
			Meaning: review.Meaning{Subject: "synthetic"},
		}},
	}
	if err := review.Save(alpha.DocPath, record); err != nil {
		t.Fatalf("write review record: %v", err)
	}
	brief := briefFor(GenreDataBrief, "a spine", "plot", "signature")
	brief.Signature.BoundClaimIDs = []string{"c9"}
	writeBrief(t, alpha.DocPath, brief)
	context, err := CollectBook(fixture.BookDir)
	if err != nil {
		t.Fatalf("collect book: %v", err)
	}
	if context.Status != StatusInvalid {
		t.Fatalf("status = %q, want invalid", context.Status)
	}
	found := false
	for _, issue := range context.Issues {
		if issue.Code == "SIGNATURE_UNBOUND_CLAIM" && issue.Chapter == "c01" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing SIGNATURE_UNBOUND_CLAIM, got %v", issueStrings(context.Issues))
	}
}

func TestCollectBookReadsBriefThroughRootAndReportsUnsafePath(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "book"), 0o755); err != nil {
		t.Fatal(err)
	}
	bookJSON := `{"title":"Unsafe","chapters":[{"index":1,"stableId":"x","slug":"x","title":"X","docPath":"../escape.md","role":"article"}]}`
	if err := os.WriteFile(filepath.Join(dir, "book", "book.json"), []byte(bookJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	context, err := CollectBook(filepath.Join(dir, "book"))
	if err != nil {
		t.Fatalf("collect book: %v", err)
	}
	if context.Status != StatusInvalid {
		t.Fatalf("unsafe chapter path was accepted: %#v", context)
	}
	if !strings.Contains(issueStrings(context.Issues), "INVALID_BOOK_CHAPTER") {
		t.Fatalf("unexpected issues: %v", issueStrings(context.Issues))
	}
}

func issueStrings(issues []*Issue) string {
	parts := make([]string, 0, len(issues))
	for _, issue := range issues {
		parts = append(parts, issue.Code)
	}
	return strings.Join(parts, ",")
}
