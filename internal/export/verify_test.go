package export

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"deepread/internal/bundle"
	"deepread/internal/review"
	"deepread/internal/testkit"
)

// verifyMiniBook materializes one isolated synthetic chapter.
func verifyMiniBook(t *testing.T, title string, specs []testkit.ChapterSpec) *testkit.Fixture {
	t.Helper()
	fixture, err := testkit.BuildMiniBook(t.TempDir(), title, specs)
	if err != nil {
		t.Fatalf("build mini fixture %q: %v", title, err)
	}
	return fixture
}

func bannedTableChapter() testkit.ChapterSpec {
	return testkit.ChapterSpec{
		Index: 1, Slug: "banned", Title: "Banned", Role: testkit.RoleArticle, Lax: true,
		Head: `head = Col([Title("禁用的键值表", "xl"), Text("合成夹具：六张被禁用的两列键值表。", "sm")])`,
		Blocks: []testkit.Block{
			{Kind: "h1", EN: "Banned", ZH: "禁用的键值表"},
			{Kind: "h2", EN: "Tables", ZH: "表格"},
			{Kind: "p", EN: "Six banned tables are the only visual in this chapter.", ZH: "六张禁用表是本章唯一的视觉元素。"},
		},
		Modules: []testkit.Module{
			{Name: "t1", Heading: "Tables", Children: `Title("01 指标表", "md"), Table(["指标", "数值"], [["年度降水", "820 毫米"]])`},
			{Name: "t2", Heading: "Tables", Children: `Title("02 项目表", "md"), Table(["项目", "数值"], [["志愿成员", "48 人"]])`},
			{Name: "t3", Heading: "Tables", Children: `Title("03 事实表", "md"), Table(["项目", "事实"], [["退休年份", "2025"]])`},
			{Name: "t4", Heading: "Tables", Children: `Title("04 案例表", "md"), Table(["案例", "事实"], [["桥梁", "12 座"]])`},
			{Name: "t5", Heading: "Tables", Children: `Title("05 键值表", "md"), Table(["key", "value"], [["alpha", "one"]])`},
			{Name: "t6", Heading: "Tables", Children: `Title("06 指标表", "md"), Table(["indicator", "value"], [["flow", "210"]])`},
		},
	}
}

func subjectTableChapter() testkit.ChapterSpec {
	return testkit.ChapterSpec{
		Index: 1, Slug: "comparable", Title: "Comparable", Role: testkit.RoleArticle,
		Head: `head = Col([Title("可比对照", "xl"), Text("合成夹具：按主体命名的对照表与图表。", "sm")])`,
		Data: "basinData = [{label: \"甲河\", value: 120}, {label: \"乙河\", value: 90}]",
		Blocks: []testkit.Block{
			{Kind: "h1", EN: "Comparable", ZH: "可比对照"},
			{Kind: "h2", EN: "Basins", ZH: "流域"},
			{Kind: "p", EN: "Two basins compared on the same dimensions.", ZH: "两条流域在同一组维度上对比。"},
		},
		Modules: []testkit.Module{
			{Name: "t1", Heading: "Basins", Children: `Title("01 流域对照", "md"), Table(["水域", "记录条数", "观测期"], [["甲河", "120", "2019-2026"], ["乙河", "90", "2019-2026"]])`},
			{Name: "t2", Heading: "Basins", Children: `Title("02 记录条数", "md"), Chart("bar", basinData, "label", ["value"], "number", false, 220, {value: "记录条数"})`},
		},
	}
}

func TestFormalExportRejectsEveryBannedGenericTable(t *testing.T) {
	fixture := verifyMiniBook(t, "Banned Tables", []testkit.ChapterSpec{bannedTableChapter()})
	outPath := filepath.Join(t.TempDir(), "banned.html")
	_, err := ExportBook(fixture.BookDir, nil, outPath, ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN"})
	if err == nil {
		t.Fatalf("formal export published banned generic key-value tables")
	}
	var delivery *DeliveryValidationError
	if !errors.As(err, &delivery) {
		t.Fatalf("export error is not a structured delivery rejection: %v", err)
	}
	if delivery.Code != CodeGenericKVTable {
		t.Fatalf("delivery code = %q, want %q", delivery.Code, CodeGenericKVTable)
	}
	// Every offending module is reported: the six banned pairs map to t1..t6,
	// and the duplicated sole-dump heuristic never doubles a module.
	if len(delivery.Issues) != 6 {
		t.Fatalf("reported %d banned tables, want 6:\n%v", len(delivery.Issues), delivery.Issues)
	}
	seen := map[string]bool{}
	for _, issue := range delivery.Issues {
		if issue.Code != CodeGenericKVTable || issue.Module == "" || issue.Chapter == "" {
			t.Fatalf("incomplete banned-table diagnostic: %#v", issue)
		}
		seen[issue.Module] = true
	}
	for _, module := range []string{"t1", "t2", "t3", "t4", "t5", "t6"} {
		if !seen[module] {
			t.Fatalf("module %s missing from banned-table diagnostics: %v", module, seen)
		}
	}
	if _, statErr := os.Stat(outPath); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("a rejected formal export still wrote %s", outPath)
	}
}

func TestFormalExportAcceptsSubjectTablesAndChartAccessibility(t *testing.T) {
	fixture := verifyMiniBook(t, "Comparable", []testkit.ChapterSpec{subjectTableChapter()})
	outPath := filepath.Join(t.TempDir(), "comparable.html")
	result, err := ExportBook(fixture.BookDir, nil, outPath, ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN"})
	if err != nil {
		t.Fatalf("legitimate subject comparison table was rejected: %v", err)
	}
	if !result.Verified {
		t.Fatalf("formal export did not run the final-output gate")
	}
	report, err := Verify(outPath, VerifyOptions{})
	if err != nil {
		t.Fatalf("verify rejected a clean delivery: %v", err)
	}
	if !report.OK || report.CompatMode != "strict" {
		t.Fatalf("unexpected verify report: %#v", report)
	}
}

func TestCompatUpstreamExportRecordsNarrowerScope(t *testing.T) {
	fixture := verifyMiniBook(t, "Banned Tables", []testkit.ChapterSpec{bannedTableChapter()})
	outPath := filepath.Join(t.TempDir(), "compat.html")
	result, err := ExportBook(fixture.BookDir, nil, outPath, ExportOptions{
		Mode: bundle.ReadModeTranslated, Lang: "zh-CN", CompatUpstream: true,
	})
	if err != nil {
		t.Fatalf("explicit --compat-upstream export failed: %v", err)
	}
	provenance, err := ReadProvenance(ProvenancePath(outPath))
	if err != nil {
		t.Fatalf("read provenance: %v", err)
	}
	if provenance.CompatMode != "upstream" || !provenance.ValidationScope.CompatUpstream {
		t.Fatalf("compat scope not recorded: %#v", provenance.ValidationScope)
	}
	if provenance.ValidationScope.Mode != "compat-upstream" || len(provenance.ValidationScope.RelaxedChecks) == 0 {
		t.Fatalf("relaxed scope not recorded: %#v", provenance.ValidationScope)
	}
	if !provenance.ExportOptions.CompatUpstream || provenance.ExportOptions.ViewMode != result.Face {
		t.Fatalf("compat export options not recorded: %#v", provenance.ExportOptions)
	}
	// The compatibility read still passes verification inside its recorded scope.
	report, err := Verify(outPath, VerifyOptions{})
	if err != nil || !report.OK || report.CompatMode != "upstream" {
		t.Fatalf("compat delivery did not verify inside its scope: %#v %v", report, err)
	}
}

func TestExportGateFailureKeepsExistingDeliveryUntouched(t *testing.T) {
	good := verifyMiniBook(t, "Good", []testkit.ChapterSpec{subjectTableChapter()})
	dir := t.TempDir()
	outPath := filepath.Join(dir, "delivery.html")
	if _, err := ExportBook(good.BookDir, nil, outPath, ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN"}); err != nil {
		t.Fatalf("baseline export failed: %v", err)
	}
	before, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	provenanceBefore, err := os.ReadFile(ProvenancePath(outPath))
	if err != nil {
		t.Fatal(err)
	}

	watermarked := verifyMiniBook(t, "Watermarked", []testkit.ChapterSpec{{
		Index: 1, Slug: "dirty", Title: "Dirty", Role: testkit.RoleArticle,
		Blocks: []testkit.Block{
			{Kind: "h1", EN: "Dirty", ZH: "水印页"},
			{Kind: "p", EN: "Clean synthetic prose before the watermark.", ZH: "水印之前的干净合成正文。"},
			{Kind: "p", EN: "This article was downloaded by zlibrary from https://example.com/article", ZH: "本文由下载站收集自示例站点。"},
		},
	}})
	_, exportErr := ExportBook(watermarked.BookDir, nil, outPath, ExportOptions{Mode: bundle.ReadModeOriginal})
	var verification *VerificationError
	if !errors.As(exportErr, &verification) {
		t.Fatalf("watermarked delivery did not fail the final-output gate: %v", exportErr)
	}
	if verification.Code != CodeDownloaderWatermark {
		t.Fatalf("gate code = %q, want %q", verification.Code, CodeDownloaderWatermark)
	}
	after, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatalf("a failed gate rewrote the pre-existing delivery")
	}
	provenanceAfter, err := os.ReadFile(ProvenancePath(outPath))
	if err != nil {
		t.Fatal(err)
	}
	if string(provenanceAfter) != string(provenanceBefore) {
		t.Fatalf("a failed gate rewrote run provenance")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".deepread-staging-") {
			t.Fatalf("staging file %q survived a failed gate", entry.Name())
		}
	}
}

func TestVerifyDetectsEveryFinalOutputFailure(t *testing.T) {
	fixture := verifyMiniBook(t, "Comparable", []testkit.ChapterSpec{subjectTableChapter()})
	originalDir := t.TempDir()
	originalPath := filepath.Join(originalDir, "original.html")
	if _, err := ExportBook(fixture.BookDir, nil, originalPath, ExportOptions{Mode: bundle.ReadModeOriginal}); err != nil {
		t.Fatalf("baseline original export failed: %v", err)
	}
	translatedPath := filepath.Join(t.TempDir(), "translated.html")
	if _, err := ExportBook(fixture.BookDir, nil, translatedPath, ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN"}); err != nil {
		t.Fatalf("baseline translated export failed: %v", err)
	}
	translated := readExportFile(t, translatedPath)
	original := readExportFile(t, originalPath)

	cases := []struct {
		name   string
		source string
		mutate func(string) string
		code   string
		compat bool
	}{
		{
			name: "duplicate dom id", source: translated,
			mutate: func(html string) string {
				return strings.Replace(html, "</main>", `<p id="c01">duplicate</p></main>`, 1)
			},
			code: CodeDuplicateDOMID,
		},
		{
			name: "dangling jump", source: translated,
			mutate: func(html string) string {
				return strings.Replace(html, "</main>", `<a href="#missing-block">jump</a></main>`, 1)
			},
			code: CodeDanglingJump,
		},
		{
			name: "unbound claim module", source: translated,
			mutate: func(html string) string {
				return strings.Replace(html, "</main>", `<a href="#c99-g-gone" data-jump-target="#c99-g-gone" data-origin="#c99-g-gone">查看原文 ↗</a></main>`, 1)
			},
			code: CodeUnboundClaim,
		},
		{
			name: "invisible citation", source: translated,
			mutate: func(html string) string {
				return strings.Replace(html, "</main>", `<a class="dr-source-chip" href="#c01" hidden>查看原文 ↗</a></main>`, 1)
			},
			code: CodeInvisibleCitation,
		},
		{
			name: "banned generic table in a GenUI module", source: translated,
			mutate: func(html string) string {
				marker := `<section id="c01-g-t1" class="dr-module">`
				return strings.Replace(html, marker, marker+`<table><thead><tr><th>指标</th><th>数值</th></tr></thead><tbody><tr><td>降水</td><td>820</td></tr></tbody></table>`, 1)
			},
			code: CodeGenericKVTable,
		},
		{
			name: "downloader watermark", source: translated,
			mutate: func(html string) string {
				return strings.Replace(html, "</main>", `<p>This article was downloaded by zlibrary from https://example.com/article</p></main>`, 1)
			},
			code: CodeDownloaderWatermark,
		},
		{
			name: "broken raster asset", source: translated,
			mutate: func(html string) string {
				return strings.Replace(html, "</main>", `<img src="data:image/png;base64," alt="broken"></main>`, 1)
			},
			code: CodeBrokenAsset,
		},
		{
			name: "empty reading face", source: translated,
			mutate: func(html string) string {
				return strings.Replace(html, "</main>", `<article class="dr-chapter" id="c99" data-chapter="c99" data-tier="standard" data-role="article"></article></main>`, 1)
			},
			code: CodeEmptyReadingFace,
		},
		{
			name: "synthetic heading leak", source: original,
			mutate: func(html string) string {
				return strings.Replace(html, "</main>", `<h2 data-synthetic-heading="true" data-generated="true">§1 · 合成小节</h2></main>`, 1)
			},
			code: CodeSyntheticHeadingLeak,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			target := filepath.Join(t.TempDir(), "defective.html")
			if err := os.WriteFile(target, []byte(tc.mutate(tc.source)), 0o644); err != nil {
				t.Fatal(err)
			}
			report, err := Verify(target, VerifyOptions{CompatUpstream: tc.compat})
			if err == nil {
				t.Fatalf("verify accepted a defective delivery: %#v", report)
			}
			var verification *VerificationError
			if !errors.As(err, &verification) {
				t.Fatalf("verify error is not structured: %v", err)
			}
			found := false
			for _, issue := range verification.Issues {
				if issue.Code == tc.code {
					found = true
				}
			}
			if !found {
				t.Fatalf("verify did not report %s: %v", tc.code, verification.Issues)
			}
		})
	}

	// The same banned table is accepted inside an explicit compatibility scope.
	compatTarget := filepath.Join(t.TempDir(), "compat.html")
	moduleMarker := `<section id="c01-g-t1" class="dr-module">`
	compatHTML := strings.Replace(translated, moduleMarker, moduleMarker+`<table><thead><tr><th>指标</th><th>数值</th></tr></thead></table>`, 1)
	if err := os.WriteFile(compatTarget, []byte(compatHTML), 0o644); err != nil {
		t.Fatal(err)
	}
	if report, err := Verify(compatTarget, VerifyOptions{CompatUpstream: true}); err != nil || !report.OK || report.CompatMode != "upstream" {
		t.Fatalf("compat verify rejected the recorded relaxed scope: %#v %v", report, err)
	}
}

func TestVerifyRejectsTamperedProvenance(t *testing.T) {
	fixture := verifyMiniBook(t, "Comparable", []testkit.ChapterSpec{subjectTableChapter()})
	outPath := filepath.Join(t.TempDir(), "delivery.html")
	if _, err := ExportBook(fixture.BookDir, nil, outPath, ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN"}); err != nil {
		t.Fatalf("baseline export failed: %v", err)
	}
	provenance, err := ReadProvenance(ProvenancePath(outPath))
	if err != nil {
		t.Fatal(err)
	}
	provenance.HTMLSHA256 = strings.Repeat("0", 64)
	raw, err := json.MarshalIndent(provenance, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ProvenancePath(outPath), append(raw, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = Verify(outPath, VerifyOptions{})
	var verification *VerificationError
	if !errors.As(err, &verification) || verification.Code != CodeProvenanceMismatch {
		t.Fatalf("tampered provenance was not reported: %v", err)
	}
}

func TestExportIsDeterministicAndProvenanceHashesFinalBytes(t *testing.T) {
	fixture := verifyMiniBook(t, "Comparable", []testkit.ChapterSpec{subjectTableChapter()})
	firstDir, secondDir := t.TempDir(), t.TempDir()
	firstPath := filepath.Join(firstDir, "delivery.html")
	secondPath := filepath.Join(secondDir, "delivery.html")
	first, err := ExportBook(fixture.BookDir, nil, firstPath, ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN"})
	if err != nil {
		t.Fatalf("first export failed: %v", err)
	}
	if _, err := ExportBook(fixture.BookDir, nil, secondPath, ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN"}); err != nil {
		t.Fatalf("second export failed: %v", err)
	}
	firstHTML := readExportFile(t, firstPath)
	secondHTML := readExportFile(t, secondPath)
	if firstHTML != secondHTML {
		t.Fatalf("two exports of the same input are not byte-identical")
	}
	sum := sha256.Sum256([]byte(firstHTML))
	if want := hex.EncodeToString(sum[:]); first.Bytes != len(firstHTML) {
		t.Fatalf("reported bytes %d != %d", first.Bytes, len(firstHTML))
	} else if provenance, err := ReadProvenance(ProvenancePath(firstPath)); err != nil {
		t.Fatal(err)
	} else {
		if provenance.HTMLSHA256 != want {
			t.Fatalf("htmlSha256 = %s, want %s", provenance.HTMLSHA256, want)
		}
		if _, err := time.Parse(time.RFC3339, provenance.GeneratedAt); err != nil {
			t.Fatalf("generatedAt %q is not RFC3339: %v", provenance.GeneratedAt, err)
		}
		if provenance.SkillSHA256 == "" {
			t.Fatalf("skillSha256 must be recorded (digest or unavailable)")
		}
		if provenance.InputFingerprint == "" || provenance.CleanRulesVersion == 0 || len(provenance.Chapters) != 1 {
			t.Fatalf("incomplete run provenance: %#v", provenance)
		}
		if provenance.Chapters[0].ReviewStatus != "unreviewed" {
			t.Fatalf("review status = %q, want unreviewed", provenance.Chapters[0].ReviewStatus)
		}
	}
	if !first.Verified || len(first.Checks) == 0 {
		t.Fatalf("export result does not report the release gate: %#v", first)
	}
	// Reader UI stays free of engineering banners: the summary exists only as an
	// invisible head <meta>, never as reader-visible text.
	head, body, found := strings.Cut(firstHTML, "<body>")
	if !found {
		t.Fatalf("exported document has no body")
	}
	if !strings.Contains(head, `<meta name="`+ProvenanceMetaName+`"`) {
		t.Fatalf("invisible provenance summary missing from <head>")
	}
	if strings.Contains(body, ProvenanceMetaName) || strings.Contains(body, "htmlSha256") || strings.Contains(body, "deepread-provenance") {
		t.Fatalf("engineering provenance leaked into the reader body")
	}
	if strings.Contains(firstHTML, "generatedAt") {
		t.Fatalf("exported HTML contains a timestamp")
	}
	if _, err := os.Stat(ProvenancePath(firstPath)); err != nil {
		t.Fatalf("run provenance not written beside the export: %v", err)
	}
	if got := ProvenancePath("/tmp/out.html"); got != filepath.Join("/tmp", "out.run-provenance.json") {
		t.Fatalf("ProvenancePath(.html) = %q", got)
	}
	if got := ProvenancePath("/tmp/out"); got != filepath.Join("/tmp", "out.run-provenance.json") {
		t.Fatalf("ProvenancePath(no ext) = %q", got)
	}
}

const (
	reviewedClaimEN  = "Baseline support was 47% among surveyed members."
	reviewedClaimZH  = "基线支持率为 47%。"
	reviewedCaveatEN = "The margin of error stays under two points."
	reviewedCaveatZH = "误差范围保持在两个百分点以内。"
)

// reviewedProseChapter is a prose-only chapter: it carries no GenUI sidecar, so
// the per-chapter review record is the only source of its reviewed reading path.
func reviewedProseChapter() testkit.ChapterSpec {
	return testkit.ChapterSpec{
		Index: 1, Slug: "reviewed", Title: "Reviewed Prose", Role: testkit.RoleArticle,
		Blocks: []testkit.Block{
			{Kind: "h1", EN: "Reviewed Prose", ZH: "受审阅的正文"},
			{Kind: "h2", EN: "Baseline", ZH: "基线"},
			{Kind: "p", EN: reviewedClaimEN, ZH: reviewedClaimZH},
			{Kind: "p", EN: reviewedCaveatEN, ZH: reviewedCaveatZH},
		},
	}
}

// reviewedProseRecord builds and signs the reviewed record of that chapter.
func reviewedProseRecord(t *testing.T, chapter *testkit.Chapter) review.Record {
	t.Helper()
	blockFor := func(text string) bundle.Block {
		want := bundle.NormalizeBlockText(text)
		for _, block := range chapter.Blocks {
			if bundle.NormalizeBlockText(block.Text) == want {
				return block
			}
		}
		t.Fatalf("chapter %s has no block %q", chapter.Slug, text)
		return bundle.Block{}
	}
	claimBlock, caveatBlock := blockFor(reviewedClaimEN), blockFor(reviewedCaveatEN)
	record := review.Record{
		SchemaVersion: review.SchemaVersion,
		ChapterID:     "reviewed",
		Langs:         []string{"zh-CN", "en"},
		Evidence: []review.Evidence{
			{ID: "e-base", ChapterID: "reviewed", BlockID: claimBlock.ID, SourceHash: claimBlock.SourceHash, Excerpt: claimBlock.Text},
			{ID: "e-caveat", ChapterID: "reviewed", BlockID: caveatBlock.ID, SourceHash: caveatBlock.SourceHash, Excerpt: caveatBlock.Text},
		},
		Claims: []review.Claim{
			{ID: "c-base", Kind: review.KindReported, Evidence: []string{"e-base"},
				Meaning:  review.Meaning{Subject: "基线支持率", Unit: "%", Value: &review.Number{Amount: "47", Unit: "%"}},
				Requires: []string{"q-caveat"}},
			{ID: "q-caveat", Kind: review.KindAttributed, Evidence: []string{"e-caveat"},
				Meaning: review.Meaning{Subject: "误差限定"}},
		},
		Path: []review.PathItem{
			{ID: "p-base", Kind: review.PathClaim, Heading: "Baseline", ClaimIDs: []string{"c-base"}},
			{ID: "p-caveat", Kind: review.PathClaim, ClaimIDs: []string{"q-caveat"}},
		},
		Expressions: []review.Expression{
			{ID: "claim:c-base", Langs: map[string]review.ExpressionText{
				"zh-CN": {Template: "基线支持率为 {{value:c-base}}。"},
				"en":    {Template: "Baseline support was {{value:c-base}} among surveyed members."},
			}},
			{ID: "claim:q-caveat", Langs: map[string]review.ExpressionText{
				"zh-CN": {Text: reviewedCaveatZH}, "en": {Text: reviewedCaveatEN},
			}},
			{ID: "title:chapter", Langs: map[string]review.ExpressionText{
				"zh-CN": {Text: "受审阅的正文"}, "en": {Text: "Reviewed Prose"},
			}},
		},
	}
	return review.Sign(record, "synthetic-reviewer", review.VerdictApproved, "approved", "2026-12-01T00:00:00Z")
}

func TestExportFlagshipReviewRecordFreshness(t *testing.T) {
	fixture := verifyMiniBook(t, "Flagship Review", []testkit.ChapterSpec{reviewedProseChapter()})
	plan := testkit.ConfirmReadingPlan(fixture, func(string) string { return testkit.TierFull })
	if err := testkit.WriteReadingPlan(fixture.BookDir, plan); err != nil {
		t.Fatalf("write reading plan: %v", err)
	}
	chapter, err := fixture.Chapter("reviewed")
	if err != nil {
		t.Fatal(err)
	}
	outPath := filepath.Join(t.TempDir(), "flagship.html")
	opts := ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN"}

	// A flagship chapter without a per-chapter record stays a legacy bundle.
	if _, err := ExportBook(fixture.BookDir, nil, outPath, opts); err != nil {
		t.Fatalf("flagship chapter without a review record was rejected: %v", err)
	}
	provenance, err := ReadProvenance(ProvenancePath(outPath))
	if err != nil {
		t.Fatal(err)
	}
	if provenance.Chapters[0].ReviewStatus != "unreviewed" {
		t.Fatalf("legacy flagship review status = %q, want unreviewed", provenance.Chapters[0].ReviewStatus)
	}
	if len(provenance.ReadingPlanSummary.Tiers) == 0 || provenance.ReadingPlanSummary.Tiers[bundle.TierFlagship] != 1 {
		t.Fatalf("plan summary does not record the flagship tier: %#v", provenance.ReadingPlanSummary)
	}

	// The per-chapter record is the one review SSOT: a fresh record publishes.
	record := reviewedProseRecord(t, chapter)
	if err := review.Save(chapter.DocPath, record); err != nil {
		t.Fatal(err)
	}
	if _, err := ExportBook(fixture.BookDir, nil, outPath, opts); err != nil {
		t.Fatalf("fresh flagship review was rejected: %v", err)
	}
	provenance, err = ReadProvenance(ProvenancePath(outPath))
	if err != nil {
		t.Fatal(err)
	}
	if provenance.Chapters[0].ReviewStatus != review.StatusFresh {
		t.Fatalf("flagship review status = %q, want %q", provenance.Chapters[0].ReviewStatus, review.StatusFresh)
	}

	// A wording-only edit after approval reports stale_presentation but must
	// still block a formal delivery: the reviewer never approved this wording.
	stale := record
	for index := range stale.Expressions {
		if stale.Expressions[index].ID != "claim:q-caveat" {
			continue
		}
		stale.Expressions[index].Langs["zh-CN"] = review.ExpressionText{Text: reviewedCaveatZH + "（措辞微调）"}
	}
	if err := review.Save(chapter.DocPath, stale); err != nil {
		t.Fatal(err)
	}
	_, err = ExportBook(fixture.BookDir, nil, outPath, opts)
	var reviewErr *review.Error
	if !errors.As(err, &reviewErr) || reviewErr.Code != "STALE_PRESENTATION_REVIEW" {
		t.Fatalf("wording-stale flagship record was not rejected: %v", err)
	}
	// A standalone re-verification of the still-published delivery reports the
	// same drift with the review code, without rewriting anything.
	_, err = Verify(outPath, VerifyOptions{DocPath: chapter.DocPath})
	if !errors.As(err, &reviewErr) || reviewErr.Code != "STALE_PRESENTATION_REVIEW" {
		t.Fatalf("standalone verify did not report the wording drift: %v", err)
	}
	// The release gate itself still refuses a flagship chapter whose per-chapter
	// record is not fresh, even on the relaxed compatibility path.
	_, err = ExportBook(fixture.BookDir, nil, outPath, ExportOptions{
		Mode: bundle.ReadModeTranslated, Lang: "zh-CN", CompatUpstream: true,
	})
	var verification *VerificationError
	if !errors.As(err, &verification) || verification.Code != CodeStaleReviewRecord {
		t.Fatalf("flagship gate accepted a stale per-chapter record: %v", err)
	}
}

func TestVerifyStandaloneWithoutProvenance(t *testing.T) {
	fixture := verifyMiniBook(t, "Comparable", []testkit.ChapterSpec{subjectTableChapter()})
	outPath := filepath.Join(t.TempDir(), "standalone.html")
	if _, err := ExportBook(fixture.BookDir, nil, outPath, ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN"}); err != nil {
		t.Fatalf("baseline export failed: %v", err)
	}
	// A delivery exported before run provenance existed still verifies: the
	// gate falls back to the document's own role/tier/language attributes.
	if err := os.Remove(ProvenancePath(outPath)); err != nil {
		t.Fatal(err)
	}
	report, err := Verify(outPath, VerifyOptions{})
	if err != nil {
		t.Fatalf("standalone verify failed: %v", err)
	}
	if !report.OK || report.Provenance != "absent" || report.ChapterCount != 1 || report.CompatMode != "strict" {
		t.Fatalf("unexpected standalone report: %#v", report)
	}
}

func readExportFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

func TestFormalValidationHonorsReadingPlanTier(t *testing.T) {
	fixture := verifyMiniBook(t, "Tier Gating", []testkit.ChapterSpec{bannedTableChapter()})
	outPath := filepath.Join(t.TempDir(), "tier.html")
	opts := ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN"}

	// A read_only chapter compiles as a prose-only reading face: its legacy
	// GenUI table never reaches the delivery, so the banned-table gate does not
	// apply to it.
	readOnly := testkit.ConfirmReadingPlan(fixture, func(string) string { return testkit.TierSkim })
	readOnly.ConfirmedByUser = false
	if err := testkit.WriteReadingPlan(fixture.BookDir, readOnly); err != nil {
		t.Fatalf("write read_only plan: %v", err)
	}
	result, err := ExportBook(fixture.BookDir, nil, outPath, opts)
	if err != nil {
		t.Fatalf("read_only chapter failed formal export: %v", err)
	}
	if result.ModuleCount != 0 {
		t.Fatalf("read_only chapter compiled %d GenUI modules", result.ModuleCount)
	}
	provenance, err := ReadProvenance(ProvenancePath(outPath))
	if err != nil {
		t.Fatal(err)
	}
	if provenance.Chapters[0].Tier != bundle.TierReadOnly {
		t.Fatalf("provenance tier = %q, want read_only", provenance.Chapters[0].Tier)
	}

	// The same chapter promoted to standard is rejected by the publication gate.
	standard := testkit.ConfirmReadingPlan(fixture, func(string) string { return testkit.TierStandard })
	standard.ConfirmedByUser = false
	if err := testkit.WriteReadingPlan(fixture.BookDir, standard); err != nil {
		t.Fatalf("write standard plan: %v", err)
	}
	_, err = ExportBook(fixture.BookDir, nil, outPath, opts)
	var delivery *DeliveryValidationError
	if !errors.As(err, &delivery) || delivery.Code != CodeGenericKVTable {
		t.Fatalf("standard chapter did not hit the formal gate: %v", err)
	}
}

// proseTableChapter carries an immutable Markdown table whose headers are the
// exact banned key-value pair. The author can never rewrite that prose, so the
// editorial rule may not apply to it.
func proseTableChapter() testkit.ChapterSpec {
	return testkit.ChapterSpec{
		Index: 1, Slug: "prose-table", Title: "Prose Table", Role: testkit.RoleArticle,
		Blocks: []testkit.Block{
			{Kind: "h1", EN: "Prose Table", ZH: "正文表格"},
			{Kind: "h2", EN: "Reported", ZH: "报告"},
			{Kind: "p", EN: "The synthetic source prints one plain two-column table.", ZH: "合成原文只印出一张朴素的两列表格。"},
			{Kind: "table", Rows: [][]string{{"Metric", "Value"}, {"Sediment load", "820"}}},
			{Kind: "p", EN: "No GenUI module restates that original table.", ZH: "没有任何 GenUI 模块复述那张原表。"},
		},
	}
}

// moduleKVChapter states the same banned pair inside an editorial GenUI module.
func moduleKVChapter() testkit.ChapterSpec {
	return testkit.ChapterSpec{
		Index: 1, Slug: "module-table", Title: "Module Table", Role: testkit.RoleArticle, Lax: true,
		Blocks: []testkit.Block{
			{Kind: "h1", EN: "Module Table", ZH: "模块表格"},
			{Kind: "h2", EN: "Tables", ZH: "表格"},
			{Kind: "p", EN: "One GenUI module restates a banned key-value pair.", ZH: "一个 GenUI 模块复述了被禁用的键值对。"},
		},
		Modules: []testkit.Module{
			{Name: "t1", Heading: "Tables", Children: `Title("01 指标表", "md"), Table(["指标", "数值"], [["泥沙负荷", "820"]])`},
		},
	}
}

// TestProseTablesStayExemptFromTheGenericKVGate pins the P1 regression: a
// published delivery whose immutable original prose carries a two-column table
// must verify, while the identical pair inside a GenUI module still fails.
func TestProseTablesStayExemptFromTheGenericKVGate(t *testing.T) {
	fixture := verifyMiniBook(t, "Prose Table", []testkit.ChapterSpec{proseTableChapter()})
	outPath := filepath.Join(t.TempDir(), "prose-table.html")
	if _, err := ExportBook(fixture.BookDir, nil, outPath, ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN"}); err != nil {
		t.Fatalf("immutable prose table was rejected by the formal export gate: %v", err)
	}
	html := readExportFile(t, outPath)
	proseStart := strings.Index(html, `<div class="dr-face dr-face-read"`)
	if proseStart < 0 {
		t.Fatalf("translated delivery has no prose surface")
	}
	prose := html[proseStart:]
	for _, want := range []string{"<table>", "<th", "指标", "数值", `class="dr-translated"`} {
		if !strings.Contains(prose, want) {
			t.Fatalf("prose table is not rendered in the reading face (%q missing)", want)
		}
	}
	for _, marker := range []string{`class="dr-module"`, `data-face-panel="genui"`} {
		if strings.Contains(prose, marker) {
			t.Fatalf("prose surface unexpectedly contains a GenUI module (%q)", marker)
		}
	}
	report, err := Verify(outPath, VerifyOptions{})
	if err != nil || !report.OK {
		t.Fatalf("standalone verify rejected an immutable prose table: %#v %v", report, err)
	}

	// The same pair inside a GenUI module is still banned.
	module := verifyMiniBook(t, "Module Table", []testkit.ChapterSpec{moduleKVChapter()})
	_, err = ExportBook(module.BookDir, nil, filepath.Join(t.TempDir(), "module.html"), ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN"})
	var delivery *DeliveryValidationError
	if !errors.As(err, &delivery) || delivery.Code != CodeGenericKVTable {
		t.Fatalf("GenUI module key-value table was not rejected: %v", err)
	}
}

// TestVerifyCatchesEveryHiddenQualificationForm pins the P2-5 hardening: inline
// hiding, a zero-size style, a screen-reader-only class, and a <noscript>
// wrapper all make a required qualification invisible on the reading path.
func TestVerifyCatchesEveryHiddenQualificationForm(t *testing.T) {
	fixture := verifyMiniBook(t, "Hidden Caveat", []testkit.ChapterSpec{reviewedProseChapter()})
	chapter, err := fixture.Chapter("reviewed")
	if err != nil {
		t.Fatal(err)
	}
	if err := review.Save(chapter.DocPath, reviewedProseRecord(t, chapter)); err != nil {
		t.Fatal(err)
	}
	outPath := filepath.Join(t.TempDir(), "hidden.html")
	if _, err := ExportBook(fixture.BookDir, nil, outPath, ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN"}); err != nil {
		t.Fatalf("baseline reviewed export failed: %v", err)
	}
	base := readExportFile(t, outPath)
	if !strings.Contains(base, reviewedCaveatZH) {
		t.Fatalf("baseline delivery does not render the required caveat")
	}
	cases := []struct {
		name   string
		hidden string
	}{
		{"inline display none", `<span style="display:none">` + reviewedCaveatZH + `</span>`},
		{"inline font size zero", `<span style="font-size:0">` + reviewedCaveatZH + `</span>`},
		{"inline visibility hidden", `<span style="visibility:hidden;letter-spacing:normal">` + reviewedCaveatZH + `</span>`},
		{"zero size box", `<span style="width:0;height:0;overflow:hidden">` + reviewedCaveatZH + `</span>`},
		{"screen reader only class", `<span class="dr-sr-only">` + reviewedCaveatZH + `</span>`},
		{"visually hidden class", `<span class="visually-hidden">` + reviewedCaveatZH + `</span>`},
		{"noscript only", `<noscript>` + reviewedCaveatZH + `</noscript>`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			target := filepath.Join(t.TempDir(), "hidden.html")
			mutated := strings.Replace(base, reviewedCaveatZH, tc.hidden, 1)
			if err := os.WriteFile(target, []byte(mutated), 0o644); err != nil {
				t.Fatal(err)
			}
			_, err := Verify(target, VerifyOptions{DocPath: chapter.DocPath})
			var verification *VerificationError
			if !errors.As(err, &verification) {
				t.Fatalf("hidden qualification was accepted: %v", err)
			}
			found := false
			for _, issue := range verification.Issues {
				if issue.Code == CodeRequiresNotVisible {
					found = true
				}
			}
			if !found {
				t.Fatalf("verify did not report %s: %v", CodeRequiresNotVisible, verification.Issues)
			}
		})
	}
	// A --no-js delivery genuinely reads its <noscript> fallback, so the same
	// wrapper stays a visible qualification there.
	noJSPath := filepath.Join(t.TempDir(), "nojs.html")
	if _, err := ExportBook(fixture.BookDir, nil, noJSPath, ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN", NoJS: true}); err != nil {
		t.Fatalf("no-js reviewed export failed: %v", err)
	}
	noJS := strings.Replace(readExportFile(t, noJSPath), reviewedCaveatZH, `<noscript>`+reviewedCaveatZH+`</noscript>`, 1)
	// Verify a copy without run provenance: the edited file no longer hashes to
	// the recorded digest, and the no-JS reading path is derived from the
	// document itself (no constant runtime present).
	noJSCopy := filepath.Join(t.TempDir(), "nojs-copy.html")
	if err := os.WriteFile(noJSCopy, []byte(noJS), 0o644); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(noJS, "<script") {
		t.Fatalf("--no-js export still emitted a script")
	}
	if _, err := Verify(noJSCopy, VerifyOptions{DocPath: chapter.DocPath}); err != nil {
		t.Fatalf("a --no-js delivery must read its <noscript> fallback: %v", err)
	}
}

func quietRiversChapter() testkit.ChapterSpec {
	return testkit.ChapterSpec{
		Index: 1, Slug: "quiet-rivers", Title: "The Ledger of Quiet Rivers", Role: testkit.RoleArticle,
		Blocks: []testkit.Block{
			{Kind: "h1", EN: "The Ledger of Quiet Rivers", ZH: "静河账簿"},
			{Kind: "h2", EN: "Ledger", ZH: "账簿"},
			{Kind: "p", EN: "The archivist catalogued a synthetic river ledger for five years.", ZH: "这位档案管理员用了五年整理一份合成的河流账簿。"},
		},
	}
}

func reviewedFundingChapter() testkit.ChapterSpec {
	spec := reviewedProseChapter()
	spec.Index = 2
	spec.Slug = "reviewed-funding"
	spec.Title = "Reviewed Funding"
	spec.Blocks[0] = testkit.Block{Kind: "h1", EN: "Reviewed Funding", ZH: "受审阅的资金"}
	return spec
}

// TestVerifyRepeatableDocFlagsResolveRealChapterPrefixes pins P2-2: a
// multi-document delivery verifies with every --doc in export order, and a
// single --doc still resolves to its real chapter prefix (c02, not c01).
func TestVerifyRepeatableDocFlagsResolveRealChapterPrefixes(t *testing.T) {
	fixture := verifyMiniBook(t, "Multi Doc", []testkit.ChapterSpec{quietRiversChapter(), reviewedFundingChapter()})
	first, err := fixture.Chapter("quiet-rivers")
	if err != nil {
		t.Fatal(err)
	}
	second, err := fixture.Chapter("reviewed-funding")
	if err != nil {
		t.Fatal(err)
	}
	if err := review.Save(second.DocPath, reviewedProseRecord(t, second)); err != nil {
		t.Fatal(err)
	}
	outPath := filepath.Join(t.TempDir(), "multi.html")
	docs := []string{first.DocPath, second.DocPath}
	if _, err := ExportChapters(docs, "Multi Doc", outPath, ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN"}); err != nil {
		t.Fatalf("multi-document export failed: %v", err)
	}
	report, err := Verify(outPath, VerifyOptions{DocPaths: docs})
	if err != nil {
		t.Fatalf("verify with every --doc failed: %v", err)
	}
	if !report.OK || report.ChapterCount != 2 {
		t.Fatalf("unexpected multi-document report: %#v", report)
	}
	// Passing only one of the two recorded documents is an input mismatch, never
	// a false success and never a hardcoded c01 binding.
	_, err = Verify(outPath, VerifyOptions{DocPath: second.DocPath})
	var verification *VerificationError
	if !errors.As(err, &verification) || verification.Code != CodeProvenanceMismatch {
		t.Fatalf("partial --doc set was not reported as an input mismatch: %v", err)
	}

	// Without run provenance the chapter prefix still resolves from the rendered
	// chapter attributes/book routing rather than a hardcoded "c01".
	if err := os.Remove(ProvenancePath(outPath)); err != nil {
		t.Fatal(err)
	}
	standalone, err := Verify(outPath, VerifyOptions{DocPaths: []string{second.DocPath}})
	if err != nil {
		t.Fatalf("single --doc without provenance failed: %v", err)
	}
	if !standalone.OK || standalone.Provenance != "absent" {
		t.Fatalf("unexpected standalone report: %#v", standalone)
	}
	// A single --doc that names both documents is still a fingerprint match.
	if _, err := Verify(outPath, VerifyOptions{DocPaths: docs}); err != nil {
		t.Fatalf("verify after provenance removal failed: %v", err)
	}
}

// TestPublishKeepsTheExistingPairWhenProvenanceCannotBeWritten pins P2-3: the
// HTML and its run provenance publish as one atomic pair.
func TestPublishKeepsTheExistingPairWhenProvenanceCannotBeWritten(t *testing.T) {
	good := verifyMiniBook(t, "Atomic", []testkit.ChapterSpec{subjectTableChapter()})
	dir := t.TempDir()
	outPath := filepath.Join(dir, "delivery.html")
	if _, err := ExportBook(good.BookDir, nil, outPath, ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN"}); err != nil {
		t.Fatalf("baseline export failed: %v", err)
	}
	htmlBefore, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	provenanceBefore, err := os.ReadFile(ProvenancePath(outPath))
	if err != nil {
		t.Fatal(err)
	}
	// A directory at the provenance path cannot be replaced by a file, so the
	// second half of the pair can never be published.
	if err := os.Remove(ProvenancePath(outPath)); err != nil {
		t.Fatal(err)
	}
	blocked := ProvenancePath(outPath)
	if err := os.MkdirAll(filepath.Join(blocked, "kept"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, err = ExportBook(good.BookDir, nil, outPath, ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN"})
	if err == nil {
		t.Fatalf("export published over a non-file provenance path")
	}
	htmlAfter, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(htmlAfter) != string(htmlBefore) {
		t.Fatalf("a failed provenance publish rewrote the pre-existing HTML")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".deepread-staging-") || strings.HasPrefix(entry.Name(), ".deepread-backup-") {
			t.Fatalf("a failed paired publish left %q behind", entry.Name())
		}
	}
	// Restoring the provenance path lets the same document republish as a pair.
	if err := os.RemoveAll(blocked); err != nil {
		t.Fatal(err)
	}
	if _, err := ExportBook(good.BookDir, nil, outPath, ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN"}); err != nil {
		t.Fatalf("republish after cleanup failed: %v", err)
	}
	provenanceAfter, err := os.ReadFile(ProvenancePath(outPath))
	if err != nil {
		t.Fatal(err)
	}
	if string(withoutGeneratedAt(provenanceAfter)) != string(withoutGeneratedAt(provenanceBefore)) {
		t.Fatalf("the republished provenance is not the deterministic pair of the same input")
	}
}

// withoutGeneratedAt blanks the one documented non-deterministic provenance field
// (the second-resolution export timestamp) so a determinism assertion never
// depends on two exports landing inside the same wall-clock second.
func withoutGeneratedAt(raw []byte) []byte {
	lines := strings.Split(string(raw), "\n")
	for index, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), `"generatedAt"`) {
			lines[index] = `  "generatedAt": "",`
		}
	}
	return []byte(strings.Join(lines, "\n"))
}

// TestVerifyReportsTheRecordedCheckSet pins Nit 3 and Nit 2: the reported check
// list never disagrees with run provenance, and a standalone verification never
// claims that a delivery was withheld.
func TestVerifyReportsTheRecordedCheckSet(t *testing.T) {
	fixture := verifyMiniBook(t, "Checks", []testkit.ChapterSpec{subjectTableChapter()})
	outPath := filepath.Join(t.TempDir(), "checks.html")
	if _, err := ExportBook(fixture.BookDir, nil, outPath, ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN"}); err != nil {
		t.Fatalf("baseline export failed: %v", err)
	}
	provenance, err := ReadProvenance(ProvenancePath(outPath))
	if err != nil {
		t.Fatal(err)
	}
	report, err := Verify(outPath, VerifyOptions{})
	if err != nil {
		t.Fatalf("verify failed: %v", err)
	}
	if strings.Join(report.Checks, ",") != strings.Join(provenance.ValidationScope.Checks, ",") {
		t.Fatalf("verify checks %v disagree with provenance %v", report.Checks, provenance.ValidationScope.Checks)
	}
	// A book context without provenance reports the clean-rules check it ran.
	bookChecks := reportChecks(verifyScope{bookMode: true})
	if bookChecks[len(bookChecks)-1] != "clean-rules-version" {
		t.Fatalf("book-mode checks do not report clean-rules-version: %v", bookChecks)
	}
	for _, want := range FinalOutputChecks {
		found := false
		for _, check := range bookChecks {
			if check == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("book-mode checks lost %q: %v", want, bookChecks)
		}
	}

	// A defective standalone verification reports the counting message only.
	defective := filepath.Join(t.TempDir(), "defective.html")
	mutated := strings.Replace(readExportFile(t, outPath), "</main>", `<p>This article was downloaded by zlibrary from https://example.com/article</p></main>`, 1)
	if err := os.WriteFile(defective, []byte(mutated), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = Verify(defective, VerifyOptions{})
	var verification *VerificationError
	if !errors.As(err, &verification) {
		t.Fatalf("defective delivery verified: %v", err)
	}
	if strings.Contains(verification.Message, "not published") {
		t.Fatalf("standalone verify claims the delivery was not published: %q", verification.Message)
	}
	if !strings.Contains(verification.Hint, "deepread verify") {
		t.Fatalf("standalone verify hint does not name the verify command: %q", verification.Hint)
	}
}
