package export

import (
	"fmt"
	"strings"

	"deepread/internal/bundle"
	"deepread/internal/design"
	"deepread/internal/view"
)

// chapterDesignAttrs renders the bounded chapter identity attributes on the
// chapter container. Only validated enum values reach the markup.
func chapterDesignAttrs(chapter *exportChapter) string {
	if chapter.brief == nil {
		return ""
	}
	attrs := ` data-designed="true"`
	if chapter.theme == nil {
		return attrs
	}
	return attrs +
		` data-density="` + chapter.theme.Density + `"` +
		` data-voice="` + chapter.theme.Voice + `"` +
		` data-header-style="` + chapter.theme.HeaderStyle + `"`
}

// chapterThemeCSS injects validated per-chapter custom properties scoped
// strictly to that chapter's container. The book-level frame, navigation, TOC,
// type scale, and reader controls stay global and unchanged (ADR 0008 D5).
func chapterThemeCSS(chapters []*exportChapter) string {
	var b strings.Builder
	for _, chapter := range chapters {
		if chapter.brief == nil || chapter.theme == nil {
			continue
		}
		b.WriteString(design.ThemeCSS("#"+chapter.prefix, *chapter.theme))
	}
	return b.String()
}

// designChapterContexts projects the prepared delivery into the aggregation the
// collision analyzer consumes, so export and `design-context` agree exactly.
func designChapterContexts(chapters []*exportChapter) []design.ChapterContext {
	out := make([]design.ChapterContext, 0, len(chapters))
	for _, chapter := range chapters {
		entry := design.ChapterContext{
			Index:    chapter.number,
			StableID: chapter.stableID,
			Slug:     chapter.slug,
			Prefix:   chapter.prefix,
			Title:    chapter.title,
			Role:     chapter.role,
			Tier:     chapter.tier,
			Flagship: chapter.tier == bundle.TierFlagship,
			HasBrief: chapter.brief != nil,
			Skeleton: view.ChapterSkeleton(chapter.validated),
		}
		entry.SkeletonFingerprint = design.SkeletonFingerprint(entry.Skeleton)
		if chapter.brief != nil {
			brief := *chapter.brief
			spine := brief.Spine
			spine.Fingerprint = design.SpineFingerprint(spine)
			entry.Spine = &spine
			entry.SpineFingerprint = spine.Fingerprint
			signature := brief.Signature
			signature.Fingerprint = design.SignatureFingerprint(signature)
			entry.Signature = &signature
			entry.SignatureFingerprint = signature.Fingerprint
			entry.Genre = brief.Genre
			entry.ReaderQuestions = brief.ReaderQuestions
			entry.Avoid = brief.Avoid
			entry.ArtDirection = brief.ArtDirection
			entry.Theme = chapter.theme
		}
		out = append(out, entry)
	}
	return out
}

// designWarnings reports cross-chapter spine and skeleton collisions as review
// prompts. They never block a delivery on their own: the design-context report
// and the offline review sheet are where an editor decides which chapter to
// redesign, and the delivery must stay generatable so that decision can be made.
func designWarnings(chapters []*exportChapter) []string {
	collisions := design.Analyze(designChapterContexts(chapters))
	warnings := make([]string, 0, len(collisions))
	for _, collision := range collisions {
		warnings = append(warnings, fmt.Sprintf("[%s:%s] %s %s", collision.Code, collision.Kind, collision.Message, collision.Prompt))
	}
	return warnings
}

// ReviewSheet returns the offline visual review sheet for a book, so a single
// command can produce it from the CLI.
func ReviewSheet(bookDir, outPath string, opts ExportOptions) (ReviewSheetResult, error) {
	return writeReviewSheet(bookDir, outPath, opts)
}
