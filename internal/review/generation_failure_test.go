package review_test

// Failure-injection coverage for the atomic generation publish (issue #39).
// A write or rename failure at ANY step must leave the previous generation
// byte-for-byte intact, with no staging debris and no partial history revision.

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"deepread/internal/bundle"
	"deepread/internal/review"
)

var publishSteps = []string{
	review.StepStage,
	review.StepPublishHistory,
	review.StepPublishSidecar,
	review.StepPublishPrev,
	review.StepPublishCitations,
	review.StepPublishLedger,
	review.StepPublishManifest,
	review.StepPublishRecord,
}

func TestGenerationPublishRollsBackEveryFailureStep(t *testing.T) {
	for _, step := range publishSteps {
		step := step
		t.Run(step, func(t *testing.T) {
			context := buildRevisionFixture(t)
			fixture := context.fixture
			if _, err := fixture.CompileReviewed("zh-CN"); err != nil {
				t.Fatalf("baseline compile: %v", err)
			}
			if _, err := bundle.AddNote(fixture.DocPath, bundle.AddNoteOptions{
				Heading: "Dates", Text: "合成读者批注：目标年份需要复核。", MsgID: "msg-note-1", Now: zeroTime(),
			}); err != nil {
				t.Fatalf("add synthetic note: %v", err)
			}
			before := snapshotTree(t, fixture.Dir)
			historyBefore := listFiles(t, filepath.Join(bundle.MetaDir(fixture.DocPath), "history"))

			_, err := review.Revise(fixture.DocPath, review.ReviseOptions{
				Patch:    mustParseRevisionPatch(t),
				MsgID:    "msg-fail-" + strings.ReplaceAll(step, ":", "-"),
				NoteIDs:  []string{"n1"},
				Now:      zeroTime(),
				Approve:  true,
				Reviewer: "synthetic-reviewer",
				Hook: func(current string) error {
					if current == step {
						return errors.New("injected write failure")
					}
					return nil
				},
			})
			if err == nil {
				t.Fatalf("injected failure at %s did not abort the publish", step)
			}
			if !strings.Contains(err.Error(), "injected write failure") {
				t.Fatalf("injected failure at %s returned %v", step, err)
			}

			// Every file is byte-for-byte identical to the previous generation.
			after := snapshotTree(t, fixture.Dir)
			assertTreesEqual(t, before, after)
			historyAfter := listFiles(t, filepath.Join(bundle.MetaDir(fixture.DocPath), "history"))
			if strings.Join(historyBefore, ",") != strings.Join(historyAfter, ",") {
				t.Fatalf("failed publish at %s left a partial history revision: %v -> %v", step, historyBefore, historyAfter)
			}
			if _, statErr := os.Stat(filepath.Join(bundle.MetaDir(fixture.DocPath), "history", "r2")); !errors.Is(statErr, os.ErrNotExist) {
				t.Fatalf("failed publish at %s left the r2 snapshot directory: %v", step, statErr)
			}
			assertNoStagingDebris(t, fixture.Dir)

			// The lock and record still carry the previous generation, so the
			// identical retry succeeds and lands exactly one new generation.
			record, _, loadErr := review.Load(fixture.DocPath)
			if loadErr != nil {
				t.Fatal(loadErr)
			}
			if record.Generation == nil || record.Generation.Revision != 1 {
				t.Fatalf("failed publish at %s moved the recorded generation: %#v", step, record.Generation)
			}
			retry, err := review.Revise(fixture.DocPath, review.ReviseOptions{
				Patch:    mustParseRevisionPatch(t),
				MsgID:    "msg-fail-" + strings.ReplaceAll(step, ":", "-"),
				NoteIDs:  []string{"n1"},
				Now:      zeroTime(),
				Approve:  true,
				Reviewer: "synthetic-reviewer",
			})
			if err != nil {
				t.Fatalf("retry after failed publish at %s: %v", step, err)
			}
			if retry.Revision != 2 || retry.IdempotentReplay {
				t.Fatalf("retry after %s = %#v, want a fresh revision 2", step, retry)
			}
			ledger, err := bundle.LoadLedger(fixture.DocPath)
			if err != nil {
				t.Fatal(err)
			}
			if len(ledger.Notes) != 1 || ledger.Notes[0].Status != bundle.NoteStatusResolved {
				t.Fatalf("retry after %s did not resolve the note exactly once: %#v", step, ledger.Notes)
			}
		})
	}
}

func assertNoStagingDebris(t *testing.T, root string) {
	t.Helper()
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		name := entry.Name()
		if strings.HasPrefix(name, ".deepread-gen-") || strings.HasPrefix(name, ".deepread-tmp-") {
			t.Fatalf("staging debris left behind: %s", path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk for staging debris: %v", err)
	}
}
