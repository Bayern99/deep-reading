package export

// Final-output verification shared by `deepread export` (the default release
// gate) and `deepread verify` (re-opening a published delivery). Every check
// reads the rendered HTML itself, so a delivery can be re-verified on a machine
// that has no bundle, and every failure names the chapter, module, block, or DOM
// id that produced it (ADR 0008 §11–§12).

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"deepread/internal/bundle"
	"deepread/internal/design"
	"deepread/internal/ingest"
	"deepread/internal/review"
	"deepread/internal/view"

	xhtml "golang.org/x/net/html"
)

// Structured final-output codes. They are stable: an Agent branches on them.
const (
	CodeDuplicateDOMID       = "DUPLICATE_DOM_ID"
	CodeEmptyReadingFace     = "EMPTY_READING_FACE"
	CodeDanglingJump         = "DANGLING_JUMP"
	CodeUnboundClaim         = "UNBOUND_CLAIM"
	CodeInvisibleCitation    = "INVISIBLE_CITATION"
	CodeSyntheticHeadingLeak = "SYNTHETIC_HEADING_LEAK"
	CodeDownloaderWatermark  = "DOWNLOADER_WATERMARK"
	CodeGenericKVTable       = "GENERIC_KV_TABLE"
	CodeBrokenAsset          = "BROKEN_ASSET"
	CodeStaleReviewRecord    = "STALE_REVIEW_RECORD"
	CodeProvenanceMismatch   = "PROVENANCE_MISMATCH"
	// CodeRequiresNotVisible reports a required qualification that is absent
	// from the default visible reading path (ADR 0008 §8).
	CodeRequiresNotVisible = "REQUIRES_NOT_VISIBLE"
	// CodeCalculationNotVisible reports a derived value whose inputs, formula,
	// assumption, or recomputed result never reach the reader.
	CodeCalculationNotVisible = "CALCULATION_NOT_VISIBLE"
	// CodePrimaryMediaNotVisible reports a primary-evidence figure that is not
	// rendered on the default reading path.
	CodePrimaryMediaNotVisible = "PRIMARY_MEDIA_NOT_VISIBLE"
	// CodeChapterUnresolved reports a --doc verification that cannot bind its
	// document to any chapter of the delivery.
	CodeChapterUnresolved = "CHAPTER_UNRESOLVED"
	// CodeExternalResource reports a delivered element that would load a remote
	// origin, which breaks the offline single-file contract.
	CodeExternalResource = "EXTERNAL_RESOURCE_FORBIDDEN"
)

// FinalOutputChecks is the ordered list of checks the release gate runs. It is
// recorded in run provenance so a delivery states exactly what was verified.
var FinalOutputChecks = []string{
	"duplicate-dom-id",
	"empty-reading-face",
	"dangling-jump",
	"unbound-claim",
	"visible-citation-anchor",
	"synthetic-heading-language",
	"downloader-watermark",
	"generic-kv-table",
	"raster-asset-integrity",
	"flagship-review-freshness",
	"review-record-integrity",
	"review-visible-qualification",
	"provenance-integrity",
	"figure-geometry",
	"declarative-signal-integrity",
	"offline-resource-integrity",
}

// VerifyIssue is one structured final-output diagnostic.
type VerifyIssue struct {
	Code    string `json:"code"`
	Chapter string `json:"chapter,omitempty"`
	Module  string `json:"module,omitempty"`
	Block   string `json:"block,omitempty"`
	ID      string `json:"id,omitempty"`
	// Mark and Label pinpoint the exact figure mark (a tick, data label, hotspot,
	// edge label, …) and its text, so a geometry finding is a targeted edit.
	Mark    string `json:"mark,omitempty"`
	Label   string `json:"label,omitempty"`
	Claim   string `json:"claimId,omitempty"`
	Message string `json:"message"`
	Hint    string `json:"hint,omitempty"`
}

func (i VerifyIssue) String() string {
	location := make([]string, 0, 4)
	if i.Chapter != "" {
		location = append(location, "chapter="+i.Chapter)
	}
	if i.Module != "" {
		location = append(location, "module="+i.Module)
	}
	if i.Block != "" {
		location = append(location, "block="+i.Block)
	}
	if i.ID != "" {
		location = append(location, "id="+i.ID)
	}
	if i.Mark != "" {
		location = append(location, "mark="+i.Mark)
	}
	if i.Claim != "" {
		location = append(location, "claim="+i.Claim)
	}
	prefix := i.Code
	if len(location) > 0 {
		prefix += " [" + strings.Join(location, " ") + "]"
	}
	return prefix + ": " + i.Message
}

// VerifyReport is the deterministic result of one verification run.
type VerifyReport struct {
	Target       string            `json:"target"`
	OK           bool              `json:"ok"`
	CompatMode   string            `json:"compatMode"`
	Checks       []string          `json:"checks"`
	ChapterCount int               `json:"chapterCount"`
	Provenance   string            `json:"provenance"`
	Reviews      map[string]string `json:"reviews,omitempty"`
	Issues       []VerifyIssue     `json:"issues,omitempty"`
}

// VerificationError is the structured exit-3 rejection raised by the gate. It
// carries every offending diagnostic, never only the first, so one export run
// reports the whole repair surface.
type VerificationError struct {
	Code    string
	Message string
	Hint    string
	Issues  []VerifyIssue
}

func (e *VerificationError) Error() string {
	var out strings.Builder
	out.WriteString(e.Code + ": " + e.Message)
	for _, issue := range e.Issues {
		out.WriteString("\n- " + issue.String())
	}
	return out.String()
}

// ErrorCode lets the CLI map the gate onto its stable structured envelope.
func (e *VerificationError) ErrorCode() string { return e.Code }

// VerifyChapter is the plan routing the exporter (or an explicit --book) knows
// about a chapter. When empty, the gate reads role and tier from the HTML.
type VerifyChapter struct {
	Slug     string   `json:"slug,omitempty"`
	StableID string   `json:"stableId,omitempty"`
	Prefix   string   `json:"prefix,omitempty"`
	Role     string   `json:"role,omitempty"`
	Tier     string   `json:"tier"`
	Modules  []string `json:"modules,omitempty"`
}

// VerifyOptions carries the optional bundle context for `deepread verify`.
type VerifyOptions struct {
	BookDir string
	// DocPath is the single-document shorthand; DocPaths carries the repeatable
	// `--doc` form of a multi-document delivery, in export order.
	DocPath        string
	DocPaths       []string
	ProvenancePath string
	CompatUpstream bool
	Chapters       []VerifyChapter
}

// documentPaths returns every --doc input in export order.
func (o VerifyOptions) documentPaths() []string {
	out := make([]string, 0, len(o.DocPaths)+1)
	for _, path := range o.DocPaths {
		if strings.TrimSpace(path) != "" {
			out = append(out, path)
		}
	}
	if strings.TrimSpace(o.DocPath) != "" {
		out = append(out, o.DocPath)
	}
	return out
}

// ReviewBinding is one reviewed chapter's expectation for the gate: the exact
// qualification, calculation, and primary-figure text the default visible
// reading path must contain in the delivered language.
type ReviewBinding struct {
	Keys               []string                              `json:"keys"`
	Status             string                                `json:"status"`
	DefaultLang        string                                `json:"defaultLang,omitempty"`
	SemanticDigest     string                                `json:"semanticDigest,omitempty"`
	PresentationDigest string                                `json:"presentationDigest,omitempty"`
	Languages          map[string]review.VisibleExpectations `json:"languages,omitempty"`
}

// verifyScope is the exporter-internal form of the verification context.
type verifyScope struct {
	compatUpstream bool
	// publishing marks the export release gate (a staged document about to be
	// published) as opposed to a standalone re-verification of a live delivery.
	publishing bool
	// noJS records that the delivery ships without its constant runtime, so a
	// <noscript> fallback is the visible reading path.
	noJS           bool
	bookMode       bool
	mode           string
	lang           string
	outPath        string
	externalAssets bool
	chapters       []VerifyChapter
	reviewBindings []ReviewBinding
	provenance     *RunProvenance
}

// Verify re-opens one exported HTML delivery and re-runs the final-output gate.
func Verify(target string, opts VerifyOptions) (VerifyReport, error) {
	if strings.TrimSpace(target) == "" {
		return VerifyReport{}, fmt.Errorf("verify target is required")
	}
	rendered, err := os.ReadFile(target)
	if err != nil {
		return VerifyReport{}, err
	}
	scope := verifyScope{
		compatUpstream: opts.CompatUpstream,
		outPath:        target,
		chapters:       opts.Chapters,
	}
	provenancePath := strings.TrimSpace(opts.ProvenancePath)
	if provenancePath == "" {
		candidate := ProvenancePath(target)
		if _, statErr := os.Stat(candidate); statErr == nil {
			provenancePath = candidate
		}
	}
	if provenancePath != "" {
		provenance, err := ReadProvenance(provenancePath)
		if err != nil {
			return VerifyReport{}, err
		}
		scope.provenance = &provenance
		scope.compatUpstream = scope.compatUpstream || strings.EqualFold(provenance.CompatMode, "upstream")
		scope.externalAssets = provenance.ExportOptions.ExternalAssets
		scope.mode = provenance.ExportOptions.Mode
		scope.lang = provenance.ExportOptions.Lang
		scope.noJS = provenance.ExportOptions.NoJS
	}
	if scope.provenance == nil {
		// Without recorded export options the presence of the constant runtime
		// decides whether a <noscript> fallback is hidden, and the scan needs
		// that answer while it walks the document.
		scope.noJS = !strings.Contains(string(rendered), "<script")
	}
	// The document itself is scanned before the bundle contexts load, because
	// resolving a repeatable --doc to its chapter prefix needs the rendered
	// chapters (data-chapter / data-slug / data-stable-id) as evidence.
	scan, err := scanRenderedHTML(string(rendered), scope)
	if err != nil {
		return VerifyReport{}, fmt.Errorf("scan rendered HTML: %w", err)
	}
	if scope.mode == "" {
		scope.mode = scan.scope.mode
	}
	if scope.lang == "" {
		scope.lang = scan.scope.lang
	}
	if strings.TrimSpace(opts.BookDir) != "" {
		scope.bookMode = true
		if err := verifyBookContext(opts.BookDir, &scope); err != nil {
			return VerifyReport{}, err
		}
	}
	if docPaths := opts.documentPaths(); len(docPaths) > 0 {
		if err := verifyDocContext(docPaths, scan, &scope); err != nil {
			return VerifyReport{}, err
		}
	}
	scan.scope = scope
	scan.finish()
	return evaluateRendered(scan, rendered, scope)
}

// verifyBookContext re-checks the book-level contracts a published delivery
// depends on: clean-rule freshness and every per-chapter review record.
func verifyBookContext(bookDir string, scope *verifyScope) error {
	raw, err := os.ReadFile(filepath.Join(bookDir, "book.json"))
	if err != nil {
		return fmt.Errorf("verify --book: %w", err)
	}
	var metadata bookManifest
	if err := json.Unmarshal(raw, &metadata); err != nil {
		return fmt.Errorf("verify --book: parse book.json: %w", err)
	}
	if metadata.CleanRulesVersion != nil && *metadata.CleanRulesVersion < ingest.CurrentCleanRulesVersion {
		return fmt.Errorf("%w: book.json cleanRulesVersion=%d, current=%d", ErrStaleCleanRules, *metadata.CleanRulesVersion, ingest.CurrentCleanRulesVersion)
	}
	bindings, err := chapterReviewBindings(bookDir, metadata, scope)
	if err != nil {
		return err
	}
	scope.reviewBindings = append(scope.reviewBindings, bindings...)
	return nil
}

// chapterReviewBindings loads every per-chapter .deepread/review-record.json a
// book delivery carries and validates it against its own live chapter. A
// chapter without a record stays a legacy bundle and is not gated here.
func chapterReviewBindings(bookDir string, metadata bookManifest, scope *verifyScope) ([]ReviewBinding, error) {
	root, err := os.OpenRoot(bookDir)
	if err != nil {
		return nil, fmt.Errorf("verify --book: open book directory: %w", err)
	}
	defer root.Close()
	plan, hasPlan, planErr := bundle.ReadReadingPlanInRoot(root)
	if planErr != nil {
		return nil, planErr
	}
	var out []ReviewBinding
	for _, chapter := range metadata.Chapters {
		switch chapter.Role {
		case "cover", "promo", "section_divider":
			continue
		}
		docPath := filepath.Join(bookDir, filepath.FromSlash(chapter.DocPath))
		tier := bundle.DefaultTierForRole(chapter.Role)
		if hasPlan && plan.ConfirmedByUser {
			if planned, ok := plan.TierFor(0, chapter.Index, chapter.StableID, chapter.Slug, chapter.Title); ok {
				tier = planned.Tier
			}
		}
		if tier == bundle.TierExclude {
			continue
		}
		record, found, loadErr := review.Load(docPath)
		if loadErr != nil {
			return nil, loadErr
		}
		presentationSurface, briefErr := verifyChapterDesignBrief(docPath, record, found, tier == bundle.TierFlagship, scope.compatUpstream)
		if briefErr != nil {
			return nil, briefErr
		}
		if !found {
			continue
		}
		binding, bindErr := buildReviewBinding(docPath, record, tier == bundle.TierFlagship, []string{scope.lang},
			firstNonEmptyString(chapter.Slug, chapter.StableID), presentationSurface)
		if bindErr != nil {
			return nil, bindErr
		}
		out = append(out, binding)
	}
	return out, nil
}

// verifyDocContext binds every repeatable `--doc` input to its chapter in the
// delivery, checks the multi-document input fingerprint, and pins the chapter's
// reviewed reading path. A doc resolves to its prefix from run provenance, from
// book.json, or from the rendered chapter attributes, never from a hardcoded
// "c01".
func verifyDocContext(docPaths []string, scan *htmlScan, scope *verifyScope) error {
	snaps := make([]bundle.DocSnapshot, 0, len(docPaths))
	seen := map[string]bool{}
	for _, docPath := range docPaths {
		canonical, err := filepath.Abs(docPath)
		if err != nil {
			canonical = docPath
		}
		if seen[canonical] {
			continue
		}
		seen[canonical] = true
		snap, err := bundle.LoadDocSnapshot(docPath, "")
		if err != nil {
			return fmt.Errorf("verify --doc: %w", err)
		}
		snaps = append(snaps, snap)
	}
	if scope.provenance != nil && scope.provenance.InputFingerprint != "" {
		// A book export fingerprints its book.json alongside the chapters, while
		// an aggregated multi-document export fingerprints the documents only.
		// Both shapes are legitimate, so a delivery matches when either one does.
		candidates := []string{inputFingerprint(snaps, nil)}
		if bookRaw, ok := governingBookRaw(snaps); ok {
			candidates = append(candidates, inputFingerprint(snaps, bookRaw))
		}
		matched := false
		for _, candidate := range candidates {
			if candidate == scope.provenance.InputFingerprint {
				matched = true
				break
			}
		}
		if !matched {
			return &VerificationError{
				Code:    CodeProvenanceMismatch,
				Message: fmt.Sprintf("the --doc bundles do not match the fingerprint recorded in run provenance (recorded %s, current %s)", scope.provenance.InputFingerprint, candidates[0]),
				Hint:    "Pass every --doc of the delivery in export order, re-export the delivery after re-preparing the bundles, or verify the HTML that was actually published.",
			}
		}
	}
	for _, snap := range snaps {
		record, found, err := review.Load(snap.DocPath)
		if err != nil {
			return fmt.Errorf("verify --doc: %w", err)
		}
		isFlagship := docChapterIsFlagship(snap.DocPath, snap, scope.provenance)
		presentationSurface, briefErr := verifyChapterDesignBrief(snap.DocPath, record, found, isFlagship, scope.compatUpstream)
		if briefErr != nil {
			return briefErr
		}
		if !found {
			continue
		}
		prefix := resolveChapterPrefix(snap.DocPath, snap, scan, scope.provenance)
		if prefix == "" {
			return &VerificationError{
				Code:    CodeChapterUnresolved,
				Message: fmt.Sprintf("verify --doc: cannot bind %s to a chapter of this delivery", filepath.Base(snap.DocPath)),
				Hint:    "Pass the document's slug as --doc, verify with --book <book-dir>, or verify the HTML the bundle was exported into.",
			}
		}
		// A reviewed chapter must stay approved, semantically fresh, and
		// wording-fresh for any formal delivery.
		binding, err := buildReviewBinding(snap.DocPath, record, true, []string{scope.lang}, prefix, presentationSurface)
		if err != nil {
			return fmt.Errorf("verify --doc: %w", err)
		}
		scope.reviewBindings = append(scope.reviewBindings, binding)
	}
	return nil
}

// governingBookRaw reads the book.json that governs the first document, so the
// input fingerprint can reproduce a book export exactly.
func governingBookRaw(snaps []bundle.DocSnapshot) ([]byte, bool) {
	if len(snaps) == 0 {
		return nil, false
	}
	absolute, err := filepath.Abs(snaps[0].DocPath)
	if err != nil {
		absolute = snaps[0].DocPath
	}
	raw, err := os.ReadFile(filepath.Join(bookManifestDir(absolute), "book.json"))
	if err != nil {
		return nil, false
	}
	return raw, true
}

// resolveChapterPrefix binds one document to the chapter prefix it was exported
// as. Provenance and book.json are authoritative; the rendered chapter
// attributes are the fallback for a delivery verified without either.
func resolveChapterPrefix(docPath string, snap bundle.DocSnapshot, scan *htmlScan, provenance *RunProvenance) string {
	candidates := chapterIdentityCandidates(docPath, snap)
	if provenance != nil {
		for _, chapter := range provenance.Chapters {
			if chapter.Prefix == "" {
				continue
			}
			if identityMatches(candidates, chapter.Slug) || identityMatches(candidates, chapter.StableID) ||
				identityMatches(candidates, chapter.BundleID) {
				return chapter.Prefix
			}
		}
	}
	if scan == nil {
		return ""
	}
	for _, chapter := range scan.chapters {
		if identityMatches(candidates, chapter.slug) || identityMatches(candidates, chapter.stableID) {
			return chapter.key
		}
	}
	if len(scan.chapters) == 1 {
		return scan.chapters[0].key
	}
	// Last resort for an aggregated delivery whose chapters carry no routing:
	// bind the document to the one chapter that actually renders its prose.
	best, bestScore, ambiguous := "", 0, false
	for _, chapter := range scan.chapters {
		score := chapterDocumentScore(chapter, snap)
		switch {
		case score > bestScore:
			best, bestScore, ambiguous = chapter.key, score, false
		case score > 0 && score == bestScore:
			ambiguous = true
		}
	}
	if ambiguous {
		return ""
	}
	return best
}

// chapterDocumentScore counts the document blocks a rendered chapter actually
// shows, in either the original or the delivered language.
func chapterDocumentScore(chapter *scanChapter, snap bundle.DocSnapshot) int {
	visible := normalizeVisibleText(chapter.text.String())
	if visible == "" {
		return 0
	}
	score := 0
	for _, block := range bundle.ExtractBlocks(snap.DocBytes, snap.Manifest) {
		texts := []string{block.Text}
		if snap.Translation != nil {
			if entry, ok := snap.Translation.Entries[block.ID]; ok && entry.SourceHash == block.SourceHash {
				texts = append(texts, entry.Text)
			}
		}
		for _, candidate := range texts {
			normalized := normalizeVisibleText(candidate)
			if len([]rune(normalized)) < 12 {
				continue
			}
			if strings.Contains(visible, normalized) {
				score++
				break
			}
		}
	}
	return score
}

// chapterIdentityCandidates lists every identifier a document is known by: the
// book.json routing entry, the manifest bundle id, and the path components.
func chapterIdentityCandidates(docPath string, snap bundle.DocSnapshot) []string {
	seen := map[string]bool{}
	out := make([]string, 0, 6)
	add := func(value string) {
		value = strings.ToLower(strings.TrimSpace(value))
		if value == "" || seen[value] {
			return
		}
		seen[value] = true
		out = append(out, value)
	}
	add(snap.Manifest.BundleID)
	absolute, err := filepath.Abs(docPath)
	if err != nil {
		absolute = docPath
	}
	if metadata, ok := bookManifestFor(absolute); ok {
		bookDir := bookManifestDir(absolute)
		for _, chapter := range metadata.Chapters {
			entry := chapter.DocPath
			if !filepath.IsAbs(entry) {
				entry = filepath.Join(bookDir, filepath.FromSlash(entry))
			}
			if samePath(entry, absolute) {
				add(chapter.Slug)
				add(chapter.StableID)
			}
		}
	}
	base := strings.TrimSuffix(filepath.Base(docPath), filepath.Ext(docPath))
	add(base)
	parent := filepath.Base(filepath.Dir(docPath))
	add(parent)
	if index := strings.Index(parent, "-"); index > 0 && index+1 < len(parent) {
		if _, err := strconv.Atoi(parent[:index]); err == nil {
			add(parent[index+1:])
		}
	}
	return out
}

// bookManifestFor walks up from a document to the nearest book.json and returns
// its parsed chapter routing. A document outside a book is not an error.
func bookManifestFor(docPath string) (bookManifest, bool) {
	dir := filepath.Dir(docPath)
	for level := 0; level < 6; level++ {
		raw, err := os.ReadFile(filepath.Join(dir, "book.json"))
		if err == nil {
			var metadata bookManifest
			if json.Unmarshal(raw, &metadata) == nil {
				return metadata, true
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return bookManifest{}, false
}

// bookManifestDir returns the directory whose book.json governs docPath.
func bookManifestDir(docPath string) string {
	absolute, err := filepath.Abs(docPath)
	if err != nil {
		absolute = docPath
	}
	dir := filepath.Dir(absolute)
	for level := 0; level < 6; level++ {
		if _, err := os.Stat(filepath.Join(dir, "book.json")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return filepath.Dir(absolute)
}

func identityMatches(candidates []string, key string) bool {
	key = strings.ToLower(strings.TrimSpace(key))
	if key == "" {
		return false
	}
	for _, candidate := range candidates {
		if candidate == key {
			return true
		}
	}
	return false
}

// verifyChapterDesignBrief loads and validates a chapter's .deepread/design-brief.json
// when present, enforcing the same signature/claim and contrast rules as export
// and returning the brief's presentation surface for review digest verification.
func verifyChapterDesignBrief(docPath string, record review.Record, hasRecord, isFlagship, compat bool) (string, error) {
	brief, hasBrief, err := design.Load(docPath)
	if err != nil {
		return "", err
	}
	if !hasBrief {
		return "", nil
	}
	liveClaims := make([]string, 0, len(record.Claims))
	for _, claim := range record.Claims {
		liveClaims = append(liveClaims, claim.ID)
	}
	if err := design.Validate(brief, design.Options{
		Flagship:        isFlagship,
		LiveClaimIDs:    liveClaims,
		HasReviewRecord: hasRecord,
		CompatUpstream:  compat,
	}); err != nil {
		return "", err
	}
	return brief.PresentationSurface(), nil
}

// docChapterIsFlagship checks whether a --doc input was exported as a flagship
// chapter (from provenance or its governing book reading plan).
func docChapterIsFlagship(docPath string, snap bundle.DocSnapshot, provenance *RunProvenance) bool {
	candidates := chapterIdentityCandidates(docPath, snap)
	if provenance != nil {
		for _, chapter := range provenance.Chapters {
			if identityMatches(candidates, chapter.Slug) || identityMatches(candidates, chapter.StableID) ||
				identityMatches(candidates, chapter.BundleID) {
				return chapter.Tier == bundle.TierFlagship
			}
		}
	}
	if metadata, ok := bookManifestFor(docPath); ok {
		bookDir := bookManifestDir(docPath)
		if root, err := os.OpenRoot(bookDir); err == nil {
			defer root.Close()
			if plan, hasPlan, err := bundle.ReadReadingPlanInRoot(root); err == nil && hasPlan && plan.ConfirmedByUser {
				for _, chapter := range metadata.Chapters {
					entry := chapter.DocPath
					if !filepath.IsAbs(entry) {
						entry = filepath.Join(bookDir, filepath.FromSlash(entry))
					}
					if samePath(entry, docPath) {
						if planned, ok := plan.TierFor(0, chapter.Index, chapter.StableID, chapter.Slug, chapter.Title); ok {
							return planned.Tier == bundle.TierFlagship
						}
					}
				}
			}
		}
	}
	return false
}

// buildReviewBinding validates one record against its live chapter and records
// the visible text the delivery must contain in every candidate language.
func buildReviewBinding(docPath string, record review.Record, requireApproved bool, langs []string, key, presentationSurface string) (ReviewBinding, error) {
	docBytes, err := os.ReadFile(docPath)
	if err != nil {
		return ReviewBinding{}, err
	}
	manifest, _, err := bundle.LoadManifest(docPath, docBytes)
	if err != nil {
		return ReviewBinding{}, err
	}
	blocks := bundle.ExtractBlocks(docBytes, manifest)
	report, err := review.Validate(record, review.ValidateOptions{
		Input:               review.Input{DocBytes: docBytes, Manifest: manifest, Blocks: blocks, ChapterDir: filepath.Dir(docPath)},
		RequireApproved:     requireApproved,
		Lang:                firstNonEmptyString(langs...),
		PresentationSurface: presentationSurface,
	})
	if err != nil {
		return ReviewBinding{}, err
	}
	declared := record.DeclaredLangs()
	if len(declared) == 0 {
		declared = []string{record.PrimaryLang()}
	}
	candidates := make([]string, 0, len(langs)+len(declared))
	for _, candidate := range langs {
		if strings.TrimSpace(candidate) != "" {
			candidates = append(candidates, strings.TrimSpace(candidate))
		}
	}
	for _, candidate := range declared {
		if strings.TrimSpace(candidate) != "" {
			candidates = append(candidates, strings.TrimSpace(candidate))
		}
	}
	seen := map[string]bool{}
	languages := map[string]review.VisibleExpectations{}
	for _, candidate := range candidates {
		if seen[candidate] {
			continue
		}
		seen[candidate] = true
		languages[candidate] = review.Expectations(record, candidate, blocks, report.Computed)
	}
	keys := make([]string, 0, 3)
	for _, candidate := range []string{key, record.ChapterID} {
		if strings.TrimSpace(candidate) != "" {
			keys = append(keys, candidate)
		}
	}
	defaultLang := ""
	if len(langs) > 0 {
		defaultLang = strings.TrimSpace(langs[0])
	}
	if defaultLang == "" {
		defaultLang = record.PrimaryLang()
	}
	return ReviewBinding{
		Keys:               keys,
		Status:             report.Status,
		DefaultLang:        defaultLang,
		SemanticDigest:     report.SemanticDigest,
		PresentationDigest: report.PresentationDigest,
		Languages:          languages,
	}, nil
}

// verifyRendered runs every final-output check against one rendered document.
func verifyRendered(rendered []byte, scope verifyScope) (VerifyReport, error) {
	scan, err := scanRenderedHTML(string(rendered), scope)
	if err != nil {
		return VerifyReport{}, fmt.Errorf("scan rendered HTML: %w", err)
	}
	scan.scope = scope
	scan.finish()
	return evaluateRendered(scan, rendered, scope)
}

// evaluateRendered turns one completed scan into the report and the structured
// rejection the gate raises.
func evaluateRendered(scan *htmlScan, rendered []byte, scope verifyScope) (VerifyReport, error) {
	issues := append([]VerifyIssue(nil), scan.issues...)
	issues = append(issues, figureGeometryIssues(rendered)...)
	issues = append(issues, signalIntegrityIssues(rendered)...)
	issues = append(issues, externalResourceIssues(rendered)...)
	if scope.provenance != nil {
		actual := bundle.SHA256Hex(rendered)
		if recorded := strings.TrimSpace(scope.provenance.HTMLSHA256); recorded != "" && recorded != actual {
			issues = append(issues, VerifyIssue{
				Code:    CodeProvenanceMismatch,
				ID:      "htmlSha256",
				Message: fmt.Sprintf("run provenance records htmlSha256=%s but the published file hashes to %s", recorded, actual),
				Hint:    "The delivered HTML was edited or replaced after export, or the provenance file belongs to another build.",
			})
		}
		for _, chapter := range scope.provenance.Chapters {
			if chapter.Prefix == "" {
				continue
			}
			if _, ok := scan.byPrefix[chapter.Prefix]; !ok {
				issues = append(issues, VerifyIssue{
					Code:    CodeProvenanceMismatch,
					Chapter: chapter.Prefix,
					ID:      chapter.Prefix,
					Message: fmt.Sprintf("run provenance records chapter %q (prefix %s) that the document does not contain", chapter.StableID, chapter.Prefix),
					Hint:    "The provenance file belongs to a different delivery.",
				})
			}
		}
	}
	compatMode := "strict"
	if scope.compatUpstream {
		compatMode = "upstream"
	}
	report := VerifyReport{
		Target:       scope.outPath,
		OK:           len(issues) == 0,
		CompatMode:   compatMode,
		Checks:       reportChecks(scope),
		ChapterCount: len(scan.chapters),
		Provenance:   "absent",
		Issues:       issues,
	}
	if scope.provenance != nil {
		report.Provenance = "verified"
	}
	if len(issues) > 0 {
		message := fmt.Sprintf("%d final-output check(s) failed", len(issues))
		hint := "Repair each diagnostic and re-run `deepread verify`."
		if scope.publishing {
			message += "; the delivery was not published"
			hint = "Repair each diagnostic and re-run `deepread export`."
		}
		return report, &VerificationError{
			Code:    issues[0].Code,
			Message: message,
			Hint:    hint,
			Issues:  issues,
		}
	}
	return report, nil
}

// reportChecks reports exactly the check set the delivery claims. When run
// provenance records the release scope the two lists must never disagree, and
// clean-rule freshness is only reported when the run actually covers it.
func reportChecks(scope verifyScope) []string {
	if scope.provenance != nil && len(scope.provenance.ValidationScope.Checks) > 0 {
		return append([]string{}, scope.provenance.ValidationScope.Checks...)
	}
	checks := append([]string{}, FinalOutputChecks...)
	if scope.bookMode {
		checks = append(checks, "clean-rules-version")
	}
	return checks
}

// ---------------------------------------------------------------------------
// HTML scan
// ---------------------------------------------------------------------------

type scanIDScope struct {
	chapter string
	module  string
}

type scanJump struct {
	kind    string
	target  string
	chapter string
	module  string
}

type scanImage struct {
	chapter string
	src     string
	alt     string
	labels  map[string]string
}

type scanTable struct {
	chapter string
	module  string
	genui   bool
	headers []string
}

type scanChapter struct {
	key       string
	slug      string
	stableID  string
	tier      string
	role      string
	modules   int
	proseText int
	assets    int
	text      strings.Builder
	alts      map[string]bool
}

type scanAnchor struct {
	chapter string
	module  string
	id      string
	hidden  bool
	text    strings.Builder
}

type openFrame struct {
	tag       string
	chapter   *scanChapter
	module    string
	hidden    bool
	prose     bool
	genui     bool
	proseFace bool
	inactive  bool
	header    bool
	deferred  bool
	citation  *scanAnchor
	generated bool
	lang      string
}

type htmlScan struct {
	scope    verifyScope
	chapters []*scanChapter
	byPrefix map[string]*scanChapter
	ids      map[string][]scanIDScope
	blocks   map[string]bool
	jumps    []scanJump
	images   []scanImage
	tables   []scanTable
	anchors  []*scanAnchor
	issues   []VerifyIssue

	frames      []openFrame
	template    int
	skip        int
	proseDepth  int
	paragraph   strings.Builder
	headerCell  strings.Builder
	headerTable int
}

func scanRenderedHTML(rendered string, scope verifyScope) (*htmlScan, error) {
	scan := &htmlScan{
		scope:       scope,
		byPrefix:    map[string]*scanChapter{},
		ids:         map[string][]scanIDScope{},
		blocks:      map[string]bool{},
		headerTable: -1,
	}
	tokenizer := xhtml.NewTokenizer(strings.NewReader(rendered))
	for {
		tokenType := tokenizer.Next()
		if tokenType == xhtml.ErrorToken {
			if err := tokenizer.Err(); err != nil && err != io.EOF {
				return nil, err
			}
			break
		}
		switch tokenType {
		case xhtml.StartTagToken, xhtml.SelfClosingTagToken:
			token := tokenizer.Token()
			scan.startElement(&token, tokenType == xhtml.SelfClosingTagToken)
		case xhtml.EndTagToken:
			scan.endElement(tokenizer.Token().Data)
		case xhtml.TextToken:
			scan.text(string(tokenizer.Text()))
		}
	}
	return scan, nil
}

func attrMap(token *xhtml.Token) map[string]string {
	attrs := make(map[string]string, len(token.Attr))
	for _, attr := range token.Attr {
		attrs[attr.Key] = attr.Val
	}
	return attrs
}

func hasClass(attrs map[string]string, name string) bool {
	for _, class := range strings.Fields(attrs["class"]) {
		if class == name {
			return true
		}
	}
	return false
}

func (s *htmlScan) activeChapter() *scanChapter {
	for i := len(s.frames) - 1; i >= 0; i-- {
		if s.frames[i].chapter != nil {
			return s.frames[i].chapter
		}
	}
	return nil
}

func (s *htmlScan) activeChapterID() string {
	if chapter := s.activeChapter(); chapter != nil {
		return chapter.key
	}
	return ""
}

func (s *htmlScan) activeChapterKey() string {
	if chapter := s.activeChapter(); chapter != nil {
		if chapter.slug != "" {
			return chapter.slug
		}
		return chapter.key
	}
	return ""
}

func (s *htmlScan) activeModule() string {
	for i := len(s.frames) - 1; i >= 0; i-- {
		if s.frames[i].module != "" {
			return s.frames[i].module
		}
	}
	return ""
}

func (s *htmlScan) hidden() bool {
	for i := len(s.frames) - 1; i >= 0; i-- {
		if s.frames[i].hidden {
			return true
		}
	}
	return false
}

// inGeneratedHeading reports whether the current text sits inside a synthetic
// (prepare-generated) section heading.
func (s *htmlScan) inGeneratedHeading() bool {
	for i := len(s.frames) - 1; i >= 0; i-- {
		if s.frames[i].generated {
			return true
		}
		if strings.HasPrefix(s.frames[i].tag, "h") && len(s.frames[i].tag) == 2 {
			return false
		}
	}
	return false
}

func (s *htmlScan) inactive() bool {
	for i := len(s.frames) - 1; i >= 0; i-- {
		if s.frames[i].inactive {
			return true
		}
	}
	return false
}

func (s *htmlScan) deferred() bool {
	for i := len(s.frames) - 1; i >= 0; i-- {
		if s.frames[i].deferred {
			return true
		}
	}
	return false
}

// inGenUISurface reports whether the cursor sits inside an editorial GenUI
// surface (a `.dr-face-genui` panel or a `.dr-module` section). Only those
// surfaces are subject to the banned generic key-value table rule.
func (s *htmlScan) inGenUISurface() bool {
	for i := len(s.frames) - 1; i >= 0; i-- {
		if s.frames[i].genui {
			return true
		}
	}
	return false
}

// inProseSurface reports whether the cursor sits inside immutable original or
// translated prose, which the editorial rules can never rewrite and therefore
// must never reject.
func (s *htmlScan) inProseSurface() bool {
	for i := len(s.frames) - 1; i >= 0; i-- {
		if s.frames[i].proseFace {
			return true
		}
	}
	return false
}

// proseSurfaceClass reports a container that renders immutable prose: the
// reading face, its per-section prose wrapper, the original/translated prose
// layers, and citation previews.
func proseSurfaceClass(class string) bool {
	for _, name := range strings.Fields(class) {
		switch name {
		case "dr-sec-prose", "dr-face-read", "dr-orig", "dr-translated", "dr-orig-full", "dr-orig-inline", "dr-preview":
			return true
		}
		if strings.HasPrefix(name, "dr-orig-") || strings.HasPrefix(name, "dr-translated-") {
			return true
		}
	}
	return false
}

// genuiSurfaceClass reports a container that renders the editorial GenUI face.
func genuiSurfaceClass(class string) bool {
	for _, name := range strings.Fields(class) {
		switch name {
		case "dr-face-genui", "dr-module", "dr-inline-module", "dr-module-body":
			return true
		}
	}
	return false
}

// hiddenClassNames are the utility classes the reader CSS renders invisible
// (screen-reader text, the collapsed inline original, and empty placeholders).
var hiddenClassNames = []string{
	"sr-only", "visually-hidden", "dr-sr-only", "dr-visually-hidden",
	"dr-orig-inline", "dr-inline-empty", "dr-hidden", "dr-synthetic-placeholder",
}

var (
	hiddenStyleRE = regexp.MustCompile(`(?i)(?:display\s*:\s*none|visibility\s*:\s*hidden|opacity\s*:\s*0(?:\.0*)?\s*(?:;|"|$)|font-size\s*:\s*0(?:\.0*)?(?:px|em|rem|%)?\s*(?:;|"|$)|clip-path\s*:\s*inset\(|text-indent\s*:\s*-999)`)
	hiddenSizeRE  = regexp.MustCompile(`(?i)(?:width\s*:\s*0(?:\.0*)?(?:px|em|rem|%)?\s*(?:;|"|$)|height\s*:\s*0(?:\.0*)?(?:px|em|rem|%)?\s*(?:;|"|$))`)
)

// styleHidesContent reports an inline style that removes an element from the
// rendered reading path.
func styleHidesContent(style string) bool {
	if strings.TrimSpace(style) == "" {
		return false
	}
	if hiddenStyleRE.MatchString(style) {
		return true
	}
	return len(hiddenSizeRE.FindAllString(style, -1)) >= 2
}

// hiddenByClassName reports the reader utility class that renders an element
// invisible, if any.
func hiddenByClassName(attrs map[string]string) string {
	if strings.TrimSpace(attrs["class"]) == "" {
		return ""
	}
	for _, name := range hiddenClassNames {
		if hasClass(attrs, name) {
			return name
		}
	}
	return ""
}

// classHidesContent reports a utility class that is invisible in this reading
// mode. The inline original gloss is display:none except in bilingual mode,
// where it is the visible carrier of the original prose.
func classHidesContent(className, mode string) bool {
	if className == "" {
		return false
	}
	if className == "dr-orig-inline" && mode == bundle.ReadModeBilingual {
		return false
	}
	return true
}

func (s *htmlScan) addIssue(issue VerifyIssue) { s.issues = append(s.issues, issue) }

func (s *htmlScan) startElement(token *xhtml.Token, selfClosing bool) {
	tag := token.Data
	attrs := attrMap(token)
	if tag == "script" || tag == "style" {
		s.skip++
	}
	if tag == "template" {
		s.template++
	}
	inert := s.template > 0
	frame := openFrame{tag: tag, lang: attrs["lang"], generated: attrs["data-synthetic-heading"] != "" || attrs["data-generated"] != ""}
	if tag == "html" {
		if s.scope.mode == "" {
			s.scope.mode = attrs["data-lang-mode"]
		}
		if s.scope.lang == "" {
			s.scope.lang = attrs["lang"]
		}
	}
	if !inert {
		if id := attrs["id"]; id != "" {
			scope := scanIDScope{chapter: s.activeChapterKey(), module: s.activeModule()}
			s.ids[id] = append(s.ids[id], scope)
		}
		if blockID := attrs["data-block-id"]; blockID != "" {
			s.blocks[blockID] = true
		}
	}
	if tag == "article" && !inert && attrs["id"] != "" {
		chapter := &scanChapter{
			key:      attrs["id"],
			slug:     attrs["data-slug"],
			stableID: firstNonEmptyString(attrs["data-stable-id"], attrs["data-stableid"]),
			tier:     attrs["data-tier"],
			role:     attrs["data-role"],
			alts:     map[string]bool{},
		}
		s.chapters = append(s.chapters, chapter)
		s.byPrefix[chapter.key] = chapter
		frame.chapter = chapter
	}
	if tag == "section" && !inert && hasClass(attrs, "dr-module") {
		module := attrs["id"]
		module = strings.TrimPrefix(module, s.activeChapterID()+"-g-")
		frame.module = module
		if chapter := s.activeChapter(); chapter != nil {
			chapter.modules++
		}
	}
	class := attrs["class"]
	if strings.Contains(class, "dr-orig") && s.scope.mode == bundle.ReadModeTranslated {
		frame.inactive = true
	}
	if strings.Contains(class, "dr-translated") && s.scope.mode == bundle.ReadModeOriginal {
		frame.inactive = true
	}
	if genuiSurfaceClass(class) || strings.EqualFold(attrs["data-face-panel"], "genui") {
		frame.genui = true
	}
	if proseSurfaceClass(class) {
		frame.proseFace = true
	}
	if _, hidden := attrs["hidden"]; hidden || strings.EqualFold(attrs["aria-hidden"], "true") {
		frame.hidden = true
	}
	if styleHidesContent(attrs["style"]) || classHidesContent(hiddenByClassName(attrs), s.scope.mode) {
		frame.hidden = true
	}
	// A <noscript> fallback is hidden precisely when the constant runtime is
	// enabled; only an explicit --no-js delivery reads it.
	if tag == "noscript" && !s.scope.noJS {
		frame.hidden = true
	}
	// Deferred content (a collapsed disclosure, a hover card, a preview pane)
	// is present in the DOM but is not the default reading path (ADR 0008 §8).
	if tag == "details" || strings.Contains(class, "dr-preview") || attrs["data-popover"] != "" ||
		strings.EqualFold(attrs["data-disclosure"], "collapsed") {
		frame.deferred = true
	}
	switch tag {
	case "p", "li", "td", "th", "dd", "blockquote", "h2", "h3", "h4":
		frame.prose = true
	}
	if tag == "th" && !inert {
		frame.header = true
		if len(s.tables) > 0 {
			s.headerTable = len(s.tables) - 1
			s.headerCell.Reset()
		}
	}
	if tag == "table" && !inert {
		// The banned generic key-value rule is an editorial GenUI rule. A table
		// inside the immutable original or translated prose can never be fixed
		// by the author, so it is always exempt.
		inGenUI := frame.genui || s.inGenUISurface()
		inProse := frame.proseFace || s.inProseSurface() || s.deferred()
		s.tables = append(s.tables, scanTable{
			chapter: s.activeChapterKey(),
			module:  s.activeModule(),
			genui:   inGenUI && !inProse,
		})
	}
	if tag == "img" && !inert {
		s.images = append(s.images, scanImage{chapter: s.activeChapterKey(), src: attrs["src"], alt: attrs["alt"], labels: attrs})
		if chapter := s.activeChapter(); chapter != nil {
			chapter.assets++
			if alt := strings.TrimSpace(attrs["alt"]); alt != "" && !s.hidden() && !s.inactive() && !s.deferred() {
				chapter.alts[alt] = true
			}
		}
	}
	if tag == "a" && !inert && (hasClass(attrs, "dr-source-chip") || hasClass(attrs, "dr-citation-reverse")) {
		anchor := &scanAnchor{
			chapter: s.activeChapterKey(),
			module:  s.activeModule(),
			id:      attrs["href"],
			hidden:  s.hidden() || frame.hidden,
		}
		frame.citation = anchor
		s.anchors = append(s.anchors, anchor)
	}
	for _, kind := range []string{"data-jump-target", "data-origin"} {
		if target := attrs[kind]; target != "" {
			s.jumps = append(s.jumps, scanJump{kind: kind, target: strings.TrimPrefix(target, "#"), chapter: s.activeChapterKey(), module: s.activeModule()})
		}
	}
	if blockID := attrs["data-jump-block"]; blockID != "" {
		s.jumps = append(s.jumps, scanJump{kind: "block", target: blockID, chapter: s.activeChapterKey(), module: s.activeModule()})
	}
	if chapterKey := attrs["data-jump-chapter"]; chapterKey != "" {
		s.jumps = append(s.jumps, scanJump{kind: "chapter", target: chapterKey, chapter: s.activeChapterKey(), module: s.activeModule()})
	}
	if tag == "a" && strings.HasPrefix(attrs["href"], "#") {
		if target := strings.TrimPrefix(attrs["href"], "#"); target != "" {
			s.jumps = append(s.jumps, scanJump{kind: "href", target: target, chapter: s.activeChapterKey(), module: s.activeModule()})
		}
	}
	if frame.prose {
		s.proseDepth++
	}
	if selfClosing || isVoidElement(tag) {
		return
	}
	s.frames = append(s.frames, frame)
}

func (s *htmlScan) endElement(tag string) {
	switch tag {
	case "script", "style":
		if s.skip > 0 {
			s.skip--
		}
	case "template":
		if s.template > 0 {
			s.template--
		}
	}
	for i := len(s.frames) - 1; i >= 0; i-- {
		if s.frames[i].tag != tag {
			continue
		}
		frame := s.frames[i]
		s.frames = s.frames[:i]
		if frame.prose {
			s.proseDepth--
			if s.proseDepth <= 0 {
				s.proseDepth = 0
				s.flushParagraph()
			}
		}
		if frame.header {
			s.closeHeaderCell()
		}
		if frame.citation != nil {
			s.finishAnchor(frame.citation)
		}
		return
	}
}

func (s *htmlScan) closeHeaderCell() {
	if s.headerTable >= 0 && s.headerTable < len(s.tables) {
		s.tables[s.headerTable].headers = append(s.tables[s.headerTable].headers, strings.TrimSpace(s.headerCell.String()))
	}
	s.headerCell.Reset()
	s.headerTable = -1
}

func (s *htmlScan) finishAnchor(anchor *scanAnchor) {
	if anchor.hidden {
		s.addIssue(VerifyIssue{
			Code:    CodeInvisibleCitation,
			Chapter: anchor.chapter,
			Module:  anchor.module,
			ID:      anchor.id,
			Message: fmt.Sprintf("citation anchor %q is hidden in the %s reading face", anchor.id, s.scope.mode),
			Hint:    "A citation must stay visible in every exported language mode; do not hide it behind a decorative collapse.",
		})
		return
	}
	if strings.TrimSpace(anchor.text.String()) == "" {
		s.addIssue(VerifyIssue{
			Code:    CodeInvisibleCitation,
			Chapter: anchor.chapter,
			Module:  anchor.module,
			ID:      anchor.id,
			Message: fmt.Sprintf("citation anchor %q has no visible label", anchor.id),
			Hint:    "Give every citation and back-link visible text naming its target.",
		})
	}
}

func isVoidElement(tag string) bool {
	switch tag {
	case "area", "base", "br", "col", "embed", "hr", "img", "input", "link", "meta", "param", "source", "track", "wbr":
		return true
	}
	return false
}

func (s *htmlScan) flushParagraph() {
	text := strings.Join(strings.Fields(s.paragraph.String()), " ")
	s.paragraph.Reset()
	if text == "" {
		return
	}
	if ingest.HasDownloaderWatermark(text) {
		s.addIssue(VerifyIssue{
			Code:    CodeDownloaderWatermark,
			Chapter: s.activeChapterKey(),
			Message: fmt.Sprintf("the delivery still shows a downloader/pirate watermark: %q", truncateForMessage(text, 120)),
			Hint:    "Re-ingest the source with the current cleaner so the watermark paragraph never enters the bundle.",
		})
	}
}

func truncateForMessage(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	return text[:limit] + "…"
}

func (s *htmlScan) text(raw string) {
	if s.template > 0 || s.skip > 0 {
		return
	}
	if s.headerTable >= 0 {
		s.headerCell.WriteString(raw)
	}
	for i := len(s.frames) - 1; i >= 0; i-- {
		if s.frames[i].citation != nil {
			s.frames[i].citation.text.WriteString(raw)
			break
		}
	}
	visible := strings.TrimSpace(raw) != ""
	if s.proseDepth > 0 {
		s.paragraph.WriteString(raw)
	}
	if !visible {
		return
	}
	chapter := s.activeChapter()
	if chapter != nil && !s.inactive() && !s.hidden() && !s.deferred() {
		chapter.text.WriteString(raw)
		chapter.text.WriteString(" ")
	}
	if chapter != nil && s.proseDepth > 0 && !s.inactive() && !s.hidden() {
		chapter.proseText += len([]rune(strings.Join(strings.Fields(raw), "")))
	}
	if s.scope.mode == bundle.ReadModeOriginal && s.inGeneratedHeading() && leaksSyntheticHeading(raw) {
		s.addIssue(VerifyIssue{
			Code:    CodeSyntheticHeadingLeak,
			Chapter: s.activeChapterKey(),
			Module:  s.activeModule(),
			Message: fmt.Sprintf("the English original face shows the target-language synthetic heading %q", strings.TrimSpace(raw)),
			Hint:    "Re-run `deepread prepare` so a generated anchor is rendered as an empty anchor in the original branch.",
		})
	}
}

// leaksSyntheticHeading reports a generated section marker carrying Han text,
// which may only ever appear in the target-language branch.
func leaksSyntheticHeading(text string) bool {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" || !strings.Contains(trimmed, "§") {
		return false
	}
	han, latin := 0, 0
	for _, r := range trimmed {
		switch {
		case unicode.Is(unicode.Han, r):
			han++
		case r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z':
			latin++
		}
	}
	return han > 0 && latin == 0
}

func (s *htmlScan) tierFor(chapter *scanChapter) string {
	tier := strings.TrimSpace(chapter.tier)
	for _, planned := range s.scope.chapters {
		matches := planned.Prefix != "" && planned.Prefix == chapter.key
		if !matches && planned.Slug != "" && chapter.slug != "" {
			matches = planned.Slug == chapter.slug
		}
		if !matches && planned.StableID != "" && chapter.slug != "" {
			matches = planned.StableID == chapter.slug
		}
		if matches && strings.TrimSpace(planned.Tier) != "" {
			tier = planned.Tier
		}
	}
	if tier == "" {
		tier = bundle.TierStandard
	}
	return tier
}

func (s *htmlScan) finish() {
	// Duplicate DOM ids, including the chapter/module that owns each copy.
	for id, scopes := range s.ids {
		if len(scopes) < 2 {
			continue
		}
		issue := VerifyIssue{
			Code:    CodeDuplicateDOMID,
			ID:      id,
			Message: fmt.Sprintf("DOM id %q appears %d times in the document", id, len(scopes)),
			Hint:    "Give every router popover, module, and block anchor a chapter-scoped unique id.",
		}
		if len(scopes) > 0 {
			issue.Chapter = scopes[0].chapter
			issue.Module = scopes[0].module
		}
		s.addIssue(issue)
	}
	// Dangling jumps, dead back-links, and unbound claim targets.
	for _, jump := range s.jumps {
		switch jump.kind {
		case "block":
			if !s.blocks[jump.target] {
				s.addIssue(VerifyIssue{
					Code: CodeDanglingJump, Chapter: jump.chapter, Module: jump.module, Block: jump.target,
					Message: fmt.Sprintf("citation jumps to block %q, which the reading face does not contain", jump.target),
					Hint:    "Re-cite a live block id from `deepread blocks`, or remove the stale citation record.",
				})
			}
		case "chapter":
			if _, ok := s.byPrefix[jump.target]; !ok {
				s.addIssue(VerifyIssue{
					Code: CodeUnboundClaim, Chapter: jump.chapter, Module: jump.module, ID: jump.target,
					Message: fmt.Sprintf("citation names chapter %q, which the document does not contain", jump.target),
					Hint:    "A claim target that cannot be bound to a live chapter must be re-bound or removed.",
				})
			}
		default:
			if s.ids[jump.target] != nil {
				continue
			}
			code := CodeDanglingJump
			message := fmt.Sprintf("%s target %q does not exist in the document", jump.kind, jump.target)
			hint := "Re-render the navigation graph so every jump and back-link has a live target."
			if looksLikeModuleTarget(jump.target) {
				code = CodeUnboundClaim
				message = fmt.Sprintf("citation target %q has no live GenUI module to bind to", jump.target)
				hint = "The claim record cites a statement that no longer exists; restore the module or re-bind the citation."
			}
			s.addIssue(VerifyIssue{Code: code, Chapter: jump.chapter, Module: jump.module, ID: jump.target, Message: message, Hint: hint})
		}
	}
	// Empty reading faces and flagship review freshness. The per-chapter
	// .deepread/review-record.json is the only review SSOT: a flagship chapter
	// that carries a record must still be fresh, and a chapter without one stays
	// a legacy bundle.
	for _, chapter := range s.chapters {
		tier := s.tierFor(chapter)
		if tier == bundle.TierReadOnly || tier == bundle.TierExclude {
			continue
		}
		if chapter.modules == 0 && chapter.proseText == 0 && chapter.assets == 0 {
			s.addIssue(VerifyIssue{
				Code:    CodeEmptyReadingFace,
				Chapter: chapter.key,
				ID:      chapter.key,
				Message: fmt.Sprintf("chapter %q (%s) renders no reading prose and no GenUI module", chapter.key, tier),
				Hint:    "Restore the chapter prose or compile the chapter out of scope; a formal delivery may not ship an empty reading face.",
			})
		}
		if tier != bundle.TierFlagship {
			continue
		}
		binding, ok := s.bindingForChapter(chapter)
		if !ok {
			continue
		}
		key := chapter.slug
		if key == "" {
			key = chapter.key
		}
		if binding.Status != review.StatusFresh {
			s.addIssue(VerifyIssue{
				Code:    CodeStaleReviewRecord,
				Chapter: chapter.key,
				ID:      key,
				Message: fmt.Sprintf("flagship chapter %q has a review record in status %q; a formal delivery requires a fresh approval", key, binding.Status),
				Hint:    "Re-review the chapter (facts and wording) and re-sign .deepread/review-record.json before publishing.",
			})
		}
	}
	// Reviewed reading records: the mandatory qualification, the audited
	// calculation, and the primary-evidence figure must all sit on the default
	// visible reading path in the delivered language.
	for _, binding := range s.scope.reviewBindings {
		s.checkReviewBinding(binding)
	}
	// Banned generic key-value tables inside the editorial GenUI surface, unless
	// the delivery is an explicit upstream compatibility export. Tables rendered
	// from the immutable original or translated prose are never scanned: their
	// wording cannot be edited by the author.
	if !s.scope.compatUpstream {
		for _, table := range s.tables {
			if !table.genui || len(table.headers) != 2 {
				continue
			}
			if view.GenericKVTablePair(table.headers[0], table.headers[1]) {
				s.addIssue(VerifyIssue{
					Code: CodeGenericKVTable, Chapter: table.chapter, Module: table.module,
					Message: fmt.Sprintf("published banned two-column key-value table %q/%q", table.headers[0], table.headers[1]),
					Hint:    "Compare real subjects on meaningful dimensions, or use a mechanism, chart, timeline, or annotated quote.",
				})
			}
		}
	}
	// Raster asset integrity.
	for _, image := range s.images {
		if issue := s.imageIssue(image); issue != nil {
			s.addIssue(*issue)
		}
	}
}

// bindingForChapter returns the live review binding that describes a chapter.
func (s *htmlScan) bindingForChapter(chapter *scanChapter) (ReviewBinding, bool) {
	for _, binding := range s.scope.reviewBindings {
		for _, key := range binding.Keys {
			if key != "" && (key == chapter.key || key == chapter.slug || key == chapter.stableID) {
				return binding, true
			}
		}
	}
	return ReviewBinding{}, false
}

func (s *htmlScan) imageIssue(image scanImage) *VerifyIssue {
	// Runtime-hydrated and lightbox placeholder images legitimately carry no
	// static src: the single constant runtime fills them from the shared inline
	// payload or the clicked target.
	for _, attribute := range []string{"data-img-hash", "data-lightbox-image", "data-src", "data-lazy-src"} {
		if _, ok := image.labels[attribute]; ok {
			return nil
		}
	}
	location := VerifyIssue{Chapter: image.chapter, ID: image.src}
	src := strings.TrimSpace(image.src)
	if src == "" {
		// The renderer intentionally drops an unsafe destination (javascript:,
		// data:text/html, inline SVG) and leaves the alt text; that is a
		// neutralized reference, not a broken asset.
		return nil
	}
	if strings.HasPrefix(strings.ToLower(src), "data:") {
		if _, payload, ok := strings.Cut(src, ","); !ok || strings.TrimSpace(payload) == "" {
			location.Code = CodeBrokenAsset
			location.Message = "an inlined data: image carries an empty payload"
			location.Hint = "Re-export so the raster bytes are embedded, or use --external-assets."
			return &location
		}
		return nil
	}
	if strings.HasPrefix(strings.ToLower(src), "blob:") || strings.HasPrefix(strings.ToLower(src), "file:") {
		location.Code = CodeBrokenAsset
		location.Message = fmt.Sprintf("image source %q is not an offline-safe asset", src)
		location.Hint = "Only data: or relative assets are permitted in an offline delivery."
		return &location
	}
	if s.scope.externalAssets && s.scope.outPath != "" && !strings.Contains(src, "://") {
		resolved := filepath.Join(filepath.Dir(s.scope.outPath), filepath.FromSlash(src))
		if info, err := os.Stat(resolved); err != nil || !info.Mode().IsRegular() {
			location.Code = CodeBrokenAsset
			location.Message = fmt.Sprintf("external image %q is missing beside the exported HTML", src)
			location.Hint = "Re-export with --external-assets so the asset directory is refreshed."
			return &location
		}
	}
	return nil
}

// looksLikeModuleTarget reports whether a DOM id names a chapter module anchor
// (cNN-g-<statement>) or a claim module target.
func looksLikeModuleTarget(id string) bool {
	if !strings.Contains(id, "-g-") {
		return false
	}
	return strings.HasPrefix(id, "c")
}

// chapterForBinding resolves the rendered chapter a review binding describes.
func (s *htmlScan) chapterForBinding(binding ReviewBinding) *scanChapter {
	for _, chapter := range s.chapters {
		for _, key := range binding.Keys {
			if key == "" {
				continue
			}
			if key == chapter.key || key == chapter.slug || key == chapter.stableID {
				return chapter
			}
		}
	}
	return nil
}

// checkReviewBinding verifies the reviewed reading path of one chapter. It
// passes when any candidate language's expectations are fully visible, so a
// bilingual or originally-read delivery is judged in its own language.
func (s *htmlScan) checkReviewBinding(binding ReviewBinding) {
	chapter := s.chapterForBinding(binding)
	if chapter == nil {
		if len(binding.Keys) == 0 {
			return
		}
		s.addIssue(VerifyIssue{
			Code: CodeStaleReviewRecord, ID: binding.Keys[0],
			Message: fmt.Sprintf("reviewed chapter %q has a review record but is absent from the delivery", binding.Keys[0]),
			Hint:    "Compile the reviewed chapter into the delivery or remove its stale record.",
		})
		return
	}
	langs := make([]string, 0, len(binding.Languages))
	if binding.DefaultLang != "" {
		langs = append(langs, binding.DefaultLang)
	}
	for lang := range binding.Languages {
		if lang != binding.DefaultLang {
			langs = append(langs, lang)
		}
	}
	if len(langs) > 1 {
		sort.Strings(langs[1:])
	}
	visible := normalizeVisibleText(chapter.text.String())
	var defaultIssues []VerifyIssue
	for index, lang := range langs {
		expectations, ok := binding.Languages[lang]
		if !ok {
			continue
		}
		issues := reviewVisibilityIssues(chapter, visible, expectations)
		if len(issues) == 0 {
			return
		}
		if index == 0 {
			defaultIssues = issues
		}
	}
	s.issues = append(s.issues, defaultIssues...)
}

// reviewVisibilityIssues lists the reviewed text the default path does not show.
func reviewVisibilityIssues(chapter *scanChapter, visible string, expectations review.VisibleExpectations) []VerifyIssue {
	var issues []VerifyIssue
	add := func(code, id, message string) {
		issues = append(issues, VerifyIssue{Code: code, Chapter: chapter.key, ID: id, Message: message,
			Hint: "Render the reviewed record on the default reading path; a collapsed disclosure, hover card, or tooltip does not satisfy the review contract."})
	}
	for _, text := range expectations.Qualifications {
		if !strings.Contains(visible, normalizeVisibleText(text)) {
			add(CodeRequiresNotVisible, firstNonEmptyID(text), fmt.Sprintf("required qualification %q is not on the default visible reading path", truncateForMessage(text, 80)))
		}
	}
	for _, text := range expectations.CalculationInputs {
		if !strings.Contains(visible, normalizeVisibleText(text)) {
			add(CodeCalculationNotVisible, "inputs", fmt.Sprintf("reported calculation input %q is not visible", text))
		}
	}
	for _, text := range expectations.CalculationFormulas {
		if !strings.Contains(visible, normalizeVisibleText(text)) {
			add(CodeCalculationNotVisible, "formula", fmt.Sprintf("calculation formula %q is not visible", truncateForMessage(text, 80)))
		}
	}
	for _, text := range expectations.CalculationResults {
		if !strings.Contains(visible, normalizeVisibleText(text)) {
			add(CodeCalculationNotVisible, "result", fmt.Sprintf("recomputed result %q is not visible", text))
		}
	}
	for _, text := range expectations.Assumptions {
		if !strings.Contains(visible, normalizeVisibleText(text)) {
			add(CodeCalculationNotVisible, "assumption", fmt.Sprintf("assumption %q is not visible", truncateForMessage(text, 80)))
		}
	}
	for _, alt := range expectations.PrimaryMediaAlts {
		if !chapter.alts[alt] {
			add(CodePrimaryMediaNotVisible, firstNonEmptyID(alt), fmt.Sprintf("primary-evidence figure %q is not on the default visible reading path", truncateForMessage(alt, 80)))
		}
	}
	return issues
}

func firstNonEmptyID(text string) string {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return ""
	}
	if index := strings.IndexFunc(trimmed, func(r rune) bool { return unicode.IsSpace(r) }); index > 0 {
		return trimmed[:index]
	}
	return trimmed
}

func normalizeVisibleText(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

// ---------------------------------------------------------------------------
// Offline resource integrity
// ---------------------------------------------------------------------------

// remoteResourceElements are the delivered elements that can load a resource.
// A prose <a href="https://…"> hyperlink is never in this set: it is a link the
// reader chooses to follow, not a subresource the document fetches on open.
var remoteResourceElements = map[string]bool{
	"img": true, "image": true, "script": true, "iframe": true, "frame": true,
	"object": true, "embed": true, "link": true, "source": true, "video": true,
	"audio": true, "track": true, "use": true,
}

// remoteResourceAttributes are the attributes that name a subresource.
var remoteResourceAttributes = map[string]bool{
	"src": true, "href": true, "xlink:href": true, "srcset": true,
	"poster": true, "data": true, "formaction": true,
}

// externalResourceIssues proves the delivery is self-contained: no image, frame,
// frame document, stylesheet, or guessed SVG <use> may reach a remote origin, so
// opening the single offline file never triggers a network request (and never
// reports the reader's reading habits to a third party).
func externalResourceIssues(rendered []byte) []VerifyIssue {
	if !bytes.Contains(rendered, []byte(":")) && !bytes.Contains(rendered, []byte("//")) {
		return nil
	}
	doc, err := xhtml.Parse(bytes.NewReader(rendered))
	if err != nil {
		return nil
	}
	issues := make([]VerifyIssue, 0)
	var walk func(node *xhtml.Node)
	walk = func(node *xhtml.Node) {
		if node.Type == xhtml.ElementNode {
			name := strings.ToLower(node.Data)
			for _, attr := range node.Attr {
				key := strings.ToLower(attr.Key)
				if key == "style" {
					for _, rawURL := range extractStyleURLs(attr.Val) {
						if isRemoteResourceURL(rawURL) {
							issues = append(issues, VerifyIssue{Code: CodeExternalResource, ID: name, Mark: "style",
								Message: fmt.Sprintf("the delivery loads the remote resource %q from <%s style>", truncateForMessage(rawURL, 120), name),
								Hint:    "A delivery is one offline file: inline the asset, or remove the remote reference."})
						}
					}
					continue
				}
				if !remoteResourceElements[name] || !remoteResourceAttributes[key] {
					continue
				}
				if key == "srcset" {
					for _, candidate := range strings.Split(attr.Val, ",") {
						fields := strings.Fields(candidate)
						if len(fields) > 0 && isRemoteResourceURL(fields[0]) {
							issues = append(issues, VerifyIssue{Code: CodeExternalResource, ID: name, Mark: key,
								Message: fmt.Sprintf("the delivery loads the remote resource %q from <%s %s>", truncateForMessage(fields[0], 120), name, key),
								Hint:    "A delivery is one offline file: inline the asset, or remove the remote reference."})
						}
					}
					continue
				}
				if !isRemoteResourceURL(attr.Val) {
					continue
				}
				issues = append(issues, VerifyIssue{Code: CodeExternalResource, ID: name, Mark: key,
					Message: fmt.Sprintf("the delivery loads the remote resource %q from <%s %s>", truncateForMessage(attr.Val, 120), name, key),
					Hint:    "A delivery is one offline file: inline the asset, or remove the remote reference."})
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(doc)
	return issues
}

// extractStyleURLs returns every argument inside url(...) in an inline style.
func extractStyleURLs(style string) []string {
	var out []string
	lower := strings.ToLower(style)
	for pos := 0; pos < len(lower); {
		at := strings.Index(lower[pos:], "url(")
		if at < 0 {
			break
		}
		start := pos + at + len("url(")
		end := strings.IndexByte(lower[start:], ')')
		if end < 0 {
			break
		}
		raw := strings.TrimSpace(style[start : start+end])
		raw = strings.Trim(raw, `"'`)
		if raw != "" {
			out = append(out, raw)
		}
		pos = start + end + 1
	}
	return out
}

// isRemoteResourceURL reports whether a subresource URL leaves the delivery.
// Same-document fragments (#id), inline data: payloads, and relative paths stay
// inside the file; http(s):, protocol-relative //host, and every other scheme
// (ftp:, ws:, …) do not. ASCII tab/CR/LF are stripped before scheme parsing to
// match the WHATWG URL parser (preventing ht&#9;tps:// bypasses).
func isRemoteResourceURL(value string) bool {
	cleaned := strings.Map(func(r rune) rune {
		if r == '\t' || r == '\n' || r == '\r' {
			return -1
		}
		return r
	}, value)
	trimmed := strings.TrimLeftFunc(cleaned, func(r rune) bool { return r <= ' ' })
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "data:") || strings.HasPrefix(lower, "#") {
		return false
	}
	if strings.HasPrefix(lower, "//") {
		return true
	}
	if at := strings.Index(lower, ":"); at > 0 {
		scheme := lower[:at]
		for _, r := range scheme {
			if !(r == '+' || r == '-' || r == '.' || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')) {
				return false
			}
		}
		return true
	}
	return false
}
