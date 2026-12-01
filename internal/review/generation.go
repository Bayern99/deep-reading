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
// sidecar relative to the compiler-emitted generation snapshot.
type StatementDiff struct {
	Module   string `json:"module,omitempty"`
	Index    int    `json:"index"`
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
	record.Generation = generation
	recordBytes, err := indentedJSON(record)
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
	artifacts = append(artifacts, stagedArtifact{step: StepPublishSidecar, path: sidecarPath, data: sidecarBytes})
	if hadSidecar {
		artifacts = append(artifacts, stagedArtifact{step: StepPublishPrev, path: bundle.PrevViewPath(sidecarPath), data: previousSidecar})
	}
	artifacts = append(artifacts, stagedArtifact{step: StepPublishCitations, path: citationsPath, data: citationsBytes, remove: len(citationsBytes) == 0})
	if ledgerChanged {
		artifacts = append(artifacts, stagedArtifact{step: StepPublishLedger, path: ledgerPath, data: ledgerBytes})
	}
	artifacts = append(artifacts,
		stagedArtifact{step: StepPublishManifest, path: bundle.ManifestPath(docPath), data: manifestBytes},
		stagedArtifact{step: StepPublishRecord, path: RecordPath(docPath), data: recordBytes},
	)
	if err := publishArtifacts(artifacts, opts.Hook); err != nil {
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
		message := fmt.Sprintf("the v3 sidecar was modified outside deepread (recorded %s, on disk %s)", recorded, currentHash)
		if note != "" {
			message += "; " + note
		}
		return &ConflictError{
			Code:    "UPSTREAM_SIDECAR_CONFLICT",
			Path:    sidecarPath,
			Message: message,
			Hint:    "Keep the upstream edit and reconcile it into the record, or pass --force to overwrite the sidecar with the compiled record.",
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
			out = append(out, StatementDiff{
				Module: name, Index: actualIndex[name], Change: "changed",
				Expected: truncateSnippet(expectedByName[name]),
				Actual:   truncateSnippet(actualStatement),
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
			out = append(out, fmt.Sprintf("%s: changed at statement %d (expected %q, on disk %q)", item.Module, item.Index, item.Expected, item.Actual))
		case "removed":
			out = append(out, fmt.Sprintf("%s: removed from the sidecar (expected %q)", item.Module, item.Expected))
		case "added":
			out = append(out, fmt.Sprintf("%s: added outside deepread at statement %d (%q)", item.Module, item.Index, item.Actual))
		}
	}
	return out
}

func truncateSnippet(statement string) string {
	const limit = 240
	statement = strings.Join(strings.Fields(statement), " ")
	runes := []rune(statement)
	if len(runes) <= limit {
		return statement
	}
	return string(runes[:limit]) + "…"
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

func publishArtifacts(artifacts []stagedArtifact, hook CommitStepHook) error {
	type preparedArtifact struct {
		stagedArtifact
		previous  []byte
		existed   bool
		temp      string
		published bool
	}
	prepared := make([]preparedArtifact, 0, len(artifacts))
	createdDirs := map[string]bool{}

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
				_ = bundle.WriteFileAtomic(item.path, item.previous, 0o644)
			} else {
				_ = os.Remove(item.path)
			}
		}
		removeCreatedDirs(createdDirs)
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
			removeCreatedDirs(createdDirs)
			return err
		}
		item.previous = previous
		if !artifact.remove {
			dir := filepath.Dir(artifact.path)
			if _, statErr := os.Stat(dir); errors.Is(statErr, fs.ErrNotExist) {
				if err := os.MkdirAll(dir, 0o755); err != nil {
					cleanup()
					removeCreatedDirs(createdDirs)
					return err
				}
				createdDirs[dir] = true
			} else if statErr != nil {
				cleanup()
				removeCreatedDirs(createdDirs)
				return statErr
			}
			mode := artifact.mode
			if mode == 0 {
				mode = 0o644
				if item.existed {
					mode = bundle.FilePerm(artifact.path)
				}
			}
			temp, err := os.CreateTemp(dir, ".deepread-gen-*")
			if err != nil {
				cleanup()
				removeCreatedDirs(createdDirs)
				return err
			}
			item.temp = temp.Name()
			if _, err := temp.Write(artifact.data); err != nil {
				_ = temp.Close()
				cleanup()
				removeCreatedDirs(createdDirs)
				return err
			}
			if err := temp.Chmod(mode); err != nil {
				_ = temp.Close()
				cleanup()
				removeCreatedDirs(createdDirs)
				return err
			}
			if err := temp.Sync(); err != nil {
				_ = temp.Close()
				cleanup()
				removeCreatedDirs(createdDirs)
				return err
			}
			if err := temp.Close(); err != nil {
				cleanup()
				removeCreatedDirs(createdDirs)
				return err
			}
		}
		prepared = append(prepared, item)
	}

	lastStep := ""
	for i := range prepared {
		item := &prepared[i]
		if hook != nil && item.step != lastStep {
			lastStep = item.step
			if err := hook(item.step); err != nil {
				rollback()
				return fmt.Errorf("%w: generation publish aborted at %s", err, item.step)
			}
		}
		if item.remove {
			if err := os.Remove(item.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
				rollback()
				return err
			}
			item.published = true
			continue
		}
		if err := os.Rename(item.temp, item.path); err != nil {
			rollback()
			return err
		}
		item.temp = ""
		item.published = true
	}
	return nil
}

func removeCreatedDirs(created map[string]bool) {
	dirs := make([]string, 0, len(created))
	for dir := range created {
		dirs = append(dirs, dir)
	}
	sort.Slice(dirs, func(i, j int) bool { return len(dirs[i]) > len(dirs[j]) })
	for _, dir := range dirs {
		_ = os.Remove(dir)
	}
}

func indentedJSON(value any) ([]byte, error) {
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(raw, '\n'), nil
}
