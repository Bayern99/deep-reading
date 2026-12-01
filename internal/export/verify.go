package export

// Final-output verification shared by `deepread export` (the default release
// gate) and `deepread verify` (re-opening a published delivery). Every check
// reads the rendered HTML itself, so a delivery can be re-verified on a machine
// that has no bundle, and every failure names the chapter, module, block, or DOM
// id that produced it (ADR 0008 §11–§12).

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"deepread/internal/bundle"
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
}

// VerifyIssue is one structured final-output diagnostic.
type VerifyIssue struct {
	Code    string `json:"code"`
	Chapter string `json:"chapter,omitempty"`
	Module  string `json:"module,omitempty"`
	Block   string `json:"block,omitempty"`
	ID      string `json:"id,omitempty"`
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
	BookDir        string
	DocPath        string
	ProvenancePath string
	CompatUpstream bool
	Chapters       []VerifyChapter
	// FlagshipReviews maps a chapter key to the digest a review record pinned.
	FlagshipReviews map[string]string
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
	mode           string
	lang           string
	outPath        string
	externalAssets bool
	chapters       []VerifyChapter
	reviews        map[string]string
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
		reviews:        opts.FlagshipReviews,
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
	}
	if strings.TrimSpace(opts.BookDir) != "" {
		if err := verifyBookContext(opts.BookDir, &scope); err != nil {
			return VerifyReport{}, err
		}
	}
	if strings.TrimSpace(opts.DocPath) != "" {
		if err := verifyDocContext(opts.DocPath, &scope); err != nil {
			return VerifyReport{}, err
		}
	}
	return verifyRendered(rendered, scope)
}

// verifyBookContext re-checks the book-level contracts a published delivery
// depends on: clean-rule freshness and, when a review record exists, flagship
// review digests. A missing record is permitted before #34 lands.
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
	reviews, err := loadReviewRecord(bookDir)
	if err != nil {
		return err
	}
	if scope.reviews == nil {
		scope.reviews = reviews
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
		record, found, loadErr := review.Load(docPath)
		if loadErr != nil {
			return nil, loadErr
		}
		if !found {
			continue
		}
		tier := bundle.DefaultTierForRole(chapter.Role)
		if hasPlan && plan.ConfirmedByUser {
			if planned, ok := plan.TierFor(0, chapter.Index, chapter.StableID, chapter.Slug, chapter.Title); ok {
				tier = planned.Tier
			}
		}
		binding, bindErr := buildReviewBinding(docPath, record, tier == bundle.TierFlagship, []string{scope.lang},
			firstNonEmptyString(chapter.Slug, chapter.StableID))
		if bindErr != nil {
			return nil, bindErr
		}
		out = append(out, binding)
	}
	return out, nil
}

func verifyDocContext(docPath string, scope *verifyScope) error {
	snap, err := bundle.LoadDocSnapshot(docPath, "")
	if err != nil {
		return fmt.Errorf("verify --doc: %w", err)
	}
	fingerprint := inputFingerprint([]bundle.DocSnapshot{snap}, nil)
	if scope.provenance != nil && scope.provenance.InputFingerprint != "" && scope.provenance.InputFingerprint != fingerprint {
		return &VerificationError{
			Code:    CodeProvenanceMismatch,
			Message: fmt.Sprintf("the document bundle does not match the fingerprint recorded in run provenance (recorded %s, current %s)", scope.provenance.InputFingerprint, fingerprint),
			Hint:    "Re-export the delivery after re-preparing the bundle, or verify the HTML that was actually published.",
		}
	}
	record, found, err := review.Load(docPath)
	if err != nil {
		return fmt.Errorf("verify --doc: %w", err)
	}
	if !found {
		return nil
	}
	// A reviewed chapter must stay approved and semantically fresh for any
	// formal delivery; the flagship tier additionally requires the book-level
	// digest index, which verifyBookContext checks separately.
	binding, err := buildReviewBinding(docPath, record, true, []string{scope.lang}, "c01")
	if err != nil {
		return fmt.Errorf("verify --doc: %w", err)
	}
	scope.reviewBindings = append(scope.reviewBindings, binding)
	return nil
}

// buildReviewBinding validates one record against its live chapter and records
// the visible text the delivery must contain in every candidate language.
func buildReviewBinding(docPath string, record review.Record, requireApproved bool, langs []string, key string) (ReviewBinding, error) {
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
		Input:           review.Input{DocBytes: docBytes, Manifest: manifest, Blocks: blocks, ChapterDir: filepath.Dir(docPath)},
		RequireApproved: requireApproved,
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

// ReviewRecordPath is the book-level flagship review record (#34 hook).
func ReviewRecordPath(bookDir string) string {
	return filepath.Join(bookDir, ".deepread", "review-record.json")
}

// reviewRecord is the minimal #34 review-record contract the gate understands.
type reviewRecord struct {
	SchemaVersion int                               `json:"schemaVersion"`
	Chapters      map[string]reviewRecordChapterRef `json:"chapters"`
}

type reviewRecordChapterRef struct {
	Status string `json:"status,omitempty"`
	Digest string `json:"digest,omitempty"`
}

func loadReviewRecord(bookDir string) (map[string]string, error) {
	if strings.TrimSpace(bookDir) == "" {
		return nil, nil
	}
	raw, err := os.ReadFile(ReviewRecordPath(bookDir))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read review record: %w", err)
	}
	var record reviewRecord
	if err := json.Unmarshal(raw, &record); err != nil {
		return nil, fmt.Errorf("parse review record: %w", err)
	}
	out := make(map[string]string, len(record.Chapters))
	for key, chapter := range record.Chapters {
		out[key] = strings.TrimSpace(chapter.Digest)
	}
	return out, nil
}

// verifyRendered runs every final-output check against one rendered document.
func verifyRendered(rendered []byte, scope verifyScope) (VerifyReport, error) {
	scan, err := scanRenderedHTML(string(rendered), scope)
	if err != nil {
		return VerifyReport{}, fmt.Errorf("scan rendered HTML: %w", err)
	}
	issues := scan.issues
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
		Checks:       append([]string{}, FinalOutputChecks...),
		ChapterCount: len(scan.chapters),
		Provenance:   "absent",
		Issues:       issues,
	}
	if scope.provenance != nil {
		report.Provenance = "verified"
	}
	if len(issues) > 0 {
		return report, &VerificationError{
			Code:    issues[0].Code,
			Message: fmt.Sprintf("%d final-output check(s) failed; the delivery was not published", len(issues)),
			Hint:    "Repair each diagnostic and re-run `deepread export` (or `deepread verify` after editing the bundle).",
			Issues:  issues,
		}
	}
	return report, nil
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
	headers []string
}

type scanChapter struct {
	key       string
	slug      string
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
	scan.finish()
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
			key:  attrs["id"],
			slug: attrs["data-slug"],
			tier: attrs["data-tier"],
			role: attrs["data-role"],
			alts: map[string]bool{},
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
	if _, hidden := attrs["hidden"]; hidden || strings.EqualFold(attrs["aria-hidden"], "true") {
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
		s.tables = append(s.tables, scanTable{chapter: s.activeChapterKey(), module: s.activeModule()})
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
	// Empty reading faces and flagship review freshness.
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
		if tier != bundle.TierFlagship || len(s.scope.reviews) == 0 {
			continue
		}
		key := chapter.slug
		if key == "" {
			key = chapter.key
		}
		digest, recorded := s.scope.reviews[key]
		if !recorded {
			s.addIssue(VerifyIssue{
				Code: CodeStaleReviewRecord, Chapter: chapter.key, ID: key,
				Message: fmt.Sprintf("flagship chapter %q has no review record entry", key),
				Hint:    "Record the flagship review (status + digest) before publishing, or mark the chapter standard.",
			})
			continue
		}
		if expected := s.expectedContentHash(chapter.key); expected != "" && digest != "" && digest != expected {
			s.addIssue(VerifyIssue{
				Code: CodeStaleReviewRecord, Chapter: chapter.key, ID: key,
				Message: fmt.Sprintf("flagship chapter %q changed after review (recorded digest %s, current %s)", key, digest, expected),
				Hint:    "Re-run the flagship review and update .deepread/review-record.json before publishing.",
			})
		}
	}
	// Reviewed reading records: the mandatory qualification, the audited
	// calculation, and the primary-evidence figure must all sit on the default
	// visible reading path in the delivered language.
	for _, binding := range s.scope.reviewBindings {
		s.checkReviewBinding(binding)
	}
	// Banned generic key-value tables, unless the delivery is an explicit
	// upstream compatibility export.
	if !s.scope.compatUpstream {
		for _, table := range s.tables {
			if len(table.headers) != 2 {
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

func (s *htmlScan) expectedContentHash(prefix string) string {
	if s.scope.provenance == nil {
		return ""
	}
	for _, chapter := range s.scope.provenance.Chapters {
		if chapter.Prefix == prefix {
			return chapter.ContentHash
		}
	}
	return ""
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
			if key == chapter.key || key == chapter.slug {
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
	sort.Strings(langs[1:])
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
