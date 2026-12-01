package export

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"

	"deepread/internal/bundle"
	"deepread/internal/view"
)

type readerBookFixture struct {
	bookDir string
	outPath string
	docs    []string
}

func writeReaderBookFixture(t *testing.T) readerBookFixture {
	t.Helper()
	return writeReaderBookFixtureWithLang(t, "zh-CN")
}

func writeReaderBookFixtureWithLang(t *testing.T, targetLang string) readerBookFixture {
	t.Helper()
	bookDir := filepath.Join(t.TempDir(), "reader-book")
	metadata := bookManifest{Title: "Reader Regression Book", Chapters: []bookChapterManifest{
		{Index: 1, Slug: "cover", Title: "Cover", DocPath: "chapters/01-cover/chapter.md", Section: "Front matter"},
		{Index: 2, Slug: "second", Title: "Second", DocPath: "chapters/02-second/chapter.md", SectionPath: "Analysis"},
		{Index: 3, Slug: "third", Title: "Third", DocPath: "chapters/03-third/chapter.md", SectionPath: "Analysis"},
	}}
	rawChapters := []string{
		"# Cover\n\nCover prose with a [standard link](https://example.com), [first lookup](https://example.org/search?id=), and [second lookup](https://example.org/search?id=).\n\n![Shared chart](assets/pixel.png)\n",
		"# Second\n\n## Topic\n\nSecond prose used as citation evidence.\n\nSecond paragraph of citation evidence.\n\nThird paragraph of citation evidence.\n",
		"# Third\n\n## Topic\n\nThird prose used as citation evidence.\n\n![Shared chart](assets/pixel.png)\n",
	}
	localizedTitles := []string{"封面", "第二章", "第三章"}
	translationPrefix := "中文："
	if targetLang == "fr" {
		localizedTitles = []string{"Couverture", "Deuxième", "Troisième"}
		translationPrefix = "FR : "
	}
	fixture := readerBookFixture{bookDir: bookDir, outPath: filepath.Join(filepath.Dir(bookDir), "reader.html"), docs: make([]string, 3)}
	for i, chapter := range metadata.Chapters {
		doc := filepath.Join(bookDir, filepath.FromSlash(chapter.DocPath))
		fixture.docs[i] = doc
		if err := os.MkdirAll(filepath.Dir(doc), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(doc, []byte(rawChapters[i]), 0o644); err != nil {
			t.Fatal(err)
		}
		manifest := bundle.Manifest{BundleID: fmt.Sprintf("R%d", i+1), Revision: 1, Profile: bundle.ProfileCanvas, Reader: &bundle.ReaderConfig{SourceLang: "en", TargetLang: targetLang, Mode: bundle.ReadModeTranslated}}
		if err := bundle.SaveManifest(doc, manifest); err != nil {
			t.Fatal(err)
		}
		if i != 1 {
			writeImageFixture(t, doc, "assets/pixel.png", testPixelPNG(t))
		}
		if i > 0 {
			statement := fmt.Sprintf("mod%d", i+1)
			var statements string
			if i == 1 {
				statements = "root = Col([" + statement + "])\n" + statement + " = Source([\"s1\"], [Title(\"Second canvas\"), Popover(Text(\"Second term\"), Text(\"Second detail\")), Chart(\"bar\", [{x: \"A\", y: 1}, {x: \"B\", y: 2}], \"x\", [\"y\"], \"number\", false, 220, {y: \"Value\"})])"
			} else {
				statements = "root = Col([" + statement + "])\n" + statement + " = Source([\"s1\"], [Title(\"Third canvas\"), Popover(Text(\"Third term\"), Text(\"Third detail\"))])"
			}
			writeExportView(t, doc, statements, map[string]view.SourceRef{"s1": {Heading: "Topic", Occurrence: 1}})
			var cited []string
			for _, block := range bundle.ExtractBlocks([]byte(rawChapters[i]), manifest) {
				if block.Kind == bundle.BlockKindParagraph {
					cited = append(cited, block.ID)
				}
			}
			if err := bundle.SaveCitations(doc, bundle.CitationMap{statement: {"s1": cited}}); err != nil {
				t.Fatal(err)
			}
		}
		blocks := bundle.ExtractBlocks([]byte(rawChapters[i]), manifest)
		entries := make([]bundle.TranslationEntry, 0, len(blocks))
		for _, block := range blocks {
			text := translationPrefix + block.Text
			if block.Kind == bundle.BlockKindHeading && block.HeadingLevel == 1 {
				text = localizedTitles[i]
			}
			entries = append(entries, bundle.TranslationEntry{ID: block.ID, SourceHash: block.SourceHash, Text: text})
		}
		if _, err := bundle.ApplyTranslations(doc, targetLang, entries); err != nil {
			t.Fatal(err)
		}
	}
	rawMetadata, err := json.Marshal(metadata)
	if err != nil {
		t.Fatal(err)
	}
	// Chapter two exercises the #30 array representation; chapter three keeps
	// the legacy string representation and must join the same TOC group.
	rawMetadata = []byte(strings.Replace(string(rawMetadata), `"sectionPath":"Analysis"`, `"sectionPath":["Analysis"]`, 1))
	if err := os.WriteFile(filepath.Join(bookDir, "book.json"), rawMetadata, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ExportBook(bookDir, nil, fixture.outPath, ExportOptions{}); err != nil {
		t.Fatalf("ExportBook regression fixture: %v", err)
	}
	return fixture
}

func readReaderOutput(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestReaderBookHTMLNavigationIDImageAndNoJSContracts(t *testing.T) {
	fixture := writeReaderBookFixture(t)
	rendered := readReaderOutput(t, fixture.outPath)

	if got := strings.Count(rendered, `<article class="dr-chapter"`); got != 3 {
		t.Fatalf("physical chapter count = %d, want 3", got)
	}
	htmlStart := strings.Index(rendered, "<html")
	htmlTag := rendered[htmlStart : strings.Index(rendered[htmlStart:], ">")+htmlStart+1]
	if strings.Contains(htmlTag, " data-chapter=") || !strings.Contains(htmlTag, `data-active-chapter="c01"`) {
		t.Fatalf("root chapter state is ambiguous: %s", htmlTag)
	}
	for _, want := range []string{
		`data-has-genui="false"`, `data-has-genui="true"`,
		`data-chapter-step="-1" data-chapter-target="" disabled aria-disabled="true"`,
		`data-chapter-step="1" data-chapter-target="" disabled aria-disabled="true"`,
		`下一章：第二章`, `上一章：第二章`,
		`data-toc-search`, `data-toc-group`, `>Front matter</h2>`, `>Analysis</h2>`,
		`<span class="dr-toc-index">01</span><span data-toc-title>封面</span>`,
		`<span class="dr-toc-index">02</span><span data-toc-title>第二章</span>`,
		`data-copy-status`, `data-language-status`, `dr-preview-text dr-translated`,
		`id="dr-image-lightbox"`, `data-dialog-close`, `@media print`, `print-color-adjust: exact`,
		`.dr-chart svg { min-width: 45rem; }`, `position-anchor: --dr-preview`,
	} {
		if !strings.Contains(rendered, want) {
			t.Errorf("reader output missing %q", want)
		}
	}
	if err := validateUniqueDOMIDs(rendered); err != nil {
		t.Fatalf("aggregated IDs are not unique: %v", err)
	}
	ids, err := activeDOMIDs(rendered)
	if err != nil {
		t.Fatal(err)
	}
	idCounts := map[string]int{}
	for _, id := range ids {
		idCounts[id]++
	}
	for _, prefix := range []string{"c02", "c03"} {
		if !regexp.MustCompile(prefix + `-popover-[0-9]+`).MatchString(rendered) {
			t.Errorf("chapter %s has no namespaced popover", prefix)
		}
	}
	for _, match := range regexp.MustCompile(`popovertarget="([^"]+)"`).FindAllStringSubmatch(rendered, -1) {
		if idCounts[match[1]] != 1 {
			t.Errorf("popover target %q resolves %d times", match[1], idCounts[match[1]])
		}
	}
	if strings.Contains(rendered, `class="dr-image dr-img-`) || strings.Contains(rendered, `background-image:url(`) {
		t.Fatal("multi-reference images were degraded into CSS backgrounds")
	}
	if got := strings.Count(rendered, `src="data:image/png;base64,`+testPixelPNGBase64+`"`); got != 1 {
		t.Fatalf("shared image payload copies = %d, want 1", got)
	}
	if got := strings.Count(rendered, ` data-img-hash=`); got != 4 {
		t.Fatalf("real shared image references = %d, want 4 across translated/original branches", got)
	}
	if got := strings.Count(rendered, "<script>"); got != 1 {
		t.Fatalf("script element count = %d, want 1", got)
	}
	sum := sha256.Sum256([]byte(runtimeJS))
	if !strings.Contains(rendered, "script-src 'sha256-"+base64.StdEncoding.EncodeToString(sum[:])+"'") {
		t.Fatal("CSP does not pin the exact constant runtime")
	}

	noJSPath := filepath.Join(filepath.Dir(fixture.outPath), "reader-nojs.html")
	if _, err := ExportBook(fixture.bookDir, nil, noJSPath, ExportOptions{NoJS: true}); err != nil {
		t.Fatalf("no-js export: %v", err)
	}
	noJS := readReaderOutput(t, noJSPath)
	if strings.Contains(strings.ToLower(noJS), "<script") || strings.Contains(noJS, "script-src") || strings.Contains(noJS, `id="dr-image-lightbox"`) {
		t.Fatal("no-js output contains script, script CSP, or JS-only lightbox")
	}
	for _, want := range []string{"Cover prose", "中文：Cover prose", `href="https://example.com"`, `src="data:image/png;base64,` + testPixelPNGBase64 + `"`, `class="dr-face dr-face-read"`, `class="dr-face dr-face-genui"`} {
		if !strings.Contains(noJS, want) {
			t.Errorf("no-js output lost %q", want)
		}
	}
	if strings.Contains(noJS, `<article class="dr-chapter" hidden`) {
		t.Fatal("no-js output hid a physical chapter")
	}
}

func workingNodeBinary() string {
	var candidates []string
	if configured := strings.TrimSpace(os.Getenv("DEEPREAD_NODE")); configured != "" {
		candidates = append(candidates, configured)
	}
	if path, err := exec.LookPath("node"); err == nil {
		candidates = append(candidates, path)
	}
	candidates = append(candidates, "/usr/local/bin/node", "/usr/bin/node")
	if home, err := os.UserHomeDir(); err == nil {
		for _, pattern := range []string{
			filepath.Join(home, ".local/share/fnm/node-versions/*/installation/bin/node"),
			filepath.Join(home, ".nvm/versions/node/*/bin/node"),
		} {
			matches, _ := filepath.Glob(pattern)
			sort.Sort(sort.Reverse(sort.StringSlice(matches)))
			candidates = append(candidates, matches...)
		}
	}
	seen := map[string]bool{}
	for _, candidate := range candidates {
		if candidate == "" || seen[candidate] {
			continue
		}
		seen[candidate] = true
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		output, err := exec.CommandContext(ctx, candidate, "--version").CombinedOutput()
		cancel()
		if err == nil && strings.HasPrefix(strings.TrimSpace(string(output)), "v") {
			return candidate
		}
	}
	return ""
}

func TestReaderRuntimeBrowserBehavior(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping real Chrome behavior test in short mode")
	}
	node := workingNodeBinary()
	if node == "" {
		t.Skip("No working Node.js is available for the CDP behavior harness; set DEEPREAD_NODE")
	}
	chrome := os.Getenv("DEEPREAD_CHROME")
	if chrome == "" {
		candidates := []string{"chromium", "chromium-browser", "google-chrome", "chrome"}
		for _, candidate := range candidates {
			if path, lookErr := exec.LookPath(candidate); lookErr == nil {
				chrome = path
				break
			}
		}
	}
	if chrome == "" && runtime.GOOS == "darwin" {
		chrome = "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"
	}
	if info, statErr := os.Stat(chrome); chrome == "" || statErr != nil || info.IsDir() {
		t.Skip("Chrome/Chromium is unavailable; set DEEPREAD_CHROME to run the browser behavior test")
	}
	fixture := writeReaderBookFixture(t)
	inlinePath := filepath.Join(filepath.Dir(fixture.outPath), "reader-inline.html")
	if _, err := ExportBook(fixture.bookDir, nil, inlinePath, ExportOptions{Face: "inline"}); err != nil {
		t.Fatalf("inline browser fixture: %v", err)
	}
	hybridPath := filepath.Join(filepath.Dir(fixture.outPath), "reader-hybrid.html")
	if _, err := ExportBook(fixture.bookDir, nil, hybridPath, ExportOptions{Face: "hybrid"}); err != nil {
		t.Fatalf("hybrid browser fixture: %v", err)
	}
	noJSPath := filepath.Join(filepath.Dir(fixture.outPath), "reader-nojs-browser.html")
	if _, err := ExportBook(fixture.bookDir, nil, noJSPath, ExportOptions{NoJS: true}); err != nil {
		t.Fatalf("no-js browser fixture: %v", err)
	}
	frenchFixture := writeReaderBookFixtureWithLang(t, "fr")
	widePath := writeWideImageBrowserFixture(t)
	interactivePath := writeInteractiveImageBrowserFixture(t)
	harnessPath := filepath.Join(t.TempDir(), "reader_runtime_browser_test.mjs")
	if err := os.WriteFile(harnessPath, []byte(readerBrowserHarness), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, node, harnessPath, chrome, fixture.outPath, inlinePath, hybridPath, frenchFixture.outPath, widePath, noJSPath, interactivePath)
	output, err := command.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("browser behavior test timed out: %v\n%s", ctx.Err(), output)
	}
	if err != nil {
		t.Fatalf("real Chrome behavior regression: %v\n%s", err, output)
	}
	if !strings.Contains(string(output), "READER_BROWSER_OK") {
		t.Fatalf("browser harness did not complete its assertions:\n%s", output)
	}
}
