package ingest

import (
	"path/filepath"
	"strings"
	"testing"

	"deepread/internal/bundle"
)

func TestTriageFalsePositiveCounterexamples(t *testing.T) {
	charts := "# Market dashboard\n\n" + strings.Repeat("![Indicator chart](assets/chart.png)\n\n", 4)
	if role := classifyChapter("Market dashboard", charts, 4, 4, 0, 0, false); role.role != RoleIndicatorTable {
		t.Fatalf("four-chart first chapter role = %#v, want indicator_table", role)
	}

	recovery := "# Recovery continues\n\nHospitals report steady gains as patients return home and doctors monitor conditions."
	if coverTitleRE.MatchString("recovery continues") {
		t.Fatal("Recovery matched the whole-word cover token")
	}
	if role := classifyChapter("Recovery continues", recovery, 14, 0, 0, 0, false); role.role == RoleCover {
		t.Fatalf("Recovery continues was stripped as a cover: %#v", role)
	}

	words := strings.Fields(strings.Repeat("Political advertising changes voter attention campaigns researchers elections evidence and public debate. ", 30))[:270]
	newsBody := strings.Join(words, " ")
	news := "# How political advertisements change elections\n\n" + newsBody
	if role := classifyChapter("How political advertisements change elections", news, 270, 0, 0, 3, false); role.role != RoleArticle {
		t.Fatalf("editorial advertising article role = %#v, want article", role)
	}

	promo := classifyChapter("Recommended apps", "# Recommended apps\n\nDuolingo and Notability are included. Download the app now.", 12, 0, 0, 2, false)
	if promo.role != RolePromo {
		t.Fatalf("genuine app promo was not retained as promo: %#v", promo)
	}
}

func TestSharedTOCFilePrefersArticleTitleAndSectionPath(t *testing.T) {
	book := makeEPUB(t, epubOptions{
		epub3: true,
		files: map[string]string{
			"OEBPS/first.xhtml":  `<html><body><h1>Original article heading</h1><p>Markets recovered as investors reviewed new evidence and companies published detailed results for readers.</p></body></html>`,
			"OEBPS/second.xhtml": `<html><body><h1>Second article</h1><p>The second report contains enough independent prose to remain part of this synthetic periodical.</p></body></html>`,
			"OEBPS/nav.xhtml":    `<html xmlns:epub="http://www.idpf.org/2007/ops"><body><nav epub:type="toc"><ol><li><a href="first.xhtml">Business</a><ol><li><a href="first.xhtml">Markets rebound</a></li></ol></li><li><a href="second.xhtml">Second article</a></li></ol></nav></body></html>`,
		},
		spine: []string{"first", "second"},
	})
	out := t.TempDir()
	result, err := Ingest(book, out, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Chapters) != 2 {
		t.Fatalf("chapters = %#v", result.Chapters)
	}
	first := result.Chapters[0]
	if first.Title != "Markets rebound" || first.Section != "Business" || len(first.SectionPath) != 1 || first.SectionPath[0] != "Business" {
		t.Fatalf("shared-href article identity = %#v", first)
	}
	markdown := string(mustReadFile(t, filepath.Join(out, filepath.FromSlash(first.DocPath))))
	if !strings.HasPrefix(markdown, "# Markets rebound\n") || strings.Contains(markdown, "# Business\n") {
		t.Fatalf("shared-href parent clobbered article heading:\n%s", markdown)
	}
}

func TestSharedNCXFilePrefersDeeperArticle(t *testing.T) {
	entries, err := parseNCXEntries([]byte(`<ncx><navMap><navPoint><navLabel><text>Business</text></navLabel><content src="shared.xhtml"/><navPoint><navLabel><text>Markets rebound</text></navLabel><content src="shared.xhtml"/></navPoint></navPoint></navMap></ncx>`), "OPS")
	if err != nil {
		t.Fatal(err)
	}
	entry := entries["OPS/shared.xhtml"]
	if entry.Title != "Markets rebound" || len(entry.SectionPath) != 1 || entry.SectionPath[0] != "Business" {
		t.Fatalf("shared NCX entry = %#v", entry)
	}
}

func TestFigcaptionBindsEveryPrededupMediaOccurrence(t *testing.T) {
	book := makeEPUB(t, epubOptions{
		files: map[string]string{
			"OEBPS/media.xhtml": `<html><body><h1>Indicators</h1><figure><img src="images/chart.png" alt=""/><figcaption>First chart caption</figcaption></figure><figure><img src="images/chart.png" alt="Alternative text"/><figcaption>Second chart caption</figcaption></figure></body></html>`,
		},
		images: map[string][]byte{"OEBPS/images/chart.png": testPNG},
		spine:  []string{"media"},
	})
	result, err := Ingest(book, t.TempDir(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	images := result.Chapters[0].SourceImages
	if len(images) != 2 || images[0].Caption != "First chart caption" || images[1].Caption != "Second chart caption" {
		t.Fatalf("pre-dedup figcaption inventory = %#v", images)
	}
	for _, image := range images {
		if image.SHA256 != bundle.SHA256Hex(testPNG) {
			t.Fatalf("media digest = %#v", image)
		}
	}
}

func TestSpacelessCJKChapterSurvivesStubFilter(t *testing.T) {
	book := makeEPUB(t, epubOptions{
		files: map[string]string{
			"OEBPS/cjk.xhtml":   `<html><body><h1>中国经济报告</h1><p>` + strings.Repeat("中", 616) + `</p></body></html>`,
			"OEBPS/other.xhtml": `<html><body><h1>Other report</h1><p>This second chapter contains enough English prose to ensure the short chapter retention filter is active.</p></body></html>`,
		},
		spine: []string{"cjk", "other"},
	})
	result, err := Ingest(book, t.TempDir(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Chapters) != 2 || result.Chapters[0].StableID != "cjk" {
		t.Fatalf("616-character CJK chapter was dropped: %#v", result.Chapters)
	}
	if result.Chapters[0].WordCount < 616 || result.Chapters[0].Role != RoleArticle {
		t.Fatalf("CJK word count/role = %#v", result.Chapters[0])
	}
}

func TestExplicitCoverLandmarkOverridesLongFrontMatter(t *testing.T) {
	book := makeEPUB(t, epubOptions{
		epub3: true,
		files: map[string]string{
			"OEBPS/cover.xhtml":   `<html><body><h1>Front matter</h1><p>` + strings.Repeat("Publisher front matter remains explicitly identified as cover content. ", 4) + `</p></body></html>`,
			"OEBPS/article.xhtml": `<html><body><h1>Real article</h1><p>This substantive article must remain available even when an explicit cover precedes it in the spine.</p></body></html>`,
			"OEBPS/nav.xhtml":     `<html xmlns:epub="http://www.idpf.org/2007/ops"><body><nav epub:type="toc"><ol><li><a href="cover.xhtml">Front matter</a></li><li><a href="article.xhtml">Real article</a></li></ol></nav><nav epub:type="landmarks"><ol><li><a epub:type="cover" href="cover.xhtml">Cover</a></li></ol></nav></body></html>`,
		},
		spine: []string{"cover", "article"},
	})
	result, err := Ingest(book, t.TempDir(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Chapters) != 1 || result.Chapters[0].StableID != "article" {
		t.Fatalf("explicit landmark cover was not removed: %#v", result.Chapters)
	}
}
