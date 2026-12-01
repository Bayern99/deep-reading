// Package review implements the Reviewed Reading Record: one versioned claim
// single source of truth per chapter that the deterministic Go compiler turns
// into a Mark Go Go v3 sidecar, a bidirectional citation map, and the reviewed
// reader (ADR 0008 §4, §8, §9).
//
// The record is the editable layer. It never rewrites the immutable original
// prose, never carries agent-authored JavaScript, and never lets a rendering
// decision justify a fact: evidence binds a claim to a live source block by
// content-addressed hash, and every derived value is recomputed here with exact
// rational arithmetic.
package review

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"deepread/internal/bundle"
)

// SchemaVersion is the record contract version written by this package.
const SchemaVersion = 1

// FileName is the per-chapter record file inside the bundle's .deepread dir.
const FileName = "review-record.json"

// Claim kinds. A derived value may only ever be KindComputed; marking it
// reported is a hard rejection (COMPUTED_MARKED_REPORTED).
const (
	KindReported   = "reported"
	KindQuote      = "quote"
	KindAttributed = "attributed"
	KindInferred   = "inferred"
	KindComputed   = "computed"
)

// Review verdicts.
const (
	VerdictApproved      = "approved"
	VerdictNeedsRevision = "needs_revision"
	VerdictRejected      = "rejected"
)

// Review freshness states reported by Validate. A semantic change invalidates
// the review; a presentation-only change is reported without blocking.
const (
	StatusUnreviewed        = "unreviewed"
	StatusFresh             = "fresh"
	StatusStaleSemantic     = "stale_semantic"
	StatusStalePresentation = "stale_presentation"
	StatusNotApproved       = "not_approved"
)

// MaxVisualReviewRounds caps the independent presentation-only visual review
// loop. Three rounds is enough to converge a chapter look; beyond that the
// problem is editorial, not visual.
const MaxVisualReviewRounds = 3

// Path item kinds.
const (
	PathClaim       = "claim"
	PathRelation    = "relation"
	PathComparison  = "comparison"
	PathTimeline    = "timeline"
	PathCalculation = "calculation"
	PathMedia       = "media"
	PathGroup       = "group"
)

// Relation kinds.
const (
	RelationQualification = "qualification"
	RelationCausal        = "causal"
	RelationTemporal      = "temporal"
	RelationComparison    = "comparison"
)

// Media roles and dispositions.
const (
	MediaPrimaryEvidence = "primary_evidence"
	MediaSupporting      = "supporting"
	MediaDecorative      = "decorative"
	MediaChartSource     = "chart_source"
	MediaPortrait        = "portrait"

	DispositionKeepOnPath     = "keep_on_path"
	DispositionKeepSupporting = "keep_supporting"
	DispositionOmitWithReason = "omit_with_reason"
)

// Visibility of a path item. A required qualification may only live on the
// default visible reading path; a collapsed or hover-only placement is rejected.
const (
	VisibilityDefault   = "default"
	VisibilityCollapsed = "collapsed"
	VisibilityHover     = "hover"
)

// Record is the complete per-chapter Reviewed Reading Record.
type Record struct {
	SchemaVersion int           `json:"schemaVersion"`
	ChapterID     string        `json:"chapterId,omitempty"`
	Langs         []string      `json:"langs,omitempty"`
	Evidence      []Evidence    `json:"evidence"`
	Claims        []Claim       `json:"claims"`
	Path          []PathItem    `json:"path"`
	Relations     []Relation    `json:"relations"`
	Calculations  []Calculation `json:"calculations"`
	Media         []Media       `json:"media"`
	Expressions   []Expression  `json:"expressions"`
	// Graphics declares the editorial graphics of the chapter: Plot, Diagram,
	// AnnotatedImage, and faithful metric tables. They reference claims only; the
	// compiler decides every coordinate and label position (ADR 0008 §1).
	Graphics []Graphic `json:"graphics,omitempty"`
	// Signals declares the chapter's declarative interactions (highlight,
	// select, step, predict, sort/filter, voice, scenario/probe). They reference
	// live claims only and compile into data attributes plus an inert JSON
	// payload for the one constant runtime (ADR 0008 S5; #38).
	Signals []Signal `json:"signals,omitempty"`
	Reviews []Review `json:"reviews"`
	// VisualReviews records the presentation-only review loop. A visual verdict
	// approves a chapter look, not a fact: it carries the presentation digest it
	// observed and never touches the semantic digest.
	VisualReviews []VisualReview `json:"visualReviews,omitempty"`
	// Layout is the chapter's Studio layout expression: the ordered container
	// primitives (opener, spread, margin, split, steps) that organize the
	// claim-bound blocks and choose how much module chrome they carry. It is
	// presentation only — it enters the presentation digest, references live
	// claim ids, and can never introduce a fact (ADR 0008 §1, §6; #36).
	Layout []LayoutBlock `json:"layout,omitempty"`
	// Generation records the last immutable compilation generation: the exact
	// mirror hash of the compiler-emitted v3 sidecar, the applied message ids
	// for idempotent replay, and the per-claim review fingerprints that a later
	// partial revision may preserve without re-review.
	Generation *Generation `json:"generation,omitempty"`
}

// Evidence binds one claim to one live source block, an optional byte range and
// excerpt digest, or an original chapter image asset.
type Evidence struct {
	ID          string     `json:"id"`
	ChapterID   string     `json:"chapterId,omitempty"`
	BlockID     string     `json:"blockId,omitempty"`
	SourceHash  string     `json:"sourceHash,omitempty"`
	ByteRange   *ByteRange `json:"byteRange,omitempty"`
	ExcerptHash string     `json:"excerptHash,omitempty"`
	Excerpt     string     `json:"excerpt,omitempty"`
	Occurrence  int        `json:"occurrence,omitempty"`
	AssetPath   string     `json:"assetPath,omitempty"`
	AssetSHA256 string     `json:"assetSha256,omitempty"`
	FigureIndex int        `json:"figureIndex,omitempty"`
}

// ByteRange is a UTF-8 byte span inside the note-stripped document text.
type ByteRange struct {
	Start int `json:"start"`
	End   int `json:"end"`
}

// Claim is one evidenced statement and the meaning it is allowed to carry.
type Claim struct {
	ID            string   `json:"id"`
	Kind          string   `json:"kind"`
	Evidence      []string `json:"evidence"`
	Meaning       Meaning  `json:"meaning"`
	Requires      []string `json:"requires,omitempty"`
	Module        string   `json:"module,omitempty"`
	ModuleHeading string   `json:"moduleHeading,omitempty"`
}

// Meaning is the semantic payload a review approves. Changing any field here
// invalidates the review (stale_semantic); changing only wording does not.
type Meaning struct {
	Subject        string  `json:"subject,omitempty"`
	Event          string  `json:"event,omitempty"`
	Period         string  `json:"period,omitempty"`
	EventYear      string  `json:"eventYear,omitempty"`
	TargetYear     string  `json:"targetYear,omitempty"`
	PublishedYear  string  `json:"publishedYear,omitempty"`
	Unit           string  `json:"unit,omitempty"`
	Geography      string  `json:"geography,omitempty"`
	GeographyLevel string  `json:"geographyLevel,omitempty"`
	Definition     string  `json:"definition,omitempty"`
	Denominator    string  `json:"denominator,omitempty"`
	Baseline       string  `json:"baseline,omitempty"`
	Precision      string  `json:"precision,omitempty"`
	Certainty      string  `json:"certainty,omitempty"`
	Value          *Number `json:"value,omitempty"`
}

// Number is a structured numeric value; Amount is an exact decimal or rational
// literal so big.Rat can recompute it without floating point. UnitLabels carries
// the reviewed per-language unit wording, so a translated delivery never prints
// an English unit inside Chinese prose.
type Number struct {
	Amount     string            `json:"amount"`
	Unit       string            `json:"unit,omitempty"`
	Baseline   *Baseline         `json:"baseline,omitempty"`
	UnitLabels map[string]string `json:"unitLabels,omitempty"`
}

// Baseline names the denominator a value is measured against.
type Baseline struct {
	Amount string `json:"amount,omitempty"`
	Unit   string `json:"unit,omitempty"`
	Label  string `json:"label,omitempty"`
}

// PathItem is one ordered step of the default reading flow.
type PathItem struct {
	ID            string   `json:"id"`
	Kind          string   `json:"kind"`
	Heading       string   `json:"heading,omitempty"`
	Section       string   `json:"section,omitempty"`
	ClaimIDs      []string `json:"claimIds,omitempty"`
	RelationID    string   `json:"relationId,omitempty"`
	CalculationID string   `json:"calculationId,omitempty"`
	MediaID       string   `json:"mediaId,omitempty"`
	TitleID       string   `json:"titleId,omitempty"`
	Visibility    string   `json:"visibility,omitempty"`
}

// Relation is a named, ordered relationship between claims.
type Relation struct {
	ID   string   `json:"id"`
	Kind string   `json:"kind"`
	From []string `json:"from"`
	To   []string `json:"to"`
	Axis *Axis    `json:"axis,omitempty"`
	Note string   `json:"note,omitempty"`
}

// Axis declares the shared dimensions a comparison is allowed to plot.
type Axis struct {
	Metric         string `json:"metric,omitempty"`
	Unit           string `json:"unit,omitempty"`
	GeographyLevel string `json:"geographyLevel,omitempty"`
	Period         string `json:"period,omitempty"`
	Definition     string `json:"definition,omitempty"`
	Denominator    string `json:"denominator,omitempty"`
	Baseline       string `json:"baseline,omitempty"`
}

// Calculation is one whitelisted rational arithmetic record. Every value is
// recomputed deterministically in Go; a declared expected display that differs
// from the recomputed one rejects the delivery.
type Calculation struct {
	ID              string      `json:"id"`
	ClaimID         string      `json:"claimId"`
	Op              string      `json:"op"`
	Inputs          []CalcInput `json:"inputs"`
	Unit            string      `json:"unit,omitempty"`
	Assumption      Assumption  `json:"assumption"`
	Precision       int         `json:"precision"`
	Rounding        string      `json:"rounding,omitempty"`
	ExpectedDisplay string      `json:"expectedDisplay,omitempty"`
}

// CalcInput is one operand: a claim/evidence/calculation reference, a literal
// amount, its unit, and the role the operator requires.
type CalcInput struct {
	Ref      string    `json:"ref,omitempty"`
	Amount   string    `json:"amount,omitempty"`
	Unit     string    `json:"unit,omitempty"`
	Role     string    `json:"role,omitempty"`
	Baseline *Baseline `json:"baseline,omitempty"`
	Label    string    `json:"label,omitempty"`
}

// Assumption is the explicit conditional a derived value depends on. One id may
// only ever be reused with a dimensionally compatible unit
// (CALC_ASSUMPTION_UNIT_CONFLICT).
type Assumption struct {
	ID   string `json:"id,omitempty"`
	Text string `json:"text,omitempty"`
	Unit string `json:"unit,omitempty"`
}

// Media accounts for one original chapter image.
type Media struct {
	ID          string `json:"id"`
	AssetPath   string `json:"assetPath"`
	AssetSHA256 string `json:"assetSha256,omitempty"`
	Role        string `json:"role"`
	Disposition string `json:"disposition"`
	Target      string `json:"target,omitempty"`
	Reason      string `json:"reason,omitempty"`
}

// Expression is the multilingual wording of one record id. Slots such as
// {{calc:k1}} and {{claim:c1}} are resolved from Go-computed values, so a
// corrected figure updates every language at once.
type Expression struct {
	ID    string                    `json:"id"`
	Langs map[string]ExpressionText `json:"langs"`
}

// ExpressionText is one language's rendering of an id.
type ExpressionText struct {
	Text     string `json:"text,omitempty"`
	BlockRef string `json:"blockRef,omitempty"`
	Template string `json:"template,omitempty"`
}

// Review is one reviewer verdict over the digests it depends on. A partial
// revision additionally records which claims kept their prior per-claim
// fingerprint (PreservedClaims) and which were re-reviewed, so "this claim did
// not change" is provable from the record instead of being retyped.
type Review struct {
	Reviewer           string   `json:"reviewer,omitempty"`
	Verdict            string   `json:"verdict"`
	ReviewedAt         string   `json:"reviewedAt,omitempty"`
	SemanticDigest     string   `json:"semanticDigest,omitempty"`
	PresentationDigest string   `json:"presentationDigest,omitempty"`
	Note               string   `json:"note,omitempty"`
	PreservedClaims    []string `json:"preservedClaims,omitempty"`
	ReReviewedClaims   []string `json:"reReviewedClaims,omitempty"`
}

// VisualReview is one independent presentation-only review verdict.
type VisualReview struct {
	Round              int    `json:"round"`
	Reviewer           string `json:"reviewer,omitempty"`
	Verdict            string `json:"verdict"`
	ReviewedAt         string `json:"reviewedAt,omitempty"`
	PresentationDigest string `json:"presentationDigest,omitempty"`
	ArtDirectionDigest string `json:"artDirectionDigest,omitempty"`
	Note               string `json:"note,omitempty"`
}

// RecordPath returns <chapter-dir>/.deepread/review-record.json.
func RecordPath(docPath string) string {
	return filepath.Join(bundle.MetaDir(docPath), FileName)
}

// Load reads the per-chapter record beside docPath.
func Load(docPath string) (Record, bool, error) {
	return LoadFile(RecordPath(docPath))
}

// LoadFile reads one record file. A missing file is not an error.
func LoadFile(path string) (Record, bool, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Record{}, false, nil
	}
	if err != nil {
		return Record{}, false, fmt.Errorf("read review record: %w", err)
	}
	var record Record
	if err := json.Unmarshal(raw, &record); err != nil {
		return Record{}, true, fmt.Errorf("parse review record %s: %w", path, err)
	}
	return record, true, nil
}

// Save persists the record atomically beside docPath. Extension keys this
// binary does not model are preserved.
func Save(docPath string, record Record) error {
	if record.SchemaVersion == 0 {
		record.SchemaVersion = SchemaVersion
	}
	raw, err := marshalRecordPreservingExtensions(record, RecordPath(docPath))
	if err != nil {
		return err
	}
	return bundle.WriteFileAtomic(RecordPath(docPath), raw, 0o644)
}

// recordFieldOrder is the stable top-level field order of review-record.json.
var recordFieldOrder = []string{
	"schemaVersion", "chapterId", "langs", "evidence", "claims", "path",
	"relations", "calculations", "media", "expressions",
	// Declared typed surfaces. Listing them keeps Save authoritative: an
	// undeclared key would be restored from the previous file, so a mutated
	// graphic, layout, visual review, or signal would silently vanish on save.
	"graphics", "signals", "layout", "visualReviews",
	"reviews", "generation",
}

// recordCollections names the arrays whose entry objects are merged by id.
var recordCollections = []string{
	"evidence", "claims", "path", "relations", "calculations", "media", "expressions",
}

// recordCollectionFields lists every key the typed schema declares for one
// collection entry. Only a key outside this set is an extension: a typed field
// the renderer omitted (because it is empty) must never be resurrected from the
// previous file.
var recordCollectionFields = map[string][]string{
	"evidence":     {"id", "chapterId", "blockId", "sourceHash", "byteRange", "excerptHash", "excerpt", "occurrence", "assetPath", "assetSha256", "figureIndex"},
	"claims":       {"id", "kind", "evidence", "meaning", "requires", "module", "moduleHeading"},
	"path":         {"id", "kind", "heading", "section", "claimIds", "relationId", "calculationId", "mediaId", "titleId", "visibility"},
	"relations":    {"id", "kind", "from", "to", "axis", "note"},
	"calculations": {"id", "claimId", "op", "inputs", "unit", "assumption", "precision", "rounding", "expectedDisplay"},
	"media":        {"id", "assetPath", "assetSha256", "role", "disposition", "target", "reason"},
	"expressions":  {"id", "langs"},
}

// marshalRecordPreservingExtensions renders the record exactly as the typed
// schema declares it, while keeping any extension key a host agent or a future
// schema version wrote: at the top level and inside each entry object. A rollback,
// a compile, or a partial revision therefore never silently drops metadata this
// binary does not model.
func marshalRecordPreservingExtensions(record Record, existingPath string) ([]byte, error) {
	typedRaw, err := json.Marshal(record)
	if err != nil {
		return nil, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(typedRaw, &fields); err != nil {
		return nil, err
	}
	existing := map[string]json.RawMessage{}
	if raw, err := os.ReadFile(existingPath); err == nil {
		// A hand-edited or truncated record must not block the publish: the typed
		// record is authoritative, the old bytes only contribute extension keys.
		_ = json.Unmarshal(raw, &existing)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	for _, name := range recordCollections {
		merged, err := mergeCollectionExtensions(fields[name], existing[name], recordCollectionFields[name])
		if err != nil {
			return nil, err
		}
		if merged != nil {
			fields[name] = merged
		}
	}
	declared := map[string]bool{}
	for _, key := range recordFieldOrder {
		declared[key] = true
	}
	for key, value := range existing {
		if declared[key] {
			continue
		}
		fields[key] = value
	}
	return encodeOrderedObject(fields, recordFieldOrder)
}

// mergeCollectionExtensions merges the extension keys of the previous entry
// objects into the freshly rendered ones, matching by id (or by position when an
// entry has no id).
func mergeCollectionExtensions(typed, existing json.RawMessage, declared []string) (json.RawMessage, error) {
	if len(typed) == 0 || len(existing) == 0 {
		return nil, nil
	}
	var typedEntries []map[string]json.RawMessage
	if err := json.Unmarshal(typed, &typedEntries); err != nil {
		return nil, nil
	}
	var existingEntries []map[string]json.RawMessage
	if err := json.Unmarshal(existing, &existingEntries); err != nil {
		return nil, nil
	}
	byID := make(map[string]map[string]json.RawMessage, len(existingEntries))
	for _, entry := range existingEntries {
		var id string
		if raw, ok := entry["id"]; ok {
			_ = json.Unmarshal(raw, &id)
		}
		if id != "" {
			byID[id] = entry
		}
	}
	changed := false
	for index := range typedEntries {
		prior, ok := byID[entryID(typedEntries[index])]
		if !ok && index < len(existingEntries) {
			prior = existingEntries[index]
		}
		if prior == nil {
			continue
		}
		for key, value := range prior {
			if _, present := typedEntries[index][key]; present {
				continue
			}
			if isDeclaredField(declared, key) {
				continue
			}
			typedEntries[index][key] = value
			changed = true
		}
	}
	if !changed {
		return nil, nil
	}
	return json.Marshal(typedEntries)
}

func isDeclaredField(declared []string, key string) bool {
	for _, name := range declared {
		if name == key {
			return true
		}
	}
	return false
}

func entryID(entry map[string]json.RawMessage) string {
	raw, ok := entry["id"]
	if !ok {
		return ""
	}
	var id string
	if err := json.Unmarshal(raw, &id); err != nil {
		return ""
	}
	return id
}

// encodeOrderedObject writes a JSON object with the schema's field order first
// and every extension key after it, keeping review-record.json diffable.
func encodeOrderedObject(fields map[string]json.RawMessage, order []string) ([]byte, error) {
	keys := make([]string, 0, len(fields))
	seen := make(map[string]bool, len(order))
	for _, key := range order {
		if _, ok := fields[key]; !ok {
			continue
		}
		keys = append(keys, key)
		seen[key] = true
	}
	for _, key := range sortedKeys(fields) {
		if !seen[key] {
			keys = append(keys, key)
		}
	}
	var out bytes.Buffer
	if len(keys) == 0 {
		return []byte("{}\n"), nil
	}
	out.WriteString("{")
	for index, key := range keys {
		if index > 0 {
			out.WriteString(",")
		}
		name, err := json.Marshal(key)
		if err != nil {
			return nil, err
		}
		value, err := json.MarshalIndent(json.RawMessage(fields[key]), "  ", "  ")
		if err != nil {
			return nil, err
		}
		out.WriteString("\n  ")
		out.Write(name)
		out.WriteString(": ")
		out.Write(value)
	}
	out.WriteString("\n}\n")
	return out.Bytes(), nil
}

// ClaimByID returns the claim with the given id.
func (r Record) ClaimByID(id string) (Claim, bool) {
	for _, claim := range r.Claims {
		if claim.ID == strings.TrimSpace(id) {
			return claim, true
		}
	}
	return Claim{}, false
}

// EvidenceByID returns the evidence with the given id.
func (r Record) EvidenceByID(id string) (Evidence, bool) {
	for _, evidence := range r.Evidence {
		if evidence.ID == strings.TrimSpace(id) {
			return evidence, true
		}
	}
	return Evidence{}, false
}

// CalculationByID returns the calculation with the given id.
func (r Record) CalculationByID(id string) (Calculation, bool) {
	for _, calculation := range r.Calculations {
		if calculation.ID == strings.TrimSpace(id) {
			return calculation, true
		}
	}
	return Calculation{}, false
}

// MediaByID returns the media accounting entry with the given id.
func (r Record) MediaByID(id string) (Media, bool) {
	for _, media := range r.Media {
		if media.ID == strings.TrimSpace(id) {
			return media, true
		}
	}
	return Media{}, false
}

// RelationByID returns the relation with the given id.
func (r Record) RelationByID(id string) (Relation, bool) {
	for _, relation := range r.Relations {
		if relation.ID == strings.TrimSpace(id) {
			return relation, true
		}
	}
	return Relation{}, false
}

// Langs returns the declared expression languages in record order.
func (r Record) DeclaredLangs() []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(r.Langs))
	for _, lang := range r.Langs {
		lang = strings.TrimSpace(lang)
		if lang == "" || seen[lang] {
			continue
		}
		seen[lang] = true
		out = append(out, lang)
	}
	if len(out) > 0 {
		return out
	}
	// Fall back to whatever the expression table actually declares, sorted for
	// determinism so a record without `langs` still compiles predictably.
	set := map[string]bool{}
	for _, expression := range r.Expressions {
		for lang := range expression.Langs {
			if strings.TrimSpace(lang) != "" {
				set[lang] = true
			}
		}
	}
	for lang := range set {
		out = append(out, lang)
	}
	sort.Strings(out)
	return out
}

// PrimaryLang is the language used when a caller does not name one.
func (r Record) PrimaryLang() string {
	if langs := r.DeclaredLangs(); len(langs) > 0 {
		return langs[0]
	}
	return "en"
}

// ExpressionFor returns the expression entry for id, if any.
func (r Record) ExpressionFor(id string) (Expression, bool) {
	for _, expression := range r.Expressions {
		if expression.ID == strings.TrimSpace(id) {
			return expression, true
		}
	}
	return Expression{}, false
}

// Label returns a deterministic UI label in lang for a fixed label kind. The
// table is deliberately small: it covers the structural labels the compiler
// emits around claims, qualifications, calculations, and media.
func Label(lang, kind string) string {
	zh := strings.HasPrefix(strings.ToLower(lang), "zh")
	ja := strings.HasPrefix(strings.ToLower(lang), "ja")
	switch kind {
	case "requires":
		if zh || ja {
			return "限定"
		}
		return "Qualification"
	case "assumption":
		if zh {
			return "假设"
		}
		if ja {
			return "前提"
		}
		return "Assumption"
	case "inputs":
		if zh {
			return "报告输入"
		}
		if ja {
			return "報告値"
		}
		return "Reported inputs"
	case "formula":
		if zh {
			return "公式"
		}
		if ja {
			return "式"
		}
		return "Formula"
	case "result":
		if zh {
			return "计算结果"
		}
		if ja {
			return "計算結果"
		}
		return "Computed result"
	case "subject":
		if zh {
			return "主体"
		}
		if ja {
			return "主体"
		}
		return "Subject"
	case "figure":
		if zh {
			return "原图"
		}
		if ja {
			return "原図"
		}
		return "Figure"
	case "caption":
		if zh {
			return "图注"
		}
		if ja {
			return "図注"
		}
		return "Caption"
	case "unreported":
		if zh {
			return "原文未报告"
		}
		if ja {
			return "原文未報告"
		}
		return "Unreported in source"
	case "jump":
		if zh {
			return "跳转到原文"
		}
		if ja {
			return "原文へ移動"
		}
		return "Jump to source"
	case "return":
		if zh {
			return "回到标记"
		}
		if ja {
			return "マークへ戻る"
		}
		return "Return to mark"
	case "close":
		if zh {
			return "关闭"
		}
		if ja {
			return "閉じる"
		}
		return "Close"
	case "predict":
		if zh {
			return "先猜后揭晓"
		}
		if ja {
			return "予想してから開示"
		}
		return "Predict, then reveal"
	case "reveal":
		if zh {
			return "揭晓原文答案"
		}
		if ja {
			return "原文の答えを開示"
		}
		return "Reveal the recorded answer"
	case "source-answer":
		if zh {
			return "原文记录的答案"
		}
		if ja {
			return "原文が記録した答え"
		}
		return "The answer the source records"
	case "step":
		if zh {
			return "分步阅读"
		}
		if ja {
			return "段階的な読み"
		}
		return "Step by step"
	case "sort":
		if zh {
			return "按此列排序"
		}
		if ja {
			return "この列で並べ替え"
		}
		return "Sort by this column"
	case "filter":
		if zh {
			return "筛选行"
		}
		if ja {
			return "行を絞り込む"
		}
		return "Filter rows"
	case "all-voices":
		if zh {
			return "全部声音"
		}
		if ja {
			return "すべての声"
		}
		return "All voices"
	case "scenario":
		if zh {
			return "口径切换"
		}
		if ja {
			return "前提の切り替え"
		}
		return "Switch the recorded assumption"
	case "probe":
		if zh {
			return "逐点探测"
		}
		if ja {
			return "点ごとの確認"
		}
		return "Probe the reported points"
	case "unit":
		if zh {
			return "单位"
		}
		if ja {
			return "単位"
		}
		return "Unit"
	case "period":
		if zh {
			return "观测期"
		}
		if ja {
			return "観測期間"
		}
		return "Observation period"
	case "geography":
		if zh {
			return "地理范围"
		}
		if ja {
			return "地理範囲"
		}
		return "Geography"
	case "definition":
		if zh {
			return "定义"
		}
		if ja {
			return "定義"
		}
		return "Definition"
	case "reported":
		if zh {
			return "报告值"
		}
		if ja {
			return "報告値"
		}
		return "Reported"
	case "computed":
		if zh {
			return "派生值"
		}
		if ja {
			return "派生値"
		}
		return "Computed"
	case "source":
		if zh {
			return "来源"
		}
		if ja {
			return "出典"
		}
		return "Source"
	case "legend":
		if zh {
			return "图例"
		}
		if ja {
			return "凡例"
		}
		return "Legend"
	case "table":
		if zh {
			return "数据表"
		}
		if ja {
			return "データ表"
		}
		return "Data table"
	case "series":
		if zh {
			return "序列"
		}
		if ja {
			return "系列"
		}
		return "Series"
	case "value":
		if zh {
			return "数值"
		}
		if ja {
			return "値"
		}
		return "Value"
	case "category":
		if zh {
			return "类别"
		}
		if ja {
			return "区分"
		}
		return "Category"
	case "comparison":
		if zh {
			return "对照"
		}
		if ja {
			return "対照"
		}
		return "Comparison"
	case "nodes":
		if zh {
			return "节点"
		}
		if ja {
			return "ノード"
		}
		return "Nodes"
	case "edges":
		if zh {
			return "关系"
		}
		if ja {
			return "関係"
		}
		return "Edges"
	case "from":
		if zh {
			return "起点"
		}
		if ja {
			return "起点"
		}
		return "From"
	case "to":
		if zh {
			return "终点"
		}
		if ja {
			return "終点"
		}
		return "To"
	case "edge":
		if zh {
			return "关系"
		}
		if ja {
			return "関係"
		}
		return "Relation"
	case "node":
		if zh {
			return "节点"
		}
		if ja {
			return "ノード"
		}
		return "Node"
	case "feedback":
		if zh {
			return "反馈回路"
		}
		if ja {
			return "フィードバック"
		}
		return "Feedback"
	case "hotspot":
		if zh {
			return "标注"
		}
		if ja {
			return "注記"
		}
		return "Callout"
	case "evidence":
		if zh {
			return "证据"
		}
		if ja {
			return "根拠"
		}
		return "Evidence"
	case "sequence":
		if zh {
			return "顺序"
		}
		if ja {
			return "順序"
		}
		return "Sequence"
	case "causal":
		if zh {
			return "因果"
		}
		if ja {
			return "因果"
		}
		return "Causal"
	case "composition":
		if zh {
			return "构成"
		}
		if ja {
			return "構成"
		}
		return "Composition"
	case "contrast":
		if zh {
			return "对照"
		}
		if ja {
			return "対照"
		}
		return "Contrast"
	case "before_after":
		if zh {
			return "前后"
		}
		if ja {
			return "前後"
		}
		return "Before and after"
	case "flow":
		if zh {
			return "流量"
		}
		if ja {
			return "流量"
		}
		return "Flow"
	default:
		return kind
	}
}
