package bundle

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func writeReadingPlanBook(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	book := `{"title":"Plan test","chapters":[{"index":1,"stableId":"lead","slug":"lead-story","title":"Lead story","role":"article"},{"index":2,"stableId":"brief","slug":"daily-brief","title":"Daily brief","role":"brief"},{"index":3,"stableId":"promo","slug":"promotion","title":"Promotion","role":"promo"}]}`
	if err := os.WriteFile(filepath.Join(dir, "book.json"), []byte(book), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestReadingPlanLifecycleAndStableResolution(t *testing.T) {
	dir := writeReadingPlanBook(t)
	plan, err := ConfigureReadingPlan(dir, ReadingPlanOptions{Init: true})
	if err != nil {
		t.Fatal(err)
	}
	if plan.ConfirmedByUser || plan.Chapters["lead"].Tier != TierStandard || plan.Chapters["brief"].Tier != TierReadOnly || plan.Chapters["promo"].Tier != TierExclude {
		t.Fatalf("proposal = %#v", plan)
	}
	plan, err = ConfigureReadingPlan(dir, ReadingPlanOptions{
		Confirm:       true,
		Scope:         "Business flagship and daily brief",
		ConfirmedNote: "User approved the proposed scope",
		Assignments: map[string][]string{
			TierFlagship: {"1"},
			TierReadOnly: {"daily-brief"},
			TierExclude:  {"promo"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !plan.ConfirmedByUser || plan.ConfirmedNote == "" || plan.Scope != "Business flagship and daily brief" || plan.Chapters["lead"].Tier != TierFlagship {
		t.Fatalf("confirmed plan = %#v", plan)
	}
	if tier, ok := plan.TierFor(0, 1, "lead", "lead-story", "Lead story"); !ok || tier.Tier != TierFlagship {
		t.Fatalf("stable resolution = %#v, %v", tier, ok)
	}
	slugPlan := plan
	slugPlan.Chapters = map[string]ReadingPlanChapter{"lead-story": {Tier: TierFlagship}}
	if tier, ok := slugPlan.TierFor(0, 1, "lead", "lead-story", "Lead story"); !ok || tier.Tier != TierFlagship {
		t.Fatalf("slug key resolution = %#v, %v", tier, ok)
	}
	var persisted ReadingPlan
	data, err := os.ReadFile(ReadingPlanPath(dir))
	if err != nil || json.Unmarshal(data, &persisted) != nil {
		t.Fatalf("persisted plan: %v", err)
	}
	if !persisted.ConfirmedByUser {
		t.Fatal("confirmation was not persisted")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	loaded, found, err := ReadReadingPlanInRoot(root)
	if err != nil || !found || loaded.Chapters["lead"].Tier != TierFlagship {
		t.Fatalf("ReadReadingPlanInRoot = %#v, %v, %v", loaded, found, err)
	}
	if _, err := ConfigureReadingPlan(dir, ReadingPlanOptions{Show: true, Scope: "mutate"}); !errors.Is(err, ErrInvalidReadingPlan) {
		t.Fatalf("read-only show mutation error = %v", err)
	}
}

func TestReadingPlanRejectsUnknownSelectorAndInvalidTier(t *testing.T) {
	dir := writeReadingPlanBook(t)
	if _, err := ConfigureReadingPlan(dir, ReadingPlanOptions{Init: true, Assignments: map[string][]string{TierFlagship: {"missing"}}}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown selector error = %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(ReadingPlanPath(dir)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ReadingPlanPath(dir), []byte(`{"schemaVersion":1,"scope":"x","chapters":{"lead":{"tier":"deep"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ConfigureReadingPlan(dir, ReadingPlanOptions{Show: true}); !errors.Is(err, ErrInvalidReadingPlan) {
		t.Fatalf("invalid tier error = %v", err)
	}
}
