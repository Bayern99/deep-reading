package review

import (
	"os"
	"path/filepath"
	"time"

	"deepread/internal/bundle"
	"deepread/internal/view"
)

// CommitOptions configures `deepread review compile`.
type CommitOptions struct {
	Lang            string
	Model           string
	Request         string
	Now             time.Time
	RequireApproved bool
	WriteCitations  bool
	Module          string
	// PresentationSurface is the chapter design surface (art direction and
	// presentation settings). It only affects the presentation digest.
	PresentationSurface string
}

// CommitResult reports what one compilation published.
type CommitResult struct {
	DocPath            string                 `json:"docPath"`
	ViewPath           string                 `json:"viewPath"`
	CitationsPath      string                 `json:"citationsPath"`
	Lang               string                 `json:"lang"`
	Module             string                 `json:"module"`
	Title              string                 `json:"title"`
	Revision           int                    `json:"revision"`
	Statements         int                    `json:"statements"`
	Modules            int                    `json:"modules"`
	Citations          int                    `json:"citations"`
	EvidenceBlocks     int                    `json:"evidenceBlocks"`
	SemanticDigest     string                 `json:"semanticDigest"`
	PresentationDigest string                 `json:"presentationDigest"`
	Status             string                 `json:"status"`
	Requires           int                    `json:"requires"`
	PrimaryMedia       []string               `json:"primaryMedia,omitempty"`
	Computed           []Computed             `json:"computed,omitempty"`
	ModulesDetail      []bundle.ModuleBinding `json:"modulesDetail,omitempty"`
}

// Commit compiles the record beside docPath into the Mark Go Go v3 sidecar and
// its citation map under the bundle lock. The original prose is never touched.
func Commit(docPath string, opts CommitOptions) (CommitResult, error) {
	record, found, err := Load(docPath)
	if err != nil {
		return CommitResult{}, err
	}
	if !found {
		return CommitResult{}, newError("REVIEW_RECORD_NOT_FOUND", RecordPath(docPath),
			"this chapter has no .deepread/review-record.json",
			"Write the reviewed record first, or run `deepread review status` to confirm the bundle has none.")
	}
	docBytes, err := os.ReadFile(docPath)
	if err != nil {
		return CommitResult{}, err
	}
	manifest, _, err := bundle.LoadManifest(docPath, docBytes)
	if err != nil {
		return CommitResult{}, err
	}
	input := Input{
		DocBytes:   docBytes,
		Manifest:   manifest,
		Blocks:     bundle.ExtractBlocks(docBytes, manifest),
		ChapterDir: metaDirOf(docPath),
	}
	compiled, err := Compile(record, input, CompileOptions{
		Lang: opts.Lang, Module: opts.Module, RequireApproved: opts.RequireApproved,
		PresentationSurface: opts.PresentationSurface,
	})
	if err != nil {
		return CommitResult{}, err
	}
	citations := bundle.CitationMap{}
	if opts.WriteCitations {
		citations = compiled.Citations
	}
	writeResult, err := view.Write(docPath, view.WriteOptions{
		StatementsText: joinStatements(compiled.Statements),
		Sources:        compiled.Sources,
		Profile:        bundle.ProfileCanvas,
		Citations:      citations,
		Model:          firstNonEmpty(opts.Model, "deepread-review-compiler"),
		Request:        firstNonEmpty(opts.Request, "compile reviewed reading record"),
		Now:            opts.Now,
		FormalDelivery: true,
		TargetLang:     compiled.Lang,
		LayoutAware:    len(record.Layout) > 0,
	})
	if err != nil {
		return CommitResult{}, err
	}
	citationCount := 0
	for _, sources := range compiled.Citations {
		for _, blocks := range sources {
			citationCount += len(blocks)
		}
	}
	out := CommitResult{
		DocPath:            docPath,
		ViewPath:           writeResult.ViewPath,
		CitationsPath:      bundle.CitationsPath(docPath),
		Lang:               compiled.Lang,
		Module:             compiled.Module,
		Title:              compiled.Title,
		Revision:           writeResult.Revision,
		Statements:         len(compiled.Statements),
		Modules:            writeResult.ModuleCount,
		Citations:          citationCount,
		EvidenceBlocks:     len(compiled.EvidenceBlocks),
		SemanticDigest:     compiled.Report.SemanticDigest,
		PresentationDigest: compiled.Report.PresentationDigest,
		Status:             compiled.Report.Status,
		Requires:           compiled.Report.Requires,
		PrimaryMedia:       compiled.Report.PrimaryMedia,
		Computed:           compiled.Computed,
		ModulesDetail:      writeResult.Modules,
	}
	return out, nil
}

func joinStatements(statements []string) string {
	out := ""
	for index, statement := range statements {
		if index > 0 {
			out += "\n"
		}
		out += statement
	}
	return out
}

func metaDirOf(docPath string) string {
	return filepath.Dir(docPath)
}
