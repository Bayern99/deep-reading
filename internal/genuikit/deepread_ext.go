package genuikit

import (
	"encoding/json"
	"fmt"
	"strings"
)

// deepreadLegacyFormComponents are upstream v3 form and celebration components
// that DeepRead deliberately keeps out of the canvas design guidance. They stay
// in the embedded catalog so legacy v3 bundles still read, validate in
// compatibility mode, and export with --compat-upstream; a reading canvas built
// for a published article simply has no use for a date picker or a timer.
var deepreadLegacyFormComponents = map[string]bool{
	"Form": true, "Input": true, "TextArea": true, "DatePicker": true, "Timer": true, "Celebration": true,
}

// DeepReadCanvasCatalog returns the rewritten, reader-first canvas design
// guidance (ADR 0008 §1, #27 S1). It replaces the old fixed page recipe: it
// organizes the catalog by the cognitive task a reader is doing, teaches six
// genre design-decision contrasts, and names the counterexamples the validator
// rejects. The upstream v3 language guide is appended separately so
// format.txt stays byte-identical.
func DeepReadCanvasCatalog() string {
	var b strings.Builder
	b.WriteString("## How to design a DeepRead canvas\n\n")
	b.WriteString("A canvas is an argument made legible, not a summary of an article. The original prose is immutable and already rendered in the other face, so every module must earn its place by showing structure the prose cannot show: a mechanism, a comparison on shared dimensions, a chronology, a calculation with its assumption, a bounded scenario, or a signature graphic only this chapter could carry.\n\n")
	b.WriteString("Start from the chapter's design brief (`.deepread/design-brief.json`): `readerQuestions`, `genre`, `spine`, `signature` (with live `boundClaimIds`), `rhythm`, `artDirection`, and `avoid`. Compose to that brief. A chapter is not a sequence of acts to fill: the number, order, and medium of modules come from the argument and the reader's task, not from a template.\n\n")

	b.WriteString("### Reader cognitive task → module choice\n\n")
	b.WriteString("| Reader task | Reach for | What it replaces | Rejection rationale |\n")
	b.WriteString("| --- | --- | --- | --- |\n")
	b.WriteString("| Understand a mechanism or process | `Svg` built from `Rect`/`Path`/`Circle`/`SvgText` with a measured viewBox and explicit label sizes, or a bound `Diagram`-style `Grid` of `Card`s | a paragraph that lists steps | an unmeasured 100×50 doodle with 14px labels cannot be checked for overlap and is rejected by geometry review |\n")
	b.WriteString("| Compare like with like | multi-column `Table` with subject-named columns, or `Chart` whose series share unit, period, definition, denominator, and geography | a two-column key-value dump | `指标|数值` and `item|value` dumps are banned (`GENERIC_KV_TABLE`); incomparable quantities may not share an axis (`CX-80-01`) |\n")
	b.WriteString("| Follow a chronology | `List(..., timeline: true)` with one dated event per node, or a dated `Table` | a prose recap of dates | a year that does not follow the event it labels is rejected (`CX-23-01`), as is an inferred year printed as fact (`c24`) |\n")
	b.WriteString("| Check a number | `Chart` with every reported value and its source, plus the explicit assumption and formula for any derived value | a bare percentage in a sentence | a derived value presented as reported is rejected (`CX-23-03`, `c82`) |\n")
	b.WriteString("| Explore a bounded scenario | `Slider` or `SegmentedControl` bound to a `$variable` inside its own `Source`, with the report's own range and default | invented ranges or agent-authored script | ranges the source does not state are rejected; the only runtime is the constant CSP-pinned one |\n")
	b.WriteString("| Weigh two positions or voices | two `Card`s in a `Grid`, or `Quote` beside the qualified claim it supports | a pill-tagged bullet list that flattens both sides | the pill `ListItem` + `Quote` recipe repeated across modules is monotony (`MONOTONE_VIEW`, `CX-27-02`) |\n")
	b.WriteString("| Verify a term or source | `Popover` on the term or mark, `Caption` on a figure, `Source` citation marked with `--cite` | a glossary block or an unlinked claim | provenance must attach to the mark it explains, not to a generic glossary at the end |\n")
	b.WriteString("| See the original artwork | `Image(\"assets/<original>\", \"alt\")` for an image the document already contains | a redrawn approximation | a primary-evidence figure may not be dropped or replaced by a decorative drawing |\n\n")

	b.WriteString("### Six genre design-decision contrasts\n\n")
	b.WriteString("Each genre answers the same seven brief questions differently. The contrast is the lesson; copying one genre's layout into another is the failure.\n\n")
	b.WriteString("| Genre | Content shape | Design decision | Why the opposite is rejected |\n")
	b.WriteString("| --- | --- | --- | --- |\n")
	b.WriteString("| `investigative_dossier` | documents, contested dates, named actors, gaps in the record | a document-led sequence: evidence table of what each record does and does not establish, timeline with provenance marks, one signature diagram of the paper trail | a narrative three-act retelling hides the gaps the story is about and cannot be audited |\n")
	b.WriteString("| `policy_analysis` | instruments, thresholds, winners and losers, implementation sequence | a decision matrix on explicit dimensions, a before/after mechanism diagram, and a qualification co-displayed with each effect claim | a generic pros/cons card wall erases the threshold and the caveat that decide the policy |\n")
	b.WriteString("| `science_explainer` | mechanism, measurement, uncertainty, scale | one large measured mechanism figure as the signature, a small-multiples comparison of the same quantity, and an uncertainty band or assumption block | a decorative hero illustration plus a two-point line chart teaches neither the mechanism nor the uncertainty |\n")
	b.WriteString("| `profile_obituary` | a life, a voice, a body of work, a historical context | restrained typography, one portrait or original photograph, a short chronology, and two or three verbatim quotations that carry the person's voice | a data dashboard turns a life into metrics and flattens the voice the piece exists to preserve |\n")
	b.WriteString("| `field_report` | place, observation, sensory detail, local actors, limits of access | a place-anchored opener, an annotated map or field diagram, a first-person evidence strip with observation conditions, and a frank access-limits note | an office-style KPI table imports an authority the reporting does not claim |\n")
	b.WriteString("| `data_brief` | one dataset, one question, comparable definitions, a precise answer | a single dominant chart as the signature, a definition/baseline panel, and a compact table of the exact values behind the headline | a stack of differently-scaled charts invites false comparisons and buries the definition that makes the number meaningful |\n\n")

	b.WriteString("### Counterexamples the validator will reject\n\n")
	b.WriteString("- **No fixed page recipe.** There is no required number of modules, acts, or sections. A chapter may have zero modules if the prose is already clear; a long investigation may need eight. What is rejected is a copied skeleton, not a short or long canvas.\n")
	b.WriteString("- **No repeated multi-medium recipe.** Three modules built from the same `Quote` + `List` + pill-tag combination are monotony (`MONOTONE_VIEW`). Small multiples of one medium are legitimate; a repeated composite recipe is not.\n")
	b.WriteString("- **No toy charts.** A two-point line chart with no unit, period, or definition is not evidence. Chart the values the source reports, on axes that share meaning.\n")
	b.WriteString("- **No unmeasured SVG.** Give every `Svg` a real `viewBox` and label sizes; labels are measured in Go and must fit, wrap, or be shortened before export.\n")
	b.WriteString("- **No dashboard forms.** `Form`, `Input`, `TextArea`, `DatePicker`, `Timer`, and `Celebration` are excluded from canvas guidance: a published reading canvas does not ask the reader to fill in a form. Legacy v3 bundles that contain them still read and export with `--compat-upstream`; new canvases should not add them.\n")
	b.WriteString("- **No generic key-value tables.** Compare real subjects on meaningful dimensions. A two-column `指标|数值` dump is rejected in a formal delivery (`GENERIC_KV_TABLE`).\n")
	b.WriteString("- **No cliché summary titles.** \"Summary\", \"Key takeaways\", \"要点\", and \"总结\" are rejected; the title must name the exact comparison, mechanism, or tension.\n")
	b.WriteString("- **No hidden qualifications.** A required caveat travels with its claim on the default reading path, not inside a collapsed disclosure or a hover card.\n\n")

	b.WriteString("### Reading components\n\n")
	b.WriteString("These are the components a new canvas should use. Signatures come from the Mark Go Go v3 catalog; the full language guide follows.\n\n")
	for _, component := range deepreadReadingComponents() {
		fmt.Fprintf(&b, "- `%s` — %s\n", component.signature, component.description)
	}
	b.WriteString("\n")
	b.WriteString("### Worked examples\n\n")
	b.WriteString("#### Example 1: a mechanism that the prose only describes\n")
	b.WriteString("```openui\n")
	b.WriteString("root = Col([head, mechanism])\n")
	b.WriteString("head = Col([Row([Title(\"How a queue turns delay into cost\", \"xl\"), Badge(\"investigative_dossier\", \"info\")]), Text(\"Every label below is bound to the passage that reports it.\", \"sm\")], 2)\n")
	b.WriteString("mechanism = Source([\"s1\"], [Title(\"01 Where the filing stalls\", \"md\"), Svg([Rect(8, 24, 84, 56, \"surface\"), Rect(124, 24, 84, 56, \"surface\"), Path(\"M 92 52 L 124 52\", null, \"info\", 2), SvgText(\"Project filed\", 20, 56, 14), SvgText(\"Study required\", 136, 56, 14)], \"0 0 220 110\", \"A filing moves from submission into a required study\"), Caption(\"Synthetic mechanism: the second box is where the wait accrues.\")])\n")
	b.WriteString("```\n\n")
	b.WriteString("#### Example 2: a bounded scenario with the source's own range\n")
	b.WriteString("```openui\n")
	b.WriteString("root = Col([Title(\"Scenario: how many months of backlog\", \"xl\"), scenario])\n")
	b.WriteString("$months = 6\n")
	b.WriteString("scenario = Source([\"s1\"], [Slider($months, 6, 12, 1, \"Months\"), Text(@Format($months * 900, \"currency\", 0), \"lg\"), Chart(\"bar\", @Each(@Range(1, $months + 1), \"m\", {month: \"M\" + m, spent: m * 900}), \"month\", [\"spent\"], \"number\", false, 220, {spent: \"Cumulative spend\"})])\n")
	b.WriteString("```\n")
	b.WriteString("The 6–12 month range, the 6-month default, and the monthly figure come from the report; a scenario may never invent its own bounds.\n\n")
	b.WriteString("#### Example 3: subjects compared on the dimensions that matter\n")
	b.WriteString("```openui\n")
	b.WriteString("root = Col([head, comparison])\n")
	b.WriteString("head = Row([Title(\"Two programmes, one disclosure basis\", \"xl\"), Spacer()])\n")
	b.WriteString("comparison = Source([\"s1\"], [Table([\"Programme\", \"Disclosure basis\", \"Reported figure\", \"Comparable note\"], [[\"Programme A\", \"Single-year cash (2024)\", \"$18B\", \"One-year outlay\"], [\"Programme B\", \"Three-year commitment (2024–2026)\", \"$42B\", \"~$14B a year, not yet paid\"]]), Caption(\"Both rows keep the period and definition that make the figures non-additive.\")])\n")
	b.WriteString("```\n\n")
	return b.String()
}

type describedComponent struct {
	name, signature, description string
}

func deepreadReadingComponents() []describedComponent {
	var top struct{ Components json.RawMessage }
	if err := json.Unmarshal(catalog, &top); err != nil {
		return nil
	}
	entries := listed(top.Components)
	out := make([]describedComponent, 0, len(entries))
	for _, entry := range entries {
		if deepreadLegacyFormComponents[entry.name] {
			continue
		}
		out = append(out, describedComponent(entry))
	}
	return out
}

// CatalogJSON returns the embedded authoritative catalog.json bytes so
// downstream packages can derive narrowed component subsets without duplicating it.
func CatalogJSON() []byte {
	return catalog
}

// DeepReadCanvasFormat returns the upstream v3 language guide with the legacy
// form and celebration component listings removed from the catalog reference.
// format.txt itself stays byte-identical: the filter only touches the rendered
// prompt, so a legacy v3 bundle still validates against the full embedded
// catalog while a new reading canvas is never taught to use a date picker.
func DeepReadCanvasFormat() string {
	lines := strings.Split(Format(), "\n")
	kept := make([]string, 0, len(lines))
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		skip := false
		for name := range deepreadLegacyFormComponents {
			if strings.HasPrefix(trimmed, "- "+name+"(") {
				skip = true
				break
			}
		}
		if !skip {
			kept = append(kept, line)
		}
	}
	return strings.Join(kept, "\n")
}
