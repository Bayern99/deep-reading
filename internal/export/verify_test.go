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
			name: "banned generic table", source: translated,
			mutate: func(html string) string {
				return strings.Replace(html, "</main>", `<table><thead><tr><th>指标</th><th>数值</th></tr></thead><tbody><tr><td>降水</td><td>820</td></tr></tbody></table></main>`, 1)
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
	if err := os.WriteFile(compatTarget, []byte(strings.Replace(translated, "</main>", `<table><thead><tr><th>指标</th><th>数值</th></tr></thead></table></main>`, 1)), 0o644); err != nil {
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

func TestExportFlagshipReviewRecordFreshness(t *testing.T) {
	spec := subjectTableChapter()
	fixture := verifyMiniBook(t, "Flagship Review", []testkit.ChapterSpec{spec})
	plan := testkit.ConfirmReadingPlan(fixture, func(string) string { return testkit.TierFull })
	if err := testkit.WriteReadingPlan(fixture.BookDir, plan); err != nil {
		t.Fatalf("write reading plan: %v", err)
	}
	outPath := filepath.Join(t.TempDir(), "flagship.html")
	opts := ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN"}

	// Before #34 lands a delivery without a review record stays publishable.
	if _, err := ExportBook(fixture.BookDir, nil, outPath, opts); err != nil {
		t.Fatalf("flagship chapter without a review record was rejected: %v", err)
	}

	chapter, err := fixture.Chapter("comparable")
	if err != nil {
		t.Fatal(err)
	}
	snap, err := bundle.LoadDocSnapshot(chapter.DocPath, "")
	if err != nil {
		t.Fatal(err)
	}
	digest := chapterContentHash("comparable", snap.Manifest.Revision, snap.ViewBytes, snap.Manifest.SourceDigest)
	if err := os.MkdirAll(filepath.Dir(ReviewRecordPath(fixture.BookDir)), 0o755); err != nil {
		t.Fatal(err)
	}
	writeRecord := func(value string) {
		raw, marshalErr := json.Marshal(map[string]any{
			"schemaVersion": 1,
			"chapters":      map[string]any{"comparable": map[string]string{"status": "approved", "digest": value}},
		})
		if marshalErr != nil {
			t.Fatal(marshalErr)
		}
		if err := os.WriteFile(ReviewRecordPath(fixture.BookDir), raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeRecord(strings.Repeat("0", 64))
	_, err = ExportBook(fixture.BookDir, nil, outPath, opts)
	var verification *VerificationError
	if !errors.As(err, &verification) || verification.Code != CodeStaleReviewRecord {
		t.Fatalf("stale flagship review was not rejected: %v", err)
	}

	writeRecord(digest)
	if _, err := ExportBook(fixture.BookDir, nil, outPath, opts); err != nil {
		t.Fatalf("fresh flagship review was rejected: %v", err)
	}
	provenance, err := ReadProvenance(ProvenancePath(outPath))
	if err != nil {
		t.Fatal(err)
	}
	if len(provenance.ReadingPlanSummary.Tiers) == 0 || provenance.ReadingPlanSummary.Tiers[bundle.TierFlagship] != 1 {
		t.Fatalf("plan summary does not record the flagship tier: %#v", provenance.ReadingPlanSummary)
	}
	if !provenance.ReadingPlanSummary.Confirmed || provenance.Chapters[0].ReviewStatus != "recorded" {
		t.Fatalf("provenance did not record the confirmed plan/review: %#v", provenance)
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
