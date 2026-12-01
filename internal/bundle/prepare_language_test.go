package bundle

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPrepareRecordsSyntheticLanguageOwnership(t *testing.T) {
	doc := filepath.Join(t.TempDir(), "article.md")
	raw := "# Report\n\nOriginal prose.\n"
	if err := os.WriteFile(doc, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	manifest := Manifest{BundleID: "AA", Reader: &ReaderConfig{SourceLang: "en", TargetLang: "zh-CN", Mode: ReadModeTranslated}}
	if err := SaveManifest(doc, manifest); err != nil {
		t.Fatal(err)
	}
	result, err := Prepare(doc, []BreakSpec{{BeforeLine: 3, Title: "合成小节"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.SyntheticSections) != 1 {
		t.Fatalf("synthetic metadata=%#v", result.SyntheticSections)
	}
	section := result.SyntheticSections[0]
	if !section.Generated || section.Language != "zh-CN" || section.SourceLang != "en" || section.TargetLang != "zh-CN" {
		t.Fatalf("generated/language ownership missing: %#v", section)
	}
	after, err := os.ReadFile(doc)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != "# Report\n\n## §1 · 合成小节\n\nOriginal prose.\n" {
		t.Fatalf("prepare changed bytes beyond the synthetic heading: %q", after)
	}
}
