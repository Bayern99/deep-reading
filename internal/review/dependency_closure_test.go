package review_test

// Transitive dependency closure, explicit approval, and payload identity
// (issue #39 audit follow-up). Every fixture is original synthetic prose: no
// real periodical text, images, or machine paths.

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"deepread/internal/bundle"
	"deepread/internal/review"
	"deepread/internal/testkit"
)

const (
	chainBaseParagraph  = "The synthetic chain ledger reports a base share."
	chainStepParagraph  = "The synthetic plan adds one point for the first step."
	chainTotalParagraph = "The synthetic chain ledger prints the two-step total."
	chainOtherParagraph = "An unrelated synthetic statement stands apart from the chain."

	chainBaseZH  = "合成链路账本给出了基准份额。"
	chainStepZH  = "合成方案为第一步增加一个点。"
	chainTotalZH = "合成链路账本给出了两步合计。"
	chainOtherZH = "一条与链路无关的合成陈述独立存在。"
)

// buildChainFixture builds the `a -> k1(b) -> k2(c) -> d({{calc:k2}})` chain plus
// one unrelated claim `u`, so a change to `a` must reach every hop.
func buildChainFixture(t *testing.T) *testkit.ReviewedFixture {
	t.Helper()
	prose := []testkit.ReviewProse{
		{Kind: "h1", EN: "Synthetic Chain Ledger", ZH: "合成链路账本"},
		{Kind: "h2", EN: "Steps", ZH: "步骤"},
		{Kind: "p", EN: chainBaseParagraph, ZH: chainBaseZH},
		{Kind: "p", EN: chainStepParagraph, ZH: chainStepZH},
		{Kind: "p", EN: chainTotalParagraph, ZH: chainTotalZH},
		{Kind: "p", EN: chainOtherParagraph, ZH: chainOtherZH},
	}
	fixture, err := testkit.BuildReviewedChapter(t.TempDir(), "Synthetic Chain Ledger", prose, nil, func(ctx testkit.ReviewContext) (review.Record, error) {
		block := func(text string) (bundle.Block, error) { return ctx.Block(text) }
		base, err := block(chainBaseParagraph)
		if err != nil {
			return review.Record{}, err
		}
		step, err := block(chainStepParagraph)
		if err != nil {
			return review.Record{}, err
		}
		total, err := block(chainTotalParagraph)
		if err != nil {
			return review.Record{}, err
		}
		other, err := block(chainOtherParagraph)
		if err != nil {
			return review.Record{}, err
		}
		evidence := func(id string, target bundle.Block) review.Evidence {
			return review.Evidence{ID: id, ChapterID: "chain", BlockID: target.ID, SourceHash: target.SourceHash,
				Excerpt: target.Text, ExcerptHash: bundle.BlockSourceHash(bundle.NormalizeBlockText(target.Text))}
		}
		record := review.Record{
			SchemaVersion: review.SchemaVersion,
			ChapterID:     "chain",
			Langs:         []string{"zh-CN", "en"},
			Evidence: []review.Evidence{
				evidence("e-base", base),
				evidence("e-step", step),
				evidence("e-total", total),
				evidence("e-other", other),
			},
			Claims: []review.Claim{
				{ID: "a", Kind: review.KindReported, Evidence: []string{"e-base"},
					Meaning: review.Meaning{Subject: "基准份额", Unit: "%", Value: &review.Number{Amount: "10", Unit: "%"}}},
				{ID: "b", Kind: review.KindComputed, Evidence: []string{"e-base"},
					Meaning: review.Meaning{Subject: "第一步", Unit: "%", Precision: "0"}},
				{ID: "c", Kind: review.KindComputed, Evidence: []string{"e-step"},
					Meaning: review.Meaning{Subject: "第二步", Unit: "%", Precision: "0"}},
				{ID: "d", Kind: review.KindReported, Evidence: []string{"e-total"},
					Meaning: review.Meaning{Subject: "两步合计"}},
				{ID: "u", Kind: review.KindReported, Evidence: []string{"e-other"},
					Meaning: review.Meaning{Subject: "无关陈述"}},
			},
			Calculations: []review.Calculation{
				{ID: "k1", ClaimID: "b", Op: review.OpAdd,
					Inputs:     []review.CalcInput{{Ref: "claim:a", Label: "基准份额"}, {Amount: "1", Unit: "%", Label: "第一步增量"}},
					Unit:       "%",
					Assumption: review.Assumption{ID: "as-1", Text: "把第一步读作一个百分点"},
					Precision:  0, Rounding: review.RoundHalfUp},
				{ID: "k2", ClaimID: "c", Op: review.OpAdd,
					Inputs:     []review.CalcInput{{Ref: "calc:k1", Label: "第一步结果"}, {Amount: "1", Unit: "%", Label: "第二步增量"}},
					Unit:       "%",
					Assumption: review.Assumption{ID: "as-2", Text: "把第二步读作又一个百分点"},
					Precision:  0, Rounding: review.RoundHalfUp},
			},
			Path: []review.PathItem{
				{ID: "p-a", Kind: review.PathClaim, Heading: "Steps", ClaimIDs: []string{"a"}},
				{ID: "p-b", Kind: review.PathCalculation, CalculationID: "k1", ClaimIDs: []string{"b"}},
				{ID: "p-c", Kind: review.PathCalculation, CalculationID: "k2", ClaimIDs: []string{"c"}},
				{ID: "p-d", Kind: review.PathClaim, ClaimIDs: []string{"d"}},
				{ID: "p-u", Kind: review.PathClaim, ClaimIDs: []string{"u"}},
			},
			Expressions: []review.Expression{
				{ID: "claim:a", Langs: map[string]review.ExpressionText{
					"zh-CN": {Text: "合成基准份额。"}, "en": {Text: "The synthetic base share."}}},
				{ID: "claim:b", Langs: map[string]review.ExpressionText{
					"zh-CN": {Template: "第一步为 {{calc:k1}}。"}, "en": {Template: "The first step is {{calc:k1}}."}}},
				{ID: "claim:c", Langs: map[string]review.ExpressionText{
					"zh-CN": {Template: "第二步为 {{calc:k2}}。"}, "en": {Template: "The second step is {{calc:k2}}."}}},
				{ID: "claim:d", Langs: map[string]review.ExpressionText{
					"zh-CN": {Template: "两步合计为 {{calc:k2}}。"}, "en": {Template: "The two-step total is {{calc:k2}}."}}},
				{ID: "claim:u", Langs: map[string]review.ExpressionText{
					"zh-CN": {Text: "无关的合成陈述。"}, "en": {Text: "An unrelated synthetic statement."}}},
				{ID: "title:chapter", Langs: map[string]review.ExpressionText{
					"zh-CN": {Text: "合成链路账本"}, "en": {Text: "Synthetic Chain Ledger"}}},
			},
		}
		return review.Sign(record, "synthetic-reviewer", review.VerdictApproved, "approved synthetic chain", "2026-12-01T00:00:00Z"), nil
	})
	if err != nil {
		t.Fatalf("build chain fixture: %v", err)
	}
	return fixture
}

// TestRevisionClosesMultiHopCalculationChain proves the dependency closure walks
// calc -> calc, calc -> result claim, and calc -> expression slot, so mutating
// the root operand marks every hop and preserves only the unrelated claim.
func TestRevisionClosesMultiHopCalculationChain(t *testing.T) {
	fixture := buildChainFixture(t)
	if _, err := fixture.CompileReviewed("zh-CN"); err != nil {
		t.Fatalf("baseline compile: %v", err)
	}
	patch := mustParsePatchJSON(t, `{"claims":[{"id":"a","meaning":{"value":{"amount":"20"}}}]}`)
	result, err := review.Revise(fixture.DocPath, review.ReviseOptions{Patch: patch, DryRun: true, Now: zeroTime()})
	if err != nil {
		t.Fatalf("dry-run chain revision: %v", err)
	}
	impact := result.Impact
	if impact == nil {
		t.Fatalf("dry-run returned no impact")
	}
	if got := strings.Join(impact.AffectedClaims, ","); got != "a,b,c,d" {
		t.Fatalf("affectedClaims = %q, want a,b,c,d", got)
	}
	if got := strings.Join(impact.AffectedCalculations, ","); got != "k1,k2" {
		t.Fatalf("affectedCalculations = %q, want k1,k2", got)
	}
	if got := strings.Join(impact.UnaffectedClaims, ","); got != "u" {
		t.Fatalf("unaffectedClaims = %q, want u", got)
	}
	if got := preservedIDs(impact.PreservedReviews); strings.Join(got, ",") != "u" {
		t.Fatalf("preservedReviews = %v, want only u", got)
	}
	// The wording that quotes the second-step result must be re-rendered.
	assertExpressionAffected(t, impact, "claim:d")

	// The same closure must survive the commit: the compiled sidecar shows the
	// recomputed total instead of the stale one.
	if _, err := review.Revise(fixture.DocPath, review.ReviseOptions{
		Patch: patch, MsgID: "msg-chain-1", Now: zeroTime(),
		Approve: true, Reviewer: "synthetic-reviewer",
	}); err != nil {
		t.Fatalf("chain revision commit: %v", err)
	}
	compiled := string(readFileBytes(t, bundle.ViewPath(fixture.DocPath)))
	if !strings.Contains(compiled, "22%") {
		t.Fatalf("recompiled sidecar does not print the recomputed total 22%%:\n%s", compiled)
	}
	if strings.Contains(compiled, "12%") {
		t.Fatalf("recompiled sidecar still prints the stale total 12%%:\n%s", compiled)
	}
}

// TestRevisionPropagatesEvidenceInputChange proves an evidence entry used
// directly as a calculation operand invalidates that calculation and its result
// claim, without re-reviewing an unrelated claim.
func TestRevisionPropagatesEvidenceInputChange(t *testing.T) {
	fixture := buildEvidenceCalcFixture(t)
	if _, err := fixture.CompileReviewed("zh-CN"); err != nil {
		t.Fatalf("baseline compile: %v", err)
	}
	// Patch the evidence entry itself: occurrence 1 is already correct, so the
	// record is valid but the evidence is the seed of this revision.
	patch := mustParsePatchJSON(t, `{"evidence":[{"id":"e-reported","occurrence":1}]}`)
	result, err := review.Revise(fixture.DocPath, review.ReviseOptions{Patch: patch, DryRun: true, Now: zeroTime()})
	if err != nil {
		t.Fatalf("dry-run evidence revision: %v", err)
	}
	impact := result.Impact
	assertContains(t, impact.AffectedCalculations, "k-ev")
	assertContains(t, impact.AffectedClaims, "c-derived")
	assertContains(t, impact.AffectedClaims, "c-reported")
	if got := strings.Join(impact.UnaffectedClaims, ","); got != "u" {
		t.Fatalf("unaffectedClaims = %q, want u", got)
	}
}

// TestRevisionPropagatesMediaPatch proves a media patch re-reviews the claim the
// figure is bound to and the figure itself.
func TestRevisionPropagatesMediaPatch(t *testing.T) {
	fixture := buildMediaFixture(t)
	if _, err := fixture.CompileReviewed("zh-CN"); err != nil {
		t.Fatalf("baseline compile: %v", err)
	}
	patch := mustParsePatchJSON(t, `{"media":[{"id":"m-fig","disposition":"keep_supporting"}]}`)
	result, err := review.Revise(fixture.DocPath, review.ReviseOptions{Patch: patch, DryRun: true, Now: zeroTime()})
	if err != nil {
		t.Fatalf("dry-run media revision: %v", err)
	}
	impact := result.Impact
	assertContains(t, impact.AffectedMedia, "m-fig")
	assertContains(t, impact.AffectedClaims, "c-media")
	if !impactContainsExpression(impact, "media:m-fig") {
		t.Fatalf("media patch does not report the caption wording: %#v", impact.AffectedExpressions)
	}
	if got := preservedIDs(impact.PreservedReviews); len(got) != 0 {
		t.Fatalf("media patch preserved %v, want nothing", got)
	}
}

// TestRevisionRequiresExplicitApproval proves a revision never signs itself: a
// removed caveat is listed for re-review, the record stays stale, and a formal
// gate keeps refusing it until a named reviewer approves.
func TestRevisionRequiresExplicitApproval(t *testing.T) {
	context := buildRevisionFixture(t)
	fixture := context.fixture
	if _, err := fixture.CompileReviewed("zh-CN"); err != nil {
		t.Fatalf("baseline compile: %v", err)
	}
	// Drop the required caveat from the claim that needs it.
	patch := mustParsePatchJSON(t, `{"claims":[{"id":"c-target","evidence":["e-published"],"requires":[],"meaning":{"targetYear":"2026"}}]}`)

	dry, err := review.Revise(fixture.DocPath, review.ReviseOptions{Patch: patch, DryRun: true, Now: zeroTime()})
	if err != nil {
		t.Fatalf("dry-run caveat removal: %v", err)
	}
	assertContains(t, dry.Impact.CaveatsNeedingReReview, "q-target")
	if got := preservedIDs(dry.Impact.PreservedReviews); containsString(got, "q-target") {
		t.Fatalf("a caveat that must be re-checked is reported preserved: %v", got)
	}
	if dry.Impact.StatusAfter != review.StatusStaleSemantic || dry.Status != review.StatusStaleSemantic {
		t.Fatalf("dry-run status after caveat removal = %q / %q, want stale_semantic",
			dry.Impact.StatusAfter, dry.Status)
	}

	committed, err := review.Revise(fixture.DocPath, review.ReviseOptions{
		Patch: patch, MsgID: "msg-caveat-1", Now: zeroTime(),
	})
	if err != nil {
		t.Fatalf("caveat removal commit: %v", err)
	}
	if committed.Status != review.StatusStaleSemantic {
		t.Fatalf("unapproved revision status = %q, want stale_semantic", committed.Status)
	}
	record, found, err := review.Load(fixture.DocPath)
	if err != nil || !found {
		t.Fatalf("reload revised record: %v %v", err, found)
	}
	claim, _ := record.ClaimByID("c-target")
	if len(claim.Requires) != 0 {
		t.Fatalf("requires = %v, want the caveat removed", claim.Requires)
	}
	if _, err := review.Validate(record, review.ValidateOptions{
		Input: inputFor(t, fixture), RequireApproved: true,
	}); err == nil {
		t.Fatalf("an unapproved revision passed the formal --require-approved gate")
	}
	// The revision must not have appended a second approved verdict.
	if len(record.Reviews) != 1 {
		t.Fatalf("reviews = %d, want the single baseline verdict", len(record.Reviews))
	}

	// A named reviewer can then sign the revision explicitly.
	if _, err := review.Revise(fixture.DocPath, review.ReviseOptions{
		Patch: patch, MsgID: "msg-caveat-2", Now: zeroTime(),
		Approve: true, Reviewer: "synthetic-reviewer",
	}); err != nil {
		t.Fatalf("explicit approval: %v", err)
	}
	record, _, err = review.Load(fixture.DocPath)
	if err != nil {
		t.Fatal(err)
	}
	report, err := review.Validate(record, review.ValidateOptions{
		Input: inputFor(t, fixture), RequireApproved: true,
	})
	if err != nil {
		t.Fatalf("explicitly approved revision was rejected: %v", err)
	}
	if report.Status != review.StatusFresh {
		t.Fatalf("status after explicit approval = %q, want fresh", report.Status)
	}
}

// TestRevisionApproveRequiresReviewer proves --approve without a reviewer name is
// a structured rejection instead of an implicit self-approval.
func TestRevisionApproveRequiresReviewer(t *testing.T) {
	fixture := buildChainFixture(t)
	if _, err := fixture.CompileReviewed("zh-CN"); err != nil {
		t.Fatalf("baseline compile: %v", err)
	}
	patch := mustParsePatchJSON(t, `{"claims":[{"id":"d","meaning":{"subject":"两步合计（改）"}}]}`)
	_, err := review.Revise(fixture.DocPath, review.ReviseOptions{Patch: patch, Approve: true, Now: zeroTime()})
	var reviewErr *review.Error
	if !errors.As(err, &reviewErr) || reviewErr.Code != "REVIEWER_REQUIRED" {
		t.Fatalf("--approve without a reviewer = %v, want REVIEWER_REQUIRED", err)
	}
}

// TestRevisionMsgIDCoversNoteIDs proves the idempotency payload digest includes
// the resolved note ids: the same msg id with a different --note conflicts.
func TestRevisionMsgIDCoversNoteIDs(t *testing.T) {
	context := buildRevisionFixture(t)
	fixture := context.fixture
	if _, err := fixture.CompileReviewed("zh-CN"); err != nil {
		t.Fatalf("baseline compile: %v", err)
	}
	if _, err := bundle.AddNote(fixture.DocPath, bundle.AddNoteOptions{
		Heading: "Dates", Text: "合成读者批注：目标年份需要复核。", MsgID: "msg-note-a", Now: zeroTime(),
	}); err != nil {
		t.Fatalf("add synthetic note: %v", err)
	}
	if _, err := bundle.AddNote(fixture.DocPath, bundle.AddNoteOptions{
		Heading: "Dates", Text: "合成读者批注：另需核对发布年份。", MsgID: "msg-note-b", Now: zeroTime(),
	}); err != nil {
		t.Fatalf("add second synthetic note: %v", err)
	}
	if _, err := review.Revise(fixture.DocPath, review.ReviseOptions{
		Patch: mustParseRevisionPatch(t), MsgID: "msg-note-digest", NoteIDs: []string{"n1"},
		Now: zeroTime(), Approve: true, Reviewer: "synthetic-reviewer",
	}); err != nil {
		t.Fatalf("first noted revision: %v", err)
	}
	_, err := review.Revise(fixture.DocPath, review.ReviseOptions{
		Patch: mustParseRevisionPatch(t), MsgID: "msg-note-digest", NoteIDs: []string{"n2"},
		Now: zeroTime(), Approve: true, Reviewer: "synthetic-reviewer",
	})
	var conflict *review.ConflictError
	if !errors.As(err, &conflict) || conflict.Code != "MSG_ID_CONFLICT" {
		t.Fatalf("reused msgId with a different --note = %v, want MSG_ID_CONFLICT", err)
	}
}

// TestRevisionReportsOnlyPatchedLanguage proves a single-language wording edit
// reports exactly that language instead of every declared one.
func TestRevisionReportsOnlyPatchedLanguage(t *testing.T) {
	context := buildRevisionFixture(t)
	fixture := context.fixture
	if _, err := fixture.CompileReviewed("zh-CN"); err != nil {
		t.Fatalf("baseline compile: %v", err)
	}
	patch := mustParsePatchJSON(t, `{"expressions":[{"id":"claim:c-founded","langs":{"en":{"text":"The riverside observatory was founded in 2024 as a volunteer collective."}}}]}`)
	result, err := review.Revise(fixture.DocPath, review.ReviseOptions{Patch: patch, DryRun: true, Now: zeroTime()})
	if err != nil {
		t.Fatalf("dry-run wording revision: %v", err)
	}
	target := expressionImpact(t, result.Impact, "claim:c-founded")
	if got := strings.Join(target.Langs, ","); got != "en" {
		t.Fatalf("affected expression languages = %q, want en only", got)
	}
}

// TestReviewRecordPreservesExtensionKeys proves an agent extension key at the top
// level and inside a claim survives a compile and a revision.
func TestReviewRecordPreservesExtensionKeys(t *testing.T) {
	context := buildRevisionFixture(t)
	fixture := context.fixture
	injectRecordExtensions(t, fixture.DocPath)

	if _, err := fixture.CompileReviewed("zh-CN"); err != nil {
		t.Fatalf("compile with extension keys: %v", err)
	}
	assertRecordExtensions(t, fixture.DocPath)
	record, _, err := review.Load(fixture.DocPath)
	if err != nil {
		t.Fatal(err)
	}
	if record.Generation == nil || record.Generation.Revision != 1 {
		t.Fatalf("compile did not write generation metadata: %#v", record.Generation)
	}

	if _, err := review.Revise(fixture.DocPath, review.ReviseOptions{
		Patch: mustParseRevisionPatch(t), MsgID: "msg-ext-1", Now: zeroTime(),
		Approve: true, Reviewer: "synthetic-reviewer",
	}); err != nil {
		t.Fatalf("revise with extension keys: %v", err)
	}
	assertRecordExtensions(t, fixture.DocPath)
}

// TestRevisionDryRunOmitsZeroRevision proves a dry-run does not print a bogus
// `revision: 0`.
func TestRevisionDryRunOmitsZeroRevision(t *testing.T) {
	context := buildRevisionFixture(t)
	fixture := context.fixture
	if _, err := fixture.CompileReviewed("zh-CN"); err != nil {
		t.Fatalf("baseline compile: %v", err)
	}
	result, err := review.Revise(fixture.DocPath, review.ReviseOptions{
		Patch: mustParseRevisionPatch(t), DryRun: true, Now: zeroTime(),
	})
	if err != nil {
		t.Fatalf("dry-run revision: %v", err)
	}
	if result.Revision != 0 {
		t.Fatalf("dry-run revision = %d, want 0", result.Revision)
	}
	raw, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), `"revision"`) {
		t.Fatalf("dry-run output still prints revision: %s", raw)
	}
}

// ---------------------------------------------------------------------------
// Fixtures and helpers
// ---------------------------------------------------------------------------

// buildEvidenceCalcFixture builds one calculation that consumes an evidence
// entry directly, plus an unrelated claim.
func buildEvidenceCalcFixture(t *testing.T) *testkit.ReviewedFixture {
	t.Helper()
	prose := []testkit.ReviewProse{
		{Kind: "h1", EN: "Synthetic Evidence Chain", ZH: "合成证据链"},
		{Kind: "p", EN: "The synthetic report states a base of ten points.", ZH: "合成报告给出的基准是十点。"},
		{Kind: "p", EN: "An unrelated synthetic remark closes the chapter.", ZH: "一条无关的合成备注结束了本章。"},
	}
	fixture, err := testkit.BuildReviewedChapter(t.TempDir(), "Synthetic Evidence Chain", prose, nil, func(ctx testkit.ReviewContext) (review.Record, error) {
		reported, err := ctx.Block("The synthetic report states a base of ten points.")
		if err != nil {
			return review.Record{}, err
		}
		other, err := ctx.Block("An unrelated synthetic remark closes the chapter.")
		if err != nil {
			return review.Record{}, err
		}
		record := review.Record{
			SchemaVersion: review.SchemaVersion,
			ChapterID:     "evidence-chain",
			Langs:         []string{"zh-CN", "en"},
			Evidence: []review.Evidence{
				{ID: "e-reported", ChapterID: "evidence-chain", BlockID: reported.ID, SourceHash: reported.SourceHash,
					Excerpt: reported.Text, ExcerptHash: bundle.BlockSourceHash(bundle.NormalizeBlockText(reported.Text))},
				{ID: "e-other", ChapterID: "evidence-chain", BlockID: other.ID, SourceHash: other.SourceHash,
					Excerpt: other.Text, ExcerptHash: bundle.BlockSourceHash(bundle.NormalizeBlockText(other.Text))},
			},
			Claims: []review.Claim{
				{ID: "c-reported", Kind: review.KindReported, Evidence: []string{"e-reported"},
					Meaning: review.Meaning{Subject: "报告基准", Unit: "%", Value: &review.Number{Amount: "10", Unit: "%"}}},
				{ID: "c-derived", Kind: review.KindComputed, Evidence: []string{"e-reported"},
					Meaning: review.Meaning{Subject: "证据推导", Unit: "%", Precision: "0"}},
				{ID: "u", Kind: review.KindReported, Evidence: []string{"e-other"},
					Meaning: review.Meaning{Subject: "无关陈述"}},
			},
			Calculations: []review.Calculation{
				{ID: "k-ev", ClaimID: "c-derived", Op: review.OpAdd,
					Inputs: []review.CalcInput{
						{Ref: "evidence:e-reported", Amount: "10", Unit: "%", Label: "报告基准"},
						{Amount: "1", Unit: "%", Label: "增量"},
					},
					Unit:       "%",
					Assumption: review.Assumption{ID: "as-ev", Text: "把证据值直接作为一个百分点"},
					Precision:  0, Rounding: review.RoundHalfUp},
			},
			Path: []review.PathItem{
				{ID: "p-reported", Kind: review.PathClaim, Heading: "Synthetic Evidence Chain", ClaimIDs: []string{"c-reported"}},
				{ID: "p-derived", Kind: review.PathCalculation, CalculationID: "k-ev", ClaimIDs: []string{"c-derived"}},
				{ID: "p-other", Kind: review.PathClaim, ClaimIDs: []string{"u"}},
			},
			Expressions: []review.Expression{
				{ID: "claim:c-reported", Langs: map[string]review.ExpressionText{
					"zh-CN": {Text: "合成报告给出基准份额。"}, "en": {Text: "The synthetic report states a base share."}}},
				{ID: "claim:c-derived", Langs: map[string]review.ExpressionText{
					"zh-CN": {Template: "推导结果为 {{calc:k-ev}}。"}, "en": {Template: "The derived value is {{calc:k-ev}}."}}},
				{ID: "claim:u", Langs: map[string]review.ExpressionText{
					"zh-CN": {Text: "无关的合成备注。"}, "en": {Text: "An unrelated synthetic remark."}}},
				{ID: "title:chapter", Langs: map[string]review.ExpressionText{
					"zh-CN": {Text: "合成证据链"}, "en": {Text: "Synthetic Evidence Chain"}}},
			},
		}
		return review.Sign(record, "synthetic-reviewer", review.VerdictApproved, "approved synthetic evidence chain", "2026-12-01T00:00:00Z"), nil
	})
	if err != nil {
		t.Fatalf("build evidence calc fixture: %v", err)
	}
	return fixture
}

// buildMediaFixture builds one chapter with a generated original figure bound to
// a claim, so a media patch reports the figure and its claim.
func buildMediaFixture(t *testing.T) *testkit.ReviewedFixture {
	t.Helper()
	figure := &testkit.ReviewImage{
		Path: "assets/figure-1.png", Alt: "Synthetic chart", AltZH: "合成图表",
		Seed: 3, Caption: "Synthetic chart caption", CaptionZH: "合成图注",
	}
	prose := []testkit.ReviewProse{
		{Kind: "h1", EN: "Synthetic Figure Ledger", ZH: "合成插图账本"},
		{Kind: "h2", EN: "Figures", ZH: "插图"},
		{Kind: "p", EN: "The synthetic ledger references one original figure.", ZH: "该合成账本引用了一张原图。"},
	}
	fixture, err := testkit.BuildReviewedChapter(t.TempDir(), "Synthetic Figure Ledger", prose, figure, func(ctx testkit.ReviewContext) (review.Record, error) {
		text, err := ctx.Block("The synthetic ledger references one original figure.")
		if err != nil {
			return review.Record{}, err
		}
		record := review.Record{
			SchemaVersion: review.SchemaVersion,
			ChapterID:     "figure",
			Langs:         []string{"zh-CN", "en"},
			Evidence: []review.Evidence{
				{ID: "e-text", ChapterID: "figure", BlockID: text.ID, SourceHash: text.SourceHash,
					Excerpt: text.Text, ExcerptHash: bundle.BlockSourceHash(bundle.NormalizeBlockText(text.Text))},
			},
			Claims: []review.Claim{
				{ID: "c-media", Kind: review.KindReported, Evidence: []string{"e-text"},
					Meaning: review.Meaning{Subject: "原图引用"}},
			},
			Path: []review.PathItem{
				{ID: "p-text", Kind: review.PathClaim, Heading: "Figures", ClaimIDs: []string{"c-media"}},
				{ID: "p-figure", Kind: review.PathMedia, MediaID: "m-fig", ClaimIDs: []string{"c-media"}},
			},
			Media: []review.Media{
				{ID: "m-fig", AssetPath: figure.Path, AssetSHA256: ctx.ImageDigest,
					Role: review.MediaSupporting, Disposition: review.DispositionKeepOnPath, Target: "c-media"},
			},
			Expressions: []review.Expression{
				{ID: "claim:c-media", Langs: map[string]review.ExpressionText{
					"zh-CN": {Text: "该合成账本引用了一张原图。"}, "en": {Text: "The synthetic ledger references one original figure."}}},
				{ID: "media:m-fig", Langs: map[string]review.ExpressionText{
					"zh-CN": {Text: "合成图注"}, "en": {Text: "Synthetic chart caption"}}},
				{ID: "title:chapter", Langs: map[string]review.ExpressionText{
					"zh-CN": {Text: "合成插图账本"}, "en": {Text: "Synthetic Figure Ledger"}}},
			},
		}
		return review.Sign(record, "synthetic-reviewer", review.VerdictApproved, "approved synthetic figure", "2026-12-01T00:00:00Z"), nil
	})
	if err != nil {
		t.Fatalf("build media fixture: %v", err)
	}
	return fixture
}

func impactContainsExpression(impact *review.Impact, id string) bool {
	if impact == nil {
		return false
	}
	for _, item := range impact.AffectedExpressions {
		if item.ID == id {
			return true
		}
	}
	return false
}

func assertExpressionAffected(t *testing.T, impact *review.Impact, id string) {
	t.Helper()
	if !impactContainsExpression(impact, id) {
		t.Fatalf("impact does not list %s: %#v", id, impact.AffectedExpressions)
	}
}

func expressionImpact(t *testing.T, impact *review.Impact, id string) review.AffectedExpression {
	t.Helper()
	if impact == nil {
		t.Fatalf("no impact report")
	}
	for _, item := range impact.AffectedExpressions {
		if item.ID == id {
			return item
		}
	}
	t.Fatalf("impact does not list %s: %#v", id, impact.AffectedExpressions)
	return review.AffectedExpression{}
}

// injectRecordExtensions rewrites the record file with one top-level and one
// per-claim key this binary does not model.
func injectRecordExtensions(t *testing.T, docPath string) {
	t.Helper()
	path := review.RecordPath(docPath)
	raw := readFileBytes(t, path)
	var top map[string]any
	if err := json.Unmarshal(raw, &top); err != nil {
		t.Fatalf("decode record: %v", err)
	}
	top["agentTrace"] = map[string]any{"step": 7, "tool": "synthetic-host"}
	claims, ok := top["claims"].([]any)
	if !ok {
		t.Fatalf("record has no claims array")
	}
	found := false
	for _, entry := range claims {
		claim, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		if claim["id"] == "c-target" {
			claim["editorNote"] = "keep this extension key"
			found = true
		}
	}
	if !found {
		t.Fatalf("fixture has no c-target claim to extend")
	}
	encoded, err := json.MarshalIndent(top, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(encoded, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
}

// assertRecordExtensions proves both extension keys survived and that the typed
// record is still intact.
func assertRecordExtensions(t *testing.T, docPath string) {
	t.Helper()
	path := review.RecordPath(docPath)
	raw := readFileBytes(t, path)
	var top map[string]any
	if err := json.Unmarshal(raw, &top); err != nil {
		t.Fatalf("decode record: %v", err)
	}
	trace, ok := top["agentTrace"].(map[string]any)
	if !ok || trace["tool"] != "synthetic-host" {
		t.Fatalf("top-level extension key was lost: %#v", top["agentTrace"])
	}
	if _, ok := top["generation"]; !ok {
		t.Fatalf("generation metadata is missing from the record")
	}
	claims, ok := top["claims"].([]any)
	if !ok {
		t.Fatalf("record has no claims array")
	}
	found := false
	for _, entry := range claims {
		claim, ok := entry.(map[string]any)
		if !ok || claim["id"] != "c-target" {
			continue
		}
		if claim["editorNote"] != "keep this extension key" {
			t.Fatalf("claim extension key was lost: %#v", claim)
		}
		found = true
	}
	if !found {
		t.Fatalf("c-target claim vanished from the record")
	}
	// The typed schema is still intact and the declared field order is kept.
	if !strings.Contains(string(raw), "\"schemaVersion\": 1") {
		t.Fatalf("record lost its schemaVersion field")
	}
	if !strings.HasPrefix(strings.TrimSpace(string(raw)), "{\n  \"schemaVersion\": 1,") {
		t.Fatalf("record no longer starts with schemaVersion")
	}
}
