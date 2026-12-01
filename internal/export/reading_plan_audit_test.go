package export

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"deepread/internal/bundle"
	"deepread/internal/ingest"
)

func setFixtureSection(t *testing.T, dir, stableID, section string) {
	t.Helper()
	bookPath := filepath.Join(dir, "book.json")
	var metadata map[string]any
	raw, err := os.ReadFile(bookPath)
	if err != nil || json.Unmarshal(raw, &metadata) != nil {
		t.Fatalf("read book metadata: %v", err)
	}
	for _, rawChapter := range metadata["chapters"].([]any) {
		chapter := rawChapter.(map[string]any)
		if chapter["stableId"] == stableID {
			chapter["section"] = section
			chapter["sectionPath"] = []string{section}
		}
	}
	raw, err = json.Marshal(metadata)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bookPath, raw, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestExportBookScopeAndUnconfirmedDraftPrecedence(t *testing.T) {
	dir, out := writeTieredBookFixture(t)
	setFixtureSection(t, dir, "flagship", "Business")
	setFixtureSection(t, dir, "standard", "Business")
	confirmTieredPlan(t, dir, false)
	if _, err := bundle.ConfigureReadingPlan(dir, bundle.ReadingPlanOptions{Assignments: map[string][]string{bundle.TierExclude: {"flagship"}}}); err != nil {
		t.Fatal(err)
	}

	result, err := ExportBook(dir, nil, out, ExportOptions{Scope: "Business"})
	if err != nil || result.ChapterCount != 2 {
		t.Fatalf("Business scope with draft = %#v, %v", result, err)
	}
	for _, chapter := range result.Chapters {
		if chapter.StableID != "flagship" && chapter.StableID != "standard" {
			t.Errorf("out-of-scope chapter exported: %#v", chapter)
		}
	}
	if _, err := ExportBook(dir, nil, out, ExportOptions{Scope: "NonExistentTopic"}); !errors.Is(err, ErrChapterSelection) {
		t.Fatalf("nonexistent scope error = %v", err)
	}
	result, err = ExportBook(dir, []string{"excluded"}, out, ExportOptions{})
	if err != nil || result.ChapterCount != 1 || result.Chapters[0].StableID != "excluded" {
		t.Fatalf("explicit chapter must override unconfirmed exclusion: %#v, %v", result, err)
	}
	result, err = ExportBook(dir, nil, out, ExportOptions{AllChapters: true})
	if err != nil || result.ChapterCount != 6 {
		t.Fatalf("all-chapters must override unconfirmed tiers: %#v, %v", result, err)
	}
}

func TestExportBookRejectsIncompleteConfirmedCoverage(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*bundle.ReadingPlan)
	}{
		{name: "empty", mutate: func(plan *bundle.ReadingPlan) { plan.Chapters = map[string]bundle.ReadingPlanChapter{} }},
		{name: "foreign", mutate: func(plan *bundle.ReadingPlan) {
			plan.Chapters = map[string]bundle.ReadingPlanChapter{"other-book-chapter": {Tier: bundle.TierStandard}}
		}},
		{name: "missing current chapter", mutate: func(plan *bundle.ReadingPlan) { delete(plan.Chapters, "extra2") }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir, out := writeTieredBookFixture(t)
			confirmTieredPlan(t, dir, true)
			raw, err := os.ReadFile(bundle.ReadingPlanPath(dir))
			if err != nil {
				t.Fatal(err)
			}
			var plan bundle.ReadingPlan
			if err := json.Unmarshal(raw, &plan); err != nil {
				t.Fatal(err)
			}
			tc.mutate(&plan)
			raw, err = json.Marshal(plan)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(bundle.ReadingPlanPath(dir), raw, 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := ExportBook(dir, nil, out, ExportOptions{}); !errors.Is(err, bundle.ErrInvalidReadingPlan) {
				t.Fatalf("invalid confirmed coverage error = %v", err)
			}
		})
	}
}

func TestExportBookStructuredRootChapterClosesTOCGroup(t *testing.T) {
	dir, out := writeTieredBookFixture(t)
	setFixtureSection(t, dir, "flagship", "Business")
	setFixtureSection(t, dir, "standard", "Business")
	confirmTieredPlan(t, dir, true)
	if _, err := ExportBook(dir, nil, out, ExportOptions{}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	html := string(raw)
	rootGroup := `</section><section class="dr-toc-group dr-toc-section" data-toc-group data-section=""><a href="#c03" data-chapter-link="c03" data-tier="read_only"`
	if !strings.Contains(html, rootGroup) {
		t.Fatalf("root-level chapter remained inside Business TOC group; missing %q", rootGroup)
	}
}

func TestBookMetadataAboveOneMiBReadableByPlanAndExport(t *testing.T) {
	dir := t.TempDir()
	metadata := ingest.Result{Kind: "epub", Title: "Large metadata book", IngestVersion: ingest.CurrentIngestVersion, CleanRulesVersion: ingest.CurrentCleanRulesVersion}
	for i := 1; i <= 240; i++ {
		id := fmt.Sprintf("c%03d", i)
		rel := fmt.Sprintf("chapters/%03d/chapter.md", i)
		if err := bundle.WriteFileAtomic(filepath.Join(dir, filepath.FromSlash(rel)), []byte("# "+id+"\n\nSubstantive chapter prose for export.\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		metadata.Chapters = append(metadata.Chapters, ingest.ChapterInfo{
			Index: i, StableID: id, Slug: id, Title: id, Role: ingest.RoleArticle,
			RoleReason: strings.Repeat("media inventory metadata ", 220), DocPath: rel,
		})
	}
	raw, err := json.MarshalIndent(metadata, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) <= 1<<20 {
		t.Fatalf("fixture book.json = %d bytes, want > 1 MiB", len(raw))
	}
	if int64(len(raw)) > bundle.MaxBookMetadataBytes {
		t.Fatalf("fixture exceeds shared max: %d", len(raw))
	}
	if err := os.WriteFile(filepath.Join(dir, "book.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := bundle.ConfigureReadingPlan(dir, bundle.ReadingPlanOptions{Init: true}); err != nil {
		t.Fatalf("plan rejected ingest-sized book.json: %v", err)
	}
	out := filepath.Join(t.TempDir(), "large.html")
	result, err := ExportBook(dir, []string{"1"}, out, ExportOptions{})
	if err != nil || result.ChapterCount != 1 {
		t.Fatalf("export rejected ingest-sized book.json: %#v, %v", result, err)
	}
}
