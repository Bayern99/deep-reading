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
	"deepread/internal/view"
)

type tieredBookChapter struct {
	Index    int    `json:"index"`
	StableID string `json:"stableId"`
	Slug     string `json:"slug"`
	Title    string `json:"title"`
	Role     string `json:"role"`
	DocPath  string `json:"docPath"`
}

func writeTieredBookFixture(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	definitions := []tieredBookChapter{
		{Index: 1, StableID: "divider", Slug: "business", Title: "Business", Role: "section_divider"},
		{Index: 2, StableID: "flagship", Slug: "flagship-story", Title: "Flagship story", Role: "article"},
		{Index: 3, StableID: "standard", Slug: "standard-story", Title: "Standard story", Role: "article"},
		{Index: 4, StableID: "readonly", Slug: "straight-report", Title: "Straight report", Role: "article"},
		{Index: 5, StableID: "excluded", Slug: "excluded-story", Title: "Excluded story", Role: "article"},
		{Index: 6, StableID: "promo", Slug: "app-promotion", Title: "App promotion", Role: "promo"},
		{Index: 7, StableID: "extra1", Slug: "extra-one", Title: "Extra one", Role: "article"},
		{Index: 8, StableID: "extra2", Slug: "extra-two", Title: "Extra two", Role: "article"},
	}
	for i := range definitions {
		chapter := &definitions[i]
		rel := fmt.Sprintf("chapters/%02d-%s/chapter.md", chapter.Index, chapter.Slug)
		chapter.DocPath = rel
		doc := filepath.Join(dir, filepath.FromSlash(rel))
		raw := "# " + chapter.Title + "\n\n## Section\n\nComplete source prose for " + chapter.Title + " remains available to readers.\n"
		if chapter.Role == "section_divider" {
			raw = "# " + chapter.Title + "\n"
		}
		if err := bundle.WriteFileAtomic(doc, []byte(raw), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	version := ingest.CurrentCleanRulesVersion
	metadata := struct {
		Title             string              `json:"title"`
		CleanRulesVersion *int                `json:"cleanRulesVersion,omitempty"`
		Chapters          []tieredBookChapter `json:"chapters"`
	}{Title: "Tiered periodical", CleanRulesVersion: &version, Chapters: definitions}
	raw, err := json.Marshal(metadata)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "book.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	flagshipDoc := filepath.Join(dir, filepath.FromSlash(definitions[1].DocPath))
	if _, err := view.Write(flagshipDoc, view.WriteOptions{
		StatementsText: "root = Col([mod])\nmod = Source([\"s1\"], [Quote(\"A documented quotation.\", \"Section\")])",
		Sources:        map[string]view.SourceRef{"s1": {Heading: "Section", Occurrence: 1}},
	}); err != nil {
		t.Fatal(err)
	}
	return dir, filepath.Join(t.TempDir(), "reader.html")
}

func confirmTieredPlan(t *testing.T, dir string, confirmed bool) {
	t.Helper()
	_, err := bundle.ConfigureReadingPlan(dir, bundle.ReadingPlanOptions{
		Init:    true,
		Confirm: confirmed,
		Scope:   "confirmed editorial selection",
		Assignments: map[string][]string{
			bundle.TierFlagship: {"flagship"},
			bundle.TierStandard: {"standard", "extra1", "extra2"},
			bundle.TierReadOnly: {"readonly"},
			bundle.TierExclude:  {"excluded"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestExportBookRequiresConfirmationAndRoutesTiers(t *testing.T) {
	dir, out := writeTieredBookFixture(t)
	if _, err := ExportBook(dir, nil, out, ExportOptions{}); !errors.Is(err, ErrReadingPlanRequired) {
		t.Fatalf("unplanned export error = %v", err)
	}
	confirmTieredPlan(t, dir, false)
	if _, err := ExportBook(dir, nil, out, ExportOptions{}); !errors.Is(err, ErrReadingPlanRequired) {
		t.Fatalf("unconfirmed plan error = %v", err)
	}
	confirmTieredPlan(t, dir, true)
	result, err := ExportBook(dir, nil, out, ExportOptions{})
	if err != nil {
		t.Fatalf("confirmed export: %v", err)
	}
	if result.ChapterCount != 5 || result.Face != "dual" {
		t.Fatalf("routed export result = %#v", result)
	}
	tiers := map[string]string{}
	for _, chapter := range result.Chapters {
		tiers[chapter.StableID] = chapter.Tier
	}
	if tiers["flagship"] != bundle.TierFlagship || tiers["standard"] != bundle.TierStandard || tiers["readonly"] != bundle.TierReadOnly {
		t.Fatalf("tier metadata = %#v", result.Chapters)
	}
	if _, exists := tiers["promo"]; exists {
		t.Fatal("promo entered export metadata")
	}
	if _, exists := tiers["excluded"]; exists {
		t.Fatal("excluded chapter entered export metadata")
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	html := string(data)
	for _, unwanted := range []string{"App promotion</h1>", "Excluded story</h1>", `data-role="section_divider"`} {
		if strings.Contains(html, unwanted) {
			t.Fatalf("omitted chapter leaked into main reading flow: %q", unwanted)
		}
	}
	for _, wanted := range []string{`data-section="Business"`, `<h2>Business</h2>`, `data-tier="flagship"`, `data-tier="standard"`, `data-tier="read_only"`, `.dr-chapter[data-tier="read_only"] [data-face-panel="read"]`, "Complete source prose for Straight report remains available to readers."} {
		if !strings.Contains(html, wanted) {
			t.Fatalf("routed HTML missing %q", wanted)
		}
	}
	readStart := strings.Index(html, `<article class="dr-chapter" id="c03" data-chapter="c03"`)
	if readStart < 0 {
		t.Fatal("read_only article missing")
	}
	readOpenEnd := strings.Index(html[readStart:], ">")
	if readOpenEnd < 0 {
		t.Fatal("read_only article start tag is not closed")
	}
	readOpen := html[readStart : readStart+readOpenEnd]
	if !strings.Contains(readOpen, `data-role="article"`) || !strings.Contains(readOpen, `data-tier="read_only"`) || !strings.Contains(readOpen, `data-has-genui="false"`) {
		t.Fatalf("read_only article metadata is incomplete: %s", readOpen)
	}
	readEndRelative := strings.Index(html[readStart:], "</article>")
	if readEndRelative < 0 {
		t.Fatal("read_only article not closed")
	}
	readArticle := html[readStart : readStart+readEndRelative]
	if strings.Contains(readArticle, "dr-face-genui") || !strings.Contains(readArticle, "dr-face-read") {
		t.Fatalf("read_only rendered an empty GenUI face: %s", readArticle)
	}
}

func TestExportBookExplicitScopeAndStaleCleanGate(t *testing.T) {
	dir, out := writeTieredBookFixture(t)
	result, err := ExportBook(dir, []string{"flagship-story"}, out, ExportOptions{})
	if err != nil || result.ChapterCount != 1 {
		t.Fatalf("explicit chapters override = %#v, %v", result, err)
	}
	if _, err := ExportBook(dir, nil, out, ExportOptions{AllChapters: true}); err != nil {
		t.Fatalf("all-chapters override: %v", err)
	}
	bookPath := filepath.Join(dir, "book.json")
	var metadata map[string]any
	raw, err := os.ReadFile(bookPath)
	if err != nil || json.Unmarshal(raw, &metadata) != nil {
		t.Fatal(err)
	}
	metadata["cleanRulesVersion"] = 0
	raw, _ = json.Marshal(metadata)
	if err := os.WriteFile(bookPath, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ExportBook(dir, []string{"flagship-story"}, out, ExportOptions{}); !errors.Is(err, ErrStaleCleanRules) {
		t.Fatalf("stale clean error = %v", err)
	}
	if _, err := ExportBook(dir, []string{"flagship-story"}, out, ExportOptions{AllowStaleClean: true}); err != nil {
		t.Fatalf("explicit stale-clean preview: %v", err)
	}
}

func TestExportBookRejectsLargeUnversionedLegacyBundle(t *testing.T) {
	dir, out := writeTieredBookFixture(t)
	bookPath := filepath.Join(dir, "book.json")
	var metadata map[string]any
	raw, _ := os.ReadFile(bookPath)
	if err := json.Unmarshal(raw, &metadata); err != nil {
		t.Fatal(err)
	}
	delete(metadata, "cleanRulesVersion")
	raw, _ = json.Marshal(metadata)
	if err := os.WriteFile(bookPath, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ExportBook(dir, []string{"flagship-story"}, out, ExportOptions{}); !errors.Is(err, ErrStaleCleanRules) {
		t.Fatalf("large unversioned legacy error = %v", err)
	}
}
