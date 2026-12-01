package design

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"sort"
	"strings"

	"deepread/internal/bundle"
	"deepread/internal/review"
	"deepread/internal/view"
)

// Status values reported by a book design context.
const (
	StatusOK         = "ok"
	StatusCollisions = "collisions"
	StatusInvalid    = "invalid"
)

// BookContext aggregates every chapter's editorial design decisions so a
// cross-chapter collision is visible before composition, not after delivery.
type BookContext struct {
	SchemaVersion int              `json:"schemaVersion"`
	BookDir       string           `json:"bookDir,omitempty"`
	Title         string           `json:"title,omitempty"`
	Status        string           `json:"status"`
	Chapters      []ChapterContext `json:"chapters"`
	Collisions    []Collision      `json:"collisions"`
	Issues        []*Issue         `json:"issues,omitempty"`
}

// ChapterContext is one chapter's resolved design surface.
type ChapterContext struct {
	Index                int           `json:"index"`
	StableID             string        `json:"stableId,omitempty"`
	Slug                 string        `json:"slug,omitempty"`
	Prefix               string        `json:"prefix"`
	Title                string        `json:"title"`
	Role                 string        `json:"role,omitempty"`
	Tier                 string        `json:"tier"`
	Flagship             bool          `json:"flagship"`
	HasBrief             bool          `json:"hasBrief"`
	HasReviewRecord      bool          `json:"hasReviewRecord"`
	Claims               int           `json:"claims"`
	Genre                string        `json:"genre,omitempty"`
	ReaderQuestions      []string      `json:"readerQuestions,omitempty"`
	Avoid                []string      `json:"avoid,omitempty"`
	Spine                *Spine        `json:"spine,omitempty"`
	Signature            *Signature    `json:"signature,omitempty"`
	Rhythm               *Rhythm       `json:"rhythm,omitempty"`
	ArtDirection         *ArtDirection `json:"artDirection,omitempty"`
	Theme                *Theme        `json:"theme,omitempty"`
	Skeleton             []string      `json:"skeleton,omitempty"`
	SkeletonFingerprint  string        `json:"skeletonFingerprint,omitempty"`
	SpineFingerprint     string        `json:"spineFingerprint,omitempty"`
	SignatureFingerprint string        `json:"signatureFingerprint,omitempty"`
	Issues               []*Issue      `json:"issues,omitempty"`
	claimIDs             []string
}

// Collision records two flagship chapters that share one editorial shape.
type Collision struct {
	Code        string   `json:"code"`
	Kind        string   `json:"kind"`
	Fingerprint string   `json:"fingerprint"`
	Chapters    []string `json:"chapters"`
	Message     string   `json:"message"`
	Prompt      string   `json:"prompt"`
}

// CollectBook reads book metadata, the confirmed reading plan, each chapter's
// design brief, review record, and module skeleton, then validates every brief
// against its live claims. The whole read stays rooted in the book directory.
func CollectBook(bookDir string) (BookContext, error) {
	root, err := os.OpenRoot(bookDir)
	if err != nil {
		return BookContext{}, fmt.Errorf("open book directory: %w", err)
	}
	defer root.Close()
	rawBook, err := bundle.ReadRegularFileInRoot(root, "book.json", bundle.MaxBookMetadataBytes)
	if err != nil {
		return BookContext{}, fmt.Errorf("open book.json: %w", err)
	}
	var manifest bookManifest
	if err := json.Unmarshal(rawBook, &manifest); err != nil {
		return BookContext{}, fmt.Errorf("parse book.json: %w", err)
	}
	if len(manifest.Chapters) == 0 {
		return BookContext{}, fmt.Errorf("book.json contains no chapters")
	}
	plan, hasPlan, err := bundle.ReadReadingPlanInRoot(root)
	if err != nil {
		return BookContext{}, err
	}
	context := BookContext{
		SchemaVersion: SchemaVersion,
		BookDir:       bookDir,
		Title:         manifest.Title,
		Chapters:      make([]ChapterContext, 0, len(manifest.Chapters)),
		Collisions:    []Collision{},
	}
	for position, chapter := range manifest.Chapters {
		entry := ChapterContext{
			Index:           chapter.Index,
			StableID:        chapter.StableID,
			Slug:            chapter.Slug,
			Prefix:          fmt.Sprintf("c%02d", position+1),
			Title:           chapter.Title,
			Role:            chapter.Role,
			ReaderQuestions: []string{},
			Avoid:           []string{},
		}
		if entry.Index < 1 {
			entry.Index = position + 1
		}
		entry.Tier = bundle.DefaultTierForRole(chapter.Role)
		if hasPlan && plan.ConfirmedByUser {
			if planned, ok := plan.TierFor(position, chapter.Index, chapter.StableID, chapter.Slug, chapter.Title); ok {
				entry.Tier = planned.Tier
			}
		}
		entry.Flagship = entry.Tier == bundle.TierFlagship
		clean, resolveErr := secureChapterPath(chapter.DocPath)
		if resolveErr != nil {
			context.Issues = append(context.Issues, &Issue{
				Code: "INVALID_BOOK_CHAPTER", Chapter: entry.Prefix,
				Message: resolveErr.Error(), Hint: "Repair book.json so every chapter path stays inside the book directory.",
			})
			context.Chapters = append(context.Chapters, entry)
			continue
		}
		collectChapter(root, clean, &entry, &context)
		context.Chapters = append(context.Chapters, entry)
	}
	context.Collisions = Analyze(context.Chapters)
	switch {
	case len(context.Issues) > 0:
		context.Status = StatusInvalid
	case len(context.Collisions) > 0:
		context.Status = StatusCollisions
	default:
		context.Status = StatusOK
	}
	return context, nil
}

type bookManifest struct {
	Title    string `json:"title"`
	Chapters []struct {
		Index    int    `json:"index"`
		StableID string `json:"stableId"`
		Slug     string `json:"slug"`
		Title    string `json:"title"`
		DocPath  string `json:"docPath"`
		Role     string `json:"role"`
	} `json:"chapters"`
}

func secureChapterPath(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.ContainsRune(trimmed, 0) || strings.Contains(trimmed, `\`) || path.IsAbs(trimmed) {
		return "", fmt.Errorf("unsafe book chapter path %q", raw)
	}
	clean := path.Clean(trimmed)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("book chapter path %q escapes the book directory", raw)
	}
	return clean, nil
}

// collectChapter reads the chapter's brief, record, and skeleton. A failure to
// read one optional artifact is reported as a design issue, never as a hard
// book failure, so one broken chapter cannot hide the rest of the book.
func collectChapter(root *os.Root, clean string, entry *ChapterContext, context *BookContext) {
	dir := path.Dir(clean)
	metaDir := path.Join(dir, ".deepread")
	viewRel := path.Join(dir, "."+path.Base(clean)+".genui.json")

	if raw, err := bundle.ReadRegularFileInRoot(root, path.Join(metaDir, review.FileName), 1<<20); err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			context.Issues = append(context.Issues, &Issue{Code: "INVALID_REVIEW_RECORD", Chapter: entry.Prefix, Message: err.Error()})
		}
	} else {
		var record review.Record
		if err := json.Unmarshal(raw, &record); err != nil {
			context.Issues = append(context.Issues, &Issue{Code: "INVALID_REVIEW_RECORD", Chapter: entry.Prefix, Message: err.Error()})
		} else {
			entry.HasReviewRecord = true
			entry.Claims = len(record.Claims)
			for _, claim := range record.Claims {
				entry.claimIDs = append(entry.claimIDs, claim.ID)
			}
		}
	}

	if raw, err := bundle.ReadRegularFileInRoot(root, path.Join(metaDir, FileName), 1<<20); err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			context.Issues = append(context.Issues, &Issue{Code: "INVALID_DESIGN_BRIEF", Chapter: entry.Prefix, Message: err.Error()})
		}
	} else {
		var brief Brief
		if err := json.Unmarshal(raw, &brief); err != nil {
			context.Issues = append(context.Issues, &Issue{Code: "INVALID_DESIGN_BRIEF", Chapter: entry.Prefix, Message: err.Error()})
		} else {
			entry.HasBrief = true
			entry.Genre = brief.Genre
			entry.ReaderQuestions = nonEmpty(brief.ReaderQuestions)
			entry.Avoid = nonEmpty(brief.Avoid)
			spine := brief.Spine
			spine.Fingerprint = SpineFingerprint(spine)
			signature := brief.Signature
			signature.Fingerprint = SignatureFingerprint(signature)
			signature.BoundClaimIDs = nonEmpty(signature.BoundClaimIDs)
			entry.Spine = &spine
			entry.Signature = &signature
			entry.Rhythm = &brief.Rhythm
			entry.ArtDirection = brief.ArtDirection
			entry.SpineFingerprint = spine.Fingerprint
			entry.SignatureFingerprint = signature.Fingerprint
			if brief.ArtDirection != nil {
				theme, _ := ResolveTheme(*brief.ArtDirection)
				entry.Theme = &theme
			}
			if issues, ok := Validate(brief, Options{Flagship: entry.Flagship, LiveClaimIDs: entry.claimIDs, HasReviewRecord: entry.HasReviewRecord}).(*Issues); ok && issues != nil {
				for _, issue := range issues.Issues {
					copied := *issue
					copied.Chapter = entry.Prefix
					entry.Issues = append(entry.Issues, &copied)
					context.Issues = append(context.Issues, &copied)
				}
			}
		}
	}

	docBytes, _ := bundle.ReadRegularFileInRoot(root, clean, 32<<20)
	if raw, err := bundle.ReadRegularFileInRoot(root, viewRel, 16<<20); err == nil && len(raw) > 0 {
		entry.Skeleton = skeletonFromView(string(raw), docBytes)
		entry.SkeletonFingerprint = SkeletonFingerprint(entry.Skeleton)
	}
}

// skeletonFromView derives the module skeleton from the chapter's v3 sidecar.
// A malformed sidecar simply yields no skeleton; the exporter reports the real
// validation error when the chapter is delivered.
func skeletonFromView(raw string, docBytes []byte) []string {
	parsed, err := view.ReadView([]byte(raw))
	if err != nil {
		return nil
	}
	validated, err := view.ValidateForExport("", docBytes, parsed.Statements, parsed.Envelope.Sources, bundle.ProfileCanvas)
	if err != nil {
		return nil
	}
	skeletons := make([]string, 0, len(validated.Modules))
	for _, module := range validated.Modules {
		skeletons = append(skeletons, module.Skeleton)
	}
	return skeletons
}

// Analyze reports spine and module-skeleton collisions across flagship chapters.
// When no chapter is explicitly flagship, chapters carrying a brief are compared:
// a design brief is itself a declaration of flagship treatment.
func Analyze(chapters []ChapterContext) []Collision {
	targets := make([]ChapterContext, 0, len(chapters))
	for _, chapter := range chapters {
		if chapter.Flagship && chapter.HasBrief {
			targets = append(targets, chapter)
		}
	}
	if len(targets) == 0 {
		for _, chapter := range chapters {
			if chapter.HasBrief {
				targets = append(targets, chapter)
			}
		}
	}
	if len(targets) < 2 {
		return []Collision{}
	}
	collisions := []Collision{}
	collisions = append(collisions, groupCollisions(targets, "spine", func(chapter ChapterContext) string {
		return chapter.SpineFingerprint
	})...)
	collisions = append(collisions, groupCollisions(targets, "skeleton", func(chapter ChapterContext) string {
		return chapter.SkeletonFingerprint
	})...)
	sort.SliceStable(collisions, func(i, j int) bool {
		if collisions[i].Kind != collisions[j].Kind {
			return collisions[i].Kind < collisions[j].Kind
		}
		return collisions[i].Fingerprint < collisions[j].Fingerprint
	})
	return collisions
}

func groupCollisions(chapters []ChapterContext, kind string, fingerprint func(ChapterContext) string) []Collision {
	groups := map[string][]ChapterContext{}
	order := []string{}
	for _, chapter := range chapters {
		value := fingerprint(chapter)
		if value == "" {
			continue
		}
		if _, seen := groups[value]; !seen {
			order = append(order, value)
		}
		groups[value] = append(groups[value], chapter)
	}
	out := []Collision{}
	for _, value := range order {
		group := groups[value]
		if len(group) < 2 {
			continue
		}
		labels := make([]string, 0, len(group))
		titles := make([]string, 0, len(group))
		for _, chapter := range group {
			labels = append(labels, chapter.Prefix)
			titles = append(titles, fmt.Sprintf("%s (%s)", chapter.Prefix, chapter.Title))
		}
		collision := Collision{
			Code:        "SKELETON_COLLISION",
			Kind:        kind,
			Fingerprint: value,
			Chapters:    labels,
		}
		if kind == "spine" {
			collision.Message = fmt.Sprintf("flagship chapters %s share the narrative spine fingerprint %s", strings.Join(titles, " and "), value)
			collision.Prompt = "Review prompt: give one chapter a different argument movement (reader question, evidence order, or turn) so the book does not read the same story twice."
		} else {
			collision.Message = fmt.Sprintf("flagship chapters %s share the module skeleton %s", strings.Join(titles, " and "), DescribeSkeleton(group[0].Skeleton))
			collision.Prompt = "Review prompt: replace the repeated module recipe in one chapter with its own signature graphic or a different explanatory medium, then regenerate the review sheet."
		}
		out = append(out, collision)
	}
	return out
}

// DescribeSkeleton renders a human-readable module skeleton for review prompts.
func DescribeSkeleton(skeleton []string) string {
	parts := make([]string, 0, len(skeleton))
	for _, module := range skeleton {
		if strings.TrimSpace(module) == "" {
			parts = append(parts, "(prose only)")
			continue
		}
		parts = append(parts, "["+strings.ReplaceAll(module, "+", " + ")+"]")
	}
	if len(parts) == 0 {
		return "(no modules)"
	}
	return strings.Join(parts, " | ")
}

// ResolveChapterBrief loads and validates one chapter's brief with its live
// claim set, for callers that already have those two artifacts in hand.
func ResolveChapterBrief(brief Brief, flagship bool, record review.Record, hasRecord bool) (*Theme, error) {
	claimIDs := make([]string, 0, len(record.Claims))
	for _, claim := range record.Claims {
		claimIDs = append(claimIDs, claim.ID)
	}
	if err := Validate(brief, Options{
		Flagship: flagship, LiveClaimIDs: claimIDs, HasReviewRecord: hasRecord,
	}); err != nil {
		return nil, err
	}
	if brief.ArtDirection == nil {
		return nil, nil
	}
	theme, _ := ResolveTheme(*brief.ArtDirection)
	return &theme, nil
}

// ThemeFor returns the resolved theme of one brief.
func ThemeFor(brief Brief) *Theme {
	if brief.ArtDirection == nil {
		return nil
	}
	theme, _ := ResolveTheme(*brief.ArtDirection)
	return &theme
}
