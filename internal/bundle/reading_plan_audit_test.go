package bundle

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestReadingPlanMutationInvalidatesConfirmation(t *testing.T) {
	dir := writeReadingPlanBook(t)
	confirm := func(scope string) ReadingPlan {
		t.Helper()
		plan, err := ConfigureReadingPlan(dir, ReadingPlanOptions{Confirm: true, Scope: scope, ConfirmedNote: "reviewed"})
		if err != nil {
			t.Fatal(err)
		}
		return plan
	}
	if _, err := ConfigureReadingPlan(dir, ReadingPlanOptions{Init: true}); err != nil {
		t.Fatal(err)
	}
	if plan := confirm("initial"); !plan.ConfirmedByUser {
		t.Fatal("initial plan was not confirmed")
	}

	plan, err := ConfigureReadingPlan(dir, ReadingPlanOptions{Init: true})
	if err != nil {
		t.Fatal(err)
	}
	if plan.ConfirmedByUser || plan.ConfirmedNote != "" {
		t.Fatalf("--init retained stale confirmation: %#v", plan)
	}
	confirm("after init")
	plan, err = ConfigureReadingPlan(dir, ReadingPlanOptions{Assignments: map[string][]string{TierFlagship: {"lead"}}})
	if err != nil {
		t.Fatal(err)
	}
	if plan.ConfirmedByUser || plan.ConfirmedNote != "" || plan.Chapters["lead"].Tier != TierFlagship {
		t.Fatalf("tier mutation retained stale confirmation: %#v", plan)
	}
	confirm("after tier")
	plan, err = ConfigureReadingPlan(dir, ReadingPlanOptions{Scope: "changed scope"})
	if err != nil {
		t.Fatal(err)
	}
	if plan.ConfirmedByUser || plan.ConfirmedNote != "" {
		t.Fatalf("scope mutation retained stale confirmation: %#v", plan)
	}
	plan, err = ConfigureReadingPlan(dir, ReadingPlanOptions{Scope: "reviewed changed scope", Confirm: true, ConfirmedNote: "new review"})
	if err != nil {
		t.Fatal(err)
	}
	if !plan.ConfirmedByUser || plan.ConfirmedNote != "new review" {
		t.Fatalf("same-command explicit confirmation was not honored: %#v", plan)
	}
}

func TestConfirmedReadingPlanRequiresExactBookCoverage(t *testing.T) {
	chapters := []ReadingPlanBookChapter{
		{Index: 1, StableID: "one", Slug: "one", Title: "One"},
		{Index: 2, StableID: "two", Slug: "two", Title: "Two"},
		{Index: 3, StableID: "three", Slug: "three", Title: "Three"},
	}
	base := ReadingPlan{SchemaVersion: ReadingPlanSchemaVersion, Scope: "all", ConfirmedByUser: true}
	tests := []struct {
		name     string
		chapters map[string]ReadingPlanChapter
	}{
		{name: "empty", chapters: map[string]ReadingPlanChapter{}},
		{name: "foreign", chapters: map[string]ReadingPlanChapter{"another-book": {Tier: TierStandard}}},
		{name: "missing current chapter", chapters: map[string]ReadingPlanChapter{
			"one": {Tier: TierStandard}, "two": {Tier: TierStandard},
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			plan := base
			plan.Chapters = tc.chapters
			if err := ValidateReadingPlanForBook(plan, chapters); !errors.Is(err, ErrInvalidReadingPlan) {
				t.Fatalf("invalid confirmed coverage error = %v", err)
			}
		})
	}
	base.Chapters = map[string]ReadingPlanChapter{
		"one": {Tier: TierStandard}, "two": {Tier: TierExclude}, "three": {Tier: TierReadOnly},
	}
	if err := ValidateReadingPlanForBook(base, chapters); err != nil {
		t.Fatalf("complete confirmed coverage rejected: %v", err)
	}
}

func TestReadingPlanConcurrentUpdatesDoNotLostEdits(t *testing.T) {
	dir := t.TempDir()
	book := planBookManifest{Chapters: make([]ReadingPlanBookChapter, 8)}
	for i := range book.Chapters {
		id := fmt.Sprintf("c%d", i+1)
		book.Chapters[i] = ReadingPlanBookChapter{Index: i + 1, StableID: id, Slug: id, Title: id, Role: "article"}
	}
	raw, err := json.Marshal(book)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "book.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ConfigureReadingPlan(dir, ReadingPlanOptions{Init: true}); err != nil {
		t.Fatal(err)
	}

	start := make(chan struct{})
	errs := make(chan error, len(book.Chapters))
	var wg sync.WaitGroup
	for _, chapter := range book.Chapters {
		chapter := chapter
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := ConfigureReadingPlan(dir, ReadingPlanOptions{Assignments: map[string][]string{TierFlagship: {chapter.StableID}}})
			errs <- err
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent plan update: %v", err)
		}
	}
	plan, err := ConfigureReadingPlan(dir, ReadingPlanOptions{Show: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, chapter := range book.Chapters {
		if got := plan.Chapters[chapter.StableID].Tier; got != TierFlagship {
			t.Errorf("%s tier = %q, want flagship; all updates must survive", chapter.StableID, got)
		}
	}
}

func TestReadingPlanRejectsSymlinkMetadataRoot(t *testing.T) {
	dir := writeReadingPlanBook(t)
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(dir, ".deepread")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := ConfigureReadingPlan(dir, ReadingPlanOptions{Init: true}); !errors.Is(err, ErrInvalidReadingPlan) {
		t.Fatalf("symlinked .deepread error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(outside, "reading-plan.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("plan escaped rooted metadata directory: %v", err)
	}
}
