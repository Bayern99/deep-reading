package review

// White-box coverage for the three Reviewed Reading Record contracts a formal
// delivery depends on: a declared target language must be complete, a quoted
// figure may not drift from the structured value, and a unit label must be
// localized rather than leaked from the authoring language.

import (
	"strings"
	"testing"
)

func TestClaimValueDisplayLocalizesUnits(t *testing.T) {
	claim := Claim{
		ID: "c-amount",
		Meaning: Meaning{
			Unit:  "million credits",
			Value: &Number{Amount: "20", Unit: "million credits", UnitLabels: map[string]string{"zh-CN": "百万合成信用单位"}},
		},
	}
	for _, tc := range []struct {
		lang string
		want string
	}{
		{"zh-CN", "20 百万合成信用单位"},
		{"zh", "20 百万合成信用单位"},
		{"en", "20 million credits"},
		{"ja", "20 million credits"},
	} {
		if got := ClaimValueDisplay(claim, tc.lang); got != tc.want {
			t.Errorf("ClaimValueDisplay(%s) = %q, want %q", tc.lang, got, tc.want)
		}
	}
	percent := Claim{ID: "c-percent", Meaning: Meaning{Value: &Number{Amount: "47", Unit: "%"}}}
	if got := ClaimValueDisplay(percent, "zh-CN"); got != "47%" {
		t.Errorf("percent display = %q, want 47%%", got)
	}
	if got := ClaimValueDisplay(Claim{ID: "none"}, "zh-CN"); got != "" {
		t.Errorf("valueless claim display = %q, want empty", got)
	}
}

func languageRecord() Record {
	return Record{
		SchemaVersion: SchemaVersion,
		ChapterID:     "chapter",
		Langs:         []string{"zh-CN", "en"},
		Expressions: []Expression{
			{ID: "claim:c1", Langs: map[string]ExpressionText{
				"zh-CN": {Text: "甲"}, "en": {Text: "A"},
			}},
			{ID: "claim:c2", Langs: map[string]ExpressionText{
				"en": {Text: "B"},
			}},
		},
	}
}

func TestExpressionLanguageMustCarryTheDeclaredTarget(t *testing.T) {
	findings := &collector{}
	checkExpressionLanguages(languageRecord(), "zh-CN", findings)
	if len(findings.items) != 1 {
		t.Fatalf("findings = %#v", findings.items)
	}
	issue := findings.items[0]
	if issue.Code != "EXPRESSION_LANG_MISSING" || issue.Path != "expressions/claim:c2/zh-CN" {
		t.Fatalf("wrong diagnostic: %#v", issue)
	}
	if !strings.Contains(issue.Message, "zh-CN") {
		t.Fatalf("diagnostic does not name the missing language: %q", issue.Message)
	}

	// An ad-hoc language the record does not declare keeps the documented
	// fallback chain instead of demanding a translation that no reviewer wrote.
	findings = &collector{}
	checkExpressionLanguages(languageRecord(), "fr", findings)
	if len(findings.items) != 0 {
		t.Fatalf("undeclared language demanded an expression: %#v", findings.items)
	}

	// A base-language entry satisfies a regional target.
	record := languageRecord()
	record.Expressions[1].Langs = map[string]ExpressionText{"zh": {Text: "乙"}}
	findings = &collector{}
	checkExpressionLanguages(record, "zh-CN", findings)
	if len(findings.items) != 0 {
		t.Fatalf("base-language variant rejected: %#v", findings.items)
	}
}

func valueRecord(zh string) Record {
	return Record{
		SchemaVersion: SchemaVersion,
		ChapterID:     "chapter",
		Langs:         []string{"zh-CN", "en"},
		Claims: []Claim{{
			ID: "c-base", Kind: KindReported,
			Meaning: Meaning{Subject: "基线支持率", Unit: "%", Value: &Number{Amount: "47", Unit: "%"}},
		}},
		Expressions: []Expression{
			{ID: "claim:c-base", Langs: map[string]ExpressionText{"zh-CN": {Text: zh}}},
		},
	}
}

func TestExpressionValuesCannotDriftFromTheReviewedFigure(t *testing.T) {
	// A hand-typed percentage that contradicts the reviewed value is a hard
	// rejection: the wording and the meaning would otherwise disagree.
	findings := &collector{}
	checkExpressionValues(valueRecord("基线支持率为 46%。"), nil, findings)
	if len(findings.items) != 1 || findings.items[0].Code != "EXPRESSION_VALUE_MISMATCH" {
		t.Fatalf("contradicting figure was accepted: %#v", findings.items)
	}
	if findings.items[0].Path != "expressions/claim:c-base/zh-CN" {
		t.Fatalf("diagnostic does not name the expression and language: %#v", findings.items[0])
	}

	for _, zh := range []string{
		"基线支持率为 47%。",              // the reviewed figure
		"基线支持率保持稳定。",               // no figure at all
		"基线支持率为 {{value:c-base}}。", // the slot cannot drift
		"基线支持率从 40% 升到 47%。",       // one literal agrees with the value
	} {
		findings = &collector{}
		checkExpressionValues(valueRecord(zh), nil, findings)
		if len(findings.items) != 0 {
			t.Errorf("legitimate wording %q rejected: %#v", zh, findings.items)
		}
	}

	// A unit-bearing amount follows the same rule.
	amount := Record{
		SchemaVersion: SchemaVersion,
		Langs:         []string{"en"},
		Claims: []Claim{{
			ID: "c-amount", Kind: KindReported,
			Meaning: Meaning{Subject: "承诺总额", Unit: "million credits",
				Value: &Number{Amount: "20", Unit: "million credits"}},
		}},
		Expressions: []Expression{
			{ID: "claim:c-amount", Langs: map[string]ExpressionText{
				"en": {Text: "The reviewed total is 25 million credits."},
			}},
		},
	}
	findings = &collector{}
	checkExpressionValues(amount, nil, findings)
	if len(findings.items) != 1 || findings.items[0].Code != "EXPRESSION_VALUE_MISMATCH" {
		t.Fatalf("contradicting amount was accepted: %#v", findings.items)
	}
	amount.Expressions[0].Langs["en"] = ExpressionText{Text: "The reviewed total is 20 million credits."}
	findings = &collector{}
	checkExpressionValues(amount, nil, findings)
	if len(findings.items) != 0 {
		t.Fatalf("matching amount rejected: %#v", findings.items)
	}

	// A computed claim is checked against its Go-recomputed result.
	computedRecord := Record{
		SchemaVersion: SchemaVersion,
		Langs:         []string{"zh-CN"},
		Claims: []Claim{{
			ID: "c-derived", Kind: KindComputed, Meaning: Meaning{Subject: "降幅", Unit: "%"},
		}},
		Expressions: []Expression{
			{ID: "claim:c-derived", Langs: map[string]ExpressionText{"zh-CN": {Text: "合并降幅为 41.06%。"}}},
		},
	}
	computations := []Computed{{ID: "k1", ClaimID: "c-derived", Display: "48.06%", Unit: "%"}}
	findings = &collector{}
	checkExpressionValues(computedRecord, computations, findings)
	if len(findings.items) != 1 || findings.items[0].Code != "EXPRESSION_VALUE_MISMATCH" {
		t.Fatalf("recomputed value drift was accepted: %#v", findings.items)
	}
}
