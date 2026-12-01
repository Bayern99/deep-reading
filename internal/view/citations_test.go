package view

import (
	"os"
	"path/filepath"
	"testing"

	"deepread/internal/bundle"
)

func TestWriteAndPatchPreserveValidCitationsAndPruneOrphans(t *testing.T) {
	doc := filepath.Join(t.TempDir(), "article.md")
	if err := os.WriteFile(doc, []byte(sampleDoc), 0o644); err != nil {
		t.Fatal(err)
	}
	blocks := bundle.ExtractBlocks([]byte(sampleDoc), bundle.Manifest{})
	sources := map[string]SourceRef{
		"s1": {Heading: "§1 · Capital Surge", Occurrence: 1},
		"s2": {Heading: "§2 · Grid Queues", Occurrence: 1},
	}
	initial := "root = Col([alpha, beta])\n" +
		"alpha = Source([\"s1\"], [Chart(\"bar\", [{x: \"A\", y: 1}], \"x\", [\"y\"])])\n" +
		"beta = Source([\"s2\"], [Chart(\"bar\", [{x: \"B\", y: 2}], \"x\", [\"y\"])])"
	written, err := Write(doc, WriteOptions{
		StatementsText: initial, Sources: sources, Profile: bundle.ProfileCanvas,
		Citations: bundle.CitationMap{"alpha": {"s1": {blocks[3].ID}}, "beta": {"s2": {blocks[5].ID}}},
	})
	if err != nil {
		t.Fatal(err)
	}

	patched, err := Patch(doc, PatchOptions{
		Replace: []string{"alpha"}, ExpectHash: written.ViewHash,
		StatementsText: "alpha = Source([\"s1\"], [Chart(\"line\", [{x: \"A\", y: 1}], \"x\", [\"y\"])])",
		Citations:      bundle.CitationMap{"alpha": {"s1": {blocks[2].ID}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	citations, err := bundle.LoadCitations(doc)
	if err != nil {
		t.Fatal(err)
	}
	if citations["alpha"]["s1"][0] != blocks[2].ID || citations["beta"]["s2"][0] != blocks[5].ID {
		t.Fatalf("partial patch did not preserve untouched beta citation: %#v", citations)
	}

	renamed := "root = Col([alpha, gamma])\n" +
		"alpha = Source([\"s1\"], [Chart(\"bar\", [{x: \"A\", y: 1}], \"x\", [\"y\"])])\n" +
		"gamma = Source([\"s2\"], [Quote(\"Queue evidence\", \"Synthetic\")])"
	if _, err := Write(doc, WriteOptions{
		StatementsText: renamed, Sources: sources, Profile: bundle.ProfileCanvas,
		Citations: bundle.CitationMap{"gamma": {"s2": {blocks[5].ID}}},
	}); err != nil {
		t.Fatal(err)
	}
	citations, err = bundle.LoadCitations(doc)
	if err != nil {
		t.Fatal(err)
	}
	if citations["beta"] != nil || citations["alpha"]["s1"][0] != blocks[2].ID || citations["gamma"]["s2"][0] != blocks[5].ID {
		t.Fatalf("rename pruning did not preserve valid untouched/new citations: %#v", citations)
	}

	deleted := "root = Col([gamma])\ngamma = Source([\"s2\"], [Quote(\"Queue evidence\", \"Synthetic\")])"
	if _, err := Write(doc, WriteOptions{StatementsText: deleted, Sources: sources, Profile: bundle.ProfileCanvas}); err != nil {
		t.Fatal(err)
	}
	citations, err = bundle.LoadCitations(doc)
	if err != nil {
		t.Fatal(err)
	}
	if len(citations) != 1 || citations["alpha"] != nil || citations["gamma"]["s2"][0] != blocks[5].ID {
		t.Fatalf("deletion pruning removed the wrong entries: %#v", citations)
	}
	_ = patched
}
