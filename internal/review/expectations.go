package review

import (
	"strings"

	"deepread/internal/bundle"
)

// VisibleExpectations is the exact text a reviewed chapter must show on its
// default visible reading path in one language: the qualification that travels
// with its claim, the reported inputs / formula / recomputed result of every
// derived value, and the alt text of every primary-evidence figure.
type VisibleExpectations struct {
	Qualifications      []string `json:"qualifications,omitempty"`
	CalculationInputs   []string `json:"calculationInputs,omitempty"`
	CalculationFormulas []string `json:"calculationFormulas,omitempty"`
	CalculationResults  []string `json:"calculationResults,omitempty"`
	Assumptions         []string `json:"assumptions,omitempty"`
	PrimaryMediaAlts    []string `json:"primaryMediaAlts,omitempty"`
}

// Expectations resolves the visible text a delivery must contain for one record.
// The gate compares these strings against the rendered HTML, so a caveat that
// only exists in a collapsed disclosure or a hover card is caught.
func Expectations(record Record, lang string, blocks []bundle.Block, computations []Computed) VisibleExpectations {
	context := NewResolveContext(record, lang, blocks, computations)
	var out VisibleExpectations
	seen := map[string]bool{}
	for _, claim := range record.Claims {
		for _, requiredID := range claim.Requires {
			text, ok := context.Text("claim:" + requiredID)
			if !ok {
				continue
			}
			if required, ok := record.ClaimByID(requiredID); ok {
				_ = required
			}
			if !seen[text] {
				seen[text] = true
				out.Qualifications = append(out.Qualifications, text)
			}
		}
	}
	for _, computed := range computations {
		if strings.TrimSpace(computed.Display) != "" {
			out.CalculationResults = append(out.CalculationResults, computed.Display)
		}
		if strings.TrimSpace(computed.Formula) != "" {
			out.CalculationFormulas = append(out.CalculationFormulas, computed.Formula)
		}
		assumption := strings.TrimSpace(computed.Assumption)
		if assumption == "" && computed.AssumptionID != "" {
			assumption, _ = context.Text("assumption:" + computed.AssumptionID)
		}
		if assumption != "" {
			out.Assumptions = append(out.Assumptions, assumption)
		}
		for _, input := range computed.Inputs {
			if strings.TrimSpace(input.Value) != "" {
				out.CalculationInputs = append(out.CalculationInputs, input.Value)
			}
		}
	}
	for _, media := range record.Media {
		if media.Role != MediaPrimaryEvidence || media.Disposition != DispositionKeepOnPath {
			continue
		}
		alt := context.TextOr("media:"+media.ID, media.ID)
		out.PrimaryMediaAlts = append(out.PrimaryMediaAlts, alt)
	}
	return out
}
