package review

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
)

// Digests separates the two things a reviewer can approve:
//
//   - SemanticDigest covers evidence binding, claim meaning, requires,
//     relations, calculation inputs/assumption/output contract, and media
//     disposition. Any change here invalidates the review (stale_semantic).
//   - PresentationDigest covers reading-path order, expressions (wording), and
//     the declared display of a derived value. A change here is reported as
//     stale_presentation: a distinct status for editors, and a blocking
//     rejection for a formal delivery (STALE_PRESENTATION_REVIEW).
type Digests struct {
	Semantic     string
	Presentation string
}

// ComputeDigests hashes the record deterministically. Field order in the JSON
// file never matters: every collection is sorted by id first, and every value
// is written into a canonical `key=value` stream.
func ComputeDigests(record Record) Digests {
	return ComputeDigestsWithSurface(record, "")
}

// ComputeDigestsWithSurface folds an optional presentation surface (the chapter
// design brief's art direction and presentation settings) into the presentation
// digest only. Restyling a chapter can therefore never invalidate the reviewed
// facts, while a visual review can still record exactly which look it approved.
func ComputeDigestsWithSurface(record Record, surface string) Digests {
	h := sha256.New()
	fmt.Fprintf(h, "record.schema=%d\n", record.SchemaVersion)
	fmt.Fprintf(h, "record.chapter=%s\n", record.ChapterID)

	evidence := append([]Evidence(nil), record.Evidence...)
	sort.Slice(evidence, func(i, j int) bool { return evidence[i].ID < evidence[j].ID })
	for _, item := range evidence {
		fmt.Fprintf(h, "evidence=%s|%s|%s|%s|%s|%s|%s|%s|%d|%d\n",
			item.ID, item.ChapterID, item.BlockID, item.SourceHash,
			byteRangeKey(item.ByteRange), item.ExcerptHash, item.AssetPath, item.AssetSHA256,
			item.FigureIndex, item.Occurrence)
	}

	claims := append([]Claim(nil), record.Claims...)
	sort.Slice(claims, func(i, j int) bool { return claims[i].ID < claims[j].ID })
	for _, claim := range claims {
		fmt.Fprintf(h, "claim=%s|%s|%s|%s|%s\n",
			claim.ID, claim.Kind,
			strings.Join(sortedCopy(claim.Evidence), ","),
			strings.Join(sortedCopy(claim.Requires), ","),
			meaningKey(claim.Meaning))
	}

	relations := append([]Relation(nil), record.Relations...)
	sort.Slice(relations, func(i, j int) bool { return relations[i].ID < relations[j].ID })
	for _, relation := range relations {
		fmt.Fprintf(h, "relation=%s|%s|%s|%s|%s\n",
			relation.ID, relation.Kind,
			strings.Join(sortedCopy(relation.From), ","),
			strings.Join(sortedCopy(relation.To), ","),
			axisKey(relation.Axis))
	}

	calculations := append([]Calculation(nil), record.Calculations...)
	sort.Slice(calculations, func(i, j int) bool { return calculations[i].ID < calculations[j].ID })
	for _, calculation := range calculations {
		inputs := make([]string, 0, len(calculation.Inputs))
		for _, input := range calculation.Inputs {
			inputs = append(inputs, fmt.Sprintf("%s/%s/%s/%s/%s/%s",
				input.Ref, input.Amount, input.Unit, input.Role,
				baselineKey(input.Baseline), input.Label))
		}
		fmt.Fprintf(h, "calc=%s|%s|%s|%s|%s|%s|%d|%s|%s\n",
			calculation.ID, calculation.ClaimID, calculation.Op,
			strings.Join(inputs, ";"), calculation.Unit,
			assumptionKey(calculation.Assumption), calculation.Precision,
			calculation.Rounding, calculation.Assumption.Unit)
	}

	for _, graphic := range graphicsDigestKey(record.Graphics) {
		fmt.Fprintf(h, "graphic=%s\n", graphic)
	}
	for _, signal := range signalsDigestKey(record.Signals) {
		fmt.Fprintf(h, "signal=%s\n", signal)
	}

	media := append([]Media(nil), record.Media...)
	sort.Slice(media, func(i, j int) bool { return media[i].ID < media[j].ID })
	for _, item := range media {
		fmt.Fprintf(h, "media=%s|%s|%s|%s|%s|%s\n",
			item.ID, item.AssetPath, item.AssetSHA256, item.Role, item.Disposition, item.Target)
	}
	semantic := hex.EncodeToString(h.Sum(nil))

	p := sha256.New()
	for _, item := range record.Path {
		fmt.Fprintf(p, "path=%s|%s|%s|%s|%s|%s|%s|%s|%s|%s\n",
			item.ID, item.Kind, item.Heading, item.Section,
			strings.Join(item.ClaimIDs, ","), item.RelationID,
			item.CalculationID, item.MediaID, item.TitleID, item.Visibility)
	}

	expressions := append([]Expression(nil), record.Expressions...)
	sort.Slice(expressions, func(i, j int) bool { return expressions[i].ID < expressions[j].ID })
	for _, expression := range expressions {
		langs := make([]string, 0, len(expression.Langs))
		for lang := range expression.Langs {
			langs = append(langs, lang)
		}
		sort.Strings(langs)
		for _, lang := range langs {
			text := expression.Langs[lang]
			fmt.Fprintf(p, "expr=%s|%s|%s|%s|%s\n", expression.ID, lang, text.Text, text.BlockRef, text.Template)
		}
	}

	for _, lang := range record.DeclaredLangs() {
		fmt.Fprintf(p, "lang=%s\n", lang)
	}

	for _, claim := range claims {
		fmt.Fprintf(p, "framing=%s|%s|%s\n", claim.ID, claim.Module, claim.ModuleHeading)
	}
	// The Studio layout expression is presentation only: rearranging a chapter
	// can never invalidate a reviewed fact, while a visual review still records
	// the exact arrangement it approved.
	for _, block := range record.Layout {
		fmt.Fprintf(p, "layout=%s|%s|%s|%s|%s|%s|%s|%s|%t|%s\n",
			block.ID, block.Kind, block.Chrome, block.Title, block.Standfirst,
			block.Caption, block.AsideTitle, block.PullQuote, block.DropCap,
			strings.Join(block.ClaimIDs, ","))
		fmt.Fprintf(p, "layout-aside=%s|%s\n", block.ID, strings.Join(block.Aside, ","))
		for _, pane := range block.Panes {
			fmt.Fprintf(p, "layout-pane=%s|%s|%s\n", block.ID, pane.Title, strings.Join(pane.ClaimIDs, ","))
		}
		fmt.Fprintf(p, "layout-stage=%s|%s\n", block.ID, strings.Join(block.Stage, ","))
		for _, step := range block.Steps {
			fmt.Fprintf(p, "layout-step=%s|%s|%s|%s\n", block.ID, step.Marker, step.Title, strings.Join(step.ClaimIDs, ","))
		}
	}
	for _, calculation := range calculations {
		fmt.Fprintf(p, "display=%s|%s\n", calculation.ID, calculation.ExpectedDisplay)
	}
	for _, item := range media {
		fmt.Fprintf(p, "media-reason=%s|%s\n", item.ID, item.Reason)
	}
	if trimmed := strings.TrimSpace(surface); trimmed != "" {
		fmt.Fprintf(p, "presentation-surface=%s\n", trimmed)
	}
	return Digests{Semantic: semantic, Presentation: hex.EncodeToString(p.Sum(nil))}
}

func sortedCopy(values []string) []string {
	out := append([]string(nil), values...)
	sort.Strings(out)
	return out
}

func byteRangeKey(r *ByteRange) string {
	if r == nil {
		return ""
	}
	return fmt.Sprintf("%d-%d", r.Start, r.End)
}

func meaningKey(m Meaning) string {
	value := ""
	if m.Value != nil {
		value = m.Value.Amount + "/" + m.Value.Unit + "/" + baselineKey(m.Value.Baseline) + "/" + unitLabelsKey(m.Value.UnitLabels)
	}
	return strings.Join([]string{
		m.Subject, m.Event, m.Period, m.EventYear, m.TargetYear, m.PublishedYear,
		m.Unit, m.Geography, m.GeographyLevel, m.Definition, m.Denominator,
		m.Baseline, m.Precision, m.Certainty, value,
	}, "|")
}

// unitLabelsKey renders the reviewed per-language unit wording deterministically,
// so changing a translated unit invalidates the review like any other meaning.
func unitLabelsKey(labels map[string]string) string {
	if len(labels) == 0 {
		return ""
	}
	langs := make([]string, 0, len(labels))
	for lang := range labels {
		langs = append(langs, lang)
	}
	sort.Strings(langs)
	parts := make([]string, 0, len(langs))
	for _, lang := range langs {
		parts = append(parts, lang+"="+labels[lang])
	}
	return strings.Join(parts, ",")
}

func baselineKey(b *Baseline) string {
	if b == nil {
		return ""
	}
	return b.Amount + "/" + b.Unit + "/" + b.Label
}

func axisKey(a *Axis) string {
	if a == nil {
		return ""
	}
	return strings.Join([]string{a.Metric, a.Unit, a.GeographyLevel, a.Period, a.Definition, a.Denominator, a.Baseline}, "|")
}

func assumptionKey(a Assumption) string {
	return strings.Join([]string{a.ID, a.Text, a.Unit}, "|")
}

// Sign records a reviewer verdict over the record's current digests. It is the
// canonical way to approve a record: the digests are always the ones the
// compiler and the delivery gate will recompute, so a hand-typed digest can
// never drift from the reviewed content.
func Sign(record Record, reviewer, verdict, note, reviewedAt string) Record {
	return SignWithSurface(record, reviewer, verdict, note, reviewedAt, "")
}

// SignWithSurface records a verdict over the record's current digests including
// the chapter presentation surface.
func SignWithSurface(record Record, reviewer, verdict, note, reviewedAt, surface string) Record {
	if verdict == "" {
		verdict = VerdictApproved
	}
	digests := ComputeDigestsWithSurface(record, surface)
	record.Reviews = append(record.Reviews, Review{
		Reviewer:           reviewer,
		Verdict:            verdict,
		ReviewedAt:         reviewedAt,
		SemanticDigest:     digests.Semantic,
		PresentationDigest: digests.Presentation,
		Note:               note,
	})
	return record
}
