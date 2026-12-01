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
	Graphics     []json.RawMessage `json:"graphics,omitempty"`
	Signals      []json.RawMessage `json:"signals,omitempty"`
	Layout       []json.RawMessage `json:"layout,omitempty"`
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
	Graphics        []string            `json:"graphics,omitempty"`
	Signals         []string            `json:"signals,omitempty"`
	Layout          []string            `json:"layout,omitempty"`
	ExpressionLangs map[string][]string `json:"expressionLangs,omitempty"`
}

// Empty reports whether the patch targets no entry at all.
func (s PatchSeeds) Empty() bool {
	return len(s.Claims) == 0 && len(s.Evidence) == 0 && len(s.Relations) == 0 &&
		len(s.Calculations) == 0 && len(s.Media) == 0 && len(s.Path) == 0 && len(s.Expressions) == 0 &&
		len(s.Graphics) == 0 && len(s.Signals) == 0 && len(s.Layout) == 0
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
	DocPath              string               `json:"docPath"`
	DryRun               bool                 `json:"dryRun"`
	MsgID                string               `json:"msgId,omitempty"`
	Lang                 string               `json:"lang,omitempty"`
	InvalidationKind     string               `json:"invalidationKind"`
	ChangedClaims        []string             `json:"changedClaims,omitempty"`
	AffectedClaims       []string             `json:"affectedClaims,omitempty"`
	AffectedEvidence     []string             `json:"affectedEvidence,omitempty"`
	AffectedCalculations []string             `json:"affectedCalculations,omitempty"`
	AffectedRelations    []string             `json:"affectedRelations,omitempty"`
	AffectedPathItems    []string             `json:"affectedPathItems,omitempty"`
	AffectedMedia        []string             `json:"affectedMedia,omitempty"`
	AffectedExpressions  []AffectedExpression `json:"affectedExpressions,omitempty"`
	AffectedCitations    []AffectedCitation   `json:"affectedCitations,omitempty"`
	// AffectedGraphics and AffectedSignals name every declared figure and
	// interaction whose bound facts moved, and AffectedLayout every Studio
	// container that arranges them, so a partial revision never ships a stale
	// figure beside its own corrected prose.
	AffectedGraphics       []string               `json:"affectedGraphics,omitempty"`
	AffectedSignals        []string               `json:"affectedSignals,omitempty"`
	AffectedLayout         []string               `json:"affectedLayout,omitempty"`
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
			"Use only the documented keys: langs, claims, evidence, relations, calculations, media, path, expressions, graphics, signals, layout.")
	}
	if patch.Empty() && len(patch.Langs) == 0 {
		return patch, newError("INVALID_PATCH", "patch", "revision patch targets no record entry",
			"Name at least one claim, expression, evidence, relation, calculation, media, path, graphic, signal, or layout entry by id.")
	}
	for kind, entries := range map[string][]json.RawMessage{
		"claims": patch.Claims, "evidence": patch.Evidence, "relations": patch.Relations,
		"calculations": patch.Calculations, "media": patch.Media, "path": patch.Path,
		"expressions": patch.Expressions, "graphics": patch.Graphics,
		"signals": patch.Signals, "layout": patch.Layout,
	} {
		for _, raw := range entries {
			if _, err := rawID(raw); err != nil {
				return Patch{}, patchEntryError(kind, err)
			}
		}
	}
	return patch, nil
}

// Empty reports whether the patch carries no entry list or language list.
func (p Patch) Empty() bool {
	return len(p.Langs) == 0 && len(p.Claims) == 0 && len(p.Evidence) == 0 &&
		len(p.Relations) == 0 && len(p.Calculations) == 0 && len(p.Media) == 0 &&
		len(p.Path) == 0 && len(p.Expressions) == 0 && len(p.Graphics) == 0 &&
		len(p.Signals) == 0 && len(p.Layout) == 0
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
	if out.Graphics, seeds.Graphics, err = mergeRecordList("graphics", out.Graphics, patch.Graphics, allowCreate); err != nil {
		return Record{}, seeds, err
	}
	if out.Signals, seeds.Signals, err = mergeRecordList("signals", out.Signals, patch.Signals, allowCreate); err != nil {
		return Record{}, seeds, err
	}
	if out.Layout, seeds.Layout, err = mergeRecordList("layout", out.Layout, patch.Layout, allowCreate); err != nil {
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

// claimSubRecord projects the record onto one claim's full transitive
// dependency closure: the claim and its required caveats, their evidence, the
// calculations that produce them together with every calculation, claim, and
// evidence entry those calculations consume, the relations and reading-path
// steps that present them, the figures bound to them, and every expression that
// renders them or quotes them through a `{{claim:}}`, `{{calc:}}`, `{{value:}}`,
// or `{{evidence:}}` slot. A change anywhere upstream therefore always moves the
// claim's fingerprint, so `preservedReviews` can never claim a stale closure.
func claimSubRecord(record Record, claimID string) Record {
	graph := buildDepGraph(record)
	nodes := graph.upstream(claimNode(claimID))

	claimSet := map[string]bool{}
	evidenceSet := map[string]bool{}
	calcSet := map[string]bool{}
	relationSet := map[string]bool{}
	mediaSet := map[string]bool{}
	pathSet := map[string]bool{}
	exprSet := map[string]bool{}
	graphicSet := map[string]bool{}
	signalSet := map[string]bool{}
	layoutSet := map[string]bool{}
	for node := range nodes {
		kind, id := splitNode(node)
		switch kind {
		case nodeClaim:
			claimSet[id] = true
		case nodeEvidence:
			evidenceSet[id] = true
		case nodeCalc:
			calcSet[id] = true
		case nodeRelation:
			relationSet[id] = true
		case nodeMedia:
			mediaSet[id] = true
		case nodePath:
			pathSet[id] = true
		case nodeExpr:
			exprSet[id] = true
		case nodeGraphic:
			graphicSet[id] = true
		case nodeSignal:
			signalSet[id] = true
		case nodeLayout:
			layoutSet[id] = true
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
		if pathSet[item.ID] {
			out.Path = append(out.Path, item)
		}
	}
	for _, expression := range record.Expressions {
		if exprSet[expression.ID] {
			out.Expressions = append(out.Expressions, expression)
		}
	}
	for _, graphic := range record.Graphics {
		if graphicSet[graphic.ID] {
			out.Graphics = append(out.Graphics, graphic)
		}
	}
	for _, signal := range record.Signals {
		if signalSet[signal.ID] {
			out.Signals = append(out.Signals, signal)
		}
	}
	for _, block := range record.Layout {
		if layoutSet[block.ID] {
			out.Layout = append(out.Layout, block)
		}
	}
	return out
}

// ComputeImpact builds the dependency graph from before/after records and
// reports the full transitive consequence of the patch seeds. Every hop is
// followed: a claim change invalidates the calculations that consume it, those
// calculations invalidate their own result claims and every calculation built on
// them, and those results invalidate the claims and expressions that quote them
// through a slot. A shared container (evidence, relation, reading-path step,
// figure) only re-reviews its members when the container itself was patched.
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
	marked := map[string]bool{}
	markNode := func(node string) {
		if node != "" {
			marked[node] = true
		}
	}
	var semanticRoots, presentationRoots []string
	addSeed := func(node string, semantic bool) {
		switch {
		case node == "":
		case nodeKind(node) == nodePath:
			// A reading-path entry is reported, but never pulls the claims it
			// groups into a semantic review on its own.
			markNode(node)
		case semantic:
			semanticRoots = append(semanticRoots, node)
		default:
			presentationRoots = append(presentationRoots, node)
		}
	}
	for _, id := range seeds.Claims {
		addSeed(claimNode(id), true)
	}
	for _, id := range seeds.Calculations {
		addSeed(calcNode(id), true)
	}
	for _, id := range seeds.Evidence {
		markNode(evidenceNode(id))
		for _, node := range graph.members[evidenceNode(id)] {
			addSeed(node, true)
		}
	}
	for _, id := range seeds.Relations {
		markNode(relationNode(id))
		for _, node := range graph.members[relationNode(id)] {
			addSeed(node, true)
		}
	}
	for _, id := range seeds.Media {
		markNode(mediaNode(id))
		for _, node := range graph.members[mediaNode(id)] {
			addSeed(node, true)
		}
	}
	for _, id := range seeds.Path {
		markNode(pathNode(id))
		for _, node := range graph.members[pathNode(id)] {
			addSeed(node, false)
		}
	}
	// A patched figure restates the facts it plots, so the claims it binds are
	// re-reviewed with it. A patched interaction or layout container re-reviews
	// the content it hangs on in the same call.
	for _, id := range seeds.Graphics {
		markNode(graphicNode(id))
		for _, node := range graph.members[graphicNode(id)] {
			if nodeKind(node) == nodeClaim {
				addSeed(node, true)
			}
		}
	}
	for _, id := range seeds.Signals {
		markNode(signalNode(id))
		for _, node := range graph.members[signalNode(id)] {
			addSeed(node, true)
		}
	}
	for _, id := range seeds.Layout {
		markNode(layoutNode(id))
		for _, node := range graph.members[layoutNode(id)] {
			addSeed(node, false)
		}
	}
	for _, id := range seeds.Expressions {
		addSeed(exprNode(id), false)
		// A wording patch restates every entity the wording still quotes, so the
		// claims it renders are re-approved (presentation only: the facts did not
		// move).
		for _, node := range graph.identity[exprNode(id)] {
			if nodeKind(node) == nodeClaim {
				addSeed(node, false)
			}
		}
	}

	semanticSet := graph.downstream(semanticRoots...)
	presentationSet := graph.downstream(presentationRoots...)
	for node := range semanticSet {
		marked[node] = true
	}
	for node := range presentationSet {
		marked[node] = true
	}

	claimKinds := map[string]string{}
	affectedEvidence := map[string]bool{}
	affectedCalc := map[string]bool{}
	affectedRelations := map[string]bool{}
	affectedPath := map[string]bool{}
	affectedMedia := map[string]bool{}
	affectedExpr := map[string]bool{}
	affectedGraphics := map[string]bool{}
	affectedSignals := map[string]bool{}
	affectedLayout := map[string]bool{}
	for node := range marked {
		kind, id := splitNode(node)
		switch kind {
		case nodeClaim:
			if _, ok := after.ClaimByID(id); !ok {
				continue
			}
			claimKind := InvalidationPresentation
			if semanticSet[node] {
				claimKind = InvalidationSemantic
			}
			if existing, ok := claimKinds[id]; !ok || existing != InvalidationSemantic {
				claimKinds[id] = claimKind
			}
		case nodeEvidence:
			if _, ok := after.EvidenceByID(id); !ok {
				continue
			}
			affectedEvidence[id] = true
		case nodeCalc:
			if _, ok := after.CalculationByID(id); !ok {
				continue
			}
			affectedCalc[id] = true
		case nodeRelation:
			if _, ok := after.RelationByID(id); !ok {
				continue
			}
			affectedRelations[id] = true
		case nodeMedia:
			if _, ok := after.MediaByID(id); !ok {
				continue
			}
			affectedMedia[id] = true
		case nodePath:
			if !hasPathItem(after, id) {
				continue
			}
			affectedPath[id] = true
		case nodeExpr:
			if _, ok := after.ExpressionFor(id); !ok {
				continue
			}
			affectedExpr[id] = true
		case nodeGraphic:
			if _, ok := after.GraphicByID(id); !ok {
				continue
			}
			affectedGraphics[id] = true
		case nodeSignal:
			if !hasSignalItem(after, id) {
				continue
			}
			affectedSignals[id] = true
		case nodeLayout:
			if _, ok := layoutBlockByID(after, id); !ok {
				continue
			}
			affectedLayout[id] = true
		}
	}

	// An affected claim surfaces the evidence it is bound to, so the citation map
	// and the review reader both know which blocks may need re-citing.
	for claimID := range claimKinds {
		for _, node := range graph.identity[claimNode(claimID)] {
			if nodeKind(node) != nodeEvidence {
				continue
			}
			_, id := splitNode(node)
			if _, ok := after.EvidenceByID(id); ok {
				affectedEvidence[id] = true
			}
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
		if existing, ok := claimKinds[fingerprint.ClaimID]; !ok || existing != InvalidationSemantic {
			claimKinds[fingerprint.ClaimID] = kind
		}
	}

	// Required caveats of an affected claim sit beside it on the reading path, so
	// their fit has to be re-checked even though their own text did not move. The
	// pre-revision record is part of the union: dropping a caveat from
	// `requires[]` invalidates the qualification just as much as editing it, so a
	// deletion can never slip past the re-review gate.
	caveatSet := map[string]bool{}
	caveatQueue := sortedKeys(claimKinds)
	for len(caveatQueue) > 0 {
		claimID := caveatQueue[0]
		caveatQueue = caveatQueue[1:]
		for _, record := range []Record{before, after} {
			claim, ok := record.ClaimByID(claimID)
			if !ok {
				continue
			}
			for _, required := range claim.Requires {
				if _, affected := claimKinds[required]; affected || caveatSet[required] {
					continue
				}
				caveatSet[required] = true
				caveatQueue = append(caveatQueue, required)
			}
		}
	}
	for caveatID := range caveatSet {
		for _, node := range graph.identity[claimNode(caveatID)] {
			if nodeKind(node) == nodePath {
				_, id := splitNode(node)
				if hasPathItem(after, id) {
					affectedPath[id] = true
				}
			}
		}
	}

	semanticClaims := map[string]bool{}
	affectedClaimIDs := map[string]bool{}
	for claimID, kind := range claimKinds {
		affectedClaimIDs[claimID] = true
		if kind == InvalidationSemantic {
			semanticClaims[claimID] = true
		}
	}

	impact.AffectedClaims = sortedKeys(claimKinds)
	impact.AffectedEvidence = sortedKeys(affectedEvidence)
	impact.AffectedCalculations = sortedKeys(affectedCalc)
	impact.AffectedRelations = sortedKeys(affectedRelations)
	impact.AffectedPathItems = sortedKeys(affectedPath)
	impact.AffectedMedia = sortedKeys(affectedMedia)
	impact.AffectedGraphics = sortedKeys(affectedGraphics)
	impact.AffectedSignals = sortedKeys(affectedSignals)
	impact.AffectedLayout = sortedKeys(affectedLayout)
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
	impact.AffectedExpressions = affectedExpressions(after, affectedExpr, semanticClaims, affectedCalc, affectedRelations, affectedMedia, seeds)
	impact.AffectedCitations = affectedCitations(after, before, affectedEvidence, affectedClaimIDs, citations)

	for _, claim := range after.Claims {
		if affectedClaimIDs[claim.ID] || caveatSet[claim.ID] {
			continue
		}
		impact.UnaffectedClaims = append(impact.UnaffectedClaims, claim.ID)
	}
	impact.PreservedReviews = preservedReviews(before, after, affectedClaimIDs, caveatSet)
	return impact
}

// hasSignalItem reports whether id names a declared signal of the record.
func hasSignalItem(record Record, id string) bool {
	for _, signal := range record.Signals {
		if signal.ID == strings.TrimSpace(id) {
			return true
		}
	}
	return false
}

// hasPathItem reports whether id names a reading-path step of the record.
func hasPathItem(record Record, id string) bool {
	for _, item := range record.Path {
		if item.ID == id {
			return true
		}
	}
	return false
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

// Typed graph nodes. One entry of any record collection is named by a
// `kind:id` pair, so the impact preview and the per-claim fingerprint closure
// can follow one edge across every collection without ambiguity.
const (
	nodeClaim    = "claim"
	nodeCalc     = "calc"
	nodeEvidence = "evidence"
	nodeRelation = "relation"
	nodeMedia    = "media"
	nodePath     = "path"
	nodeExpr     = "expr"
	nodeGraphic  = "graphic"
	nodeSignal   = "signal"
	nodeLayout   = "layout"
)

func claimNode(id string) string    { return nodeClaim + ":" + strings.TrimSpace(id) }
func calcNode(id string) string     { return nodeCalc + ":" + strings.TrimSpace(id) }
func evidenceNode(id string) string { return nodeEvidence + ":" + strings.TrimSpace(id) }
func relationNode(id string) string { return nodeRelation + ":" + strings.TrimSpace(id) }
func mediaNode(id string) string    { return nodeMedia + ":" + strings.TrimSpace(id) }
func pathNode(id string) string     { return nodePath + ":" + strings.TrimSpace(id) }
func exprNode(id string) string     { return nodeExpr + ":" + strings.TrimSpace(id) }
func graphicNode(id string) string  { return nodeGraphic + ":" + strings.TrimSpace(id) }
func signalNode(id string) string   { return nodeSignal + ":" + strings.TrimSpace(id) }
func layoutNode(id string) string   { return nodeLayout + ":" + strings.TrimSpace(id) }

// splitNode splits a graph node back into its kind and record id. The id keeps
// any further colons, so `expr:claim:c1` yields ("expr", "claim:c1").
func splitNode(node string) (string, string) {
	kind, id, found := strings.Cut(node, ":")
	if !found {
		return kind, ""
	}
	return kind, id
}

func nodeKind(node string) string {
	kind, _ := splitNode(node)
	return kind
}

// depGraph is the record-internal dependency graph used by the impact preview
// and by the per-claim fingerprint closure.
//
// It keeps three deliberately different edge sets, because a record has two
// kinds of relationship that must not be conflated:
//
//   - identity: what one node's fingerprint closure contains. A claim's closure
//     includes its evidence, its required caveats, the calculation that produces
//     it and everything that calculation consumes, the relations and path steps
//     that present it, the figures bound to it, and the wording that renders it.
//   - impact: what a change to one entity invalidates, transitively. A claim
//     invalidates the calculations that consume it, their result claims, the
//     calculations built on those results, and the expressions that quote them.
//   - members: the entries a shared container groups. It is consulted only when
//     that container was the patched entry: editing one evidence block or moving
//     one figure re-reviews its members, but a claim never invalidates the other
//     claims that merely share a paragraph, a relation, or a reading-path step.
type depGraph struct {
	identity map[string][]string
	impact   map[string][]string
	members  map[string][]string
}

func newDepGraph() depGraph {
	return depGraph{
		identity: map[string][]string{},
		impact:   map[string][]string{},
		members:  map[string][]string{},
	}
}

// identify records that node's fingerprint closure includes dependency.
func (g *depGraph) identify(node, dependency string) {
	if node == "" || dependency == "" {
		return
	}
	g.identity[node] = appendUnique(g.identity[node], dependency)
}

// invalidate records that a change to entity invalidates dependent.
func (g *depGraph) invalidate(entity, dependent string) {
	if entity == "" || dependent == "" {
		return
	}
	g.impact[entity] = appendUnique(g.impact[entity], dependent)
}

// group records that container groups member, for the seed-time one-hop
// expansion only: a shared container re-reviews its members when it is patched.
func (g *depGraph) group(container, member string) {
	if container == "" || member == "" {
		return
	}
	g.members[container] = appendUnique(g.members[container], member)
}

// bind links one expression to an entity it renders. `own` marks the entity the
// expression's own id names: a wording edit then re-approves that claim, while a
// claim edit invalidates the expression that prints it.
func (g *depGraph) bind(expression, entity string, own bool) {
	g.identify(expression, entity)
	g.invalidate(entity, expression)
	if own {
		g.identify(entity, expression)
		g.invalidate(expression, entity)
	}
}

// closure walks one edge set from roots, including the roots themselves.
func (g *depGraph) closure(edges map[string][]string, roots []string) map[string]bool {
	seen := make(map[string]bool, len(roots))
	queue := make([]string, 0, len(roots))
	for _, root := range roots {
		root = strings.TrimSpace(root)
		if root == "" || seen[root] {
			continue
		}
		seen[root] = true
		queue = append(queue, root)
	}
	for len(queue) > 0 {
		node := queue[0]
		queue = queue[1:]
		for _, next := range edges[node] {
			if seen[next] {
				continue
			}
			seen[next] = true
			queue = append(queue, next)
		}
	}
	return seen
}

// downstream expands every entity a change at roots invalidates.
func (g *depGraph) downstream(roots ...string) map[string]bool {
	return g.closure(g.impact, roots)
}

// upstream expands every entry a node's fingerprint closure contains.
func (g *depGraph) upstream(roots ...string) map[string]bool {
	return g.closure(g.identity, roots)
}

func buildDepGraph(records ...Record) depGraph {
	g := newDepGraph()
	for _, record := range records {
		for _, claim := range record.Claims {
			claimID := claimNode(claim.ID)
			for _, evidenceID := range claim.Evidence {
				g.identify(claimID, evidenceNode(evidenceID))
				g.invalidate(evidenceNode(evidenceID), claimID)
				g.group(evidenceNode(evidenceID), claimID)
			}
			for _, required := range claim.Requires {
				g.identify(claimID, claimNode(required))
				// A caveat restates the claim it qualifies; editing the claim
				// never rewrites the caveat.
				g.invalidate(claimNode(required), claimID)
				g.group(claimNode(required), claimID)
			}
		}
		for _, calculation := range record.Calculations {
			calcID := calcNode(calculation.ID)
			resultClaim := claimNode(calculation.ClaimID)
			// A calculation produces its result claim: a formula, input, or
			// assumption change restates the result, while editing the result
			// never invalidates the operands it was derived from.
			g.identify(resultClaim, calcID)
			g.invalidate(calcID, resultClaim)
			g.invalidate(resultClaim, calcID)
			for _, input := range calculation.Inputs {
				kind, id := splitCalcRef(input.Ref)
				if kind == "" {
					continue
				}
				node := kind + ":" + id
				g.identify(calcID, node)
				g.invalidate(node, calcID)
				if kind == nodeEvidence {
					g.group(node, calcID)
				}
			}
		}
		for _, relation := range record.Relations {
			relationID := relationNode(relation.ID)
			for _, claimID := range append(append([]string(nil), relation.From...), relation.To...) {
				claimID := claimNode(claimID)
				g.identify(claimID, relationID)
				g.invalidate(claimID, relationID)
				g.group(relationID, claimID)
			}
		}
		for _, item := range record.Path {
			itemID := pathNode(item.ID)
			for _, claimID := range item.ClaimIDs {
				claimID := claimNode(claimID)
				g.identify(claimID, itemID)
				g.invalidate(claimID, itemID)
				g.group(itemID, claimID)
			}
			if item.RelationID != "" {
				g.invalidate(relationNode(item.RelationID), itemID)
				g.group(relationNode(item.RelationID), itemID)
			}
			if item.CalculationID != "" {
				g.invalidate(calcNode(item.CalculationID), itemID)
				g.group(calcNode(item.CalculationID), itemID)
			}
			if item.MediaID != "" {
				g.invalidate(mediaNode(item.MediaID), itemID)
				g.group(mediaNode(item.MediaID), itemID)
			}
			if item.TitleID != "" {
				g.invalidate(exprNode("title:"+item.TitleID), itemID)
			}
		}
		for _, media := range record.Media {
			mediaID := mediaNode(media.ID)
			target := strings.TrimSpace(media.Target)
			if target == "" {
				continue
			}
			// A figure's target is either a reading-path step or a claim; both
			// are bound so an editor sees the figure when either one moves.
			g.identify(claimNode(target), mediaID)
			g.invalidate(claimNode(target), mediaID)
			g.identify(pathNode(target), mediaID)
			g.group(mediaID, claimNode(target))
			g.invalidate(mediaID, pathNode(target))
		}
		for _, graphic := range record.Graphics {
			graphicID := graphicNode(graphic.ID)
			for _, claimID := range GraphicClaimRefs(graphic) {
				claimID := claimNode(claimID)
				g.identify(claimID, graphicID)
				g.invalidate(claimID, graphicID)
				g.group(graphicID, claimID)
			}
		}
		for _, signal := range record.Signals {
			signalID := signalNode(signal.ID)
			if graphic, ok := signalGraphicTarget(record, signal.Target); ok {
				// A signal is presented by the figure it drives: changing the figure
				// restates the interaction, and patching the interaction re-reviews
				// the figure it hangs on.
				g.identify(graphicNode(graphic.ID), signalID)
				g.invalidate(graphicNode(graphic.ID), signalID)
				g.group(signalID, graphicNode(graphic.ID))
			}
			if block, ok := layoutBlockByID(record, signal.Target); ok {
				g.identify(layoutNode(block.ID), signalID)
				g.invalidate(layoutNode(block.ID), signalID)
				g.group(signalID, layoutNode(block.ID))
			}
			for _, claimID := range signalBoundClaims(record, signal) {
				claimID := claimNode(claimID)
				g.identify(claimID, signalID)
				g.invalidate(claimID, signalID)
				g.group(signalID, claimID)
			}
		}
		for _, block := range record.Layout {
			layoutID := layoutNode(block.ID)
			for _, claimID := range LayoutClaimRefs(block) {
				claimID := claimNode(claimID)
				g.identify(claimID, layoutID)
				g.group(layoutID, claimID)
			}
		}
		for _, expression := range record.Expressions {
			expressionID := exprNode(expression.ID)
			ownKind, ownID, hasPrefix := strings.Cut(strings.TrimSpace(expression.ID), ":")
			if hasPrefix {
				if own := prefixedNode(ownKind, ownID); own != "" {
					g.bind(expressionID, own, true)
				}
			}
			for _, lang := range expression.DeclaredLangList() {
				entry := expression.Langs[lang]
				for _, match := range slotRE.FindAllStringSubmatch(entry.Text+"\n"+entry.Template, -1) {
					if len(match) != 3 {
						continue
					}
					node := slotNode(match[1], match[2])
					if node == "" {
						continue
					}
					g.bind(expressionID, node, false)
				}
			}
		}
	}
	return g
}

// splitCalcRef splits a calculation input ref into its node kind and id.
func splitCalcRef(ref string) (string, string) {
	kind, id, found := strings.Cut(strings.TrimSpace(ref), ":")
	if !found {
		return "", ""
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return "", ""
	}
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case nodeClaim:
		return nodeClaim, id
	case nodeCalc:
		return nodeCalc, id
	case nodeEvidence:
		return nodeEvidence, id
	}
	return "", ""
}

// prefixedNode maps an expression id prefix onto the graph node it renders.
func prefixedNode(prefix, id string) string {
	id = strings.TrimSpace(id)
	if id == "" {
		return ""
	}
	switch strings.ToLower(strings.TrimSpace(prefix)) {
	case nodeClaim:
		return claimNode(id)
	case nodeCalc:
		return calcNode(id)
	case nodeEvidence:
		return evidenceNode(id)
	case nodeRelation:
		return relationNode(id)
	case nodeMedia, "caption":
		return mediaNode(id)
	}
	return ""
}

// slotNode maps one `{{kind:id}}` render slot onto the graph node it quotes.
func slotNode(kind, ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case nodeClaim, "value":
		return claimNode(ref)
	case nodeCalc:
		return calcNode(ref)
	case nodeEvidence:
		return evidenceNode(ref)
	case nodeRelation:
		return relationNode(ref)
	case nodeMedia, "caption":
		return mediaNode(ref)
	case "title":
		return exprNode("title:" + ref)
	}
	return ""
}

// affectedExpressions reports the wording that must be re-rendered. A change to
// a fact, calculation, relation, or figure moves every declared language of the
// wording that quotes it; a wording-only patch reports exactly the languages the
// patch touched, never the untouched ones.
func affectedExpressions(record Record, marked map[string]bool, semanticClaims, calculations, relations, media map[string]bool, seeds PatchSeeds) []AffectedExpression {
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
			if semanticClaims[rest] || calculations[rest] || relations[rest] || media[rest] {
				entityAffected = true
			}
		}
		for _, entry := range expression.Langs {
			for _, match := range slotRE.FindAllStringSubmatch(entry.Text+entry.Template, -1) {
				if len(match) != 3 {
					continue
				}
				ref := strings.TrimSpace(match[2])
				if semanticClaims[ref] || calculations[ref] || relations[ref] || media[ref] {
					entityAffected = true
				}
				if calculation, ok := record.CalculationByID(ref); ok && semanticClaims[calculation.ClaimID] {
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
		switch {
		case entityAffected && len(patchedLangs) > 0:
			reason = "wording_and_entity"
		case entityAffected:
			reason = "entity_changed"
		case len(patchedLangs) == 0:
			reason = "presentation_change"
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
