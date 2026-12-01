package view

import (
	"errors"
	"testing"

	"deepread/internal/bundle"
)

func validateSkeletonFixture(t *testing.T, statements []string) error {
	t.Helper()
	raw := "# Doc\n\n## One\n\nProse one.\n\n## Two\n\nProse two.\n\n## Three\n\nProse three.\n"
	_, err := ValidateWithOptions("", []byte(raw), SplitStatementStrings(joinStatements(statements)), map[string]SourceRef{
		"s1": {Heading: "One", Occurrence: 1},
		"s2": {Heading: "Two", Occurrence: 1},
		"s3": {Heading: "Three", Occurrence: 1},
	}, ValidateOptions{Profile: bundle.ProfileCanvas, StrictEditorial: true})
	return err
}

func joinStatements(statements []string) string {
	out := ""
	for index, statement := range statements {
		if index > 0 {
			out += "\n"
		}
		out += statement
	}
	return out
}

func assertMonotone(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatalf("repeated skeleton was accepted")
	}
	var validation *ValidationError
	if !errors.As(err, &validation) || validation.Code != "MONOTONE_VIEW" {
		t.Fatalf("rejection = %v, want MONOTONE_VIEW", err)
	}
}

func TestMonotoneViewRejectsRepeatedCompositeSkeleton(t *testing.T) {
	err := validateSkeletonFixture(t, []string{
		"root = Col([m1, m2, m3])",
		`m1 = Source(["s1"], [Title("01 甲", "md"), Quote("引文一", "来源"), List([ListItem("要点一", "说明一", "标签")], "none")])`,
		`m2 = Source(["s2"], [Title("02 乙", "md"), Quote("引文二", "来源"), List([ListItem("要点二", "说明二", "标签")], "none")])`,
		`m3 = Source(["s3"], [Title("03 丙", "md"), Quote("引文三", "来源"), List([ListItem("要点三", "说明三", "标签")], "none")])`,
	})
	assertMonotone(t, err)
}

func TestMonotoneViewRejectsRepeatedSingleNonChartMedium(t *testing.T) {
	err := validateSkeletonFixture(t, []string{
		"root = Col([m1, m2, m3])",
		`m1 = Source(["s1"], [Title("01 甲", "md"), Quote("引文一", "来源")])`,
		`m2 = Source(["s2"], [Title("02 乙", "md"), Quote("引文二", "来源")])`,
		`m3 = Source(["s3"], [Title("03 丙", "md"), Quote("引文三", "来源")])`,
	})
	assertMonotone(t, err)
}

func TestMonotoneViewAllowsSmallMultiplesAndDistinctSkeletons(t *testing.T) {
	// Three single-series charts of the same measured quantity are small
	// multiples, and three genuinely different structures are a designed page.
	cases := [][]string{
		{
			"root = Col([m1, m2, m3])",
			`m1 = Source(["s1"], [Title("01 甲", "md"), Chart("bar", d1, "label", ["value"], "number", false, 220, {value: "数值"})])`,
			`m2 = Source(["s2"], [Title("02 乙", "md"), Chart("bar", d2, "label", ["value"], "number", false, 220, {value: "数值"})])`,
			`m3 = Source(["s3"], [Title("03 丙", "md"), Chart("bar", d3, "label", ["value"], "number", false, 220, {value: "数值"})])`,
			`d1 = [{label: "甲", value: 4}]`,
			`d2 = [{label: "乙", value: 5}]`,
			`d3 = [{label: "丙", value: 6}]`,
		},
		{
			"root = Col([m1, m2, m3])",
			`m1 = Source(["s1"], [Title("01 甲", "md"), Quote("引文一", "来源")])`,
			`m2 = Source(["s2"], [Title("02 乙", "md"), Chart("bar", d1, "label", ["value"], "number", false, 220, {value: "数值"})])`,
			`m3 = Source(["s3"], [Title("03 丙", "md"), List([ListItem("要点一", "说明一", "标签")], "none", true)])`,
			`d1 = [{label: "甲", value: 4}]`,
		},
	}
	for index, statements := range cases {
		if err := validateSkeletonFixture(t, statements); err != nil {
			t.Fatalf("case %d rejected a legitimate page: %v", index, err)
		}
	}
}

func TestModuleSkeletonIgnoresChromeAndDeduplicates(t *testing.T) {
	// A skeleton is the structural medium, not the chrome. It ignores titles,
	// captions, badges, and prose, and de-duplicates repeated list items.
	raw := "# Doc\n\n## One\n\nProse.\n"
	result, err := ValidateForExport("", []byte(raw),
		SplitStatementStrings(`root = Col([m1, m2])
m1 = Source(["s1"], [Title("01 甲", "md"), List([ListItem("一", "说明"), ListItem("二", "说明")], "none"), Caption("图注")])
m2 = Source(["s1"], [Title("02 乙", "md"), List([ListItem("三", "说明")], "none")])`),
		map[string]SourceRef{"s1": {Heading: "One", Occurrence: 1}},
		bundle.ProfileCanvas)
	if err != nil {
		t.Fatalf("validate: %v", err)
	}
	if len(result.Modules) != 2 {
		t.Fatalf("modules = %d, want 2", len(result.Modules))
	}
	if result.Modules[0].Skeleton != "List+ListItem" || result.Modules[1].Skeleton != "List+ListItem" {
		t.Fatalf("skeletons = %q / %q, want List+ListItem for both", result.Modules[0].Skeleton, result.Modules[1].Skeleton)
	}
}
