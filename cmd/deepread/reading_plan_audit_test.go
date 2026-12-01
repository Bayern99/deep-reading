package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"deepread/internal/bundle"
	"deepread/internal/export"
	"deepread/internal/ingest"
)

func TestCLIScopeSelectionAndDraftOverridePrecedence(t *testing.T) {
	dir := writeCLIPlanBook(t)
	bookPath := filepath.Join(dir, "book.json")
	var metadata ingest.Result
	raw, err := os.ReadFile(bookPath)
	if err != nil || json.Unmarshal(raw, &metadata) != nil {
		t.Fatalf("read fixture metadata: %v", err)
	}
	for i := 0; i < 3; i++ {
		metadata.Chapters[i].Section = "Business"
		metadata.Chapters[i].SectionPath = []string{"Business"}
	}
	raw, err = json.Marshal(metadata)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bookPath, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "book.html")

	result := decode[export.ExportResult](t, mustRun(t, "", "export", "--book", dir, "--scope", "Business", "-o", out))
	if result.ChapterCount != 3 {
		t.Fatalf("--scope Business exported %d chapters, want 3", result.ChapterCount)
	}
	stdout, stderr, code := runCLI(t, "", "export", "--book", dir, "--scope", "NonExistentTopic", "-o", out)
	if code != 3 || stdout != "" || decode[errorEnvelope](t, stderr).Error.Code != "CHAPTER_SELECTION_EMPTY" {
		t.Fatalf("nonexistent scope code=%d stdout=%q stderr=%s", code, stdout, stderr)
	}

	proposal := decode[bundle.ReadingPlan](t, mustRun(t, "", "plan", dir, "--init", "--exclude", "1"))
	if proposal.ConfirmedByUser {
		t.Fatal("draft unexpectedly confirmed")
	}
	result = decode[export.ExportResult](t, mustRun(t, "", "export", "--book", dir, "--chapters", "1", "-o", out))
	if result.ChapterCount != 1 || result.Chapters[0].StableID != "c1" {
		t.Fatalf("explicit --chapters did not override draft exclusion: %#v", result)
	}
	result = decode[export.ExportResult](t, mustRun(t, "", "export", "--book", dir, "--scope", "Business", "-o", out))
	if result.ChapterCount != 3 {
		t.Fatalf("explicit --scope did not override draft exclusion: %#v", result)
	}
	result = decode[export.ExportResult](t, mustRun(t, "", "export", "--book", dir, "--all-chapters", "-o", out))
	if result.ChapterCount != 6 {
		t.Fatalf("explicit --all-chapters did not override draft tiers: %#v", result)
	}
}

func TestCLIMutationsClearConfirmation(t *testing.T) {
	dir := writeCLIPlanBook(t)
	mustRun(t, "", "plan", dir, "--init")
	confirmed := decode[bundle.ReadingPlan](t, mustRun(t, "", "plan", dir, "--confirm", "--note", "reviewed"))
	if !confirmed.ConfirmedByUser || confirmed.ConfirmedNote == "" {
		t.Fatalf("confirmation fixture = %#v", confirmed)
	}
	changed := decode[bundle.ReadingPlan](t, mustRun(t, "", "plan", dir, "--scope", "changed scope"))
	if changed.ConfirmedByUser || changed.ConfirmedNote != "" {
		t.Fatalf("CLI scope mutation retained confirmation: %#v", changed)
	}
	mustRun(t, "", "plan", dir, "--confirm", "--note", "reviewed again")
	changed = decode[bundle.ReadingPlan](t, mustRun(t, "", "plan", dir, "--flagship", "2"))
	if changed.ConfirmedByUser || changed.ConfirmedNote != "" || changed.Chapters["c2"].Tier != bundle.TierFlagship {
		t.Fatalf("CLI tier mutation retained confirmation: %#v", changed)
	}
}
