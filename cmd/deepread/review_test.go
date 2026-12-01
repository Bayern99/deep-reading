package main

// CLI-level coverage for the Reviewed Reading Record command group: legacy
// bundles keep working, and the reviewed-record path fails with a stable exit
// code and a structured code an Agent can branch on.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"deepread/internal/bundle"
	"deepread/internal/review"
	"deepread/internal/testkit"
)

func buildCLIReviewFixture(t *testing.T) *testkit.ReviewedFixture {
	t.Helper()
	prose := []testkit.ReviewProse{
		{Kind: "h1", EN: "Synthetic Funding Brief", ZH: "合成资金简报"},
		{Kind: "h2", EN: "The amount", ZH: "金额"},
		{Kind: "p", EN: "Most of the new funding is mandatory dues rather than voluntary grants.", ZH: "新增资金大多来自强制会费，而不是自愿捐款。"},
	}
	fixture, err := testkit.BuildReviewedChapter(t.TempDir(), "Synthetic Funding Brief", prose, nil, func(ctx testkit.ReviewContext) (review.Record, error) {
		block, err := ctx.Block("Most of the new funding is mandatory dues rather than voluntary grants.")
		if err != nil {
			return review.Record{}, err
		}
		record := review.Record{
			SchemaVersion: review.SchemaVersion,
			ChapterID:     "chapter",
			Langs:         []string{"zh-CN", "en"},
			Evidence: []review.Evidence{
				{ID: "e-claim", ChapterID: "chapter", BlockID: block.ID, SourceHash: block.SourceHash, Excerpt: block.Text},
			},
			Claims: []review.Claim{
				{ID: "c-funding", Kind: review.KindReported, Evidence: []string{"e-claim"},
					Meaning: review.Meaning{Subject: "新增资金构成"}, Requires: []string{"q-funding"}},
				{ID: "q-funding", Kind: review.KindAttributed, Evidence: []string{"e-claim"},
					Meaning: review.Meaning{Subject: "信息有限的限定"}},
			},
			Path: []review.PathItem{
				{ID: "p1", Kind: review.PathClaim, Heading: "The amount", ClaimIDs: []string{"c-funding"}},
				{ID: "p2", Kind: review.PathClaim, ClaimIDs: []string{"q-funding"}},
			},
			Expressions: []review.Expression{
				{ID: "claim:c-funding", Langs: map[string]review.ExpressionText{
					"zh-CN": {Text: "新增资金大多来自强制会费。"}, "en": {Text: "Most of the new funding is mandatory dues."},
				}},
				{ID: "claim:q-funding", Langs: map[string]review.ExpressionText{
					"zh-CN": {Text: "该比例建立在有限的公开信息之上。"}, "en": {Text: "The ratio rests on limited public information."},
				}},
				{ID: "title:chapter", Langs: map[string]review.ExpressionText{
					"zh-CN": {Text: "合成资金简报"}, "en": {Text: "Synthetic Funding Brief"},
				}},
			},
		}
		return review.Sign(record, "synthetic-reviewer", review.VerdictApproved, "approved", "2026-12-01T00:00:00Z"), nil
	})
	if err != nil {
		t.Fatalf("build CLI review fixture: %v", err)
	}
	return fixture
}

func TestCLIReviewCompileValidateStatus(t *testing.T) {
	fixture := buildCLIReviewFixture(t)

	statusRaw := mustRun(t, "", "review", "status", fixture.DocPath)
	status := decode[reviewStatusReport](t, statusRaw)
	if !status.Present || status.Report == nil || status.Report.Status != review.StatusFresh {
		t.Fatalf("unexpected review status: %s", statusRaw)
	}

	compileRaw := mustRun(t, "", "review", "compile", fixture.DocPath, "--lang", "zh-CN")
	compiled := decode[review.CommitResult](t, compileRaw)
	if compiled.Citations == 0 || compiled.Module != review.DefaultModule || compiled.Status != review.StatusFresh {
		t.Fatalf("unexpected review compile result: %s", compileRaw)
	}
	viewRaw := readFile(t, bundle.ViewPath(fixture.DocPath))
	if !strings.Contains(viewRaw, `"catalogId": "markgogo.dev:genui/v3"`) {
		t.Fatalf("compiled sidecar is not a v3 document:\n%s", viewRaw)
	}
	citationsRaw := readFile(t, bundle.CitationsPath(fixture.DocPath))
	if !strings.Contains(citationsRaw, compiled.Module) {
		t.Fatalf("compiled citation map does not name the module:\n%s", citationsRaw)
	}

	validateRaw := mustRun(t, "", "review", "validate", fixture.DocPath, "--require-approved")
	validated := decode[reviewStatusReport](t, validateRaw)
	if !validated.Present || validated.Report.Status != review.StatusFresh {
		t.Fatalf("unexpected review validate result: %s", validateRaw)
	}

	// A record that no longer matches its prose cannot be compiled formally.
	docBytes := readFile(t, fixture.DocPath)
	if err := os.WriteFile(fixture.DocPath, []byte(strings.Replace(docBytes, "voluntary grants", "voluntary gifts", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	_, stderr, code := runCLI(t, "", "review", "compile", fixture.DocPath, "--lang", "zh-CN")
	if code != 3 {
		t.Fatalf("stale evidence compile exited %d, want 3\n%s", code, stderr)
	}
	if !strings.Contains(stderr, "EVIDENCE_SOURCE_MISMATCH") {
		t.Fatalf("compile rejection lost its structured code:\n%s", stderr)
	}
}

func TestCLIReviewLegacyBundleWithoutRecord(t *testing.T) {
	dir := t.TempDir()
	docPath := filepath.Join(dir, "legacy.md")
	if err := os.WriteFile(docPath, []byte("# Synthetic Legacy\n\n## Section\n\nLegacy prose.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// A legacy bundle without a record reports absence and stays a clean no-op.
	statusRaw := mustRun(t, "", "review", "status", docPath)
	status := decode[reviewStatusReport](t, statusRaw)
	if status.Present || status.Missing == "" {
		t.Fatalf("legacy bundle status = %s", statusRaw)
	}
	_, stderr, code := runCLI(t, "", "review", "compile", docPath)
	if code != 3 || !strings.Contains(stderr, "REVIEW_RECORD_NOT_FOUND") {
		t.Fatalf("compiling a legacy bundle exited %d\n%s", code, stderr)
	}
	_, stderr, code = runCLI(t, "", "review", "validate", docPath, "--require-approved")
	if code != 3 || !strings.Contains(stderr, "REVIEW_RECORD_NOT_FOUND") {
		t.Fatalf("strict validate of a legacy bundle exited %d\n%s", code, stderr)
	}
	// The existing 12 commands are untouched.
	if _, errOut, code := runCLI(t, "", "help"); code != 0 {
		t.Fatalf("help exited %d: %s", code, errOut)
	}
}

// TestCLIReviewRequiresEveryDeclaredTargetLanguage pins EXPRESSION_LANG_MISSING:
// deleting one language variant may never silently ship English prose inside a
// formal Chinese delivery.
func TestCLIReviewRequiresEveryDeclaredTargetLanguage(t *testing.T) {
	fixture := buildCLIReviewFixture(t)
	record, found, err := review.Load(fixture.DocPath)
	if err != nil || !found {
		t.Fatalf("load record: %v %v", err, found)
	}
	for index := range record.Expressions {
		if record.Expressions[index].ID == "claim:q-funding" {
			delete(record.Expressions[index].Langs, "zh-CN")
		}
	}
	if err := review.Save(fixture.DocPath, record); err != nil {
		t.Fatal(err)
	}

	for _, args := range [][]string{
		{"review", "validate", fixture.DocPath, "--lang", "zh-CN", "--require-approved"},
		{"review", "compile", fixture.DocPath, "--lang", "zh-CN", "--require-approved"},
		{"export", fixture.DocPath, "-o", filepath.Join(t.TempDir(), "lang.html"), "--mode", "translated", "--lang", "zh-CN"},
	} {
		_, stderr, code := runCLI(t, "", args...)
		if code != 3 {
			t.Fatalf("%v exited %d, want 3 (stderr: %s)", args, code, stderr)
		}
		body := decode[errorEnvelope](t, stderr)
		if body.Error.Code != "EXPRESSION_LANG_MISSING" {
			t.Fatalf("%v code = %q, want EXPRESSION_LANG_MISSING (stderr: %s)", args, body.Error.Code, stderr)
		}
		if !strings.Contains(body.Error.Message, "claim:q-funding") || !strings.Contains(body.Error.Message, "zh-CN") {
			t.Fatalf("%v diagnostic does not name the expression and language: %s", args, stderr)
		}
	}

	// An ad-hoc language the record does not declare is not a formal target, so
	// the documented fallback chain still applies.
	adHoc := buildCLIReviewFixture(t)
	adHocRecord, _, err := review.Load(adHoc.DocPath)
	if err != nil {
		t.Fatal(err)
	}
	for index := range adHocRecord.Expressions {
		if adHocRecord.Expressions[index].ID == "claim:q-funding" {
			delete(adHocRecord.Expressions[index].Langs, "zh-CN")
		}
	}
	if err := review.Save(adHoc.DocPath, adHocRecord); err != nil {
		t.Fatal(err)
	}
	if _, stderr, code := runCLI(t, "", "review", "compile", adHoc.DocPath, "--lang", "ja"); code != 0 {
		t.Fatalf("ad-hoc language compile exited %d: %s", code, stderr)
	}
}

// TestCLIReviewedFigureCannotDriftInTheWording pins EXPRESSION_VALUE_MISMATCH:
// retyping a reviewed percentage by hand is rejected even when the structured
// value stays correct.
func TestCLIReviewedFigureCannotDriftInTheWording(t *testing.T) {
	fixture := buildCLIReviewFixture(t)
	record, found, err := review.Load(fixture.DocPath)
	if err != nil || !found {
		t.Fatalf("load record: %v %v", err, found)
	}
	rewrite := func(zh string) {
		for index := range record.Claims {
			if record.Claims[index].ID == "c-funding" {
				record.Claims[index].Meaning.Unit = "%"
				record.Claims[index].Meaning.Value = &review.Number{Amount: "47", Unit: "%"}
			}
		}
		for index := range record.Expressions {
			if record.Expressions[index].ID == "claim:c-funding" {
				record.Expressions[index].Langs["zh-CN"] = review.ExpressionText{Text: zh}
			}
		}
		signed := review.Sign(record, "synthetic-reviewer", review.VerdictApproved, "approved figure", "2026-12-02T00:00:00Z")
		if err := review.Save(fixture.DocPath, signed); err != nil {
			t.Fatal(err)
		}
		record = signed
	}

	rewrite("新增资金中约 46% 来自强制会费。")
	_, stderr, code := runCLI(t, "", "review", "validate", fixture.DocPath, "--lang", "zh-CN", "--require-approved")
	if code != 3 {
		t.Fatalf("drifting figure exited %d, want 3 (stderr: %s)", code, stderr)
	}
	if body := decode[errorEnvelope](t, stderr); body.Error.Code != "EXPRESSION_VALUE_MISMATCH" {
		t.Fatalf("drifting figure code = %q, want EXPRESSION_VALUE_MISMATCH", body.Error.Code)
	}

	rewrite("新增资金中约 47% 来自强制会费。")
	mustRun(t, "", "review", "validate", fixture.DocPath, "--lang", "zh-CN", "--require-approved")

	// The slot form keeps the wording synchronized with the structured value.
	for index := range record.Expressions {
		if record.Expressions[index].ID == "claim:c-funding" {
			record.Expressions[index].Langs["zh-CN"] = review.ExpressionText{Template: "新增资金中约 {{value:c-funding}} 来自强制会费。"}
		}
	}
	signed := review.Sign(record, "synthetic-reviewer", review.VerdictApproved, "slot figure", "2026-12-03T00:00:00Z")
	if err := review.Save(fixture.DocPath, signed); err != nil {
		t.Fatal(err)
	}
	mustRun(t, "", "review", "validate", fixture.DocPath, "--lang", "zh-CN", "--require-approved")
}
