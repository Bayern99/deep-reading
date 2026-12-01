package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"deepread/internal/bundle"
	"deepread/internal/export"
	"deepread/internal/ingest"
	"deepread/internal/testkit"
)

// buildWave1EPUB creates an original, multi-section periodical with every
// routing role exercised by Block 1. No real publication text or artwork is
// embedded: both prose and PNG pixels are generated here.
func buildWave1EPUB(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	longReport := strings.Repeat("The council published evidence about housing transport schools and public health while residents reviewed the complete record and requested accountable follow up. ", 18)
	longAnalysis := strings.Repeat("Researchers compared independent observations across several districts and explained every assumption limitation source and methodological choice for readers. ", 20)
	chapters := map[string]string{
		"cover.xhtml":   `<html xmlns="http://www.w3.org/1999/xhtml"><body><h1>Cover</h1><p>Synthetic front matter.</p></body></html>`,
		"promo.xhtml":   `<html xmlns="http://www.w3.org/1999/xhtml"><body><h1>Recommended apps</h1><p>Duolingo and Notability are included. Download the app now.</p></body></html>`,
		"section.xhtml": `<html xmlns="http://www.w3.org/1999/xhtml"><body><h1>Business</h1></body></html>`,
		"indicators.xhtml": `<html xmlns="http://www.w3.org/1999/xhtml"><body><h1>Market indicators</h1><p>Four original indicator figures.</p>` +
			`<figure><img src="images/table1.png" alt="Indicator one"/><figcaption>Indicator one</figcaption></figure>` +
			`<figure><img src="images/table2.png" alt="Indicator two"/><figcaption>Indicator two</figcaption></figure>` +
			`<figure><img src="images/table3.png" alt="Indicator three"/><figcaption>Indicator three</figcaption></figure>` +
			`<figure><img src="images/table4.png" alt="Indicator four"/><figcaption>Indicator four</figcaption></figure></body></html>`,
		"straight.xhtml": `<html xmlns="http://www.w3.org/1999/xhtml"><body><h1>Straight report</h1><p>` + longReport + `</p></body></html>`,
		"flagship.xhtml": `<html xmlns="http://www.w3.org/1999/xhtml"><body><h1>Flagship analysis</h1><h2>Evidence</h2><p>` + longAnalysis + `</p></body></html>`,
	}
	nav := `<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops"><body>` +
		`<nav epub:type="toc"><ol>` +
		`<li><a href="cover.xhtml">Cover</a></li>` +
		`<li><a href="promo.xhtml">Recommended apps</a></li>` +
		`<li><a href="section.xhtml">Business</a><ol>` +
		`<li><a href="indicators.xhtml">Market indicators</a></li>` +
		`<li><a href="straight.xhtml">Straight report</a></li>` +
		`</ol></li>` +
		`<li><span>Culture</span><ol><li><a href="flagship.xhtml">Flagship analysis</a></li></ol></li>` +
		`</ol></nav><nav epub:type="landmarks"><ol><li><a epub:type="cover" href="cover.xhtml">Cover</a></li></ol></nav></body></html>`

	var manifest, spine strings.Builder
	for _, id := range []string{"cover", "promo", "section", "indicators", "straight", "flagship"} {
		fmt.Fprintf(&manifest, `<item id="%s" href="%s.xhtml" media-type="application/xhtml+xml"/>`, id, id)
		fmt.Fprintf(&spine, `<itemref idref="%s"/>`, id)
	}
	manifest.WriteString(`<item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>`)
	for index := 1; index <= 4; index++ {
		fmt.Fprintf(&manifest, `<item id="img%d" href="images/table%d.png" media-type="image/png"/>`, index, index)
	}
	opf := `<?xml version="1.0" encoding="utf-8"?><package xmlns="http://www.idpf.org/2007/opf" xmlns:dc="http://purl.org/dc/elements/1.1/" version="3.0">` +
		`<metadata><dc:title>Wave One Synthetic Periodical</dc:title><dc:creator>Synthetic</dc:creator><dc:language>en</dc:language></metadata>` +
		`<manifest>` + manifest.String() + `</manifest><spine>` + spine.String() + `</spine></package>`

	var payload bytes.Buffer
	archive := zip.NewWriter(&payload)
	write := func(name string, data []byte) {
		t.Helper()
		writer, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	write("mimetype", []byte("application/epub+zip"))
	write("META-INF/container.xml", []byte(`<?xml version="1.0"?><container xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`))
	write("OEBPS/content.opf", []byte(opf))
	write("OEBPS/nav.xhtml", []byte(nav))
	for name, body := range chapters {
		write("OEBPS/"+name, []byte(body))
	}
	for index := 1; index <= 4; index++ {
		png, err := testkit.IndicatorPNG(index)
		if err != nil {
			t.Fatal(err)
		}
		write(fmt.Sprintf("OEBPS/images/table%d.png", index), png)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "wave1.epub")
	if err := os.WriteFile(path, payload.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestWave1EndToEndIntegration(t *testing.T) {
	bookDir := filepath.Join(t.TempDir(), "periodical")
	ingested := decode[ingest.Result](t, mustRun(t, "", "ingest", buildWave1EPUB(t), "-o", bookDir))
	if len(ingested.Chapters) != 5 || ingested.CleanRulesVersion != ingest.CurrentCleanRulesVersion {
		t.Fatalf("ingested routing fixture = %#v", ingested)
	}
	roles := map[string]string{}
	paths := map[string]string{}
	for _, chapter := range ingested.Chapters {
		roles[chapter.StableID] = chapter.Role
		paths[chapter.StableID] = filepath.Join(bookDir, filepath.FromSlash(chapter.DocPath))
		switch chapter.StableID {
		case "indicators", "straight":
			if chapter.Section != "Business" || len(chapter.SectionPath) != 1 || chapter.SectionPath[0] != "Business" {
				t.Fatalf("Business TOC identity = %#v", chapter)
			}
		case "flagship":
			if chapter.Section != "Culture" || len(chapter.SectionPath) != 1 || chapter.SectionPath[0] != "Culture" {
				t.Fatalf("Culture TOC identity = %#v", chapter)
			}
		}
	}
	for stableID, want := range map[string]string{"promo": ingest.RolePromo, "section": ingest.RoleSectionDivider, "indicators": ingest.RoleIndicatorTable, "straight": ingest.RoleArticle, "flagship": ingest.RoleArticle} {
		if roles[stableID] != want {
			t.Errorf("chapter %s role = %q, want %q", stableID, roles[stableID], want)
		}
	}

	proposal := decode[bundle.ReadingPlan](t, mustRun(t, "", "plan", bookDir, "--init", "--read-only", "indicators,straight", "--flagship", "flagship"))
	if proposal.ConfirmedByUser || proposal.Chapters["flagship"].Tier != bundle.TierFlagship || proposal.Chapters["straight"].Tier != bundle.TierReadOnly {
		t.Fatalf("initialized plan = %#v", proposal)
	}
	confirmed := decode[bundle.ReadingPlan](t, mustRun(t, "", "plan", bookDir, "--confirm", "--scope", "Wave 1 integration selection"))
	if !confirmed.ConfirmedByUser {
		t.Fatal("reading plan was not confirmed")
	}

	statements := "root = Col([mod])\nmod = Source([\"s1\"], [Title(\"Evidence in context\", \"md\"), Quote(\"A documented synthetic observation.\", \"Evidence\")])"
	mustRun(t, statements, "write", paths["flagship"], "--statements", "-", "--source", "s1=Evidence")
	outPath := filepath.Join(t.TempDir(), "wave1.html")
	result := decode[export.ExportResult](t, mustRun(t, "", "export", "--book", bookDir, "-o", outPath))
	if result.ChapterCount != 3 || result.ImageCount != 4 {
		t.Fatalf("confirmed mixed-book export = %#v", result)
	}
	if len(result.Chapters) != 3 || result.Chapters[0].StableID != "indicators" || result.Chapters[1].StableID != "straight" || result.Chapters[2].StableID != "flagship" {
		t.Fatalf("filtered physical chapter order = %#v", result.Chapters)
	}
	html := readFile(t, outPath)
	for _, want := range []string{`data-section="Business"`, `data-section="Culture"`, `data-tier="read_only"`, `data-tier="flagship"`, `id="dr-image-lightbox"`, `data-active-chapter="c01"`} {
		if !strings.Contains(html, want) {
			t.Errorf("integrated HTML missing %q", want)
		}
	}
	if strings.Contains(html, "Recommended apps</h1>") || strings.Count(html, `src="data:image/png;base64,`) != 4 {
		t.Fatal("promo leaked or indicator images were not delivered as four real sources")
	}
	var planRaw map[string]any
	if err := json.Unmarshal([]byte(readFile(t, bundle.ReadingPlanPath(bookDir))), &planRaw); err != nil || planRaw["confirmedByUser"] != true {
		t.Fatalf("persisted reading plan = %#v, %v", planRaw, err)
	}

	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 unavailable; CLI integration passed, Chrome pass skipped")
	}
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	reportPath := filepath.Join(t.TempDir(), "browser-report.json")
	cmd := exec.Command(python, filepath.Join(repoRoot, "scripts", "verify_browser.py"),
		"--html", outPath, "--widths", "390", "--modes", "original", "--wave1-integration", "--require-browser", "--json", reportPath)
	output, err := cmd.CombinedOutput()
	if exitErr, ok := err.(*exec.ExitError); ok && exitErr.ExitCode() == 2 && strings.Contains(string(output), "SKIP") {
		t.Skipf("Chrome unavailable; CLI integration passed: %s", output)
	}
	if err != nil {
		t.Fatalf("Wave 1 Chrome integration failed: %v\n%s", err, output)
	}
	if !strings.Contains(string(output), "Wave 1 integration: 0 finding(s)") {
		t.Fatalf("Wave 1 browser semantics were not exercised:\n%s", output)
	}
	var report struct {
		Summary map[string]int `json:"summary"`
	}
	if err := json.Unmarshal([]byte(readFile(t, reportPath)), &report); err != nil {
		t.Fatal(err)
	}
	for _, check := range []string{"navigation", "deeplink", "printImage", "error"} {
		if report.Summary[check] != 0 {
			t.Fatalf("%s browser findings = %d\n%s", check, report.Summary[check], output)
		}
	}
}
