package review

import (
	"fmt"
	"math/big"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"deepread/internal/bundle"
	"deepread/internal/markdown"
)

// Input is the live chapter a record is validated against.
type Input struct {
	DocBytes   []byte
	Manifest   bundle.Manifest
	Blocks     []bundle.Block
	ChapterDir string
}

// ValidateOptions configures one validation run.
type ValidateOptions struct {
	Input Input
	// Lang is the delivery target language. When it is declared by the record,
	// every expression must carry that language explicitly; the compiler never
	// falls back to English inside a formal Chinese delivery.
	Lang string
	// Assets overrides the discovered image inventory (tests and non-disk
	// callers may supply it explicitly).
	Assets []Asset
	// RequireApproved promotes a missing, unapproved, semantically stale, or
	// wording-stale review into a blocking rejection. Formal export and
	// `deepread verify` set it for a reviewed chapter; `review status` does not.
	RequireApproved bool
	// PresentationSurface is the optional chapter design surface (art direction
	// and presentation settings). It only ever enters the presentation digest.
	PresentationSurface string
}

// Report is the deterministic result of one validation run.
type Report struct {
	SchemaVersion int      `json:"schemaVersion"`
	ChapterID     string   `json:"chapterId,omitempty"`
	Langs         []string `json:"langs,omitempty"`
	Status        string   `json:"status"`
	Verdict       string   `json:"verdict,omitempty"`
	Approved      bool     `json:"approved"`

	SemanticDigest             string `json:"semanticDigest"`
	PresentationDigest         string `json:"presentationDigest"`
	ReviewedSemanticDigest     string `json:"reviewedSemanticDigest,omitempty"`
	ReviewedPresentationDigest string `json:"reviewedPresentationDigest,omitempty"`

	Evidence     int `json:"evidence"`
	Claims       int `json:"claims"`
	Requires     int `json:"requires"`
	Path         int `json:"path"`
	Relations    int `json:"relations"`
	Graphics     int `json:"graphics"`
	Calculations int `json:"calculations"`
	Media        int `json:"media"`
	Expressions  int `json:"expressions"`

	VisualReviews      int    `json:"visualReviews"`
	VisualReviewStatus string `json:"visualReviewStatus,omitempty"`

	// RequiresClaimIDs lists the qualified claims whose caveat must stay visible.
	RequiresClaimIDs []string `json:"requiresClaimIds,omitempty"`
	// Computed carries every recomputed derived value with its formula.
	Computed []Computed `json:"computed,omitempty"`
	// PrimaryMedia lists the primary-evidence images the default path must show.
	PrimaryMedia []string `json:"primaryMedia,omitempty"`
	// Unaccounted lists discovered chapter images with no media[] entry.
	Unaccounted []string `json:"unaccounted,omitempty"`
	Assets      []Asset  `json:"assets,omitempty"`
	Warnings    []string `json:"warnings,omitempty"`
	// PreservedClaims are the claims whose per-claim fingerprint still matches
	// the last published generation, so they did not need re-review.
	PreservedClaims []string `json:"preservedClaims,omitempty"`
	// DriftedClaims are preserved claims whose content moved after that
	// generation, so the preserved fingerprint no longer covers them.
	DriftedClaims []string `json:"driftedClaims,omitempty"`
}

var yearRE = regexp.MustCompile(`\b(1[0-9]{3}|2[0-9]{3})\b`)

// Validate checks one reviewed reading record against the live chapter and
// recomputes every derived value.
func Validate(record Record, opts ValidateOptions) (*Report, error) {
	findings := &collector{}
	report := &Report{
		SchemaVersion: record.SchemaVersion,
		ChapterID:     record.ChapterID,
		Langs:         record.DeclaredLangs(),
		Evidence:      len(record.Evidence),
		Claims:        len(record.Claims),
		Path:          len(record.Path),
		Relations:     len(record.Relations),
		Calculations:  len(record.Calculations),
		Media:         len(record.Media),
		Graphics:      len(record.Graphics),
		Expressions:   len(record.Expressions),
		VisualReviews: len(record.VisualReviews),
	}
	if record.SchemaVersion != 0 && record.SchemaVersion != SchemaVersion {
		findings.add("INVALID_REVIEW_SCHEMA", "schemaVersion",
			fmt.Sprintf("schemaVersion %d is not supported (expected %d)", record.SchemaVersion, SchemaVersion),
			"Migrate the record to the current schema version.")
		return report, findings.err()
	}
	if len(record.Claims) == 0 {
		findings.add("EMPTY_REVIEW_RECORD", "claims",
			"a reviewed record must contain at least one claim",
			"Add the claims the chapter makes, each bound to live evidence.")
	}

	blocks := inputBlocks(opts.Input)
	docText := markdown.StripNotes(string(opts.Input.DocBytes))

	checkUniqueIDs(record, findings)
	checkGeneration(record, findings, report)
	checkEvidence(record, blocks, docText, findings)
	checkClaims(record, blocks, findings)
	checkRelations(record, findings)
	computed, calcErr := ComputeAll(record)
	if calcErr != nil {
		findings.items = append(findings.items, asReviewErrors(calcErr)...)
	}
	report.Computed = computed
	checkCalculationClaims(record, findings)
	checkPath(record, findings)
	checkExpressions(record, opts.Input.Blocks, computed, findings)
	checkExpressionLanguages(record, strings.TrimSpace(opts.Lang), findings)
	checkExpressionValues(record, computed, findings)
	checkVisualReviews(record, findings)
	checkLayout(record, findings)

	assets := opts.Assets
	if assets == nil {
		discovered, err := InventoryAssets(opts.Input.ChapterDir, opts.Input.DocBytes)
		if err != nil {
			findings.add("MEDIA_INVENTORY_FAILED", "media", err.Error(),
				"Repair the chapter's asset directory so the original images can be inventoried.")
		}
		assets = discovered
	}
	report.Assets = assets
	checkMedia(record, assets, findings, report)
	checkGraphics(record, strings.TrimSpace(opts.Lang), findings)
	checkSignals(record, findings)

	digests := ComputeDigestsWithSurface(record, opts.PresentationSurface)
	report.SemanticDigest = digests.Semantic
	report.PresentationDigest = digests.Presentation
	report.Status, report.Verdict, report.Approved = freshness(record, digests)
	report.VisualReviewStatus = visualReviewStatus(record, digests)
	report.ReviewedSemanticDigest, report.ReviewedPresentationDigest = reviewedDigests(record)
	if report.Status == StatusStalePresentation {
		report.Warnings = append(report.Warnings,
			"presentation-only drift: wording or reading-path order changed since the review, the semantics still match")
	}
	for _, claim := range record.Claims {
		if len(claim.Requires) > 0 {
			report.RequiresClaimIDs = append(report.RequiresClaimIDs, claim.ID)
		}
		report.Requires += len(claim.Requires)
	}
	for _, media := range record.Media {
		if media.Role == MediaPrimaryEvidence && media.Disposition == DispositionKeepOnPath {
			report.PrimaryMedia = append(report.PrimaryMedia, media.ID)
		}
	}
	if opts.RequireApproved {
		switch report.Status {
		case StatusFresh:
		case StatusStalePresentation:
			// Wording-only drift is a distinct, editor-readable state, but a formal
			// delivery may never publish wording a reviewer has not re-approved:
			// a hand-edited figure could otherwise ship while the reviewed fact
			// still reads differently.
			findings.add("STALE_PRESENTATION_REVIEW", "reviews",
				"the reviewed record changed wording or reading-path order after approval (stale_presentation), so a formal delivery may not publish it",
				"Re-approve the record after reviewing the wording change; `deepread review status` still reports the distinct stale_presentation state.",
				report.Status)
		default:
			findings.add("STALE_REVIEW_RECORD", "reviews",
				fmt.Sprintf("the reviewed record is %s, so a formal delivery may not publish it", report.Status),
				"Re-review the chapter and record a fresh approved verdict, or mark the chapter standard.",
				report.Status)
		}
	}
	return report, findings.err()
}

// checkVisualReviews enforces the bounded presentation-only loop: at most three
// rounds, each numbered once in order, with a recognised verdict.
func checkVisualReviews(record Record, findings *collector) {
	if len(record.VisualReviews) == 0 {
		return
	}
	if len(record.VisualReviews) > MaxVisualReviewRounds {
		findings.add("VISUAL_REVIEW_ROUNDS_EXCEEDED", "visualReviews",
			fmt.Sprintf("%d visual review rounds exceed the %d-round cap", len(record.VisualReviews), MaxVisualReviewRounds),
			"Keep only the decision-changing rounds; three rounds is the cap for one chapter look.")
	}
	previous := 0
	for _, visual := range record.VisualReviews {
		path := fmt.Sprintf("visualReviews/%d", visual.Round)
		if visual.Round < 1 || visual.Round > MaxVisualReviewRounds {
			findings.add("VISUAL_REVIEW_ROUND_INVALID", path,
				fmt.Sprintf("visual review round %d is outside 1..%d", visual.Round, MaxVisualReviewRounds),
				"Number visual review rounds 1, 2, 3 in order.")
		}
		if visual.Round <= previous {
			findings.add("VISUAL_REVIEW_ROUND_INVALID", path,
				"visual review rounds must be strictly increasing",
				"Record each round once, in the order it happened.")
		}
		previous = visual.Round
		switch visual.Verdict {
		case VerdictApproved, VerdictNeedsRevision, VerdictRejected:
		default:
			findings.add("VISUAL_REVIEW_VERDICT_INVALID", path,
				fmt.Sprintf("visual review verdict %q is not approved, needs_revision, or rejected", visual.Verdict),
				"Use one of approved, needs_revision, or rejected.")
		}
	}
}

// visualReviewStatus reports the latest presentation-only verdict against the
// current presentation digest.
func visualReviewStatus(record Record, digests Digests) string {
	if len(record.VisualReviews) == 0 {
		return ""
	}
	last := record.VisualReviews[len(record.VisualReviews)-1]
	if last.Verdict != VerdictApproved {
		return last.Verdict
	}
	if recorded := strings.TrimSpace(last.PresentationDigest); recorded != "" && recorded != digests.Presentation {
		return StatusStalePresentation
	}
	return VerdictApproved
}

func reviewedDigests(record Record) (string, string) {
	if len(record.Reviews) == 0 {
		return "", ""
	}
	last := record.Reviews[len(record.Reviews)-1]
	return strings.TrimSpace(last.SemanticDigest), strings.TrimSpace(last.PresentationDigest)
}

// freshness classifies the record against its most recent reviewer verdict.
func freshness(record Record, digests Digests) (status, verdict string, approved bool) {
	if len(record.Reviews) == 0 {
		return StatusUnreviewed, "", false
	}
	last := record.Reviews[len(record.Reviews)-1]
	verdict = strings.TrimSpace(last.Verdict)
	if verdict != VerdictApproved {
		return StatusNotApproved, verdict, false
	}
	recordedSemantic := strings.TrimSpace(last.SemanticDigest)
	if recordedSemantic == "" || recordedSemantic != digests.Semantic {
		return StatusStaleSemantic, verdict, false
	}
	if recorded := strings.TrimSpace(last.PresentationDigest); recorded != digests.Presentation {
		return StatusStalePresentation, verdict, true
	}
	return StatusFresh, verdict, true
}

func inputBlocks(input Input) map[string]bundle.Block {
	blocks := input.Blocks
	if blocks == nil && len(input.DocBytes) > 0 {
		blocks = bundle.ExtractBlocks(input.DocBytes, input.Manifest)
	}
	out := make(map[string]bundle.Block, len(blocks))
	for _, block := range blocks {
		out[block.ID] = block
	}
	return out
}

func checkUniqueIDs(record Record, findings *collector) {
	seen := map[string]string{}
	register := func(kind, id string) {
		id = strings.TrimSpace(id)
		if id == "" {
			findings.add("INVALID_REVIEW_RECORD", kind,
				fmt.Sprintf("%s entry has an empty id", kind),
				"Give every record entry a stable id so claims and citations can reference it.")
			return
		}
		if previous, duplicate := seen[id]; duplicate {
			findings.add("DUPLICATE_REVIEW_ID", kind+"/"+id,
				fmt.Sprintf("id %q is used by both %s and %s", id, previous, kind),
				"Ids are global across evidence, claims, path items, relations, calculations, and media.")
			return
		}
		seen[id] = kind
	}
	for _, item := range record.Evidence {
		register("evidence", item.ID)
	}
	for _, claim := range record.Claims {
		register("claims", claim.ID)
	}
	for _, item := range record.Path {
		register("path", item.ID)
	}
	for _, relation := range record.Relations {
		register("relations", relation.ID)
	}
	for _, calculation := range record.Calculations {
		register("calculations", calculation.ID)
	}
	for _, media := range record.Media {
		register("media", media.ID)
	}
	for _, graphic := range record.Graphics {
		register("graphics", graphic.ID)
	}
}

// checkGeneration verifies the additive generation metadata: applied message ids
// must be unique and every preserved per-claim fingerprint must still describe
// the claim it was preserved for.
func checkGeneration(record Record, findings *collector, report *Report) {
	generation := record.Generation
	if generation == nil {
		return
	}
	if generation.SchemaVersion != 0 && generation.SchemaVersion != GenerationSchemaVersion {
		findings.add("INVALID_GENERATION_SCHEMA", "generation/schemaVersion",
			fmt.Sprintf("generation schemaVersion %d is not supported (expected %d)", generation.SchemaVersion, GenerationSchemaVersion),
			"Recompile the generation with the current deepread binary.")
	}
	seen := map[string]bool{}
	for _, applied := range generation.AppliedMessages {
		msgID := strings.TrimSpace(applied.MsgID)
		switch {
		case msgID == "":
			findings.add("INVALID_GENERATION_MESSAGE", "generation/appliedMessages",
				"an applied message entry has an empty msgId",
				"Every idempotency entry must name the external message id it applied.")
		case seen[msgID]:
			findings.add("DUPLICATE_GENERATION_MESSAGE", "generation/appliedMessages/"+msgID,
				fmt.Sprintf("message id %q is recorded more than once", msgID),
				"Keep one idempotency entry per applied message id.")
		}
		seen[msgID] = true
		if strings.TrimSpace(applied.PayloadSHA256) == "" {
			findings.add("INVALID_GENERATION_MESSAGE", "generation/appliedMessages/"+msgID,
				fmt.Sprintf("message id %q has no payload digest", msgID),
				"Record the canonical patch digest so a conflicting replay can be rejected.")
		}
	}
	if len(generation.PreservedReviews) == 0 {
		return
	}
	current := fingerprintMap(ClaimFingerprints(record))
	preservedSeen := map[string]bool{}
	for _, preserved := range generation.PreservedReviews {
		claimID := strings.TrimSpace(preserved.ClaimID)
		claim, ok := record.ClaimByID(claimID)
		if !ok {
			findings.add("PRESERVED_CLAIM_UNKNOWN", "generation/preservedReviews/"+claimID,
				fmt.Sprintf("preserved review names unknown claim %q", claimID),
				"Drop the stale preserved fingerprint or restore the claim.")
			continue
		}
		if preservedSeen[claim.ID] {
			findings.add("DUPLICATE_PRESERVED_REVIEW", "generation/preservedReviews/"+claim.ID,
				fmt.Sprintf("claim %q has more than one preserved review fingerprint", claim.ID),
				"Keep one fingerprint per claim.")
			continue
		}
		preservedSeen[claim.ID] = true
		fingerprint, ok := current[claim.ID]
		if ok && fingerprint.SemanticDigest == strings.TrimSpace(preserved.SemanticDigest) &&
			fingerprint.PresentationDigest == strings.TrimSpace(preserved.PresentationDigest) {
			report.PreservedClaims = append(report.PreservedClaims, claim.ID)
			continue
		}
		report.DriftedClaims = append(report.DriftedClaims, claim.ID)
	}
	sort.Strings(report.PreservedClaims)
	sort.Strings(report.DriftedClaims)
}

func checkEvidence(record Record, blocks map[string]bundle.Block, docText string, findings *collector) {
	docLen := len(docText)
	normalizedDoc := bundle.NormalizeBlockText(docText)
	for _, evidence := range record.Evidence {
		path := "evidence/" + evidence.ID
		switch {
		case evidence.BlockID != "" && evidence.AssetPath != "":
			findings.add("EVIDENCE_DUAL_BINDING", path,
				"evidence binds both a prose block and an image asset",
				"Split it into one prose evidence entry and one image evidence entry.")
		case evidence.BlockID == "" && evidence.AssetPath == "":
			findings.add("EVIDENCE_UNBOUND", path,
				"evidence binds neither a block nor an asset",
				"Set blockId for prose evidence or assetPath for an original image.")
		}
		if evidence.BlockID != "" {
			block, ok := blocks[strings.TrimSpace(evidence.BlockID)]
			if !ok {
				// A missing block id is either an edited paragraph (the reviewed
				// text no longer exists anywhere) or a shifted duplicate. They
				// are different failures and both pinpoint the exact evidence.
				if _, sameText := blockBySourceHash(blocks, evidence.SourceHash); !sameText {
					findings.add("EVIDENCE_SOURCE_MISMATCH", path+"/blockId",
						fmt.Sprintf("block %q no longer exists and the reviewed sourceHash %s matches no live paragraph: the prose was edited after review", evidence.BlockID, evidence.SourceHash),
						"Re-read the paragraph and re-review the claim; a changed source cannot keep an old approval.")
				} else {
					findings.add("EVIDENCE_BLOCK_NOT_FOUND", path+"/blockId",
						fmt.Sprintf("block %q does not exist in the current document", evidence.BlockID),
						"Run `deepread blocks` and re-bind the evidence to a live block id.")
				}
				continue
			}
			if strings.TrimSpace(evidence.SourceHash) == "" {
				findings.add("EVIDENCE_HASH_MISSING", path+"/sourceHash",
					fmt.Sprintf("evidence for block %q carries no sourceHash", evidence.BlockID),
					"Copy the block's sourceHash so a prose edit can never silently change what was reviewed.")
			} else if !strings.EqualFold(strings.TrimSpace(evidence.SourceHash), block.SourceHash) {
				findings.add("EVIDENCE_SOURCE_MISMATCH", path+"/sourceHash",
					fmt.Sprintf("evidence %q records sourceHash %s but block %q now hashes to %s", evidence.ID, evidence.SourceHash, block.ID, block.SourceHash),
					"Re-read the paragraph and re-review the claim; a changed source cannot keep an old approval.")
			}
			if evidence.ByteRange != nil {
				start, end := evidence.ByteRange.Start, evidence.ByteRange.End
				if start < 0 || end <= start || end > docLen {
					findings.add("EVIDENCE_RANGE_INVALID", path+"/byteRange",
						fmt.Sprintf("byte range %d..%d is outside the note-stripped document (0..%d)", start, end, docLen),
						"Give the range as start < end inside the note-stripped document.")
				}
			}
			if evidence.ByteRange != nil {
				start, end := evidence.ByteRange.Start, evidence.ByteRange.End
				if start >= 0 && end > start && end <= docLen {
					slice := bundle.NormalizeBlockText(docText[start:end])
					excerpt := bundle.NormalizeBlockText(evidence.Excerpt)
					if excerpt != "" && !strings.Contains(slice, excerpt) && !strings.Contains(excerpt, slice) {
						findings.add("EVIDENCE_RANGE_MISMATCH", path+"/byteRange",
							fmt.Sprintf("byte range %d..%d does not contain the reviewed excerpt", start, end),
							"Recompute the UTF-8 byte offsets in the note-stripped document for the exact excerpt you reviewed.")
					}
				}
			}
			if excerpt := strings.TrimSpace(evidence.Excerpt); excerpt != "" {
				normalized := bundle.NormalizeBlockText(excerpt)
				normalizedBlock := bundle.NormalizeBlockText(block.Text)
				if !strings.Contains(normalizedBlock, normalized) {
					findings.add("EVIDENCE_EXCERPT_MISMATCH", path+"/excerpt",
						fmt.Sprintf("excerpt %q is not part of block %q", excerpt, block.ID),
						"The excerpt and the block id now describe different prose; re-bind the evidence.")
				}
				if digest := strings.TrimSpace(evidence.ExcerptHash); digest != "" && !strings.EqualFold(digest, bundle.BlockSourceHash(normalized)) {
					findings.add("EVIDENCE_EXCERPT_MISMATCH", path+"/excerptHash",
						fmt.Sprintf("excerpt digest %s does not match the excerpt in evidence %q", digest, evidence.ID),
						"Recompute the excerpt digest from the exact excerpt text.")
				}
				if evidence.Occurrence > 0 && normalized != "" {
					if count := strings.Count(normalizedDoc, normalized); count < evidence.Occurrence {
						findings.add("EVIDENCE_OCCURRENCE_MISMATCH", path+"/occurrence",
							fmt.Sprintf("occurrence %d was requested but the excerpt appears %d time(s)", evidence.Occurrence, count),
							"Set occurrence to the 1-based position of the paragraph you actually reviewed.")
					}
				}
			}
		}
		if evidence.AssetPath != "" {
			if _, ok := normalizeAssetPath(evidence.AssetPath); !ok {
				findings.add("MEDIA_UNKNOWN_PATH", path+"/assetPath",
					fmt.Sprintf("asset path %q is not a local chapter image", evidence.AssetPath),
					"Use a chapter-relative raster path such as assets/figure-1.png.")
			}
			if strings.TrimSpace(evidence.AssetSHA256) == "" {
				findings.add("MEDIA_DIGEST_MISSING", path+"/assetSha256",
					fmt.Sprintf("image evidence %q carries no assetSha256", evidence.ID),
					"Record the SHA-256 of the exact image bytes the claim was reviewed against.")
			}
		}
	}
}

func blockBySourceHash(blocks map[string]bundle.Block, sourceHash string) (bundle.Block, bool) {
	sourceHash = strings.TrimSpace(sourceHash)
	if sourceHash == "" {
		return bundle.Block{}, false
	}
	for _, block := range blocks {
		if strings.EqualFold(block.SourceHash, sourceHash) {
			return block, true
		}
	}
	return bundle.Block{}, false
}

func checkClaims(record Record, blocks map[string]bundle.Block, findings *collector) {
	for _, claim := range record.Claims {
		path := "claims/" + claim.ID
		switch claim.Kind {
		case KindReported, KindQuote, KindAttributed, KindInferred, KindComputed:
		default:
			findings.add("CLAIM_UNKNOWN_KIND", path+"/kind",
				fmt.Sprintf("claim kind %q is not one of reported, quote, attributed, inferred, computed", claim.Kind),
				"Classify the claim by how the source supports it.")
		}
		if len(claim.Evidence) == 0 {
			findings.add("CLAIM_EVIDENCE_MISSING", path+"/evidence",
				"a claim with no evidence is an assertion, not a reviewed fact",
				"Bind at least one evidence id to the block or figure that supports the claim.")
		}
		for _, id := range claim.Evidence {
			if _, ok := record.EvidenceByID(id); !ok {
				findings.add("CLAIM_EVIDENCE_UNKNOWN", path+"/evidence",
					fmt.Sprintf("claim references unknown evidence %q", id),
					"Reference an evidence entry that exists in this record.")
			}
		}
		for _, id := range claim.Requires {
			if id == claim.ID {
				findings.add("REQUIRES_SELF_REFERENCE", path+"/requires",
					"a claim cannot require itself",
					"Point requires at the caveat claim that qualifies it.")
				continue
			}
			if _, ok := record.ClaimByID(id); !ok {
				findings.add("REQUIRES_UNKNOWN", path+"/requires",
					fmt.Sprintf("claim requires unknown qualification %q", id),
					"Add the qualification as its own claim, bound to its own evidence.")
			}
		}
		checkTemporal(record, claim, blocks, findings)
	}
}

// checkTemporal binds a year to the evidence that actually prints it. Swapping
// two real year blocks therefore fails immediately and names the conflict.
func checkTemporal(record Record, claim Claim, blocks map[string]bundle.Block, findings *collector) {
	path := "claims/" + claim.ID + "/meaning"
	years := []struct {
		field string
		value string
	}{
		{"eventYear", claim.Meaning.EventYear},
		{"publishedYear", claim.Meaning.PublishedYear},
		{"targetYear", claim.Meaning.TargetYear},
	}
	evidenceTexts := map[string]string{}
	for _, id := range claim.Evidence {
		evidence, ok := record.EvidenceByID(id)
		if !ok {
			continue
		}
		text := evidence.Excerpt
		if strings.TrimSpace(text) == "" {
			if block, ok := blocks[evidence.BlockID]; ok {
				text = block.Text
			}
		}
		evidenceTexts[id] = text
	}
	for _, item := range years {
		value := strings.TrimSpace(item.value)
		if value == "" {
			continue
		}
		if _, err := strconv.Atoi(value); err != nil || len(value) != 4 {
			findings.add("TEMPORAL_YEAR_INVALID", path+"/"+item.field,
				fmt.Sprintf("%s %q is not a four-digit year", item.field, value),
				"Bind an explicit printed year; an inferred year may never be rendered as a printed one.")
			continue
		}
		matched := false
		var found []string
		for _, id := range claim.Evidence {
			text := evidenceTexts[id]
			if !strings.Contains(text, value) {
				if matches := yearRE.FindAllString(text, -1); len(matches) > 0 {
					found = append(found, fmt.Sprintf("%s prints %s", id, strings.Join(matches, "/")))
				}
				continue
			}
			if item.field == "eventYear" && strings.TrimSpace(claim.Meaning.Event) != "" {
				if !containsEventTokens(text, claim.Meaning.Event) {
					found = append(found, fmt.Sprintf("%s prints %s but not the event %q", id, value, claim.Meaning.Event))
					continue
				}
			}
			matched = true
			break
		}
		if matched {
			continue
		}
		details := found
		if len(details) == 0 {
			details = []string{fmt.Sprintf("no bound evidence prints %s", value)}
		}
		findings.add("TEMPORAL_EVIDENCE_CONFLICT", path+"/"+item.field,
			fmt.Sprintf("claim %q binds %s=%s to evidence that does not print that year with its event", claim.ID, item.field, value),
			"Re-bind the year to the block that prints it: a founding year, a publication year, and a target year are different facts.",
			details...)
	}
}

func containsEventTokens(text, event string) bool {
	lower := strings.ToLower(text)
	for _, token := range strings.Fields(strings.ToLower(event)) {
		if len([]rune(token)) < 2 {
			continue
		}
		if !strings.Contains(lower, token) {
			return false
		}
	}
	return true
}

func checkRelations(record Record, findings *collector) {
	for _, relation := range record.Relations {
		path := "relations/" + relation.ID
		switch relation.Kind {
		case RelationQualification, RelationCausal, RelationTemporal, RelationComparison:
		default:
			findings.add("RELATION_UNKNOWN_KIND", path+"/kind",
				fmt.Sprintf("relation kind %q is not one of qualification, causal, temporal, comparison", relation.Kind),
				"Name the reader question the relation answers.")
		}
		endpoints := append(append([]string{}, relation.From...), relation.To...)
		for _, id := range endpoints {
			if _, ok := record.ClaimByID(id); !ok {
				findings.add("RELATION_ENDPOINT_UNKNOWN", path,
					fmt.Sprintf("relation endpoint %q is not a claim in this record", id),
					"Bind relations to existing claims; a relation may never invent a fact.")
			}
		}
		if relation.Kind != RelationComparison {
			continue
		}
		mismatches := comparabilityMismatches(record, relation)
		if len(mismatches) == 0 {
			continue
		}
		findings.add("INCOMPARABLE_AXIS", path+"/axis",
			fmt.Sprintf("relation %q asks for a shared axis across incompatible dimensions", relation.ID),
			"Use small multiples, a row-wise explanation, or a table that keeps geography, period, and definition explicit.",
			mismatches...)
	}
}

// comparabilityMismatches lists every dimension on which a shared axis would be
// a false comparison (`c13`/`c80`).
func comparabilityMismatches(record Record, relation Relation) []string {
	type endpoint struct {
		id          string
		unit        string
		geoLevel    string
		period      string
		definition  string
		denominator string
	}
	var endpoints []endpoint
	for _, id := range append(append([]string{}, relation.From...), relation.To...) {
		claim, ok := record.ClaimByID(id)
		if !ok {
			continue
		}
		endpoints = append(endpoints, endpoint{
			id:          claim.ID,
			unit:        claim.Meaning.Unit,
			geoLevel:    firstNonEmpty(claim.Meaning.GeographyLevel, claim.Meaning.Geography),
			period:      claim.Meaning.Period,
			definition:  claim.Meaning.Definition,
			denominator: claim.Meaning.Denominator,
		})
	}
	var out []string
	if axis := relation.Axis; axis != nil {
		for _, item := range endpoints {
			checks := []struct {
				dimension string
				axis      string
				value     string
			}{
				{"unit", axis.Unit, item.unit},
				{"geographyLevel", axis.GeographyLevel, item.geoLevel},
				{"period", axis.Period, item.period},
				{"definition", axis.Definition, item.definition},
				{"denominator", axis.Denominator, item.denominator},
			}
			for _, check := range checks {
				if strings.TrimSpace(check.axis) == "" || strings.TrimSpace(check.value) == "" {
					continue
				}
				if dimensionsMatch(check.dimension, check.axis, check.value) {
					continue
				}
				out = append(out, fmt.Sprintf("%s: axis declares %q but claim %s is %q", check.dimension, check.axis, item.id, check.value))
			}
		}
	}
	for i := 0; i < len(endpoints); i++ {
		for j := i + 1; j < len(endpoints); j++ {
			left, right := endpoints[i], endpoints[j]
			checks := []struct {
				dimension string
				a, b      string
			}{
				{"unit", left.unit, right.unit},
				{"geographyLevel", left.geoLevel, right.geoLevel},
				{"period", left.period, right.period},
				{"definition", left.definition, right.definition},
				{"denominator", left.denominator, right.denominator},
			}
			for _, check := range checks {
				if strings.TrimSpace(check.a) == "" || strings.TrimSpace(check.b) == "" {
					continue
				}
				if dimensionsMatch(check.dimension, check.a, check.b) {
					continue
				}
				out = append(out, fmt.Sprintf("%s: %s=%q vs %s=%q", check.dimension, left.id, check.a, right.id, check.b))
			}
		}
	}
	sort.Strings(out)
	return out
}

func dimensionsMatch(dimension, a, b string) bool {
	if dimension == "unit" {
		return unitClass(a) == unitClass(b)
	}
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}

func checkCalculationClaims(record Record, findings *collector) {
	calculationClaims := map[string]string{}
	for _, calculation := range record.Calculations {
		path := "calculations/" + calculation.ID
		claim, ok := record.ClaimByID(calculation.ClaimID)
		if !ok {
			findings.add("CALC_CLAIM_UNKNOWN", path+"/claimId",
				fmt.Sprintf("calculation %q names unknown claim %q", calculation.ID, calculation.ClaimID),
				"Bind the derived value to the claim it produces.")
			continue
		}
		if claim.Kind == KindReported {
			findings.add("COMPUTED_MARKED_REPORTED", path+"/claimId",
				fmt.Sprintf("derived claim %q is marked kind \"reported\"", claim.ID),
				"A computed value must be kind \"computed\" so the reader sees it is assumption-based.")
		}
		if claim.Kind != KindComputed {
			findings.add("COMPUTED_CLAIM_KIND_MISMATCH", path+"/claimId",
				fmt.Sprintf("claim %q has a calculation but is marked %q", claim.ID, claim.Kind),
				"Set kind to \"computed\" for a derived value.")
		}
		calculationClaims[claim.ID] = calculation.ID
	}
	for _, claim := range record.Claims {
		if claim.Kind != KindComputed {
			continue
		}
		if _, ok := calculationClaims[claim.ID]; !ok {
			findings.add("CLAIM_CALCULATION_MISSING", "claims/"+claim.ID,
				fmt.Sprintf("claim %q is computed but has no calculation record", claim.ID),
				"Add a whitelisted calculation so the value is recomputed rather than transcribed.")
		}
	}
}

func checkPath(record Record, findings *collector) {
	claimOnPath := map[string]bool{}
	itemByID := map[string]PathItem{}
	for index, item := range record.Path {
		path := fmt.Sprintf("path/%d", index)
		itemByID[item.ID] = item
		switch item.Kind {
		case PathClaim, PathRelation, PathComparison, PathTimeline, PathCalculation, PathMedia, PathGroup:
		default:
			findings.add("PATH_UNKNOWN_KIND", path+"/kind",
				fmt.Sprintf("path kind %q is not a supported reading step", item.Kind),
				"Use claim, relation, comparison, timeline, calculation, media, or group.")
		}
		switch item.Visibility {
		case "", VisibilityDefault, VisibilityCollapsed, VisibilityHover:
		default:
			findings.add("PATH_UNKNOWN_VISIBILITY", path+"/visibility",
				fmt.Sprintf("visibility %q is unknown", item.Visibility),
				"Use default, collapsed, or hover.")
		}
		for _, id := range item.ClaimIDs {
			if _, ok := record.ClaimByID(id); !ok {
				findings.add("PATH_UNKNOWN_CLAIM", path+"/claimIds",
					fmt.Sprintf("path step references unknown claim %q", id),
					"Point the reading path at claims that exist in this record.")
				continue
			}
			claimOnPath[id] = true
		}
		if item.RelationID != "" {
			if _, ok := record.RelationByID(item.RelationID); !ok {
				findings.add("PATH_UNKNOWN_RELATION", path+"/relationId",
					fmt.Sprintf("path step references unknown relation %q", item.RelationID),
					"Define the relation before placing it on the reading path.")
			}
		}
		if item.CalculationID != "" {
			if _, ok := record.CalculationByID(item.CalculationID); !ok {
				findings.add("PATH_UNKNOWN_CALC", path+"/calculationId",
					fmt.Sprintf("path step references unknown calculation %q", item.CalculationID),
					"Define the calculation before placing it on the reading path.")
			}
		}
		if item.MediaID != "" {
			if _, ok := record.MediaByID(item.MediaID); !ok {
				findings.add("PATH_UNKNOWN_MEDIA", path+"/mediaId",
					fmt.Sprintf("path step references unknown media %q", item.MediaID),
					"Account for the image in media[] before placing it on the reading path.")
			}
		}
	}

	for index, item := range record.Path {
		for _, requiredID := range claimRequiresFor(record, item.ClaimIDs) {
			requiredIndex, onPath := pathIndexForClaim(record, requiredID)
			if !onPath {
				findings.add("REQUIRES_NOT_ON_PATH", fmt.Sprintf("path/%d", index),
					fmt.Sprintf("qualification %q is required by a claim on this step but never appears on the default reading path", requiredID),
					"The compiler expands requires[] inline; place the caveat claim on the path next to its claim.")
				continue
			}
			if requiredIndex != index && requiredIndex != index+1 {
				findings.add("REQUIRES_NOT_ON_PATH", fmt.Sprintf("path/%d", index),
					fmt.Sprintf("qualification %q sits %d steps away from the claim it qualifies", requiredID, requiredIndex-index),
					"Keep the caveat immediately beside its claim so the reader cannot read the figure without it.")
				continue
			}
			if visibility := itemByID[record.Path[requiredIndex].ID].Visibility; visibility == VisibilityCollapsed || visibility == VisibilityHover {
				findings.add("REQUIRES_NOT_ON_PATH", fmt.Sprintf("path/%d", requiredIndex),
					fmt.Sprintf("qualification %q is hidden behind a %s presentation", requiredID, visibility),
					"A required qualification must stay visible on the default reading path; a collapse, hover card, or tooltip is not enough.")
			}
		}
	}
	for _, claim := range record.Claims {
		if len(claim.Requires) == 0 || claimOnPath[claim.ID] {
			continue
		}
		findings.add("REQUIRES_NOT_ON_PATH", "claims/"+claim.ID,
			fmt.Sprintf("claim %q has required qualifications but is absent from the reading path", claim.ID),
			"Place the claim and its caveats on the default reading path.")
	}
}

func claimRequiresFor(record Record, ids []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, id := range ids {
		claim, ok := record.ClaimByID(id)
		if !ok {
			continue
		}
		for _, required := range claim.Requires {
			if seen[required] {
				continue
			}
			seen[required] = true
			out = append(out, required)
		}
	}
	return out
}

func pathIndexForClaim(record Record, claimID string) (int, bool) {
	for index, item := range record.Path {
		for _, id := range item.ClaimIDs {
			if id == claimID {
				return index, true
			}
		}
	}
	return -1, false
}

func checkExpressions(record Record, blocks []bundle.Block, computed []Computed, findings *collector) {
	context := NewResolveContext(record, record.PrimaryLang(), blocks, computed)
	required := map[string]bool{}
	for _, item := range record.Path {
		for _, id := range item.ClaimIDs {
			required[id] = true
		}
	}
	for claimID := range required {
		claim, ok := record.ClaimByID(claimID)
		if !ok {
			continue
		}
		for _, requiredID := range claim.Requires {
			required[requiredID] = true
		}
	}
	ids := make([]string, 0, len(required))
	for id := range required {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if text, ok := context.Text("claim:" + id); !ok || strings.TrimSpace(text) == "" {
			findings.add("EXPRESSION_MISSING", "expressions/claim:"+id,
				fmt.Sprintf("claim %q has no resolvable expression in any declared language", id),
				"Add expressions[].langs entry for the claim text in every delivered language.")
			continue
		}
		for _, slot := range context.UnresolvedSlots("claim:" + id) {
			findings.add("EXPRESSION_UNRESOLVED_SLOT", "expressions/claim:"+id,
				fmt.Sprintf("claim %q references unresolved slot %s", id, slot),
				"Point the slot at a claim, calculation, or evidence id that exists in this record.")
		}
	}
	for _, expression := range record.Expressions {
		if len(expression.Langs) == 0 {
			findings.add("EXPRESSION_EMPTY", "expressions/"+expression.ID,
				fmt.Sprintf("expression %q declares no language", expression.ID),
				"Add at least one language entry.")
			continue
		}
		for lang, entry := range expression.Langs {
			if strings.TrimSpace(entry.Text) == "" && strings.TrimSpace(entry.BlockRef) == "" && strings.TrimSpace(entry.Template) == "" {
				findings.add("EXPRESSION_EMPTY", "expressions/"+expression.ID+"/"+lang,
					fmt.Sprintf("expression %q is empty in %s", expression.ID, lang),
					"Provide text, a blockRef, or a slotted template.")
			}
		}
		for _, slot := range NewResolveContext(record, expression.DeclaredLangList()[0], blocks, computed).UnresolvedSlots(expression.ID) {
			findings.add("EXPRESSION_UNRESOLVED_SLOT", "expressions/"+expression.ID,
				fmt.Sprintf("expression %q references unresolved slot %s", expression.ID, slot),
				"Point the slot at a claim, calculation, or evidence id that exists in this record.")
		}
	}
}

// languageEntry returns the expression text that satisfies lang: the exact tag,
// then an entry for the base language (zh for zh-CN), then a case-insensitive
// match. A record that declares a language must be complete in it.
func languageEntry(expression Expression, lang string) (ExpressionText, bool) {
	candidates := []string{lang}
	if base := baseLang(lang); base != "" && base != lang {
		candidates = append(candidates, base)
	}
	for _, candidate := range candidates {
		for tag, entry := range expression.Langs {
			if strings.EqualFold(tag, candidate) {
				return entry, true
			}
		}
	}
	return ExpressionText{}, false
}

// recordDeclaresLang reports whether the record claims to deliver lang.
func recordDeclaresLang(record Record, lang string) bool {
	base := baseLang(lang)
	for _, declared := range record.DeclaredLangs() {
		if strings.EqualFold(declared, lang) {
			return true
		}
		if base != "" && strings.EqualFold(baseLang(declared), base) {
			return true
		}
	}
	return false
}

// checkExpressionLanguages rejects a formal delivery that would silently fall
// back to English because one expression is missing the target language.
func checkExpressionLanguages(record Record, lang string, findings *collector) {
	lang = strings.TrimSpace(lang)
	if lang == "" || !recordDeclaresLang(record, lang) {
		return
	}
	for _, expression := range record.Expressions {
		if _, ok := languageEntry(expression, lang); ok {
			continue
		}
		findings.add("EXPRESSION_LANG_MISSING", "expressions/"+expression.ID+"/"+lang,
			fmt.Sprintf("expression %q has no %s variant, so a %s delivery would silently fall back to another language", expression.ID, lang, lang),
			"Add the "+lang+" text for this expression; a `{{value:<claim>}}` or `{{calc:<id>}}` slot keeps the wording in sync with the reviewed figure.")
	}
}

var percentLiteralRE = regexp.MustCompile(`(\d[\d,_]*(?:\.\d+)?)\s*[%％]`)

// checkExpressionValues guards against numeric drift in hand-typed wording: a
// claim that carries a structured value may not be re-typed as another number
// without a slot, because only the slot keeps both faces in sync.
func checkExpressionValues(record Record, computed []Computed, findings *collector) {
	computedByClaim := make(map[string]Computed, len(computed))
	for _, item := range computed {
		computedByClaim[item.ClaimID] = item
	}
	for _, claim := range record.Claims {
		canonical, percent, unit, ok := claimCanonicalValue(claim, computedByClaim)
		if !ok {
			continue
		}
		expression, found := record.ExpressionFor("claim:" + claim.ID)
		if !found {
			continue
		}
		for _, lang := range expression.DeclaredLangList() {
			entry := expression.Langs[lang]
			raw := firstNonEmpty(entry.Text, entry.Template)
			if strings.TrimSpace(raw) == "" {
				continue
			}
			// A slot resolves from the Go-computed value, so it cannot drift.
			if strings.Contains(raw, "{{value:") || strings.Contains(raw, "{{calc:") {
				continue
			}
			if !contradictsClaimValue(raw, canonical, percent, unit) {
				continue
			}
			findings.add("EXPRESSION_VALUE_MISMATCH", "expressions/claim:"+claim.ID+"/"+lang,
				fmt.Sprintf("claim %q carries the reviewed value %s but its %s wording prints a different figure", claim.ID, canonical.RatString(), lang),
				"Quote the reviewed figure through a {{value:"+claim.ID+"}} slot so the wording can never diverge from the structured value.")
		}
	}
}

// claimCanonicalValue returns the exact number a claim's wording must agree
// with: its structured value, or the recomputed result of its calculation.
func claimCanonicalValue(claim Claim, computed map[string]Computed) (*big.Rat, bool, string, bool) {
	if claim.Meaning.Value != nil && strings.TrimSpace(claim.Meaning.Value.Amount) != "" {
		value, err := parseAmount(claim.Meaning.Value.Amount)
		if err != nil {
			return nil, false, "", false
		}
		unit := firstNonEmpty(claim.Meaning.Value.Unit, claim.Meaning.Unit)
		return value, unitClass(unit) == "percent", unit, true
	}
	if computedValue, ok := computed[claim.ID]; ok && strings.TrimSpace(computedValue.Display) != "" {
		value, err := parseAmount(computedValue.Display)
		if err != nil {
			return nil, false, "", false
		}
		unit := firstNonEmpty(computedValue.Unit, claim.Meaning.Unit)
		return value, unitClass(unit) == "percent", unit, true
	}
	return nil, false, "", false
}

// contradictsClaimValue reports whether the wording prints a quantified figure
// that disagrees with the canonical value. Wording that never prints a figure
// for the claim is not a contradiction.
func contradictsClaimValue(raw string, canonical *big.Rat, percent bool, unit string) bool {
	if percent {
		matches := percentLiteralRE.FindAllStringSubmatch(raw, -1)
		if len(matches) == 0 {
			return false
		}
		for _, match := range matches {
			if value, err := parseAmount(match[1]); err == nil && value.Cmp(canonical) == 0 {
				return false
			}
		}
		return true
	}
	unit = strings.TrimSpace(unit)
	if unit == "" || unitClass(unit) == "percent" {
		return false
	}
	pattern := regexp.MustCompile(`(\d[\d,_]*(?:\.\d+)?)\s*` + unitPhrasePattern(unit))
	matches := pattern.FindAllStringSubmatch(raw, -1)
	if len(matches) == 0 {
		return false
	}
	for _, match := range matches {
		if value, err := parseAmount(match[1]); err == nil && value.Cmp(canonical) == 0 {
			return false
		}
	}
	return true
}

// unitPhrasePattern matches a printed unit while allowing flexible whitespace.
func unitPhrasePattern(unit string) string {
	words := strings.Fields(unit)
	for index, word := range words {
		words[index] = regexp.QuoteMeta(word)
	}
	return `(?i)` + strings.Join(words, `\s*`) + `\b`
}

func checkMedia(record Record, assets []Asset, findings *collector, report *Report) {
	accounted := map[string]bool{}
	digestByPath := map[string]string{}
	for _, asset := range assets {
		digestByPath[asset.Path] = asset.SHA256
	}
	pathItemIDs := map[string]bool{}
	for _, item := range record.Path {
		pathItemIDs[item.ID] = true
		for _, id := range item.ClaimIDs {
			pathItemIDs[id] = true
		}
	}
	for _, media := range record.Media {
		path := "media/" + media.ID
		cleaned, normalized := normalizeAssetPath(media.AssetPath)
		if !normalized {
			findings.add("MEDIA_UNKNOWN_PATH", path+"/assetPath",
				fmt.Sprintf("media %q names non-local asset %q", media.ID, media.AssetPath),
				"Use a chapter-relative raster path.")
			continue
		}
		if accounted[cleaned] {
			findings.add("MEDIA_DUPLICATE_ACCOUNTING", path+"/assetPath",
				fmt.Sprintf("asset %q is accounted for more than once", cleaned),
				"Keep one media entry per original image.")
		}
		accounted[cleaned] = true
		if _, ok := assetByPath(assets, cleaned); !ok {
			findings.add("MEDIA_UNKNOWN_PATH", path+"/assetPath",
				fmt.Sprintf("media %q names %q, which the chapter does not contain", media.ID, cleaned),
				"Remove the stale entry or point it at a real chapter image.")
		}
		if digest := strings.TrimSpace(media.AssetSHA256); digest != "" {
			if live := digestByPath[cleaned]; live != "" && !strings.EqualFold(live, digest) {
				findings.add("MEDIA_DIGEST_MISMATCH", path+"/assetSha256",
					fmt.Sprintf("media %q records digest %s but %q now hashes to %s", media.ID, digest, cleaned, live),
					"Re-review the image; changed bytes are different evidence.")
			}
		}
		switch media.Role {
		case MediaPrimaryEvidence, MediaSupporting, MediaDecorative, MediaChartSource, MediaPortrait:
		default:
			findings.add("MEDIA_UNKNOWN_ROLE", path+"/role",
				fmt.Sprintf("media role %q is unknown", media.Role),
				"Use primary_evidence, supporting, decorative, chart_source, or portrait.")
		}
		switch media.Disposition {
		case DispositionKeepOnPath, DispositionKeepSupporting:
		case DispositionOmitWithReason:
			if strings.TrimSpace(media.Reason) == "" {
				findings.add("MEDIA_OMIT_REASON_REQUIRED", path+"/reason",
					fmt.Sprintf("media %q is omitted without a reason", media.ID),
					"State why the original image leaves the reading path.")
			}
		default:
			findings.add("MEDIA_UNKNOWN_DISPOSITION", path+"/disposition",
				fmt.Sprintf("media disposition %q is unknown", media.Disposition),
				"Use keep_on_path, keep_supporting, or omit_with_reason.")
		}
		if media.Role == MediaPrimaryEvidence && media.Disposition != DispositionKeepOnPath {
			findings.add("MEDIA_PRIMARY_NOT_ON_PATH", path+"/disposition",
				fmt.Sprintf("primary evidence image %q is not kept on the default reading path", media.ID),
				"A primary-evidence figure must stay visible on the default path in every language mode.")
		}
		if media.Disposition == DispositionKeepOnPath {
			if strings.TrimSpace(media.Target) == "" {
				findings.add("MEDIA_TARGET_UNKNOWN", path+"/target",
					fmt.Sprintf("media %q is kept on the path but names no target", media.ID),
					"Name the path step or claim the figure illustrates.")
			} else if !pathItemIDs[media.Target] {
				findings.add("MEDIA_TARGET_UNKNOWN", path+"/target",
					fmt.Sprintf("media %q targets %q, which is not on the reading path", media.ID, media.Target),
					"Point the figure at a path step or claim that the reader actually sees.")
			}
		}
	}
	for _, asset := range assets {
		if accounted[asset.Path] {
			continue
		}
		report.Unaccounted = append(report.Unaccounted, asset.Path)
	}
	if len(report.Unaccounted) > 0 {
		findings.add("UNACCOUNTED_MEDIA", "media",
			fmt.Sprintf("%d original chapter image(s) have no media[] accounting entry", len(report.Unaccounted)),
			"Account for every original image as primary_evidence, supporting, decorative, chart_source, or portrait, and say why an omitted one leaves the path.",
			report.Unaccounted...)
	}
}

func asReviewErrors(err error) []*Error {
	switch typed := err.(type) {
	case *Error:
		return []*Error{typed}
	case *Errors:
		return typed.Errors
	default:
		return []*Error{newError("REVIEW_VALIDATION_FAILED", "", err.Error(), "")}
	}
}
