package review_test

// Crash-recoverable publish, rollback fidelity, and CAS diff precision
// (issue #39 audit follow-up). Every fixture is original synthetic prose.

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"deepread/internal/bundle"
	"deepread/internal/review"
	"deepread/internal/testkit"
	"deepread/internal/view"
)

// TestPublishCrashRecoveryResumesAfterInterruptedCommit reproduces a publish
// killed after the sidecar was renamed but before the record was: the intent
// journal and the partially published generation are on disk, the mirror looks
// edited, and the retry must recover and commit instead of reporting
// UPSTREAM_SIDECAR_CONFLICT.
func TestPublishCrashRecoveryResumesAfterInterruptedCommit(t *testing.T) {
	context := buildRevisionFixture(t)
	fixture := context.fixture
	if _, err := fixture.CompileReviewed("zh-CN"); err != nil {
		t.Fatalf("baseline compile: %v", err)
	}
	sidecarPath := bundle.ViewPath(fixture.DocPath)
	pristine := readFileBytes(t, sidecarPath)

	_, err := review.Revise(fixture.DocPath, review.ReviseOptions{
		Patch: mustParseRevisionPatch(t), MsgID: "msg-crash-1", Now: zeroTime(),
		Approve: true, Reviewer: "synthetic-reviewer",
		Hook: func(step string) error {
			if step == review.StepPublishCitations {
				return review.ErrAbandonPublish
			}
			return nil
		},
	})
	if !errors.Is(err, review.ErrAbandonPublish) {
		t.Fatalf("interrupted publish = %v, want ErrAbandonPublish", err)
	}

	meta := bundle.MetaDir(fixture.DocPath)
	journalPath := filepath.Join(meta, "publish-intent.json")
	if _, statErr := os.Stat(journalPath); statErr != nil {
		t.Fatalf("interrupted publish left no intent journal: %v", statErr)
	}
	if hasStagingDebris(t, fixture.Dir) == false {
		t.Fatalf("interrupted publish left no staging debris to clean")
	}
	// The sidecar moved to the new generation while the record still describes the
	// previous one, so a plain mirror check sees an edited sidecar.
	record, _, loadErr := review.Load(fixture.DocPath)
	if loadErr != nil {
		t.Fatal(loadErr)
	}
	if record.Generation == nil || record.Generation.Revision != 1 {
		t.Fatalf("record generation = %#v, want revision 1", record.Generation)
	}
	if err := review.CheckSidecarMirror(fixture.DocPath, record, ""); err == nil {
		t.Fatalf("the interrupted publish left a clean-looking mirror")
	} else if !hasConflictCode(err, "UPSTREAM_SIDECAR_CONFLICT") {
		t.Fatalf("mirror check after the interrupted publish = %v", err)
	}

	// Retrying the same msg id must recover the prior generation first, then
	// commit exactly one new revision.
	retry, err := review.Revise(fixture.DocPath, review.ReviseOptions{
		Patch: mustParseRevisionPatch(t), MsgID: "msg-crash-1", Now: zeroTime(),
		Approve: true, Reviewer: "synthetic-reviewer",
	})
	if err != nil {
		t.Fatalf("retry after an interrupted publish = %v", err)
	}
	if retry.IdempotentReplay || retry.Revision != 2 {
		t.Fatalf("retry after an interrupted publish = %#v, want a fresh revision 2", retry)
	}
	if _, statErr := os.Stat(journalPath); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("the recovered publish kept the intent journal: %v", statErr)
	}
	if _, statErr := os.Stat(filepath.Join(meta, "snapshots")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("the recovered publish kept the pending snapshot directory: %v", statErr)
	}
	if hasStagingDebris(t, fixture.Dir) {
		t.Fatalf("the recovered publish left staging debris")
	}
	record, _, loadErr = review.Load(fixture.DocPath)
	if loadErr != nil {
		t.Fatal(loadErr)
	}
	sidecar := readFileBytes(t, sidecarPath)
	if sidecar == nil || bundle.SHA256Hex(sidecar) != record.Generation.SidecarSHA256 {
		t.Fatalf("recovered generation does not match the on-disk sidecar")
	}
	if string(sidecar) == string(pristine) {
		t.Fatalf("the retried publish did not replace the sidecar")
	}
	// Exactly one history revision is recorded for the retry.
	if _, statErr := os.Stat(filepath.Join(meta, "history", "r2", "generation.json")); statErr != nil {
		t.Fatalf("recovered publish did not land revision 2: %v", statErr)
	}
	if _, statErr := os.Stat(filepath.Join(meta, "history", "r3")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("recovered publish wrote a third history revision: %v", statErr)
	}
}

// TestPublishRollbackRestoresModeAndRemovesFirstPublishDirs proves a rollback
// keeps the original permission bits and removes the history directory it
// created on a first publish.
func TestPublishRollbackRestoresModeAndRemovesFirstPublishDirs(t *testing.T) {
	fixture := buildChainFixture(t)
	sidecarPath := bundle.ViewPath(fixture.DocPath)
	placeholder := []byte("placeholder v3 sidecar written by the test\n")
	if err := os.WriteFile(sidecarPath, placeholder, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(sidecarPath, 0o600); err != nil {
		t.Fatal(err)
	}
	meta := bundle.MetaDir(fixture.DocPath)
	if _, statErr := os.Stat(filepath.Join(meta, "history")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("fixture already carries a history directory: %v", statErr)
	}

	_, err := review.Commit(fixture.DocPath, review.CommitOptions{
		Lang: "zh-CN", WriteCitations: true,
		Hook: func(step string) error {
			if step == review.StepPublishRecord {
				return errors.New("injected record failure")
			}
			return nil
		},
	})
	if err == nil || !strings.Contains(err.Error(), "injected record failure") {
		t.Fatalf("injected failure = %v, want the injected error", err)
	}
	restored := readFileBytes(t, sidecarPath)
	if string(restored) != string(placeholder) {
		t.Fatalf("rollback did not restore the previous sidecar bytes")
	}
	if mode := bundle.FilePerm(sidecarPath); mode != 0o600 {
		t.Fatalf("rollback widened the sidecar mode to %o, want 0600", mode)
	}
	if _, statErr := os.Stat(filepath.Join(meta, "history")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("first-publish rollback kept the history directory it created: %v", statErr)
	}
	if hasStagingDebris(t, fixture.Dir) {
		t.Fatalf("first-publish rollback left staging debris")
	}
	if _, statErr := os.Stat(filepath.Join(meta, "publish-intent.json")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("first-publish rollback kept the intent journal: %v", statErr)
	}

	// The bundle is still publishable after the rollback.
	if _, err := review.Commit(fixture.DocPath, review.CommitOptions{Lang: "zh-CN", WriteCitations: true}); err != nil {
		t.Fatalf("compile after rollback: %v", err)
	}
}

// TestSidecarConflictDiffCentersOnLateDivergence proves a single long statement
// reports the exact divergence past character 300 instead of its opening words.
func TestSidecarConflictDiffCentersOnLateDivergence(t *testing.T) {
	fixture := buildLongStatementFixture(t)
	if _, err := fixture.CompileReviewed("zh-CN"); err != nil {
		t.Fatalf("baseline compile: %v", err)
	}
	sidecarPath := bundle.ViewPath(fixture.DocPath)
	pristine := string(readFileBytes(t, sidecarPath))
	runes := []rune(longStatementZH)
	if len(runes) < 360 {
		t.Fatalf("synthetic statement text is only %d runes", len(runes))
	}
	mutatedRunes := append([]rune(nil), runes...)
	mutatedRunes[330] = '甲'
	mutated := string(mutatedRunes)
	if mutated == longStatementZH {
		t.Fatalf("synthetic mutation did not change the text")
	}
	edited := strings.Replace(pristine, longStatementZH, mutated, 1)
	if edited == pristine {
		t.Fatalf("synthetic sidecar edit did not apply")
	}
	if err := os.WriteFile(sidecarPath, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := review.Commit(fixture.DocPath, review.CommitOptions{Lang: "zh-CN", WriteCitations: true})
	var conflict *review.ConflictError
	if !errors.As(err, &conflict) || conflict.Code != "UPSTREAM_SIDECAR_CONFLICT" {
		t.Fatalf("committing over an edited long statement = %v, want UPSTREAM_SIDECAR_CONFLICT", err)
	}
	var changed *review.StatementDiff
	for index := range conflict.Diff {
		if conflict.Diff[index].Change == "changed" {
			changed = &conflict.Diff[index]
			break
		}
	}
	if changed == nil {
		t.Fatalf("conflict carries no changed statement diff: %#v", conflict.Diff)
	}
	if changed.Offset <= 300 {
		t.Fatalf("divergence offset = %d, want the real divergence past 300", changed.Offset)
	}
	if !strings.Contains(changed.Actual, "甲") {
		t.Fatalf("actual snippet does not show the divergence: %q", changed.Actual)
	}
	if strings.Contains(changed.Expected, "甲") {
		t.Fatalf("expected snippet shows the mutation: %q", changed.Expected)
	}
	if !strings.HasPrefix(changed.Actual, "…") {
		t.Fatalf("actual snippet is not centred on the divergence: %q", changed.Actual)
	}
	if len([]rune(changed.Actual)) > 242 {
		t.Fatalf("actual snippet is not bounded: %d runes", len([]rune(changed.Actual)))
	}
	if !strings.Contains(strings.Join(conflict.Details, " "), "character") {
		t.Fatalf("conflict details do not name the divergence offset: %#v", conflict.Details)
	}
	if string(readFileBytes(t, sidecarPath)) != edited {
		t.Fatalf("a refused compile modified the edited sidecar")
	}
}

// ---------------------------------------------------------------------------
// Fixtures and helpers
// ---------------------------------------------------------------------------

var longStatementZH = strings.Repeat("合成观测站把每一次校准步骤记入账本。", 24)

func buildLongStatementFixture(t *testing.T) *testkit.ReviewedFixture {
	t.Helper()
	prose := []testkit.ReviewProse{
		{Kind: "h1", EN: "Synthetic Long Statement", ZH: "合成长陈述"},
		{Kind: "p", EN: "The synthetic observatory keeps one long reviewed statement.", ZH: "合成观测站保留一条很长的审读陈述。"},
	}
	fixture, err := testkit.BuildReviewedChapter(t.TempDir(), "Synthetic Long Statement", prose, nil, func(ctx testkit.ReviewContext) (review.Record, error) {
		block, err := ctx.Block("The synthetic observatory keeps one long reviewed statement.")
		if err != nil {
			return review.Record{}, err
		}
		record := review.Record{
			SchemaVersion: review.SchemaVersion,
			ChapterID:     "long",
			Langs:         []string{"zh-CN", "en"},
			Evidence: []review.Evidence{
				{ID: "e-long", ChapterID: "long", BlockID: block.ID, SourceHash: block.SourceHash,
					Excerpt: block.Text, ExcerptHash: bundle.BlockSourceHash(bundle.NormalizeBlockText(block.Text))},
			},
			Claims: []review.Claim{
				{ID: "c-long", Kind: review.KindReported, Evidence: []string{"e-long"},
					Meaning: review.Meaning{Subject: "长陈述"}},
			},
			Path: []review.PathItem{
				{ID: "p-long", Kind: review.PathClaim, ClaimIDs: []string{"c-long"}},
			},
			Expressions: []review.Expression{
				{ID: "claim:c-long", Langs: map[string]review.ExpressionText{
					"zh-CN": {Text: longStatementZH},
					"en":    {Text: "The synthetic observatory keeps one long reviewed statement."}}},
				{ID: "title:chapter", Langs: map[string]review.ExpressionText{
					"zh-CN": {Text: "合成长陈述"}, "en": {Text: "Synthetic Long Statement"}}},
			},
		}
		return review.Sign(record, "synthetic-reviewer", review.VerdictApproved, "approved synthetic long statement", "2026-12-01T00:00:00Z"), nil
	})
	if err != nil {
		t.Fatalf("build long statement fixture: %v", err)
	}
	return fixture
}

func hasConflictCode(err error, code string) bool {
	var conflict *review.ConflictError
	if !errors.As(err, &conflict) {
		return false
	}
	return conflict.Code == code
}

// hasStagingDebris reports whether any .deepread-gen-* / .deepread-tmp-* file is
// still on disk.
func hasStagingDebris(t *testing.T, root string) bool {
	t.Helper()
	found := false
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		name := entry.Name()
		if strings.HasPrefix(name, ".deepread-gen-") || strings.HasPrefix(name, ".deepread-tmp-") {
			found = true
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk for staging debris: %v", err)
	}
	return found
}

// statementsOf parses a v3 sidecar into its statement list.
func statementsOf(t *testing.T, path string) []string {
	t.Helper()
	parsed, err := view.ReadView(readFileBytes(t, path))
	if err != nil {
		t.Fatalf("parse sidecar %s: %v", path, err)
	}
	return parsed.Statements
}
