package export

// Regression tests for the Block 3 R2 audit findings (N1–N5):
//   - N1: single-layout Art figures stay visible on desktop (>=600px), never hidden by .dr-fig-narrow
//   - N2: verify --book / --doc passes PresentationSurface for briefed flagship chapters and enforces design.Validate (P2-3)
//   - N3: inherited/relative font-size and negative letter-spacing in Art/SVG cannot bypass the 12px floor
//   - N4: <tspan> inside a claim-bound <text> inherits data-claim consistently with the compiler
//   - N5: tab-obfuscated URLs, inline style url(), and multi-candidate srcset are caught as EXTERNAL_RESOURCE_FORBIDDEN

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"deepread/internal/bundle"
	"deepread/internal/design"
	"deepread/internal/review"
	"deepread/internal/testkit"
	"deepread/internal/viz"
)

func TestArtSingleLayoutStaysVisibleAtDesktopWidth(t *testing.T) {
	fig := viz.Figure{
		ID:       "art-desktop",
		Kind:     "art",
		Title:    "Synthetic Art",
		Strategy: viz.StrategyReflow,
		SVG:      `<svg id="art-desktop" data-dr-art="true" viewBox="0 0 360 120"><text x="20" y="60" font-size="14">Safe</text></svg>`,
	}
	html := viz.RenderFigure(fig)
	if strings.Contains(html, "dr-fig-narrow") {
		t.Fatalf("single-layout Art without WideSVG was wrapped in .dr-fig-narrow (hidden at >=600px):\n%s", html)
	}
	if !strings.Contains(html, `<div class="dr-fig-canvas"><svg id="art-desktop"`) {
		t.Fatalf("expected always-visible .dr-fig-canvas wrapper for Art:\n%s", html)
	}
}

func TestVerifyBookAndDocPassForBriefedFlagshipAndCatchMissingRecord(t *testing.T) {
	dir := t.TempDir()
	bookDir := filepath.Join(dir, "book")
	fixture, err := testkit.BuildMiniBook(bookDir, "Briefed Flagship Verify", []testkit.ChapterSpec{{
		Index: 1, Slug: "flagship-briefed", Title: "Flagship Briefed", Role: testkit.RoleArticle,
		Blocks: []testkit.Block{
			{Kind: "h1", EN: "Flagship Briefed", ZH: "简报旗舰章"},
			{Kind: "h2", EN: "Findings", ZH: "发现"},
			{Kind: "p", EN: "Annual grant total reached 42 credits in 2026.", ZH: "2026 年拨款总额达到 42 信用单位。"},
		},
	}})
	if err != nil {
		t.Fatalf("build mini book: %v", err)
	}
	chapter, err := fixture.Chapter("flagship-briefed")
	if err != nil {
		t.Fatalf("lookup chapter: %v", err)
	}
	brief := design.Brief{
		SchemaVersion:   design.SchemaVersion,
		ChapterID:       "flagship-briefed",
		ReaderQuestions: []string{"How much funding reached the corridor in 2026?"},
		Genre:           design.GenreInvestigativeDossier,
		Spine:           design.Spine{Summary: "evidence -> mechanism -> caveat"},
		Signature:       design.Signature{Kind: "plot", BoundClaimIDs: []string{"c-main"}},
		Rhythm:          design.Rhythm{Summary: "opener then claim"},
		ArtDirection: &design.ArtDirection{
			Paper:  "#fbf8f2",
			Ink:    "#1c1b18",
			Muted:  "#57534e",
			Accent: "#8c3b2b",
		},
		Avoid: []string{"generic key-value dump"},
	}
	if err := design.Save(chapter.DocPath, brief); err != nil {
		t.Fatalf("save design brief: %v", err)
	}
	if err := testkit.AttachBriefedReviewRecord(*chapter, "c-main", "zh-CN", brief.PresentationSurface()); err != nil {
		t.Fatalf("attach briefed review record: %v", err)
	}
	if _, err := bundle.ConfigureReadingPlan(fixture.BookDir, bundle.ReadingPlanOptions{
		Init:        true,
		Confirm:     true,
		Assignments: map[string][]string{bundle.TierFlagship: {chapter.Slug}},
	}); err != nil {
		t.Fatalf("configure reading plan: %v", err)
	}

	outHTML := filepath.Join(dir, "out.html")
	if _, err := ExportBook(fixture.BookDir, nil, outHTML, ExportOptions{
		Mode: bundle.ReadModeTranslated, Lang: "zh-CN", AllChapters: true,
	}); err != nil {
		t.Fatalf("export briefed flagship book: %v", err)
	}

	// Both verify --book and verify --doc must pass using the brief's PresentationSurface.
	if _, err := Verify(outHTML, VerifyOptions{BookDir: fixture.BookDir}); err != nil {
		t.Fatalf("verify --book failed on fresh briefed flagship: %v", err)
	}
	if _, err := Verify(outHTML, VerifyOptions{DocPaths: []string{chapter.DocPath}}); err != nil {
		t.Fatalf("verify --doc failed on fresh briefed flagship: %v", err)
	}

	// Deleting the chapter review record must trigger SIGNATURE_UNBOUND_CLAIM in verify --book.
	if err := os.Remove(review.RecordPath(chapter.DocPath)); err != nil {
		t.Fatalf("remove review record: %v", err)
	}
	_, verifyErr := Verify(outHTML, VerifyOptions{BookDir: fixture.BookDir})
	if verifyErr == nil {
		t.Fatalf("verify --book accepted flagship brief with missing review record")
	}
	var designIssues *design.Issues
	if !errors.As(verifyErr, &designIssues) || !strings.Contains(verifyErr.Error(), "SIGNATURE_UNBOUND_CLAIM") {
		t.Fatalf("verify --book error = %v, want SIGNATURE_UNBOUND_CLAIM", verifyErr)
	}
}

func TestArtAndGeometryRejectInheritedRelativeFontSizesAndNegativeTracking(t *testing.T) {
	bindings := viz.Bindings{"c-1": {}}
	cases := []struct {
		name string
		art  viz.Art
		want string
	}{
		{
			name: "inherited group font-size",
			art: viz.Art{
				ID: "a-group", Title: "Group Size", Width: 360, Height: 120, Strategy: viz.StrategyReflow,
				Body: `<g font-size="4"><text x="20" y="60">Small label</text></g>`,
			},
			want: viz.CodeArtUnsafeSVG,
		},
		{
			name: "relative percentage font-size",
			art: viz.Art{
				ID: "a-pct", Title: "Pct Size", Width: 360, Height: 120, Strategy: viz.StrategyReflow,
				Body: `<text x="20" y="60" font-size="20%">Tiny label</text>`,
			},
			want: viz.CodeArtUnsafeSVG,
		},
		{
			name: "negative CSS letter-spacing",
			art: viz.Art{
				ID: "a-track", Title: "Track", Width: 360, Height: 120, Strategy: viz.StrategyReflow,
				Body: `<text x="20" y="60" font-size="14" class="tight">Crushed label</text>`,
				CSS:  []viz.ArtRule{{Selector: "#a-track .tight", Declarations: "letter-spacing:-6px"}},
			},
			want: viz.CodeArtUnsafeCSS,
		},
		{
			name: "calc negative attribute letter-spacing",
			art: viz.Art{
				ID: "a-calc-track", Title: "Calc Track", Width: 360, Height: 120, Strategy: viz.StrategyReflow,
				Body: `<text x="20" y="60" font-size="14" letter-spacing="calc(-6px)">Crushed label</text>`,
			},
			want: viz.CodeArtUnsafeSVG,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, diags := viz.CompileArt(tc.art, bindings, viz.Labels{}, viz.CompileOptions{})
			if !diags.Has(tc.want) {
				t.Fatalf("CompileArt(%s) = %#v, want %s", tc.name, diags.Issues, tc.want)
			}
		})
	}

	// Raw SVG geometry parser must also track inherited and relative font-sizes.
	for _, rawSVG := range []string{
		`<svg viewBox="0 0 360 120"><g font-size="4"><text x="20" y="60">Tiny</text></g></svg>`,
		`<svg viewBox="0 0 360 120"><text x="20" y="60" font-size="20%">Tiny</text></svg>`,
		`<svg viewBox="0 0 360 120"><text x="20" y="60" font-size="14"><tspan font-size="4">Tiny</tspan></text></svg>`,
	} {
		geo, ok := viz.ParseSVG(rawSVG)
		if !ok {
			t.Fatalf("ParseSVG failed on valid SVG %q", rawSVG)
		}
		diags := viz.Check(geo, viz.Options{})
		if !diags.Has(viz.CodeFontTooSmall) {
			t.Fatalf("viz.Check(%q) missed sub-12px font: %#v", rawSVG, diags.Issues)
		}
	}
}

func TestSignalVerifyAllowsClaimBoundTspanAndCatchesObfuscatedRemoteResources(t *testing.T) {
	boundTspan := []byte(`<!doctype html><html><body><svg id="art-t" data-dr-art="true" viewBox="0 0 360 120"><text x="20" y="60" font-size="14" data-claim="c-1">Count <tspan>42</tspan></text></svg></body></html>`)
	for _, issue := range signalIntegrityIssues(boundTspan) {
		if issue.Code == CodeArtUnboundFact {
			t.Fatalf("tspan inside claim-bound <text> was falsely rejected: %#v", issue)
		}
	}

	probes := []struct {
		name string
		html string
	}{
		{"tab-obfuscated scheme", `<!doctype html><html><body><img src="ht&#9;tps://evil.example/a.png"></body></html>`},
		{"inline style remote url", `<!doctype html><html><body><div style="background:url(https://evil.example/bg.png)">x</div></body></html>`},
		{"multi-candidate srcset", `<!doctype html><html><body><img srcset="data:image/png;base64,AA== 1x, https://evil.example/2x.png 2x"></body></html>`},
	}
	for _, probe := range probes {
		t.Run(probe.name, func(t *testing.T) {
			issues := externalResourceIssues([]byte(probe.html))
			if len(issues) == 0 || issues[0].Code != CodeExternalResource {
				t.Fatalf("%s: externalResourceIssues = %#v, want %s", probe.name, issues, CodeExternalResource)
			}
		})
	}
}
