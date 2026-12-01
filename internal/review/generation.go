package review

// One-generation atomic publish, mirror hash CAS, and message-id idempotency
// (ADR 0008 §12).
//
// One compile produces one generation. The record, the compiled v3 sidecar, its
// Mark Go Go undo backup, the citation map, the attributed note ledger, the
// bundle manifest, and the immutable history snapshot are staged as one unit and
// published together. Any failure restores every file byte-for-byte and removes
// the staging debris, so a reader never observes half a generation.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"deepread/internal/bundle"
	"deepread/internal/view"
)

// GenerationSchemaVersion is the generation metadata schema written by this
// package. The record schema version itself stays 1: generation metadata is a
// purely additive field.
const GenerationSchemaVersion = 1

// Publish steps. They are stable strings because the failure-injection hook and
// the structured error payload name the exact step that failed.
const (
	StepStage            = "stage"
	StepPublishHistory   = "publish:history"
	StepPublishSidecar   = "publish:sidecar"
	StepPublishPrev      = "publish:prev"
	StepPublishCitations = "publish:citations"
	StepPublishLedger    = "publish:ledger"
	StepPublishManifest  = "publish:manifest"
	StepPublishRecord    = "publish:record"
)

// Generation is the immutable description of the last published generation.
type Generation struct {
	SchemaVersion    int                    `json:"schemaVersion"`
	ID               string                 `json:"id"`
	Revision         int                    `json:"revision"`
	Reviewer         string                 `json:"reviewer,omitempty"`
	PublishedAt      string                 `json:"publishedAt,omitempty"`
	Message          string                 `json:"message,omitempty"`
	SidecarPath      string                 `json:"sidecarPath,omitempty"`
	SidecarSHA256    string                 `json:"sidecarSha256,omitempty"`
	SidecarRevision  int                    `json:"sidecarRevision,omitempty"`
	CitationsPath    string                 `json:"citationsPath,omitempty"`
	CitationsSHA256  string                 `json:"citationsSha256,omitempty"`
	LedgerPath       string                 `json:"ledgerPath,omitempty"`
	LedgerSHA256     string                 `json:"ledgerSha256,omitempty"`
	ManifestSHA256   string                 `json:"manifestSha256,omitempty"`
	HistorySnapshot  string                 `json:"historySnapshot,omitempty"`
	PreservedReviews []PreservedClaimReview `json:"preservedReviews,omitempty"`
	ReReviewedClaims []string               `json:"reReviewedClaims,omitempty"`
	AppliedMessages  []AppliedMessage       `json:"appliedMessages,omitempty"`
}

// PreservedClaimReview is one claim's independently verified review fingerprint
// carried across a partial revision without re-review.
type PreservedClaimReview struct {
	ClaimID            string `json:"claimId"`
	SemanticDigest     string `json:"semanticDigest"`
	PresentationDigest string `json:"presentationDigest"`
	Reviewer           string `json:"reviewer,omitempty"`
	ReviewedAt         string `json:"reviewedAt,omitempty"`
	Verdict            string `json:"verdict,omitempty"`
}

// AppliedMessage is one idempotency ledger entry: the external message id, the
// exact payload digest it applied, and the generation it produced.
type AppliedMessage struct {
	MsgID         string   `json:"msgId"`
	PayloadSHA256 string   `json:"payloadSha256"`
	GenerationID  string   `json:"generationId,omitempty"`
	Revision      int      `json:"revision,omitempty"`
	AppliedAt     string   `json:"appliedAt,omitempty"`
	ResolvedNotes []string `json:"resolvedNotes,omitempty"`
}

// FindApplied returns the applied message entry for msgID.
func (g *Generation) FindApplied(msgID string) (*AppliedMessage, bool) {
	if g == nil || strings.TrimSpace(msgID) == "" {
		return nil, false
	}
	for i := range g.AppliedMessages {
		if g.AppliedMessages[i].MsgID == msgID {
			return &g.AppliedMessages[i], true
		}
	}
	return nil, false
}

// generationSnapshot is the immutable per-generation manifest stored under
// .deepread/history/rN/generation.json.
type generationSnapshot struct {
	SchemaVersion int               `json:"schemaVersion"`
	GenerationID  string            `json:"generationId"`
	Revision      int               `json:"revision"`
	PublishedAt   string            `json:"publishedAt,omitempty"`
	Message       string            `json:"message,omitempty"`
	Reviewer      string            `json:"reviewer,omitempty"`
	Artifacts     map[string]string `json:"artifacts"`
}

// StatementDiff locates one diverged openui-lang statement in the on-disk
// sidecar relative to the compiler-emitted generation snapshot. Offset is the
// first rune at which the two normalized statements diverge, and the expected /
// actual snippets are centred on it, so a long single-statement canvas still
// shows the exact difference instead of its opening characters.
type StatementDiff struct {
	Module   string `json:"module,omitempty"`
	Index    int    `json:"index"`
	Offset   int    `json:"offset,omitempty"`
	Change   string `json:"change"`
	Expected string `json:"expected,omitempty"`
	Actual   string `json:"actual,omitempty"`
}

// ConflictError is a structured compare-and-swap / mirror conflict. The CLI
// maps it to exit code 5 so an Agent can branch on it exactly like a stale hash.
type ConflictError struct {
	Code    string          `json:"code"`
	Path    string          `json:"path,omitempty"`
	Message string          `json:"message"`
	Hint    string          `json:"hint,omitempty"`
	Details []string        `json:"details,omitempty"`
	Diff    []StatementDiff `json:"diff,omitempty"`
}

func (e *ConflictError) Error() string {
	if e == nil {
		return "conflict"
	}
	location := e.Path
	if location == "" {
		location = "review-record"
	}
	return fmt.Sprintf("%s (%s): %s", e.Code, location, e.Message)
}

// ErrorCode is the stable structured code consumed by the CLI.
func (e *ConflictError) ErrorCode() string { return e.Code }

// CommitStepHook is the failure-injection seam used by tests to simulate a
// write/rename failure at any step of the generation publish. It is never set
// by the CLI.
type CommitStepHook func(step string) error

// PublishOptions configures one atomic generation publish.
type PublishOptions struct {
	Compile               CompileOptions
	Model                 string
	Request               string
	Now                   time.Time
	WriteCitations        bool
	Force                 bool
	ExpectedSidecarSHA256 string
	ResolveNotes          []string
	Reviewer              string
	Message               string
	PreservedReviews      []PreservedClaimReview
	ReReviewedClaims      []string
	Applied               *AppliedMessage
	Hook                  CommitStepHook
}

// PublishResult reports what one generation publish committed.
type PublishResult struct {
	Revision        int
	GenerationID    string
	Record          Record
	RecordPath      string
	Compiled        *Compiled
	Statements      []string
	Modules         []bundle.ModuleBinding
	Citations       bundle.CitationMap
	CitationsPath   string
	CitationsSHA256 string
	SidecarPath     string
	SidecarSHA256   string
	HistorySnapshot string
	LedgerPath      string
	LedgerSHA256    string
	ManifestSHA256  string
	ResolvedNotes   []string
}

// Publish compiles record and publishes one atomic generation. The caller must
// hold the bundle write lock.
func Publish(docPath string, record Record, opts PublishOptions) (PublishResult, error) {
	now := opts.Now
	if now.IsZero() {
		now = time.Now()
	}
	now = now.UTC()
	if err := RecoverPublishIntents(docPath); err != nil {
		return PublishResult{}, err
	}
	if opts.Force {
		// --force skips the recorded mirror baseline, but an explicit
		// --expected-sha256 is still a hard compare-and-swap promise.
		if err := checkExpectedSidecarHash(docPath, opts.ExpectedSidecarSHA256); err != nil {
			return PublishResult{}, err
		}
	} else if err := CheckSidecarMirror(docPath, record, opts.ExpectedSidecarSHA256); err != nil {
		return PublishResult{}, err
	}
	docBytes, err := os.ReadFile(docPath)
	if err != nil {
		return PublishResult{}, err
	}
	manifest, _, err := bundle.LoadManifest(docPath, docBytes)
	if err != nil {
		return PublishResult{}, err
	}
	input := Input{
		DocBytes:   docBytes,
		Manifest:   manifest,
		Blocks:     bundle.ExtractBlocks(docBytes, manifest),
		ChapterDir: filepath.Dir(docPath),
	}
	compiled, err := Compile(record, input, opts.Compile)
	if err != nil {
		return PublishResult{}, err
	}
	mode := ""
	if manifest.Reader != nil {
		mode = manifest.Reader.Mode
	}
	validated, err := view.ValidateWithOptions(docPath, docBytes, view.SplitStatementStrings(joinStatements(compiled.Statements)), compiled.Sources,
		view.ValidateOptions{
			Profile: bundle.ProfileCanvas,
			// The compiled language is the delivery language of this sidecar, so
			// an English compilation of a Chinese bundle stays a legitimate
			// source-language fallback instead of an untranslated canvas.
			TargetLang:      compiled.Lang,
			Mode:            mode,
			StrictEditorial: true,
			FormalDelivery:  true,
			LayoutAware:     len(record.Layout) > 0,
		})
	if err != nil {
		return PublishResult{}, err
	}
	nextRev := manifest.Revision + 1
	modules := generationModuleBindings(validated.Modules, validated.Sources, manifest.BundleID, nextRev)
	inherited, err := bundle.LoadCitations(docPath)
	if err != nil {
		return PublishResult{}, err
	}
	supplied := bundle.CitationMap(nil)
	if opts.WriteCitations {
		supplied = compiled.Citations
	}
	citations, err := bundle.MergeCitationsForCommit(docBytes, manifest, inherited, supplied, view.CitationBindings(validated.Modules))
	if err != nil {
		return PublishResult{}, err
	}
	sidecarBytes, err := view.BuildCompactedEnvelope(validated.Statements, validated.Sources,
		firstNonEmpty(opts.Model, "deepread-review-compiler"),
		firstNonEmpty(opts.Request, "compile reviewed reading record"), now)
	if err != nil {
		return PublishResult{}, err
	}

	ledgerChanged := false
	var ledger bundle.Ledger
	if len(opts.ResolveNotes) > 0 {
		ledger, err = bundle.LoadLedger(docPath)
		if err != nil {
			return PublishResult{}, err
		}
		for _, noteID := range opts.ResolveNotes {
			if strings.TrimSpace(noteID) == "" {
				continue
			}
			if err := ledger.Resolve(strings.TrimSpace(noteID), now); err != nil {
				return PublishResult{}, fmt.Errorf("%w: %v", bundle.ErrNotFound, err)
			}
			ledgerChanged = true
		}
	}

	manifest.Revision = nextRev
	manifest.SourceDigest = bundle.SHA256Hex(docBytes)
	manifest.Profile = bundle.ProfileCanvas
	manifestBytes, err := indentedJSON(manifest)
	if err != nil {
		return PublishResult{}, err
	}
	citationsBytes := []byte(nil)
	if len(citations) > 0 {
		if citationsBytes, err = indentedJSON(citations); err != nil {
			return PublishResult{}, err
		}
	}
	ledgerBytes := []byte(nil)
	if ledgerChanged {
		if ledgerBytes, err = indentedJSON(ledger); err != nil {
			return PublishResult{}, err
		}
	}

	meta := bundle.MetaDir(docPath)
	sidecarPath := bundle.ViewPath(docPath)
	citationsPath := bundle.CitationsPath(docPath)
	ledgerPath := bundle.LedgerPath(docPath)
	historyRel := filepath.ToSlash(filepath.Join("history", fmt.Sprintf("r%d", nextRev)))
	generation := &Generation{
		SchemaVersion:    GenerationSchemaVersion,
		ID:               fmt.Sprintf("g%d", nextRev),
		Revision:         nextRev,
		Reviewer:         strings.TrimSpace(opts.Reviewer),
		PublishedAt:      now.Format(time.RFC3339),
		Message:          strings.TrimSpace(opts.Message),
		SidecarPath:      sidecarPath,
		SidecarSHA256:    bundle.SHA256Hex(sidecarBytes),
		SidecarRevision:  nextRev,
		CitationsPath:    citationsPath,
		CitationsSHA256:  bundle.SHA256Hex(citationsBytes),
		LedgerPath:       ledgerPath,
		HistorySnapshot:  historyRel,
		PreservedReviews: opts.PreservedReviews,
		ReReviewedClaims: append([]string(nil), opts.ReReviewedClaims...),
	}
	if ledgerChanged {
		generation.LedgerSHA256 = bundle.SHA256Hex(ledgerBytes)
	}
	generation.ManifestSHA256 = bundle.SHA256Hex(manifestBytes)
	if previous := record.Generation; previous != nil {
		generation.AppliedMessages = append(generation.AppliedMessages, previous.AppliedMessages...)
	}
	if opts.Applied != nil && strings.TrimSpace(opts.Applied.MsgID) != "" {
		applied := *opts.Applied
		applied.GenerationID = generation.ID
		applied.Revision = nextRev
		if strings.TrimSpace(applied.AppliedAt) == "" {
			applied.AppliedAt = now.Format(time.RFC3339)
		}
		generation.AppliedMessages = append(generation.AppliedMessages, applied)
	}
	generation.AppliedMessages = pruneAppliedMessages(generation.AppliedMessages)
	record.Generation = generation
	// The record is an agent-editable file: an extension key this binary does not
	// model must survive a compile or a revision instead of being silently
	// dropped by the typed round-trip.
	recordBytes, err := marshalRecordPreservingExtensions(record, RecordPath(docPath))
	if err != nil {
		return PublishResult{}, err
	}
	snapshot := generationSnapshot{
		SchemaVersion: GenerationSchemaVersion,
		GenerationID:  generation.ID,
		Revision:      nextRev,
		PublishedAt:   generation.PublishedAt,
		Message:       generation.Message,
		Reviewer:      generation.Reviewer,
		Artifacts: map[string]string{
			"record":    bundle.SHA256Hex(recordBytes),
			"sidecar":   bundle.SHA256Hex(sidecarBytes),
			"citations": bundle.SHA256Hex(citationsBytes),
			"ledger":    bundle.SHA256Hex(ledgerBytes),
			"manifest":  bundle.SHA256Hex(manifestBytes),
		},
	}
	snapshotBytes, err := indentedJSON(snapshot)
	if err != nil {
		return PublishResult{}, err
	}

	historyDir := filepath.Join(meta, filepath.FromSlash(historyRel))
	artifacts := []stagedArtifact{
		{step: StepPublishHistory, path: filepath.Join(historyDir, "genui.json"), data: sidecarBytes},
		{step: StepPublishHistory, path: filepath.Join(historyDir, "review-record.json"), data: recordBytes},
		{step: StepPublishHistory, path: filepath.Join(historyDir, "citations.json"), data: citationsBytes},
		{step: StepPublishHistory, path: filepath.Join(historyDir, "manifest.json"), data: manifestBytes},
		{step: StepPublishHistory, path: filepath.Join(historyDir, "generation.json"), data: snapshotBytes},
		{step: StepPublishHistory, path: filepath.Join(meta, "history", fmt.Sprintf("r%d.genui.json", nextRev)), data: sidecarBytes},
	}
	if ledgerChanged {
		artifacts = append(artifacts, stagedArtifact{step: StepPublishHistory, path: filepath.Join(historyDir, "ledger.json"), data: ledgerBytes})
	}
	previousSidecar, sidecarErr := os.ReadFile(sidecarPath)
	hadSidecar := sidecarErr == nil
	if sidecarErr != nil && !errors.Is(sidecarErr, fs.ErrNotExist) {
		return PublishResult{}, sidecarErr
	}
	if hadSidecar {
		// The undo backup is written BEFORE the new sidecar is renamed into
		// place (matching the upstream CommitViewFile order), so a reader that
		// opens the new generation always finds the matching previous one
		// beside it.
		artifacts = append(artifacts, stagedArtifact{step: StepPublishPrev, path: bundle.PrevViewPath(sidecarPath), data: previousSidecar})
	}
	artifacts = append(artifacts, stagedArtifact{step: StepPublishSidecar, path: sidecarPath, data: sidecarBytes})
	artifacts = append(artifacts, stagedArtifact{step: StepPublishCitations, path: citationsPath, data: citationsBytes, remove: len(citationsBytes) == 0})
	if ledgerChanged {
		artifacts = append(artifacts, stagedArtifact{step: StepPublishLedger, path: ledgerPath, data: ledgerBytes})
	}
	artifacts = append(artifacts,
		stagedArtifact{step: StepPublishManifest, path: bundle.ManifestPath(docPath), data: manifestBytes},
		stagedArtifact{step: StepPublishRecord, path: RecordPath(docPath), data: recordBytes},
	)
	intent := publishIntent{
		GenerationID: generation.ID,
		Revision:     nextRev,
		MsgID:        strings.TrimSpace(msgIDOf(opts.Applied)),
	}
	if err := publishArtifacts(docPath, intent, artifacts, opts.Hook); err != nil {
		return PublishResult{}, err
	}
	return PublishResult{
		Revision:        nextRev,
		GenerationID:    generation.ID,
		Record:          record,
		RecordPath:      RecordPath(docPath),
		Compiled:        compiled,
		Statements:      compiled.Statements,
		Modules:         modules,
		Citations:       citations,
		CitationsPath:   citationsPath,
		CitationsSHA256: generation.CitationsSHA256,
		SidecarPath:     sidecarPath,
		SidecarSHA256:   generation.SidecarSHA256,
		HistorySnapshot: historyDir,
		LedgerPath:      ledgerPath,
		LedgerSHA256:    generation.LedgerSHA256,
		ManifestSHA256:  generation.ManifestSHA256,
		ResolvedNotes:   append([]string(nil), opts.ResolveNotes...),
	}, nil
}

func generationModuleBindings(modules []view.ValidatedModule, sources map[string]view.SourceRef, bundleID string, revision int) []bundle.ModuleBinding {
	bindings := view.CitationBindings(modules)
	for i := range bindings {
		bindings[i].ShortCode = fmt.Sprintf("%s·%s@r%d", bundleID, bindings[i].Statement, revision)
		for j := range bindings[i].Sections {
			sourceID := bindings[i].Sections[j].SourceID
			bindings[i].Sections[j].SourceHash = sources[sourceID].Hash
		}
	}
	return bindings
}

// ---------------------------------------------------------------------------
// Upstream mirror CAS
// ---------------------------------------------------------------------------

// CheckSidecarMirror refuses to overwrite a v3 sidecar that no longer matches
// the mirror hash recorded by the last generation. An external editor (for
// example Mark Go Go) keeps its work: the caller gets exit-5 conflict data with
// a precise statement diff instead of a silent overwrite.
func CheckSidecarMirror(docPath string, record Record, expectedSHA256 string) error {
	sidecarPath := bundle.ViewPath(docPath)
	current, err := os.ReadFile(sidecarPath)
	exists := err == nil
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	currentHash := ""
	if exists {
		currentHash = bundle.SHA256Hex(current)
	}
	expected := strings.ToLower(strings.TrimSpace(expectedSHA256))
	if expected != "" && currentHash != expected {
		return &ConflictError{
			Code:    "EXPECTED_SHA256_MISMATCH",
			Path:    sidecarPath,
			Message: fmt.Sprintf("the on-disk sidecar hash %s does not match --expected-sha256 %s", firstNonEmpty(currentHash, "<missing>"), expected),
			Hint:    "Re-read the sidecar, then retry with its current SHA-256 (or pass --force to reconcile explicitly).",
		}
	}
	recorded := ""
	if record.Generation != nil {
		recorded = strings.TrimSpace(record.Generation.SidecarSHA256)
	}
	switch {
	case recorded == "":
		// A legacy or hand-authored record carries no generation baseline yet:
		// there is nothing to compare against, so the compile adopts the on-disk
		// sidecar and records its mirror hash for every later revision.
		return nil
	case !exists:
		return &ConflictError{
			Code:    "UPSTREAM_SIDECAR_CONFLICT",
			Path:    sidecarPath,
			Message: fmt.Sprintf("the compiled sidecar is missing: the last generation recorded %s", recorded),
			Hint:    "Restore the sidecar from .deepread/history/, or pass --force to republish the record.",
		}
	case !strings.EqualFold(currentHash, recorded):
		diff, note := sidecarStatementDiff(docPath, record, current)
		details := diffDetails(diff)
		if len(details) == 0 && note != "" {
			details = []string{note}
		}
		// The sidecar may have been rewritten by `deepread patch`, `deepread
		// write`, or any editor; the conflict names the divergence instead of
		// guessing who wrote it.
		message := fmt.Sprintf("the on-disk v3 sidecar no longer matches the generation recorded in the review record (recorded %s, on disk %s)", recorded, currentHash)
		if note != "" {
			message += "; " + note
		}
		return &ConflictError{
			Code:    "UPSTREAM_SIDECAR_CONFLICT",
			Path:    sidecarPath,
			Message: message,
			Hint:    "Re-stage the edit into the reviewed record (review revise) and recompile, or pass --force to overwrite the sidecar with the compiled record.",
			Details: details,
			Diff:    diff,
		}
	}
	return nil
}

func checkExpectedSidecarHash(docPath, expectedSHA256 string) error {
	expected := strings.ToLower(strings.TrimSpace(expectedSHA256))
	if expected == "" {
		return nil
	}
	sidecarPath := bundle.ViewPath(docPath)
	current, err := os.ReadFile(sidecarPath)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	currentHash := ""
	if err == nil {
		currentHash = bundle.SHA256Hex(current)
	}
	if currentHash == expected {
		return nil
	}
	return &ConflictError{
		Code:    "EXPECTED_SHA256_MISMATCH",
		Path:    sidecarPath,
		Message: fmt.Sprintf("the on-disk sidecar hash %s does not match --expected-sha256 %s", firstNonEmpty(currentHash, "<missing>"), expected),
		Hint:    "Re-read the sidecar, then retry with its current SHA-256 (or drop --expected-sha256).",
	}
}

func sidecarStatementDiff(docPath string, record Record, actualBytes []byte) ([]StatementDiff, string) {
	parsed, err := view.ReadView(actualBytes)
	if err != nil {
		return nil, "the on-disk sidecar is not a readable v3 document: " + err.Error()
	}
	var expected []string
	if record.Generation != nil && strings.TrimSpace(record.Generation.HistorySnapshot) != "" {
		snapshot := filepath.Join(bundle.MetaDir(docPath), filepath.FromSlash(record.Generation.HistorySnapshot), "genui.json")
		if raw, err := os.ReadFile(snapshot); err == nil {
			if snap, err := view.ReadView(raw); err == nil {
				expected = snap.Statements
			}
		}
	}
	note := ""
	if expected == nil {
		docBytes, err := os.ReadFile(docPath)
		if err != nil {
			return nil, "cannot read the document to reconstruct the compiler-emitted statements"
		}
		manifest, _, err := bundle.LoadManifest(docPath, docBytes)
		if err != nil {
			return nil, "cannot read the bundle manifest"
		}
		compiled, err := Compile(record, Input{
			DocBytes:   docBytes,
			Manifest:   manifest,
			Blocks:     bundle.ExtractBlocks(docBytes, manifest),
			ChapterDir: filepath.Dir(docPath),
		}, CompileOptions{Lang: record.PrimaryLang()})
		if err != nil {
			return nil, "the generation snapshot is unavailable and the record does not recompile: " + err.Error()
		}
		expected = compiled.Statements
		note = "the exact snapshot is unavailable; the diff is against a fresh recompilation of the record"
	}
	return statementDiff(expected, parsed.Statements), note
}

func statementDiff(expected, actual []string) []StatementDiff {
	statementName := func(statement string) string {
		if index := strings.IndexByte(statement, '='); index >= 0 {
			return strings.TrimSpace(statement[:index])
		}
		return strings.TrimSpace(statement)
	}
	normalized := func(statement string) string { return strings.Join(strings.Fields(statement), " ") }
	expectedByName := map[string]string{}
	var expectedOrder []string
	for _, statement := range expected {
		name := statementName(statement)
		expectedByName[name] = statement
		expectedOrder = append(expectedOrder, name)
	}
	actualByName := map[string]string{}
	actualIndex := map[string]int{}
	var actualOrder []string
	for index, statement := range actual {
		name := statementName(statement)
		actualByName[name] = statement
		actualIndex[name] = index
		actualOrder = append(actualOrder, name)
	}
	var out []StatementDiff
	for index, name := range expectedOrder {
		actualStatement, ok := actualByName[name]
		if !ok {
			out = append(out, StatementDiff{Module: name, Index: index, Change: "removed", Expected: truncateSnippet(expectedByName[name])})
			continue
		}
		if normalized(actualStatement) != normalized(expectedByName[name]) {
			expectedText := normalized(expectedByName[name])
			actualText := normalized(actualStatement)
			offset := divergenceOffset(expectedText, actualText)
			out = append(out, StatementDiff{
				Module: name, Index: actualIndex[name], Offset: offset, Change: "changed",
				Expected: centeredSnippet(expectedText, offset),
				Actual:   centeredSnippet(actualText, offset),
			})
		}
	}
	for index, name := range actualOrder {
		if _, ok := expectedByName[name]; ok {
			continue
		}
		out = append(out, StatementDiff{Module: name, Index: index, Change: "added", Actual: truncateSnippet(actualByName[name])})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Module < out[j].Module })
	return out
}

func diffDetails(diff []StatementDiff) []string {
	out := make([]string, 0, len(diff))
	for _, item := range diff {
		switch item.Change {
		case "changed":
			out = append(out, fmt.Sprintf("%s: changed at statement %d, character %d (expected %q, on disk %q)", item.Module, item.Index, item.Offset, item.Expected, item.Actual))
		case "removed":
			out = append(out, fmt.Sprintf("%s: removed from the sidecar (expected %q)", item.Module, item.Expected))
		case "added":
			out = append(out, fmt.Sprintf("%s: added outside the record at statement %d (%q)", item.Module, item.Index, item.Actual))
		}
	}
	return out
}

// snippetLimit bounds one statement snippet in a conflict report.
const snippetLimit = 240

func truncateSnippet(statement string) string {
	statement = strings.Join(strings.Fields(statement), " ")
	runes := []rune(statement)
	if len(runes) <= snippetLimit {
		return statement
	}
	return string(runes[:snippetLimit]) + "…"
}

// divergenceOffset returns the first rune index at which expected and actual
// disagree, or the shared length when one is a prefix of the other.
func divergenceOffset(expected, actual string) int {
	left, right := []rune(expected), []rune(actual)
	limit := len(left)
	if len(right) < limit {
		limit = len(right)
	}
	for index := 0; index < limit; index++ {
		if left[index] != right[index] {
			return index
		}
	}
	return limit
}

// centeredSnippet keeps the divergence offset inside the reported window, so a
// statement longer than the snippet limit still shows what actually differs.
func centeredSnippet(statement string, offset int) string {
	runes := []rune(statement)
	if len(runes) <= snippetLimit {
		return statement
	}
	if offset < 0 {
		offset = 0
	}
	if offset > len(runes) {
		offset = len(runes)
	}
	start := offset - snippetLimit/3
	if start < 0 {
		start = 0
	}
	end := start + snippetLimit
	if end > len(runes) {
		end = len(runes)
		start = end - snippetLimit
		if start < 0 {
			start = 0
		}
	}
	out := string(runes[start:end])
	if start > 0 {
		out = "…" + out
	}
	if end < len(runes) {
		out += "…"
	}
	return out
}

// ---------------------------------------------------------------------------
// Publish intent journal and crash recovery
// ---------------------------------------------------------------------------

// publishIntentFileName names the crash-recovery journal inside .deepread. It
// exists only while a publish is in flight: a journal left behind proves the
// process died mid-publish and the recorded snapshot is the state to restore.
const publishIntentFileName = "publish-intent.json"

// pendingSnapshotDir is the directory, under .deepread/snapshots/, that holds the
// byte-for-byte backups one in-flight publish needs to roll back to.
const pendingSnapshotDir = "snapshots"

// stagingPrefixes are the temporary-file prefixes this package and the bundle
// writer use. A file with one of these prefixes can only be leftover staging
// debris once the bundle write lock is held.
var stagingPrefixes = []string{".deepread-gen-", ".deepread-tmp-"}

// ErrAbandonPublish is the CommitStepHook sentinel that stops a publish at once
// without rolling back, leaving the on-disk state exactly as a killed process
// would (intent journal, pending snapshot, partially renamed files, and staging
// debris). Production code never returns it; the crash-recovery test uses it to
// reproduce an interrupted publish deterministically.
var ErrAbandonPublish = errors.New("abandon publish (simulated crash)")

// publishIntent is the durable record of one in-flight generation publish.
type publishIntent struct {
	SchemaVersion int                  `json:"schemaVersion"`
	GenerationID  string               `json:"generationId,omitempty"`
	Revision      int                  `json:"revision,omitempty"`
	MsgID         string               `json:"msgId,omitempty"`
	StartedAt     string               `json:"startedAt,omitempty"`
	Root          string               `json:"root,omitempty"`
	PendingDir    string               `json:"pendingDir,omitempty"`
	CreatedDirs   []string             `json:"createdDirs,omitempty"`
	Entries       []publishIntentEntry `json:"entries"`
}

// publishIntentEntry describes one target file: whether it existed, the bytes it
// had before the publish, its permission bits, and the staging temp that may
// still be on disk.
type publishIntentEntry struct {
	Step     string `json:"step,omitempty"`
	Path     string `json:"path"`
	Existed  bool   `json:"existed"`
	Remove   bool   `json:"remove,omitempty"`
	Perm     uint32 `json:"perm,omitempty"`
	Snapshot string `json:"snapshot,omitempty"`
	Temp     string `json:"temp,omitempty"`
}

// RecoverPublishIntents rolls back a publish whose process died mid-flight and
// removes the staging debris it left. It is idempotent and must be called while
// holding the bundle write lock, before the mirror CAS compares any hash.
func RecoverPublishIntents(docPath string) error {
	chapterDir := filepath.Dir(docPath)
	meta := bundle.MetaDir(docPath)
	journalPath := filepath.Join(meta, publishIntentFileName)
	raw, err := os.ReadFile(journalPath)
	switch {
	case err == nil:
		var intent publishIntent
		if unmarshalErr := json.Unmarshal(raw, &intent); unmarshalErr != nil {
			return newError("PUBLISH_INTENT_INVALID", journalPath,
				fmt.Sprintf("the crash-recovery journal is unreadable: %v", unmarshalErr),
				"Inspect .deepread/publish-intent.json, restore the generation from .deepread/history/, then remove the journal.")
		}
		if rollbackErr := rollbackPublishIntent(chapterDir, journalPath, intent); rollbackErr != nil {
			return rollbackErr
		}
		if removeErr := os.Remove(journalPath); removeErr != nil && !errors.Is(removeErr, fs.ErrNotExist) {
			return removeErr
		}
	case errors.Is(err, fs.ErrNotExist):
	default:
		return err
	}
	if err := removeStagingDebris(docPath); err != nil {
		return err
	}
	sweepPendingSnapshotDirs(meta)
	return nil
}

// relIntentPath encodes an artifact path relative to the chapter directory so a
// copied or relocated bundle recovers only its own files and never stores
// machine-specific absolute paths in .deepread/publish-intent.json.
func relIntentPath(chapterDir, target string) (string, error) {
	rel, err := filepath.Rel(filepath.Clean(chapterDir), filepath.Clean(target))
	if err != nil || !filepath.IsLocal(rel) || rel == "." {
		return "", fmt.Errorf("intent path %q escapes chapter directory %q", target, chapterDir)
	}
	return filepath.ToSlash(rel), nil
}

// resolveIntentPath validates that a journal-stored path is strictly chapter-
// relative and contained inside chapterDir (no absolute paths, no "..", and no
// symlink traversal outside the chapter directory).
func resolveIntentPath(chapterDir, journalPath, raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", newError("PUBLISH_INTENT_INVALID", journalPath,
			"the crash-recovery journal contains an empty path",
			"Inspect .deepread/publish-intent.json and remove any corrupted recovery journal before retrying.")
	}
	if strings.HasPrefix(trimmed, "/") || strings.HasPrefix(trimmed, `\`) || filepath.IsAbs(trimmed) {
		return "", newError("PUBLISH_INTENT_INVALID", journalPath,
			fmt.Sprintf("the crash-recovery journal path %q must be relative to the chapter directory", raw),
			"Inspect .deepread/publish-intent.json; recovery refuses absolute or escaping paths.")
	}
	local := filepath.FromSlash(trimmed)
	if !filepath.IsLocal(local) || filepath.Clean(local) == "." {
		return "", newError("PUBLISH_INTENT_INVALID", journalPath,
			fmt.Sprintf("the crash-recovery journal path %q escapes the chapter directory", raw),
			"Inspect .deepread/publish-intent.json; recovery refuses paths outside the chapter directory.")
	}
	cleanRoot := filepath.Clean(chapterDir)
	resolved := filepath.Join(cleanRoot, filepath.Clean(local))
	rel, err := filepath.Rel(cleanRoot, resolved)
	if err != nil || !filepath.IsLocal(rel) || rel == "." {
		return "", newError("PUBLISH_INTENT_INVALID", journalPath,
			fmt.Sprintf("the crash-recovery journal path %q escapes the chapter directory", raw),
			"Inspect .deepread/publish-intent.json; recovery refuses paths outside the chapter directory.")
	}
	if err := ensureContainedInChapter(cleanRoot, resolved, journalPath, raw); err != nil {
		return "", err
	}
	return resolved, nil
}

// ensureContainedInChapter verifies that neither resolved nor any existing
// ancestor resolves through a symlink outside chapterDir.
func ensureContainedInChapter(chapterDir, resolved, journalPath, raw string) error {
	evalRoot, err := filepath.EvalSymlinks(chapterDir)
	if err != nil {
		evalRoot = filepath.Clean(chapterDir)
	}
	current := filepath.Clean(resolved)
	for {
		info, lerr := os.Lstat(current)
		if lerr == nil {
			if info.Mode()&os.ModeSymlink != 0 {
				return newError("PUBLISH_INTENT_INVALID", journalPath,
					fmt.Sprintf("the crash-recovery journal path %q traverses a symlink", raw),
					"Inspect .deepread/publish-intent.json; recovery refuses symlinks.")
			}
			evalCurrent, eerr := filepath.EvalSymlinks(current)
			if eerr != nil {
				return eerr
			}
			rel, rerr := filepath.Rel(evalRoot, evalCurrent)
			if rerr != nil || (rel != "." && !filepath.IsLocal(rel)) {
				return newError("PUBLISH_INTENT_INVALID", journalPath,
					fmt.Sprintf("the crash-recovery journal path %q resolves outside the chapter directory", raw),
					"Inspect .deepread/publish-intent.json; recovery refuses paths outside the chapter directory.")
			}
			return nil
		}
		if !errors.Is(lerr, fs.ErrNotExist) {
			return lerr
		}
		parent := filepath.Dir(current)
		if parent == current {
			return nil
		}
		current = parent
	}
}

// rollbackPublishIntent validates every path in the journal against chapterDir
// before touching disk, then restores every recorded target to the state the
// journal captured. Because discardPublishIntent deletes the journal BEFORE
// removing snapshots, a present journal always pairs with intact snapshots for
// every file that existed before the publish.
func rollbackPublishIntent(chapterDir, journalPath string, intent publishIntent) error {
	type resolvedEntry struct {
		path     string
		snapshot string
		temp     string
		existed  bool
		perm     uint32
	}
	entries := make([]resolvedEntry, 0, len(intent.Entries))
	for _, entry := range intent.Entries {
		targetPath, err := resolveIntentPath(chapterDir, journalPath, entry.Path)
		if err != nil {
			return err
		}
		var snapshotPath string
		if strings.TrimSpace(entry.Snapshot) != "" {
			snapshotPath, err = resolveIntentPath(chapterDir, journalPath, entry.Snapshot)
			if err != nil {
				return err
			}
		}
		var tempPath string
		if strings.TrimSpace(entry.Temp) != "" {
			tempPath, err = resolveIntentPath(chapterDir, journalPath, entry.Temp)
			if err != nil {
				return err
			}
		}
		entries = append(entries, resolvedEntry{
			path:     targetPath,
			snapshot: snapshotPath,
			temp:     tempPath,
			existed:  entry.Existed,
			perm:     entry.Perm,
		})
	}
	var pendingDir string
	if strings.TrimSpace(intent.PendingDir) != "" {
		var err error
		pendingDir, err = resolveIntentPath(chapterDir, journalPath, intent.PendingDir)
		if err != nil {
			return err
		}
	}
	created := map[string]bool{}
	for _, dir := range intent.CreatedDirs {
		resolvedDir, err := resolveIntentPath(chapterDir, journalPath, dir)
		if err != nil {
			return err
		}
		created[resolvedDir] = true
	}

	for _, entry := range entries {
		if entry.temp != "" {
			_ = os.Remove(entry.temp)
		}
		if !entry.existed {
			if err := os.Remove(entry.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
			continue
		}
		if entry.snapshot == "" {
			continue
		}
		previous, err := os.ReadFile(entry.snapshot)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		mode := os.FileMode(entry.perm)
		if mode == 0 {
			mode = 0o644
		}
		if err := bundle.WriteFileAtomic(entry.path, previous, mode); err != nil {
			return err
		}
	}
	if pendingDir != "" {
		_ = os.RemoveAll(pendingDir)
		_ = os.Remove(filepath.Dir(pendingDir))
	}
	removeCreatedDirs(chapterDir, created)
	return nil
}

// writePublishIntent persists the journal atomically before any live file moves.
func writePublishIntent(meta string, intent publishIntent) error {
	if err := os.MkdirAll(meta, 0o755); err != nil {
		return err
	}
	raw, err := indentedJSON(intent)
	if err != nil {
		return err
	}
	return bundle.WriteFileAtomic(filepath.Join(meta, publishIntentFileName), raw, 0o644)
}

// discardPublishIntent commits the publish by deleting the journal FIRST, then
// removes the pending snapshot directory. Deleting the journal first ensures a
// crash during cleanup leaves a committed generation (whose leftover snapshot
// dir is swept on the next lock) rather than a journal with missing snapshots.
func discardPublishIntent(chapterDir, meta string, intent publishIntent) {
	journalPath := filepath.Join(meta, publishIntentFileName)
	_ = os.Remove(journalPath)
	if strings.TrimSpace(intent.PendingDir) != "" {
		if pendingDir, err := resolveIntentPath(chapterDir, journalPath, intent.PendingDir); err == nil {
			_ = os.RemoveAll(pendingDir)
			// Drop the now-empty snapshots container too, so a clean bundle carries no
			// recovery scaffolding.
			_ = os.Remove(filepath.Dir(pendingDir))
		}
	}
}

// removeStagingDebris deletes leftover .deepread-gen-* / .deepread-tmp-* files.
// The caller holds the bundle write lock, so any such file is abandoned.
func removeStagingDebris(docPath string) error {
	chapterDir := filepath.Dir(docPath)
	meta := bundle.MetaDir(docPath)
	var scan func(dir string, recursive bool) error
	scan = func(dir string, recursive bool) error {
		entries, err := os.ReadDir(dir)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		for _, entry := range entries {
			path := filepath.Join(dir, entry.Name())
			if entry.IsDir() {
				if recursive {
					if err := scan(path, true); err != nil {
						return err
					}
				}
				continue
			}
			for _, prefix := range stagingPrefixes {
				if strings.HasPrefix(entry.Name(), prefix) {
					if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
						return err
					}
					break
				}
			}
		}
		return nil
	}
	if err := scan(chapterDir, false); err != nil {
		return err
	}
	return scan(meta, true)
}

// sweepPendingSnapshotDirs removes abandoned .pending-* backup directories. It
// runs under the write lock, so no other process can still need them.
func sweepPendingSnapshotDirs(meta string) {
	root := filepath.Join(meta, pendingSnapshotDir)
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), ".pending-") {
			continue
		}
		_ = os.RemoveAll(filepath.Join(root, entry.Name()))
	}
	// Drop the empty container too; it only exists while a publish is in flight.
	_ = os.Remove(root)
}

// ---------------------------------------------------------------------------
// Atomic multi-file publish with rollback
// ---------------------------------------------------------------------------

type stagedArtifact struct {
	step   string
	path   string
	data   []byte
	mode   os.FileMode
	remove bool
}

// publishArtifacts stages every artifact, records a crash-recovery journal, and
// only then renames the staged files into place. Any failure restores the prior
// bytes byte-for-byte, and a killed process can restore them from the journal.
func publishArtifacts(docPath string, intent publishIntent, artifacts []stagedArtifact, hook CommitStepHook) error {
	type preparedArtifact struct {
		stagedArtifact
		previous  []byte
		existed   bool
		temp      string
		published bool
	}
	prepared := make([]preparedArtifact, 0, len(artifacts))
	createdDirs := map[string]bool{}
	chapterDir := filepath.Dir(docPath)
	meta := bundle.MetaDir(docPath)

	cleanup := func() {
		for i := range prepared {
			if prepared[i].temp != "" {
				_ = os.Remove(prepared[i].temp)
				prepared[i].temp = ""
			}
		}
	}
	rollback := func() {
		for i := len(prepared) - 1; i >= 0; i-- {
			item := &prepared[i]
			if item.temp != "" {
				_ = os.Remove(item.temp)
				item.temp = ""
			}
			if !item.published {
				continue
			}
			if item.existed {
				// Keep the original permission bits: a rollback must restore the
				// file exactly, not widen or narrow its mode.
				mode := item.mode
				if mode == 0 {
					mode = 0o644
				}
				_ = bundle.WriteFileAtomic(item.path, item.previous, mode)
			} else {
				_ = os.Remove(item.path)
			}
		}
		removeCreatedDirs(chapterDir, createdDirs)
	}

	if hook != nil {
		if err := hook(StepStage); err != nil {
			return fmt.Errorf("%w: staged generation discarded before publish", err)
		}
	}
	for _, artifact := range artifacts {
		item := preparedArtifact{stagedArtifact: artifact}
		previous, err := os.ReadFile(artifact.path)
		item.existed = err == nil
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			cleanup()
			removeCreatedDirs(chapterDir, createdDirs)
			return err
		}
		item.previous = previous
		if item.existed {
			item.mode = bundle.FilePerm(artifact.path)
		}
		if item.mode == 0 {
			item.mode = artifact.mode
		}
		if item.mode == 0 {
			item.mode = 0o644
		}
		if !artifact.remove {
			dir := filepath.Dir(artifact.path)
			if _, statErr := os.Stat(dir); errors.Is(statErr, fs.ErrNotExist) {
				if err := os.MkdirAll(dir, 0o755); err != nil {
					cleanup()
					removeCreatedDirs(chapterDir, createdDirs)
					return err
				}
				createdDirs[dir] = true
			} else if statErr != nil {
				cleanup()
				removeCreatedDirs(chapterDir, createdDirs)
				return statErr
			}
			temp, err := os.CreateTemp(dir, ".deepread-gen-*")
			if err != nil {
				cleanup()
				removeCreatedDirs(chapterDir, createdDirs)
				return err
			}
			item.temp = temp.Name()
			if _, err := temp.Write(artifact.data); err != nil {
				_ = temp.Close()
				cleanup()
				removeCreatedDirs(chapterDir, createdDirs)
				return err
			}
			if err := temp.Chmod(item.mode); err != nil {
				_ = temp.Close()
				cleanup()
				removeCreatedDirs(chapterDir, createdDirs)
				return err
			}
			if err := temp.Sync(); err != nil {
				_ = temp.Close()
				cleanup()
				removeCreatedDirs(chapterDir, createdDirs)
				return err
			}
			if err := temp.Close(); err != nil {
				cleanup()
				removeCreatedDirs(chapterDir, createdDirs)
				return err
			}
		}
		prepared = append(prepared, item)
	}

	// The journal is written before any live file moves, and the backups are
	// written before the journal so a crash can never leave a journal entry whose
	// backup was never captured for a file that was already renamed. All paths in
	// the journal are stored relative to chapterDir so recovery is strictly
	// contained inside the bundle even if the directory is copied or moved.
	intent.SchemaVersion = GenerationSchemaVersion
	intent.Root = ""
	pendingAbsDir := filepath.Join(meta, pendingSnapshotDir, fmt.Sprintf(".pending-r%d", intent.Revision))
	pendingRelDir, err := relIntentPath(chapterDir, pendingAbsDir)
	if err != nil {
		cleanup()
		removeCreatedDirs(chapterDir, createdDirs)
		return err
	}
	intent.PendingDir = pendingRelDir
	if strings.TrimSpace(intent.StartedAt) == "" {
		intent.StartedAt = time.Now().UTC().Format(time.RFC3339)
	}
	intent.CreatedDirs = make([]string, 0, len(createdDirs))
	for _, dir := range sortedKeys(createdDirs) {
		relDir, relErr := relIntentPath(chapterDir, dir)
		if relErr != nil {
			cleanup()
			removeCreatedDirs(chapterDir, createdDirs)
			return relErr
		}
		intent.CreatedDirs = append(intent.CreatedDirs, relDir)
	}
	intent.Entries = make([]publishIntentEntry, 0, len(prepared))
	snapshotAbsPaths := make([]string, len(prepared))
	for index := range prepared {
		item := &prepared[index]
		relTarget, relErr := relIntentPath(chapterDir, item.path)
		if relErr != nil {
			cleanup()
			removeCreatedDirs(chapterDir, createdDirs)
			return relErr
		}
		var relTemp string
		if strings.TrimSpace(item.temp) != "" {
			relTemp, relErr = relIntentPath(chapterDir, item.temp)
			if relErr != nil {
				cleanup()
				removeCreatedDirs(chapterDir, createdDirs)
				return relErr
			}
		}
		entry := publishIntentEntry{
			Step:    item.step,
			Path:    relTarget,
			Existed: item.existed,
			Remove:  item.remove,
			Perm:    uint32(item.mode.Perm()),
			Temp:    relTemp,
		}
		if item.existed {
			// A removed artifact is snapshotted too: recovery must be able to put
			// back a file the publish deleted.
			snapAbs := filepath.Join(pendingAbsDir, fmt.Sprintf("%03d.snapshot", index))
			relSnap, snapErr := relIntentPath(chapterDir, snapAbs)
			if snapErr != nil {
				cleanup()
				removeCreatedDirs(chapterDir, createdDirs)
				return snapErr
			}
			entry.Snapshot = relSnap
			snapshotAbsPaths[index] = snapAbs
		}
		intent.Entries = append(intent.Entries, entry)
	}
	for index := range prepared {
		item := &prepared[index]
		if snapshotAbsPaths[index] == "" {
			continue
		}
		if err := os.MkdirAll(pendingAbsDir, 0o755); err != nil {
			cleanup()
			removeCreatedDirs(chapterDir, createdDirs)
			return err
		}
		if err := bundle.WriteFileAtomic(snapshotAbsPaths[index], item.previous, 0o600); err != nil {
			cleanup()
			discardPublishIntent(chapterDir, meta, intent)
			removeCreatedDirs(chapterDir, createdDirs)
			return err
		}
	}
	if err := writePublishIntent(meta, intent); err != nil {
		cleanup()
		discardPublishIntent(chapterDir, meta, intent)
		removeCreatedDirs(chapterDir, createdDirs)
		return err
	}

	lastStep := ""
	for i := range prepared {
		item := &prepared[i]
		if hook != nil && item.step != lastStep {
			lastStep = item.step
			if err := hook(item.step); err != nil {
				if errors.Is(err, ErrAbandonPublish) {
					// A killed process leaves every file and the journal exactly as
					// they are: recovery is the next caller's job.
					return fmt.Errorf("%w: publish abandoned at %s", err, item.step)
				}
				rollback()
				discardPublishIntent(chapterDir, meta, intent)
				return fmt.Errorf("%w: generation publish aborted at %s", err, item.step)
			}
		}
		if item.remove {
			if err := os.Remove(item.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
				rollback()
				discardPublishIntent(chapterDir, meta, intent)
				return fmt.Errorf("publish %s %s: %w", item.step, item.path, err)
			}
			item.published = true
			continue
		}
		if err := os.Rename(item.temp, item.path); err != nil {
			rollback()
			discardPublishIntent(chapterDir, meta, intent)
			return fmt.Errorf("publish %s %s: %w", item.step, item.path, err)
		}
		item.temp = ""
		item.published = true
	}
	discardPublishIntent(chapterDir, meta, intent)
	return nil
}

// removeCreatedDirs deletes the directories a publish created, deepest first,
// and then any parent it emptied, stopping at root.
func removeCreatedDirs(root string, created map[string]bool) {
	root = filepath.Clean(root)
	dirs := make([]string, 0, len(created))
	for dir := range created {
		dirs = append(dirs, dir)
	}
	sort.Slice(dirs, func(i, j int) bool { return len(dirs[i]) > len(dirs[j]) })
	for _, dir := range dirs {
		for current := filepath.Clean(dir); current != root && strings.HasPrefix(current, root+string(os.PathSeparator)); current = filepath.Dir(current) {
			if err := os.Remove(current); err != nil {
				break
			}
		}
	}
}

// pruneAppliedMessages bounds the idempotency ledger. Recent messages are what a
// retrying client replays, so the newest entries are kept and older ones are
// dropped once the bound is exceeded.
func pruneAppliedMessages(messages []AppliedMessage) []AppliedMessage {
	if len(messages) <= maxAppliedMessages {
		return messages
	}
	return append([]AppliedMessage(nil), messages[len(messages)-maxAppliedMessages:]...)
}

// maxAppliedMessages bounds the per-chapter idempotency ledger.
const maxAppliedMessages = 64

func msgIDOf(applied *AppliedMessage) string {
	if applied == nil {
		return ""
	}
	return applied.MsgID
}

func indentedJSON(value any) ([]byte, error) {
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(raw, '\n'), nil
}
