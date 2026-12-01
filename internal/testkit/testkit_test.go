package testkit

import (
	"strings"
	"testing"

	"deepread/internal/bundle"
)

func TestTextWidthIsConservativeAndDetectsOverflow(t *testing.T) {
	const label = "Estimated cumulative sediment retention by basin (provisional)"
	if TextWidthEM(label) <= TextWidthEM("Estimated") {
		t.Fatalf("longer text must be wider: %f <= %f", TextWidthEM(label), TextWidthEM("Estimated"))
	}
	if cjk, latin := TextWidthEM("河流"), TextWidthEM("ab"); cjk <= latin {
		t.Fatalf("full-width CJK must be wider than two Latin glyphs: %f <= %f", cjk, latin)
	}
	if TextFitsViewBox(label, 4, 14, 220) {
		t.Fatalf("fixture label must not fit a 220px viewBox at 14px")
	}
	if !TextFitsViewBox("OK", 4, 14, 220) {
		t.Fatalf("short label must fit a 220px viewBox at 14px")
	}
}

func TestRegistryReportCounters(t *testing.T) {
	cases := []Counterexample{
		{ID: "CX-1", Issue: "#21", Class: "class", Trigger: "t", Expected: "e", Run: func() (Outcome, error) {
			return Outcome{Reproduced: true, Detail: "baseline"}, nil
		}},
		{ID: "CX-2", Issue: "#22", Class: "class", Trigger: "t", Expected: "e", Run: func() (Outcome, error) {
			return Outcome{Passing: true}, nil
		}},
		{ID: "CX-3", Issue: "#23", Class: "class", Trigger: "t", Expected: "e", Run: func() (Outcome, error) {
			return Outcome{}, nil
		}},
	}
	if problems := ValidateRegistry(cases); len(problems) > 0 {
		t.Fatalf("unexpected metadata problems: %v", problems)
	}
	report := Run(cases)
	if report.Confirmed() != 3 || report.Reproduced() != 1 || report.Passing() != 1 || report.Pending() != 1 || report.Errors() != 0 {
		t.Fatalf("unexpected counters: %s", report.Summary())
	}
	if !strings.Contains(report.String(), "confirmed=3 reproduced=1 passing=1 pending=1 errors=0") {
		t.Fatalf("summary line missing:\n%s", report.String())
	}
	if problems := ValidateRegistry([]Counterexample{{ID: "CX-1", Run: cases[0].Run}, {ID: "CX-1", Run: cases[0].Run}}); len(problems) < 2 {
		t.Fatalf("duplicate/incomplete registry should report problems, got %v", problems)
	}
}

func TestBuildBookProducesOriginalSyntheticMultiChapterFixture(t *testing.T) {
	fixture, err := BuildBook(t.TempDir())
	if err != nil {
		t.Fatalf("BuildBook: %v", err)
	}
	if len(fixture.Chapters) != 7 {
		t.Fatalf("chapter count = %d, want 7", len(fixture.Chapters))
	}
	roles := map[string]string{}
	for _, chapter := range fixture.Chapters {
		roles[chapter.Slug] = chapter.Role
	}
	for slug, want := range map[string]string{
		"cover": RoleCover, "promo": RolePromo, "section-field-notes": RoleSectionDivider,
		"quiet-rivers": RoleArticle, "markets": RoleIndicatorTable,
		"generated-headings": RoleArticle, "farewell": RoleArticle,
	} {
		if roles[slug] != want {
			t.Errorf("chapter %s role = %q, want %q", slug, roles[slug], want)
		}
	}
	for _, chapter := range fixture.Chapters {
		snapshot, err := bundle.LoadDocSnapshot(chapter.DocPath, "zh-CN")
		if err != nil {
			t.Fatalf("load snapshot %s: %v", chapter.Slug, err)
		}
		status := snapshot.TranslationStatus
		if status == nil || status.CoveragePct != 100 || status.StaleBlocks != 0 || status.TranslatedBlocks == 0 {
			t.Fatalf("chapter %s translation status = %+v, want 100%% coverage and no stale blocks", chapter.Slug, status)
		}
		if snapshot.Manifest.Profile != bundle.ProfileCanvas {
			t.Fatalf("chapter %s profile = %q", chapter.Slug, snapshot.Manifest.Profile)
		}
	}
	if _, err := fixture.BlockID("quiet-rivers", "In July 2026 it published a five-year plan that runs to 2030."); err != nil {
		t.Fatalf("BlockID: %v", err)
	}
	if _, err := fixture.Chapter("missing"); err == nil {
		t.Fatalf("unknown chapter must be an error")
	}
}
