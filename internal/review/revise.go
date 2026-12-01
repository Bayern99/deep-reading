package review

// Partial revision entry point: `deepread review revise` (ADR 0008 §4, §12).
//
// Revise applies one structured patch to the record, previews or publishes the
// dependency impact, and commits the whole generation atomically. It never
// touches the immutable original prose: a corrected fact lives in the record and
// is recompiled into every face from there.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"deepread/internal/bundle"
)

// ReviseOptions configures one partial revision.
type ReviseOptions struct {
	Patch                 Patch
	Lang                  string
	MsgID                 string
	NoteIDs               []string
	ExpectedSidecarSHA256 string
	DryRun                bool
	Force                 bool
	// Approve records a fresh reviewer verdict over the revised record. It is
	// never implied by the revision itself: a patch that changes a fact, a
	// caveat, or a reading-path step leaves the record stale until a named
	// reviewer signs it with Approve and Reviewer.
	Approve  bool
	Reviewer string
	Model    string
	Request  string
	Now      time.Time
	Hook     CommitStepHook
}

// ReviseResult reports one preview or published partial revision.
type ReviseResult struct {
	DocPath            string   `json:"docPath"`
	RecordPath         string   `json:"recordPath"`
	DryRun             bool     `json:"dryRun,omitempty"`
	MsgID              string   `json:"msgId,omitempty"`
	IdempotentReplay   bool     `json:"idempotentReplay,omitempty"`
	GenerationID       string   `json:"generationId,omitempty"`
	Revision           int      `json:"revision,omitempty"`
	Lang               string   `json:"lang,omitempty"`
	Status             string   `json:"status,omitempty"`
	SidecarPath        string   `json:"sidecarPath,omitempty"`
	SidecarSHA256      string   `json:"sidecarSha256,omitempty"`
	CitationsPath      string   `json:"citationsPath,omitempty"`
	CitationsSHA256    string   `json:"citationsSha256,omitempty"`
	HistorySnapshot    string   `json:"historySnapshot,omitempty"`
	ResolvedNotes      []string `json:"resolvedNotes,omitempty"`
	PreservedClaims    []string `json:"preservedClaims,omitempty"`
	ReReviewedClaims   []string `json:"reReviewedClaims,omitempty"`
	SemanticDigest     string   `json:"semanticDigest,omitempty"`
	PresentationDigest string   `json:"presentationDigest,omitempty"`
	Impact             *Impact  `json:"impact,omitempty"`
}

// Revise applies one partial revision, or previews its impact with DryRun.
func Revise(docPath string, opts ReviseOptions) (ReviseResult, error) {
	if opts.Now.IsZero() {
		opts.Now = time.Now().UTC()
	}
	if opts.Patch.Empty() && len(opts.Patch.Langs) == 0 {
		return ReviseResult{}, newError("INVALID_PATCH", "patch", "revision patch targets no record entry",
			"Name at least one claim, expression, evidence, relation, calculation, media, or path entry by id.")
	}
	payloadDigest, err := PatchPayloadDigest(opts.Patch, opts.Lang, opts.NoteIDs, opts.Approve)
	if err != nil {
		return ReviseResult{}, newError("INVALID_PATCH", "patch", fmt.Sprintf("canonicalize revision patch: %v", err),
			"Keep every patch entry a JSON object with a string id.")
	}
	if opts.Approve && strings.TrimSpace(opts.Reviewer) == "" {
		return ReviseResult{}, reviewerRequiredError()
	}
	if opts.DryRun {
		return reviseDryRun(docPath, opts, payloadDigest)
	}
	var out ReviseResult
	err = bundle.WithDocLock(docPath, func() error {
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
				"Write the reviewed record first, then revise it by claim id.")
		}
		if applied, ok := record.Generation.FindApplied(opts.MsgID); ok {
			if applied.PayloadSHA256 != payloadDigest {
				return msgIDConflict(opts.MsgID, applied.PayloadSHA256, payloadDigest)
			}
			out = replayResult(docPath, record, *applied, opts)
			return nil
		}
		input, _, err := loadChapterInput(docPath)
		if err != nil {
			return err
		}
		if opts.Force {
			if err := checkExpectedSidecarHash(docPath, opts.ExpectedSidecarSHA256); err != nil {
				return err
			}
		} else if err := CheckSidecarMirror(docPath, record, opts.ExpectedSidecarSHA256); err != nil {
			return err
		}
		candidate, seeds, err := ApplyPatch(record, opts.Patch, effectivePatchLang(record, opts.Lang))
		if err != nil {
			return err
		}
		if _, err := Validate(candidate, ValidateOptions{Input: input, Lang: opts.Lang}); err != nil {
			return err
		}
		citations, err := bundle.LoadCitations(docPath)
		if err != nil {
			return err
		}
		impact := ComputeImpact(record, candidate, seeds, docPath, citations)
		if beforeReport, err := Validate(record, ValidateOptions{Input: input, Lang: opts.Lang}); err == nil {
			impact.StatusBefore = beforeReport.Status
		}
		if afterReport, err := Validate(candidate, ValidateOptions{Input: input, Lang: opts.Lang}); err == nil {
			impact.StatusAfter = afterReport.Status
		}

		reviewer := strings.TrimSpace(opts.Reviewer)
		committed, err := approveRevision(candidate, impact, opts, input)
		if err != nil {
			return err
		}
		// Report the status the committed record will actually carry: an approved
		// revision previews as fresh, an unapproved one as stale.
		if report, err := Validate(committed, ValidateOptions{Input: input, Lang: opts.Lang}); err == nil {
			impact.StatusAfter = report.Status
		}
		note := revisionNote(impact)
		applied := &AppliedMessage{
			MsgID:         strings.TrimSpace(opts.MsgID),
			PayloadSHA256: payloadDigest,
			ResolvedNotes: append([]string(nil), opts.NoteIDs...),
		}
		publishReviewer := ""
		if opts.Approve {
			publishReviewer = reviewer
		}
		published, err := Publish(docPath, committed, PublishOptions{
			Compile:          CompileOptions{Lang: opts.Lang, RequireApproved: opts.Approve},
			Model:            opts.Model,
			Request:          firstNonEmpty(opts.Request, "partial revision"),
			Now:              opts.Now,
			WriteCitations:   true,
			Force:            true, // the mirror CAS was checked above
			ResolveNotes:     opts.NoteIDs,
			Reviewer:         publishReviewer,
			Message:          note,
			PreservedReviews: impact.PreservedReviews,
			ReReviewedClaims: impact.ReReviewedClaims,
			Applied:          applied,
			Hook:             opts.Hook,
		})
		if err != nil {
			return err
		}
		out = resultFromPublish(docPath, published, opts)
		out.Impact = &impact
		return nil
	})
	return out, err
}

func reviseDryRun(docPath string, opts ReviseOptions, payloadDigest string) (ReviseResult, error) {
	journalPath := filepath.Join(bundle.MetaDir(docPath), publishIntentFileName)
	if _, statErr := os.Stat(journalPath); statErr == nil {
		return ReviseResult{}, newError("PUBLISH_RECOVERY_PENDING", journalPath,
			"an interrupted publish left a crash-recovery journal (.deepread/publish-intent.json); --dry-run will not modify disk to recover it",
			"Run deepread review revise (without --dry-run) or deepread review compile to recover the interrupted generation first.")
	}
	record, found, err := Load(docPath)
	if err != nil {
		return ReviseResult{}, err
	}
	if !found {
		return ReviseResult{}, newError("REVIEW_RECORD_NOT_FOUND", RecordPath(docPath),
			"this chapter has no .deepread/review-record.json",
			"Write the reviewed record first, then revise it by claim id.")
	}
	input, _, err := loadChapterInput(docPath)
	if err != nil {
		return ReviseResult{}, err
	}
	out := ReviseResult{
		DocPath: docPath, RecordPath: RecordPath(docPath), DryRun: true,
		MsgID: strings.TrimSpace(opts.MsgID), Lang: strings.TrimSpace(opts.Lang),
	}
	if applied, ok := record.Generation.FindApplied(opts.MsgID); ok {
		if applied.PayloadSHA256 != payloadDigest {
			return out, msgIDConflict(opts.MsgID, applied.PayloadSHA256, payloadDigest)
		}
		out.IdempotentReplay = true
		out.Revision = applied.Revision
		out.GenerationID = applied.GenerationID
	}
	if opts.Force {
		if err := checkExpectedSidecarHash(docPath, opts.ExpectedSidecarSHA256); err != nil {
			return out, err
		}
	} else if err := CheckSidecarMirror(docPath, record, opts.ExpectedSidecarSHA256); err != nil {
		return out, err
	}
	candidate, seeds, err := ApplyPatch(record, opts.Patch, effectivePatchLang(record, opts.Lang))
	if err != nil {
		return out, err
	}
	if _, err := Validate(candidate, ValidateOptions{Input: input, Lang: opts.Lang}); err != nil {
		return out, err
	}
	citations, err := bundle.LoadCitations(docPath)
	if err != nil {
		return out, err
	}
	impact := ComputeImpact(record, candidate, seeds, docPath, citations)
	impact.DryRun = true
	impact.MsgID = out.MsgID
	impact.Lang = out.Lang
	if report, err := Validate(record, ValidateOptions{Input: input, Lang: opts.Lang}); err == nil {
		impact.StatusBefore = report.Status
	}
	// The preview reports the status the commit would leave behind, so an
	// explicitly approved revision previews as fresh and an unapproved one
	// previews as stale.
	committed, err := approveRevision(candidate, impact, opts, input)
	if err != nil {
		return out, err
	}
	if report, err := Validate(committed, ValidateOptions{Input: input, Lang: opts.Lang}); err == nil {
		impact.StatusAfter = report.Status
		out.Status = report.Status
	}
	out.Impact = &impact
	out.PreservedClaims = preservedClaimIDs(impact.PreservedReviews)
	out.ReReviewedClaims = append([]string(nil), impact.ReReviewedClaims...)
	out.SemanticDigest = impact.SemanticDigestAfter
	out.PresentationDigest = impact.PresentationAfter
	return out, nil
}

func resultFromPublish(docPath string, published PublishResult, opts ReviseOptions) ReviseResult {
	status, semantic, presentation := "", "", ""
	if published.Compiled != nil && published.Compiled.Report != nil {
		status = published.Compiled.Report.Status
		semantic = published.Compiled.Report.SemanticDigest
		presentation = published.Compiled.Report.PresentationDigest
	}
	preserved := []string{}
	reReviewed := []string{}
	if published.Record.Generation != nil {
		preserved = preservedClaimIDs(published.Record.Generation.PreservedReviews)
		reReviewed = append([]string(nil), published.Record.Generation.ReReviewedClaims...)
	}
	lang := strings.TrimSpace(opts.Lang)
	if published.Compiled != nil {
		lang = published.Compiled.Lang
	}
	return ReviseResult{
		DocPath:            docPath,
		RecordPath:         published.RecordPath,
		MsgID:              strings.TrimSpace(opts.MsgID),
		GenerationID:       published.GenerationID,
		Revision:           published.Revision,
		Lang:               lang,
		Status:             status,
		SidecarPath:        published.SidecarPath,
		SidecarSHA256:      published.SidecarSHA256,
		CitationsPath:      published.CitationsPath,
		CitationsSHA256:    published.CitationsSHA256,
		HistorySnapshot:    published.HistorySnapshot,
		ResolvedNotes:      published.ResolvedNotes,
		PreservedClaims:    preserved,
		ReReviewedClaims:   reReviewed,
		SemanticDigest:     semantic,
		PresentationDigest: presentation,
	}
}

func replayResult(docPath string, record Record, applied AppliedMessage, opts ReviseOptions) ReviseResult {
	out := ReviseResult{
		DocPath:          docPath,
		RecordPath:       RecordPath(docPath),
		MsgID:            strings.TrimSpace(opts.MsgID),
		IdempotentReplay: true,
		Revision:         applied.Revision,
		GenerationID:     applied.GenerationID,
		Lang:             strings.TrimSpace(opts.Lang),
		ResolvedNotes:    append([]string(nil), applied.ResolvedNotes...),
	}
	if record.Generation != nil {
		out.SidecarPath = record.Generation.SidecarPath
		out.SidecarSHA256 = record.Generation.SidecarSHA256
		out.CitationsPath = record.Generation.CitationsPath
		out.CitationsSHA256 = record.Generation.CitationsSHA256
		if strings.TrimSpace(record.Generation.HistorySnapshot) != "" {
			out.HistorySnapshot = filepath.Join(bundle.MetaDir(docPath), filepath.FromSlash(record.Generation.HistorySnapshot))
		}
		out.PreservedClaims = preservedClaimIDs(record.Generation.PreservedReviews)
		out.ReReviewedClaims = append([]string(nil), record.Generation.ReReviewedClaims...)
	}
	if input, _, err := loadChapterInput(docPath); err == nil {
		if report, err := Validate(record, ValidateOptions{Input: input, Lang: opts.Lang}); err == nil {
			out.Status = report.Status
			out.SemanticDigest = report.SemanticDigest
			out.PresentationDigest = report.PresentationDigest
		}
	}
	return out
}

func loadChapterInput(docPath string) (Input, bundle.Manifest, error) {
	docBytes, err := os.ReadFile(docPath)
	if err != nil {
		return Input{}, bundle.Manifest{}, err
	}
	manifest, _, err := bundle.LoadManifest(docPath, docBytes)
	if err != nil {
		return Input{}, bundle.Manifest{}, err
	}
	return Input{
		DocBytes:   docBytes,
		Manifest:   manifest,
		Blocks:     bundle.ExtractBlocks(docBytes, manifest),
		ChapterDir: filepath.Dir(docPath),
	}, manifest, nil
}

// approveRevision decides whether the revised record is signed. A revision never
// approves itself: without an explicit Approve the patch is published as an
// unreviewed edit and every changed claim stays stale_semantic (or
// stale_presentation) until a named reviewer signs it.
func approveRevision(candidate Record, impact Impact, opts ReviseOptions, input Input) (Record, error) {
	if !opts.Approve {
		if _, err := Validate(candidate, ValidateOptions{Input: input, Lang: opts.Lang}); err != nil {
			return Record{}, err
		}
		return candidate, nil
	}
	reviewer := strings.TrimSpace(opts.Reviewer)
	if reviewer == "" {
		return Record{}, reviewerRequiredError()
	}
	note := revisionNote(impact)
	signed := Sign(candidate, reviewer, VerdictApproved, note, opts.Now.UTC().Format(time.RFC3339))
	last := &signed.Reviews[len(signed.Reviews)-1]
	last.PreservedClaims = preservedClaimIDs(impact.PreservedReviews)
	last.ReReviewedClaims = append([]string(nil), impact.ReReviewedClaims...)
	if _, err := Validate(signed, ValidateOptions{Input: input, Lang: opts.Lang, RequireApproved: true}); err != nil {
		return Record{}, err
	}
	return signed, nil
}

func reviewerRequiredError() error {
	return newError("REVIEWER_REQUIRED", "reviewer",
		"--approve needs an explicit --reviewer <name>",
		"Only a named reviewer can sign a revision; omit --approve to publish the edit unreviewed.")
}

// PatchPayloadDigest canonicalizes a patch and its delivery context and hashes
// them, so replaying the exact same revision with the same msgId is provably the
// same payload. The resolved note ids and the approval request are part of the
// payload: replaying a msgId with a different --note, language, or approval must
// conflict instead of silently resolving the wrong reader note.
func PatchPayloadDigest(patch Patch, lang string, noteIDs []string, approve bool) (string, error) {
	raw, err := canonicalPatchJSON(patch, lang, noteIDs, approve)
	if err != nil {
		return "", err
	}
	return bundle.SHA256Hex(raw), nil
}

func canonicalPatchJSON(patch Patch, lang string, noteIDs []string, approve bool) ([]byte, error) {
	canonicalList := func(list []json.RawMessage) ([]any, error) {
		out := make([]any, 0, len(list))
		for _, raw := range list {
			var value any
			if err := json.Unmarshal(raw, &value); err != nil {
				return nil, err
			}
			out = append(out, value)
		}
		return out, nil
	}
	type canonical struct {
		Lang         string `json:"lang,omitempty"`
		Approve      bool   `json:"approve,omitempty"`
		Notes        []string
		Langs        []string
		Claims       []any
		Evidence     []any
		Relations    []any
		Calculations []any
		Media        []any
		Path         []any
		Expressions  []any
		Graphics     []any
		Signals      []any
		Layout       []any
	}
	out := canonical{
		Lang: strings.TrimSpace(lang), Approve: approve,
		Notes: sortedUnique(noteIDs), Langs: append([]string(nil), patch.Langs...),
	}
	var err error
	if out.Claims, err = canonicalList(patch.Claims); err != nil {
		return nil, err
	}
	if out.Evidence, err = canonicalList(patch.Evidence); err != nil {
		return nil, err
	}
	if out.Relations, err = canonicalList(patch.Relations); err != nil {
		return nil, err
	}
	if out.Calculations, err = canonicalList(patch.Calculations); err != nil {
		return nil, err
	}
	if out.Media, err = canonicalList(patch.Media); err != nil {
		return nil, err
	}
	if out.Path, err = canonicalList(patch.Path); err != nil {
		return nil, err
	}
	if out.Expressions, err = canonicalList(patch.Expressions); err != nil {
		return nil, err
	}
	if out.Graphics, err = canonicalList(patch.Graphics); err != nil {
		return nil, err
	}
	if out.Signals, err = canonicalList(patch.Signals); err != nil {
		return nil, err
	}
	if out.Layout, err = canonicalList(patch.Layout); err != nil {
		return nil, err
	}
	sort.Strings(out.Langs)
	return json.Marshal(out)
}

func msgIDConflict(msgID, appliedDigest, payloadDigest string) error {
	return &ConflictError{
		Code: "MSG_ID_CONFLICT",
		Path: "msgId/" + strings.TrimSpace(msgID),
		Message: fmt.Sprintf("message id %q was already applied with a different payload (applied %s, received %s)",
			strings.TrimSpace(msgID), appliedDigest, payloadDigest),
		Hint: "Reuse the original patch for a safe idempotent replay, or send a new --msg-id for a different revision.",
	}
}

func effectivePatchLang(record Record, lang string) string {
	if strings.TrimSpace(lang) != "" {
		return lang
	}
	return record.PrimaryLang()
}

func revisionNote(impact Impact) string {
	return fmt.Sprintf("partial revision: %d claim(s) re-reviewed, %d preserved",
		len(impact.ReReviewedClaims), len(impact.PreservedReviews))
}

func preservedClaimIDs(preserved []PreservedClaimReview) []string {
	out := make([]string, 0, len(preserved))
	for _, item := range preserved {
		if strings.TrimSpace(item.ClaimID) != "" {
			out = append(out, item.ClaimID)
		}
	}
	sort.Strings(out)
	return out
}
