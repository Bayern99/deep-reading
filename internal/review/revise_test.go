package review_test

// Partial revision, dependency impact preview, atomic generation publish, and
// msg-id idempotency (issue #39). Every fixture is an original synthetic
// chapter: no real periodical text, images, or machine paths.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"deepread/internal/bundle"
	"deepread/internal/export"
	"deepread/internal/review"
	"deepread/internal/testkit"
	"deepread/internal/view"
)

const (
	revFoundedEN = "The riverside observatory was founded in 2024 as a volunteer group."
	revFoundedZH = "河畔观测站于 2024 年作为志愿团体成立。"
	revPublishEN = "In 2026 the observatory published a five-year plan."
	revPublishZH = "2026 年，该观测站发布了一项五年计划。"
	revCaveatEN  = "The plan states a target year, but the board has not adopted it."
	revCaveatZH  = "该计划写明了目标年份，但董事会尚未通过。"

	revTargetOldZH = "该计划的目标年份是 2024 年。"
	revTargetOldEN = "The plan's target year is 2024."
	revTargetNewZH = "该计划的目标年份是 2026 年。"
	revTargetNewEN = "The plan's target year is 2026."
)

type revisionFixture struct {
	fixture      *testkit.ReviewedFixture
	record       review.Record
	foundedBlock bundle.Block
	publishBlock bundle.Block
	caveatBlock  bundle.Block
}

// buildRevisionFixture builds the `c24` temporal-separation archetype: the
// record wrongly binds the plan's target year to the founding year, so a partial
// revision has to move one claim, its evidence, its timeline node, both language
// wordings, and its citation while leaving the founding and publication claims
// independently reviewed.
func buildRevisionFixture(t *testing.T) *revisionFixture {
	t.Helper()
	prose := []testkit.ReviewProse{
		{Kind: "h1", EN: "Synthetic Observatory Ledger", ZH: "合成观测站账本"},
		{Kind: "h2", EN: "Dates", ZH: "日期"},
		{Kind: "p", EN: revFoundedEN, ZH: revFoundedZH},
		{Kind: "p", EN: revPublishEN, ZH: revPublishZH},
		{Kind: "p", EN: revCaveatEN, ZH: revCaveatZH},
	}
	fixture, err := testkit.BuildReviewedChapter(t.TempDir(), "Synthetic Observatory Ledger", prose, nil, func(ctx testkit.ReviewContext) (review.Record, error) {
		block := func(text string) (bundle.Block, error) { return ctx.Block(text) }
		founded, err := block(revFoundedEN)
		if err != nil {
			return review.Record{}, err
		}
		publish, err := block(revPublishEN)
		if err != nil {
			return review.Record{}, err
		}
		caveat, err := block(revCaveatEN)
		if err != nil {
			return review.Record{}, err
		}
		evidence := func(id string, target bundle.Block) review.Evidence {
			return review.Evidence{ID: id, ChapterID: "ledger", BlockID: target.ID, SourceHash: target.SourceHash,
				Excerpt: target.Text, ExcerptHash: bundle.BlockSourceHash(bundle.NormalizeBlockText(target.Text))}
		}
		record := review.Record{
			SchemaVersion: review.SchemaVersion,
			ChapterID:     "ledger",
			Langs:         []string{"zh-CN", "en"},
			Evidence: []review.Evidence{
				evidence("e-founded", founded),
				evidence("e-published", publish),
				evidence("e-caveat", caveat),
			},
			Claims: []review.Claim{
				{ID: "c-founded", Kind: review.KindReported, Evidence: []string{"e-founded"},
					Meaning: review.Meaning{Subject: "观测站成立", Event: "founded", EventYear: "2024"}},
				{ID: "c-published", Kind: review.KindReported, Evidence: []string{"e-published"},
					Meaning: review.Meaning{Subject: "计划发布", Event: "published", PublishedYear: "2026"}},
				// Deliberately wrong: the plan's target year was copied from the
				// founding year and bound to the founding evidence.
				{ID: "c-target", Kind: review.KindReported, Evidence: []string{"e-founded"},
					Meaning:  review.Meaning{Subject: "目标年份", TargetYear: "2024"},
					Requires: []string{"q-target"}},
				{ID: "q-target", Kind: review.KindAttributed, Evidence: []string{"e-caveat"},
					Meaning: review.Meaning{Subject: "目标年份的限定"}},
			},
			Path: []review.PathItem{
				{ID: "p-dates", Kind: review.PathClaim, Heading: "Dates", ClaimIDs: []string{"c-founded", "c-published"}},
				{ID: "p-target", Kind: review.PathClaim, ClaimIDs: []string{"c-target"}},
				{ID: "p-caveat", Kind: review.PathClaim, ClaimIDs: []string{"q-target"}},
				{ID: "p-timeline", Kind: review.PathTimeline, RelationID: "r-timeline"},
			},
			Relations: []review.Relation{
				{ID: "r-timeline", Kind: review.RelationTemporal,
					From: []string{"c-founded"}, To: []string{"c-published", "c-target"}},
			},
			Expressions: []review.Expression{
				{ID: "claim:c-founded", Langs: map[string]review.ExpressionText{
					"zh-CN": {Text: revFoundedZH}, "en": {Text: revFoundedEN}}},
				{ID: "claim:c-published", Langs: map[string]review.ExpressionText{
					"zh-CN": {Text: revPublishZH}, "en": {Text: revPublishEN}}},
				{ID: "claim:c-target", Langs: map[string]review.ExpressionText{
					"zh-CN": {Text: revTargetOldZH}, "en": {Text: revTargetOldEN}}},
				{ID: "claim:q-target", Langs: map[string]review.ExpressionText{
					"zh-CN": {Text: revCaveatZH}, "en": {Text: revCaveatEN}}},
				{ID: "title:chapter", Langs: map[string]review.ExpressionText{
					"zh-CN": {Text: "合成观测站账本"}, "en": {Text: "Synthetic Observatory Ledger"}}},
			},
		}
		return review.Sign(record, "synthetic-reviewer", review.VerdictApproved, "approved synthetic dates", "2026-12-01T00:00:00Z"), nil
	})
	if err != nil {
		t.Fatalf("build revision fixture: %v", err)
	}
	blocks := map[string]bundle.Block{}
	for _, block := range fixture.Blocks {
		blocks[bundle.NormalizeBlockText(block.Text)] = block
	}
	return &revisionFixture{
		fixture:      fixture,
		record:       fixture.Record,
		foundedBlock: blocks[bundle.NormalizeBlockText(revFoundedEN)],
		publishBlock: blocks[bundle.NormalizeBlockText(revPublishEN)],
		caveatBlock:  blocks[bundle.NormalizeBlockText(revCaveatEN)],
	}
}

const revisionPatchJSON = `{
  "claims": [
    {"id": "c-target", "evidence": ["e-published"], "meaning": {"targetYear": "2026"}}
  ],
  "expressions": [
    {"id": "claim:c-target", "langs": {
      "zh-CN": {"text": "` + revTargetNewZH + `"},
      "en": {"text": "` + revTargetNewEN + `"}
    }}
  ]
}`

func mustParseRevisionPatch(t *testing.T) review.Patch {
	t.Helper()
	patch, err := review.ParsePatch([]byte(revisionPatchJSON))
	if err != nil {
		t.Fatalf("parse revision patch: %v", err)
	}
	return patch
}

func TestRevisionDryRunImpactPreservesUnrelatedClaims(t *testing.T) {
	context := buildRevisionFixture(t)
	fixture := context.fixture
	if _, err := fixture.CompileReviewed("zh-CN"); err != nil {
		t.Fatalf("baseline compile: %v", err)
	}
	before := snapshotTree(t, fixture.Dir)

	result, err := review.Revise(fixture.DocPath, review.ReviseOptions{
		Patch: mustParseRevisionPatch(t), DryRun: true, Now: zeroTime(),
	})
	if err != nil {
		t.Fatalf("dry-run revision: %v", err)
	}
	if !result.DryRun || result.Impact == nil {
		t.Fatalf("dry-run returned no impact: %#v", result)
	}
	// Zero disk writes: every file under the chapter directory is byte-identical
	// and no history revision was staged.
	after := snapshotTree(t, fixture.Dir)
	assertTreesEqual(t, before, after)

	impact := result.Impact
	if impact.InvalidationKind != review.InvalidationSemantic {
		t.Fatalf("invalidationKind = %q, want semantic", impact.InvalidationKind)
	}
	assertContains(t, impact.AffectedClaims, "c-target")
	assertContains(t, impact.AffectedRelations, "r-timeline")
	assertContains(t, impact.AffectedPathItems, "p-target")
	assertContains(t, impact.AffectedPathItems, "p-timeline")
	assertContains(t, impact.CaveatsNeedingReReview, "q-target")

	// Both language wordings of the revised claim are named.
	var targetExpression *review.AffectedExpression
	for i := range impact.AffectedExpressions {
		if impact.AffectedExpressions[i].ID == "claim:c-target" {
			targetExpression = &impact.AffectedExpressions[i]
		}
	}
	if targetExpression == nil {
		t.Fatalf("impact does not list claim:c-target: %#v", impact.AffectedExpressions)
	}
	if got := strings.Join(targetExpression.Langs, ","); got != "en,zh-CN" {
		t.Fatalf("affected expression languages = %q, want en,zh-CN", got)
	}

	// The citation map entries for the old and the new evidence block move.
	citedBlocks := map[string]bool{}
	for _, citation := range impact.AffectedCitations {
		for _, id := range citation.BlockIDs {
			citedBlocks[id] = true
		}
	}
	for _, block := range []bundle.Block{context.foundedBlock, context.publishBlock} {
		if !citedBlocks[block.ID] {
			t.Fatalf("affected citations do not name block %s: %#v", block.ID, impact.AffectedCitations)
		}
	}

	// Unrelated claims keep their valid review status: they are explicitly
	// unaffected and their fingerprints are carried over, not re-reviewed.
	assertContains(t, impact.UnaffectedClaims, "c-founded")
	assertContains(t, impact.UnaffectedClaims, "c-published")
	if containsString(impact.UnaffectedClaims, "q-target") {
		t.Fatalf("a caveat that must be re-checked is reported unaffected: %#v", impact.UnaffectedClaims)
	}
	if containsString(impact.AffectedClaims, "c-founded") || containsString(impact.AffectedClaims, "c-published") {
		t.Fatalf("unrelated claims were marked affected: %#v", impact.AffectedClaims)
	}
	preserved := preservedIDs(impact.PreservedReviews)
	sort.Strings(preserved)
	if got := strings.Join(preserved, ","); got != "c-founded,c-published" {
		t.Fatalf("preserved review fingerprints = %q, want c-founded,c-published", got)
	}
	if impact.StatusAfter != review.StatusStaleSemantic {
		t.Fatalf("dry-run candidate status = %q, want stale_semantic", impact.StatusAfter)
	}
}

func TestRevisionCommitPublishesOneGenerationAndUpdatesEveryFace(t *testing.T) {
	context := buildRevisionFixture(t)
	fixture := context.fixture
	baseline, err := fixture.CompileReviewed("zh-CN")
	if err != nil {
		t.Fatalf("baseline compile: %v", err)
	}
	oldSidecar := readFileBytes(t, bundle.ViewPath(fixture.DocPath))

	result, err := review.Revise(fixture.DocPath, review.ReviseOptions{
		Patch: mustParseRevisionPatch(t), MsgID: "msg-revise-1", Now: zeroTime(),
		Approve: true, Reviewer: "synthetic-reviewer",
	})
	if err != nil {
		t.Fatalf("commit revision: %v", err)
	}
	if result.IdempotentReplay {
		t.Fatalf("first revision was treated as a replay")
	}
	if result.Revision != baseline.Revision+1 {
		t.Fatalf("revision = %d, want %d", result.Revision, baseline.Revision+1)
	}
	if result.GenerationID == "" || result.SidecarSHA256 == "" {
		t.Fatalf("revision did not record its generation: %#v", result)
	}
	if result.Status != review.StatusFresh {
		t.Fatalf("committed generation status = %q, want fresh", result.Status)
	}

	record, found, err := review.Load(fixture.DocPath)
	if err != nil || !found {
		t.Fatalf("reload revised record: %v %v", err, found)
	}
	claim, ok := record.ClaimByID("c-target")
	if !ok || claim.Meaning.TargetYear != "2026" || strings.Join(claim.Evidence, ",") != "e-published" {
		t.Fatalf("revised claim = %#v, want targetYear 2026 on e-published", claim)
	}
	last := record.Reviews[len(record.Reviews)-1]
	if got := strings.Join(last.PreservedClaims, ","); got != "c-founded,c-published" {
		t.Fatalf("review preservedClaims = %q", got)
	}
	if got := strings.Join(last.ReReviewedClaims, ","); got != "c-target" {
		t.Fatalf("review reReviewedClaims = %q", got)
	}
	if record.Generation == nil {
		t.Fatalf("revised record carries no generation metadata")
	}
	// `review status` proves the preserved fingerprints still cover their claims.
	report, err := review.Validate(record, review.ValidateOptions{Input: inputFor(t, fixture)})
	if err != nil {
		t.Fatalf("validate revised record: %v", err)
	}
	if got := strings.Join(report.PreservedClaims, ","); got != "c-founded,c-published" {
		t.Fatalf("review status preservedClaims = %q", got)
	}
	if len(report.DriftedClaims) != 0 {
		t.Fatalf("review status reports drifted preserved claims: %v", report.DriftedClaims)
	}
	applied, ok := record.Generation.FindApplied("msg-revise-1")
	if !ok || applied.GenerationID != result.GenerationID {
		t.Fatalf("generation did not record the applied msgId: %#v", record.Generation.AppliedMessages)
	}

	// The v3 sidecar is recompiled from the one record: the corrected year is
	// present, the old wording is gone, and the sidecar parses as v3.
	sidecar := readFileBytes(t, bundle.ViewPath(fixture.DocPath))
	parsed, err := view.ReadView(sidecar)
	if err != nil {
		t.Fatalf("revised sidecar is not a v3 document: %v", err)
	}
	joined := strings.Join(parsed.Statements, "\n")
	if !strings.Contains(joined, revTargetNewZH) {
		t.Fatalf("revised sidecar lost the corrected Chinese wording:\n%s", joined)
	}
	if strings.Contains(joined, revTargetOldZH) {
		t.Fatalf("revised sidecar still contains old wording %q:\n%s", revTargetOldZH, joined)
	}
	// Both language expressions in the record were revised, even though this
	// sidecar only compiles the delivery language.
	expression, ok := record.ExpressionFor("claim:c-target")
	if !ok || strings.TrimSpace(expression.Langs["en"].Text) != revTargetNewEN {
		t.Fatalf("record en expression = %#v, want the corrected wording", expression.Langs["en"])
	}
	for _, lang := range []string{"zh-CN", "en"} {
		if strings.TrimSpace(expression.Langs[lang].Text) != map[string]string{"zh-CN": revTargetNewZH, "en": revTargetNewEN}[lang] {
			t.Fatalf("record %s expression = %q", lang, expression.Langs[lang].Text)
		}
	}
	if record.Generation.SidecarSHA256 != bundle.SHA256Hex(sidecar) {
		t.Fatalf("recorded mirror hash does not match the published sidecar")
	}

	// The Mark Go Go undo backup and the immutable history snapshot both carry
	// the previous and the new generation.
	if prev := readFileBytes(t, bundle.PrevViewPath(bundle.ViewPath(fixture.DocPath))); string(prev) != string(oldSidecar) {
		t.Fatalf(".genui.prev.json does not hold the previous generation")
	}
	r2 := filepath.Join(bundle.MetaDir(fixture.DocPath), "history", "r2.genui.json")
	if string(readFileBytes(t, r2)) != string(sidecar) {
		t.Fatalf("history r2.genui.json does not hold the new generation")
	}
	snapshot := filepath.Join(bundle.MetaDir(fixture.DocPath), "history", "r2", "generation.json")
	var generationSnapshot struct {
		Artifacts map[string]string `json:"artifacts"`
	}
	if err := json.Unmarshal(readFileBytes(t, snapshot), &generationSnapshot); err != nil {
		t.Fatalf("read generation snapshot: %v", err)
	}
	if generationSnapshot.Artifacts["sidecar"] != record.Generation.SidecarSHA256 {
		t.Fatalf("generation snapshot sidecar digest = %q", generationSnapshot.Artifacts["sidecar"])
	}

	// citations.json now cites exactly the evidence blocks of the revised record.
	citations, err := bundle.LoadCitations(fixture.DocPath)
	if err != nil {
		t.Fatal(err)
	}
	cited := map[string]bool{}
	for _, sources := range citations {
		for _, ids := range sources {
			for _, id := range ids {
				cited[id] = true
			}
		}
	}
	want := map[string]bool{context.foundedBlock.ID: true, context.publishBlock.ID: true, context.caveatBlock.ID: true}
	if len(cited) != len(want) {
		t.Fatalf("citation blocks = %#v, want %#v", cited, want)
	}
	for id := range want {
		if !cited[id] {
			t.Fatalf("citation map lost block %q: %#v", id, cited)
		}
	}

	// The re-exported bilingual delivery carries the corrected wording with no
	// dead back-link.
	delivery := filepath.Join(t.TempDir(), "delivery.html")
	if _, err := export.Export(fixture.DocPath, delivery, export.ExportOptions{
		Mode: bundle.ReadModeBilingual, Lang: "zh-CN",
	}); err != nil {
		t.Fatalf("export revised delivery: %v", err)
	}
	html := string(readFileBytes(t, delivery))
	if !strings.Contains(html, revTargetNewZH) {
		t.Fatalf("exported delivery lost the corrected Chinese wording")
	}
	for _, stale := range []string{revTargetOldZH, revTargetOldEN} {
		if strings.Contains(html, stale) {
			t.Fatalf("exported delivery still prints old wording %q", stale)
		}
	}
	for _, block := range []bundle.Block{context.foundedBlock, context.publishBlock, context.caveatBlock} {
		marker := `data-jump-target="#c01-` + block.ID + `" data-jump-block="` + block.ID + `"`
		if !strings.Contains(html, marker) {
			t.Fatalf("cited block %s has no live back-link", block.ID)
		}
	}
	if dead := deadAnchors(html); len(dead) > 0 {
		t.Fatalf("revised delivery has dead anchors: %v", dead)
	}
}

func TestRevisionMsgIDIdempotency(t *testing.T) {
	context := buildRevisionFixture(t)
	fixture := context.fixture
	if _, err := fixture.CompileReviewed("zh-CN"); err != nil {
		t.Fatalf("baseline compile: %v", err)
	}
	first, err := review.Revise(fixture.DocPath, review.ReviseOptions{
		Patch: mustParseRevisionPatch(t), MsgID: "msg-idem-1", Now: zeroTime(),
		Approve: true, Reviewer: "synthetic-reviewer",
	})
	if err != nil {
		t.Fatalf("first revision: %v", err)
	}
	recordBytes := readFileBytes(t, review.RecordPath(fixture.DocPath))
	history := listFiles(t, filepath.Join(bundle.MetaDir(fixture.DocPath), "history"))

	replay, err := review.Revise(fixture.DocPath, review.ReviseOptions{
		Patch: mustParseRevisionPatch(t), MsgID: "msg-idem-1", Now: zeroTime(),
		Approve: true, Reviewer: "synthetic-reviewer",
	})
	if err != nil {
		t.Fatalf("idempotent replay: %v", err)
	}
	if !replay.IdempotentReplay {
		t.Fatalf("exact repeat was not reported as an idempotent replay: %#v", replay)
	}
	if replay.Revision != first.Revision || replay.GenerationID != first.GenerationID {
		t.Fatalf("replay moved the generation: %#v", replay)
	}
	if string(readFileBytes(t, review.RecordPath(fixture.DocPath))) != string(recordBytes) {
		t.Fatalf("idempotent replay rewrote the review record")
	}
	if got := listFiles(t, filepath.Join(bundle.MetaDir(fixture.DocPath), "history")); strings.Join(got, ",") != strings.Join(history, ",") {
		t.Fatalf("idempotent replay wrote a duplicate history revision: %v -> %v", history, got)
	}

	// The same msgId with a different payload is a hard conflict (exit 5).
	other := mustParsePatchJSON(t, `{"expressions":[{"id":"claim:c-founded","langs":{"en":{"text":"Divergent synthetic wording."}}}]}`)
	_, err = review.Revise(fixture.DocPath, review.ReviseOptions{
		Patch: other, MsgID: "msg-idem-1", Now: zeroTime(),
	})
	var conflict *review.ConflictError
	if !errors.As(err, &conflict) || conflict.Code != "MSG_ID_CONFLICT" {
		t.Fatalf("different payload with a reused msgId = %v, want MSG_ID_CONFLICT", err)
	}
}

func TestRevisionUpstreamSidecarEditIsProtected(t *testing.T) {
	context := buildRevisionFixture(t)
	fixture := context.fixture
	if _, err := fixture.CompileReviewed("zh-CN"); err != nil {
		t.Fatalf("baseline compile: %v", err)
	}
	sidecarPath := bundle.ViewPath(fixture.DocPath)
	original := readFileBytes(t, sidecarPath)
	edited := strings.Replace(string(original), revTargetOldZH, revTargetNewZH, 1)
	if edited == string(original) {
		t.Fatalf("synthetic sidecar edit did not apply")
	}
	if err := os.WriteFile(sidecarPath, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := review.Revise(fixture.DocPath, review.ReviseOptions{
		Patch: mustParseRevisionPatch(t), MsgID: "msg-upstream", Now: zeroTime(),
	})
	var conflict *review.ConflictError
	if !errors.As(err, &conflict) || conflict.Code != "UPSTREAM_SIDECAR_CONFLICT" {
		t.Fatalf("revising over an upstream sidecar edit = %v, want UPSTREAM_SIDECAR_CONFLICT", err)
	}
	if len(conflict.Diff) == 0 || len(conflict.Details) == 0 {
		t.Fatalf("upstream conflict carries no statement diff: %#v", conflict)
	}
	if !strings.Contains(strings.Join(conflict.Details, " "), "review_claims") {
		t.Fatalf("conflict diff does not locate the diverged statement: %#v", conflict.Details)
	}
	if string(readFileBytes(t, sidecarPath)) != edited {
		t.Fatalf("a refused revision modified the upstream sidecar")
	}

	// A plain recompile is protected the same way.
	if _, err := review.Commit(fixture.DocPath, review.CommitOptions{Lang: "zh-CN", WriteCitations: true}); err == nil {
		t.Fatalf("recompile overwrote an upstream sidecar edit")
	} else if !errors.As(err, &conflict) || conflict.Code != "UPSTREAM_SIDECAR_CONFLICT" {
		t.Fatalf("recompile conflict = %v", err)
	}

	// --expected-sha256 is a second CAS gate on the sidecar bytes.
	if _, err := review.Revise(fixture.DocPath, review.ReviseOptions{
		Patch: mustParseRevisionPatch(t), Force: true, ExpectedSidecarSHA256: strings.Repeat("0", 64), Now: zeroTime(),
	}); err == nil {
		t.Fatalf("revision ignored --expected-sha256")
	} else if !errors.As(err, &conflict) || conflict.Code != "EXPECTED_SHA256_MISMATCH" {
		t.Fatalf("expected-sha256 conflict = %v", err)
	}

	// An explicit --force reconciles the sidecar from the record.
	if _, err := review.Commit(fixture.DocPath, review.CommitOptions{Lang: "zh-CN", WriteCitations: true, Force: true}); err != nil {
		t.Fatalf("forced recompile: %v", err)
	}
	if string(readFileBytes(t, sidecarPath)) == edited {
		t.Fatalf("forced recompile did not restore the compiled sidecar")
	}
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func mustParsePatchJSON(t *testing.T, raw string) review.Patch {
	t.Helper()
	patch, err := review.ParsePatch([]byte(raw))
	if err != nil {
		t.Fatalf("parse patch %s: %v", raw, err)
	}
	return patch
}

func readFileBytes(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return data
}

func assertContains(t *testing.T, values []string, want string) {
	t.Helper()
	if !containsString(values, want) {
		t.Fatalf("%q is missing from %#v", want, values)
	}
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func preservedIDs(preserved []review.PreservedClaimReview) []string {
	out := make([]string, 0, len(preserved))
	for _, item := range preserved {
		out = append(out, item.ClaimID)
	}
	return out
}

// snapshotTree hashes every file under root so a test can prove zero writes.
func snapshotTree(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(raw)
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		out[filepath.ToSlash(relative)] = hex.EncodeToString(sum[:])
		return nil
	})
	if err != nil {
		t.Fatalf("snapshot tree %s: %v", root, err)
	}
	return out
}

func assertTreesEqual(t *testing.T, before, after map[string]string) {
	t.Helper()
	for path, hash := range before {
		if after[path] != hash {
			t.Fatalf("file %s changed (%s -> %s)", path, hash, after[path])
		}
	}
	for path := range after {
		if _, ok := before[path]; !ok {
			t.Fatalf("unexpected new file after revision: %s", path)
		}
	}
}

func listFiles(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		out = append(out, filepath.ToSlash(relative))
		return nil
	})
	if err != nil {
		t.Fatalf("list %s: %v", root, err)
	}
	sort.Strings(out)
	return out
}

var hrefAnchorRE = regexp.MustCompile(`href="#([^"]+)"`)

// deadAnchors lists local href targets that no element id provides.
func deadAnchors(html string) []string {
	ids := map[string]bool{}
	for _, match := range regexp.MustCompile(`id="([^"]+)"`).FindAllStringSubmatch(html, -1) {
		ids[match[1]] = true
	}
	var dead []string
	seen := map[string]bool{}
	for _, match := range hrefAnchorRE.FindAllStringSubmatch(html, -1) {
		target := match[1]
		if seen[target] || ids[target] || strings.HasPrefix(target, "http") {
			continue
		}
		seen[target] = true
		dead = append(dead, target)
	}
	return dead
}
