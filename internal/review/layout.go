package review

// Studio layout containers (ADR 0008 §1, §6; #36 S2).
//
// A reviewed chapter is not a column of identical modules. The five layout
// container primitives below let the host organize claim-bound blocks as an
// editorial spread, a main column with a marginalia rail, a two-pane
// comparison, a sticky step ladder, or a chapter opener, while every fact still
// comes from the record: a container may only reference live claim ids, and the
// deterministic compiler still emits a 100% Mark Go Go v3 sidecar out of
// existing upstream primitives plus a rich offline HTML face.
//
// The layout is presentation only. It never introduces a claim, and it enters
// the presentation digest — so restyling a chapter can never invalidate a
// reviewed fact, while a visual review records exactly which arrangement it
// approved.

import (
	"fmt"
	"strings"
)

// Layout container kinds. Each is a first-class Studio primitive.
const (
	LayoutSpread = "spread"
	LayoutMargin = "margin"
	LayoutSplit  = "split"
	LayoutSteps  = "steps"
	LayoutOpener = "opener"
)

// KnownLayoutKinds lists the documented container kinds in stable order.
var KnownLayoutKinds = []string{LayoutOpener, LayoutSpread, LayoutMargin, LayoutSplit, LayoutSteps}

// Module chrome (ADR 0008 D6). Card keeps the legacy heavy module frame; minimal
// and frameless drop the redundant card header/footer and attach a compact,
// keyboard-accessible provenance trail instead.
const (
	ChromeCard      = "card"
	ChromeMinimal   = "minimal"
	ChromeFrameless = "frameless"
)

// DefaultChrome is what a legacy or unspecified block receives, so a v0.3
// bundle reads exactly as it did before #36.
const DefaultChrome = ChromeCard

// KnownChromes lists the documented chrome values in stable order.
var KnownChromes = []string{ChromeCard, ChromeMinimal, ChromeFrameless}

// LayoutBlock is one layout container of a chapter. Every factual reference is a
// claim id from the same record.
type LayoutBlock struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Chrome string `json:"chrome,omitempty"`

	// Title, Standfirst, Caption, and AsideTitle are an expression id (for
	// example `title:opener`) or literal wording. An expression id keeps every
	// language of the delivery in step from one source.
	Title      string `json:"title,omitempty"`
	Standfirst string `json:"standfirst,omitempty"`
	Caption    string `json:"caption,omitempty"`
	AsideTitle string `json:"asideTitle,omitempty"`

	// PullQuote names the claim whose reviewed wording is set as the opener's
	// typographic pull-quote; DropCap enables the drop-cap on the opener body.
	PullQuote string `json:"pullQuote,omitempty"`
	DropCap   bool   `json:"dropCap,omitempty"`

	// ClaimIDs are the claim-bound blocks this container presents.
	ClaimIDs []string `json:"claimIds,omitempty"`
	// Aside are the claim ids of the marginalia rail (margin container).
	Aside []string `json:"aside,omitempty"`
	// Panes are the two comparison panes (split container).
	Panes []LayoutPane `json:"panes,omitempty"`
	// Stage are the claim ids held in the sticky visual stage (steps container).
	Stage []string `json:"stage,omitempty"`
	// Steps are the progressive narrative steps (steps container).
	Steps []LayoutStep `json:"steps,omitempty"`
}

// LayoutPane is one side of a two-pane comparison.
type LayoutPane struct {
	Title    string   `json:"title,omitempty"`
	ClaimIDs []string `json:"claimIds"`
}

// LayoutStep is one rung of a sticky step ladder.
type LayoutStep struct {
	Marker string `json:"marker,omitempty"`
	Title  string `json:"title,omitempty"`
	// ClaimIDs are the claims the step narrates.
	ClaimIDs []string `json:"claimIds"`
}

// ChromeFor resolves the effective chrome of a block without mutating it.
func ChromeFor(block LayoutBlock) string {
	switch trimmed := strings.TrimSpace(block.Chrome); trimmed {
	case ChromeMinimal, ChromeFrameless:
		return trimmed
	case ChromeCard:
		return ChromeCard
	default:
		return DefaultChrome
	}
}

// LayoutModuleNames returns the deterministic v3 statement names a layout block
// compiles to, in reading order. Roles are returned alongside so the reader and
// the exporter agree on which module fills which container cell.
func LayoutModuleNames(block LayoutBlock) []string {
	base := LayoutModuleName(block)
	switch block.Kind {
	case LayoutOpener, LayoutSpread:
		return []string{base}
	case LayoutMargin:
		return []string{base + "_main", base + "_aside"}
	case LayoutSplit:
		return []string{base + "_left", base + "_right"}
	case LayoutSteps:
		return []string{base + "_stage", base + "_steps"}
	default:
		return []string{base}
	}
}

// LayoutModuleRole names the container cell one module fills.
func LayoutModuleRole(index int, kind string) string {
	switch kind {
	case LayoutMargin:
		if index == 0 {
			return "main"
		}
		return "aside"
	case LayoutSplit:
		if index == 0 {
			return "left"
		}
		return "right"
	case LayoutSteps:
		if index == 0 {
			return "stage"
		}
		return "steps"
	default:
		return "body"
	}
}

// LayoutModuleName renders the sanitized v3 statement base name of one block.
func LayoutModuleName(block LayoutBlock) string {
	name := sanitizeIdentifier(block.ID)
	if name == "" {
		name = "layout"
	}
	return "layout_" + name
}

// LayoutBlocksByName indexes layout blocks by their v3 module names.
func LayoutBlocksByModule(layout []LayoutBlock) map[string]LayoutBlock {
	out := map[string]LayoutBlock{}
	for _, block := range layout {
		for _, name := range LayoutModuleNames(block) {
			out[name] = block
		}
	}
	return out
}

// checkLayout validates the layout containers of one record: every container is
// a known primitive, every claim id is live, and each primitive carries the
// structure it needs to render as itself instead of as a generic column.
func checkLayout(record Record, findings *collector) {
	if len(record.Layout) == 0 {
		return
	}
	seen := map[string]bool{}
	placed := map[string]string{}
	for index, block := range record.Layout {
		path := fmt.Sprintf("layout/%d", index)
		id := strings.TrimSpace(block.ID)
		if id == "" {
			findings.add("LAYOUT_INVALID_ID", path+"/id",
				"layout block has an empty id",
				"Give every layout container a stable id so the compiler can name its modules deterministically.")
		} else if seen[id] {
			findings.add("LAYOUT_INVALID_ID", path+"/id",
				fmt.Sprintf("layout block id %q is used more than once", id),
				"Layout container ids are unique inside one chapter.")
		}
		seen[id] = true

		switch block.Kind {
		case LayoutSpread, LayoutMargin, LayoutSplit, LayoutSteps, LayoutOpener:
		default:
			findings.add("LAYOUT_UNKNOWN_KIND", path+"/kind",
				fmt.Sprintf("layout kind %q is not a Studio container primitive", block.Kind),
				"Use one of spread, margin, split, steps, or opener.")
		}
		if chrome := strings.TrimSpace(block.Chrome); chrome != "" && chrome != ChromeCard && chrome != ChromeMinimal && chrome != ChromeFrameless {
			findings.add("LAYOUT_CHROME_UNKNOWN", path+"/chrome",
				fmt.Sprintf("chrome %q is not card, minimal, or frameless", block.Chrome),
				"Omit chrome to keep the legacy card frame, or opt into minimal/frameless for an editorial flow.")
		}

		claimRefs := append([]string{}, block.ClaimIDs...)
		claimRefs = append(claimRefs, block.Aside...)
		claimRefs = append(claimRefs, block.Stage...)
		for _, pane := range block.Panes {
			claimRefs = append(claimRefs, pane.ClaimIDs...)
		}
		for _, step := range block.Steps {
			claimRefs = append(claimRefs, step.ClaimIDs...)
		}
		if pull := strings.TrimSpace(block.PullQuote); pull != "" {
			claimRefs = append(claimRefs, pull)
		}
		for _, claimID := range claimRefs {
			claimID = strings.TrimSpace(claimID)
			if claimID == "" {
				continue
			}
			if _, ok := record.ClaimByID(claimID); !ok {
				findings.add("LAYOUT_CLAIM_UNKNOWN", path,
					fmt.Sprintf("layout block %q references unknown claim %q", id, claimID),
					"Bind every layout container to live claim ids from this record; a container may never introduce a fact.")
				continue
			}
			if previous, duplicate := placed[claimID]; duplicate && previous != id {
				findings.add("LAYOUT_CLAIM_DUPLICATE", path,
					fmt.Sprintf("claim %q is placed in both layout block %q and %q", claimID, previous, id),
					"A claim renders once; put it in one container and reference it from the reading path instead.")
				continue
			}
			placed[claimID] = id
		}

		switch block.Kind {
		case LayoutOpener:
			if strings.TrimSpace(block.Standfirst) == "" && strings.TrimSpace(block.PullQuote) == "" {
				findings.add("LAYOUT_OPENER_INCOMPLETE", path,
					fmt.Sprintf("opener %q carries neither a standfirst nor a pull-quote claim", id),
					"Give the opener a standfirst expression or a pullQuote claim id so it opens the piece instead of framing an empty header.")
			}
		case LayoutSpread:
			if len(nonEmptyLayoutIDs(block.ClaimIDs)) == 0 {
				findings.add("LAYOUT_SPREAD_EMPTY", path,
					fmt.Sprintf("spread %q carries no claim-bound content", id),
					"A full-bleed spread must present at least one reviewed claim or figure.")
			}
		case LayoutMargin:
			if len(nonEmptyLayoutIDs(block.ClaimIDs)) == 0 {
				findings.add("LAYOUT_MARGIN_EMPTY", path,
					fmt.Sprintf("margin %q has no main-column claim", id),
					"Give the margin container the claims of the main prose column.")
			}
			if len(nonEmptyLayoutIDs(block.Aside)) == 0 {
				findings.add("LAYOUT_MARGIN_EMPTY", path+"/aside",
					fmt.Sprintf("margin %q has an empty marginalia rail", id),
					"Name the claim ids that belong in the side rail (a chronology, a definition, a qualification).")
			}
		case LayoutSplit:
			if len(block.Panes) != 2 {
				findings.add("LAYOUT_SPLIT_INVALID", path+"/panes",
					fmt.Sprintf("split %q needs exactly 2 panes (got %d)", id, len(block.Panes)),
					"Write two panes so the comparison degrades to a stacked, sequentially readable pair.")
			}
			for paneIndex, pane := range block.Panes {
				if len(nonEmptyLayoutIDs(pane.ClaimIDs)) == 0 {
					findings.add("LAYOUT_SPLIT_INVALID", fmt.Sprintf("%s/panes/%d", path, paneIndex),
						fmt.Sprintf("split %q pane %d carries no claim", id, paneIndex+1),
						"Each pane compares at least one reviewed claim.")
				}
			}
		case LayoutSteps:
			if len(nonEmptyLayoutIDs(block.Stage)) == 0 {
				findings.add("LAYOUT_STEPS_INCOMPLETE", path+"/stage",
					fmt.Sprintf("steps %q has no sticky-stage claim", id),
					"Name the claim or figure the visual stage holds while the reader walks the steps.")
			}
			if len(block.Steps) < 2 {
				findings.add("LAYOUT_STEPS_INCOMPLETE", path+"/steps",
					fmt.Sprintf("steps %q needs at least 2 steps (got %d)", id, len(block.Steps)),
					"A step ladder without a second step is a single card; use spread or margin instead.")
			}
			for stepIndex, step := range block.Steps {
				if len(nonEmptyLayoutIDs(step.ClaimIDs)) == 0 {
					findings.add("LAYOUT_STEPS_INCOMPLETE", fmt.Sprintf("%s/steps/%d", path, stepIndex),
						fmt.Sprintf("steps %q step %d carries no claim", id, stepIndex+1),
						"Each step narrates at least one reviewed claim.")
				}
			}
		}
	}
}

func nonEmptyLayoutIDs(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

// PresentedClaimIDs lists every claim id a layout places, in reading order.
func PresentedClaimIDs(layout []LayoutBlock) []string {
	var out []string
	for _, block := range layout {
		out = append(out, nonEmptyLayoutIDs(block.ClaimIDs)...)
		if pull := strings.TrimSpace(block.PullQuote); pull != "" {
			out = append(out, pull)
		}
		for _, pane := range block.Panes {
			out = append(out, nonEmptyLayoutIDs(pane.ClaimIDs)...)
		}
		out = append(out, nonEmptyLayoutIDs(block.Stage)...)
		for _, step := range block.Steps {
			out = append(out, nonEmptyLayoutIDs(step.ClaimIDs)...)
		}
		out = append(out, nonEmptyLayoutIDs(block.Aside)...)
	}
	return out
}

// LayoutClaimRefs returns every live claim id one layout container presents, in
// a stable order. The impact preview and the signal gate both read it, so a
// container and the claims it arranges stay bound together.
func LayoutClaimRefs(block LayoutBlock) []string {
	seen := map[string]bool{}
	out := make([]string, 0, 8)
	add := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			return
		}
		seen[id] = true
		out = append(out, id)
	}
	for _, id := range block.ClaimIDs {
		add(id)
	}
	for _, id := range block.Aside {
		add(id)
	}
	for _, pane := range block.Panes {
		for _, id := range pane.ClaimIDs {
			add(id)
		}
	}
	for _, id := range block.Stage {
		add(id)
	}
	for _, step := range block.Steps {
		for _, id := range step.ClaimIDs {
			add(id)
		}
	}
	if pullQuote := strings.TrimSpace(block.PullQuote); pullQuote != "" {
		add(pullQuote)
	}
	return out
}
