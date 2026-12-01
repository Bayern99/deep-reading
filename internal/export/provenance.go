package export

// Run provenance: the compact invisible <meta> summary plus the external
// <output>.run-provenance.json that names exactly what one export compiled and
// which gate observed it (ADR 0008 §12). The HTML never carries a timestamp or
// its own hash, so two exports of the same input stay byte-identical; the
// timestamp and the byte hash live only in the external JSON.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"runtime/debug"
	"sort"
	"strings"
	"time"

	"deepread/internal/bundle"
	"deepread/internal/ingest"
)

// BuildVersion is the release identity recorded in CLI --version and
// run-provenance.json. `make build` / `make cross-build` overwrite it from
// the VERSION file via -ldflags; tests and ad-hoc `go test` keep this
// compiled-in default so they never record a Go pseudo-version.
var BuildVersion = "0.4.0-rc.1"

// BuildCommit is the git revision injected at link time. An empty value
// falls back to vcs.revision from runtime/debug.ReadBuildInfo.
var BuildCommit string

// ProvenanceSchemaVersion is the run-provenance contract version.
const ProvenanceSchemaVersion = 1

// ProvenanceMetaName is the invisible head summary the reader never renders.
const ProvenanceMetaName = "deepread-provenance"

// ReadingPlanSummary records the confirmed scope a delivery compiled from.
type ReadingPlanSummary struct {
	Present          bool           `json:"present"`
	Confirmed        bool           `json:"confirmed"`
	Scope            string         `json:"scope,omitempty"`
	ExportedChapters int            `json:"exportedChapters"`
	Tiers            map[string]int `json:"tiers"`
}

// ProvenanceChapter records one compiled chapter and the digests it depends on.
type ProvenanceChapter struct {
	Slug     string `json:"slug,omitempty"`
	StableID string `json:"stableId,omitempty"`
	Prefix   string `json:"prefix"`
	// DocID and BundleID identify the chapter document itself, so a repeatable
	// `deepread verify --doc` can bind a document to its chapter without a book
	// context.
	DocID        string `json:"docId,omitempty"`
	BundleID     string `json:"bundleId,omitempty"`
	Title        string `json:"title,omitempty"`
	Role         string `json:"role,omitempty"`
	Tier         string `json:"tier"`
	Revision     int    `json:"revision"`
	ContentHash  string `json:"contentHash"`
	ReviewStatus string `json:"reviewStatus"`
}

// ProvenanceExportOptions records the export switches that shaped the delivery.
type ProvenanceExportOptions struct {
	Mode                    string `json:"mode"`
	Lang                    string `json:"lang"`
	ViewMode                string `json:"viewMode"`
	CompatUpstream          bool   `json:"compatUpstream"`
	NoJS                    bool   `json:"noJS"`
	ExternalAssets          bool   `json:"externalAssets"`
	AllowPartialTranslation bool   `json:"allowPartialTranslation"`
	AllowStaleClean         bool   `json:"allowStaleClean"`
}

// ProvenanceValidationScope records which gate ran and what it covered.
type ProvenanceValidationScope struct {
	Mode             string   `json:"mode"` // strict | compat-upstream
	StrictEditorial  bool     `json:"strictEditorial"`
	CompatUpstream   bool     `json:"compatUpstream"`
	Checks           []string `json:"checks"`
	RelaxedChecks    []string `json:"relaxedChecks,omitempty"`
	ReadingPlanTiers []string `json:"readingPlanTiers"`
	ValidationNotes  []string `json:"validationNotes,omitempty"`
}

// RunProvenance is the external record written beside every formal export.
type RunProvenance struct {
	SchemaVersion      int                       `json:"schemaVersion"`
	BinaryVersion      string                    `json:"binaryVersion"`
	BinaryCommit       string                    `json:"binaryCommit"`
	SkillSHA256        string                    `json:"skillSha256"`
	InputFingerprint   string                    `json:"inputFingerprint"`
	CleanRulesVersion  int                       `json:"cleanRulesVersion"`
	ReadingPlanSummary ReadingPlanSummary        `json:"readingPlanSummary"`
	Chapters           []ProvenanceChapter       `json:"chapters"`
	ExportOptions      ProvenanceExportOptions   `json:"exportOptions"`
	ValidationScope    ProvenanceValidationScope `json:"validationScope"`
	CompatMode         string                    `json:"compatMode"`
	GeneratedAt        string                    `json:"generatedAt"`
	HTMLSHA256         string                    `json:"htmlSha256"`
}

// ProvenancePath returns the external provenance path for an exported file:
// /path/out.html -> /path/out.run-provenance.json.
func ProvenancePath(htmlPath string) string {
	dir, base := filepath.Split(htmlPath)
	if ext := filepath.Ext(base); strings.EqualFold(ext, ".html") || strings.EqualFold(ext, ".htm") {
		base = strings.TrimSuffix(base, ext)
	}
	return filepath.Join(dir, base+".run-provenance.json")
}

// ReadProvenance loads one run-provenance JSON document.
func ReadProvenance(path string) (RunProvenance, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return RunProvenance{}, fmt.Errorf("read run provenance: %w", err)
	}
	var provenance RunProvenance
	if err := json.Unmarshal(raw, &provenance); err != nil {
		return RunProvenance{}, fmt.Errorf("parse run provenance %s: %w", path, err)
	}
	return provenance, nil
}

// Version reports the release version for CLI --version and provenance.
func Version() string {
	v, _ := binaryInfo()
	return v
}

// Commit reports the git revision recorded in run provenance.
func Commit() string {
	_, c := binaryInfo()
	return c
}

// binaryInfo prefers -ldflags injections, then Go module build info, then
// "dev". An untagged local build never records a timestamp or an environment
// path; a release binary never records a Go pseudo-version such as v0.3.1-0…
func binaryInfo() (version, commit string) {
	version = strings.TrimSpace(BuildVersion)
	commit = strings.TrimSpace(BuildCommit)
	if version == "" {
		version = "dev"
	}
	info, ok := debug.ReadBuildInfo()
	if !ok || info == nil {
		return version, commit
	}
	if version == "dev" {
		if candidate := strings.TrimSpace(info.Main.Version); candidate != "" && candidate != "(devel)" {
			version = candidate
		}
	}
	if commit == "" {
		for _, setting := range info.Settings {
			if setting.Key == "vcs.revision" {
				commit = strings.TrimSpace(setting.Value)
				break
			}
		}
	}
	return version, commit
}

// skillDigest locates SKILL.md relative to the working directory and the
// executable, returning "unavailable" when the binary runs outside the
// repository rather than inventing a digest.
func skillDigest() string {
	candidates := []string{"SKILL.md"}
	if wd, err := os.Getwd(); err == nil {
		candidates = append(candidates, ancestorCandidates(wd, "SKILL.md", 8)...)
	}
	if exe, err := os.Executable(); err == nil {
		candidates = append(candidates, ancestorCandidates(filepath.Dir(exe), "SKILL.md", 8)...)
	}
	seen := map[string]bool{}
	for _, candidate := range candidates {
		candidate = filepath.Clean(candidate)
		if seen[candidate] {
			continue
		}
		seen[candidate] = true
		raw, err := os.ReadFile(candidate)
		if err != nil {
			continue
		}
		return bundle.SHA256Hex(raw)
	}
	return "unavailable"
}

func ancestorCandidates(dir, name string, levels int) []string {
	out := make([]string, 0, levels)
	for i := 0; i < levels; i++ {
		out = append(out, filepath.Join(dir, name))
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return out
}

// inputFingerprint hashes the exact inputs a delivery compiled: chapter
// identity, source digest, sidecar digest, citation map, and translation layer.
// It is deterministic across runs and machines.
func inputFingerprint(chapters []bundle.DocSnapshot, bookRaw []byte) string {
	h := sha256.New()
	if len(bookRaw) > 0 {
		fmt.Fprintf(h, "book:%s\n", bundle.SHA256Hex(bookRaw))
	}
	for _, snap := range chapters {
		fmt.Fprintf(h, "doc:%s\nsource:%s\nview:%s\ncitations:%s\ntranslation:%s\n",
			snap.Manifest.BundleID,
			bundle.SHA256Hex(snap.DocBytes),
			bundle.SHA256Hex(snap.ViewBytes),
			citationFingerprint(snap.Citations),
			translationFingerprint(snap.Translation),
		)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func citationFingerprint(citations bundle.CitationMap) string {
	statements := make([]string, 0, len(citations))
	for statement := range citations {
		statements = append(statements, statement)
	}
	sort.Strings(statements)
	h := sha256.New()
	for _, statement := range statements {
		sources := make([]string, 0, len(citations[statement]))
		for source := range citations[statement] {
			sources = append(sources, source)
		}
		sort.Strings(sources)
		for _, source := range sources {
			fmt.Fprintf(h, "%s|%s=%s\n", statement, source, strings.Join(citations[statement][source], ","))
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

func translationFingerprint(layer *bundle.TranslationLayer) string {
	if layer == nil || len(layer.Entries) == 0 {
		return ""
	}
	ids := make([]string, 0, len(layer.Entries))
	for id := range layer.Entries {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	h := sha256.New()
	for _, id := range ids {
		entry := layer.Entries[id]
		fmt.Fprintf(h, "%s|%s|%s\n", id, entry.SourceHash, entry.Text)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// chapterContentHash is the reviewable identity of one compiled chapter: the
// stable identity, revision, sidecar hash, and source digest. A #34 review
// record pins this value.
func chapterContentHash(stableID string, revision int, viewBytes []byte, sourceDigest string) string {
	return bundle.SHA256Hex([]byte(fmt.Sprintf("%s|%d|%s|%s", stableID, revision, bundle.SHA256Hex(viewBytes), sourceDigest)))
}

// provenanceSummary is the invisible head summary. It carries no timestamp and
// no self-referential hash so the HTML stays byte-deterministic.
func provenanceSummary(provenance RunProvenance) string {
	tiers := make([]string, 0, len(provenance.ReadingPlanSummary.Tiers))
	for tier, count := range provenance.ReadingPlanSummary.Tiers {
		tiers = append(tiers, fmt.Sprintf("%s:%d", tier, count))
	}
	sort.Strings(tiers)
	parts := []string{
		fmt.Sprintf("schema=%d", provenance.SchemaVersion),
		"binary=" + provenance.BinaryVersion,
		"commit=" + provenance.BinaryCommit,
		"skill=" + provenance.SkillSHA256,
		"input=" + provenance.InputFingerprint,
		fmt.Sprintf("clean=%d", provenance.CleanRulesVersion),
		"compat=" + provenance.CompatMode,
		"scope=" + provenance.ValidationScope.Mode,
		fmt.Sprintf("chapters=%d", len(provenance.Chapters)),
		"plan=" + boolToken(provenance.ReadingPlanSummary.Present) + "/" + boolToken(provenance.ReadingPlanSummary.Confirmed),
		"mode=" + provenance.ExportOptions.Mode,
		"lang=" + provenance.ExportOptions.Lang,
		"face=" + provenance.ExportOptions.ViewMode,
		"tiers=" + strings.Join(tiers, ","),
	}
	return strings.Join(parts, ";")
}

// provenanceMetaTag renders the invisible head summary.
func provenanceMetaTag(provenance RunProvenance) string {
	return `<meta name="` + ProvenanceMetaName + `" content="` + html.EscapeString(provenanceSummary(provenance)) + `">`
}

func boolToken(value bool) string {
	if value {
		return "true"
	}
	return "false"
}

// generatedAtNow is isolated so tests can reason about the only non-deterministic
// field, which never enters the HTML.
func generatedAtNow() string {
	return time.Now().UTC().Format(time.RFC3339)
}

func provenanceToBytes(provenance RunProvenance) ([]byte, error) {
	data, err := json.MarshalIndent(provenance, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// buildRunProvenance assembles the provenance for one compiled delivery. The
// rendered HTML is hashed by the caller once the final bytes exist.
func buildRunProvenance(chapters []*exportChapter, input docPathsWithTitle, opts ExportOptions, face string, _ []byte) RunProvenance {
	version, commit := binaryInfo()
	snaps := make([]bundle.DocSnapshot, len(chapters))
	for i, chapter := range chapters {
		snaps[i] = chapter.snap
	}
	planSummary := ReadingPlanSummary{Present: input.plan != nil, Tiers: map[string]int{}}
	if input.plan != nil {
		planSummary.Confirmed = input.plan.ConfirmedByUser
		planSummary.Scope = input.plan.Scope
	}
	planSummary.ExportedChapters = len(chapters)
	provenanceChapters := make([]ProvenanceChapter, 0, len(chapters))
	tierSet := map[string]bool{}
	for _, chapter := range chapters {
		if chapter.tier != "" {
			planSummary.Tiers[chapter.tier]++
			tierSet[chapter.tier] = true
		}
		contentHash := chapterContentHash(chapter.stableID, chapter.snap.Manifest.Revision, chapter.snap.ViewBytes, bundle.SHA256Hex(chapter.snap.DocBytes))
		// The per-chapter .deepread/review-record.json is the only review SSOT:
		// a chapter without one is an unreviewed legacy bundle, never a book-level
		// digest index entry.
		reviewStatus := "unreviewed"
		if chapter.review != nil && chapter.review.Report != nil {
			reviewStatus = chapter.review.Report.Status
		}
		provenanceChapters = append(provenanceChapters, ProvenanceChapter{
			Slug:         chapter.slug,
			StableID:     chapter.stableID,
			Prefix:       chapter.prefix,
			DocID:        filepath.Base(chapter.docPath),
			BundleID:     chapter.snap.Manifest.BundleID,
			Title:        chapter.tocTitle,
			Role:         chapter.role,
			Tier:         chapter.tier,
			Revision:     chapter.snap.Manifest.Revision,
			ContentHash:  contentHash,
			ReviewStatus: reviewStatus,
		})
	}
	tiers := make([]string, 0, len(tierSet))
	for tier := range tierSet {
		tiers = append(tiers, tier)
	}
	sort.Strings(tiers)
	cleanRules := ingest.CurrentCleanRulesVersion
	if input.bookCleanRules != nil {
		cleanRules = *input.bookCleanRules
	}
	checks := append([]string{}, FinalOutputChecks...)
	checks = append(checks, "view-delivery-validation", "citation-graph", "translation-coverage", "clean-rules-version", "reading-plan-scope")
	scopeMode := "strict"
	compatMode := "strict"
	var relaxed, notes []string
	for _, chapter := range chapters {
		if chapter.tier == bundle.TierReadOnly {
			notes = append(notes, "read_only chapter "+chapter.prefix+" compiled as a prose-only reading face; editorial GenUI validation skipped for its tier")
		}
	}
	if opts.CompatUpstream {
		scopeMode = "compat-upstream"
		compatMode = "upstream"
		relaxed = []string{"generic-kv-table", "editorial-delivery-rules"}
		notes = append(notes, "explicit --compat-upstream: banned-table and editorial delivery rules are relaxed; this export is an upstream-compatible read, not a reviewed publication")
	}
	lang := ""
	mode := ""
	if len(chapters) > 0 {
		lang = chapters[0].lang
		mode = chapters[0].mode
	}
	return RunProvenance{
		SchemaVersion:      ProvenanceSchemaVersion,
		BinaryVersion:      version,
		BinaryCommit:       commit,
		SkillSHA256:        skillDigest(),
		InputFingerprint:   inputFingerprint(snaps, input.bookRaw),
		CleanRulesVersion:  cleanRules,
		ReadingPlanSummary: planSummary,
		Chapters:           provenanceChapters,
		ExportOptions: ProvenanceExportOptions{
			Mode:                    mode,
			Lang:                    lang,
			ViewMode:                face,
			CompatUpstream:          opts.CompatUpstream,
			NoJS:                    opts.NoJS,
			ExternalAssets:          opts.ExternalAssets,
			AllowPartialTranslation: opts.AllowPartialTranslation,
			AllowStaleClean:         opts.AllowStaleClean,
		},
		ValidationScope: ProvenanceValidationScope{
			Mode:             scopeMode,
			StrictEditorial:  !opts.CompatUpstream,
			CompatUpstream:   opts.CompatUpstream,
			Checks:           checks,
			RelaxedChecks:    relaxed,
			ReadingPlanTiers: tiers,
			ValidationNotes:  notes,
		},
		CompatMode:  compatMode,
		GeneratedAt: generatedAtNow(),
	}
}
