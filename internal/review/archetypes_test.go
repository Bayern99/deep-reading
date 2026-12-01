package review_test

// The four vertical #34 archetypes, positive and mutated. Every fixture is an
// original synthetic chapter built by internal/testkit; no real periodical text
// or private artwork is involved.

import (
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
	"deepread/internal/view"
)

func containsCode(codes []string, want string) bool {
	for _, code := range codes {
		if code == want {
			return true
		}
	}
	return false
}

func errorCodes(err error) []string {
	if err == nil {
		return nil
	}
	var many *review.Errors
	if errors.As(err, &many) {
		out := make([]string, 0, len(many.Errors))
		for _, item := range many.Errors {
			out = append(out, item.Code)
		}
		return out
	}
	var single *review.Error
	if errors.As(err, &single) {
		return []string{single.Code}
	}
	return []string{"<" + err.Error() + ">"}
}

func assertCode(t *testing.T, err error, want string) *review.Error {
	t.Helper()
	if err == nil {
		t.Fatalf("expected %s, got no error", want)
	}
	var many *review.Errors
	if errors.As(err, &many) {
		for _, item := range many.Errors {
			if item.Code == want {
				return item
			}
		}
	}
	var single *review.Error
	if errors.As(err, &single) && single.Code == want {
		return single
	}
	t.Fatalf("expected code %s, got %v", want, err)
	return nil
}

// ---------------------------------------------------------------------------
// Archetype 1: funding claim + caveat + primary figure + trilingual backlinks
// ---------------------------------------------------------------------------

type fundingFixture struct {
	fixture *testkit.ReviewedFixture
	record  review.Record
}

const (
	fundingClaimText  = "新增资金大多来自强制会费，而不是自愿捐款。"
	fundingCaveatText = "该比例建立在有限的公开信息之上，细节仍待核实。"
	fundingAmountText = "经审阅的承诺总额为 2,000 万合成信用单位。"
	enClaimText       = "Most of the new funding is mandatory dues rather than voluntary grants."
	enAmountText      = "The reviewed pledge total is 20 million synthetic credits."
)

func buildFundingFixture(t *testing.T) *fundingFixture {
	t.Helper()
	prose := []testkit.ReviewProse{
		{Kind: "h1", EN: "Synthetic Funding Brief", ZH: "合成资金简报"},
		{Kind: "h2", EN: "What the pledge covers", ZH: "承诺覆盖的内容"},
		{Kind: "p", EN: enClaimText, ZH: fundingClaimText},
		{Kind: "p", EN: enAmountText, ZH: fundingAmountText},
	}
	figure := &testkit.ReviewImage{
		Path: "assets/figure-1.png", Alt: "Synthetic pledge breakdown", AltZH: "合成承诺构成图",
		Seed: 3, Caption: "Synthetic figure of the pledge split.", CaptionZH: "合成承诺构成示意图。",
	}
	fixture, err := testkit.BuildReviewedChapter(t.TempDir(), "Synthetic Funding Brief", prose, figure, func(ctx testkit.ReviewContext) (review.Record, error) {
		claimBlock, err := ctx.Block(enClaimText)
		if err != nil {
			return review.Record{}, err
		}
		amountBlock, err := ctx.Block(enAmountText)
		if err != nil {
			return review.Record{}, err
		}
		record := review.Record{
			SchemaVersion: review.SchemaVersion,
			ChapterID:     "funding",
			Langs:         []string{"zh-CN", "en", "ja"},
			Evidence: []review.Evidence{
				{ID: "e-claim", ChapterID: "funding", BlockID: claimBlock.ID, SourceHash: claimBlock.SourceHash,
					Excerpt: claimBlock.Text, ExcerptHash: bundle.BlockSourceHash(bundle.NormalizeBlockText(claimBlock.Text))},
				{ID: "e-amount", ChapterID: "funding", BlockID: amountBlock.ID, SourceHash: amountBlock.SourceHash,
					Excerpt: amountBlock.Text, ExcerptHash: bundle.BlockSourceHash(bundle.NormalizeBlockText(amountBlock.Text))},
				{ID: "e-figure", ChapterID: "funding", AssetPath: ctx.ImagePath, AssetSHA256: ctx.ImageDigest, FigureIndex: 1},
			},
			Claims: []review.Claim{
				{ID: "c-funding", Kind: review.KindReported, Evidence: []string{"e-claim", "e-figure"},
					Meaning:  review.Meaning{Subject: "新增资金构成", Unit: "%", Certainty: "limited"},
					Requires: []string{"q-funding"}},
				{ID: "q-funding", Kind: review.KindAttributed, Evidence: []string{"e-claim"},
					Meaning: review.Meaning{Subject: "信息有限的限定"}},
				{ID: "c-amount", Kind: review.KindReported, Evidence: []string{"e-amount"},
					Meaning: review.Meaning{Subject: "承诺总额", Unit: "million credits",
						Value: testkit.LocalizedNumber("20", "million credits", map[string]string{
							"zh-CN": "百万合成信用单位", "en": "million credits", "ja": "百万合成クレジット"})}},
			},
			Path: []review.PathItem{
				{ID: "p-funding", Kind: review.PathClaim, Heading: "What the pledge covers", ClaimIDs: []string{"c-funding"}},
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
					"zh-CN": {Text: fundingClaimText}, "en": {Text: enClaimText}, "ja": {Text: "新規資金の大半は強制会費による。"},
				}},
				{ID: "claim:q-funding", Langs: map[string]review.ExpressionText{
					"zh-CN": {Text: fundingCaveatText}, "en": {Text: "The ratio rests on limited public information."},
					"ja": {Text: "この比率は限られた公開情報に基づく。"},
				}},
				{ID: "claim:c-amount", Langs: map[string]review.ExpressionText{
					"zh-CN": {Template: "经审阅的承诺总额为 {{value:c-amount}}。"},
					"en":    {Template: "The reviewed pledge total is {{value:c-amount}}."},
					"ja":    {Template: "確認済みの拠出総額は {{value:c-amount}}。"},
				}},
				{ID: "title:chapter", Langs: map[string]review.ExpressionText{
					"zh-CN": {Text: "合成资金简报"}, "en": {Text: "Synthetic Funding Brief"}, "ja": {Text: "合成資金ブリーフ"},
				}},
				{ID: "media:m-figure", Langs: map[string]review.ExpressionText{
					"zh-CN": {Text: "合成承诺构成图"}, "en": {Text: "Synthetic pledge breakdown"}, "ja": {Text: "合成拠出内訳図"},
				}},
				{ID: "caption:m-figure", Langs: map[string]review.ExpressionText{
					"zh-CN": {Text: "原图：合成承诺构成。"}, "en": {Text: "Original figure: synthetic pledge breakdown."},
					"ja": {Text: "原図：合成拠出内訳。"},
				}},
			},
		}
		record = review.Sign(record, "synthetic-reviewer", review.VerdictApproved, "approved synthetic review", "2026-12-01T00:00:00Z")
		return record, nil
	})
	if err != nil {
		t.Fatalf("build reviewed funding fixture: %v", err)
	}
	return &fundingFixture{fixture: fixture, record: fixture.Record}
}

func TestArchetypeFundingCaveatFigureAndTrilingualCompile(t *testing.T) {
	funding := buildFundingFixture(t)
	fixture := funding.fixture

	compiled, err := review.Compile(funding.record, inputFor(t, fixture), review.CompileOptions{Lang: "zh-CN", RequireApproved: true})
	if err != nil {
		t.Fatalf("compile approved record: %v", err)
	}
	joined := strings.Join(compiled.Statements, "\n")
	if !strings.Contains(joined, fundingCaveatText) {
		t.Fatalf("compiled v3 sidecar does not carry the required qualification:\n%s", joined)
	}
	if !strings.Contains(joined, "assets/figure-1.png") {
		t.Fatalf("compiled v3 sidecar does not carry the primary figure:\n%s", joined)
	}
	if len(compiled.Citations) == 0 {
		t.Fatalf("compiled record produced no citation map")
	}
	cited := 0
	for _, sources := range compiled.Citations {
		for _, blocks := range sources {
			cited += len(blocks)
		}
	}
	if cited != 2 {
		t.Fatalf("citation map cites %d evidence block(s), want 2", cited)
	}
	for sourceID, ref := range compiled.Sources {
		if strings.TrimSpace(ref.Heading) == "" {
			t.Fatalf("source %q has no heading", sourceID)
		}
	}

	// The compiled sidecar is a real Mark Go Go v3 document.
	raw, err := view.BuildCompactedEnvelope(compiled.Statements, compiled.Sources, "review-compiler", "synthetic", zeroTime())
	if err != nil {
		t.Fatalf("build v3 envelope: %v", err)
	}
	parsed, err := view.ReadView(raw)
	if err != nil {
		t.Fatalf("compiled sidecar is not a readable v3 view: %v", err)
	}
	if len(parsed.Envelope.A2UI) != 1 || parsed.Envelope.A2UI[0].CreateSurface == nil {
		t.Fatalf("compiled sidecar must be a single createSurface")
	}
	if err := testkit.CompileStatements(fixture.DocPath, compiled.Statements, compiled.Sources, bundle.ProfileCanvas); err != nil {
		t.Fatalf("compiled sidecar fails the formal delivery gate: %v", err)
	}
	// The Chinese delivery must never mix untranslated English into the canvas.
	docBytes, err := os.ReadFile(fixture.DocPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := view.ValidateForDelivery(fixture.DocPath, docBytes, compiled.Statements, compiled.Sources, bundle.ProfileCanvas, "zh-CN", bundle.ReadModeTranslated); err != nil {
		t.Fatalf("compiled zh-CN sidecar is not a translated canvas: %v", err)
	}

	// Trilingual: the same record compiles to three distinct wordings while the
	// citation map stays identical, so backlinks work in every language.
	languages := map[string]*review.Compiled{}
	for _, lang := range []string{"zh-CN", "en", "ja"} {
		result, err := review.Compile(funding.record, inputFor(t, fixture), review.CompileOptions{Lang: lang, RequireApproved: true})
		if err != nil {
			t.Fatalf("compile %s: %v", lang, err)
		}
		languages[lang] = result
	}
	for lang, result := range languages {
		if err := testkit.CompileStatements(fixture.DocPath, result.Statements, result.Sources, bundle.ProfileCanvas); err != nil {
			t.Fatalf("compiled %s sidecar fails the delivery gate: %v", lang, err)
		}
		for _, sourceID := range []string{"s1"} {
			if _, ok := result.Citations[result.Module][sourceID]; !ok {
				t.Fatalf("%s compile lost citation source %q: %#v", lang, sourceID, result.Citations)
			}
		}
	}
	if strings.Join(languages["zh-CN"].Statements, "\n") == strings.Join(languages["en"].Statements, "\n") {
		t.Fatalf("zh-CN and en compilations are identical; the expression table was ignored")
	}
	if !strings.Contains(strings.Join(languages["en"].Statements, "\n"), "limited public information") {
		t.Fatalf("en compile does not carry the English caveat")
	}
	if !strings.Contains(strings.Join(languages["ja"].Statements, "\n"), "限られた公開情報") {
		t.Fatalf("ja compile does not carry the Japanese caveat")
	}

	// Committing publishes the sidecar and the citation map atomically.
	result, err := fixture.CompileReviewed("zh-CN")
	if err != nil {
		t.Fatalf("commit reviewed record: %v", err)
	}
	if result.Citations == 0 || result.Revision != 1 || result.Status != review.StatusFresh {
		t.Fatalf("unexpected commit result: %#v", result)
	}
	if _, err := os.Stat(bundle.CitationsPath(fixture.DocPath)); err != nil {
		t.Fatalf("citation map was not written: %v", err)
	}
	citations, err := bundle.LoadCitations(fixture.DocPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(citations[result.Module]) == 0 {
		t.Fatalf("citations.json lost the compiled module: %#v", citations)
	}
}

func TestArchetypeFundingSingleSourceMutationAndPresentationDrift(t *testing.T) {
	funding := buildFundingFixture(t)
	fixture := funding.fixture

	before, err := review.Compile(funding.record, inputFor(t, fixture), review.CompileOptions{Lang: "zh-CN"})
	if err != nil {
		t.Fatalf("baseline compile: %v", err)
	}

	// Change one claim's amount: the semantic digest must move, the review must
	// be invalidated, and a formal gate must refuse it.
	mutated := cloneRecord(t, funding.record)
	for index := range mutated.Claims {
		if mutated.Claims[index].ID != "c-amount" {
			continue
		}
		mutated.Claims[index].Meaning.Value = testkit.LocalizedNumber("24", "million credits", map[string]string{
			"zh-CN": "百万合成信用单位", "en": "million credits", "ja": "百万合成クレジット"})
	}
	report, err := review.Validate(mutated, review.ValidateOptions{Input: inputFor(t, fixture)})
	if err != nil {
		t.Fatalf("mutated record is structurally valid: %v", err)
	}
	if report.Status != review.StatusStaleSemantic {
		t.Fatalf("amount change status = %q, want stale_semantic", report.Status)
	}
	if _, err := review.Compile(mutated, inputFor(t, fixture), review.CompileOptions{Lang: "zh-CN", RequireApproved: true}); err == nil {
		t.Fatalf("a semantically stale record compiled as a formal delivery")
	} else {
		assertCode(t, err, "STALE_REVIEW_RECORD")
	}
	// Re-signing the mutated record updates the sidecar from the one record.
	resigned := review.Sign(mutated, "synthetic-reviewer", review.VerdictApproved, "re-approved amount", "2026-12-02T00:00:00Z")
	after, err := review.Compile(resigned, inputFor(t, fixture), review.CompileOptions{Lang: "zh-CN", RequireApproved: true})
	if err != nil {
		t.Fatalf("re-approved compile: %v", err)
	}
	if joined := strings.Join(after.Statements, "\n"); joined == strings.Join(before.Statements, "\n") {
		t.Fatalf("compiled sidecar did not change after the claim amount changed")
	}
	if after.Report.SemanticDigest == before.Report.SemanticDigest {
		t.Fatalf("semantic digest did not change with the claim amount")
	}

	// Wording-only change: presentation digest moves, semantics still match, and
	// `review status` keeps reporting the distinct stale_presentation state. A
	// formal delivery still refuses it, because a hand-edited figure must never
	// ship without a re-approval.
	reworded := cloneRecord(t, funding.record)
	for index := range reworded.Expressions {
		if reworded.Expressions[index].ID == "claim:q-funding" {
			reworded.Expressions[index].Langs["zh-CN"] = review.ExpressionText{Text: fundingCaveatText + "（措辞微调）"}
		}
	}
	presentation, err := review.Validate(reworded, review.ValidateOptions{Input: inputFor(t, fixture)})
	if err != nil {
		t.Fatalf("status-only validation rejected a wording change: %v", err)
	}
	if presentation.Status != review.StatusStalePresentation {
		t.Fatalf("wording-only status = %q, want stale_presentation", presentation.Status)
	}
	if !presentation.Approved {
		t.Fatalf("presentation-only drift must keep the review approved in status reporting")
	}
	if _, err := review.Compile(reworded, inputFor(t, fixture), review.CompileOptions{Lang: "zh-CN", RequireApproved: true}); err == nil {
		t.Fatalf("a wording-stale record compiled as a formal delivery")
	} else {
		assertCode(t, err, "STALE_PRESENTATION_REVIEW")
	}
}

func TestArchetypeFundingCaveatRemovalAndHiddenQualificationBlock(t *testing.T) {
	funding := buildFundingFixture(t)
	fixture := funding.fixture

	// Removing the caveat from the claim leaves a reviewed figure unqualified.
	removed := cloneRecord(t, funding.record)
	for index := range removed.Claims {
		if removed.Claims[index].ID == "c-funding" {
			removed.Claims[index].Requires = nil
		}
	}
	report, err := review.Validate(removed, review.ValidateOptions{Input: inputFor(t, fixture)})
	if err != nil {
		t.Fatalf("removing a caveat is structurally valid but stale: %v", err)
	}
	if report.Status != review.StatusStaleSemantic {
		t.Fatalf("caveat removal status = %q, want stale_semantic", report.Status)
	}
	if _, err := review.Compile(removed, inputFor(t, fixture), review.CompileOptions{Lang: "zh-CN", RequireApproved: true}); err == nil {
		t.Fatalf("a record whose caveat was removed compiled as formal")
	} else {
		assertCode(t, err, "STALE_REVIEW_RECORD")
	}

	// Hiding the caveat behind a collapse: the reading path must reject it even
	// when the record is freshly re-approved.
	hidden := cloneRecord(t, funding.record)
	for index := range hidden.Path {
		if hidden.Path[index].ID == "p-caveat" {
			hidden.Path[index].Visibility = review.VisibilityCollapsed
		}
	}
	hidden = review.Sign(hidden, "synthetic-reviewer", review.VerdictApproved, "hidden caveat", "2026-12-03T00:00:00Z")
	_, err = review.Compile(hidden, inputFor(t, fixture), review.CompileOptions{Lang: "zh-CN", RequireApproved: true})
	assertCode(t, err, "REQUIRES_NOT_ON_PATH")

	// Removing the caveat from the reading path entirely is rejected too.
	orphaned := cloneRecord(t, funding.record)
	kept := make([]review.PathItem, 0, len(orphaned.Path))
	for _, item := range orphaned.Path {
		if item.ID == "p-caveat" {
			continue
		}
		kept = append(kept, item)
	}
	orphaned.Path = kept
	orphaned = review.Sign(orphaned, "synthetic-reviewer", review.VerdictApproved, "caveat off path", "2026-12-03T00:00:00Z")
	_, err = review.Compile(orphaned, inputFor(t, fixture), review.CompileOptions{Lang: "zh-CN", RequireApproved: true})
	assertCode(t, err, "REQUIRES_NOT_ON_PATH")
}

func TestArchetypeFundingEvidenceTamperAndMediaAccounting(t *testing.T) {
	funding := buildFundingFixture(t)
	fixture := funding.fixture

	// A stale sourceHash is not a booking-keeping detail: it invalidates the
	// claim the reviewer approved.
	tampered := cloneRecord(t, funding.record)
	for index := range tampered.Evidence {
		if tampered.Evidence[index].ID == "e-claim" {
			tampered.Evidence[index].SourceHash = "00000000"
		}
	}
	_, err := review.Validate(tampered, review.ValidateOptions{Input: inputFor(t, fixture)})
	detail := assertCode(t, err, "EVIDENCE_SOURCE_MISMATCH")
	if !strings.Contains(detail.Message, "e-claim") {
		t.Fatalf("tamper rejection does not name the evidence: %s", detail.Message)
	}

	// Editing the prose itself is the same failure from the other side.
	docBytes, err := os.ReadFile(fixture.DocPath)
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(docBytes), "rather than voluntary grants", "rather than voluntary gifts", 1)
	if edited == string(docBytes) {
		t.Fatalf("prose fixture was not edited")
	}
	if err := os.WriteFile(fixture.DocPath, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = review.Validate(funding.record, review.ValidateOptions{Input: inputFromDisk(t, fixture)})
	codes := errorCodes(err)
	if !containsCode(codes, "EVIDENCE_SOURCE_MISMATCH") && !containsCode(codes, "EVIDENCE_BLOCK_NOT_FOUND") {
		t.Fatalf("edited prose did not invalidate the reviewed evidence: %v", err)
	}
	if err := os.WriteFile(fixture.DocPath, docBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	// Dropping the chapter's original image from media[] is unaccounted media.
	dropped := cloneRecord(t, funding.record)
	dropped.Media = nil
	_, err = review.Validate(dropped, review.ValidateOptions{Input: inputFor(t, fixture)})
	media := assertCode(t, err, "UNACCOUNTED_MEDIA")
	if len(media.Details) == 0 || !strings.Contains(strings.Join(media.Details, " "), "assets/figure-1.png") {
		t.Fatalf("UNACCOUNTED_MEDIA does not name the image: %#v", media.Details)
	}

	// A primary-evidence figure may not leave the default path.
	demoted := cloneRecord(t, funding.record)
	for index := range demoted.Media {
		demoted.Media[index].Disposition = review.DispositionKeepSupporting
	}
	_, err = review.Validate(demoted, review.ValidateOptions{Input: inputFor(t, fixture)})
	assertCode(t, err, "MEDIA_PRIMARY_NOT_ON_PATH")

	// An omitted image needs an explicit reason.
	omitted := cloneRecord(t, funding.record)
	for index := range omitted.Media {
		omitted.Media[index].Disposition = review.DispositionOmitWithReason
		omitted.Media[index].Reason = ""
	}
	_, err = review.Validate(omitted, review.ValidateOptions{Input: inputFor(t, fixture)})
	assertCode(t, err, "MEDIA_OMIT_REASON_REQUIRED")
}

// ---------------------------------------------------------------------------
// Archetype 2: temporal separation (founding / publication / target year)
// ---------------------------------------------------------------------------

const (
	enFounding = "The riverside observatory was founded in 2024 as a volunteer group."
	enPublish  = "In 2026 the observatory published a five-year plan."
	enTarget   = "The plan's target year is 2030."
)

func buildTemporalFixture(t *testing.T) *testkit.ReviewedFixture {
	t.Helper()
	prose := []testkit.ReviewProse{
		{Kind: "h1", EN: "Synthetic Ledger", ZH: "合成账本"},
		{Kind: "h2", EN: "Dates", ZH: "日期"},
		{Kind: "p", EN: enFounding, ZH: "河畔观测站于 2024 年作为志愿团体成立。"},
		{Kind: "p", EN: enPublish, ZH: "2026 年，该观测站发布了一项五年计划。"},
		{Kind: "p", EN: enTarget, ZH: "该计划的目标年份是 2030 年。"},
	}
	fixture, err := testkit.BuildReviewedChapter(t.TempDir(), "Synthetic Ledger", prose, nil, func(ctx testkit.ReviewContext) (review.Record, error) {
		evidence := func(id, text string) (review.Evidence, error) {
			block, err := ctx.Block(text)
			if err != nil {
				return review.Evidence{}, err
			}
			return review.Evidence{ID: id, ChapterID: "ledger", BlockID: block.ID, SourceHash: block.SourceHash,
				Excerpt: block.Text, ExcerptHash: bundle.BlockSourceHash(bundle.NormalizeBlockText(block.Text))}, nil
		}
		founding, err := evidence("e-founded", enFounding)
		if err != nil {
			return review.Record{}, err
		}
		published, err := evidence("e-published", enPublish)
		if err != nil {
			return review.Record{}, err
		}
		target, err := evidence("e-target", enTarget)
		if err != nil {
			return review.Record{}, err
		}
		record := review.Record{
			SchemaVersion: review.SchemaVersion,
			ChapterID:     "ledger",
			Langs:         []string{"zh-CN", "en"},
			Evidence:      []review.Evidence{founding, published, target},
			Claims: []review.Claim{
				{ID: "c-founded", Kind: review.KindReported, Evidence: []string{"e-founded"},
					Meaning: review.Meaning{Subject: "观测站成立", Event: "founded", EventYear: "2024"}},
				{ID: "c-published", Kind: review.KindReported, Evidence: []string{"e-published"},
					Meaning: review.Meaning{Subject: "计划发布", Event: "published", PublishedYear: "2026"}},
				{ID: "c-target", Kind: review.KindReported, Evidence: []string{"e-target"},
					Meaning: review.Meaning{Subject: "目标年份", TargetYear: "2030"}},
			},
			Path: []review.PathItem{
				{ID: "p1", Kind: review.PathClaim, Heading: "Dates", ClaimIDs: []string{"c-founded"}},
				{ID: "p2", Kind: review.PathClaim, ClaimIDs: []string{"c-published"}},
				{ID: "p3", Kind: review.PathClaim, ClaimIDs: []string{"c-target"}},
			},
			Expressions: []review.Expression{
				{ID: "claim:c-founded", Langs: map[string]review.ExpressionText{"zh-CN": {Text: "观测站于 2024 年成立。"}, "en": {Text: enFounding}}},
				{ID: "claim:c-published", Langs: map[string]review.ExpressionText{"zh-CN": {Text: "计划于 2026 年发布。"}, "en": {Text: enPublish}}},
				{ID: "claim:c-target", Langs: map[string]review.ExpressionText{"zh-CN": {Text: "目标年份为 2030 年。"}, "en": {Text: enTarget}}},
				{ID: "title:chapter", Langs: map[string]review.ExpressionText{"zh-CN": {Text: "合成账本"}, "en": {Text: "Synthetic Ledger"}}},
			},
		}
		return review.Sign(record, "synthetic-reviewer", review.VerdictApproved, "approved dates", "2026-12-01T00:00:00Z"), nil
	})
	if err != nil {
		t.Fatalf("build temporal fixture: %v", err)
	}
	return fixture
}

func TestArchetypeTemporalSeparation(t *testing.T) {
	fixture := buildTemporalFixture(t)
	compiled, err := review.Compile(fixture.Record, inputFor(t, fixture), review.CompileOptions{Lang: "zh-CN", RequireApproved: true})
	if err != nil {
		t.Fatalf("compile temporal archetype: %v", err)
	}
	joined := strings.Join(compiled.Statements, "\n")
	for _, want := range []string{"2024", "2026", "2030"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("compiled sidecar lost year %s:\n%s", want, joined)
		}
	}
}

func TestArchetypeTemporalEvidenceSwapInvalidatesReview(t *testing.T) {
	fixture := buildTemporalFixture(t)
	swapped := cloneRecord(t, fixture.Record)
	// Swap two real, internally consistent year evidence blocks: the claim now
	// points at a block that prints a different year.
	index := map[string]int{}
	for position, evidence := range swapped.Evidence {
		index[evidence.ID] = position
	}
	founded := &swapped.Evidence[index["e-founded"]]
	published := &swapped.Evidence[index["e-published"]]
	founded.BlockID, published.BlockID = published.BlockID, founded.BlockID
	founded.SourceHash, published.SourceHash = published.SourceHash, founded.SourceHash
	founded.Excerpt, published.Excerpt = published.Excerpt, founded.Excerpt
	founded.ExcerptHash, published.ExcerptHash = published.ExcerptHash, founded.ExcerptHash

	report, err := review.Validate(swapped, review.ValidateOptions{Input: inputFor(t, fixture)})
	if err == nil {
		t.Fatalf("swapped year evidence passed validation")
	}
	conflict := assertCode(t, err, "TEMPORAL_EVIDENCE_CONFLICT")
	if !strings.Contains(conflict.Message, "2024") {
		t.Fatalf("temporal conflict does not name the year: %s", conflict.Message)
	}
	if len(conflict.Details) == 0 || !strings.Contains(strings.Join(conflict.Details, " "), "e-founded") {
		t.Fatalf("temporal conflict does not pinpoint the evidence: %#v", conflict.Details)
	}
	_ = report

	// The same swap also moves the semantic digest, so an approved review is
	// stale even if a reviewer re-runs the digest.
	if signed := review.Sign(swapped, "synthetic-reviewer", review.VerdictApproved, "swapped", "2026-12-04T00:00:00Z"); signed.Reviews[len(signed.Reviews)-1].SemanticDigest ==
		fixture.Record.Reviews[len(fixture.Record.Reviews)-1].SemanticDigest {
		t.Fatalf("swapping year evidence did not change the semantic digest")
	}

	// A binding that keeps the block but carries another block's excerpt is
	// rejected at the evidence level with the exact conflict.
	mismatched := cloneRecord(t, fixture.Record)
	for position := range mismatched.Evidence {
		if mismatched.Evidence[position].ID == "e-founded" {
			mismatched.Evidence[position].Excerpt = enPublish
		}
	}
	_, err = review.Validate(mismatched, review.ValidateOptions{Input: inputFor(t, fixture)})
	assertCode(t, err, "EVIDENCE_EXCERPT_MISMATCH")
}

// ---------------------------------------------------------------------------
// Archetype 3: incomparable axes stay separate
// ---------------------------------------------------------------------------

func buildAxisFixture(t *testing.T) (*testkit.ReviewedFixture, review.Record) {
	t.Helper()
	prose := []testkit.ReviewProse{
		{Kind: "h1", EN: "Synthetic Comparison Brief", ZH: "合成对照简报"},
		{Kind: "h2", EN: "Totals", ZH: "合计"},
		{Kind: "p", EN: "The national one-year total is 120 recorded cases.", ZH: "国家级单年合计为 120 例记录病例。"},
		{Kind: "p", EN: "The regional five-year total is 640 recorded cases.", ZH: "地区级五年合计为 640 例记录病例。"},
	}
	fixture, err := testkit.BuildReviewedChapter(t.TempDir(), "Synthetic Comparison Brief", prose, nil, func(ctx testkit.ReviewContext) (review.Record, error) {
		national, err := ctx.Block("The national one-year total is 120 recorded cases.")
		if err != nil {
			return review.Record{}, err
		}
		regional, err := ctx.Block("The regional five-year total is 640 recorded cases.")
		if err != nil {
			return review.Record{}, err
		}
		record := review.Record{
			SchemaVersion: review.SchemaVersion,
			ChapterID:     "comparison",
			Langs:         []string{"zh-CN", "en"},
			Evidence: []review.Evidence{
				{ID: "e-national", ChapterID: "comparison", BlockID: national.ID, SourceHash: national.SourceHash, Excerpt: national.Text},
				{ID: "e-regional", ChapterID: "comparison", BlockID: regional.ID, SourceHash: regional.SourceHash, Excerpt: regional.Text},
			},
			Claims: []review.Claim{
				{ID: "c-national", Kind: review.KindReported, Evidence: []string{"e-national"},
					Meaning: review.Meaning{Subject: "国家级单年", Unit: "cases", GeographyLevel: "country", Period: "single year",
						Definition: "recorded case", Value: &review.Number{Amount: "120", Unit: "cases"}}},
				{ID: "c-regional", Kind: review.KindReported, Evidence: []string{"e-regional"},
					Meaning: review.Meaning{Subject: "地区级五年", Unit: "cases", GeographyLevel: "region", Period: "five years",
						Definition: "recorded case", Value: &review.Number{Amount: "640", Unit: "cases"}}},
			},
			Path: []review.PathItem{
				{ID: "p1", Kind: review.PathClaim, Heading: "Totals", ClaimIDs: []string{"c-national"}},
				{ID: "p2", Kind: review.PathClaim, ClaimIDs: []string{"c-regional"}},
			},
			Expressions: []review.Expression{
				{ID: "claim:c-national", Langs: map[string]review.ExpressionText{"zh-CN": {Text: "国家级单年合计为 120 例。"}, "en": {Text: "National single-year total: 120 cases."}}},
				{ID: "claim:c-regional", Langs: map[string]review.ExpressionText{"zh-CN": {Text: "地区级五年合计为 640 例。"}, "en": {Text: "Regional five-year total: 640 cases."}}},
				{ID: "title:chapter", Langs: map[string]review.ExpressionText{"zh-CN": {Text: "合成对照简报"}, "en": {Text: "Synthetic Comparison Brief"}}},
			},
		}
		return review.Sign(record, "synthetic-reviewer", review.VerdictApproved, "approved separate axes", "2026-12-01T00:00:00Z"), nil
	})
	if err != nil {
		t.Fatalf("build axis fixture: %v", err)
	}
	return fixture, fixture.Record
}

func TestArchetypeIncomparableAxis(t *testing.T) {
	fixture, record := buildAxisFixture(t)

	// Positive: incomparable metrics rendered as separate steps, no shared axis.
	compiled, err := review.Compile(record, inputFor(t, fixture), review.CompileOptions{Lang: "zh-CN", RequireApproved: true})
	if err != nil {
		t.Fatalf("separate incomparable figures failed to compile: %v", err)
	}
	if strings.Contains(strings.Join(compiled.Statements, "\n"), "Table([") {
		t.Fatalf("separate figures were silently merged onto one axis")
	}

	// Counterexample: asking for one shared axis across a national single-year
	// total and a regional five-year total is rejected and names every mismatch.
	shared := cloneRecord(t, record)
	shared.Relations = []review.Relation{{
		ID: "r-axis", Kind: review.RelationComparison,
		From: []string{"c-national"}, To: []string{"c-regional"},
		Axis: &review.Axis{Metric: "recorded cases", Unit: "cases"},
	}}
	shared.Path = append(shared.Path, review.PathItem{ID: "p3", Kind: review.PathComparison, RelationID: "r-axis"})
	shared = review.Sign(shared, "synthetic-reviewer", review.VerdictApproved, "shared axis", "2026-12-05T00:00:00Z")
	_, err = review.Compile(shared, inputFor(t, fixture), review.CompileOptions{Lang: "zh-CN", RequireApproved: true})
	axis := assertCode(t, err, "INCOMPARABLE_AXIS")
	details := strings.Join(axis.Details, " | ")
	for _, dimension := range []string{"geographyLevel", "period"} {
		if !strings.Contains(details, dimension) {
			t.Fatalf("INCOMPARABLE_AXIS does not name %s: %s", dimension, details)
		}
	}

	// A definition mismatch on an otherwise plausible axis is rejected too.
	definition := cloneRecord(t, record)
	definition.Relations = []review.Relation{{
		ID: "r-def", Kind: review.RelationComparison,
		From: []string{"c-national"}, To: []string{"c-regional"},
		Axis: &review.Axis{Metric: "recorded cases", Unit: "cases", GeographyLevel: "country"},
	}}
	_, err = review.Validate(definition, review.ValidateOptions{Input: inputFor(t, fixture)})
	assertCode(t, err, "INCOMPARABLE_AXIS")

	// Same dimensions, same axis: the comparison is legitimate and compiles.
	comparable := cloneRecord(t, record)
	for index := range comparable.Claims {
		comparable.Claims[index].Meaning.GeographyLevel = "country"
		comparable.Claims[index].Meaning.Period = "single year"
	}
	comparable.Relations = []review.Relation{{
		ID: "r-ok", Kind: review.RelationComparison,
		From: []string{"c-national"}, To: []string{"c-regional"},
		Axis: &review.Axis{Metric: "recorded cases", Unit: "cases", GeographyLevel: "country", Period: "single year"},
	}}
	comparable.Path = append(comparable.Path, review.PathItem{ID: "p3", Kind: review.PathComparison, RelationID: "r-ok"})
	comparable = review.Sign(comparable, "synthetic-reviewer", review.VerdictApproved, "comparable axis", "2026-12-05T00:00:00Z")
	result, err := review.Compile(comparable, inputFor(t, fixture), review.CompileOptions{Lang: "zh-CN", RequireApproved: true})
	if err != nil {
		t.Fatalf("comparable shared axis was rejected: %v", err)
	}
	if !strings.Contains(strings.Join(result.Statements, "\n"), "Table([") {
		t.Fatalf("comparable shared axis produced no comparison table")
	}
}

// ---------------------------------------------------------------------------
// Archetype 4: assumption-isolated rational calculation
// ---------------------------------------------------------------------------

func buildCalculationFixture(t *testing.T) (*testkit.ReviewedFixture, review.Record) {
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
			ChapterID:     "risk",
			Langs:         []string{"zh-CN", "en"},
			Evidence: []review.Evidence{
				{ID: "e-base", ChapterID: "risk", BlockID: base.ID, SourceHash: base.SourceHash, Excerpt: base.Text},
				{ID: "e-extra", ChapterID: "risk", BlockID: extra.ID, SourceHash: extra.SourceHash, Excerpt: extra.Text},
			},
			Claims: []review.Claim{
				{ID: "c-base", Kind: review.KindReported, Evidence: []string{"e-base"},
					Meaning: review.Meaning{Subject: "基准降幅", Unit: "%", Value: &review.Number{Amount: "47", Unit: "%"}}},
				{ID: "c-extra", Kind: review.KindReported, Evidence: []string{"e-extra"},
					Meaning: review.Meaning{Subject: "再降幅度", Unit: "%", Value: &review.Number{Amount: "2", Unit: "%"}}},
				{ID: "c-pp", Kind: review.KindComputed, Evidence: []string{"e-base", "e-extra"},
					Meaning: review.Meaning{Subject: "百分点相加", Unit: "%", Precision: "0"}},
				{ID: "c-relative", Kind: review.KindComputed, Evidence: []string{"e-base", "e-extra"},
					Meaning: review.Meaning{Subject: "相对剩余风险下降", Unit: "%", Precision: "2"}},
			},
			Calculations: []review.Calculation{
				{ID: "k-pp", ClaimID: "c-pp", Op: review.OpPctPointAdd,
					Inputs: []review.CalcInput{
						{Ref: "claim:c-base"},
						{Ref: "claim:c-extra", Unit: "%"},
					},
					Unit:       "%",
					Assumption: review.Assumption{ID: "assumption-pp", Text: "把「再降 2%」读作 2 个百分点", Unit: "%"},
					Precision:  0, Rounding: review.RoundHalfUp},
				{ID: "k-relative", ClaimID: "c-relative", Op: review.OpRelativeRemainingReduction,
					Inputs: []review.CalcInput{
						{Ref: "claim:c-base"},
						{Ref: "claim:c-extra", Role: "reduction"},
					},
					Unit:       "%",
					Assumption: review.Assumption{ID: "assumption-relative", Text: "把「再降 2%」读作对剩余风险的相对下降", Unit: "%"},
					Precision:  2, Rounding: review.RoundHalfUp},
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
		return review.Sign(record, "synthetic-reviewer", review.VerdictApproved, "approved calculations", "2026-12-01T00:00:00Z"), nil
	})
	if err != nil {
		t.Fatalf("build calculation fixture: %v", err)
	}
	return fixture, fixture.Record
}

func TestArchetypeAssumptionIsolatedCalculations(t *testing.T) {
	fixture, record := buildCalculationFixture(t)
	report, err := review.Validate(record, review.ValidateOptions{Input: inputFor(t, fixture)})
	if err != nil {
		t.Fatalf("calculation archetype rejected: %v", err)
	}
	byID := map[string]review.Computed{}
	for _, computed := range report.Computed {
		byID[computed.ID] = computed
	}
	pp, ok := byID["k-pp"]
	if !ok {
		t.Fatalf("percentage-point calculation missing: %#v", report.Computed)
	}
	if pp.Display != "49%" {
		t.Fatalf("47%% + 2 pp = %q, want 49%%", pp.Display)
	}
	if !strings.Contains(pp.Formula, "pp") {
		t.Fatalf("percentage-point formula does not say pp: %q", pp.Formula)
	}
	relative, ok := byID["k-relative"]
	if !ok {
		t.Fatalf("relative reduction calculation missing")
	}
	if relative.Display != "48.06%" {
		t.Fatalf("relative remaining reduction = %q, want 48.06%%", relative.Display)
	}
	if relative.AssumptionID == pp.AssumptionID {
		t.Fatalf("the two readings must stay isolated by distinct assumptions")
	}
	compiled, err := review.Compile(record, inputFor(t, fixture), review.CompileOptions{Lang: "zh-CN", RequireApproved: true})
	if err != nil {
		t.Fatalf("compile calculation archetype: %v", err)
	}
	joined := strings.Join(compiled.Statements, "\n")
	for _, want := range []string{"49%", "48.06%", "百分点", "剩余风险", "假设"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("compiled calculation delivery lost %q:\n%s", want, joined)
		}
	}
	// Slotted templates are resolved from the Go-computed values, so the wording
	// can never quote a stale figure.
	if strings.Contains(joined, "{{calc:") {
		t.Fatalf("compiled delivery still contains an unresolved calculation slot")
	}
}

func TestArchetypeCalculationRejections(t *testing.T) {
	fixture, record := buildCalculationFixture(t)

	t.Run("unit change reusing an incompatible assumption", func(t *testing.T) {
		mutated := cloneRecord(t, record)
		for index := range mutated.Calculations {
			if mutated.Calculations[index].ID == "k-relative" {
				mutated.Calculations[index].Unit = "USD"
			}
		}
		_, err := review.Validate(mutated, review.ValidateOptions{Input: inputFor(t, fixture)})
		assertCode(t, err, "CALC_ASSUMPTION_UNIT_CONFLICT")
	})

	t.Run("missing baseline", func(t *testing.T) {
		mutated := cloneRecord(t, record)
		mutated.Calculations = append(mutated.Calculations, review.Calculation{
			ID: "k-change", ClaimID: "c-relative", Op: review.OpPctChange,
			Inputs: []review.CalcInput{
				{Ref: "claim:c-base"},
				{Ref: "claim:c-extra", Unit: "%"},
			},
			Unit:       "%",
			Assumption: review.Assumption{ID: "assumption-change", Text: "没有说明基准", Unit: "%"},
			Precision:  1,
		})
		_, err := review.Validate(mutated, review.ValidateOptions{Input: inputFor(t, fixture)})
		assertCode(t, err, "CALC_MISSING_BASELINE")
	})

	t.Run("cyclic dependency", func(t *testing.T) {
		mutated := cloneRecord(t, record)
		for index := range mutated.Calculations {
			if mutated.Calculations[index].ID == "k-pp" {
				mutated.Calculations[index].Inputs[1] = review.CalcInput{Ref: "calc:k-relative"}
			}
			if mutated.Calculations[index].ID == "k-relative" {
				mutated.Calculations[index].Inputs[0] = review.CalcInput{Ref: "calc:k-pp", Role: "baseline"}
			}
		}
		_, err := review.Validate(mutated, review.ValidateOptions{Input: inputFor(t, fixture)})
		assertCode(t, err, "CALC_CYCLE")
	})

	t.Run("division by zero", func(t *testing.T) {
		mutated := cloneRecord(t, record)
		mutated.Calculations = append(mutated.Calculations, review.Calculation{
			ID: "k-div", ClaimID: "c-relative", Op: review.OpDiv,
			Inputs: []review.CalcInput{
				{Ref: "claim:c-base"},
				{Amount: "0", Unit: "%", Role: "baseline"},
			},
			Unit:       "%",
			Assumption: review.Assumption{ID: "assumption-div", Text: "除以零基准", Unit: "%"},
			Precision:  2,
		})
		_, err := review.Validate(mutated, review.ValidateOptions{Input: inputFor(t, fixture)})
		assertCode(t, err, "CALC_DIVIDE_BY_ZERO")
	})

	t.Run("computed claim marked reported", func(t *testing.T) {
		mutated := cloneRecord(t, record)
		for index := range mutated.Claims {
			if mutated.Claims[index].ID == "c-pp" {
				mutated.Claims[index].Kind = review.KindReported
			}
		}
		_, err := review.Validate(mutated, review.ValidateOptions{Input: inputFor(t, fixture)})
		assertCode(t, err, "COMPUTED_MARKED_REPORTED")
		if _, err := review.Compile(mutated, inputFor(t, fixture), review.CompileOptions{Lang: "zh-CN", RequireApproved: true}); err == nil {
			t.Fatalf("a derived value marked reported compiled as a formal delivery")
		}
	})

	t.Run("typed expected display must match the recomputed value", func(t *testing.T) {
		mutated := cloneRecord(t, record)
		for index := range mutated.Calculations {
			if mutated.Calculations[index].ID == "k-relative" {
				mutated.Calculations[index].ExpectedDisplay = "48%"
			}
		}
		_, err := review.Validate(mutated, review.ValidateOptions{Input: inputFor(t, fixture)})
		assertCode(t, err, "CALC_OUTPUT_MISMATCH")
	})

	t.Run("unknown operator", func(t *testing.T) {
		mutated := cloneRecord(t, record)
		for index := range mutated.Calculations {
			if mutated.Calculations[index].ID == "k-pp" {
				mutated.Calculations[index].Op = "exponential_smoothing"
			}
		}
		_, err := review.Validate(mutated, review.ValidateOptions{Input: inputFor(t, fixture)})
		assertCode(t, err, "CALC_UNKNOWN_OP")
	})
}

// ---------------------------------------------------------------------------
// Backward compatibility
// ---------------------------------------------------------------------------

func TestLegacyBundleWithoutReviewRecord(t *testing.T) {
	dir := t.TempDir()
	docPath := filepath.Join(dir, "chapter.md")
	raw := "# Synthetic Legacy Chapter\n\n## Legacy section\n\nLegacy prose without a reviewed record.\n"
	if err := os.WriteFile(docPath, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, found, err := review.Load(docPath); err != nil || found {
		t.Fatalf("legacy bundle reported a review record: found=%v err=%v", found, err)
	}
	if _, err := review.Commit(docPath, review.CommitOptions{Lang: "zh-CN"}); err == nil {
		t.Fatalf("compiling a chapter without a record succeeded")
	} else {
		assertCode(t, err, "REVIEW_RECORD_NOT_FOUND")
	}
	// The legacy v3 write path is untouched by the record layer.
	if _, err := view.Write(docPath, view.WriteOptions{
		StatementsText: `root = Col([])`, Sources: map[string]view.SourceRef{}, Profile: bundle.ProfileCanvas,
	}); err != nil {
		t.Fatalf("legacy v3 write regressed: %v", err)
	}
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func inputFor(t *testing.T, fixture *testkit.ReviewedFixture) review.Input {
	t.Helper()
	return inputFromDisk(t, fixture)
}

func inputFromDisk(t *testing.T, fixture *testkit.ReviewedFixture) review.Input {
	t.Helper()
	docBytes, err := os.ReadFile(fixture.DocPath)
	if err != nil {
		t.Fatal(err)
	}
	manifest, _, err := bundle.LoadManifest(fixture.DocPath, docBytes)
	if err != nil {
		t.Fatal(err)
	}
	return review.Input{
		DocBytes:   docBytes,
		Manifest:   manifest,
		Blocks:     bundle.ExtractBlocks(docBytes, manifest),
		ChapterDir: fixture.Dir,
	}
}

func zeroTime() time.Time { return time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC) }

// cloneRecord deep-copies a record so one counterexample mutation can never leak
// into the next subtest through a shared slice backing array.
func cloneRecord(t *testing.T, record review.Record) review.Record {
	t.Helper()
	raw, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	var out review.Record
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}
