package design

import (
	"strings"
	"testing"
)

func validBrief() Brief {
	return Brief{
		SchemaVersion:   SchemaVersion,
		ReaderQuestions: []string{"Can the queue clear faster than projects arrive?"},
		Genre:           GenreDataBrief,
		Spine:           Spine{Summary: "stalled promise → policy failure → who pays"},
		Signature:       Signature{Kind: "plot", BoundClaimIDs: []string{"c1"}},
		Rhythm:          Rhythm{Summary: "open on the number, slow for the definition, close on the caveat"},
		ArtDirection:    &ArtDirection{},
		Avoid:           []string{"pill-tagged bullet lists"},
	}
}

func issueCodes(err error) []string {
	if err == nil {
		return nil
	}
	issues, ok := err.(*Issues)
	if !ok {
		return []string{"<not-issues>"}
	}
	codes := make([]string, 0, len(issues.Issues))
	for _, issue := range issues.Issues {
		codes = append(codes, issue.Code)
	}
	return codes
}

func TestBriefRequiresSevenEditorialDecisions(t *testing.T) {
	if err := Validate(validBrief(), Options{}); err != nil {
		t.Fatalf("valid brief rejected: %v", err)
	}
	cases := []struct {
		name     string
		mutate   func(*Brief)
		wantCode string
		wantPath string
	}{
		{"readerQuestions", func(b *Brief) { b.ReaderQuestions = nil }, "DESIGN_BRIEF_INCOMPLETE", "readerQuestions"},
		{"blank reader question", func(b *Brief) { b.ReaderQuestions = []string{"  "} }, "DESIGN_BRIEF_INCOMPLETE", "readerQuestions"},
		{"genre", func(b *Brief) { b.Genre = " " }, "DESIGN_BRIEF_INCOMPLETE", "genre"},
		{"spine", func(b *Brief) { b.Spine = Spine{} }, "DESIGN_BRIEF_INCOMPLETE", "spine"},
		{"signature kind", func(b *Brief) { b.Signature.Kind = "" }, "DESIGN_BRIEF_INCOMPLETE", "signature/kind"},
		{"signature claims", func(b *Brief) { b.Signature.BoundClaimIDs = nil }, "SIGNATURE_UNBOUND_CLAIM", "signature/boundClaimIds"},
		{"rhythm", func(b *Brief) { b.Rhythm = Rhythm{} }, "DESIGN_BRIEF_INCOMPLETE", "rhythm"},
		{"artDirection", func(b *Brief) { b.ArtDirection = nil }, "DESIGN_BRIEF_INCOMPLETE", "artDirection"},
		{"avoid", func(b *Brief) { b.Avoid = []string{""} }, "DESIGN_BRIEF_INCOMPLETE", "avoid"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			brief := validBrief()
			tc.mutate(&brief)
			err := Validate(brief, Options{Flagship: true})
			if err == nil {
				t.Fatalf("incomplete brief was accepted")
			}
			issues := err.(*Issues)
			found := false
			for _, issue := range issues.Issues {
				if issue.Code == tc.wantCode && issue.Path == tc.wantPath {
					found = true
				}
			}
			if !found {
				t.Fatalf("missing %s at %s; got %v", tc.wantCode, tc.wantPath, issueCodes(err))
			}
		})
	}
}

func TestSignatureMustBindLiveClaimsWhenRecordExists(t *testing.T) {
	brief := validBrief()
	brief.Signature.BoundClaimIDs = []string{"c1", "c9"}
	err := Validate(brief, Options{
		Flagship:        true,
		HasReviewRecord: true,
		LiveClaimIDs:    []string{"c1", "c2"},
	})
	if err == nil {
		t.Fatalf("signature bound to an unknown claim was accepted")
	}
	issues := err.(*Issues)
	if issues.Issues[0].Code != "SIGNATURE_UNBOUND_CLAIM" || issues.Issues[0].Path != "signature/boundClaimIds" {
		t.Fatalf("unexpected issue: %v", issues.Issues[0])
	}
	if !strings.Contains(issues.Issues[0].Message, `"c9"`) {
		t.Fatalf("issue does not name the unknown claim: %s", issues.Issues[0].Message)
	}
	// A flagship signature with no review record names claims nothing can verify,
	// so the delivery gate refuses it instead of trusting the declaration.
	err = Validate(brief, Options{Flagship: true})
	if err == nil {
		t.Fatalf("an unrecorded flagship signature was accepted")
	}
	unrecorded := err.(*Issues)
	if len(unrecorded.Issues) != 2 {
		t.Fatalf("unrecorded flagship issues = %v", unrecorded.Issues)
	}
	for _, issue := range unrecorded.Issues {
		if issue.Code != "SIGNATURE_UNBOUND_CLAIM" || issue.Path != "signature/boundClaimIds" {
			t.Fatalf("unexpected issue: %v", issue)
		}
		if !strings.Contains(issue.Message, "no .deepread/review-record.json") {
			t.Fatalf("issue does not explain the missing record: %s", issue.Message)
		}
	}
	// A standard-tier chapter keeps the documented upgrade path: it may name the
	// claims its design will bind once the record is written.
	if err := Validate(brief, Options{}); err != nil {
		t.Fatalf("a standard chapter may name its intended claims: %v", err)
	}
}

func TestChapterThemeContrastIsEnforcedAtWCAGAA(t *testing.T) {
	if ratio, err := ContrastRatio("#000000", "#ffffff"); err != nil || ratio < 20.9 {
		t.Fatalf("black on white ratio = %v err=%v, want ~21", ratio, err)
	}
	pass := validBrief()
	pass.ArtDirection = &ArtDirection{
		Paper: "#fbfaf7", Surface: "#f1ede6", Ink: "#1b1a17", Muted: "#6d675e",
		Accent: "#7d5f4c", Density: DensityAiry, Voice: VoiceEditorialSans, HeaderStyle: HeaderBanner,
	}
	if err := Validate(pass, Options{}); err != nil {
		t.Fatalf("compliant theme rejected: %v", err)
	}
	fail := validBrief()
	fail.ArtDirection = &ArtDirection{Paper: "#ffffff", Ink: "#bbbbbb", Muted: "#cccccc", Accent: "#dddddd"}
	err := Validate(fail, Options{})
	if err == nil {
		t.Fatalf("low-contrast theme was accepted")
	}
	issues := err.(*Issues)
	codes := map[string]bool{}
	for _, issue := range issues.Issues {
		codes[issue.Code] = true
		if issue.Code == "THEME_CONTRAST_TOO_LOW" {
			if !strings.Contains(issue.Message, ":1") || !strings.Contains(issue.Message, "ink") && !strings.Contains(issue.Message, "muted") && !strings.Contains(issue.Message, "accent") {
				t.Fatalf("contrast issue does not report token and ratio: %s", issue.Message)
			}
			if issue.Path == "" || !strings.HasPrefix(issue.Path, "artDirection/") {
				t.Fatalf("contrast issue path = %q", issue.Path)
			}
		}
	}
	if !codes["THEME_CONTRAST_TOO_LOW"] {
		t.Fatalf("expected THEME_CONTRAST_TOO_LOW, got %v", issueCodes(err))
	}
	if len(codes) != 1 {
		t.Fatalf("unexpected extra theme issues: %v", issueCodes(err))
	}
}

func TestInvalidThemeTokensAreRejected(t *testing.T) {
	brief := validBrief()
	brief.ArtDirection = &ArtDirection{Paper: "rgb(250, 248, 245)", Density: "loose"}
	err := Validate(brief, Options{})
	if err == nil {
		t.Fatalf("non-hex color and unknown density were accepted")
	}
	for _, issue := range err.(*Issues).Issues {
		if issue.Code != "INVALID_THEME_TOKEN" {
			t.Fatalf("unexpected code %s", issue.Code)
		}
	}
}

func TestThemeCSSIsScopedAndBounded(t *testing.T) {
	theme, issues := ResolveTheme(ArtDirection{
		Paper: "#fbfaf7", Ink: "#1b1a17", Accent: "#7d5f4c", Density: DensityCompact, Voice: VoiceEditorialSans, HeaderStyle: HeaderBanner,
	})
	if len(issues) > 0 {
		t.Fatalf("theme issues: %v", issues)
	}
	css := ThemeCSS("#c02", theme)
	if !strings.HasPrefix(css, "#c02{--paper:#fbfaf7;") {
		t.Fatalf("theme CSS is not scoped to the chapter container: %s", css[:60])
	}
	if strings.Contains(css, "#c01") {
		t.Fatalf("theme CSS leaked into another chapter scope: %s", css)
	}
	if strings.Contains(css, "url(") || strings.Contains(css, "@import") || strings.Contains(css, "expression(") {
		t.Fatalf("theme CSS may not reference external resources: %s", css)
	}
	if !strings.Contains(css, "#c02 .dr-text") {
		t.Fatalf("density token did not reach a scoped rule: %s", css)
	}
}

func TestFingerprintsAreStableAndDiscriminating(t *testing.T) {
	first := SpineFingerprint(Spine{Summary: "Stalled promise  → policy failure → who pays"})
	second := SpineFingerprint(Spine{Summary: "stalled promise policy failure who pays"})
	if first == "" || first != second {
		t.Fatalf("normalized spine fingerprints differ: %s vs %s", first, second)
	}
	if other := SpineFingerprint(Spine{Summary: "one dataset, one question"}); other == first {
		t.Fatalf("different spines collide")
	}
	if got := SpineFingerprint(Spine{}); got != "" {
		t.Fatalf("empty spine fingerprint = %q, want empty", got)
	}
	skeletonA := SkeletonFingerprint([]string{"Chart"})
	skeletonB := SkeletonFingerprint([]string{"Chart"})
	skeletonC := SkeletonFingerprint([]string{"Quote+List"})
	if skeletonA != skeletonB || skeletonA == skeletonC {
		t.Fatalf("skeleton fingerprints are not discriminating")
	}
	if SkeletonFingerprint(nil) != "" {
		t.Fatalf("empty skeleton must not collide")
	}
}

func TestPresentationSurfaceExcludesSemantics(t *testing.T) {
	first := validBrief()
	second := validBrief()
	second.ArtDirection = &ArtDirection{Accent: "#7d5f4c", Density: DensityCompact}
	if first.PresentationSurface() == second.PresentationSurface() {
		t.Fatalf("art direction change did not move the presentation surface")
	}
	// A reader-question edit is editorial, not presentation: only art direction,
	// graphic kind, rhythm, and genre participate in the surface.
	third := validBrief()
	third.ReaderQuestions = []string{"A different reader question?"}
	if first.PresentationSurface() != third.PresentationSurface() {
		t.Fatalf("reader-question-only edit must not change the presentation surface")
	}
}
