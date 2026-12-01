package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"deepread/internal/bundle"
)

const cliCitationDoc = `# Report

## Alpha

Alpha evidence.

## Beta

Beta evidence.
`

func writeCLICitationFixture(t *testing.T) (string, []bundle.Block) {
	t.Helper()
	doc := filepath.Join(t.TempDir(), "article.md")
	if err := os.WriteFile(doc, []byte(cliCitationDoc), 0o644); err != nil {
		t.Fatal(err)
	}
	return doc, bundle.ExtractBlocks([]byte(cliCitationDoc), bundle.Manifest{})
}

func TestCLIRejectsInvalidCitationGraphWithLocatableExitThree(t *testing.T) {
	for _, tc := range []struct {
		name string
		cite func(blocks []bundle.Block) string
		code string
		path string
	}{
		{name: "statement", cite: func(b []bundle.Block) string { return "gone:s1=" + b[2].ID }, code: "CITATION_STATEMENT_NOT_FOUND", path: "/citations/gone"},
		{name: "source", cite: func(b []bundle.Block) string { return "m:s2=" + b[2].ID }, code: "CITATION_SOURCE_MISMATCH", path: "/citations/m/s2"},
		{name: "block", cite: func(b []bundle.Block) string { return "m:s1=b00000000" }, code: "CITATION_BLOCK_NOT_FOUND", path: "/citations/m/s1/0"},
		{name: "section", cite: func(b []bundle.Block) string { return "m:s1=" + b[4].ID }, code: "CITATION_BLOCK_SECTION_MISMATCH", path: "/citations/m/s1/0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc, blocks := writeCLICitationFixture(t)
			statements := `root = Col([m])` + "\n" + `m = Source(["s1"], [Chart("bar", [{x: "A", y: 1}], "x", ["y"])])`
			_, stderr, code := runCLI(t, statements, "write", doc, "--statements", "-", "--source", "s1=Alpha#1", "--cite", tc.cite(blocks))
			if code != 3 {
				t.Fatalf("exit=%d stderr=%s", code, stderr)
			}
			envelope := decode[errorEnvelope](t, stderr)
			if envelope.Error.Code != tc.code || envelope.Error.Path != tc.path || envelope.Error.Message == "" {
				t.Fatalf("unlocatable citation error: %#v", envelope.Error)
			}
			if _, err := os.Stat(bundle.ViewPath(doc)); !os.IsNotExist(err) {
				t.Fatalf("rejected write committed a view: %v", err)
			}
		})
	}
}

func TestCLIExportRevalidatesManuallyStaleCitations(t *testing.T) {
	doc, blocks := writeCLICitationFixture(t)
	statements := `root = Col([m])` + "\n" + `m = Source(["s1"], [Chart("bar", [{x: "A", y: 1}], "x", ["y"])])`
	mustRun(t, statements, "write", doc, "--statements", "-", "--source", "s1=Alpha#1", "--cite", "m:s1="+blocks[2].ID)
	if err := bundle.SaveCitations(doc, bundle.CitationMap{"m": {"s1": {blocks[4].ID}}}); err != nil {
		t.Fatal(err)
	}
	_, stderr, code := runCLI(t, "", "export", doc, "-o", filepath.Join(t.TempDir(), "out.html"), "--no-js")
	if code != 3 || !strings.Contains(stderr, "CITATION_BLOCK_SECTION_MISMATCH") {
		t.Fatalf("export accepted cross-section citation: exit=%d stderr=%s", code, stderr)
	}
}

func TestCLITranslationLanguagePurityAndOriginalBytes(t *testing.T) {
	doc, blocks := writeCLICitationFixture(t)
	before := readFile(t, doc)
	entry := func(text string) string {
		return `[{"id":"` + blocks[2].ID + `","sourceHash":"` + blocks[2].SourceHash + `","text":"` + text + `"}]`
	}
	_, stderr, code := runCLI(t, entry("欧美对华电动车与黑 mass 的出口限制"), "translate", doc, "--lang", "zh-CN", "--input", "-")
	if code != 3 || !strings.Contains(stderr, "HALF_TRANSLATED") {
		t.Fatalf("half translation was not rejected: exit=%d stderr=%s", code, stderr)
	}
	if after := readFile(t, doc); after != before {
		t.Fatal("rejected translation mutated original prose")
	}
	mustRun(t, entry("黑粉（black mass）限制涉及 WHO、AI、GDP、USD、DNA、COVID-19 与 Evo 2。"), "translate", doc, "--lang", "zh-CN", "--input", "-")
	if after := readFile(t, doc); after != before {
		t.Fatal("accepted translation mutated original prose")
	}
}
