package review

import (
	"time"

	"deepread/internal/bundle"
)

// CommitOptions configures `deepread review compile`.
type CommitOptions struct {
	Lang                  string
	Model                 string
	Request               string
	Now                   time.Time
	RequireApproved       bool
	WriteCitations        bool
	Module                string
	// PresentationSurface is the chapter design surface (art direction and
	// presentation settings). It only affects the presentation digest.
	PresentationSurface   string
	Force                 bool
	ExpectedSidecarSHA256 string
	Hook                  CommitStepHook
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
	GenerationID       string                 `json:"generationId,omitempty"`
	SidecarSHA256      string                 `json:"sidecarSha256,omitempty"`
	HistorySnapshot    string                 `json:"historySnapshot,omitempty"`
}

// Commit compiles the record beside docPath into the Mark Go Go v3 sidecar and
// its citation map, publishing the sidecar, undo backup, history snapshot,
// citations, ledger, manifest, and record as one atomic generation. The original
// prose is never touched.
func Commit(docPath string, opts CommitOptions) (CommitResult, error) {
	var out CommitResult
	err := bundle.WithDocLock(docPath, func() error {
		if err := RecoverPublishIntents(docPath); err != nil {
			return err
		}
		record, found, err := Load(docPath)
		if err != nil {
			return err
		}
		if !found {
			return newError("REVIEW_RECORD_NOT_FOUND", RecordPath(docPath),
				"this chapter has no .deepread/review-record.json",
				"Write the reviewed record first, or run `deepread review status` to confirm the bundle has none.")
		}
		published, err := Publish(docPath, record, PublishOptions{
			Compile: CompileOptions{
				Lang: opts.Lang, Module: opts.Module, RequireApproved: opts.RequireApproved,
				PresentationSurface: opts.PresentationSurface,
			},
			Model:                 opts.Model,
			Request:               opts.Request,
			Now:                   opts.Now,
			WriteCitations:        opts.WriteCitations,
			Force:                 opts.Force,
			ExpectedSidecarSHA256: opts.ExpectedSidecarSHA256,
			Hook:                  opts.Hook,
		})
		if err != nil {
			return err
		}
		compiled := published.Compiled
		citationCount := 0
		for _, sources := range compiled.Citations {
			for _, blocks := range sources {
				citationCount += len(blocks)
			}
		}
		out = CommitResult{
			DocPath:            docPath,
			ViewPath:           published.SidecarPath,
			CitationsPath:      published.CitationsPath,
			Lang:               compiled.Lang,
			Module:             compiled.Module,
			Title:              compiled.Title,
			Revision:           published.Revision,
			Statements:         len(compiled.Statements),
			Modules:            len(published.Modules),
			Citations:          citationCount,
			EvidenceBlocks:     len(compiled.EvidenceBlocks),
			SemanticDigest:     compiled.Report.SemanticDigest,
			PresentationDigest: compiled.Report.PresentationDigest,
			Status:             compiled.Report.Status,
			Requires:           compiled.Report.Requires,
			PrimaryMedia:       compiled.Report.PrimaryMedia,
			Computed:           compiled.Computed,
			ModulesDetail:      published.Modules,
			GenerationID:       published.GenerationID,
			SidecarSHA256:      published.SidecarSHA256,
			HistorySnapshot:    published.HistorySnapshot,
		}
		return nil
	})
	return out, err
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
