package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"deepread/internal/bundle"
	"deepread/internal/export"
	"deepread/internal/ingest"
)

func writeCLIPlanBook(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	result := ingest.Result{Kind: "epub", Title: "CLI periodical", CleanRulesVersion: ingest.CurrentCleanRulesVersion, IngestVersion: ingest.CurrentIngestVersion}
	for i := 1; i <= 6; i++ {
		slug := fmt.Sprintf("story-%d", i)
		rel := fmt.Sprintf("chapters/%02d-%s/chapter.md", i, slug)
		doc := filepath.Join(dir, filepath.FromSlash(rel))
		raw := fmt.Sprintf("# Story %d\n\nA complete synthetic report with enough original prose for direct reading.\n", i)
		if err := bundle.WriteFileAtomic(doc, []byte(raw), 0o644); err != nil {
			t.Fatal(err)
		}
		result.Chapters = append(result.Chapters, ingest.ChapterInfo{Index: i, StableID: fmt.Sprintf("c%d", i), Slug: slug, Title: fmt.Sprintf("Story %d", i), Role: ingest.RoleArticle, WordCount: 12, DocPath: rel})
	}
	raw, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "book.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestCLIReadingPlanAndBookGates(t *testing.T) {
	dir := writeCLIPlanBook(t)
	out := filepath.Join(t.TempDir(), "book.html")

	stdout, stderr, code := runCLI(t, "", "export", "--book", dir, "-o", out)
	if code != 3 || stdout != "" {
		t.Fatalf("unplanned export code=%d stdout=%q stderr=%s", code, stdout, stderr)
	}
	body := decode[errorEnvelope](t, stderr)
	if body.Error.Code != "READING_PLAN_REQUIRED" || !strings.Contains(body.Error.Hint, "deepread plan") {
		t.Fatalf("reading plan error = %#v", body.Error)
	}

	// An explicit all-chapters scope is an intentional override.
	if got := decode[export.ExportResult](t, mustRun(t, "", "export", "--book", dir, "--all-chapters", "-o", out)); got.ChapterCount != 6 {
		t.Fatalf("all-chapters override = %#v", got)
	}

	proposal := decode[bundle.ReadingPlan](t, mustRun(t, "", "plan", dir, "--init", "--flagship", "1", "--standard", "2-4", "--read-only", "5", "--exclude", "6"))
	if proposal.ConfirmedByUser || proposal.Chapters["c1"].Tier != bundle.TierFlagship || proposal.Chapters["c5"].Tier != bundle.TierReadOnly || proposal.Chapters["c6"].Tier != bundle.TierExclude {
		t.Fatalf("CLI proposal = %#v", proposal)
	}
	_, stderr, code = runCLI(t, "", "export", "--book", dir, "-o", out)
	if code != 3 || decode[errorEnvelope](t, stderr).Error.Code != "READING_PLAN_REQUIRED" {
		t.Fatalf("unconfirmed plan export code=%d stderr=%s", code, stderr)
	}
	confirmed := decode[bundle.ReadingPlan](t, mustRun(t, "", "plan", dir, "--confirm", "--scope", "five selected stories", "--note", "Approved by the user"))
	if !confirmed.ConfirmedByUser || confirmed.Scope != "five selected stories" || confirmed.ConfirmedNote == "" {
		t.Fatalf("CLI confirmation = %#v", confirmed)
	}
	shown := decode[bundle.ReadingPlan](t, mustRun(t, "", "plan", dir, "--show"))
	if !shown.ConfirmedByUser || shown.Chapters["c1"].Tier != bundle.TierFlagship {
		t.Fatalf("CLI show = %#v", shown)
	}
	exported := decode[export.ExportResult](t, mustRun(t, "", "export", "--book", dir, "-o", out))
	if exported.ChapterCount != 5 {
		t.Fatalf("confirmed CLI export = %#v", exported)
	}
	html := readFile(t, out)
	if strings.Contains(html, "Story 6</h1>") || !strings.Contains(html, `data-tier="read_only"`) {
		t.Fatalf("CLI tier routing missing from HTML")
	}

	bookPath := filepath.Join(dir, "book.json")
	var metadata map[string]any
	if err := json.Unmarshal([]byte(readFile(t, bookPath)), &metadata); err != nil {
		t.Fatal(err)
	}
	metadata["cleanRulesVersion"] = 0
	raw, _ := json.Marshal(metadata)
	if err := os.WriteFile(bookPath, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	stdout, stderr, code = runCLI(t, "", "export", "--book", dir, "--all-chapters", "-o", out)
	if code != 3 || stdout != "" || decode[errorEnvelope](t, stderr).Error.Code != "STALE_CLEAN_RULES" {
		t.Fatalf("stale clean CLI code=%d stdout=%q stderr=%s", code, stdout, stderr)
	}
	if !strings.Contains(decode[errorEnvelope](t, stderr).Error.Hint, "Re-ingest") {
		t.Fatalf("stale clean hint is not actionable: %s", stderr)
	}
	mustRun(t, "", "export", "--book", dir, "--all-chapters", "--allow-stale-clean", "-o", out)
}
