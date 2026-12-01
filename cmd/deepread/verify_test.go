package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"deepread/internal/bundle"
	"deepread/internal/export"
	"deepread/internal/testkit"
)

// cliVerifyFixture writes an isolated synthetic chapter whose table compares
// real subjects, so a formal export succeeds.
func cliVerifyFixture(t *testing.T, title string) *testkit.Fixture {
	t.Helper()
	fixture, err := testkit.BuildMiniBook(t.TempDir(), title, []testkit.ChapterSpec{{
		Index: 1, Slug: "comparable", Title: "Comparable", Role: testkit.RoleArticle,
		Head: `head = Col([Title("可比对照", "xl"), Text("合成夹具：按主体命名的对照表。", "sm")])`,
		Blocks: []testkit.Block{
			{Kind: "h1", EN: "Comparable", ZH: "可比对照"},
			{Kind: "h2", EN: "Basins", ZH: "流域"},
			{Kind: "p", EN: "Two basins compared on the same dimensions.", ZH: "两条流域在同一组维度上对比。"},
		},
		Modules: []testkit.Module{{
			Name: "t1", Heading: "Basins",
			Children: `Title("01 流域对照", "md"), Table(["水域", "记录条数", "观察期"], [["甲河", "120", "2019-2026"], ["乙河", "90", "2019-2026"]])`,
		}},
	}})
	if err != nil {
		t.Fatalf("build CLI verify fixture: %v", err)
	}
	return fixture
}

func cliBannedFixture(t *testing.T) *testkit.Fixture {
	t.Helper()
	fixture, err := testkit.BuildMiniBook(t.TempDir(), "Banned Tables", []testkit.ChapterSpec{{
		Index: 1, Slug: "banned", Title: "Banned", Role: testkit.RoleArticle, Lax: true,
		Head: `head = Col([Title("禁用的键值表", "xl"), Text("合成夹具：被禁用的两列键值表。", "sm")])`,
		Blocks: []testkit.Block{
			{Kind: "h1", EN: "Banned", ZH: "禁用的键值表"},
			{Kind: "h2", EN: "Tables", ZH: "表格"},
			{Kind: "p", EN: "A banned table is the only visual in this chapter.", ZH: "被禁用的表是本章唯一的视觉元素。"},
		},
		Modules: []testkit.Module{
			{Name: "t1", Heading: "Tables", Children: `Title("01 指标表", "md"), Table(["指标", "数值"], [["年度降水", "820 毫米"]])`},
			{Name: "t2", Heading: "Tables", Children: `Title("02 键值表", "md"), Table(["key", "value"], [["alpha", "one"]])`},
		},
	}})
	if err != nil {
		t.Fatalf("build banned CLI fixture: %v", err)
	}
	return fixture
}

func TestCLIExportRunsReleaseGateAndVerifyReopensIt(t *testing.T) {
	fixture := cliVerifyFixture(t, "Comparable")
	outPath := filepath.Join(t.TempDir(), "delivery.html")
	stdout := mustRun(t, "", "export", "--book", fixture.BookDir, "-o", outPath, "--mode", "translated", "--lang", "zh-CN")
	result := decode[export.ExportResult](t, stdout)
	if !result.Verified || len(result.Checks) == 0 || result.ProvenancePath != export.ProvenancePath(outPath) {
		t.Fatalf("export did not report the release gate: %#v", result)
	}
	if _, err := os.Stat(result.ProvenancePath); err != nil {
		t.Fatalf("run provenance missing: %v", err)
	}
	provenance := decode[export.RunProvenance](t, readFile(t, result.ProvenancePath))
	if provenance.CompatMode != "strict" || provenance.ValidationScope.Mode != "strict" || provenance.HTMLSHA256 == "" {
		t.Fatalf("strict scope not recorded: %#v", provenance.ValidationScope)
	}

	report := decode[export.VerifyReport](t, mustRun(t, "", "verify", outPath, "--json"))
	if !report.OK || report.Provenance != "verified" || report.CompatMode != "strict" || report.ChapterCount != 1 {
		t.Fatalf("unexpected verify report: %#v", report)
	}
	if next := mustRun(t, "", "verify", outPath, "--book", fixture.BookDir); !strings.Contains(next, `"ok": true`) {
		t.Fatalf("verify --book did not pass: %s", next)
	}

	// Re-opening the original document context re-checks the input fingerprint.
	if next := mustRun(t, "", "verify", outPath, "--provenance", export.ProvenancePath(outPath)); !strings.Contains(next, `"ok": true`) {
		t.Fatalf("verify --provenance did not pass: %s", next)
	}
}

func TestCLIVerifyRejectsTamperedDelivery(t *testing.T) {
	fixture := cliVerifyFixture(t, "Comparable")
	outPath := filepath.Join(t.TempDir(), "delivery.html")
	mustRun(t, "", "export", "--book", fixture.BookDir, "-o", outPath, "--mode", "translated", "--lang", "zh-CN")
	raw := readFile(t, outPath)
	raw = strings.Replace(raw, "</main>", `<p id="c01">duplicate</p></main>`, 1)
	if err := os.WriteFile(outPath, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	stdout, stderr, code := runCLI(t, "", "verify", outPath)
	if code != 3 {
		t.Fatalf("verify exit = %d, want 3 (stdout: %s)", code, stdout)
	}
	if stdout != "" {
		t.Fatalf("failing verify wrote to stdout: %q", stdout)
	}
	body := decode[errorEnvelope](t, stderr)
	if body.Error.Code != export.CodeDuplicateDOMID || len(body.Error.Issues) == 0 {
		t.Fatalf("unexpected verify error: %#v", body.Error)
	}
}

func TestCLIExportCompatUpstreamIsExplicit(t *testing.T) {
	fixture := cliBannedFixture(t)
	outPath := filepath.Join(t.TempDir(), "banned.html")
	stdout, stderr, code := runCLI(t, "", "export", "--book", fixture.BookDir, "-o", outPath, "--mode", "translated", "--lang", "zh-CN")
	if code != 3 {
		t.Fatalf("default export exit = %d, want 3 (stdout: %s)", code, stdout)
	}
	if _, err := os.Stat(outPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("rejected export wrote %s", outPath)
	}
	body := decode[errorEnvelope](t, stderr)
	if body.Error.Code != export.CodeGenericKVTable || len(body.Error.Issues) != 2 {
		t.Fatalf("banned tables not reported per module: %#v", body.Error)
	}

	mustRun(t, "", "export", "--book", fixture.BookDir, "-o", outPath, "--mode", "translated", "--lang", "zh-CN", "--compat-upstream")
	provenance := decode[export.RunProvenance](t, readFile(t, export.ProvenancePath(outPath)))
	if provenance.CompatMode != "upstream" || !provenance.ExportOptions.CompatUpstream {
		t.Fatalf("--compat-upstream was not recorded: %#v", provenance)
	}
	if len(provenance.ValidationScope.RelaxedChecks) == 0 {
		t.Fatalf("relaxed verification scope missing: %#v", provenance.ValidationScope)
	}
	report := decode[export.VerifyReport](t, mustRun(t, "", "verify", outPath))
	if !report.OK || report.CompatMode != "upstream" {
		t.Fatalf("compat delivery did not verify in scope: %#v", report)
	}
}

func TestCLIVerifyExitCodes(t *testing.T) {
	stdout, stderr, code := runCLI(t, "", "verify")
	if code != 2 || stdout != "" {
		t.Fatalf("missing target exit = %d, want 2 (stderr: %s)", code, stderr)
	}
	if body := decode[errorEnvelope](t, stderr); body.Error.Code != "INVALID_ARGS" {
		t.Fatalf("missing target code = %q", body.Error.Code)
	}
	missing := filepath.Join(t.TempDir(), "absent.html")
	_, stderr, code = runCLI(t, "", "verify", missing)
	if code != 4 {
		t.Fatalf("missing delivery exit = %d, want 4 (stderr: %s)", code, stderr)
	}
	if body := decode[errorEnvelope](t, stderr); body.Error.Code != "NOT_FOUND" {
		t.Fatalf("missing delivery code = %q", body.Error.Code)
	}
}

func TestRunProvenanceJSONIsStableAndSchemaVersioned(t *testing.T) {
	fixture := cliVerifyFixture(t, "Comparable")
	outPath := filepath.Join(t.TempDir(), "delivery.html")
	first := mustRun(t, "", "export", "--book", fixture.BookDir, "-o", outPath, "--mode", "translated", "--lang", "zh-CN")
	var result export.ExportResult
	if err := json.Unmarshal([]byte(first), &result); err != nil {
		t.Fatalf("decode export result: %v", err)
	}
	provenance := decode[export.RunProvenance](t, readFile(t, export.ProvenancePath(outPath)))
	if provenance.SchemaVersion != export.ProvenanceSchemaVersion || provenance.BinaryVersion == "" {
		t.Fatalf("provenance schema/binary not recorded: %#v", provenance)
	}
	if provenance.ReadingPlanSummary.ExportedChapters != 1 || provenance.Chapters[0].Tier != bundle.TierStandard {
		t.Fatalf("provenance chapter routing not recorded: %#v", provenance)
	}
	if provenance.ExportOptions.Mode != bundle.ReadModeTranslated || provenance.ExportOptions.Lang != "zh-CN" {
		t.Fatalf("provenance export options not recorded: %#v", provenance.ExportOptions)
	}
}

func TestCLIVerifyDocContext(t *testing.T) {
	fixture := cliVerifyFixture(t, "Comparable")
	docPath := fixture.Chapters[0].DocPath
	outPath := filepath.Join(t.TempDir(), "single.html")
	mustRun(t, "", "export", docPath, "-o", outPath, "--mode", "translated", "--lang", "zh-CN")
	report := decode[export.VerifyReport](t, mustRun(t, "", "verify", outPath, "--doc", docPath))
	if !report.OK || report.Provenance != "verified" {
		t.Fatalf("verify --doc did not pass: %#v", report)
	}
	// A changed source bundle no longer matches the recorded input fingerprint.
	raw := readFile(t, docPath)
	if err := os.WriteFile(docPath, []byte(raw+"\nAn appended synthetic paragraph.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, stderr, code := runCLI(t, "", "verify", outPath, "--doc", docPath)
	if code != 3 {
		t.Fatalf("changed bundle exit = %d, want 3 (stderr: %s)", code, stderr)
	}
	if body := decode[errorEnvelope](t, stderr); body.Error.Code != export.CodeProvenanceMismatch {
		t.Fatalf("changed bundle code = %q, want %q", body.Error.Code, export.CodeProvenanceMismatch)
	}
}

// TestCLIVerifyAcceptsRepeatableDocFlags pins the multi-document verify form:
// `verify multi.html --doc a.md --doc b.md` proves both documents belong to the
// delivery, and a repeated flag never collapses onto the last value.
func TestCLIVerifyAcceptsRepeatableDocFlags(t *testing.T) {
	fixture, err := testkit.BuildMiniBook(t.TempDir(), "Two Chapters", []testkit.ChapterSpec{
		{
			Index: 1, Slug: "quiet-rivers", Title: "The Ledger of Quiet Rivers", Role: testkit.RoleArticle,
			Blocks: []testkit.Block{
				{Kind: "h1", EN: "The Ledger of Quiet Rivers", ZH: "静河账簿"},
				{Kind: "h2", EN: "Ledger", ZH: "账簿"},
				{Kind: "p", EN: "The archivist catalogued a synthetic river ledger for five years.", ZH: "这位档案管理员用了五年整理一份合成的河流账簿。"},
			},
		},
		{
			Index: 2, Slug: "reviewed-funding", Title: "Reviewed Funding", Role: testkit.RoleArticle,
			Blocks: []testkit.Block{
				{Kind: "h1", EN: "Reviewed Funding", ZH: "受审阅的资金"},
				{Kind: "h2", EN: "Amounts", ZH: "金额"},
				{Kind: "p", EN: "The synthetic pledge total stayed flat across the reviewed period.", ZH: "在受审阅期间，合成承诺总额保持不变。"},
			},
		},
	})
	if err != nil {
		t.Fatalf("build multi-doc fixture: %v", err)
	}
	first, err := fixture.Chapter("quiet-rivers")
	if err != nil {
		t.Fatal(err)
	}
	second, err := fixture.Chapter("reviewed-funding")
	if err != nil {
		t.Fatal(err)
	}
	outPath := filepath.Join(t.TempDir(), "multi.html")
	mustRun(t, "", "export", first.DocPath, second.DocPath, "-o", outPath, "--mode", "translated", "--lang", "zh-CN")
	report := decode[export.VerifyReport](t, mustRun(t, "", "verify", outPath, "--doc", first.DocPath, "--doc", second.DocPath))
	if !report.OK || report.ChapterCount != 2 || report.Provenance != "verified" {
		t.Fatalf("repeatable --doc verify did not pass: %#v", report)
	}
	// Dropping the run provenance keeps the delivery verifiable per document.
	if err := os.Remove(export.ProvenancePath(outPath)); err != nil {
		t.Fatal(err)
	}
	standalone := decode[export.VerifyReport](t, mustRun(t, "", "verify", outPath, "--doc", second.DocPath))
	if !standalone.OK || standalone.Provenance != "absent" {
		t.Fatalf("single --doc without provenance did not pass: %#v", standalone)
	}
}
