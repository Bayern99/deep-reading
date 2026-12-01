package review

// Dependency-driven partial revision and impact preview (ADR 0008 §4, §9, §12).
//
// A revision never retypes a fact across faces. One structured patch updates the
// record entries an editor named; the dependency graph inside the record then
// tells the caller exactly which claims, calculations, relations, path steps,
// figures, expressions, citations, and required caveats can no longer be
// assumed reviewed. Everything outside that transitive closure keeps its prior
// valid review fingerprint and needs no re-review.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"deepread/internal/bundle"
)

// Invalidation kinds reported by an impact preview.
const (
	InvalidationSemantic     = "semantic"
	InvalidationPresentation = "presentation"
	InvalidationNone         = "none"
)

// Patch is one structured partial revision. Every entry is identified by `id`
// and deep-merged into the existing record entry: nested objects merge
// key-by-key, arrays replace, and a JSON `null` removes the key. A claim may
// therefore update `meaning`, `evidence`, `requires`, `kind`, `value`, or any
// other field without retyping the rest of the entry.
//
// An expression entry additionally accepts a `lang` shorthand:
//
//	{"id": "claim:c-target", "lang": "zh-CN", "text": "…"}
//
// which merges into `langs["zh-CN"]`; `--lang` supplies the default language
// when the entry omits one. `langs` itself may also be merged directly.
type Patch struct {
	Langs        []string          `json:"langs,omitempty"`
	Claims       []json.RawMessage `json:"claims,omitempty"`
	Evidence     []json.RawMessage `json:"evidence,omitempty"`
	Relations    []json.RawMessage `json:"relations,omitempty"`
	Calculations []json.RawMessage `json:"calculations,omitempty"`
	Media        []json.RawMessage `json:"media,omitempty"`
	Path         []json.RawMessage `json:"path,omitempty"`
	Expressions  []json.RawMessage `json:"expressions,omitempty"`
}

// PatchSeeds names every record entry the patch targeted, in patch order.
type PatchSeeds struct {
	Claims          []string            `json:"claims,omitempty"`
	Evidence        []string            `json:"evidence,omitempty"`
	Relations       []string            `json:"relations,omitempty"`
	Calculations    []string            `json:"calculations,omitempty"`
	Media           []string            `json:"media,omitempty"`
	Path            []string            `json:"path,omitempty"`
	Expressions     []string            `json:"expressions,omitempty"`
	ExpressionLangs map[string][]string `json:"expressionLangs,omitempty"`
}

// Empty reports whether the patch targets no entry at all.
func (s PatchSeeds) Empty() bool {
	return len(s.Claims) == 0 && len(s.Evidence) == 0 && len(s.Relations) == 0 &&
		len(s.Calculations) == 0 && len(s.Media) == 0 && len(s.Path) == 0 && len(s.Expressions) == 0
}

// AffectedExpression is one expression id whose wording may change, with the
// languages the impact preview expects to move.
type AffectedExpression struct {
	ID     string   `json:"id"`
	Langs  []string `json:"langs,omitempty"`
	Reason string   `json:"reason,omitempty"`
}

// AffectedCitation is one persisted citation entry that cites a block bound to
// an affected claim or evidence entry.
type AffectedCitation struct {
	Statement string   `json:"statement"`
	SourceID  string   `json:"sourceId"`
	BlockIDs  []string `json:"blockIds,omitempty"`
}

// ClaimInvalidation classifies one affected claim as a semantic (fact) or
// presentation (wording/order) change.
type ClaimInvalidation struct {
	ClaimID string `json:"claimId"`
	Kind    string `json:"kind"`
}

// Impact is the complete dry-run report of one proposed revision.
type Impact struct {
	DocPath                string                 `json:"docPath"`
	DryRun                 bool                   `json:"dryRun"`
	MsgID                  string                 `json:"msgId,omitempty"`
	Lang                   string                 `json:"lang,omitempty"`
	InvalidationKind       string                 `json:"invalidationKind"`
	ChangedClaims          []string               `json:"changedClaims,omitempty"`
	AffectedClaims         []string               `json:"affectedClaims,omitempty"`
	AffectedEvidence       []string               `json:"affectedEvidence,omitempty"`
	AffectedCalculations   []string               `json:"affectedCalculations,omitempty"`
	AffectedRelations      []string               `json:"affectedRelations,omitempty"`
	AffectedPathItems      []string               `json:"affectedPathItems,omitempty"`
	AffectedMedia          []string               `json:"affectedMedia,omitempty"`
	AffectedExpressions    []AffectedExpression   `json:"affectedExpressions,omitempty"`
	AffectedCitations      []AffectedCitation     `json:"affectedCitations,omitempty"`
	CaveatsNeedingReReview []string               `json:"caveatsNeedingReReview,omitempty"`
	UnaffectedClaims       []string               `json:"unaffectedClaims,omitempty"`
	PreservedReviews       []PreservedClaimReview `json:"preservedReviews,omitempty"`
	ReReviewedClaims       []string               `json:"reReviewedClaims,omitempty"`
	ClaimInvalidations     []ClaimInvalidation    `json:"claimInvalidations,omitempty"`
	StatusBefore           string                 `json:"statusBefore,omitempty"`
	StatusAfter            string                 `json:"statusAfter,omitempty"`
	SemanticDigestBefore   string                 `json:"semanticDigestBefore,omitempty"`
	SemanticDigestAfter    string                 `json:"semanticDigestAfter,omitempty"`
	PresentationBefore     string                 `json:"presentationDigestBefore,omitempty"`
	PresentationAfter      string                 `json:"presentationDigestAfter,omitempty"`
}

// ParsePatch decodes one structured revision patch. Unknown top-level keys are
// rejected so a typo can never silently produce a no-op revision.
func ParsePatch(raw []byte) (Patch, error) {
	var patch Patch
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return patch, newError("INVALID_PATCH", "patch", "revision patch is empty",
			`Pass a JSON object such as {"claims":[{"id":"c1","meaning":{"targetYear":"2026"}}]}.`)
	}
	if trimmed[0] != '{' {
		return patch, newError("INVALID_PATCH", "patch", "revision patch must be a JSON object",
			`Pass a JSON object such as {"claims":[{"id":"c1","meaning":{"targetYear":"2026"}}]}.`)
	}
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&patch); err != nil {
		return Patch{}, newError("INVALID_PATCH", "patch", fmt.Sprintf("parse revision patch: %v", err),
			"Use only the documented keys: langs, claims, evidence, relations, calculations, media, path, expressions.")
	}
	if patch.Empty() && len(patch.Langs) == 0 {
		return patch, newError("INVALID_PATCH", "patch", "revision patch targets no record entry",
			"Name at least one claim, expression, evidence, relation, calculation, media, or path entry by id.")
	}
	for _, raw := range patch.Claims {
		if _, err := rawID(raw); err != nil {
			return Patch{}, patchEntryError("claims", err)
		}
	}
	return patch, nil
}

// Empty reports whether the patch carries no entry list or language list.
func (p Patch) Empty() bool {
	return len(p.Langs) == 0 && len(p.Claims) == 0 && len(p.Evidence) == 0 &&
		len(p.Relations) == 0 && len(p.Calculations) == 0 && len(p.Media) == 0 &&
		len(p.Path) == 0 && len(p.Expressions) == 0
}

// ApplyPatch deep-merges the patch into a copy of record and reports the
// targeted entry ids. The input record is never mutated.
func ApplyPatch(record Record, patch Patch, defaultLang string) (Record, PatchSeeds, error) {
	out := cloneRecordValue(record)
	seeds := PatchSeeds{ExpressionLangs: map[string][]string{}}
	if len(patch.Langs) > 0 {
		out.Langs = append([]string(nil), patch.Langs...)
	}
	var err error
	allowCreate := true
	if out.Claims, seeds.Claims, err = mergeRecordList("claims", out.Claims, patch.Claims, allowCreate); err != nil {
		return Record{}, seeds, err
	}
	if out.Evidence, seeds.Evidence, err = mergeRecordList("evidence", out.Evidence, patch.Evidence, allowCreate); err != nil {
		return Record{}, seeds, err
	}
	if out.Relations, seeds.Relations, err = mergeRecordList("relations", out.Relations, patch.Relations, allowCreate); err != nil {
		return Record{}, seeds, err
	}
	if out.Calculations, seeds.Calculations, err = mergeRecordList("calculations", out.Calculations, patch.Calculations, allowCreate); err != nil {
		return Record{}, seeds, err
	}
	if out.Media, seeds.Media, err = mergeRecordList("media", out.Media, patch.Media, allowCreate); err != nil {
		return Record{}, seeds, err
	}
	if out.Path, seeds.Path, err = mergeRecordList("path", out.Path, patch.Path, allowCreate); err != nil {
		return Record{}, seeds, err
	}
	if out.Expressions, seeds.Expressions, seeds.ExpressionLangs, err = mergeExpressionList(out.Expressions, patch.Expressions, defaultLang); err != nil {
		return Record{}, seeds, err
	}
	return out, seeds, nil
}

// ClaimFingerprint is one claim's independently recomputable review identity.
// It hashes only the claim's own dependency closure, so an unrelated claim in
// the same chapter keeps a stable fingerprint across a partial revision.
type ClaimFingerprint struct {
	ClaimID            string `json:"claimId"`
	SemanticDigest     string `json:"semanticDigest"`
	PresentationDigest string `json:"presentationDigest"`
}

// ClaimFingerprints computes one fingerprint per claim, sorted by claim id.
func ClaimFingerprints(record Record) []ClaimFingerprint {
	out := make([]ClaimFingerprint, 0, len(record.Claims))
	for _, claim := range record.Claims {
		sub := claimSubRecord(record, claim.ID)
		digests := ComputeDigests(sub)
		out = append(out, ClaimFingerprint{
			ClaimID:            claim.ID,
			SemanticDigest:     digests.Semantic,
			PresentationDigest: digests.Presentation,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ClaimID < out[j].ClaimID })
	return out
}

// claimSubRecord projects the record onto one claim's dependency closure: the
// claim and its required caveats, their evidence, the calculations that produce
// them, the relations and reading-path steps that present them, the figures
// bound to them, and the expressions (or slotted wording) that quote them.
func claimSubRecord(record Record, claimID string) Record {
	claimSet := map[string]bool{}
	var collectRequires func(id string)
	collectRequires = func(id string) {
		if claimSet[id] {
			return
		}
		claim, ok := record.ClaimByID(id)
		if !ok {
			return
		}
		claimSet[id] = true
		for _, required := range claim.Requires {
			collectRequires(required)
		}
	}
	collectRequires(claimID)

	entity := map[string]bool{}
	for id := range claimSet {
		entity[id] = true
		entity["claim:"+id] = true
	}
	evidenceSet := map[string]bool{}
	for _, claim := range record.Claims {
		if !claimSet[claim.ID] {
			continue
		}
		for _, id := range claim.Evidence {
			evidenceSet[id] = true
			entity[id] = true
		}
	}
	calcSet := map[string]bool{}
	for _, calculation := range record.Calculations {
		if claimSet[calculation.ClaimID] {
			calcSet[calculation.ID] = true
			entity[calculation.ID] = true
			entity["calc:"+calculation.ID] = true
		}
	}
	relationSet := map[string]bool{}
	for _, relation := range record.Relations {
		hit := false
		for _, id := range append(append([]string(nil), relation.From...), relation.To...) {
			if claimSet[id] {
				hit = true
			}
		}
		if hit {
			relationSet[relation.ID] = true
			entity[relation.ID] = true
			entity["relation:"+relation.ID] = true
		}
	}
	mediaSet := map[string]bool{}
	for _, media := range record.Media {
		if claimSet[media.Target] {
			mediaSet[media.ID] = true
			entity[media.ID] = true
			entity["media:"+media.ID] = true
			entity["caption:"+media.ID] = true
		}
	}

	out := Record{SchemaVersion: record.SchemaVersion, ChapterID: record.ChapterID, Langs: record.Langs}
	for _, claim := range record.Claims {
		if claimSet[claim.ID] {
			out.Claims = append(out.Claims, claim)
		}
	}
	for _, evidence := range record.Evidence {
		if evidenceSet[evidence.ID] {
			out.Evidence = append(out.Evidence, evidence)
		}
	}
	for _, calculation := range record.Calculations {
		if calcSet[calculation.ID] {
			out.Calculations = append(out.Calculations, calculation)
		}
	}
	for _, relation := range record.Relations {
		if relationSet[relation.ID] {
			out.Relations = append(out.Relations, relation)
		}
	}
	for _, media := range record.Media {
		if mediaSet[media.ID] {
			out.Media = append(out.Media, media)
		}
	}
	for _, item := range record.Path {
		hit := false
		for _, id := range item.ClaimIDs {
			if claimSet[id] {
				hit = true
			}
		}
		if relationSet[item.RelationID] || calcSet[item.CalculationID] || mediaSet[item.MediaID] {
			hit = true
		}
		for _, id := range item.ClaimIDs {
			if claimSet[id] {
				hit = true
			}
		}
		if hit {
			out.Path = append(out.Path, item)
		}
	}
	for _, expression := range record.Expressions {
		if expressionReferences(record, expression, entity) {
			out.Expressions = append(out.Expressions, expression)
		}
	}
	return out
}

// expressionReferences reports whether one expression quotes any entity in the
// supplied id closure, either by its own id prefix or through a render slot.
func expressionReferences(record Record, expression Expression, entity map[string]bool) bool {
	id := strings.TrimSpace(expression.ID)
	if entity[id] {
		return true
	}
	if prefix, rest, ok := strings.Cut(id, ":"); ok {
		switch prefix {
		case "claim", "calc", "media", "caption", "relation", "evidence", "title", "value":
			if entity[rest] || entity[id] {
				return true
			}
		}
	}
	for _, entry := range expression.Langs {
		for _, match := range slotRE.FindAllStringSubmatch(entry.Text+entry.Template, -1) {
			if len(match) != 3 {
				continue
			}
			ref := strings.TrimSpace(match[2])
			if entity[ref] || entity[match[1]+":"+ref] {
				return true
			}
		}
	}
	return false
}

// ComputeImpact builds the dependency graph from before/after records and
// reports the full transitive consequence of the patch seeds.
func ComputeImpact(before, after Record, seeds PatchSeeds, docPath string, citations bundle.CitationMap) Impact {
	impact := Impact{DocPath: docPath, ChangedClaims: append([]string(nil), seeds.Claims...)}

	beforeDigests := ComputeDigests(before)
	afterDigests := ComputeDigests(after)
	impact.SemanticDigestBefore = beforeDigests.Semantic
	impact.SemanticDigestAfter = afterDigests.Semantic
	impact.PresentationBefore = beforeDigests.Presentation
	impact.PresentationAfter = afterDigests.Presentation
	impact.InvalidationKind = invalidationKind(beforeDigests, afterDigests)

	graph := buildDepGraph(before, after)
	claimKinds := map[string]string{}
	affectedClaims := map[string]bool{}
	affectedEvidence := map[string]bool{}
	affectedCalc := map[string]bool{}
	affectedRelations := map[string]bool{}
	affectedPath := map[string]bool{}
	affectedMedia := map[string]bool{}
	affectedExpr := map[string]bool{}

	queue := make([]string, 0, len(seeds.Claims))
	pushClaim := func(id string, kind string) {
		id = strings.TrimSpace(id)
		if id == "" {
			return
		}
		if _, ok := after.ClaimByID(id); !ok {
			return
		}
		if kind == "" {
			kind = InvalidationSemantic
		}
		if existing, ok := claimKinds[id]; !ok || existing != InvalidationSemantic {
			claimKinds[id] = kind
		}
		if !affectedClaims[id] {
			affectedClaims[id] = true
			queue = append(queue, id)
		}
	}
	for _, id := range seeds.Claims {
		pushClaim(id, InvalidationSemantic)
	}
	for _, id := range seeds.Evidence {
		affectedEvidence[id] = true
		for _, claimID := range graph.evidenceClaims[id] {
			pushClaim(claimID, InvalidationSemantic)
		}
	}
	for _, id := range seeds.Relations {
		affectedRelations[id] = true
		for _, claimID := range graph.relationClaims[id] {
			pushClaim(claimID, InvalidationSemantic)
		}
		for _, pathID := range graph.relationPaths[id] {
			affectedPath[pathID] = true
		}
	}
	for _, id := range seeds.Calculations {
		affectedCalc[id] = true
		for _, claimID := range graph.calcClaims[id] {
			pushClaim(claimID, InvalidationSemantic)
		}
		for _, pathID := range graph.calcPaths[id] {
			affectedPath[pathID] = true
		}
	}
	for _, id := range seeds.Media {
		affectedMedia[id] = true
		if media, ok := after.MediaByID(id); ok {
			pushClaim(media.Target, InvalidationSemantic)
		}
		for _, pathID := range graph.mediaPaths[id] {
			affectedPath[pathID] = true
		}
	}
	for _, id := range seeds.Path {
		affectedPath[id] = true
		for _, claimID := range graph.pathClaims[id] {
			pushClaim(claimID, InvalidationPresentation)
		}
		for _, relationID := range graph.pathRelations[id] {
			affectedRelations[relationID] = true
		}
		for _, calcID := range graph.pathCalculations[id] {
			affectedCalc[calcID] = true
		}
		for _, mediaID := range graph.pathMedia[id] {
			affectedMedia[mediaID] = true
		}
	}
	for _, id := range seeds.Expressions {
		affectedExpr[id] = true
		for _, claimID := range graph.expressionClaims[id] {
			pushClaim(claimID, InvalidationPresentation)
		}
	}

	for len(queue) > 0 {
		claimID := queue[0]
		queue = queue[1:]
		for _, evidenceID := range graph.claimEvidence[claimID] {
			affectedEvidence[evidenceID] = true
		}
		for _, calcID := range graph.claimCalculations[claimID] {
			affectedCalc[calcID] = true
			for _, pathID := range graph.calcPaths[calcID] {
				affectedPath[pathID] = true
			}
			if result := graph.calcResult[calcID]; result != "" {
				pushClaim(result, InvalidationSemantic)
			}
		}
		for _, relationID := range graph.claimRelations[claimID] {
			affectedRelations[relationID] = true
			for _, pathID := range graph.relationPaths[relationID] {
				affectedPath[pathID] = true
			}
		}
		for _, pathID := range graph.claimPaths[claimID] {
			affectedPath[pathID] = true
		}
		for _, mediaID := range graph.claimMedia[claimID] {
			affectedMedia[mediaID] = true
			for _, pathID := range graph.mediaPaths[mediaID] {
				affectedPath[pathID] = true
			}
		}
		for _, expressionID := range graph.claimExpressions[claimID] {
			affectedExpr[expressionID] = true
		}
	}

	// A claim whose own fingerprint moved is affected even when the graph could
	// not see it (for example a derived value recomputed through a calculation
	// chain). Semantic drift always wins over presentation drift.
	beforeFP := fingerprintMap(ClaimFingerprints(before))
	for _, fingerprint := range ClaimFingerprints(after) {
		prior, existed := beforeFP[fingerprint.ClaimID]
		if !existed || fingerprint == prior {
			continue
		}
		kind := InvalidationPresentation
		if fingerprint.SemanticDigest != prior.SemanticDigest {
			kind = InvalidationSemantic
		}
		pushClaim(fingerprint.ClaimID, kind)
	}

	// Required caveats of an affected claim sit beside it on the reading path,
	// so their fit has to be re-checked even though their own text did not move.
	caveatSet := map[string]bool{}
	caveatQueue := sortedKeys(affectedClaims)
	for len(caveatQueue) > 0 {
		claimID := caveatQueue[0]
		caveatQueue = caveatQueue[1:]
		claim, ok := after.ClaimByID(claimID)
		if !ok {
			continue
		}
		for _, required := range claim.Requires {
			if affectedClaims[required] || caveatSet[required] {
				continue
			}
			caveatSet[required] = true
			caveatQueue = append(caveatQueue, required)
		}
	}

	for caveatID := range caveatSet {
		for _, pathID := range graph.claimPaths[caveatID] {
			affectedPath[pathID] = true
		}
	}
	impact.AffectedClaims = sortedKeys(affectedClaims)
	impact.AffectedEvidence = sortedKeys(affectedEvidence)
	impact.AffectedCalculations = sortedKeys(affectedCalc)
	impact.AffectedRelations = sortedKeys(affectedRelations)
	impact.AffectedPathItems = sortedKeys(affectedPath)
	impact.AffectedMedia = sortedKeys(affectedMedia)
	impact.CaveatsNeedingReReview = sortedKeys(caveatSet)
	for _, claimID := range impact.AffectedClaims {
		kind := claimKinds[claimID]
		if kind == "" {
			kind = InvalidationSemantic
		}
		impact.ClaimInvalidations = append(impact.ClaimInvalidations, ClaimInvalidation{ClaimID: claimID, Kind: kind})
		if kind == InvalidationSemantic {
			impact.ReReviewedClaims = append(impact.ReReviewedClaims, claimID)
		}
	}
	// A presentation-only claim is still re-approved, just not re-reviewed for
	// its facts; keeping it out of ReReviewedClaims makes the distinction clear.
	impact.AffectedExpressions = affectedExpressions(after, affectedExpr, affectedClaims, affectedCalc, affectedRelations, affectedMedia, seeds)
	impact.AffectedCitations = affectedCitations(after, before, affectedEvidence, affectedClaims, citations)

	for _, claim := range after.Claims {
		if affectedClaims[claim.ID] || caveatSet[claim.ID] {
			continue
		}
		impact.UnaffectedClaims = append(impact.UnaffectedClaims, claim.ID)
	}
	impact.PreservedReviews = preservedReviews(before, after, affectedClaims, caveatSet)
	return impact
}

// preservedReviews carries the prior approved fingerprint of every claim whose
// own closure did not change.
func preservedReviews(before, after Record, affected, caveats map[string]bool) []PreservedClaimReview {
	if len(before.Reviews) == 0 {
		return nil
	}
	last := before.Reviews[len(before.Reviews)-1]
	if strings.TrimSpace(last.Verdict) != VerdictApproved {
		return nil
	}
	beforeFP := fingerprintMap(ClaimFingerprints(before))
	afterFP := fingerprintMap(ClaimFingerprints(after))
	var out []PreservedClaimReview
	for _, claim := range after.Claims {
		if affected[claim.ID] || caveats[claim.ID] {
			continue
		}
		prior, ok := beforeFP[claim.ID]
		if !ok {
			continue
		}
		if now, ok := afterFP[claim.ID]; !ok || now != prior {
			continue
		}
		out = append(out, PreservedClaimReview{
			ClaimID:            claim.ID,
			SemanticDigest:     prior.SemanticDigest,
			PresentationDigest: prior.PresentationDigest,
			Reviewer:           last.Reviewer,
			ReviewedAt:         last.ReviewedAt,
			Verdict:            last.Verdict,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ClaimID < out[j].ClaimID })
	return out
}

func invalidationKind(before, after Digests) string {
	if before.Semantic != after.Semantic {
		return InvalidationSemantic
	}
	if before.Presentation != after.Presentation {
		return InvalidationPresentation
	}
	return InvalidationNone
}

func fingerprintMap(fingerprints []ClaimFingerprint) map[string]ClaimFingerprint {
	out := make(map[string]ClaimFingerprint, len(fingerprints))
	for _, fingerprint := range fingerprints {
		out[fingerprint.ClaimID] = fingerprint
	}
	return out
}

// depGraph is the record-internal dependency graph used by the impact preview.
type depGraph struct {
	evidenceClaims    map[string][]string
	claimEvidence     map[string][]string
	claimCalculations map[string][]string
	calcClaims        map[string][]string
	calcResult        map[string]string
	claimRelations    map[string][]string
	relationClaims    map[string][]string
	claimPaths        map[string][]string
	pathClaims        map[string][]string
	pathRelations     map[string][]string
	pathCalculations  map[string][]string
	pathMedia         map[string][]string
	claimMedia        map[string][]string
	claimExpressions  map[string][]string
	expressionClaims  map[string][]string
	relationPaths     map[string][]string
	calcPaths         map[string][]string
	mediaPaths        map[string][]string
}

func buildDepGraph(records ...Record) depGraph {
	g := depGraph{
		evidenceClaims:    map[string][]string{},
		claimEvidence:     map[string][]string{},
		claimCalculations: map[string][]string{},
		calcClaims:        map[string][]string{},
		calcResult:        map[string]string{},
		claimRelations:    map[string][]string{},
		relationClaims:    map[string][]string{},
		claimPaths:        map[string][]string{},
		pathClaims:        map[string][]string{},
		pathRelations:     map[string][]string{},
		pathCalculations:  map[string][]string{},
		pathMedia:         map[string][]string{},
		claimMedia:        map[string][]string{},
		claimExpressions:  map[string][]string{},
		expressionClaims:  map[string][]string{},
		relationPaths:     map[string][]string{},
		calcPaths:         map[string][]string{},
		mediaPaths:        map[string][]string{},
	}
	for _, record := range records {
		for _, claim := range record.Claims {
			for _, evidenceID := range claim.Evidence {
				g.claimEvidence[claim.ID] = appendUnique(g.claimEvidence[claim.ID], evidenceID)
				g.evidenceClaims[evidenceID] = appendUnique(g.evidenceClaims[evidenceID], claim.ID)
			}
		}
		for _, calculation := range record.Calculations {
			g.calcResult[calculation.ID] = calculation.ClaimID
			g.calcClaims[calculation.ID] = appendUnique(g.calcClaims[calculation.ID], calculation.ClaimID)
			g.claimCalculations[calculation.ClaimID] = appendUnique(g.claimCalculations[calculation.ClaimID], calculation.ID)
			for _, input := range calculation.Inputs {
				if claimID, ok := strings.CutPrefix(strings.TrimSpace(input.Ref), "claim:"); ok && claimID != "" {
					g.claimCalculations[claimID] = appendUnique(g.claimCalculations[claimID], calculation.ID)
					g.calcClaims[calculation.ID] = appendUnique(g.calcClaims[calculation.ID], claimID)
				}
			}
		}
		for _, relation := range record.Relations {
			for _, claimID := range append(append([]string(nil), relation.From...), relation.To...) {
				g.claimRelations[claimID] = appendUnique(g.claimRelations[claimID], relation.ID)
				g.relationClaims[relation.ID] = appendUnique(g.relationClaims[relation.ID], claimID)
			}
		}
		for _, item := range record.Path {
			for _, claimID := range item.ClaimIDs {
				g.claimPaths[claimID] = appendUnique(g.claimPaths[claimID], item.ID)
				g.pathClaims[item.ID] = appendUnique(g.pathClaims[item.ID], claimID)
			}
			if item.RelationID != "" {
				g.pathRelations[item.ID] = appendUnique(g.pathRelations[item.ID], item.RelationID)
				g.relationPaths[item.RelationID] = appendUnique(g.relationPaths[item.RelationID], item.ID)
			}
			if item.CalculationID != "" {
				g.pathCalculations[item.ID] = appendUnique(g.pathCalculations[item.ID], item.CalculationID)
				g.calcPaths[item.CalculationID] = appendUnique(g.calcPaths[item.CalculationID], item.ID)
			}
			if item.MediaID != "" {
				g.pathMedia[item.ID] = appendUnique(g.pathMedia[item.ID], item.MediaID)
				g.mediaPaths[item.MediaID] = appendUnique(g.mediaPaths[item.MediaID], item.ID)
			}
		}
		for _, media := range record.Media {
			if strings.TrimSpace(media.Target) != "" {
				g.claimMedia[media.Target] = appendUnique(g.claimMedia[media.Target], media.ID)
			}
		}
		for _, expression := range record.Expressions {
			for _, claimID := range expressionClaimRefs(record, expression) {
				g.claimExpressions[claimID] = appendUnique(g.claimExpressions[claimID], expression.ID)
				g.expressionClaims[expression.ID] = appendUnique(g.expressionClaims[expression.ID], claimID)
			}
		}
	}
	return g
}

// expressionClaimRefs resolves the claim ids one expression quotes, either
// through its id prefix or through a render slot.
func expressionClaimRefs(record Record, expression Expression) []string {
	seen := map[string]bool{}
	add := func(id string) {
		if _, ok := record.ClaimByID(id); ok {
			seen[id] = true
		}
	}
	if _, rest, ok := strings.Cut(strings.TrimSpace(expression.ID), ":"); ok {
		add(rest)
	}
	for _, entry := range expression.Langs {
		for _, match := range slotRE.FindAllStringSubmatch(entry.Text+entry.Template, -1) {
			if len(match) != 3 {
				continue
			}
			ref := strings.TrimSpace(match[2])
			add(ref)
			if calculation, ok := record.CalculationByID(ref); ok {
				add(calculation.ClaimID)
			}
		}
	}
	return sortedKeys(seen)
}

func affectedExpressions(record Record, marked map[string]bool, claims, calculations, relations, media map[string]bool, seeds PatchSeeds) []AffectedExpression {
	byID := map[string]Expression{}
	for _, expression := range record.Expressions {
		byID[expression.ID] = expression
	}
	var out []AffectedExpression
	for _, id := range sortedKeys(marked) {
		expression, ok := byID[id]
		if !ok {
			continue
		}
		patchedLangs := seeds.ExpressionLangs[id]
		entityAffected := false
		if _, rest, ok := strings.Cut(strings.TrimSpace(id), ":"); ok {
			if claims[rest] || calculations[rest] || relations[rest] || media[rest] {
				entityAffected = true
			}
		}
		for _, entry := range expression.Langs {
			for _, match := range slotRE.FindAllStringSubmatch(entry.Text+entry.Template, -1) {
				if len(match) != 3 {
					continue
				}
				ref := strings.TrimSpace(match[2])
				if claims[ref] || calculations[ref] || relations[ref] || media[ref] {
					entityAffected = true
				}
				if calculation, ok := record.CalculationByID(ref); ok && claims[calculation.ClaimID] {
					entityAffected = true
				}
			}
		}
		langSet := map[string]bool{}
		if entityAffected {
			for _, lang := range expression.DeclaredLangList() {
				langSet[lang] = true
			}
		}
		for _, lang := range patchedLangs {
			langSet[lang] = true
		}
		reason := "wording_patch"
		if entityAffected {
			reason = "entity_changed"
			if len(patchedLangs) > 0 {
				reason = "wording_and_entity"
			}
		}
		languages := sortedKeys(langSet)
		out = append(out, AffectedExpression{ID: id, Langs: languages, Reason: reason})
	}
	return out
}

func affectedCitations(after, before Record, affectedEvidence, affectedClaims map[string]bool, citations bundle.CitationMap) []AffectedCitation {
	blocks := map[string]bool{}
	collect := func(record Record) {
		for _, evidence := range record.Evidence {
			if affectedEvidence[evidence.ID] {
				if blockID := strings.TrimSpace(evidence.BlockID); blockID != "" {
					blocks[blockID] = true
				}
			}
		}
		for _, claim := range record.Claims {
			if !affectedClaims[claim.ID] {
				continue
			}
			for _, evidenceID := range claim.Evidence {
				if evidence, ok := record.EvidenceByID(evidenceID); ok {
					if blockID := strings.TrimSpace(evidence.BlockID); blockID != "" {
						blocks[blockID] = true
					}
				}
			}
		}
	}
	collect(before)
	collect(after)
	if len(blocks) == 0 || len(citations) == 0 {
		return nil
	}
	var out []AffectedCitation
	for _, statement := range sortedKeys(citations) {
		for _, sourceID := range sortedKeys(citations[statement]) {
			var ids []string
			for _, blockID := range citations[statement][sourceID] {
				if blocks[blockID] {
					ids = append(ids, blockID)
				}
			}
			if len(ids) > 0 {
				out = append(out, AffectedCitation{Statement: statement, SourceID: sourceID, BlockIDs: ids})
			}
		}
	}
	return out
}

// ---------------------------------------------------------------------------
// Structured patch merging
// ---------------------------------------------------------------------------

func mergeRecordList[T any](kind string, items []T, patches []json.RawMessage, allowCreate bool) ([]T, []string, error) {
	raws := make([]json.RawMessage, 0, len(items))
	index := map[string]int{}
	for _, item := range items {
		raw, err := json.Marshal(item)
		if err != nil {
			return nil, nil, err
		}
		id, err := rawID(raw)
		if err != nil {
			return nil, nil, patchEntryError(kind, err)
		}
		index[id] = len(raws)
		raws = append(raws, raw)
	}
	seeds := make([]string, 0, len(patches))
	seen := map[string]bool{}
	for _, raw := range patches {
		obj, ok := rawObject(raw)
		if !ok {
			return nil, nil, patchEntryError(kind, fmt.Errorf("entry must be a JSON object"))
		}
		id, err := rawID(raw)
		if err != nil {
			return nil, nil, patchEntryError(kind, err)
		}
		if seen[id] {
			return nil, nil, &Error{Code: "INVALID_PATCH", Path: kind + "/" + id,
				Message: fmt.Sprintf("%s entry %q is patched more than once", kind, id),
				Hint:    "Keep one patch entry per record id."}
		}
		seen[id] = true
		create := false
		if raw, ok := obj["create"]; ok {
			var value bool
			if err := json.Unmarshal(raw, &value); err == nil {
				create = value
			}
			delete(obj, "create")
		}
		position, exists := index[id]
		switch {
		case exists:
			base, ok := rawObject(raws[position])
			if !ok {
				return nil, nil, patchEntryError(kind, fmt.Errorf("existing entry %q is not an object", id))
			}
			raws[position] = mustRawJSON(mergeObject(base, obj))
		case allowCreate && create:
			index[id] = len(raws)
			raws = append(raws, mustRawJSON(obj))
		default:
			return nil, nil, &Error{Code: "PATCH_TARGET_UNKNOWN", Path: kind + "/" + id,
				Message: fmt.Sprintf("%s entry %q does not exist in this record", kind, id),
				Hint:    "Name an existing id, or set \"create\": true to append a new record entry."}
		}
		seeds = append(seeds, id)
	}
	out := make([]T, len(raws))
	for i, raw := range raws {
		var item T
		if err := unmarshalStrict(raw, &item); err != nil {
			return nil, nil, &Error{Code: "INVALID_PATCH", Path: kind,
				Message: fmt.Sprintf("%s entry %d: %v", kind, i, err),
				Hint:    "Use only fields the record schema declares; nested objects merge, arrays replace."}
		}
		out[i] = item
	}
	return out, seeds, nil
}

func mergeExpressionList(items []Expression, patches []json.RawMessage, defaultLang string) ([]Expression, []string, map[string][]string, error) {
	raws := make([]json.RawMessage, 0, len(items))
	index := map[string]int{}
	for _, item := range items {
		raw, err := json.Marshal(item)
		if err != nil {
			return nil, nil, nil, err
		}
		id, err := rawID(raw)
		if err != nil {
			return nil, nil, nil, patchEntryError("expressions", err)
		}
		index[id] = len(raws)
		raws = append(raws, raw)
	}
	seeds := make([]string, 0, len(patches))
	langs := map[string][]string{}
	seen := map[string]bool{}
	for _, raw := range patches {
		obj, ok := rawObject(raw)
		if !ok {
			return nil, nil, nil, patchEntryError("expressions", fmt.Errorf("entry must be a JSON object"))
		}
		id, err := rawID(raw)
		if err != nil {
			return nil, nil, nil, patchEntryError("expressions", err)
		}
		if seen[id] {
			return nil, nil, nil, &Error{Code: "INVALID_PATCH", Path: "expressions/" + id,
				Message: fmt.Sprintf("expression %q is patched more than once", id),
				Hint:    "Merge the language variants into one patch entry."}
		}
		seen[id] = true
		position, exists := index[id]
		if !exists {
			index[id] = len(raws)
			raws = append(raws, mustRawJSON(map[string]any{"id": id, "langs": map[string]any{}}))
			position = index[id]
		}
		base, ok := rawObject(raws[position])
		if !ok {
			return nil, nil, nil, patchEntryError("expressions", fmt.Errorf("existing expression %q is not an object", id))
		}
		delete(obj, "id")
		explicitLang := ""
		if rawLang, ok := obj["lang"]; ok {
			if err := json.Unmarshal(rawLang, &explicitLang); err != nil {
				return nil, nil, nil, &Error{Code: "INVALID_PATCH", Path: "expressions/" + id + "/lang",
					Message: fmt.Sprintf("expression %q has a non-string lang", id)}
			}
			delete(obj, "lang")
		}
		if len(obj) == 0 {
			return nil, nil, nil, &Error{Code: "INVALID_PATCH", Path: "expressions/" + id,
				Message: fmt.Sprintf("expression patch %q changes nothing", id),
				Hint:    "Provide text, template, blockRef, or a langs object."}
		}
		lang := explicitLang
		if lang == "" {
			lang = strings.TrimSpace(defaultLang)
		}
		_, hasLangs := obj["langs"]
		shorthand := lang != "" && !hasLangs
		topLevel := obj
		if shorthand {
			topLevel = map[string]json.RawMessage{}
			for key, value := range obj {
				switch key {
				case "text", "template", "blockRef":
					continue
				}
				topLevel[key] = value
			}
			if len(topLevel) == len(obj) {
				return nil, nil, nil, &Error{Code: "INVALID_PATCH", Path: "expressions/" + id,
					Message: fmt.Sprintf("expression patch %q with lang %q changes no wording", id, lang),
					Hint:    "Provide text, template, or blockRef for the named language."}
			}
		}
		merged := mergeObject(base, topLevel)
		if shorthand {
			merged = mergeLanguageShorthand(merged, lang, obj)
			langs[id] = appendUnique(langs[id], lang)
		} else if hasLangs {
			if patchLangs, ok := rawObject(obj["langs"]); ok {
				for _, key := range sortedKeys(patchLangs) {
					langs[id] = appendUnique(langs[id], key)
				}
			}
		}
		raws[position] = mustRawJSON(merged)
		seeds = append(seeds, id)
	}
	out := make([]Expression, len(raws))
	for i, raw := range raws {
		var expression Expression
		if err := unmarshalStrict(raw, &expression); err != nil {
			return nil, nil, nil, &Error{Code: "INVALID_PATCH", Path: "expressions",
				Message: fmt.Sprintf("expression entry %d: %v", i, err),
				Hint:    "Provide text, template, or blockRef per language."}
		}
		out[i] = expression
	}
	for id := range langs {
		langs[id] = sortedUnique(langs[id])
	}
	return out, seeds, langs, nil
}

// mergeLanguageShorthand folds `text`/`template`/`blockRef` into one language
// entry, so `{"id":"claim:c1","lang":"zh-CN","text":"…"}` never has to restate
// the whole langs object.
func mergeLanguageShorthand(merged map[string]json.RawMessage, lang string, fields map[string]json.RawMessage) map[string]json.RawMessage {
	entryFields := map[string]json.RawMessage{}
	for key, value := range fields {
		switch key {
		case "text", "template", "blockRef":
			entryFields[key] = value
		}
	}
	if len(entryFields) == 0 {
		return merged
	}
	langsObj, ok := rawObject(merged["langs"])
	if !ok {
		langsObj = map[string]json.RawMessage{}
	}
	entry, ok := rawObject(langsObj[lang])
	if !ok {
		entry = map[string]json.RawMessage{}
	}
	mergedEntry := mergeObject(entry, entryFields)
	langsObj[lang] = mustRawJSON(mergedEntry)
	merged["langs"] = mustRawJSON(langsObj)
	return merged
}

func mergeObject(base, patch map[string]json.RawMessage) map[string]json.RawMessage {
	out := make(map[string]json.RawMessage, len(base)+len(patch))
	for key, value := range base {
		out[key] = value
	}
	for key, value := range patch {
		if isJSONNull(value) {
			delete(out, key)
			continue
		}
		patchObj, patchIsObject := rawObject(value)
		baseObj, baseIsObject := rawObject(out[key])
		if patchIsObject && baseIsObject {
			out[key] = mustRawJSON(mergeObject(baseObj, patchObj))
			continue
		}
		out[key] = value
	}
	return out
}

func rawObject(raw json.RawMessage) (map[string]json.RawMessage, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, false
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &obj); err != nil {
		return nil, false
	}
	return obj, true
}

func rawID(raw json.RawMessage) (string, error) {
	obj, ok := rawObject(raw)
	if !ok {
		return "", fmt.Errorf("entry must be a JSON object")
	}
	value, ok := obj["id"]
	if !ok {
		return "", fmt.Errorf("entry has no id")
	}
	var id string
	if err := json.Unmarshal(value, &id); err != nil {
		return "", fmt.Errorf("entry id must be a string")
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return "", fmt.Errorf("entry id cannot be empty")
	}
	return id, nil
}

func isJSONNull(raw json.RawMessage) bool {
	return string(bytes.TrimSpace(raw)) == "null"
}

func mustRawJSON(value any) json.RawMessage {
	if raw, ok := value.(json.RawMessage); ok {
		return raw
	}
	data, err := json.Marshal(value)
	if err != nil {
		return json.RawMessage("null")
	}
	return data
}

func unmarshalStrict(raw []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	return decoder.Decode(target)
}

func patchEntryError(kind string, err error) *Error {
	return &Error{Code: "INVALID_PATCH", Path: kind, Message: err.Error(),
		Hint: "Give every patch entry an id and a JSON object body."}
}

func cloneRecordValue(record Record) Record {
	raw, err := json.Marshal(record)
	if err != nil {
		return record
	}
	var out Record
	if err := json.Unmarshal(raw, &out); err != nil {
		return record
	}
	return out
}

func appendUnique(values []string, value string) []string {
	value = strings.TrimSpace(value)
	if value == "" {
		return values
	}
	for _, existing := range values {
		if existing == value {
			return values
		}
	}
	return append(values, value)
}

func sortedUnique(values []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}

func sortedKeys[V any](values map[string]V) []string {
	out := make([]string, 0, len(values))
	for key := range values {
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}
