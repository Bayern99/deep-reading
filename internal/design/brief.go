// Package design implements the Editorial Design Layer's per-chapter Design
// Brief (ADR 0008 §1, §6). A brief records the seven editorial decisions a
// flagship chapter must make before composition — reader questions, genre,
// narrative spine, signature graphic, rhythm, art direction, and the
// anti-patterns the piece rejects — and is validated deterministically in Go:
// required fields, live claim binding for the signature graphic, WCAG AA
// contrast for chapter theme tokens, and cross-chapter skeleton collisions.
//
// The brief never introduces a fact. Its signature graphic may only reference
// claim ids that already exist in the chapter's Reviewed Reading Record, and
// its art direction may only choose tokens that keep the book chrome legible.
package design

import (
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

// SchemaVersion is the design-brief contract version written by this package.
const SchemaVersion = 1

// FileName is the per-chapter brief file inside the bundle's .deepread dir.
const FileName = "design-brief.json"

// Theme density, voice, and header style enums. They are bounded on purpose:
// a chapter may look like itself, but the book must still feel like one book.
const (
	DensityAiry      = "airy"
	DensityEditorial = "editorial"
	DensityCompact   = "compact"

	VoiceSerif         = "serif"
	VoiceEditorialSans = "editorial-sans"
	VoiceLiterary      = "literary"

	HeaderRule   = "rule"
	HeaderBanner = "banner"
	HeaderPlain  = "plain"
)

// Genre names the six flagship genres the host is asked to design for. A brief
// may carry another slug, but these are the documented decision contrasts.
const (
	GenreInvestigativeDossier = "investigative_dossier"
	GenrePolicyAnalysis       = "policy_analysis"
	GenreScienceExplainer     = "science_explainer"
	GenreProfileObituary      = "profile_obituary"
	GenreFieldReport          = "field_report"
	GenreDataBrief            = "data_brief"
)

// KnownGenres lists the documented flagship genres in stable order.
var KnownGenres = []string{
	GenreInvestigativeDossier,
	GenrePolicyAnalysis,
	GenreScienceExplainer,
	GenreProfileObituary,
	GenreFieldReport,
	GenreDataBrief,
}

// Brief is one chapter's editorial design brief.
type Brief struct {
	SchemaVersion   int           `json:"schemaVersion"`
	ChapterID       string        `json:"chapterId,omitempty"`
	ReaderQuestions []string      `json:"readerQuestions"`
	Genre           string        `json:"genre"`
	Spine           Spine         `json:"spine"`
	Signature       Signature     `json:"signature"`
	Rhythm          Rhythm        `json:"rhythm"`
	ArtDirection    *ArtDirection `json:"artDirection"`
	Avoid           []string      `json:"avoid"`
}

// Spine is the chapter's narrative argument shape. It accepts either a bare
// string (a one-line spine) or a structured object with beats.
type Spine struct {
	Summary     string   `json:"summary"`
	Beats       []string `json:"beats,omitempty"`
	Fingerprint string   `json:"fingerprint,omitempty"`
}

// UnmarshalJSON accepts a string or an object so a short brief stays readable.
func (s *Spine) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if strings.HasPrefix(trimmed, `"`) {
		var text string
		if err := json.Unmarshal(data, &text); err != nil {
			return err
		}
		s.Summary = text
		return nil
	}
	type plain Spine
	var value plain
	if err := json.Unmarshal(data, &value); err != nil {
		return fmt.Errorf("spine must be a string or an object with summary/beats: %w", err)
	}
	*s = Spine(value)
	return nil
}

// MarshalJSON always writes the structured form.
func (s Spine) MarshalJSON() ([]byte, error) {
	type plain Spine
	return json.Marshal(plain(s))
}

// Signature is the chapter's signature graphic. BoundClaimIDs must reference
// live claims whenever the chapter carries a review record.
type Signature struct {
	Kind          string   `json:"kind"`
	Description   string   `json:"description,omitempty"`
	BoundClaimIDs []string `json:"boundClaimIds"`
	Fingerprint   string   `json:"fingerprint,omitempty"`
}

// Rhythm is the pacing and section-cadence plan. It accepts either a string or
// a structured object.
type Rhythm struct {
	Summary  string          `json:"summary"`
	Sections []RhythmSection `json:"sections,omitempty"`
}

// RhythmSection is one planned section cadence.
type RhythmSection struct {
	Heading string `json:"heading,omitempty"`
	Pace    string `json:"pace,omitempty"`
	Medium  string `json:"medium,omitempty"`
}

// UnmarshalJSON accepts a string or an object.
func (r *Rhythm) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if strings.HasPrefix(trimmed, `"`) {
		var text string
		if err := json.Unmarshal(data, &text); err != nil {
			return err
		}
		r.Summary = text
		return nil
	}
	type plain Rhythm
	var value plain
	if err := json.Unmarshal(data, &value); err != nil {
		return fmt.Errorf("rhythm must be a string or an object with summary/sections: %w", err)
	}
	*r = Rhythm(value)
	return nil
}

// MarshalJSON always writes the structured form.
func (r Rhythm) MarshalJSON() ([]byte, error) {
	type plain Rhythm
	return json.Marshal(plain(r))
}

// ArtDirection is the bounded chapter visual identity token set (D5). Every
// token is optional and defaulted; a present-but-empty object is legitimate.
type ArtDirection struct {
	Paper       string `json:"paper,omitempty"`
	Surface     string `json:"surface,omitempty"`
	Ink         string `json:"ink,omitempty"`
	Muted       string `json:"muted,omitempty"`
	Accent      string `json:"accent,omitempty"`
	AccentSoft  string `json:"accentSoft,omitempty"`
	Density     string `json:"density,omitempty"`
	Voice       string `json:"voice,omitempty"`
	HeaderStyle string `json:"headerStyle,omitempty"`
}

// Path returns <chapter-dir>/.deepread/design-brief.json.
func Path(docPath string) string {
	return filepath.Join(bundle.MetaDir(docPath), FileName)
}

// Load reads the per-chapter brief beside docPath. A missing file is not an
// error: legacy and non-flagship chapters have no brief.
func Load(docPath string) (Brief, bool, error) {
	raw, err := os.ReadFile(Path(docPath))
	if errors.Is(err, fs.ErrNotExist) {
		return Brief{}, false, nil
	}
	if err != nil {
		return Brief{}, false, &Issues{Issues: []*Issue{{
			Code: "INVALID_DESIGN_BRIEF", Path: Path(docPath),
			Message: fmt.Sprintf("read design brief: %v", err),
			Hint:    "Repair the file so it is readable JSON with schemaVersion 1.",
		}}}
	}
	var brief Brief
	if err := json.Unmarshal(raw, &brief); err != nil {
		return Brief{}, true, &Issues{Issues: []*Issue{{
			Code: "INVALID_DESIGN_BRIEF", Path: Path(docPath),
			Message: fmt.Sprintf("parse design brief: %v", err),
			Hint:    "Repair the JSON shape: string or object spines/rhythms, object signature, and the seven required decision fields.",
		}}}
	}
	return brief, true, nil
}

// Save persists the brief atomically beside docPath.
func Save(docPath string, brief Brief) error {
	if brief.SchemaVersion == 0 {
		brief.SchemaVersion = SchemaVersion
	}
	raw, err := json.MarshalIndent(brief, "", "  ")
	if err != nil {
		return err
	}
	return bundle.WriteFileAtomic(Path(docPath), append(raw, '\n'), 0o644)
}

// Options carries the live chapter context a brief is validated against.
type Options struct {
	// Flagship marks a chapter whose reading tier is flagship: its signature
	// must bind at least one claim.
	Flagship bool
	// LiveClaimIDs is the set of claim ids in the chapter's Reviewed Reading
	// Record. HasReviewRecord distinguishes "no record, nothing to bind to" from
	// "record with zero claims".
	LiveClaimIDs    []string
	HasReviewRecord bool
	// CompatUpstream relaxes nothing about the brief itself; it is recorded so a
	// caller can explain why a legacy chapter has no brief.
	CompatUpstream bool
}

// Validate checks every mandatory editorial decision and every bounded token of
// one brief. It returns an *Issues aggregate with stable codes and exact field
// paths, or nil when the brief is publishable.
func Validate(brief Brief, opts Options) error {
	issues := &Issues{}
	if brief.SchemaVersion != 0 && brief.SchemaVersion != SchemaVersion {
		issues.add("DESIGN_BRIEF_SCHEMA", "schemaVersion",
			fmt.Sprintf("schemaVersion %d is not supported (expected %d)", brief.SchemaVersion, SchemaVersion),
			"Write `\"schemaVersion\": 1`.")
	}
	if len(nonEmpty(brief.ReaderQuestions)) == 0 {
		issues.add("DESIGN_BRIEF_INCOMPLETE", "readerQuestions",
			"readerQuestions must list at least one question this chapter answers",
			"Name the concrete questions a reader brings to this piece, e.g. \"Can the queue clear faster than projects arrive?\".")
	}
	if strings.TrimSpace(brief.Genre) == "" {
		issues.add("DESIGN_BRIEF_INCOMPLETE", "genre",
			"genre must name the editorial form of this chapter",
			"Use one of investigative_dossier, policy_analysis, science_explainer, profile_obituary, field_report, or data_brief (or a documented local genre).")
	}
	if strings.TrimSpace(brief.Spine.Summary) == "" && len(brief.Spine.Beats) == 0 {
		issues.add("DESIGN_BRIEF_INCOMPLETE", "spine",
			"spine must state the narrative argument shape (a string or summary/beats)",
			"Describe the argument movement in one line, e.g. \"stalled promise → policy failure → who pays\".")
	}
	if strings.TrimSpace(brief.Signature.Kind) == "" {
		issues.add("DESIGN_BRIEF_INCOMPLETE", "signature/kind",
			"signature.kind must name the chapter's signature graphic",
			"Use plot, diagram, annotated_image, comparison_table, timeline, or map.")
	}
	bound := nonEmpty(brief.Signature.BoundClaimIDs)
	if len(bound) == 0 {
		issues.add("SIGNATURE_UNBOUND_CLAIM", "signature/boundClaimIds",
			"the signature graphic must bind at least one live claim id",
			"Copy claim ids from .deepread/review-record.json; a signature that carries a factual label cannot float free of the record.")
	} else if opts.HasReviewRecord {
		live := map[string]bool{}
		for _, id := range opts.LiveClaimIDs {
			live[strings.TrimSpace(id)] = true
		}
		for _, id := range bound {
			path := "signature/boundClaimIds"
			if _, ok := live[id]; !ok {
				issues.add("SIGNATURE_UNBOUND_CLAIM", path,
					fmt.Sprintf("signature references claim %q, which is not in .deepread/review-record.json", id),
					"Bind the signature to an existing claim id, or add the claim and re-review the record.")
			}
		}
	} else if opts.Flagship {
		// A flagship signature declares the claims its graphic restates. Without a
		// reviewed record those declarations cannot be verified at all, so the
		// delivery gate refuses a signature that only names claim ids: an
		// unbound flagship signature would otherwise ship as a decorative figure
		// with a factual claim id nobody can check.
		for _, id := range bound {
			issues.add("SIGNATURE_UNBOUND_CLAIM", "signature/boundClaimIds",
				fmt.Sprintf("signature references claim %q, but this flagship chapter has no .deepread/review-record.json to verify it against", id),
				"Write the reviewed reading record for the chapter (or drop the signature claim binding) so every declared claim id is provable.")
		}
	}
	if strings.TrimSpace(brief.Rhythm.Summary) == "" && len(nonEmptyStrings(brief.Rhythm.Sections)) == 0 {
		issues.add("DESIGN_BRIEF_INCOMPLETE", "rhythm",
			"rhythm must plan the section pacing (a string or summary/sections)",
			"Describe the cadence: where the piece slows for evidence, where it cuts, and which medium carries each stretch.")
	}
	if brief.ArtDirection == nil {
		issues.add("DESIGN_BRIEF_INCOMPLETE", "artDirection",
			"artDirection must record the chapter's visual identity decisions (an empty object is valid and uses defaults)",
			"Write `\"artDirection\": {}` to accept the book defaults, or bound paper/surface/ink/muted/accent/density/voice/headerStyle.")
	}
	if len(nonEmpty(brief.Avoid)) == 0 {
		issues.add("DESIGN_BRIEF_INCOMPLETE", "avoid",
			"avoid must name at least one anti-pattern this piece rejects",
			"List the clichés this chapter must not repeat, e.g. \"pill-tagged bullet lists\", \"three-act summary\", or \"decorative hero image\".")
	}
	if brief.ArtDirection != nil {
		theme, themeIssues := ResolveTheme(*brief.ArtDirection)
		for _, issue := range themeIssues {
			issues.append(issue)
		}
		if len(themeIssues) == 0 {
			for _, issue := range ValidateContrast(theme) {
				issues.append(issue)
			}
		}
	}
	return issues.err()
}

// NonEmpty returns the trimmed, non-empty entries of values in order.
func nonEmpty(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func nonEmptyStrings(sections []RhythmSection) []string {
	out := make([]string, 0, len(sections))
	for _, section := range sections {
		if strings.TrimSpace(section.Heading) != "" || strings.TrimSpace(section.Medium) != "" || strings.TrimSpace(section.Pace) != "" {
			out = append(out, section.Heading)
		}
	}
	return out
}

// Issue is one structured design rejection (CLI exit code 3).
type Issue struct {
	Code    string `json:"code"`
	Path    string `json:"path,omitempty"`
	Chapter string `json:"chapter,omitempty"`
	Message string `json:"message"`
	Hint    string `json:"hint,omitempty"`
}

func (i *Issue) Error() string {
	if i == nil {
		return "design brief rejected"
	}
	location := i.Path
	if location == "" {
		location = "design-brief"
	}
	return fmt.Sprintf("%s (%s): %s", i.Code, location, i.Message)
}

// Issues aggregates every rejection of one or more briefs so a single run
// reports the whole repair surface.
type Issues struct {
	Issues []*Issue
}

func (e *Issues) add(code, path, message, hint string) {
	e.Issues = append(e.Issues, &Issue{Code: code, Path: path, Message: message, Hint: hint})
}

func (e *Issues) append(issue *Issue) {
	if issue != nil {
		e.Issues = append(e.Issues, issue)
	}
}

func (e *Issues) err() error {
	if e == nil || len(e.Issues) == 0 {
		return nil
	}
	return e
}

func (e *Issues) Error() string {
	if e == nil || len(e.Issues) == 0 {
		return "design brief rejected"
	}
	parts := make([]string, 0, len(e.Issues))
	for _, issue := range e.Issues {
		parts = append(parts, issue.Error())
	}
	return strings.Join(parts, "; ")
}

// ErrorCode returns the first stable code so a CLI envelope stays stable.
func (e *Issues) ErrorCode() string {
	if e == nil || len(e.Issues) == 0 {
		return "DESIGN_BRIEF_INCOMPLETE"
	}
	return e.Issues[0].Code
}

// Unwrap exposes every rejection to errors.As/errors.Is callers.
func (e *Issues) Unwrap() []error {
	if e == nil {
		return nil
	}
	out := make([]error, 0, len(e.Issues))
	for _, issue := range e.Issues {
		out = append(out, issue)
	}
	return out
}

// SortedClaimIDs returns a sorted copy so a digest never depends on JSON order.
func SortedClaimIDs(ids []string) []string {
	out := append([]string(nil), ids...)
	sort.Strings(out)
	return out
}
