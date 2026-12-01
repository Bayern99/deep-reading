package main

// CLI-level coverage for `deepread review revise` (issue #39): zero-write impact
// preview, msg-id idempotency, exit-5 conflicts, and atomic generation publish.

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"deepread/internal/bundle"
	"deepread/internal/review"
	"deepread/internal/testkit"
)

const (
	cliRevFoundedEN   = "The riverside observatory was founded in 2024 as a volunteer group."
	cliRevFoundedZH   = "河畔观测站于 2024 年作为志愿团体成立。"
	cliRevPublishEN   = "In 2026 the observatory published a five-year plan."
	cliRevPublishZH   = "2026 年，该观测站发布了一项五年计划。"
	cliRevCaveatEN    = "The plan states a target year, but the board has not adopted it."
	cliRevCaveatZH    = "该计划写明了目标年份，但董事会尚未通过。"
	cliRevOldTarget   = "该计划的目标年份是 2024 年。"
	cliRevOldTargetEN = "The plan's target year is 2024."
	cliRevNewTarget   = "该计划的目标年份是 2026 年。"
	cliRevNewTargetEN = "The plan's target year is 2026."
)

func buildCLIRevisionFixture(t *testing.T) *testkit.ReviewedFixture {
	t.Helper()
	prose := []testkit.ReviewProse{
		{Kind: "h1", EN: "Synthetic Observatory Ledger", ZH: "合成观测站账本"},
		{Kind: "h2", EN: "Dates", ZH: "日期"},
		{Kind: "p", EN: cliRevFoundedEN, ZH: cliRevFoundedZH},
		{Kind: "p", EN: cliRevPublishEN, ZH: cliRevPublishZH},
		{Kind: "p", EN: cliRevCaveatEN, ZH: cliRevCaveatZH},
	}
	fixture, err := testkit.BuildReviewedChapter(t.TempDir(), "Synthetic Observatory Ledger", prose, nil, func(ctx testkit.ReviewContext) (review.Record, error) {
		founded, err := ctx.Block(cliRevFoundedEN)
		if err != nil {
			return review.Record{}, err
		}
		published, err := ctx.Block(cliRevPublishEN)
		if err != nil {
			return review.Record{}, err
		}
		caveat, err := ctx.Block(cliRevCaveatEN)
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
				evidence("e-published", published),
				evidence("e-caveat", caveat),
			},
			Claims: []review.Claim{
				{ID: "c-founded", Kind: review.KindReported, Evidence: []string{"e-founded"},
					Meaning: review.Meaning{Subject: "观测站成立", Event: "founded", EventYear: "2024"}},
				{ID: "c-published", Kind: review.KindReported, Evidence: []string{"e-published"},
					Meaning: review.Meaning{Subject: "计划发布", Event: "published", PublishedYear: "2026"}},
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
			},
			Expressions: []review.Expression{
				{ID: "claim:c-founded", Langs: map[string]review.ExpressionText{
					"zh-CN": {Text: cliRevFoundedZH}, "en": {Text: cliRevFoundedEN}}},
				{ID: "claim:c-published", Langs: map[string]review.ExpressionText{
					"zh-CN": {Text: cliRevPublishZH}, "en": {Text: cliRevPublishEN}}},
				{ID: "claim:c-target", Langs: map[string]review.ExpressionText{
					"zh-CN": {Text: cliRevOldTarget}, "en": {Text: cliRevOldTargetEN}}},
				{ID: "claim:q-target", Langs: map[string]review.ExpressionText{
					"zh-CN": {Text: cliRevCaveatZH}, "en": {Text: cliRevCaveatEN}}},
				{ID: "title:chapter", Langs: map[string]review.ExpressionText{
					"zh-CN": {Text: "合成观测站账本"}, "en": {Text: "Synthetic Observatory Ledger"}}},
			},
		}
		return review.Sign(record, "synthetic-reviewer", review.VerdictApproved, "approved synthetic dates", "2026-12-01T00:00:00Z"), nil
	})
	if err != nil {
		t.Fatalf("build CLI revision fixture: %v", err)
	}
	return fixture
}

func cliRevisionPatch() string {
	return `{
  "claims": [
    {"id": "c-target", "evidence": ["e-published"], "meaning": {"targetYear": "2026"}}
  ],
  "expressions": [
    {"id": "claim:c-target", "langs": {
      "zh-CN": {"text": "` + cliRevNewTarget + `"},
      "en": {"text": "` + cliRevNewTargetEN + `"}
    }}
  ]
}`
}

func TestCLIReviewReviseDryRunIdempotencyAndConflicts(t *testing.T) {
	fixture := buildCLIRevisionFixture(t)
	// A reader note is resolved by the revision, which makes the ledger part of
	// the atomic generation publish.
	if _, _, code := runCLI(t, "", "note", "add", fixture.DocPath, "--heading", "Dates", "--text", "合成读者批注：目标年份需要复核。", "--msg-id", "msg-note-cli"); code != 0 {
		t.Fatalf("note add exited %d", code)
	}
	mustRun(t, "", "review", "compile", fixture.DocPath, "--lang", "zh-CN")

	marker := map[string]string{}
	for _, path := range []string{review.RecordPath(fixture.DocPath), bundle.ViewPath(fixture.DocPath), bundle.CitationsPath(fixture.DocPath)} {
		marker[path] = fileHash(t, path)
	}

	// --dry-run: full impact report, zero writes.
	dryRaw := mustRun(t, cliRevisionPatch(), "review", "revise", fixture.DocPath, "--patch-file", "-", "--dry-run", "--json")
	dry := decode[review.ReviseResult](t, dryRaw)
	if !dry.DryRun || dry.Impact == nil || dry.Impact.InvalidationKind != review.InvalidationSemantic {
		t.Fatalf("unexpected dry-run result: %s", dryRaw)
	}
	if !strings.Contains(strings.Join(dry.Impact.AffectedClaims, ","), "c-target") {
		t.Fatalf("dry-run lost the affected claim: %s", dryRaw)
	}
	if !strings.Contains(strings.Join(dry.Impact.CaveatsNeedingReReview, ","), "q-target") {
		t.Fatalf("dry-run lost the caveat needing re-review: %s", dryRaw)
	}
	if !strings.Contains(strings.Join(dry.PreservedClaims, ","), "c-founded") {
		t.Fatalf("dry-run lost the preserved claim fingerprints: %s", dryRaw)
	}
	for path, hash := range marker {
		if fileHash(t, path) != hash {
			t.Fatalf("--dry-run wrote %s", path)
		}
	}

	// Commit with a msgId and a linked note.
	commitRaw := mustRun(t, cliRevisionPatch(), "review", "revise", fixture.DocPath, "--patch-file", "-", "--msg-id", "msg-cli-1", "--note", "n1", "--approve", "--reviewer", "synthetic-reviewer")
	committed := decode[review.ReviseResult](t, commitRaw)
	if committed.Revision != 2 || committed.IdempotentReplay || committed.Status != review.StatusFresh {
		t.Fatalf("unexpected revision result: %s", commitRaw)
	}
	if strings.Join(committed.ResolvedNotes, ",") != "n1" {
		t.Fatalf("revision did not report the resolved note: %s", commitRaw)
	}
	ledger, err := bundle.LoadLedger(fixture.DocPath)
	if err != nil || len(ledger.Notes) != 1 || ledger.Notes[0].Status != bundle.NoteStatusResolved {
		t.Fatalf("ledger after revision = %#v (%v)", ledger.Notes, err)
	}

	// Replaying the exact same msgId is a safe no-op.
	replayRaw := mustRun(t, cliRevisionPatch(), "review", "revise", fixture.DocPath, "--patch-file", "-", "--msg-id", "msg-cli-1", "--note", "n1", "--approve", "--reviewer", "synthetic-reviewer")
	replay := decode[review.ReviseResult](t, replayRaw)
	if !replay.IdempotentReplay || replay.Revision != 2 {
		t.Fatalf("exact replay was not idempotent: %s", replayRaw)
	}
	if _, statErr := os.Stat(filepath.Join(bundle.MetaDir(fixture.DocPath), "history", "r3.genui.json")); !os.IsNotExist(statErr) {
		t.Fatalf("idempotent replay created a third history revision: %v", statErr)
	}

	// The same msgId with a different payload is a structured exit-5 conflict.
	diffPatch := `{"expressions":[{"id":"claim:c-founded","langs":{"en":{"text":"Divergent synthetic wording."}}}]}`
	_, stderr, code := runCLI(t, diffPatch, "review", "revise", fixture.DocPath, "--patch-file", "-", "--msg-id", "msg-cli-1", "--approve", "--reviewer", "synthetic-reviewer")
	if code != 5 {
		t.Fatalf("msg-id conflict exited %d, want 5\n%s", code, stderr)
	}
	if body := decode[errorEnvelope](t, stderr); body.Error.Code != "MSG_ID_CONFLICT" {
		t.Fatalf("msg-id conflict code = %q", body.Error.Code)
	}

	// An upstream sidecar edit is protected with a precise diff, exit 5, and the
	// edit stays intact.
	sidecarPath := bundle.ViewPath(fixture.DocPath)
	sidecar := readFile(t, sidecarPath)
	edited := strings.Replace(sidecar, cliRevNewTarget, "上游手工改写的年份。", 1)
	if edited == sidecar {
		t.Fatalf("synthetic upstream edit did not apply")
	}
	if err := os.WriteFile(sidecarPath, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	_, stderr, code = runCLI(t, cliRevisionPatch(), "review", "revise", fixture.DocPath, "--patch-file", "-", "--msg-id", "msg-cli-2")
	if code != 5 {
		t.Fatalf("upstream sidecar conflict exited %d, want 5\n%s", code, stderr)
	}
	body := decode[errorEnvelope](t, stderr)
	if body.Error.Code != "UPSTREAM_SIDECAR_CONFLICT" || len(body.Error.Diff) == 0 {
		t.Fatalf("upstream conflict envelope = %s", stderr)
	}
	if readFile(t, sidecarPath) != edited {
		t.Fatalf("a refused revision modified the upstream sidecar")
	}

	// Missing patch input is a usage error (exit 2).
	if _, _, code := runCLI(t, "", "review", "revise", fixture.DocPath); code != 2 {
		t.Fatalf("missing patch exited %d, want 2", code)
	}
}

func fileHash(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// TestCLIReviewReviseRequiresExplicitApproval proves an unapproved revision
// keeps the record stale (exit 3 at the formal gate) and that a removed caveat is
// reported for re-review instead of vanishing with a fresh status.
func TestCLIReviewReviseRequiresExplicitApproval(t *testing.T) {
	fixture := buildCLIRevisionFixture(t)
	mustRun(t, "", "review", "compile", fixture.DocPath, "--lang", "zh-CN")

	// Drop the required caveat. The revision itself must never sign it.
	caveatPatch := `{"claims":[{"id":"c-target","evidence":["e-published"],"requires":[],"meaning":{"targetYear":"2026"}}]}`
	dryRaw := mustRun(t, caveatPatch, "review", "revise", fixture.DocPath, "--patch-file", "-", "--dry-run", "--json")
	dry := decode[review.ReviseResult](t, dryRaw)
	if dry.Impact == nil || !strings.Contains(strings.Join(dry.Impact.CaveatsNeedingReReview, ","), "q-target") {
		t.Fatalf("dry-run did not list the removed caveat for re-review: %s", dryRaw)
	}
	if strings.Contains(strings.Join(preservedFromImpact(dry.Impact), ","), "q-target") {
		t.Fatalf("the removed caveat is reported preserved: %s", dryRaw)
	}
	if dry.Status != review.StatusStaleSemantic {
		t.Fatalf("dry-run status after caveat removal = %q, want stale_semantic", dry.Status)
	}

	commitRaw := mustRun(t, caveatPatch, "review", "revise", fixture.DocPath, "--patch-file", "-", "--msg-id", "msg-cli-caveat")
	committed := decode[review.ReviseResult](t, commitRaw)
	if committed.Status != review.StatusStaleSemantic {
		t.Fatalf("unapproved revision status = %q, want stale_semantic: %s", committed.Status, commitRaw)
	}

	// The formal gate refuses the unreviewed edit with exit 3.
	_, stderr, code := runCLI(t, "", "review", "validate", fixture.DocPath, "--require-approved")
	if code != 3 {
		t.Fatalf("validate --require-approved after an unapproved revision exited %d, want 3\n%s", code, stderr)
	}
	if body := decode[errorEnvelope](t, stderr); body.Error.Code != "STALE_REVIEW_RECORD" {
		t.Fatalf("gate code = %q, want STALE_REVIEW_RECORD", body.Error.Code)
	}

	// --approve without a reviewer name is a usage-class rejection, not a silent
	// self-approval.
	if _, stderr, code := runCLI(t, caveatPatch, "review", "revise", fixture.DocPath, "--patch-file", "-", "--msg-id", "msg-cli-caveat-2", "--approve"); code != 3 {
		t.Fatalf("revise --approve without --reviewer exited %d, want 3\n%s", code, stderr)
	}

	// A named reviewer can sign it.
	approvedRaw := mustRun(t, caveatPatch, "review", "revise", fixture.DocPath, "--patch-file", "-", "--msg-id", "msg-cli-caveat-3", "--approve", "--reviewer", "synthetic-reviewer")
	approved := decode[review.ReviseResult](t, approvedRaw)
	if approved.Status != review.StatusFresh {
		t.Fatalf("approved revision status = %q, want fresh: %s", approved.Status, approvedRaw)
	}
	mustRun(t, "", "review", "validate", fixture.DocPath, "--require-approved")
}

func preservedFromImpact(impact *review.Impact) []string {
	if impact == nil {
		return nil
	}
	out := make([]string, 0, len(impact.PreservedReviews))
	for _, item := range impact.PreservedReviews {
		out = append(out, item.ClaimID)
	}
	return out
}
