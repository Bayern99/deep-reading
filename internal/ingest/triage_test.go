package ingest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"deepread/internal/bundle"
)

func TestEPUBTriageHierarchyPostCleanCountsAndMediaInventory(t *testing.T) {
	articleBody := strings.TrimSpace(strings.Repeat("Independent reporting explains markets and public policy with documented evidence. ", 24))
	book := makeEPUB(t, epubOptions{
		epub3: true,
		title: "Synthetic Periodical",
		files: map[string]string{
			"OEBPS/divider.xhtml":    `<html><body><h1>Business</h1></body></html>`,
			"OEBPS/article.xhtml":    `<html><body><h1>Original fallback</h1><p>` + articleBody + `</p><p>This article was downloaded by zlibrary from https://example.com/article</p></body></html>`,
			"OEBPS/promo.xhtml":      `<html><body><h1>优质 App 推荐</h1><p>Duolingo and Notability are recommended here. Download the app now.</p></body></html>`,
			"OEBPS/indicators.xhtml": `<html><body><h1>Economic indicators</h1><table><tr><th>GDP</th><th>2024</th></tr><tr><td>US</td><td>2.8</td></tr></table><p><img src="images/chart.png" alt="First chart"/><img src="images/chart.png" alt="Repeated chart"/></p></body></html>`,
			"OEBPS/nav.xhtml":        `<html xmlns:epub="http://www.idpf.org/2007/ops"><body><nav epub:type="toc"><ol><li><a href="divider.xhtml">Business</a><ol><li><a href="article.xhtml">Markets in focus</a></li></ol></li><li><a href="promo.xhtml">优质 App 推荐</a></li><li><a href="indicators.xhtml">Economic indicators</a></li></ol></nav></body></html>`,
		},
		images: map[string][]byte{"OEBPS/images/chart.png": testPNG},
		spine:  []string{"divider", "article", "promo", "indicators"},
	})
	out := t.TempDir()
	result, err := Ingest(book, out, Options{})
	if err != nil {
		t.Fatalf("Ingest: %v", err)
	}
	if len(result.Chapters) != 4 {
		t.Fatalf("chapters = %#v", result.Chapters)
	}
	byID := map[string]ChapterInfo{}
	for _, chapter := range result.Chapters {
		byID[chapter.StableID] = chapter
		if chapter.WordCount == 0 || chapter.StableID == "" {
			t.Fatalf("missing stable ID or post-clean count: %#v", chapter)
		}
		persisted := mustReadFile(t, filepath.Join(out, filepath.FromSlash(chapter.DocPath)))
		if got := postCleanWordCount(string(persisted)); got != chapter.WordCount {
			t.Fatalf("%s wordCount=%d, persisted post-clean count=%d", chapter.StableID, chapter.WordCount, got)
		}
	}
	if got := byID["divider"]; got.Role != RoleSectionDivider {
		t.Fatalf("divider role = %#v", got)
	}
	article := byID["article"]
	if article.Role != RoleArticle || article.Section != "Business" || len(article.SectionPath) != 1 || article.SectionPath[0] != "Business" {
		t.Fatalf("article hierarchy/role = %#v", article)
	}
	articleMarkdown := string(mustReadFile(t, filepath.Join(out, filepath.FromSlash(article.DocPath))))
	if strings.Contains(articleMarkdown, "zlibrary") {
		t.Fatalf("watermark survived cleaning: %s", articleMarkdown)
	}
	if byID["promo"].Role != RolePromo {
		t.Fatalf("promo role = %#v", byID["promo"])
	}
	indicator := byID["indicators"]
	if indicator.Role != RoleIndicatorTable || indicator.TableCount != 1 || indicator.ImageCount != 1 || len(indicator.SourceImages) != 2 {
		t.Fatalf("indicator preservation/stats = %#v", indicator)
	}
	for i, image := range indicator.SourceImages {
		if image.Occurrence != i+1 || image.Path != "OEBPS/images/chart.png" || image.SHA256 != bundle.SHA256Hex(testPNG) || image.Caption == "" {
			t.Fatalf("source image occurrence %d = %#v", i, image)
		}
	}
	rawBook, err := os.ReadFile(book)
	if err != nil {
		t.Fatal(err)
	}
	if result.InputDigest != bundle.SHA256Hex(rawBook) || result.CleanRulesVersion != CurrentCleanRulesVersion || result.IngestVersion != CurrentIngestVersion {
		t.Fatalf("version/fingerprint metadata = %#v", result)
	}
}

func TestNCXHierarchyAndPromoCounterexample(t *testing.T) {
	entries, err := parseNCXEntries([]byte(`<ncx><navMap><navPoint><navLabel><text>Finance &amp; economics</text></navLabel><content src="divider.xhtml"/><navPoint><navLabel><text> Banks </text></navLabel><content src="banks.xhtml#main"/></navPoint></navPoint></navMap></ncx>`), "OPS")
	if err != nil {
		t.Fatal(err)
	}
	entry := entries["OPS/banks.xhtml"]
	if entry.Title != "Banks" || len(entry.SectionPath) != 1 || entry.SectionPath[0] != "Finance & economics" {
		t.Fatalf("NCX hierarchy = %#v", entry)
	}
	if !entries["OPS/divider.xhtml"].HasChildren {
		t.Fatalf("NCX parent not marked: %#v", entries)
	}

	news := "# Duolingo and Notability face scrutiny\n\n" + strings.TrimSpace(strings.Repeat("Regulators published evidence and readers downloaded the app while companies responded with detailed documents. ", 12))
	role := classifyChapter("Duolingo and Notability face scrutiny", news, 180, 0, 0, 3, false)
	if role.role == RolePromo {
		t.Fatalf("genuine news misclassified as promo: %#v", role)
	}
	promo := classifyChapter("Our picks", "# Our picks\n\nDuolingo and Notability: download the app now.", 12, 0, 0, 2, false)
	if promo.role != RolePromo {
		t.Fatalf("short commercial CTA not classified as promo: %#v", promo)
	}
	longCoverStory := "# Cover story: a company reinvents itself\n\n" + strings.TrimSpace(strings.Repeat("The reported history includes documents interviews financial evidence and independent analysis. ", 20))
	if role := classifyChapter("Cover story: a company reinvents itself", longCoverStory, 240, 0, 0, 0, false); role.role != RoleArticle {
		t.Fatalf("long cover story misclassified: %#v", role)
	}
}
