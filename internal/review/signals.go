package review

// Declarative interactive signals (ADR 0008 S5; #38).
//
// A reviewed chapter may declare interactions over its own claim-bound content:
// a highlight key that links the same measurement across views, a select signal
// that opens the localized evidence of a graphic mark, a step ladder, a predict
// before reveal, a deterministic sort/filter over a verified metric table, a
// voice filter, and a scenario/probe pair. Every signal is *declarative*: it
// references live claim ids, never authors markup or code, and is compiled by Go
// into data attributes plus an inert JSON payload that the one constant runtime
// reads. A signal that would invent a fact (a predict with no recorded answer, a
// sort over incomparable axes, a probe between reported points) is rejected at
// compile time with a stable code and exit 3.

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"deepread/internal/viz"
)

// Declarative signal kinds.
const (
	SignalHighlight = "highlight"
	SignalSelect    = "select"
	SignalStep      = "step"
	SignalPredict   = "predict"
	SignalSort      = "sort"
	SignalFilter    = "filter"
	SignalVoice     = "toggle-voice"
	SignalScenario  = "scenario"
	SignalProbe     = "probe"
)

// KnownSignalKinds lists the documented signal kinds in stable order.
var KnownSignalKinds = []string{
	SignalHighlight, SignalSelect, SignalStep, SignalPredict,
	SignalSort, SignalFilter, SignalVoice, SignalScenario, SignalProbe,
}

// Signal is one declared interaction of a reviewed chapter.
type Signal struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Target string `json:"target,omitempty"`
	// Key is the shared cross-view highlight key (highlight).
	Key string `json:"key,omitempty"`
	// ClaimIDs are the live claims the signal binds, filters, or highlights.
	ClaimIDs []string `json:"claimIds,omitempty"`
	// Answer and AnswerEvidence record the source's own answer for a predict
	// signal. Both are required: a reveal without a recorded answer is refused.
	Answer         string `json:"answer,omitempty"`
	AnswerEvidence string `json:"answerEvidence,omitempty"`
	// SortColumn names the metric column a sort/filter signal orders by.
	SortColumn string            `json:"sortColumn,omitempty"`
	Choices    []PredictChoice   `json:"choices,omitempty"`
	Scenarios  []ScenarioVariant `json:"scenarios,omitempty"`
	Probes     []ProbeStop       `json:"probes,omitempty"`
	Steps      []StepRung        `json:"steps,omitempty"`
	Voices     []VoiceGroup      `json:"voices,omitempty"`
}

// SignalChoice is one predict choice. Label is an expression id or literal.
type PredictChoice struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// SignalScenario is one reported assumption variant. Value is the exact
// reported/computed value the scenario shows; it never interpolates a curve.
type ScenarioVariant struct {
	ID       string   `json:"id"`
	Label    string   `json:"label"`
	Value    string   `json:"value,omitempty"`
	ClaimIDs []string `json:"claimIds,omitempty"`
}

// SignalProbe is one discrete probe stop. Reported=false means the source does
// not report this point, so the reader is told so instead of shown a value.
type ProbeStop struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	X        string `json:"x"`
	ClaimID  string `json:"claimId,omitempty"`
	Reported bool   `json:"reported,omitempty"`
}

// SignalStep is one rung of a step signal.
type StepRung struct {
	ID       string   `json:"id"`
	Label    string   `json:"label"`
	ClaimIDs []string `json:"claimIds,omitempty"`
}

// SignalVoice is one editorial voice or direct-quote group.
type VoiceGroup struct {
	ID       string   `json:"id"`
	Label    string   `json:"label"`
	ClaimIDs []string `json:"claimIds,omitempty"`
	Direct   bool     `json:"direct,omitempty"`
}

// signalTableTarget resolves the declared metric table a signal targets.
func signalTableTarget(record Record, target string) (viz.TableSpec, bool) {
	target = strings.TrimSpace(target)
	for _, graphic := range record.Graphics {
		if strings.TrimSpace(graphic.ID) == target && len(graphic.Tables) > 0 {
			return graphic.Tables[0], true
		}
		for _, table := range graphic.Tables {
			if strings.TrimSpace(table.ID) == target {
				return table, true
			}
		}
	}
	return viz.TableSpec{}, false
}

// signalGraphicTarget resolves the declared graphic a signal targets.
func signalGraphicTarget(record Record, target string) (Graphic, bool) {
	return record.GraphicByID(target)
}

var signalKeyPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

// checkSignals validates every declared signal against the chapter's live
// claims, graphics, tables, layout containers, and evidence.
func checkSignals(record Record, findings *collector) {
	if len(record.Signals) == 0 {
		return
	}
	seen := map[string]bool{}
	for index, signal := range record.Signals {
		path := fmt.Sprintf("signals/%d", index)
		id := strings.TrimSpace(signal.ID)
		if id == "" {
			findings.add("SIGNAL_INVALID_ID", path+"/id", "signal has an empty id",
				"Give every signal a stable id so the reader can address it.")
		} else if seen[id] {
			findings.add("SIGNAL_INVALID_ID", path+"/id", fmt.Sprintf("signal id %q is used more than once", id),
				"Signal ids are unique inside one chapter.")
		}
		seen[id] = true
		kind := strings.ToLower(strings.TrimSpace(signal.Kind))
		if !knownSignalKind(kind) {
			findings.add("SIGNAL_KIND_UNKNOWN", path+"/kind",
				fmt.Sprintf("signal %q declares unknown kind %q", id, signal.Kind),
				"Use one of highlight, select, step, predict, sort, filter, toggle-voice, scenario, or probe.")
			continue
		}
		if !signalTargetResolves(record, signal) {
			findings.add("SIGNAL_TARGET_UNKNOWN", path+"/target",
				fmt.Sprintf("signal %q targets %q, which is not a declared graphic, table, or layout container", id, signal.Target),
				"Point the signal at a live graphic, metric table, or Studio layout container of this chapter.")
		}
		for _, claimID := range signalClaimRefs(signal) {
			if _, ok := record.ClaimByID(claimID); !ok {
				findings.add("SIGNAL_CLAIM_UNKNOWN", path,
					fmt.Sprintf("signal %q references unknown claim %q", id, claimID),
					"A signal only binds live claims; it never introduces a fact.")
			}
		}
		switch kind {
		case SignalHighlight:
			if !signalKeyPattern.MatchString(strings.TrimSpace(signal.Key)) {
				findings.add("SIGNAL_HIGHLIGHT_KEY_INVALID", path+"/key",
					fmt.Sprintf("highlight signal %q declares key %q", id, signal.Key),
					"Use a lowercase key such as tier-1 so the same measurement cross-highlights across views.")
			}
			if len(nonEmptyLayoutIDs(signal.ClaimIDs)) == 0 {
				findings.add("SIGNAL_HIGHLIGHT_EMPTY", path+"/claimIds",
					fmt.Sprintf("highlight signal %q binds no claim", id),
					"List the claims whose marks and step frames share the highlight key.")
			}
		case SignalSelect:
			if len(nonEmptyLayoutIDs(signal.ClaimIDs)) == 0 {
				findings.add("SIGNAL_SELECT_EMPTY", path+"/claimIds",
					fmt.Sprintf("select signal %q binds no claim", id),
					"List the claims whose graphic marks open the evidence drawer.")
			}
			for _, claimID := range nonEmptyLayoutIDs(signal.ClaimIDs) {
				claim, ok := record.ClaimByID(claimID)
				if !ok || !claimHasJumpableEvidence(record, claim) {
					findings.add("SIGNAL_SELECT_NO_EVIDENCE", path+"/claimIds",
						fmt.Sprintf("select signal %q binds claim %q with no live evidence block to jump to", id, claimID),
						"Bind the mark to a claim whose evidence carries a live block id, so 'Jump to source' has a real target.")
				}
			}
		case SignalPredict:
			if strings.TrimSpace(signal.Answer) == "" || strings.TrimSpace(signal.AnswerEvidence) == "" {
				findings.add("PREDICT_MISSING_ANSWER", path+"/answer",
					fmt.Sprintf("predict signal %q declares no recorded source answer", id),
					"A predict-before-reveal interaction is only allowed when the bound source records the answer; declare answer and answerEvidence.")
				continue
			}
			answerEvidence, hasAnswer := record.EvidenceForSignalAnswer(signal.AnswerEvidence)
			if !hasAnswer {
				findings.add("PREDICT_MISSING_ANSWER", path+"/answerEvidence",
					fmt.Sprintf("predict signal %q points at unknown evidence %q", id, signal.AnswerEvidence),
					"Point answerEvidence at the live evidence whose excerpt records the answer.")
			} else if bound := signalBoundClaims(record, signal); len(bound) > 0 && !answerEvidenceSupports(record, answerEvidence, bound) {
				findings.add("PREDICT_ANSWER_UNBOUND", path+"/answerEvidence",
					fmt.Sprintf("predict signal %q records its answer in evidence %q, which supports none of the claims the interaction binds (%s)",
						id, signal.AnswerEvidence, strings.Join(bound, ", ")),
					"Record the answer in the evidence of a claim the panel binds, so the reveal restates a reviewed fact instead of an unrelated paragraph.")
			}
			if len(signal.Choices) < 2 {
				findings.add("SIGNAL_PREDICT_CHOICES", path+"/choices",
					fmt.Sprintf("predict signal %q needs at least 2 choices (got %d)", id, len(signal.Choices)),
					"Offer real alternatives so guessing is a comparison, not a formality.")
			}
			if strings.TrimSpace(signal.Answer) != "" && !signalTextResolves(record, signal.Answer) {
				findings.add("SIGNAL_LABEL_UNRESOLVED", path+"/answer",
					fmt.Sprintf("predict answer %q is neither an expression id nor literal wording", id),
					"Reference an expression id, or write the answer wording inline.")
			}
			for _, choice := range signal.Choices {
				if !signalTextResolves(record, choice.Label) {
					findings.add("SIGNAL_LABEL_UNRESOLVED", path+"/choices",
						fmt.Sprintf("predict choice %q does not resolve to wording", choice.ID),
						"Give every choice an expression id or literal label.")
				}
			}
		case SignalSort, SignalFilter:
			table, ok := signalTableTarget(record, signal.Target)
			if !ok {
				findings.add("SIGNAL_TARGET_UNKNOWN", path+"/target",
					fmt.Sprintf("%s signal %q targets %q, which is not a declared metric table", kind, id, signal.Target),
					"Sorting and filtering are only enabled on an explicitly declared metric table.")
				continue
			}
			comparable, reason := tableComparable(record, table)
			if !table.Sortable || !comparable {
				detail := fmt.Sprintf("%s signal %q targets table %q", kind, id, table.ID)
				if !table.Sortable {
					detail += ", which is not marked sortable"
				}
				if reason != "" {
					detail += "; " + reason
				}
				findings.add("INCOMPARABLE_SORT_FORBIDDEN", path+"/target", detail,
					"Only a verified table whose rows share one unit, period, geography level, and definition may be sorted or filtered.")
			}
			if strings.TrimSpace(signal.SortColumn) != "" {
				kinds := 0
				for _, column := range table.Columns {
					if strings.EqualFold(column.Kind, signal.SortColumn) {
						kinds++
					}
				}
				if kinds == 0 {
					findings.add("SIGNAL_SORT_COLUMN_UNKNOWN", path+"/sortColumn",
						fmt.Sprintf("%s signal %q names sort column %q, which table %q does not declare", kind, id, signal.SortColumn, table.ID),
						"Name a declared numeric or category column of the target table.")
				}
			}
		case SignalScenario:
			graphic, ok := signalGraphicTarget(record, signal.Target)
			if !ok {
				findings.add("SIGNAL_TARGET_UNKNOWN", path+"/target",
					fmt.Sprintf("scenario signal %q targets %q, which is not a declared graphic", id, signal.Target),
					"A scenario switches between reported assumptions of one declared figure.")
			}
			if len(signal.Scenarios) < 2 {
				findings.add("SIGNAL_SCENARIO_INCOMPLETE", path+"/scenarios",
					fmt.Sprintf("scenario signal %q needs at least 2 variants (got %d)", id, len(signal.Scenarios)),
					"Declare the competing reported assumptions so the reader can compare them.")
			}
			points := graphicPointValues(graphic)
			for _, scenario := range signal.Scenarios {
				if !signalTextResolves(record, scenario.Label) {
					findings.add("SIGNAL_LABEL_UNRESOLVED", path+"/scenarios",
						fmt.Sprintf("scenario %q does not resolve to wording", scenario.ID),
						"Give every scenario an expression id or literal label.")
				}
				if value := strings.TrimSpace(scenario.Value); value != "" && len(points) > 0 {
					if !points[value] {
						findings.add("SIGNAL_SCENARIO_INTERPOLATES", path+"/scenarios",
							fmt.Sprintf("scenario %q shows %q, which is not a reported value of the figure", scenario.ID, value),
							"Switch between exact values the record declares; a scenario never interpolates a curve.")
					}
				}
				if len(nonEmptyLayoutIDs(scenario.ClaimIDs)) == 0 {
					findings.add("SIGNAL_SCENARIO_INCOMPLETE", path+"/scenarios",
						fmt.Sprintf("scenario %q binds no claim", scenario.ID),
						"Bind every scenario to the reviewed claim that carries its value and qualification.")
				}
			}
		case SignalProbe:
			graphic, ok := signalGraphicTarget(record, signal.Target)
			if !ok {
				findings.add("SIGNAL_TARGET_UNKNOWN", path+"/target",
					fmt.Sprintf("probe signal %q targets %q, which is not a declared graphic", id, signal.Target),
					"A probe steps across the reported data points of one declared figure.")
			}
			if len(signal.Probes) < 2 {
				findings.add("SIGNAL_PROBE_INCOMPLETE", path+"/probes",
					fmt.Sprintf("probe signal %q needs at least 2 discrete stops (got %d)", id, len(signal.Probes)),
					"A probe without two reported stops is not a probe.")
			}
			reported, unreported := graphicProbeAxis(graphic)
			for _, probe := range signal.Probes {
				x := strings.TrimSpace(probe.X)
				label := firstNonEmptySignal(strings.TrimSpace(probe.Label), x)
				if !signalTextResolves(record, probe.Label) && strings.TrimSpace(probe.Label) != "" {
					findings.add("SIGNAL_LABEL_UNRESOLVED", path+"/probes",
						fmt.Sprintf("probe %q does not resolve to wording", probe.ID),
						"Give every probe stop an expression id or literal label.")
				}
				if reported[x] && probe.Reported {
					continue
				}
				if unreported[x] && !probe.Reported {
					continue
				}
				if reported[x] && !probe.Reported {
					findings.add("SIGNAL_PROBE_MARKED_UNREPORTED", path+"/probes",
						fmt.Sprintf("probe %q marks the reported point %q as unreported", label, x),
						"Report the value the source carries, or drop the stop.")
					continue
				}
				findings.add("PROBE_NOT_REPORTED", path+"/probes",
					fmt.Sprintf("probe %q stops at %q, which the figure does not report", label, x),
					"Probe only exact reported points; a gap must be declared unreported so the reader is told\n\"Unreported in source\" instead of an interpolated number.")
			}
		case SignalStep:
			block, ok := layoutBlockByID(record, signal.Target)
			if !ok || strings.TrimSpace(block.Kind) != LayoutSteps {
				findings.add("SIGNAL_STEP_TARGET", path+"/target",
					fmt.Sprintf("step signal %q targets %q, which is not a steps container", id, signal.Target),
					"Bind the step signal to the Studio steps container whose ladder it advances.")
			}
			if len(signal.Steps) < 2 {
				findings.add("SIGNAL_STEP_INCOMPLETE", path+"/steps",
					fmt.Sprintf("step signal %q needs at least 2 steps (got %d)", id, len(signal.Steps)),
					"A step signal without a second step is a single frame.")
			}
			for _, step := range signal.Steps {
				if !signalTextResolves(record, step.Label) {
					findings.add("SIGNAL_LABEL_UNRESOLVED", path+"/steps",
						fmt.Sprintf("step %q does not resolve to wording", step.ID),
						"Give every step an expression id or literal label.")
				}
			}
		case SignalVoice:
			if len(signal.Voices) < 2 {
				findings.add("SIGNAL_VOICE_INCOMPLETE", path+"/voices",
					fmt.Sprintf("voice signal %q needs at least 2 voices (got %d)", id, len(signal.Voices)),
					"A voice filter needs a real alternative voice to switch to.")
			}
			for _, voice := range signal.Voices {
				if !signalTextResolves(record, voice.Label) {
					findings.add("SIGNAL_LABEL_UNRESOLVED", path+"/voices",
						fmt.Sprintf("voice %q does not resolve to wording", voice.ID),
						"Give every voice an expression id or literal label.")
				}
				if len(nonEmptyLayoutIDs(voice.ClaimIDs)) == 0 {
					findings.add("SIGNAL_VOICE_INCOMPLETE", path+"/voices",
						fmt.Sprintf("voice %q binds no claim", voice.ID),
						"Bind every voice to the live claims (quotes or attributions) it speaks.")
				}
			}
		}
	}
}

func knownSignalKind(kind string) bool {
	for _, known := range KnownSignalKinds {
		if kind == known {
			return true
		}
	}
	return false
}

// signalTargetResolves reports whether a signal target is a live graphic, table,
// or layout container. A highlight or voice signal may be chapter-wide.
func signalTargetResolves(record Record, signal Signal) bool {
	target := strings.TrimSpace(signal.Target)
	kind := strings.ToLower(strings.TrimSpace(signal.Kind))
	if target == "" {
		return kind == SignalHighlight || kind == SignalVoice
	}
	if _, ok := record.GraphicByID(target); ok {
		return true
	}
	if _, ok := signalTableTarget(record, target); ok {
		return true
	}
	if _, ok := layoutBlockByID(record, target); ok {
		return true
	}
	return false
}

func signalClaimRefs(signal Signal) []string {
	seen := map[string]bool{}
	out := make([]string, 0, 4)
	add := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			return
		}
		seen[id] = true
		out = append(out, id)
	}
	for _, claimID := range signal.ClaimIDs {
		add(claimID)
	}
	for _, scenario := range signal.Scenarios {
		for _, claimID := range scenario.ClaimIDs {
			add(claimID)
		}
	}
	for _, step := range signal.Steps {
		for _, claimID := range step.ClaimIDs {
			add(claimID)
		}
	}
	for _, voice := range signal.Voices {
		for _, claimID := range voice.ClaimIDs {
			add(claimID)
		}
	}
	for _, probe := range signal.Probes {
		add(probe.ClaimID)
	}
	return out
}

// claimHasJumpableEvidence reports whether a claim carries at least one live
// evidence block a "Jump to source" link can reach.
func claimHasJumpableEvidence(record Record, claim Claim) bool {
	for _, evidenceID := range claim.Evidence {
		evidence, ok := record.EvidenceByID(evidenceID)
		if ok && strings.TrimSpace(evidence.BlockID) != "" {
			return true
		}
	}
	return false
}

// EvidenceForSignalAnswer resolves the evidence a predict answer is recorded in.
func (r Record) EvidenceForSignalAnswer(id string) (Evidence, bool) {
	evidence, ok := r.EvidenceByID(id)
	if !ok || strings.TrimSpace(evidence.Excerpt) == "" {
		return Evidence{}, false
	}
	return evidence, true
}

// signalTextResolves reports whether a label value is an expression id or
// literal wording.
func signalTextResolves(record Record, value string) bool {
	value = strings.TrimSpace(value)
	if value == "" {
		return false
	}
	if _, ok := record.ExpressionFor(value); ok {
		return true
	}
	return !strings.Contains(value, ":") || strings.ContainsAny(value, " 　")
}

// SignalText resolves one signal label for lang. It prefers a declared
// expression in the requested language and falls back to literal wording.
func SignalText(record Record, lang, value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	if expression, ok := record.ExpressionFor(value); ok {
		if text, ok := expression.Langs[lang]; ok && strings.TrimSpace(text.Text) != "" {
			return text.Text
		}
		for _, key := range record.DeclaredLangs() {
			if text, ok := expression.Langs[key]; ok && strings.TrimSpace(text.Text) != "" {
				return text.Text
			}
		}
	}
	return value
}

// layoutBlockByID resolves one Studio layout container.
func layoutBlockByID(record Record, id string) (LayoutBlock, bool) {
	id = strings.TrimSpace(id)
	for _, block := range record.Layout {
		if strings.TrimSpace(block.ID) == id {
			return block, true
		}
	}
	return LayoutBlock{}, false
}

// tableComparable reports whether every row of a table is measured on the same
// axis (unit, period, geography level, definition, denominator). A table that
// mixes axes is never sortable: sorting would make incomparable values compete.
func tableComparable(record Record, table viz.TableSpec) (bool, string) {
	signatures := map[string]string{}
	distinct := 0
	for _, row := range table.Rows {
		claimID := strings.TrimSpace(row.ClaimID)
		if claimID == "" {
			continue
		}
		claim, ok := record.ClaimByID(claimID)
		if !ok {
			continue
		}
		meaning := claim.Meaning
		signature := strings.Join([]string{
			strings.TrimSpace(meaning.Unit),
			strings.TrimSpace(meaning.Period),
			strings.TrimSpace(meaning.GeographyLevel),
			strings.TrimSpace(meaning.Definition),
			strings.TrimSpace(meaning.Denominator),
		}, "|")
		signatures[signature] = claimID
		distinct++
	}
	if distinct < 2 {
		return false, fmt.Sprintf("table %q binds fewer than two rows to live claims, so its axis cannot be verified", table.ID)
	}
	if len(signatures) != 1 {
		keys := make([]string, 0, len(signatures))
		for key := range signatures {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		return false, fmt.Sprintf("table %q mixes %d measurement axes (%s), so a sort would compare incomparable values",
			table.ID, len(keys), strings.Join(keys, " / "))
	}
	return true, ""
}

// graphicPointValues is the set of exact reported values a scenario may show.
func graphicPointValues(graphic Graphic) map[string]bool {
	out := map[string]bool{}
	if graphic.Plot == nil {
		return out
	}
	collect := func(series []viz.PlotSeries) {
		for _, item := range series {
			for _, point := range item.Points {
				if point.Y == nil || point.Unreported {
					continue
				}
				out[formatSignalNumber(*point.Y)] = true
			}
		}
	}
	collect(graphic.Plot.Series)
	for _, facet := range graphic.Plot.Facets {
		collect(facet.Series)
	}
	return out
}

// graphicProbeAxis splits a figure's points into reported and unreported stops.
func graphicProbeAxis(graphic Graphic) (reported, unreported map[string]bool) {
	reported, unreported = map[string]bool{}, map[string]bool{}
	if graphic.Plot == nil {
		return reported, unreported
	}
	collect := func(series []viz.PlotSeries) {
		for _, item := range series {
			for _, point := range item.Points {
				x := strings.TrimSpace(point.X)
				if x == "" {
					continue
				}
				if point.Y == nil || point.Unreported {
					unreported[x] = true
					continue
				}
				reported[x] = true
			}
		}
	}
	collect(graphic.Plot.Series)
	for _, facet := range graphic.Plot.Facets {
		collect(facet.Series)
	}
	return reported, unreported
}

// formatSignalNumber renders a numeric value the way the plot compiler prints
// it, so a scenario value matches a reported point exactly.
func formatSignalNumber(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64)
}

func firstNonEmptySignal(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

// signalsDigestKey renders the signal declarations for the semantic digest: a
// signal carries a recorded answer and claim bindings, so changing one must
// invalidate the review.
func signalsDigestKey(signals []Signal) []string {
	ordered := append([]Signal(nil), signals...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].ID < ordered[j].ID })
	out := make([]string, 0, len(ordered))
	for _, signal := range ordered {
		raw, err := json.Marshal(signal)
		if err != nil {
			raw = []byte(signal.ID)
		}
		out = append(out, string(raw))
	}
	return out
}

// signalBoundClaims resolves every live claim one signal binds, including the
// claims of the graphic or layout container it targets.
func signalBoundClaims(record Record, signal Signal) []string {
	seen := map[string]bool{}
	out := make([]string, 0, 4)
	add := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			return
		}
		if _, ok := record.ClaimByID(id); !ok {
			return
		}
		seen[id] = true
		out = append(out, id)
	}
	for _, id := range signalClaimRefs(signal) {
		add(id)
	}
	if graphic, ok := signalGraphicTarget(record, signal.Target); ok {
		for _, id := range GraphicClaimRefs(graphic) {
			add(id)
		}
	}
	if block, ok := layoutBlockByID(record, signal.Target); ok {
		for _, id := range LayoutClaimRefs(block) {
			add(id)
		}
	}
	return out
}

// answerEvidenceSupports reports whether one evidence entry is reachable from at
// least one claim the interaction binds: same evidence id, or the same live
// source block. An answer recorded in an unrelated paragraph (a voices block
// quoted by another claim) therefore never backs a predict reveal.
func answerEvidenceSupports(record Record, evidence Evidence, bound []string) bool {
	for _, claimID := range bound {
		claim, ok := record.ClaimByID(claimID)
		if !ok {
			continue
		}
		for _, evidenceID := range claim.Evidence {
			if strings.TrimSpace(evidenceID) == evidence.ID {
				return true
			}
			candidate, ok := record.EvidenceByID(evidenceID)
			if !ok {
				continue
			}
			if candidate.BlockID != "" && candidate.BlockID == evidence.BlockID {
				return true
			}
			if candidate.ExcerptHash != "" && candidate.ExcerptHash == evidence.ExcerptHash {
				return true
			}
		}
	}
	return false
}
