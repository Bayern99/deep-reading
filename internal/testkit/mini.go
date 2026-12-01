package testkit

// Mini fixtures for counterexamples whose *input* a strict gate is expected to
// reject. Keeping them out of the shared book means one future refusal can
// never abort the whole registry: each case builds only what it observes, and
// asserts the exact error code it expects the gate to return (ADR 0008 §9–§11).

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
)

// ---------------------------------------------------------------------------
// #26 confirmed reading plan
// ---------------------------------------------------------------------------

// ReadingPlan is the confirmed multi-chapter scope for one delivery (#26).
//
// It deliberately mirrors the planned `.deepread/reading-plan.json` contract:
// the host proposes a tier per chapter and the reader must explicitly confirm
// the scope before a large book is compiled. Records only: the compiler gate
// that enforces it is the slice this registry case tracks.
type ReadingPlan struct {
	SchemaVersion int           `json:"schemaVersion"`
	Confirmed     bool          `json:"confirmed"`
	Chapters      []PlannedTier `json:"chapters"`
}

// PlannedTier is one chapter's proposed and confirmed reading tier.
type PlannedTier struct {
	Index     int    `json:"index"`
	Slug      string `json:"slug"`
	Tier      string `json:"tier"`
	Confirmed bool   `json:"confirmed"`
}

// Reading plan tiers.
const (
	TierFull        = "full"
	TierStandard    = "standard"
	TierSkim        = "skim"
	PlanSchema      = 1
	PlanFileName    = "reading-plan.json"
	LargeBookCutoff = 4
)

// ReadingPlanPath returns the reading-plan location for a book directory.
func ReadingPlanPath(bookDir string) string {
	return filepath.Join(bookDir, ".deepread", PlanFileName)
}

// NeedsConfirmation reports whether a book of this size needs an explicitly
// confirmed reading plan before it may be compiled.
func NeedsConfirmation(chapterCount int) bool {
	return chapterCount >= LargeBookCutoff
}

// ConfirmReadingPlan proposes a tier per chapter and confirms all of them.
func ConfirmReadingPlan(fixture *Fixture, tierFor func(slug string) string) ReadingPlan {
	plan := ReadingPlan{SchemaVersion: PlanSchema, Confirmed: true}
	for _, chapter := range fixture.Chapters {
		tier := tierFor(chapter.Slug)
		if tier == "" {
			tier = TierStandard
		}
		plan.Chapters = append(plan.Chapters, PlannedTier{
			Index: chapter.Index, Slug: chapter.Slug, Tier: tier, Confirmed: true,
		})
	}
	return plan
}

// WriteReadingPlan persists the plan atomically under the book directory.
func WriteReadingPlan(bookDir string, plan ReadingPlan) error {
	path := ReadingPlanPath(bookDir)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	payload, err := json.MarshalIndent(plan, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(payload, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// LoadReadingPlan reads the confirmed plan, or reports that none exists.
func LoadReadingPlan(bookDir string) (ReadingPlan, bool, error) {
	payload, err := os.ReadFile(ReadingPlanPath(bookDir))
	if err != nil {
		if os.IsNotExist(err) {
			return ReadingPlan{}, false, nil
		}
		return ReadingPlan{}, false, err
	}
	var plan ReadingPlan
	if err := json.Unmarshal(payload, &plan); err != nil {
		return ReadingPlan{}, true, fmt.Errorf("parse reading plan: %w", err)
	}
	return plan, true, nil
}

// FullyConfirmed reports whether the plan confirms every chapter it lists.
func (p ReadingPlan) FullyConfirmed() bool {
	if !p.Confirmed || len(p.Chapters) == 0 {
		return false
	}
	for _, chapter := range p.Chapters {
		if !chapter.Confirmed || chapter.Tier == "" {
			return false
		}
	}
	return true
}

// ---------------------------------------------------------------------------
// Synthetic indicator EPUB (#21: indicator tables must reach the reading path)
// ---------------------------------------------------------------------------

// IndicatorPNG draws one original synthetic indicator table as a PNG. The
// fixture ships no private artwork: every pixel is generated here.
func IndicatorPNG(seed int) ([]byte, error) {
	const width, height = 240, 120
	canvas := image.NewRGBA(image.Rect(0, 0, width, height))
	fill := func(x0, y0, x1, y1 int, c color.RGBA) {
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				canvas.Set(x, y, c)
			}
		}
	}
	header := color.RGBA{R: uint8(32 + seed*7), G: 48, B: 64, A: 255}
	row := color.RGBA{R: 250, G: 248, B: 244, A: 255}
	ink := color.RGBA{R: 134, G: 110, B: 93, A: 255}
	bar := color.RGBA{R: uint8(96 + seed*11), G: 125, B: 120, A: 255}
	fill(0, 0, width, height, row)
	fill(8, 8, width-8, 26, header)
	for index := 0; index < 3; index++ {
		top := 34 + index*28
		fill(8, top, 96, top+20, header)
		fill(104, top, 104+12+(index*9+seed*13)%96, top+20, bar)
		fill(8, top+22, width-8, top+23, ink)
	}
	var buffer bytes.Buffer
	if err := png.Encode(&buffer, canvas); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

// BuildIndicatorEPUB writes a minimal, fully synthetic EPUB 3 book whose only
// chapter is an indicator page carrying four generated PNG tables, then returns
// its path. Ingest and export then exercise the real image pipeline instead of
// a hand-written `<img>` string.
func BuildIndicatorEPUB(root string) (string, error) {
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", err
	}
	var chapters strings.Builder
	chapters.WriteString(`<?xml version="1.0" encoding="utf-8"?>` + "\n")
	chapters.WriteString(`<html xmlns="http://www.w3.org/1999/xhtml"><body><h1>Indicator Deck</h1>`)
	chapters.WriteString(`<p>Four synthetic indicator tables ship as images in this chapter.</p>`)
	for index := 1; index <= 4; index++ {
		chapters.WriteString(fmt.Sprintf(
			`<figure><img src="images/table%d.png" alt="Synthetic indicator table %d"/><figcaption>Table %d</figcaption></figure>`,
			index, index, index,
		))
	}
	chapters.WriteString(`</body></html>`)

	nav := `<?xml version="1.0" encoding="utf-8"?>
<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops"><body>
<nav epub:type="toc"><ol><li><a href="indicators.xhtml">Indicator Deck</a></li></ol></nav>
</body></html>`

	var manifest strings.Builder
	fmt.Fprintf(&manifest, `<item id="ch1" href="indicators.xhtml" media-type="application/xhtml+xml"/>`)
	fmt.Fprintf(&manifest, `<item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>`)
	for index := 1; index <= 4; index++ {
		fmt.Fprintf(&manifest, `<item id="img%d" href="images/table%d.png" media-type="image/png"/>`, index, index)
	}
	opf := `<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/2007/opf" xmlns:dc="http://purl.org/dc/elements/1.1/" version="3.0">
<metadata><dc:title>Indicator Deck</dc:title><dc:creator>Synthetic</dc:creator><dc:language>en</dc:language></metadata>
<manifest>` + manifest.String() + `</manifest>
<spine><itemref idref="ch1"/></spine>
</package>`

	var buffer bytes.Buffer
	archive := zip.NewWriter(&buffer)
	write := func(name string, payload []byte) error {
		writer, err := archive.Create(name)
		if err != nil {
			return err
		}
		_, err = writer.Write(payload)
		return err
	}
	if err := write("mimetype", []byte("application/epub+zip")); err != nil {
		return "", err
	}
	if err := write("META-INF/container.xml", []byte(`<?xml version="1.0"?><container xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`)); err != nil {
		return "", err
	}
	for name, payload := range map[string][]byte{
		"OEBPS/content.opf":      []byte(opf),
		"OEBPS/nav.xhtml":        []byte(nav),
		"OEBPS/indicators.xhtml": []byte(chapters.String()),
	} {
		if err := write(name, payload); err != nil {
			return "", err
		}
	}
	for index := 1; index <= 4; index++ {
		payload, err := IndicatorPNG(index)
		if err != nil {
			return "", err
		}
		if err := write(fmt.Sprintf("OEBPS/images/table%d.png", index), payload); err != nil {
			return "", err
		}
	}
	if err := archive.Close(); err != nil {
		return "", err
	}
	path := filepath.Join(root, "indicator-deck.epub")
	if err := os.WriteFile(path, buffer.Bytes(), 0o644); err != nil {
		return "", err
	}
	return path, nil
}
