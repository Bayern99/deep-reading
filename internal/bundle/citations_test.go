package bundle

import (
	"errors"
	"testing"
)

const citationTestDoc = `# Report

## Alpha

First alpha paragraph.

Second alpha paragraph.

## Beta

Beta paragraph.
`

func citationTestModules() []ModuleBinding {
	return []ModuleBinding{
		{Statement: "alpha", Sections: []SourceBinding{{SourceID: "a", Heading: "Alpha", Occurrence: 1}}},
		{Statement: "beta", Sections: []SourceBinding{{SourceID: "b", Heading: "Beta", Occurrence: 1}}},
	}
}

func TestValidateCitationsChecksStatementSourceBlockAndSection(t *testing.T) {
	blocks := ExtractBlocks([]byte(citationTestDoc), Manifest{})
	modules := citationTestModules()
	valid := CitationMap{
		"alpha": {"a": {blocks[2].ID, blocks[3].ID}},
		"beta":  {"b": {blocks[5].ID}},
	}
	if err := ValidateCitations([]byte(citationTestDoc), Manifest{}, valid, modules); err != nil {
		t.Fatalf("valid multi-paragraph citations rejected: %v", err)
	}

	for _, tc := range []struct {
		name      string
		citations CitationMap
		code      string
		path      string
	}{
		{name: "deleted statement", citations: CitationMap{"gone": {"a": {blocks[2].ID}}}, code: "CITATION_STATEMENT_NOT_FOUND", path: "/citations/gone"},
		{name: "stale source", citations: CitationMap{"alpha": {"b": {blocks[2].ID}}}, code: "CITATION_SOURCE_MISMATCH", path: "/citations/alpha/b"},
		{name: "unknown block", citations: CitationMap{"alpha": {"a": {"b00000000"}}}, code: "CITATION_BLOCK_NOT_FOUND", path: "/citations/alpha/a/0"},
		{name: "cross section block", citations: CitationMap{"alpha": {"a": {blocks[5].ID}}}, code: "CITATION_BLOCK_SECTION_MISMATCH", path: "/citations/alpha/a/0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateCitations([]byte(citationTestDoc), Manifest{}, tc.citations, modules)
			var citation *CitationError
			if !errors.As(err, &citation) || citation.Code != tc.code || citation.Path != tc.path {
				t.Fatalf("got %#v (%v), want %s at %s", citation, err, tc.code, tc.path)
			}
		})
	}
}

func TestMergeCitationsForCommitPrunesOnlyInheritedOrphans(t *testing.T) {
	blocks := ExtractBlocks([]byte(citationTestDoc), Manifest{})
	modules := citationTestModules()[1:] // alpha was deleted by a full write
	inherited := CitationMap{
		"alpha": {"a": {blocks[2].ID}},
		"beta":  {"b": {blocks[5].ID}, "stale": {blocks[5].ID}},
	}
	merged, err := MergeCitationsForCommit([]byte(citationTestDoc), Manifest{}, inherited, nil, modules)
	if err != nil {
		t.Fatal(err)
	}
	if len(merged) != 1 || len(merged["beta"]) != 1 || merged["beta"]["b"][0] != blocks[5].ID {
		t.Fatalf("inherited orphan pruning removed valid beta evidence: %#v", merged)
	}

	_, err = MergeCitationsForCommit([]byte(citationTestDoc), Manifest{}, inherited,
		CitationMap{"beta": {"b": {blocks[2].ID}}}, modules)
	var citation *CitationError
	if !errors.As(err, &citation) || citation.Code != "CITATION_BLOCK_SECTION_MISMATCH" {
		t.Fatalf("explicit invalid citation was silently pruned: %v", err)
	}
}

func TestChineseLanguagePurityAllowsGlossesProperNounsAndAcronyms(t *testing.T) {
	for _, text := range []string{
		"黑粉（black mass）的出口限制",
		"欧美对华电动车与黑 mass 的出口限制",
		"中文，black mass 尚未翻译",
	} {
		if text == "黑粉（black mass）的出口限制" {
			if word := UnglossedLowercaseLatin(text); word != "" {
				t.Fatalf("legitimate gloss rejected as %q", word)
			}
			continue
		}
		if word := UnglossedLowercaseLatin(text); word == "" {
			t.Fatalf("half-translated text passed: %q", text)
		}
	}
	for _, text := range []string{
		"WHO、AI、GDP、USD、DNA 与 COVID-19 都是合法缩写。",
		"Evo 2 与 Tesla 是合法专名。",
		"Original English quotations remain valid without Han prose.",
		"采用 mRNA 技术与 500 kg 标准。",
	} {
		if word := UnglossedLowercaseLatin(text); word != "" {
			t.Errorf("legitimate mixed-language text %q rejected at %q", text, word)
		}
	}
}
