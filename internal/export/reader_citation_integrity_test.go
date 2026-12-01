package export

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"deepread/internal/bundle"
	"deepread/internal/view"
)

func TestASTAnchorsMultiParagraphPreviewsAndLanguagePurity(t *testing.T) {
	dir := t.TempDir()
	doc := filepath.Join(dir, "article.md")
	raw := "# Report\n\n## §1 · 合成小节\n\nFirst evidence paragraph.\n\nSecond evidence paragraph.\n\nThird evidence paragraph.\n\n- First list item\n- Second list item\n\n> Quoted evidence\n\n| Name | Value |\n| --- | ---: |\n| Alpha | 2 |\n\n![Synthetic chart](assets/pixel.png)\n"
	if err := os.WriteFile(doc, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	writeImageFixture(t, doc, "assets/pixel.png", testPixelPNG(t))
	manifest := bundle.Manifest{
		BundleID: "AA", Profile: bundle.ProfileCanvas,
		Reader: &bundle.ReaderConfig{SourceLang: "en", TargetLang: "zh-CN", Mode: bundle.ReadModeTranslated},
		SyntheticSections: []bundle.SyntheticSection{{
			Heading: "§1 · 合成小节", Occurrence: 1, TranslatedHeading: "§1 · 合成小节",
			Generated: true, Language: "zh-CN", SourceLang: "en", TargetLang: "zh-CN",
		}},
	}
	if err := bundle.SaveManifest(doc, manifest); err != nil {
		t.Fatal(err)
	}
	blocks := bundle.ExtractBlocks([]byte(raw), manifest)
	entries := make([]bundle.TranslationEntry, 0, len(blocks))
	for i, block := range blocks {
		entries = append(entries, bundle.TranslationEntry{ID: block.ID, SourceHash: block.SourceHash, Text: fmt.Sprintf("合成译文 %d。", i+1)})
	}
	if _, err := bundle.ApplyTranslations(doc, "zh-CN", entries); err != nil {
		t.Fatal(err)
	}
	writeExportView(t, doc, "root = Col([m])\nm = Source([\"s1\"], [Chart(\"bar\", [{x: \"甲\", y: 1}], \"x\", [\"y\"])])", map[string]view.SourceRef{"s1": {Heading: "§1 · 合成小节", Occurrence: 1}})
	cited := []string{blocks[1].ID, blocks[2].ID, blocks[3].ID}
	if err := bundle.SaveCitations(doc, bundle.CitationMap{"m": {"s1": cited}}); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(doc)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "reader.html")
	if _, err := Export(doc, out, ExportOptions{Mode: bundle.ReadModeTranslated}); err != nil {
		t.Fatal(err)
	}
	rendered := readReaderOutput(t, out)
	if err := validateUniqueDOMIDs(rendered); err != nil {
		t.Fatal(err)
	}
	if err := validateCitationTargets(rendered); err != nil {
		t.Fatal(err)
	}
	for _, block := range blocks {
		if got := strings.Count(rendered, `data-block-id="`+block.ID+`"`); got != 2 {
			t.Errorf("%s %s logical anchor count=%d, want translated+original", block.Kind, block.ID, got)
		}
		if got := strings.Count(rendered, `id="c01-`+block.ID+`"`); got != 1 {
			t.Errorf("%s translated physical ID count=%d", block.ID, got)
		}
		if got := strings.Count(rendered, `id="c01-orig-`+block.ID+`"`); got != 1 {
			t.Errorf("%s original physical ID count=%d", block.ID, got)
		}
	}
	for i, id := range cited {
		if !strings.Contains(rendered, `data-jump-target="#c01-`+id+`" data-jump-block="`+id+`"`) {
			t.Errorf("cited paragraph %d has no logical jump", i+1)
		}
		if !strings.Contains(rendered, fmt.Sprintf("合成译文 %d。", i+2)) {
			t.Errorf("localized preview for paragraph %d is missing", i+1)
		}
	}
	originalAt := strings.Index(rendered, `<div class="dr-orig" lang="en">`)
	if originalAt < 0 || strings.Contains(rendered[originalAt:], "合成小节") {
		t.Fatal("target-language synthetic heading leaked into original branch")
	}
	if !strings.Contains(rendered[originalAt:], "dr-synthetic-placeholder") {
		t.Fatal("original synthetic heading lost its logical positioning anchor")
	}
	after, err := os.ReadFile(doc)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatal("export changed immutable original prose")
	}

	originalOut := filepath.Join(dir, "original.html")
	if _, err := Export(doc, originalOut, ExportOptions{Mode: bundle.ReadModeOriginal, NoJS: true}); err != nil {
		t.Fatal(err)
	}
	original := readReaderOutput(t, originalOut)
	if strings.Contains(original, "合成小节") || !strings.Contains(original, "dr-synthetic-placeholder") {
		t.Fatal("original-only export did not hide target-only heading while retaining its anchor")
	}
	if dead := staticDeadLinks(original); len(dead) != 0 {
		t.Fatalf("original no-js export has dead citation links: %v", dead)
	}
}
