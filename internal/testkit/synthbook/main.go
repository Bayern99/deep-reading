// Command synthbook materializes the original synthetic counterexample book
// (internal/testkit) and exports it to offline HTML variants so the optional
// Headless Chrome harness in scripts/verify_browser.py has real output to
// verify.
//
// It is a developer/CI helper, not part of the deepread binary:
//
//	go run ./internal/testkit/synthbook -o /tmp/deepread-synth
//	python3 scripts/verify_browser.py --html /tmp/deepread-synth/export/translated.html
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"deepread/internal/bundle"
	"deepread/internal/export"
	"deepread/internal/testkit"
)

func main() {
	out := flag.String("o", "", "output directory for the synthetic book and exports (required)")
	flag.Parse()
	if err := run(*out); err != nil {
		fmt.Fprintln(os.Stderr, "synthbook:", err)
		os.Exit(1)
	}
}

func run(out string) error {
	if out == "" {
		return fmt.Errorf("-o <dir> is required")
	}
	root, err := filepath.Abs(out)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return err
	}
	fixture, err := testkit.BuildBook(root)
	if err != nil {
		return fmt.Errorf("build fixture: %w", err)
	}
	exportDir := filepath.Join(root, "export")
	if err := os.MkdirAll(exportDir, 0o755); err != nil {
		return err
	}
	variants := []struct {
		name string
		mode string
		noJS bool
	}{
		{name: "translated", mode: bundle.ReadModeTranslated},
		{name: "original", mode: bundle.ReadModeOriginal},
		{name: "bilingual", mode: bundle.ReadModeBilingual},
		{name: "nojs", mode: bundle.ReadModeTranslated, noJS: true},
	}
	files := map[string]string{}
	for _, variant := range variants {
		path := filepath.Join(exportDir, variant.name+".html")
		result, err := export.ExportBook(fixture.BookDir, nil, path, export.ExportOptions{
			Mode: variant.mode,
			NoJS: variant.noJS,
			Lang: "zh-CN",
		})
		if err != nil {
			return fmt.Errorf("export %s: %w", variant.name, err)
		}
		files[variant.name] = path
		fmt.Fprintf(os.Stderr, "exported %-10s %7d bytes face=%s mode=%s chapters=%d modules=%d\n",
			variant.name, result.Bytes, result.Face, result.Mode, result.ChapterCount, result.ModuleCount)
	}
	return json.NewEncoder(os.Stdout).Encode(struct {
		Book    string            `json:"book"`
		Exports map[string]string `json:"exports"`
	}{Book: fixture.BookDir, Exports: files})
}
