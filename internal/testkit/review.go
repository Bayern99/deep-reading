package testkit

// Synthetic support for the #34 Reviewed Reading Record suites. Every fixture is
// original synthetic prose: no periodical text, no private artwork, and no
// machine paths ever enter a fixture.

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"

	"deepread/internal/bundle"
	"deepread/internal/review"
	"deepread/internal/view"
)

// ReviewProse is one synthetic prose block: an H1, an H2, or a paragraph.
type ReviewProse struct {
	Kind string // "h1", "h2", "p"
	EN   string
	ZH   string
}

// ReviewImage is one generated original figure of a reviewed chapter.
type ReviewImage struct {
	Path      string // chapter-relative, e.g. assets/figure-1.png
	Alt       string
	AltZH     string
	Seed      int
	Caption   string
	CaptionZH string
}

// ReviewContext exposes the live chapters' blocks and figure digest to the
// record builder, so a fixture never hard-codes a content-addressed id.
type ReviewContext struct {
	Blocks      []bundle.Block
	ImagePath   string
	ImageDigest string
}

// Block resolves the live block whose normalized text equals text.
func (c ReviewContext) Block(text string) (bundle.Block, error) {
	want := bundle.NormalizeBlockText(text)
	for _, block := range c.Blocks {
		if bundle.NormalizeBlockText(block.Text) == want {
			return block, nil
		}
	}
	return bundle.Block{}, fmt.Errorf("synthetic chapter has no block with text %q", text)
}

// ReviewedFixture is a materialized synthetic chapter carrying a review record.
type ReviewedFixture struct {
	Dir         string
	DocPath     string
	Manifest    bundle.Manifest
	Blocks      []bundle.Block
	ImagePath   string
	ImageDigest string
	Record      review.Record
}

// BuildReviewedChapter writes one synthetic chapter, its parallel zh-CN
// translation, one generated original image, and the reviewed record the build
// callback returns.
func BuildReviewedChapter(root, title string, prose []ReviewProse, figure *ReviewImage, build func(ReviewContext) (review.Record, error)) (*ReviewedFixture, error) {
	dir := root
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o755); err != nil {
		return nil, err
	}
	var raw strings.Builder
	translations := map[string]string{}
	for _, block := range prose {
		if block.Kind == "h1" || block.Kind == "h2" {
			raw.WriteString(strings.Repeat("#", map[string]int{"h1": 1, "h2": 2}[block.Kind]) + " " + block.EN + "\n\n")
		} else {
			raw.WriteString(block.EN + "\n\n")
		}
		translations[bundle.NormalizeBlockText(block.EN)] = block.ZH
	}
	imagePath := ""
	imageDigest := ""
	if figure != nil {
		payload, err := reviewPNG(figure.Seed)
		if err != nil {
			return nil, err
		}
		imagePath = figure.Path
		absolute := filepath.Join(dir, filepath.FromSlash(figure.Path))
		if err := os.MkdirAll(filepath.Dir(absolute), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(absolute, payload, 0o644); err != nil {
			return nil, err
		}
		imageDigest = bundle.SHA256Hex(payload)
		raw.WriteString("![" + figure.Alt + "](" + figure.Path + ")\n\n")
		if figure.Caption != "" {
			if figure.CaptionZH == "" {
				return nil, fmt.Errorf("synthetic figure %q has no zh-CN caption", figure.Path)
			}
			raw.WriteString(figure.Caption + "\n\n")
		}
		translations[bundle.NormalizeBlockText(figure.Alt)] = figure.AltZH
		if figure.Caption != "" {
			translations[bundle.NormalizeBlockText(figure.Caption)] = figure.CaptionZH
		}
	}
	docPath := filepath.Join(dir, "chapter.md")
	docRaw := raw.String()
	if err := os.WriteFile(docPath, []byte(docRaw), 0o644); err != nil {
		return nil, err
	}
	manifest := bundle.Manifest{
		SchemaVersion: bundle.ManifestSchemaVersion,
		BundleID:      "RV",
		DocID:         "chapter.md",
		Revision:      0,
		SourceDigest:  bundle.SHA256Hex([]byte(docRaw)),
		Profile:       bundle.ProfileCanvas,
		Reader:        &bundle.ReaderConfig{SourceLang: "en", TargetLang: "zh-CN", Mode: bundle.ReadModeTranslated},
	}
	if err := bundle.SaveManifest(docPath, manifest); err != nil {
		return nil, err
	}
	blocks := bundle.ExtractBlocks([]byte(docRaw), manifest)
	entries := make([]bundle.TranslationEntry, 0, len(blocks))
	for _, block := range blocks {
		zh, ok := translations[bundle.NormalizeBlockText(block.Text)]
		if !ok {
			return nil, fmt.Errorf("synthetic reviewed fixture has no zh-CN translation for %q", block.Text)
		}
		entries = append(entries, bundle.TranslationEntry{ID: block.ID, SourceHash: block.SourceHash, Text: zh})
	}
	if _, err := bundle.ApplyTranslations(docPath, "zh-CN", entries); err != nil {
		return nil, err
	}
	record, err := build(ReviewContext{Blocks: blocks, ImagePath: imagePath, ImageDigest: imageDigest})
	if err != nil {
		return nil, err
	}
	fixture := &ReviewedFixture{
		Dir: dir, DocPath: docPath, Manifest: manifest, Blocks: blocks,
		ImagePath: imagePath, ImageDigest: imageDigest, Record: record,
	}
	if err := review.Save(docPath, record); err != nil {
		return nil, err
	}
	_ = title
	return fixture, nil
}

// CompileReviewed compiles and commits the fixture's record for one language.
func (f *ReviewedFixture) CompileReviewed(lang string) (review.CommitResult, error) {
	return review.Commit(f.DocPath, review.CommitOptions{Lang: lang, WriteCitations: true})
}

// TranslatedSidecarPath returns the v3 sidecar path of the fixture.
func (f *ReviewedFixture) TranslatedSidecarPath() string { return bundle.ViewPath(f.DocPath) }

// reviewPNG draws one deterministic synthetic figure: never a private scan.
func reviewPNG(seed int) ([]byte, error) {
	const width, height = 160, 90
	canvas := image.NewRGBA(image.Rect(0, 0, width, height))
	background := color.RGBA{R: 248, G: 246, B: 241, A: 255}
	axes := color.RGBA{R: 38, G: 44, B: 52, A: 255}
	bar := color.RGBA{R: uint8(60 + seed*17), G: uint8(96 + seed*11), B: 120, A: 255}
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			canvas.Set(x, y, background)
		}
	}
	for x := 12; x < width-8; x++ {
		canvas.Set(x, height-12, axes)
	}
	for y := 10; y < height-12; y++ {
		canvas.Set(12, y, axes)
	}
	for index := 0; index < 3; index++ {
		heightBar := 16 + (index*11+seed*7)%48
		left := 24 + index*40
		for x := left; x < left+24; x++ {
			for y := height - 13 - heightBar; y < height-13; y++ {
				canvas.Set(x, y, bar)
			}
		}
	}
	var buffer bytes.Buffer
	if err := png.Encode(&buffer, canvas); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

// CompileStatements validates a compiled statement set as a formal delivery.
func CompileStatements(docPath string, statements []string, sources map[string]view.SourceRef, profile string) error {
	docBytes, err := os.ReadFile(docPath)
	if err != nil {
		return err
	}
	_, err = view.ValidateForDelivery(docPath, docBytes, statements, sources, profile, "", "")
	return err
}

// LocalizedNumber builds one structured reviewed amount with per-language unit
// labels. Every fixture that quotes a unit must use it: a translated delivery
// may never print an English unit inside Chinese prose.
func LocalizedNumber(amount, unit string, labels map[string]string) *review.Number {
	return &review.Number{Amount: amount, Unit: unit, UnitLabels: labels}
}
