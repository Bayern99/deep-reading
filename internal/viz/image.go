package viz

import (
	"fmt"
	"html"
	"math"
	"sort"
	"strings"
)

// AnnotatedImage overlays numbered, claim-bound hotspots on an original raster
// figure (ADR 0008 §10). The original image stays an `<img>`, so zoom, save,
// print, and `--no-js` reading all keep working; the callout legend is static
// HTML, never a hover-only tooltip.
type AnnotatedImage struct {
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	Subtitle string   `json:"subtitle"`
	Note     string   `json:"note"`
	Source   string   `json:"source"`
	Strategy Strategy `json:"strategy"`
	// Src is the chapter-relative asset path, already rewritten by the caller.
	Src         string    `json:"src"`
	Alt         string    `json:"alt"`
	Width       float64   `json:"width"`
	Height      float64   `json:"height"`
	LegendTitle string    `json:"legendTitle"`
	Hotspots    []Hotspot `json:"hotspots"`
}

// Hotspot is one numbered callout. X and Y are percentages of the image box, so
// the overlay follows any rendered size; Size is the hit target in CSS pixels.
type Hotspot struct {
	Number         int     `json:"number"`
	Label          string  `json:"label"`
	ClaimID        string  `json:"claimId"`
	EvidenceBlock  string  `json:"evidenceBlock"`
	EvidenceAnchor string  `json:"evidenceAnchor"`
	X              float64 `json:"x"`
	Y              float64 `json:"y"`
	Size           float64 `json:"size"`
}

// CompiledImage is the deterministic output of one AnnotatedImage.
type CompiledImage struct {
	FigureID string
	Body     string
	Legend   []Hotspot
	Width    int
	Height   int
	Strategy Strategy
	Columns  []string
	Rows     [][]string
	Table    TableSpec
}

// CompileAnnotatedImage validates and renders one annotated original figure.
func CompileAnnotatedImage(image AnnotatedImage, labels Labels, opts CompileOptions) (CompiledImage, Diagnostics) {
	labels = labels.withDefaults()
	issues := make([]Issue, 0)
	add := func(code, mark, claim, detail, hint string) {
		issues = append(issues, Issue{Code: code, Figure: image.ID, Mark: mark, ClaimID: claim, Detail: detail, Hint: hint})
	}
	if strings.TrimSpace(image.Src) == "" {
		add("ANNOTATED_IMAGE_SRC_MISSING", image.ID, "", "the annotated figure declares no original raster image",
			"Set src to the chapter-relative asset path of the original figure.")
	}
	if strings.TrimSpace(image.Alt) == "" {
		add("ANNOTATED_IMAGE_ALT_MISSING", image.ID, "", "the annotated figure has no alt text",
			"Describe the original figure so a screen reader and print reader still get it.")
	}
	if strings.TrimSpace(string(image.Strategy)) != "" {
		if _, ok := ParseStrategy(string(image.Strategy)); !ok {
			add("ANNOTATED_IMAGE_STRATEGY_INVALID", image.ID, "",
				fmt.Sprintf("narrow-screen strategy %q is not one of reflow, vertical, scroll_with_overview, summary_expand", image.Strategy),
				"Declare an explicit strategy so the 360/390px overlay is decided in Go.")
		}
	}
	if len(image.Hotspots) == 0 {
		add("ANNOTATED_IMAGE_NO_HOTSPOT", image.ID, "", "the annotated figure declares no hotspot",
			"Add at least one numbered callout bound to a claim, or use a plain Image.")
	}
	seen := map[int]bool{}
	hotspots := append([]Hotspot(nil), image.Hotspots...)
	sort.SliceStable(hotspots, func(i, j int) bool { return hotspots[i].Number < hotspots[j].Number })
	for index := range hotspots {
		hotspot := &hotspots[index]
		mark := fmt.Sprintf("hotspot-%d", hotspot.Number)
		if hotspot.Number <= 0 {
			hotspot.Number = index + 1
			mark = fmt.Sprintf("hotspot-%d", hotspot.Number)
		}
		if seen[hotspot.Number] {
			add("ANNOTATED_IMAGE_DUPLICATE_HOTSPOT", mark, hotspot.ClaimID, fmt.Sprintf("hotspot number %d is used twice", hotspot.Number),
				"Number every callout once so the legend and the overlay cannot disagree.")
		}
		seen[hotspot.Number] = true
		if hotspot.X < 0 || hotspot.X > 100 || hotspot.Y < 0 || hotspot.Y > 100 {
			add("ANNOTATED_IMAGE_HOTSPOT_OUTSIDE", mark, hotspot.ClaimID,
				fmt.Sprintf("hotspot %d is placed at %.1f%%, %.1f%%, outside the image box", hotspot.Number, hotspot.X, hotspot.Y),
				"Place hotspots between 0 and 100 percent of the original figure.")
		}
		if strings.TrimSpace(hotspot.Label) == "" {
			add("ANNOTATED_IMAGE_HOTSPOT_UNLABELLED", mark, hotspot.ClaimID, fmt.Sprintf("hotspot %d carries no label", hotspot.Number),
				"Give every hotspot a reader-facing callout label.")
		}
		if strings.TrimSpace(hotspot.ClaimID) == "" {
			add("UNBOUND_PLOT_FACT", mark, "", fmt.Sprintf("hotspot %d is bound to no claimId", hotspot.Number),
				"Bind the callout to the reviewed claim that supports it.")
		}
		if strings.TrimSpace(hotspot.EvidenceBlock) == "" && strings.TrimSpace(hotspot.EvidenceAnchor) == "" {
			add("ANNOTATED_IMAGE_HOTSPOT_UNBOUND", mark, hotspot.ClaimID,
				fmt.Sprintf("hotspot %d names no evidence block", hotspot.Number),
				"Name the source block (or its reading anchor) the callout points at.")
		}
		if hotspot.Size <= 0 {
			hotspot.Size = 44
		}
		if hotspot.Size+1e-9 < 44 {
			add(CodeTouchTooSmall, mark, hotspot.ClaimID,
				fmt.Sprintf("hotspot %d declares a %.0fpx hit target at a 390px viewport (minimum 44px)", hotspot.Number, hotspot.Size),
				"Give every hotspot at least a 44×44px interactive box.")
		}
	}
	if len(issues) > 0 {
		return CompiledImage{}, Diagnostics{Issues: issues}
	}
	strategy := image.Strategy
	if strategy == "" {
		strategy = StrategyReflow
	}
	var body strings.Builder
	body.WriteString(`<div class="dr-annotated">`)
	if image.Width > 0 && image.Height > 0 {
		body.WriteString(`<div class="dr-annotated-frame" style="aspect-ratio:` + number(image.Width) + ` / ` + number(image.Height) + `">`)
	} else {
		body.WriteString(`<div class="dr-annotated-frame">`)
	}
	body.WriteString(`<img class="dr-annotated-image" src="` + html.EscapeString(image.Src) + `" alt="` + html.EscapeString(image.Alt) + `" loading="lazy" decoding="async">`)
	for _, hotspot := range hotspots {
		size := math.Max(44, hotspot.Size)
		body.WriteString(`<button type="button" class="dr-hotspot" data-claim="` + html.EscapeString(hotspot.ClaimID) + `"`)
		if hotspot.EvidenceBlock != "" {
			body.WriteString(` data-jump-block="` + html.EscapeString(hotspot.EvidenceBlock) + `"`)
		}
		body.WriteString(` style="left:` + number(hotspot.X) + `%;top:` + number(hotspot.Y) + `%;width:` + number(size) + `px;height:` + number(size) + `px" aria-describedby="dr-hotspot-` + html.EscapeString(image.ID) + `-` + fmt.Sprintf("%d", hotspot.Number) + `"`)
		body.WriteString(`><span aria-hidden="true">` + fmt.Sprintf("%d", hotspot.Number) + `</span></button>`)
	}
	body.WriteString(`</div></div>`)
	var legend strings.Builder
	legend.WriteString(`<ol class="dr-hotspot-legend" data-dr-legend="` + html.EscapeString(image.ID) + `">`)
	for _, hotspot := range hotspots {
		legend.WriteString(`<li id="dr-hotspot-` + html.EscapeString(image.ID) + `-` + fmt.Sprintf("%d", hotspot.Number) + `" data-claim="` + html.EscapeString(hotspot.ClaimID) + `"><span class="dr-hotspot-number" aria-hidden="true">` + fmt.Sprintf("%d", hotspot.Number) + `</span><span class="dr-hotspot-label">` + html.EscapeString(hotspot.Label) + `</span>`)
		if hotspot.EvidenceBlock != "" {
			legend.WriteString(`<span class="dr-hotspot-evidence">` + html.EscapeString(labels.Evidence) + `: <code>` + html.EscapeString(hotspot.EvidenceBlock) + `</code></span>`)
		}
		legend.WriteString(`</li>`)
	}
	legend.WriteString(`</ol>`)
	table := TableSpec{ID: image.ID + "-table", Title: firstNonEmpty(image.LegendTitle, labels.Hotspot), Note: image.Note, Source: image.Source}
	table.Columns = []ColumnSpec{
		{Label: "#", Kind: "number"},
		{Label: labels.Hotspot, Kind: "label"},
		{Label: labels.Evidence, Kind: "evidence"},
	}
	for _, hotspot := range hotspots {
		table.Rows = append(table.Rows, TableRow{
			Cells:   []string{fmt.Sprintf("%d", hotspot.Number), hotspot.Label, firstNonEmpty(hotspot.EvidenceBlock, hotspot.EvidenceAnchor)},
			ClaimID: hotspot.ClaimID,
		})
	}
	return CompiledImage{
		FigureID: image.ID,
		Body:     body.String() + legend.String(),
		Legend:   hotspots,
		Width:    int(math.Round(image.Width)),
		Height:   int(math.Round(image.Height)),
		Strategy: strategy,
		Columns:  columnsText(table),
		Rows:     rowsText(table),
		Table:    table,
	}, Diagnostics{}
}
