package review

// v3 compiled fallback for the declared graphics (ADR 0008 §4: "Record as source,
// v3 as compiled fallback"). A Plot or Diagram compiles to a faithful table, an
// AnnotatedImage compiles to the original image plus its callout table, and the
// mandatory qualifications are repeated beside the figure. The pure v3 sidecar
// therefore stays 100% compatible: no new catalog component, no coordinate data,
// no agent-authored markup.

import (
	"fmt"
	"strings"

	"deepread/internal/viz"
)

// graphicFallbackRowLimit caps the v3 table so one large plot cannot produce a
// sidecar no reader can use; the rich figure keeps every row.
const graphicFallbackRowLimit = 60

// graphicStatements compiles every declared graphic into its v3 fallback module.
func (b *builder) graphicStatements() ([]string, error) {
	out := make([]string, 0, len(b.record.Graphics))
	for _, graphic := range b.record.Graphics {
		figure, err := GraphicFigure(b.record, graphic, b.lang, nil)
		if err != nil {
			return nil, err
		}
		children := make([]string, 0, 4)
		if title := strings.TrimSpace(figure.Title); title != "" {
			children = append(children, fmt.Sprintf("Title(%s, \"md\")", jsonString(title)))
		}
		if strings.EqualFold(strings.TrimSpace(graphic.Kind), GraphicAnnotatedImage) && graphic.Image != nil {
			alt := firstNonEmpty(graphic.Image.Alt, figure.Title, graphic.ID)
			children = append(children, fmt.Sprintf("Image(%s, %s)", jsonString(graphic.Image.Src), jsonString(alt)))
		}
		for _, table := range figure.Tables {
			if statement := tableStatement(table); statement != "" {
				children = append(children, statement)
			}
		}
		if note := strings.TrimSpace(figure.Note); note != "" {
			children = append(children, fmt.Sprintf("Caption(%s)", jsonString(note)))
		}
		for _, required := range figure.Requires {
			children = append(children, fmt.Sprintf("Text(%s, \"xs\")", jsonString(required)))
		}
		if len(children) == 0 {
			continue
		}
		sourceIDs, err := b.graphicSourceIDs(graphic)
		if err != nil {
			return nil, err
		}
		quoted := make([]string, 0, len(sourceIDs))
		for _, sourceID := range sourceIDs {
			quoted = append(quoted, jsonString(sourceID))
		}
		out = append(out, fmt.Sprintf("%s = Source([%s], [%s])",
			GraphicModuleName(graphic.ID), strings.Join(quoted, ", "), strings.Join(children, ", ")))
	}
	return out, nil
}

// tableStatement renders one faithful metric table as a v3 Table statement.
func tableStatement(table viz.TableSpec) string {
	if len(table.Columns) < 2 || len(table.Rows) == 0 {
		return ""
	}
	headers := make([]string, 0, len(table.Columns))
	for _, column := range table.Columns {
		headers = append(headers, jsonString(column.Label))
	}
	rows := make([]string, 0, len(table.Rows))
	for index, row := range table.Rows {
		if index >= graphicFallbackRowLimit {
			break
		}
		cells := make([]string, len(table.Columns))
		for cellIndex := range cells {
			if cellIndex < len(row.Cells) && strings.TrimSpace(row.Cells[cellIndex]) != "" {
				cells[cellIndex] = jsonString(row.Cells[cellIndex])
				continue
			}
			cells[cellIndex] = jsonString("—")
		}
		rows = append(rows, "["+strings.Join(cells, ", ")+"]")
	}
	return fmt.Sprintf("Table([%s], [%s])", strings.Join(headers, ", "), strings.Join(rows, ", "))
}

// graphicSourceIDs collects the citation sources the figure's bound claims point
// at, so the compiled fallback module carries the same provenance as the prose.
func (b *builder) graphicSourceIDs(graphic Graphic) ([]string, error) {
	seen := map[string]bool{}
	ids := make([]string, 0, 3)
	for _, claimID := range graphicClaimIDs(graphic) {
		claim, ok := b.record.ClaimByID(claimID)
		if !ok {
			continue
		}
		if err := b.citeClaim(claim); err != nil {
			return nil, err
		}
		for _, evidenceID := range claim.Evidence {
			evidence, ok := b.record.EvidenceByID(evidenceID)
			if !ok || strings.TrimSpace(evidence.BlockID) == "" {
				continue
			}
			block, ok := b.blocks[evidence.BlockID]
			if !ok {
				continue
			}
			sourceID, err := b.sourceFor(block)
			if err != nil {
				return nil, err
			}
			if !seen[sourceID] {
				seen[sourceID] = true
				ids = append(ids, sourceID)
			}
		}
	}
	return ids, nil
}

// graphicClaimIDs lists every claim one declared graphic references.
func graphicClaimIDs(graphic Graphic) []string {
	seen := map[string]bool{}
	ids := make([]string, 0, 8)
	add := func(id string) {
		trimmed := strings.TrimSpace(id)
		if trimmed == "" || seen[trimmed] {
			return
		}
		seen[trimmed] = true
		ids = append(ids, trimmed)
	}
	for _, required := range graphic.Requires {
		add(required)
	}
	if plot := graphic.Plot; plot != nil {
		for _, series := range plot.Series {
			add(series.ClaimID)
			for _, point := range series.Points {
				add(point.ClaimID)
			}
		}
		for _, facet := range plot.Facets {
			for _, series := range facet.Series {
				add(series.ClaimID)
				for _, point := range series.Points {
					add(point.ClaimID)
				}
			}
		}
		for _, rule := range plot.Rules {
			add(rule.ClaimID)
		}
		for _, annotation := range plot.Annotations {
			add(annotation.ClaimID)
		}
		for _, region := range plot.Unreported {
			add(region.ClaimID)
		}
	}
	if diagram := graphic.Diagram; diagram != nil {
		for _, node := range diagram.Nodes {
			add(node.ClaimID)
		}
		for _, edge := range diagram.Edges {
			add(edge.ClaimID)
		}
	}
	if image := graphic.Image; image != nil {
		for _, hotspot := range image.Hotspots {
			add(hotspot.ClaimID)
		}
	}
	if art := graphic.Art; art != nil {
		for _, binding := range art.TextBindings {
			add(binding.ClaimID)
		}
	}
	for _, table := range graphic.Tables {
		for _, row := range table.Rows {
			add(row.ClaimID)
		}
	}
	return ids
}

// graphicStatementNamed reports whether the compiled graphic fallback list
// contains the named module statement.
func graphicStatementNamed(statements []string, name string) bool {
	for _, statement := range statements {
		if index := strings.IndexByte(statement, '='); index > 0 && strings.TrimSpace(statement[:index]) == name {
			return true
		}
	}
	return false
}
