package review_test

import (
	"deepread/internal/review"
	"testing"
)

// The visual review loop is presentation-only and capped at three rounds. A
// theme change must move the presentation digest and leave the semantic digest
// byte-identical, so restyling a chapter can never invalidate reviewed facts.
func TestVisualReviewRoundsArePresentationOnlyAndCapped(t *testing.T) {
	funding := buildFundingFixture(t)
	input := inputFor(t, funding.fixture)
	surfaceA := `{"accent":"#7d5f4c","density":"editorial"}`
	surfaceB := `{"accent":"#123456","density":"compact"}`

	base := review.ComputeDigestsWithSurface(funding.record, surfaceA)
	restyled := review.ComputeDigestsWithSurface(funding.record, surfaceB)
	if base.Semantic != restyled.Semantic {
		t.Fatalf("art direction change moved the semantic digest")
	}
	if base.Presentation == restyled.Presentation {
		t.Fatalf("art direction change did not move the presentation digest")
	}

	signed := review.SignWithSurface(funding.record, "visual-reviewer", review.VerdictApproved, "approved look A", "2026-12-05T00:00:00Z", surfaceA)
	signed.VisualReviews = []review.VisualReview{{
		Round: 1, Reviewer: "visual-reviewer", Verdict: review.VerdictApproved,
		ReviewedAt: "2026-12-05T00:00:00Z", PresentationDigest: base.Presentation,
	}}
	fresh, err := review.Validate(signed, review.ValidateOptions{Input: input, PresentationSurface: surfaceA})
	if err != nil {
		t.Fatalf("fresh visual review rejected: %v", err)
	}
	if fresh.Status != review.StatusFresh || fresh.VisualReviewStatus != review.VerdictApproved {
		t.Fatalf("fresh visual review status = %q/%q", fresh.Status, fresh.VisualReviewStatus)
	}

	// Theme-only change: semantics stay identical, presentation is stale, and a
	// formal delivery refuses it until the look is re-reviewed.
	drifted, err := review.Validate(signed, review.ValidateOptions{Input: input, PresentationSurface: surfaceB})
	if err != nil {
		t.Fatalf("presentation drift is structurally valid: %v", err)
	}
	if drifted.Status != review.StatusStalePresentation {
		t.Fatalf("theme change status = %q, want stale_presentation", drifted.Status)
	}
	if drifted.SemanticDigest != base.Semantic {
		t.Fatalf("theme change invalidated the semantic digest")
	}
	if drifted.PresentationDigest != restyled.Presentation {
		t.Fatalf("theme change did not update the presentation digest")
	}
	if _, err := review.Compile(signed, input, review.CompileOptions{Lang: "zh-CN", RequireApproved: true, PresentationSurface: surfaceB}); err == nil {
		t.Fatalf("a stale presentation compiled as a formal delivery")
	} else {
		assertCode(t, err, "STALE_PRESENTATION_REVIEW")
	}

	// Three rounds of independent verdicts are allowed and the latest one wins.
	withRounds := cloneRecord(t, signed)
	for round := 2; round <= review.MaxVisualReviewRounds; round++ {
		withRounds.VisualReviews = append(withRounds.VisualReviews, review.VisualReview{
			Round: round, Reviewer: "visual-reviewer", Verdict: review.VerdictApproved,
			PresentationDigest: base.Presentation,
		})
	}
	three, err := review.Validate(withRounds, review.ValidateOptions{Input: input, PresentationSurface: surfaceA})
	if err != nil {
		t.Fatalf("three visual rounds rejected: %v", err)
	}
	if three.VisualReviews != 3 || three.VisualReviewStatus != review.VerdictApproved {
		t.Fatalf("three-round status = %d/%q", three.VisualReviews, three.VisualReviewStatus)
	}

	// A fourth round is the editorial cap, not a suggestion.
	fourth := cloneRecord(t, withRounds)
	fourth.VisualReviews = append(fourth.VisualReviews, review.VisualReview{
		Round: 4, Verdict: review.VerdictApproved, PresentationDigest: base.Presentation,
	})
	if _, err := review.Validate(fourth, review.ValidateOptions{Input: input, PresentationSurface: surfaceA}); err == nil {
		t.Fatalf("a fourth visual review round was accepted")
	} else {
		assertCode(t, err, "VISUAL_REVIEW_ROUNDS_EXCEEDED")
	}

	// An approved visual review that observed another look reports stale
	// presentation, so a theme edit cannot masquerade as visually approved.
	staleVisual := cloneRecord(t, signed)
	staleVisual.VisualReviews[0].PresentationDigest = restyled.Presentation
	report, err := review.Validate(staleVisual, review.ValidateOptions{Input: input, PresentationSurface: surfaceA})
	if err != nil {
		t.Fatalf("stale visual review is structurally valid: %v", err)
	}
	if report.VisualReviewStatus != review.StatusStalePresentation {
		t.Fatalf("visual review status = %q, want stale_presentation", report.VisualReviewStatus)
	}
}

func TestVisualReviewRejectsInvalidRoundsAndVerdicts(t *testing.T) {
	funding := buildFundingFixture(t)
	input := inputFor(t, funding.fixture)
	record := cloneRecord(t, funding.record)
	record.VisualReviews = []review.VisualReview{
		{Round: 2, Verdict: review.VerdictApproved},
		{Round: 2, Verdict: "looks_nice"},
	}
	_, err := review.Validate(record, review.ValidateOptions{Input: input})
	if err == nil {
		t.Fatalf("invalid visual rounds were accepted")
	}
	codes := map[string]bool{}
	if many, ok := err.(*review.Errors); ok {
		for _, item := range many.Errors {
			codes[item.Code] = true
		}
	} else if one, ok := err.(*review.Error); ok {
		codes[one.Code] = true
	}
	if !codes["VISUAL_REVIEW_ROUND_INVALID"] || !codes["VISUAL_REVIEW_VERDICT_INVALID"] {
		t.Fatalf("unexpected codes: %v", codes)
	}
}
