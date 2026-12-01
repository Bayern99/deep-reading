package export

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"deepread/internal/bundle"
	"deepread/internal/view"
)

func writeWideImageDocument(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	doc := filepath.Join(dir, "wide.md")
	img := image.NewRGBA(image.Rect(0, 0, 1600, 64))
	state := uint32(0x31)
	for offset := 0; offset < len(img.Pix); offset += 4 {
		state ^= state << 13
		state ^= state >> 17
		state ^= state << 5
		img.Pix[offset] = uint8(state)
		img.Pix[offset+1] = uint8(state >> 8)
		img.Pix[offset+2] = uint8(state >> 16)
		img.Pix[offset+3] = 0xff
	}
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, img); err != nil {
		t.Fatal(err)
	}
	if got := encoded.Len(); got < 300_000 || got > 600_000 {
		t.Fatalf("wide PNG size = %d, want approximately 400 KB", got)
	}
	writeImageFixture(t, doc, "assets/wide.png", encoded.Bytes())
	raw := "# Wide indicator\n\n" + strings.Repeat("![Indicator](assets/wide.png)\n\n", 12)
	if err := os.WriteFile(doc, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	return doc, base64.StdEncoding.EncodeToString(encoded.Bytes())
}

func writeWideImageBrowserFixture(t *testing.T) string {
	t.Helper()
	doc, _ := writeWideImageDocument(t)
	out := filepath.Join(filepath.Dir(doc), "wide.html")
	if _, err := Export(doc, out, ExportOptions{Face: "read"}); err != nil {
		t.Fatalf("wide image browser fixture: %v", err)
	}
	return out
}

func writeInteractiveImageBrowserFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	doc := filepath.Join(dir, "interactive.md")
	raw := "# Interactive image\n\n## Scenario\n\nProse evidence.\n"
	if err := os.WriteFile(doc, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	manifest := bundle.Manifest{BundleID: "IA", Profile: bundle.ProfileCanvas}
	if err := bundle.SaveManifest(doc, manifest); err != nil {
		t.Fatal(err)
	}
	writeImageFixture(t, doc, "assets/pixel.png", testPixelPNG(t))
	statements := "root = Col([mod])\n$mode = \"0\"\nmod = Source([\"s1\"], [SegmentedControl($mode, [\"0\", \"1\"]), $mode == \"0\" ? Col([Image(\"assets/pixel.png\", \"Reactive pixel\"), Popover(Button(\"Open\"), Text(\"Reactive detail\"))]) : Text(\"Alternate state\")])"
	writeExportView(t, doc, statements, map[string]view.SourceRef{"s1": {Heading: "Scenario", Occurrence: 1}})
	out := filepath.Join(dir, "interactive.html")
	if _, err := Export(doc, out, ExportOptions{Face: "dual"}); err != nil {
		t.Fatalf("interactive image browser fixture: %v", err)
	}
	return out
}

func TestBookManifestSectionPathCompatibility(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{name: "nested array", raw: `{"chapters":[{"section":"Science","sectionPath":[" Science ","AI"," "]}]}`, want: "Science / AI"},
		{name: "legacy string", raw: `{"chapters":[{"sectionPath":"Science"}]}`, want: "Science"},
		{name: "flat book", raw: `{"chapters":[{}]}`, want: ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var metadata bookManifest
			if err := json.Unmarshal([]byte(tc.raw), &metadata); err != nil {
				t.Fatalf("sectionPath compatibility unmarshal: %v", err)
			}
			chapter := metadata.Chapters[0]
			if got := firstNonEmptyString(string(chapter.SectionPath), chapter.Section); got != tc.want {
				t.Fatalf("TOC group = %q, want %q", got, tc.want)
			}
		})
	}
	var metadata bookManifest
	if err := json.Unmarshal([]byte(`{"chapters":[{"sectionPath":42}]}`), &metadata); err == nil {
		t.Fatal("numeric sectionPath was accepted")
	}
}

func TestReaderSingleDocReadRepeatedImagesUseDeduplicatedRuntime(t *testing.T) {
	doc, payload := writeWideImageDocument(t)
	out := filepath.Join(filepath.Dir(doc), "wide-read.html")
	result, err := Export(doc, out, ExportOptions{Face: "read"})
	if err != nil {
		t.Fatalf("single-doc read with 12 repeated images exceeded its budget: %v", err)
	}
	if result.Bytes >= 1<<20 {
		t.Fatalf("single-doc read HTML size = %d, want under 1 MiB", result.Bytes)
	}
	rendered := readReaderOutput(t, out)
	if got := strings.Count(rendered, payload); got != 1 {
		t.Fatalf("single-doc read Base64 payload copies = %d, want 1", got)
	}
	if got := strings.Count(rendered, `data-img-hash=`); got != 12 {
		t.Fatalf("single-doc read real image references = %d, want 12", got)
	}
	if got := strings.Count(rendered, "<script>"); got != 1 {
		t.Fatalf("single-doc read script count = %d, want 1", got)
	}
	if !strings.Contains(rendered, "script-src 'sha256-"+runtimeCSPHash()+"'") || !strings.Contains(rendered, `id="dr-image-lightbox"`) {
		t.Fatal("single-doc read deduplication runtime is not CSP-pinned or lacks image hydration UI")
	}
}

func TestReaderRepeatedQueryLinksAndInertTemplateIDs(t *testing.T) {
	doc := filepath.Join(t.TempDir(), "links.md")
	raw := "# Links\n\n[One](https://example.org/search?id=) and [two](https://example.org/search?id=).\n"
	if err := os.WriteFile(doc, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, noJS := range []bool{false, true} {
		out := filepath.Join(filepath.Dir(doc), map[bool]string{false: "js.html", true: "nojs.html"}[noJS])
		if _, err := Export(doc, out, ExportOptions{NoJS: noJS}); err != nil {
			t.Fatalf("Export(noJS=%v) rejected query-string id= text: %v", noJS, err)
		}
		rendered := readReaderOutput(t, out)
		if got := strings.Count(rendered, `href="https://example.org/search?id="`); got != 2 {
			t.Fatalf("Export(noJS=%v) query links = %d, want 2", noJS, got)
		}
	}
	inert := `<div id="live"></div><a href="https://example.org/search?id=">one</a><a href="https://example.org/search?id=">two</a><template><div id="state"></div><div id="state"></div></template>`
	if err := validateUniqueDOMIDs(inert); err != nil {
		t.Fatalf("inert template or query text produced a false duplicate: %v", err)
	}
	if err := validateUniqueDOMIDs(inert + `<p id="live">duplicate</p>`); err == nil || !strings.Contains(err.Error(), `duplicate DOM id "live"`) {
		t.Fatalf("real duplicate id was not rejected: %v", err)
	}
}

func TestReaderInlineMultiReferenceImagePayloadAndNoJS(t *testing.T) {
	doc, payload := writeWideImageDocument(t)
	out := filepath.Join(filepath.Dir(doc), "wide.html")
	result, err := Export(doc, out, ExportOptions{Face: "dual"})
	if err != nil {
		t.Fatalf("12 shared inline references exceeded the default budget: %v", err)
	}
	if result.Bytes >= 1<<20 {
		t.Fatalf("deduplicated HTML size = %d, want well under 1 MiB", result.Bytes)
	}
	rendered := readReaderOutput(t, out)
	if got := strings.Count(rendered, payload); got != 1 {
		t.Fatalf("Base64 payload copies = %d, want 1", got)
	}
	if got := strings.Count(rendered, `data-img-hash=`); got != 12 {
		t.Fatalf("real image references = %d, want 12", got)
	}

	noJSOut := filepath.Join(filepath.Dir(doc), "wide-nojs.html")
	if _, err := Export(doc, noJSOut, ExportOptions{Face: "dual", NoJS: true, MaxHTMLBytes: 16 << 20}); err != nil {
		t.Fatalf("no-js repeated image export: %v", err)
	}
	noJS := readReaderOutput(t, noJSOut)
	if got := strings.Count(noJS, payload); got != 12 {
		t.Fatalf("no-js direct payload copies = %d, want 12", got)
	}
	if strings.Contains(noJS, `data-img-hash=`) || strings.Contains(noJS, "<script") {
		t.Fatal("no-js output depends on runtime image hydration")
	}
}

func TestReaderLanguageLabelsAndSectionPathFallback(t *testing.T) {
	fixture := writeReaderBookFixtureWithLang(t, "fr")
	rendered := readReaderOutput(t, fixture.outPath)
	for _, want := range []string{
		`<html lang="fr"`,
		`data-language="translated">FR</button>`,
		`data-language="original">EN</button>`,
		`data-language="bilingual">FR / EN</button>`,
		`data-label-bilingual="FR / EN"`,
		`预览语言：FR</span>`,
		`>Front matter</h2>`,
		`>Analysis</h2>`,
	} {
		if !strings.Contains(rendered, want) {
			t.Errorf("French/SectionPath output missing %q", want)
		}
	}
	if strings.Contains(rendered, `data-language="translated">中文</button>`) || strings.Contains(rendered, "预览语言：中文") {
		t.Fatal("French export retained a hardcoded Chinese language label")
	}
	for lang, want := range map[string]string{"zh-CN": "中文", "en-US": "EN", "fr": "FR", "pt-BR": "PT", "und": "UND"} {
		if got := readerLanguageLabel(lang); got != want {
			t.Errorf("readerLanguageLabel(%q) = %q, want %q", lang, got, want)
		}
	}
}

func TestReaderRuntimeNavigationInlinePopoverAndZoomContracts(t *testing.T) {
	for _, want := range []string{
		`var exportedLayout=root.getAttribute('data-face')`,
		`if(!isInline)root.setAttribute('data-face',actual)`,
		`hash:hash===undefined?location.hash:hash`,
		`restore(window.history&&history.state?history.state:null)`,
		`if(isInline&&requestedFace&&!opts.inlineView)opts.inlineView=requestedFace==='read'?'prose':'mixed'`,
		`if(!isInline&&actual==='genui')clearOrigin()`,
		`if(isInline&&actual!=='prose'&&preferredFace==='genui')clearOrigin()`,
		`function positionPopover(trigger)`,
		`function setLightboxZoom(natural)`,
		`function hydrateImages(scope)`,
		`var imgSrcByHash={}`,
		`cacheImageSources(d)`,
		`origin:origin,originInlineView:originInlineView`,
		`function proseTarget(el)`,
		`d.addEventListener('toggle'`,
	} {
		if !strings.Contains(runtimeJS, want) {
			t.Errorf("constant reader runtime missing regression contract %q", want)
		}
	}
	for _, want := range []string{`dr-image-viewport`, `data-zoom="natural"`, `position: fixed; inset: auto`, `html:not(.dr-js) .dr-source-popover`} {
		if !strings.Contains(documentCSS, want) {
			t.Errorf("reader style missing %q", want)
		}
	}
	if !strings.Contains(runtimeJS, `one('[data-lightbox-zoom]')`) {
		t.Error("reader runtime is not bound to the lightbox zoom control")
	}
}
