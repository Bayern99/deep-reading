package export

// End-to-end #34 suites: the Reviewed Reading Record is the only source of the
// v3 fallback, the citation map, and the rich reader, so one claim edit updates
// every face at once and a hidden caveat, a stale review, an unaccounted image,
// or an incomparable axis can never reach a published delivery.

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"deepread/internal/bundle"
	"deepread/internal/review"
	"deepread/internal/testkit"
	"deepread/internal/view"
)

const (
	exportClaimZH    = "新增资金大多来自强制会费，而不是自愿捐款。"
	exportCaveatZH   = "该比例建立在有限的公开信息之上，细节仍待核实。"
	exportClaimEN    = "Most of the new funding is mandatory dues rather than voluntary grants."
	exportCaveatEN   = "The ratio rests on limited public information."
	exportMediaAltZH = "合成承诺构成图"
)

// buildReviewedExportFixture materializes one synthetic reviewed chapter with a
// qualified claim, a primary figure, and a trilingual expression table.
func buildReviewedExportFixture(t *testing.T) *testkit.ReviewedFixture {
	t.Helper()
	prose := []testkit.ReviewProse{
		{Kind: "h1", EN: "Synthetic Funding Brief", ZH: "合成资金简报"},
		{Kind: "h2", EN: "What the pledge covers", ZH: "承诺覆盖的内容"},
		{Kind: "p", EN: exportClaimEN, ZH: exportClaimZH},
		{Kind: "p", EN: "The reviewed pledge total is 20 million synthetic credits.", ZH: "经审阅的承诺总额为 2,000 万合成信用单位。"},
	}
	figure := &testkit.ReviewImage{
		Path: "assets/figure-1.png", Alt: "Synthetic pledge breakdown", AltZH: exportMediaAltZH,
		Seed: 5, Caption: "Synthetic figure of the pledge split.", CaptionZH: "合成承诺构成示意图。",
	}
	fixture, err := testkit.BuildReviewedChapter(t.TempDir(), "Synthetic Funding Brief", prose, figure, func(ctx testkit.ReviewContext) (review.Record, error) {
		claimBlock, err := ctx.Block(exportClaimEN)
		if err != nil {
			return review.Record{}, err
		}
		amountBlock, err := ctx.Block("The reviewed pledge total is 20 million synthetic credits.")
		if err != nil {
			return review.Record{}, err
		}
		record := review.Record{
			SchemaVersion: review.SchemaVersion,
			ChapterID:     "chapter",
			Langs:         []string{"zh-CN", "en"},
			Evidence: []review.Evidence{
				{ID: "e-claim", ChapterID: "chapter", BlockID: claimBlock.ID, SourceHash: claimBlock.SourceHash, Excerpt: claimBlock.Text},
				{ID: "e-amount", ChapterID: "chapter", BlockID: amountBlock.ID, SourceHash: amountBlock.SourceHash, Excerpt: amountBlock.Text},
				{ID: "e-figure", ChapterID: "chapter", AssetPath: ctx.ImagePath, AssetSHA256: ctx.ImageDigest, FigureIndex: 1},
			},
			Claims: []review.Claim{
				{ID: "c-funding", Kind: review.KindReported, Evidence: []string{"e-claim", "e-figure"},
					Meaning: review.Meaning{Subject: "新增资金构成"}, Requires: []string{"q-funding"}},
				{ID: "q-funding", Kind: review.KindAttributed, Evidence: []string{"e-claim"},
					Meaning: review.Meaning{Subject: "信息有限的限定"}},
				{ID: "c-amount", Kind: review.KindReported, Evidence: []string{"e-amount"},
					Meaning: review.Meaning{Subject: "承诺总额", Unit: "million credits",
						Value: testkit.LocalizedNumber("20", "million credits", map[string]string{
							"zh-CN": "百万合成信用单位", "en": "million credits"})}},
			},
			Path: []review.PathItem{
				{ID: "p-claim", Kind: review.PathClaim, Heading: "What the pledge covers", ClaimIDs: []string{"c-funding"}},
				{ID: "p-caveat", Kind: review.PathClaim, ClaimIDs: []string{"q-funding"}},
				{ID: "p-amount", Kind: review.PathClaim, ClaimIDs: []string{"c-amount"}},
				{ID: "p-figure", Kind: review.PathMedia, MediaID: "m-figure"},
			},
			Media: []review.Media{{
				ID: "m-figure", AssetPath: ctx.ImagePath, AssetSHA256: ctx.ImageDigest,
				Role: review.MediaPrimaryEvidence, Disposition: review.DispositionKeepOnPath, Target: "c-amount",
			}},
			Expressions: []review.Expression{
				{ID: "claim:c-funding", Langs: map[string]review.ExpressionText{
					"zh-CN": {Text: exportClaimZH}, "en": {Text: exportClaimEN},
				}},
				{ID: "claim:q-funding", Langs: map[string]review.ExpressionText{
					"zh-CN": {Text: exportCaveatZH}, "en": {Text: exportCaveatEN},
				}},
				{ID: "claim:c-amount", Langs: map[string]review.ExpressionText{
					"zh-CN": {Template: "经审阅的承诺总额为 {{value:c-amount}}。"},
					"en":    {Template: "The reviewed pledge total is {{value:c-amount}}."},
				}},
				{ID: "title:chapter", Langs: map[string]review.ExpressionText{
					"zh-CN": {Text: "合成资金简报"}, "en": {Text: "Synthetic Funding Brief"},
				}},
				{ID: "media:m-figure", Langs: map[string]review.ExpressionText{
					"zh-CN": {Text: exportMediaAltZH}, "en": {Text: "Synthetic pledge breakdown"},
				}},
				{ID: "caption:m-figure", Langs: map[string]review.ExpressionText{
					"zh-CN": {Text: "原图：合成承诺构成。"}, "en": {Text: "Original figure: synthetic pledge breakdown."},
				}},
			},
		}
		return review.Sign(record, "synthetic-reviewer", review.VerdictApproved, "approved", "2026-12-01T00:00:00Z"), nil
	})
	if err != nil {
		t.Fatalf("build reviewed export fixture: %v", err)
	}
	return fixture
}

func mustCompileRecord(t *testing.T, fixture *testkit.ReviewedFixture, lang string) review.CommitResult {
	t.Helper()
	result, err := review.Commit(fixture.DocPath, review.CommitOptions{Lang: lang, WriteCitations: true})
	if err != nil {
		t.Fatalf("compile reviewed record (%s): %v", lang, err)
	}
	return result
}

func exportReviewed(t *testing.T, docPath, mode string, opts ExportOptions) string {
	t.Helper()
	opts.Mode = mode
	if opts.Lang == "" && mode != bundle.ReadModeOriginal {
		opts.Lang = "zh-CN"
	}
	outPath := filepath.Join(t.TempDir(), "delivery-"+mode+"-"+strings.ReplaceAll(opts.Lang, "-", "")+".html")
	if _, err := Export(docPath, outPath, opts); err != nil {
		t.Fatalf("export reviewed record in %s: %v", mode, err)
	}
	raw, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// chapterModule returns the rendered module section of one chapter.
func chapterModule(t *testing.T, doc, prefix, module string) string {
	t.Helper()
	marker := `<section id="` + prefix + `-g-` + module + `"`
	start := strings.Index(doc, marker)
	if start < 0 {
		t.Fatalf("delivery has no module %s/%s", prefix, module)
	}
	end := strings.Index(doc[start:], "</section>")
	if end < 0 {
		t.Fatalf("module %s/%s is not closed", prefix, module)
	}
	return doc[start : start+end]
}

func TestReviewedRecordDualFaceTrialingualDelivery(t *testing.T) {
	fixture := buildReviewedExportFixture(t)
	compiled := mustCompileRecord(t, fixture, "zh-CN")

	for _, mode := range []string{bundle.ReadModeTranslated, bundle.ReadModeBilingual} {
		doc := exportReviewed(t, fixture.DocPath, mode, ExportOptions{})
		module := chapterModule(t, doc, "c01", compiled.Module)
		visible := defaultVisibleText(module)
		if !strings.Contains(visible, exportClaimZH) {
			t.Fatalf("%s delivery does not show the claim on the default path:\n%s", mode, visible)
		}
		if !strings.Contains(visible, exportCaveatZH) {
			t.Fatalf("%s delivery hides the mandatory caveat behind a collapse or popover:\n%s", mode, visible)
		}
		if !strings.Contains(doc, `alt="`+exportMediaAltZH+`"`) {
			t.Fatalf("%s delivery does not render the primary figure on the default path", mode)
		}
		if !strings.Contains(module, `class="dr-source-chip"`) || !strings.Contains(doc, `class="dr-citation-reverse"`) {
			t.Fatalf("%s delivery lost its bidirectional citation back-links", mode)
		}
		// The bilingual face renders the original through its inline glosses, so
		// the reviewed caveat must stay visible there for both languages.
		path := filepath.Join(t.TempDir(), "verify-"+mode+".html")
		if err := os.WriteFile(path, []byte(doc), 0o644); err != nil {
			t.Fatal(err)
		}
		if report, err := Verify(path, VerifyOptions{DocPath: fixture.DocPath}); err != nil || !report.OK {
			t.Fatalf("%s delivery failed its own verification: %#v %v", mode, report, err)
		}
	}

	// English original face: recompile the same record in English, then read it.
	mustCompileRecord(t, fixture, "en")
	doc := exportReviewed(t, fixture.DocPath, bundle.ReadModeOriginal, ExportOptions{})
	module := chapterModule(t, doc, "c01", DefaultModuleForTest())
	visible := defaultVisibleText(module)
	for _, want := range []string{exportClaimEN, exportCaveatEN, "20 million credits"} {
		if !strings.Contains(visible, want) {
			t.Fatalf("English original delivery lost %q on the default path:\n%s", want, visible)
		}
	}
	if !strings.Contains(module, `class="dr-source-chip"`) {
		t.Fatalf("English original delivery lost its citation back-links")
	}
}

var imgTagRE = regexp.MustCompile(`<img[^>]*>`)

// DefaultModuleForTest names the compiled module of the reviewed fixture.
func DefaultModuleForTest() string { return review.DefaultModule }

func TestReviewedRecordSingleSourceMutationUpdatesEveryFace(t *testing.T) {
	fixture := buildReviewedExportFixture(t)
	first := mustCompileRecord(t, fixture, "zh-CN")
	citationsBefore, err := bundle.LoadCitations(fixture.DocPath)
	if err != nil {
		t.Fatal(err)
	}
	before := exportReviewed(t, fixture.DocPath, bundle.ReadModeBilingual, ExportOptions{})
	// The Chinese delivery prints the reviewed per-language unit, never the raw
	// English unit the record was authored in.
	if !strings.Contains(before, "20 百万合成信用单位") || strings.Contains(before, "20 million credits") {
		t.Fatalf("baseline delivery does not show the localized reviewed amount")
	}

	// One claim edit in the record: re-sign, recompile, re-export.
	record := fixture.Record
	for index := range record.Claims {
		if record.Claims[index].ID == "c-amount" {
			record.Claims[index].Meaning.Value = testkit.LocalizedNumber("24", "million credits", map[string]string{
				"zh-CN": "百万合成信用单位", "en": "million credits"})
		}
	}
	record = review.Sign(record, "synthetic-reviewer", review.VerdictApproved, "amount corrected", "2026-12-02T00:00:00Z")
	if err := review.Save(fixture.DocPath, record); err != nil {
		t.Fatal(err)
	}
	fixture.Record = record
	second := mustCompileRecord(t, fixture, "zh-CN")
	if second.SemanticDigest == first.SemanticDigest {
		t.Fatalf("semantic digest did not move with the claim amount")
	}
	after := exportReviewed(t, fixture.DocPath, bundle.ReadModeBilingual, ExportOptions{})
	if strings.Contains(after, "20 百万合成信用单位") {
		t.Fatalf("stale amount survived the recompile")
	}
	if !strings.Contains(after, "24 百万合成信用单位") {
		t.Fatalf("corrected amount did not reach the bilingual delivery")
	}
	sidecar, err := os.ReadFile(bundle.ViewPath(fixture.DocPath))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(sidecar), "24 百万合成信用单位") || strings.Contains(string(sidecar), "20 百万合成信用单位") {
		t.Fatalf("v3 sidecar was not recompiled from the mutated record")
	}
	citationsAfter, err := bundle.LoadCitations(fixture.DocPath)
	if err != nil {
		t.Fatal(err)
	}
	if citationFingerprint(citationsAfter) != citationFingerprint(citationsBefore) {
		t.Fatalf("citations changed even though the evidence bindings did not")
	}
}

func TestReviewedRecordBlocksFormalExport(t *testing.T) {
	t.Run("semantically stale review", func(t *testing.T) {
		fixture := buildReviewedExportFixture(t)
		mustCompileRecord(t, fixture, "zh-CN")
		record := fixture.Record
		for index := range record.Claims {
			if record.Claims[index].ID == "c-funding" {
				record.Claims[index].Meaning.Subject = "改动过的主张含义"
			}
		}
		if err := review.Save(fixture.DocPath, record); err != nil {
			t.Fatal(err)
		}
		outPath := filepath.Join(t.TempDir(), "stale.html")
		_, err := Export(fixture.DocPath, outPath, ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN"})
		if err == nil {
			t.Fatalf("stale reviewed record was published")
		}
		var verification *VerificationError
		var recordError *review.Error
		switch {
		case errors.As(err, &verification) && verification.Code == CodeStaleReviewRecord:
		case errors.As(err, &recordError) && recordError.Code == "STALE_REVIEW_RECORD":
		default:
			t.Fatalf("stale reviewed record was not rejected with STALE_REVIEW_RECORD: %v", err)
		}
		if _, statErr := os.Stat(outPath); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("a rejected delivery still published HTML")
		}
	})

	t.Run("unaccounted original image", func(t *testing.T) {
		fixture := buildReviewedExportFixture(t)
		mustCompileRecord(t, fixture, "zh-CN")
		record := fixture.Record
		record.Media = nil
		record = review.Sign(record, "synthetic-reviewer", review.VerdictApproved, "image dropped", "2026-12-02T00:00:00Z")
		if err := review.Save(fixture.DocPath, record); err != nil {
			t.Fatal(err)
		}
		_, err := Export(fixture.DocPath, filepath.Join(t.TempDir(), "unaccounted.html"),
			ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN"})
		var reviewErr *review.Errors
		if !errors.As(err, &reviewErr) {
			t.Fatalf("unaccounted media was not rejected: %v", err)
		}
		found := false
		for _, item := range reviewErr.Errors {
			if item.Code == "UNACCOUNTED_MEDIA" {
				found = true
			}
		}
		if !found {
			t.Fatalf("rejection did not report UNACCOUNTED_MEDIA: %v", err)
		}
	})

	t.Run("hidden qualification", func(t *testing.T) {
		fixture := buildReviewedExportFixture(t)
		mustCompileRecord(t, fixture, "zh-CN")
		record := fixture.Record
		for index := range record.Path {
			if record.Path[index].ID == "p-caveat" {
				record.Path[index].Visibility = review.VisibilityHover
			}
		}
		record = review.Sign(record, "synthetic-reviewer", review.VerdictApproved, "hover caveat", "2026-12-02T00:00:00Z")
		if err := review.Save(fixture.DocPath, record); err != nil {
			t.Fatal(err)
		}
		_, err := Export(fixture.DocPath, filepath.Join(t.TempDir(), "hidden.html"),
			ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN"})
		var reviewErr *review.Error
		if !errors.As(err, &reviewErr) || reviewErr.Code != "REQUIRES_NOT_ON_PATH" {
			t.Fatalf("hover-only caveat was not rejected: %v", err)
		}
	})

	t.Run("sidecar not compiled from the record", func(t *testing.T) {
		fixture := buildReviewedExportFixture(t)
		mustCompileRecord(t, fixture, "zh-CN")
		// A hand-written sidecar that no longer matches the reviewed record.
		docBytes, err := os.ReadFile(fixture.DocPath)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := bundle.LoadManifest(fixture.DocPath, docBytes); err != nil {
			t.Fatal(err)
		}
		if _, err := view.Write(fixture.DocPath, view.WriteOptions{
			StatementsText: "root = Col([])",
			Sources:        map[string]view.SourceRef{},
			Profile:        bundle.ProfileCanvas,
			FormalDelivery: true,
		}); err != nil {
			t.Fatalf("write unrelated sidecar: %v", err)
		}
		_, err = Export(fixture.DocPath, filepath.Join(t.TempDir(), "drifted.html"),
			ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN"})
		var verification *VerificationError
		if !errors.As(err, &verification) || verification.Code != CodeStaleReviewRecord {
			t.Fatalf("record/sidecar drift was not rejected: %v", err)
		}
	})
}

func TestReviewedRecordFlagshipApprovalGate(t *testing.T) {
	fixture := buildReviewedExportFixture(t)
	mustCompileRecord(t, fixture, "zh-CN")
	// Publish as a flagsip-flavoured single-document plan: the record itself is
	// what the gate depends on, so a stale one must block and a fresh one pass.
	if _, err := Export(fixture.DocPath, filepath.Join(t.TempDir(), "fresh.html"),
		ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN"}); err != nil {
		t.Fatalf("fresh reviewed record was rejected: %v", err)
	}
	outPath := filepath.Join(t.TempDir(), "fresh.html")
	result, err := Export(fixture.DocPath, outPath, ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN"})
	if err != nil {
		t.Fatal(err)
	}
	provenance, err := ReadProvenance(result.ProvenancePath)
	if err != nil {
		t.Fatal(err)
	}
	if provenance.Chapters[0].ReviewStatus != review.StatusFresh {
		t.Fatalf("provenance review status = %q, want %q", provenance.Chapters[0].ReviewStatus, review.StatusFresh)
	}
}

func TestVerifyReviewVisibilityGate(t *testing.T) {
	fixture := buildReviewedExportFixture(t)
	compiled := mustCompileRecord(t, fixture, "zh-CN")
	outPath := filepath.Join(t.TempDir(), "delivery.html")
	if _, err := Export(fixture.DocPath, outPath, ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN"}); err != nil {
		t.Fatalf("baseline export: %v", err)
	}
	raw, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	// A reviewer-approved delivery verifies cleanly against its live chapter.
	if _, err := Verify(outPath, VerifyOptions{DocPath: fixture.DocPath}); err != nil {
		t.Fatalf("baseline verify: %v", err)
	}
	if !strings.Contains(string(raw), compiled.Module) {
		t.Fatalf("delivery does not name the compiled module")
	}

	// Hiding the qualification (moving it into a collapsed disclosure) is caught
	// by the rendered gate even when the record on disk is unchanged.
	hidden := strings.Replace(string(raw), exportCaveatZH, "该限定已被收起", 1)
	hiddenPath := filepath.Join(t.TempDir(), "hidden.html")
	if err := os.WriteFile(hiddenPath, []byte(hidden), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = Verify(hiddenPath, VerifyOptions{DocPath: fixture.DocPath})
	var verification *VerificationError
	if !errors.As(err, &verification) {
		t.Fatalf("hiding the caveat passed verification: %v", err)
	}
	found := false
	for _, issue := range verification.Issues {
		if issue.Code == CodeRequiresNotVisible {
			found = true
		}
	}
	if !found {
		t.Fatalf("verification did not report REQUIRES_NOT_VISIBLE: %v", err)
	}

	// Dropping every <img> removes the primary figure from the delivered path.
	noFigure := imgTagRE.ReplaceAllString(string(raw), "")
	figurePath := filepath.Join(t.TempDir(), "nofigure.html")
	if err := os.WriteFile(figurePath, []byte(noFigure), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = Verify(figurePath, VerifyOptions{DocPath: fixture.DocPath})
	if err == nil {
		t.Fatalf("dropping the primary figure passed verification")
	}
	foundFigure := false
	var figureVerification *VerificationError
	if errors.As(err, &figureVerification) {
		for _, issue := range figureVerification.Issues {
			if issue.Code == CodePrimaryMediaNotVisible {
				foundFigure = true
			}
		}
	}
	if !foundFigure {
		t.Fatalf("verification did not report PRIMARY_MEDIA_NOT_VISIBLE: %v", err)
	}
}

func TestLegacyBundlesWithoutReviewRecordStillExport(t *testing.T) {
	fixture := verifyMiniBook(t, "Legacy Compatible", []testkit.ChapterSpec{subjectTableChapter()})
	chapter, err := fixture.Chapter("comparable")
	if err != nil {
		t.Fatal(err)
	}
	if _, found, err := review.Load(chapter.DocPath); err != nil || found {
		t.Fatalf("legacy chapter reported a review record: found=%v err=%v", found, err)
	}
	outPath := filepath.Join(t.TempDir(), "legacy.html")
	if _, err := ExportBook(fixture.BookDir, nil, outPath, ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN"}); err != nil {
		t.Fatalf("legacy bundle without a review record stopped exporting: %v", err)
	}
	if _, err := Verify(outPath, VerifyOptions{BookDir: fixture.BookDir}); err != nil {
		t.Fatalf("legacy bundle without a review record stopped verifying: %v", err)
	}
	provenance, err := ReadProvenance(ProvenancePath(outPath))
	if err != nil {
		t.Fatal(err)
	}
	if provenance.Chapters[0].ReviewStatus != "unreviewed" {
		t.Fatalf("legacy chapter review status = %q, want unreviewed", provenance.Chapters[0].ReviewStatus)
	}
}

// buildReviewedCalcFixture materializes one synthetic chapter whose derived
// values must be recomputed, labelled, and separated from reported figures.
func buildReviewedCalcFixture(t *testing.T) *testkit.ReviewedFixture {
	t.Helper()
	prose := []testkit.ReviewProse{
		{Kind: "h1", EN: "Synthetic Risk Brief", ZH: "合成风险简报"},
		{Kind: "h2", EN: "Reported risk", ZH: "报告风险"},
		{Kind: "p", EN: "Reported risk fell 47% against the same baseline.", ZH: "相对同一基准，报告风险下降了 47%。"},
		{Kind: "p", EN: "The report adds a further 2% without saying points or relative.", ZH: "报告再补充「再降 2%」，但未说明是百分点还是相对下降。"},
	}
	fixture, err := testkit.BuildReviewedChapter(t.TempDir(), "Synthetic Risk Brief", prose, nil, func(ctx testkit.ReviewContext) (review.Record, error) {
		base, err := ctx.Block("Reported risk fell 47% against the same baseline.")
		if err != nil {
			return review.Record{}, err
		}
		extra, err := ctx.Block("The report adds a further 2% without saying points or relative.")
		if err != nil {
			return review.Record{}, err
		}
		record := review.Record{
			SchemaVersion: review.SchemaVersion,
			ChapterID:     "chapter",
			Langs:         []string{"zh-CN", "en"},
			Evidence: []review.Evidence{
				{ID: "e-base", ChapterID: "chapter", BlockID: base.ID, SourceHash: base.SourceHash, Excerpt: base.Text},
				{ID: "e-extra", ChapterID: "chapter", BlockID: extra.ID, SourceHash: extra.SourceHash, Excerpt: extra.Text},
			},
			Claims: []review.Claim{
				{ID: "c-base", Kind: review.KindReported, Evidence: []string{"e-base"},
					Meaning: review.Meaning{Subject: "基准降幅", Unit: "%", Value: &review.Number{Amount: "47", Unit: "%"}}},
				{ID: "c-extra", Kind: review.KindReported, Evidence: []string{"e-extra"},
					Meaning: review.Meaning{Subject: "再降幅度", Unit: "%", Value: &review.Number{Amount: "2", Unit: "%"}}},
				{ID: "c-pp", Kind: review.KindComputed, Evidence: []string{"e-base", "e-extra"},
					Meaning: review.Meaning{Subject: "百分点相加", Unit: "%"}},
				{ID: "c-relative", Kind: review.KindComputed, Evidence: []string{"e-base", "e-extra"},
					Meaning: review.Meaning{Subject: "相对剩余风险下降", Unit: "%"}},
			},
			Calculations: []review.Calculation{
				{ID: "k-pp", ClaimID: "c-pp", Op: review.OpPctPointAdd,
					Inputs:     []review.CalcInput{{Ref: "claim:c-base"}, {Ref: "claim:c-extra", Unit: "%"}},
					Unit:       "%",
					Assumption: review.Assumption{ID: "assumption-pp", Text: "把「再降 2%」读作 2 个百分点", Unit: "%"},
					Precision:  0},
				{ID: "k-relative", ClaimID: "c-relative", Op: review.OpRelativeRemainingReduction,
					Inputs:     []review.CalcInput{{Ref: "claim:c-base"}, {Ref: "claim:c-extra", Role: "reduction"}},
					Unit:       "%",
					Assumption: review.Assumption{ID: "assumption-relative", Text: "把「再降 2%」读作对剩余风险的相对下降", Unit: "%"},
					Precision:  2},
			},
			Path: []review.PathItem{
				{ID: "p-base", Kind: review.PathClaim, Heading: "Reported risk", ClaimIDs: []string{"c-base", "c-extra"}},
				{ID: "p-pp", Kind: review.PathCalculation, CalculationID: "k-pp", ClaimIDs: []string{"c-pp"}},
				{ID: "p-relative", Kind: review.PathCalculation, CalculationID: "k-relative", ClaimIDs: []string{"c-relative"}},
			},
			Expressions: []review.Expression{
				{ID: "claim:c-base", Langs: map[string]review.ExpressionText{"zh-CN": {Text: "报告风险下降 47%。"}, "en": {Text: "Reported risk fell 47%."}}},
				{ID: "claim:c-extra", Langs: map[string]review.ExpressionText{"zh-CN": {Text: "报告再补充 2%。"}, "en": {Text: "The report adds a further 2%."}}},
				{ID: "claim:c-pp", Langs: map[string]review.ExpressionText{
					"zh-CN": {Template: "按百分点相加，结果为 {{calc:k-pp}}。"},
					"en":    {Template: "Added as percentage points: {{calc:k-pp}}."},
				}},
				{ID: "claim:c-relative", Langs: map[string]review.ExpressionText{
					"zh-CN": {Template: "按剩余风险的相对下降，结果为 {{calc:k-relative}}。"},
					"en":    {Template: "As a relative reduction of remaining risk: {{calc:k-relative}}."},
				}},
				{ID: "title:chapter", Langs: map[string]review.ExpressionText{"zh-CN": {Text: "合成风险简报"}, "en": {Text: "Synthetic Risk Brief"}}},
			},
		}
		return review.Sign(record, "synthetic-reviewer", review.VerdictApproved, "approved", "2026-12-01T00:00:00Z"), nil
	})
	if err != nil {
		t.Fatalf("build reviewed calculation fixture: %v", err)
	}
	return fixture
}

func TestReviewedCalculationDeliverySeparatesInputsFormulaAndResult(t *testing.T) {
	fixture := buildReviewedCalcFixture(t)
	compiled := mustCompileRecord(t, fixture, "zh-CN")
	doc := exportReviewed(t, fixture.DocPath, bundle.ReadModeTranslated, ExportOptions{})
	module := chapterModule(t, doc, "c01", compiled.Module)
	visible := defaultVisibleText(module)
	for _, want := range []string{"49%", "48.06%", "百分点", "剩余风险", "假设", "公式", "报告输入"} {
		if !strings.Contains(visible, want) {
			t.Fatalf("calculation delivery lost %q on the default path:\n%s", want, visible)
		}
	}
	if strings.Contains(visible, "{{calc:") {
		t.Fatalf("calculation delivery still contains an unresolved slot")
	}

	outPath := filepath.Join(t.TempDir(), "calc.html")
	if _, err := Export(fixture.DocPath, outPath, ExportOptions{Mode: bundle.ReadModeTranslated, Lang: "zh-CN"}); err != nil {
		t.Fatalf("export calculation delivery: %v", err)
	}
	if _, err := Verify(outPath, VerifyOptions{DocPath: fixture.DocPath}); err != nil {
		t.Fatalf("calculation delivery failed verification: %v", err)
	}
	raw, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	stripped := strings.ReplaceAll(string(raw), "48.06%", "")
	strippedPath := filepath.Join(t.TempDir(), "stripped.html")
	if err := os.WriteFile(strippedPath, []byte(stripped), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = Verify(strippedPath, VerifyOptions{DocPath: fixture.DocPath})
	if err == nil {
		t.Fatalf("a missing recomputed result passed verification")
	}
	found := false
	var verification *VerificationError
	if errors.As(err, &verification) {
		for _, issue := range verification.Issues {
			if issue.Code == CodeCalculationNotVisible {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("verification did not report CALCULATION_NOT_VISIBLE: %v", err)
	}
}
