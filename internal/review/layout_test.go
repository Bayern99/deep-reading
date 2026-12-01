package review

// Unit coverage for the Studio layout container contract (ADR 0008 §1, §6; #36).

import (
	"strings"
	"testing"
)

func layoutTestRecord(layout []LayoutBlock) Record {
	return Record{
		SchemaVersion: SchemaVersion,
		ChapterID:     "chapter",
		Claims: []Claim{
			{ID: "c-one", Kind: KindReported, Evidence: []string{"e"}},
			{ID: "c-two", Kind: KindReported, Evidence: []string{"e"}},
			{ID: "c-three", Kind: KindReported, Evidence: []string{"e"}},
		},
		Layout: layout,
	}
}

func layoutErrorCodes(record Record) []string {
	findings := &collector{}
	checkLayout(record, findings)
	codes := make([]string, 0, len(findings.items))
	for _, item := range findings.items {
		codes = append(codes, item.Code)
	}
	return codes
}

func TestLayoutContainersValidate(t *testing.T) {
	valid := layoutTestRecord([]LayoutBlock{
		{ID: "open", Kind: LayoutOpener, Chrome: ChromeFrameless, Standfirst: "standfirst:open", PullQuote: "c-one", DropCap: true},
		{ID: "record", Kind: LayoutMargin, Chrome: ChromeMinimal, AsideTitle: "aside", ClaimIDs: []string{"c-two"}, Aside: []string{"c-three"}},
	})
	if codes := layoutErrorCodes(valid); len(codes) != 0 {
		t.Fatalf("valid layout was rejected: %v", codes)
	}

	cases := []struct {
		name   string
		layout []LayoutBlock
		want   string
	}{
		{"unknown kind", []LayoutBlock{{ID: "x", Kind: "carousel-of-doom", ClaimIDs: []string{"c-one"}}}, "LAYOUT_UNKNOWN_KIND"},
		{"duplicate id", []LayoutBlock{
			{ID: "dup", Kind: LayoutSpread, ClaimIDs: []string{"c-one"}},
			{ID: "dup", Kind: LayoutSpread, ClaimIDs: []string{"c-two"}},
		}, "LAYOUT_INVALID_ID"},
		{"unknown chrome", []LayoutBlock{{ID: "x", Kind: LayoutSpread, Chrome: "glass", ClaimIDs: []string{"c-one"}}}, "LAYOUT_CHROME_UNKNOWN"},
		{"unknown claim", []LayoutBlock{{ID: "x", Kind: LayoutSpread, ClaimIDs: []string{"c-missing"}}}, "LAYOUT_CLAIM_UNKNOWN"},
		{"claim placed twice", []LayoutBlock{
			{ID: "a", Kind: LayoutSpread, ClaimIDs: []string{"c-one"}},
			{ID: "b", Kind: LayoutSpread, ClaimIDs: []string{"c-one"}},
		}, "LAYOUT_CLAIM_DUPLICATE"},
		{"opener without lead", []LayoutBlock{{ID: "x", Kind: LayoutOpener}}, "LAYOUT_OPENER_INCOMPLETE"},
		{"empty spread", []LayoutBlock{{ID: "x", Kind: LayoutSpread}}, "LAYOUT_SPREAD_EMPTY"},
		{"margin without rail", []LayoutBlock{{ID: "x", Kind: LayoutMargin, ClaimIDs: []string{"c-one"}}}, "LAYOUT_MARGIN_EMPTY"},
		{"split with one pane", []LayoutBlock{{ID: "x", Kind: LayoutSplit, Panes: []LayoutPane{{ClaimIDs: []string{"c-one"}}}}}, "LAYOUT_SPLIT_INVALID"},
		{"steps without a stage", []LayoutBlock{{ID: "x", Kind: LayoutSteps, Steps: []LayoutStep{
			{ClaimIDs: []string{"c-one"}}, {ClaimIDs: []string{"c-two"}},
		}}}, "LAYOUT_STEPS_INCOMPLETE"},
		{"single-step ladder", []LayoutBlock{{ID: "x", Kind: LayoutSteps, Stage: []string{"c-one"}, Steps: []LayoutStep{
			{Title: "one", ClaimIDs: []string{"c-two"}},
		}}}, "LAYOUT_STEPS_INCOMPLETE"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			codes := layoutErrorCodes(layoutTestRecord(tc.layout))
			found := false
			for _, code := range codes {
				if code == tc.want {
					found = true
				}
			}
			if !found {
				t.Fatalf("codes = %v, want %s", codes, tc.want)
			}
		})
	}
}

func TestLayoutKindsAndChromesAreDocumented(t *testing.T) {
	for _, kind := range []string{LayoutSpread, LayoutMargin, LayoutSplit, LayoutSteps, LayoutOpener} {
		if !containsStringValue(KnownLayoutKinds, kind) {
			t.Fatalf("layout kind %q is missing from KnownLayoutKinds", kind)
		}
	}
	for _, chrome := range []string{ChromeCard, ChromeMinimal, ChromeFrameless} {
		if !containsStringValue(KnownChromes, chrome) {
			t.Fatalf("chrome %q is missing from KnownChromes", chrome)
		}
	}
	if got := ChromeFor(LayoutBlock{}); got != DefaultChrome {
		t.Fatalf("unspecified chrome resolved to %q, want the legacy default %q", got, DefaultChrome)
	}
	if got := ChromeFor(LayoutBlock{Chrome: ChromeFrameless}); got != ChromeFrameless {
		t.Fatalf("frameless chrome resolved to %q", got)
	}
	// The module names are deterministic and stay inside the openui v3 statement
	// identifier grammar.
	for _, block := range []LayoutBlock{
		{ID: "open", Kind: LayoutOpener},
		{ID: "record", Kind: LayoutMargin},
		{ID: "compare", Kind: LayoutSplit},
		{ID: "ladder", Kind: LayoutSteps},
		{ID: "plate", Kind: LayoutSpread},
		{ID: "9 bad id!", Kind: LayoutSpread},
	} {
		for _, name := range LayoutModuleNames(block) {
			if name == "" || strings.ContainsAny(name, " -()!") || name[0] == '0' {
				t.Fatalf("layout block %q compiled to unusable module name %q", block.ID, name)
			}
		}
	}
}

func containsStringValue(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
