package viz

import (
	"fmt"
	"html"
	"strings"
)

// Faithful metric tables (ADR 0008 §9, `c91`). A table is a first-class reading
// medium, not a fallback: it keeps the unit, period, geography, definition, and
// denominator of every metric explicit, and it can carry a localized comparison
// layer beside the source wording.
type TableSpec struct {
	ID              string       `json:"id"`
	Title           string       `json:"title"`
	Note            string       `json:"note"`
	Source          string       `json:"source"`
	Columns         []ColumnSpec `json:"columns"`
	Rows            []TableRow   `json:"rows"`
	ComparisonLabel string       `json:"comparisonLabel"`
	// Sortable marks a verified table whose rows are measured on one axis, so
	// the reader may sort or filter it deterministically (ADR 0008 S5; #38). A
	// table that mixes axes never sets it.
	Sortable bool `json:"sortable,omitempty"`
}

// ColumnSpec is one table column.
type ColumnSpec struct {
	Label      string `json:"label"`
	Comparison string `json:"comparison"`
	Kind       string `json:"kind"`
}

// TableRow is one metric row. ClaimID binds the row's numbers to the record.
type TableRow struct {
	Cells           []string `json:"cells"`
	ComparisonCells []string `json:"comparisonCells"`
	ClaimID         string   `json:"claimId"`
}

// HasComparison reports whether any column carries a localized comparison layer.
func (t TableSpec) HasComparison() bool {
	for _, column := range t.Columns {
		if strings.TrimSpace(column.Comparison) != "" {
			return true
		}
	}
	for _, row := range t.Rows {
		if len(row.ComparisonCells) > 0 {
			return true
		}
	}
	return t.ComparisonLabel != ""
}

// RenderHTML renders one accessible metric table.
func (t TableSpec) RenderHTML() string {
	if len(t.Columns) == 0 {
		return ""
	}
	var out strings.Builder
	out.WriteString(`<div class="dr-fig-table-wrap"><table class="dr-fig-table dr-metric-table" data-dr-table="` + html.EscapeString(t.ID) + `"`)
	if t.Sortable {
		out.WriteString(` data-dr-sortable="true"`)
	}
	out.WriteString(`>`)
	if title := strings.TrimSpace(t.Title); title != "" {
		out.WriteString(`<caption>` + html.EscapeString(title) + `</caption>`)
	}
	comparison := t.HasComparison()
	out.WriteString(`<thead>`)
	if comparison {
		out.WriteString(`<tr class="dr-fig-table-group"><th scope="col" colspan="` + itoa(len(t.Columns)) + `">` + html.EscapeString(firstNonEmpty(t.ComparisonLabel, "Comparison")) + `</th></tr>`)
	}
	out.WriteString(`<tr>`)
	for index, column := range t.Columns {
		label := column.Label
		if comparison && strings.TrimSpace(column.Comparison) != "" {
			label = label + " · " + column.Comparison
		}
		out.WriteString(`<th scope="col"`)
		if t.Sortable {
			out.WriteString(` data-sort-key="` + itoa(index) + `"`)
		}
		out.WriteString(`>` + html.EscapeString(label) + `</th>`)
	}
	out.WriteString(`</tr></thead><tbody>`)
	for _, row := range t.Rows {
		out.WriteString(`<tr`)
		if strings.TrimSpace(row.ClaimID) != "" {
			out.WriteString(` data-claim="` + html.EscapeString(row.ClaimID) + `"`)
		}
		out.WriteString(`>`)
		for _, cell := range row.Cells {
			out.WriteString(`<td>` + html.EscapeString(cell) + `</td>`)
		}
		for _, cell := range row.ComparisonCells {
			out.WriteString(`<td class="dr-fig-compare-cell">` + html.EscapeString(cell) + `</td>`)
		}
		out.WriteString(`</tr>`)
	}
	out.WriteString(`</tbody></table>`)
	if note := strings.TrimSpace(t.Note); note != "" {
		out.WriteString(`<p class="dr-fig-note">` + html.EscapeString(note) + `</p>`)
	}
	if source := strings.TrimSpace(t.Source); source != "" {
		out.WriteString(`<p class="dr-fig-source">` + html.EscapeString(source) + `</p>`)
	}
	out.WriteString(`</div>`)
	return out.String()
}

// columnsText returns the table header labels for a compiled v3 fallback.
func columnsText(table TableSpec) []string {
	out := make([]string, 0, len(table.Columns))
	for _, column := range table.Columns {
		out = append(out, column.Label)
	}
	return out
}

// rowsText returns the table body for a compiled v3 fallback.
func rowsText(table TableSpec) [][]string {
	out := make([][]string, 0, len(table.Rows))
	for _, row := range table.Rows {
		out = append(out, append([]string(nil), row.Cells...))
	}
	return out
}

// plotTable derives the faithful metric table of one Plot: one row per category
// per facet, with the reviewed unit, period, geography, and definition kept
// explicit instead of hidden in a legend.
func plotTable(plot Plot, bindings Bindings, labels Labels) TableSpec {
	table := TableSpec{ID: plot.ID + "-table", Title: plot.Title, Note: plot.Note, Source: plot.Source}
	groups := plot.groups()
	type column struct {
		label string
		key   string
	}
	valueColumns := make([]column, 0, 4)
	seenSeries := map[string]bool{}
	for _, group := range groups {
		for _, series := range group.series {
			key := group.name + "|" + series.ID + "|" + series.Name
			if seenSeries[key] {
				continue
			}
			seenSeries[key] = true
			name := series.Name
			if group.facet != nil {
				name = firstNonEmpty(group.facet.Header, group.facet.ID) + " · " + name
			}
			valueColumns = append(valueColumns, column{label: name, key: key})
		}
	}
	metaColumns := []column{
		{labels.Unit, "unit"}, {labels.Period, "period"}, {labels.Geography, "geography"}, {labels.Definition, "definition"},
	}
	table.Columns = append(table.Columns, ColumnSpec{Label: labels.Category, Kind: "category", Comparison: ""})
	for _, column := range valueColumns {
		table.Columns = append(table.Columns, ColumnSpec{Label: column.label, Kind: "value"})
	}
	metaUsed := map[string]bool{}
	metas := make([]SeriesMeta, 0, len(valueColumns))
	for _, group := range groups {
		for _, series := range group.series {
			metas = append(metas, bindings.MetaFor(series.ClaimID, series.Meta))
		}
	}
	metaValues := func(meta SeriesMeta) map[string]string {
		return map[string]string{
			"unit":       firstNonEmpty(meta.Unit, ""),
			"period":     meta.Period,
			"geography":  firstNonEmpty(meta.Geography, meta.GeographyLevel),
			"definition": meta.Definition,
		}
	}
	for _, meta := range metas {
		for key, value := range metaValues(meta) {
			if strings.TrimSpace(value) != "" {
				metaUsed[key] = true
			}
		}
	}
	keptMeta := make([]column, 0, len(metaColumns))
	for _, column := range metaColumns {
		if metaUsed[column.key] {
			keptMeta = append(keptMeta, column)
			table.Columns = append(table.Columns, ColumnSpec{Label: column.label, Kind: column.key})
		}
	}
	for _, group := range groups {
		categories := make([]string, 0, 6)
		seen := map[string]bool{}
		for _, series := range group.series {
			for _, point := range series.Points {
				if !seen[point.X] {
					seen[point.X] = true
					categories = append(categories, point.X)
				}
			}
		}
		for _, category := range categories {
			cells := make([]string, 0, len(table.Columns))
			label := category
			if group.facet != nil {
				label = firstNonEmpty(group.facet.Header, group.facet.ID) + " · " + category
			}
			cells = append(cells, label)
			var meta SeriesMeta
			claim := ""
			for _, column := range valueColumns {
				value := labels.Unreported
				for _, series := range group.series {
					key := group.name + "|" + series.ID + "|" + series.Name
					if key != column.key {
						continue
					}
					if claim == "" {
						claim = series.ClaimID
					}
					meta = bindings.MetaFor(series.ClaimID, series.Meta)
					found := false
					for _, point := range series.Points {
						if point.X != category {
							continue
						}
						found = true
						if point.Y != nil {
							value = formatNumber(*point.Y)
						} else {
							value = labels.Unreported
						}
						if strings.TrimSpace(point.ClaimID) != "" && claim == "" {
							claim = point.ClaimID
						}
					}
					if !found {
						value = "—"
					}
				}
				cells = append(cells, value)
			}
			metaLookup := metaValues(meta)
			for _, column := range keptMeta {
				cells = append(cells, metaLookup[column.key])
			}
			table.Rows = append(table.Rows, TableRow{Cells: cells, ClaimID: claim})
		}
	}
	return table
}

func itoa(value int) string { return fmt.Sprintf("%d", value) }
