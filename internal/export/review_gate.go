package export

// Per-chapter Reviewed Reading Record wiring (ADR 0008 §4, §8, §9).
//
// A chapter that carries .deepread/review-record.json is a reviewed chapter: its
// v3 sidecar must be the compiled fallback of that one record, and every formal
// delivery re-validates the record (evidence hashes, requires[] on the default
// path, recomputed calculations, comparability, media accounting, review
// freshness) before publishing. A chapter without a record stays a legacy
// bundle and keeps working unchanged.

import (
	"fmt"
	"path/filepath"
	"strings"

	"deepread/internal/bundle"
	"deepread/internal/review"
	"deepread/internal/view"
)

// reviewGate pins one reviewed chapter to its record for the delivery gate.
type reviewGate struct {
	Record   review.Record
	Report   *review.Report
	Compiled *review.Compiled
	Lang     string
}

// loadReviewGate validates the chapter's record, compiles it, and proves the
// on-disk v3 sidecar is that compiled output in one of the record's languages.
func loadReviewGate(docPath string, snap bundle.DocSnapshot, lang string, requireApproved bool, presentationSurface string) (*reviewGate, error) {
	record, found, err := review.Load(docPath)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, nil
	}
	blocks := bundle.ExtractBlocks(snap.DocBytes, snap.Manifest)
	input := review.Input{
		DocBytes:   snap.DocBytes,
		Manifest:   snap.Manifest,
		Blocks:     blocks,
		ChapterDir: filepath.Dir(docPath),
	}
	compiled, err := review.Compile(record, input, review.CompileOptions{
		Lang: lang, RequireApproved: requireApproved, PresentationSurface: presentationSurface,
	})
	if err != nil {
		return nil, err
	}
	if snap.ViewExists {
		if err := assertSidecarMatchesRecord(docPath, snap, record, input, compiled, presentationSurface); err != nil {
			return nil, err
		}
	}
	return &reviewGate{Record: record, Report: compiled.Report, Compiled: compiled, Lang: compiled.Lang}, nil
}

// assertSidecarMatchesRecord rejects a delivery whose sidecar is not the
// compiled fallback of the reviewed record, so one SSOT can never drift into two.
func assertSidecarMatchesRecord(docPath string, snap bundle.DocSnapshot, record review.Record, input review.Input, compiled *review.Compiled, presentationSurface string) error {
	parsed, err := view.ReadView(snap.ViewBytes)
	if err != nil {
		return fmt.Errorf("read GenUI view: %w", err)
	}
	if missing := compiledModuleMismatch(parsed.Statements, compiled); missing != "" {
		return &VerificationError{
			Code:    CodeStaleReviewRecord,
			Message: fmt.Sprintf("chapter %s has a review record but its v3 sidecar has no compiled module %q", filepath.Base(docPath), missing),
			Hint:    "Run `deepread review compile <doc.md>` so the v3 fallback is compiled from the reviewed record.",
		}
	}
	candidates := record.DeclaredLangs()
	if len(candidates) == 0 {
		candidates = []string{compiled.Lang}
	}
	for _, candidate := range candidates {
		attempt, err := review.Compile(record, input, review.CompileOptions{Lang: candidate, PresentationSurface: presentationSurface})
		if err != nil {
			continue
		}
		if compiledModuleMismatch(parsed.Statements, attempt) == "" {
			return nil
		}
	}
	return &VerificationError{
		Code:    CodeStaleReviewRecord,
		Message: fmt.Sprintf("chapter %s: the v3 sidecar is not the compiled fallback of .deepread/review-record.json", filepath.Base(docPath)),
		Hint:    "Run `deepread review compile <doc.md>` (or re-review and recompile) so the v3 sidecar, citations, and reader come from one record.",
	}
}

// compiledModuleMismatch returns the first compiled module the sidecar does not
// carry verbatim, or "" when every module matches. A chapter with Studio layout
// containers compiles one module per container cell, so every one of them must
// be present, not just the primary module.
func compiledModuleMismatch(statements []string, compiled *review.Compiled) string {
	modules := compiled.Modules
	if len(modules) == 0 && compiled.Module != "" {
		modules = []string{compiled.Module}
	}
	for _, name := range modules {
		if normalizeViewStatement(findViewStatement(statements, name)) == "" {
			return name
		}
	}
	return ""
}

func findViewStatement(statements []string, name string) string {
	for _, statement := range statements {
		key := statement
		if index := strings.IndexByte(statement, '='); index >= 0 {
			key = statement[:index]
		}
		if strings.TrimSpace(key) == name {
			return statement
		}
	}
	return ""
}

func normalizeViewStatement(statement string) string {
	return strings.Join(strings.Fields(statement), " ")
}

// reviewBindingForChapter describes the visible text one reviewed chapter must
// show on its default reading path.
func reviewBindingForChapter(chapter *exportChapter) (ReviewBinding, bool) {
	if chapter.review == nil {
		return ReviewBinding{}, false
	}
	keys := make([]string, 0, 4)
	for _, key := range []string{chapter.prefix, chapter.slug, chapter.stableID, chapter.review.Record.ChapterID} {
		if strings.TrimSpace(key) != "" {
			keys = append(keys, key)
		}
	}
	record := chapter.review.Record
	languages := map[string]review.VisibleExpectations{}
	candidates := record.DeclaredLangs()
	if len(candidates) == 0 {
		candidates = []string{chapter.review.Lang}
	}
	for _, lang := range candidates {
		languages[lang] = review.Expectations(record, lang, bundle.ExtractBlocks(chapter.snap.DocBytes, chapter.snap.Manifest), chapter.review.Report.Computed)
	}
	return ReviewBinding{
		Keys:               keys,
		Status:             chapter.review.Report.Status,
		DefaultLang:        chapter.review.Lang,
		SemanticDigest:     chapter.review.Report.SemanticDigest,
		PresentationDigest: chapter.review.Report.PresentationDigest,
		Languages:          languages,
	}, true
}

// reviewBindingsForScope collects the reviewed expectations of one delivery.
func reviewBindingsForScope(chapters []*exportChapter) []ReviewBinding {
	var out []ReviewBinding
	for _, chapter := range chapters {
		if binding, ok := reviewBindingForChapter(chapter); ok {
			out = append(out, binding)
		}
	}
	return out
}
