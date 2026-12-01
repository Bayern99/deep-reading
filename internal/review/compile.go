package review

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"deepread/internal/bundle"
	"deepread/internal/view"
)

// DefaultModule is the compiled v3 statement that carries the reviewed claims.
const DefaultModule = "review_claims"

// CompileOptions selects the language and module name of one compilation.
type CompileOptions struct {
	Lang   string
	Module string
	// RequireApproved promotes a stale review into a blocking rejection.
	RequireApproved bool
}

// Compiled is the deterministic output of one record: the v3 statement set, the
// stamped sources, and the bidirectional citation map. The same record also
// feeds the rich reader, so a corrected figure cannot diverge between the v3
// fallback, the HTML, and the citations.
type Compiled struct {
	Lang           string                    `json:"lang"`
	Module         string                    `json:"module"`
	Title          string                    `json:"title"`
	Statements     []string                  `json:"statements"`
	Sources        map[string]view.SourceRef `json:"sources"`
	Citations      bundle.CitationMap        `json:"citations"`
	Report         *Report                   `json:"report"`
	Computed       []Computed                `json:"computed,omitempty"`
	ClaimText      map[string]string         `json:"claimText,omitempty"`
	EvidenceBlocks []string                  `json:"evidenceBlocks,omitempty"`
}

type builder struct {
	record   Record
	lang     string
	module   string
	blocks   map[string]bundle.Block
	context  ResolveContext
	computed map[string]Computed

	sourceOrder []string
	sourceRefs  map[string]view.SourceRef
	citations   bundle.CitationMap
	children    []string

	rendered map[string]bool
	media    map[string]bool
	cite     map[string]bool
	sequence []string
	texts    map[string]string
}

// Compile validates the record against the live chapter and produces the v3
// statement set, stamped sources, and citation map from the one record.
func Compile(record Record, input Input, opts CompileOptions) (*Compiled, error) {
	lang := strings.TrimSpace(opts.Lang)
	if lang == "" {
		lang = record.PrimaryLang()
	}
	canonical, err := bundle.CanonicalLang(lang)
	if err != nil {
		return nil, newError("INVALID_REVIEW_LANG", "lang", err.Error(),
			"Pass a BCP 47 language tag such as zh-CN, en, or ja.")
	}
	lang = canonical
	report, err := Validate(record, ValidateOptions{Input: input, Lang: lang, RequireApproved: opts.RequireApproved})
	if err != nil {
		return nil, err
	}
	blocks := inputBlocks(input)
	computed := report.Computed
	computedByID := make(map[string]Computed, len(computed))
	for _, item := range computed {
		computedByID[item.ID] = item
	}
	module := sanitizeIdentifier(opts.Module)
	if module == "" {
		module = DefaultModule
	}
	b := &builder{
		record:     record,
		lang:       lang,
		module:     module,
		blocks:     blocks,
		context:    NewResolveContext(record, lang, input.Blocks, computed),
		computed:   computedByID,
		sourceRefs: map[string]view.SourceRef{},
		citations:  bundle.CitationMap{},
		rendered:   map[string]bool{},
		media:      map[string]bool{},
		cite:       map[string]bool{},
		texts:      map[string]string{},
	}

	if len(record.Path) > 0 {
		for _, item := range record.Path {
			if err := b.renderPathItem(item); err != nil {
				return nil, err
			}
		}
	} else {
		for _, claim := range record.Claims {
			if err := b.renderClaim(claim); err != nil {
				return nil, err
			}
		}
	}
	// A primary-evidence image must never be dropped because no path step named
	// it explicitly.
	for _, media := range record.Media {
		if media.Role == MediaPrimaryEvidence && media.Disposition == DispositionKeepOnPath {
			b.renderMedia(media)
		}
	}
	if len(b.children) == 0 {
		return nil, newError("COMPILE_EMPTY_VIEW", "path",
			"the record produced no renderable claim",
			"Place at least one claim on the reading path.")
	}

	title := b.context.TextOr("title:chapter", firstNonEmpty(record.ChapterID, "Reviewed reading"))
	headName := "review_head"
	// The declared graphics compile to their own v3 fallback modules after the
	// claim module, so the sidecar stays a 100% compatible representation.
	graphicStatements, err := b.graphicStatements()
	if err != nil {
		return nil, err
	}
	rootRefs := make([]string, 0, 2+len(graphicStatements))
	rootRefs = append(rootRefs, headName, module)
	for _, graphic := range record.Graphics {
		if graphicStatementNamed(graphicStatements, GraphicModuleName(graphic.ID)) {
			rootRefs = append(rootRefs, GraphicModuleName(graphic.ID))
		}
	}
	rootRefsText := strings.Join(rootRefs, ", ")

	statements := make([]string, 0, 3+len(graphicStatements))
	statements = append(statements, fmt.Sprintf("root = Col([%s])", rootRefsText))
	statements = append(statements, fmt.Sprintf("%s = Col([Text(%s, \"lg\")])", headName, jsonString(title)))
	if len(b.sourceOrder) == 0 {
		statements = append(statements, fmt.Sprintf("%s = Col([%s])", module, strings.Join(b.children, ", ")))
	} else {
		ids := make([]string, 0, len(b.sourceOrder))
		for _, sourceID := range b.sourceOrder {
			ids = append(ids, jsonString(sourceID))
		}
		statements = append(statements, fmt.Sprintf("%s = Source([%s], [%s])", module, strings.Join(ids, ", "), strings.Join(b.children, ", ")))
	}
	statements = append(statements, graphicStatements...)

	out := &Compiled{
		Lang:           lang,
		Module:         module,
		Title:          title,
		Statements:     statements,
		Sources:        b.sourceRefs,
		Citations:      b.citations,
		Report:         report,
		Computed:       computed,
		ClaimText:      b.texts,
		EvidenceBlocks: append([]string(nil), b.sequence...),
	}
	return out, nil
}

func (b *builder) renderPathItem(item PathItem) error {
	if len(item.ClaimIDs) > 0 {
		for _, id := range item.ClaimIDs {
			claim, ok := b.record.ClaimByID(id)
			if !ok {
				continue
			}
			if err := b.renderClaim(claim); err != nil {
				return err
			}
		}
	}
	if item.CalculationID != "" {
		if calculation, ok := b.record.CalculationByID(item.CalculationID); ok {
			if claim, ok := b.record.ClaimByID(calculation.ClaimID); ok {
				if err := b.renderClaim(claim); err != nil {
					return err
				}
			}
		}
	}
	if item.RelationID != "" {
		relation, ok := b.record.RelationByID(item.RelationID)
		if !ok {
			return nil
		}
		for _, id := range append(append([]string{}, relation.From...), relation.To...) {
			if claim, ok := b.record.ClaimByID(id); ok {
				if err := b.renderClaim(claim); err != nil {
					return err
				}
			}
		}
		b.renderRelation(relation)
	}
	if item.MediaID != "" {
		if media, ok := b.record.MediaByID(item.MediaID); ok {
			if target, ok := b.record.ClaimByID(media.Target); ok {
				if err := b.renderClaim(target); err != nil {
					return err
				}
			}
			b.renderMedia(media)
		}
	}
	return nil
}

// renderClaim emits the claim text, every required qualification inline, the
// audited calculation block, and any primary figure bound to the claim.
func (b *builder) renderClaim(claim Claim) error {
	if b.rendered[claim.ID] {
		return nil
	}
	b.rendered[claim.ID] = true
	text := b.context.TextOr("claim:"+claim.ID, firstNonEmpty(claim.Meaning.Subject, claim.ID))
	b.texts[claim.ID] = text
	if claim.Kind == KindQuote {
		b.children = append(b.children, fmt.Sprintf("Quote(%s)", jsonString(text)))
	} else {
		b.children = append(b.children, fmt.Sprintf("Text(%s, \"sm\")", jsonString(text)))
	}
	if err := b.citeClaim(claim); err != nil {
		return err
	}
	// Mandatory caveat co-display: the qualification is a plain visible Text
	// node right beside the claim, never a popover, tooltip, or collapse.
	for _, requiredID := range claim.Requires {
		required, ok := b.record.ClaimByID(requiredID)
		if !ok {
			continue
		}
		caveat := b.context.TextOr("claim:"+requiredID, firstNonEmpty(required.Meaning.Subject, requiredID))
		b.texts[requiredID] = caveat
		if !b.rendered[requiredID] {
			b.rendered[requiredID] = true
			if err := b.citeClaim(required); err != nil {
				return err
			}
		}
		b.children = append(b.children, fmt.Sprintf("Text(%s, \"xs\")",
			jsonString(Label(b.lang, "requires")+labelJoiner(b.lang)+caveat)))
	}
	if claim.Kind == KindComputed {
		b.renderCalculation(claim)
	}
	for _, media := range b.record.Media {
		if media.Disposition != DispositionKeepOnPath || media.Target != claim.ID {
			continue
		}
		b.renderMedia(media)
	}
	return nil
}

func (b *builder) renderCalculation(claim Claim) {
	for _, calculation := range b.record.Calculations {
		if calculation.ClaimID != claim.ID {
			continue
		}
		computed, ok := b.computed[calculation.ID]
		if !ok {
			continue
		}
		inputs := make([]string, 0, len(computed.Inputs))
		for _, input := range computed.Inputs {
			label := firstNonEmpty(input.Label, input.Ref)
			if label == "" {
				inputs = append(inputs, input.Value)
				continue
			}
			inputs = append(inputs, label+"="+input.Value)
		}
		joiner := labelJoiner(b.lang)
		b.children = append(b.children, fmt.Sprintf("Text(%s, \"xs\")",
			jsonString(Label(b.lang, "inputs")+joiner+strings.Join(inputs, "、"))))
		assumption := strings.TrimSpace(calculation.Assumption.Text)
		if assumption == "" {
			assumption = b.context.TextOr("assumption:"+calculation.Assumption.ID, calculation.Assumption.ID)
		}
		b.children = append(b.children, fmt.Sprintf("Text(%s, \"xs\")",
			jsonString(Label(b.lang, "assumption")+joiner+assumption)))
		b.children = append(b.children, fmt.Sprintf("Text(%s, \"xs\")",
			jsonString(Label(b.lang, "formula")+joiner+computed.Formula)))
		b.children = append(b.children, fmt.Sprintf("Text(%s, \"sm\")",
			jsonString(Label(b.lang, "result")+joiner+computed.Display)))
	}
}

func (b *builder) renderRelation(relation Relation) {
	switch relation.Kind {
	case RelationComparison:
		metric := "value"
		if relation.Axis != nil && strings.TrimSpace(relation.Axis.Metric) != "" {
			metric = relation.Axis.Metric
		}
		header := b.context.TextOr("relation:"+relation.ID, metric)
		rows := make([]string, 0, len(relation.From)+len(relation.To))
		for _, id := range append(append([]string{}, relation.From...), relation.To...) {
			claim, ok := b.record.ClaimByID(id)
			if !ok {
				continue
			}
			subject := firstNonEmpty(claim.Meaning.Subject, b.context.TextOr("claim:"+id, id))
			value := ClaimValueDisplay(claim, b.lang)
			if value == "" {
				value = b.context.TextOr("claim:"+id, "")
			}
			if strings.TrimSpace(value) == "" {
				continue
			}
			rows = append(rows, fmt.Sprintf("[%s, %s]", jsonString(subject), jsonString(value)))
		}
		if len(rows) == 0 {
			return
		}
		b.children = append(b.children, fmt.Sprintf("Table([%s, %s], [%s])",
			jsonString(Label(b.lang, "subject")), jsonString(header), strings.Join(rows, ", ")))
	case RelationTemporal:
		items := make([]string, 0, len(relation.From)+len(relation.To))
		for _, id := range append(append([]string{}, relation.From...), relation.To...) {
			claim, ok := b.record.ClaimByID(id)
			if !ok {
				continue
			}
			marker := firstNonEmpty(claim.Meaning.EventYear, claim.Meaning.TargetYear, claim.Meaning.PublishedYear)
			title := firstNonEmpty(claim.Meaning.Event, claim.Meaning.Subject, id)
			description := b.context.TextOr("claim:"+id, title)
			items = append(items, fmt.Sprintf("ListItem(%s, %s, %s)",
				jsonString(title), jsonString(description), jsonString(marker)))
		}
		if len(items) == 0 {
			return
		}
		b.children = append(b.children, fmt.Sprintf("List([%s], \"none\", true)", strings.Join(items, ", ")))
	default:
		if text, ok := b.context.Text("relation:" + relation.ID); ok && strings.TrimSpace(text) != "" {
			b.children = append(b.children, fmt.Sprintf("Text(%s, \"sm\")", jsonString(text)))
		}
	}
}

func (b *builder) renderMedia(media Media) {
	if b.media[media.ID] || media.Disposition == DispositionOmitWithReason {
		return
	}
	b.media[media.ID] = true
	alt := b.context.TextOr("media:"+media.ID, Label(b.lang, "figure")+" "+media.ID)
	b.children = append(b.children, fmt.Sprintf("Image(%s, %s)", jsonString(media.AssetPath), jsonString(alt)))
	if caption, ok := b.context.Text("caption:" + media.ID); ok && strings.TrimSpace(caption) != "" {
		b.children = append(b.children, fmt.Sprintf("Caption(%s)", jsonString(caption)))
	}
}

func (b *builder) citeClaim(claim Claim) error {
	for _, evidenceID := range claim.Evidence {
		evidence, ok := b.record.EvidenceByID(evidenceID)
		if !ok || strings.TrimSpace(evidence.BlockID) == "" {
			continue
		}
		block, ok := b.blocks[evidence.BlockID]
		if !ok {
			return newError("EVIDENCE_BLOCK_NOT_FOUND", "evidence/"+evidence.ID,
				fmt.Sprintf("block %q does not exist in the current document", evidence.BlockID),
				"Run `deepread blocks` and re-bind the evidence to a live block id.")
		}
		sourceID, err := b.sourceFor(block)
		if err != nil {
			return err
		}
		if b.cite[sourceID+"|"+block.ID] {
			continue
		}
		b.cite[sourceID+"|"+block.ID] = true
		if b.citations[b.module] == nil {
			b.citations[b.module] = map[string][]string{}
		}
		b.citations[b.module][sourceID] = append(b.citations[b.module][sourceID], block.ID)
		b.sequence = append(b.sequence, block.ID)
	}
	return nil
}

func (b *builder) sourceFor(block bundle.Block) (string, error) {
	heading := strings.TrimSpace(block.SectionHeading)
	if heading == "" {
		return "", newError("COMPILE_NO_SECTION", "evidence",
			fmt.Sprintf("block %q belongs to no document section, so it cannot be cited", block.ID),
			"Give the chapter H2 sections (run `deepread prepare`) before compiling a reviewed record.")
	}
	key := heading + "\x00" + strconv.Itoa(block.SectionOccurrence)
	for _, sourceID := range b.sourceOrder {
		ref := b.sourceRefs[sourceID]
		if ref.Heading+"\x00"+strconv.Itoa(ref.Occurrence) == key {
			return sourceID, nil
		}
	}
	sourceID := fmt.Sprintf("s%d", len(b.sourceOrder)+1)
	b.sourceOrder = append(b.sourceOrder, sourceID)
	b.sourceRefs[sourceID] = view.SourceRef{Heading: heading, Occurrence: block.SectionOccurrence}
	return sourceID, nil
}

// ClaimValueDisplay renders a claim's structured value exactly as the reader
// sees it in lang, so an expression slot can quote the reviewed figure without
// carrying an English unit into a translated delivery.
func ClaimValueDisplay(claim Claim, lang string) string {
	if claim.Meaning.Value == nil {
		return ""
	}
	amount := strings.TrimSpace(claim.Meaning.Value.Amount)
	unit := strings.TrimSpace(claim.Meaning.Value.Unit)
	if amount == "" {
		return ""
	}
	if unit == "" {
		return amount
	}
	if unitClass(unit) == "percent" {
		return amount + "%"
	}
	return amount + " " + localizedUnit(claim.Meaning.Value, lang)
}

// localizedUnit resolves the reviewed unit wording for lang: an exact tag, its
// base language, or the plain unit when the record carries no localized label.
func localizedUnit(value *Number, lang string) string {
	unit := strings.TrimSpace(value.Unit)
	if len(value.UnitLabels) == 0 {
		return unit
	}
	wanted := []string{strings.TrimSpace(lang)}
	if base := baseLang(wanted[0]); base != "" && base != wanted[0] {
		wanted = append(wanted, base)
	}
	for _, candidate := range wanted {
		if candidate == "" {
			continue
		}
		for tag, label := range value.UnitLabels {
			if strings.EqualFold(tag, candidate) && strings.TrimSpace(label) != "" {
				return label
			}
		}
	}
	// A label authored for one regional tag (zh-CN) still serves its base
	// language (zh) and vice versa.
	if base := baseLang(strings.TrimSpace(lang)); base != "" {
		for tag, label := range value.UnitLabels {
			if strings.EqualFold(baseLang(strings.TrimSpace(tag)), base) && strings.TrimSpace(label) != "" {
				return label
			}
		}
	}
	return unit
}

func labelJoiner(lang string) string {
	lower := strings.ToLower(lang)
	if strings.HasPrefix(lower, "zh") || strings.HasPrefix(lower, "ja") {
		return "："
	}
	return ": "
}

// jsonString renders one openui-lang string literal. The parser JSON-decodes a
// double-quoted literal, so JSON quoting is the compatible escaping.
func jsonString(value string) string {
	raw, err := json.Marshal(value)
	if err != nil {
		return `""`
	}
	return string(raw)
}

func sanitizeIdentifier(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	var out strings.Builder
	for index, r := range trimmed {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r == '_':
			out.WriteRune(r)
		case r >= '0' && r <= '9' && index > 0:
			out.WriteRune(r)
		default:
			out.WriteByte('_')
		}
	}
	name := out.String()
	if name == "" || (name[0] >= '0' && name[0] <= '9') {
		return ""
	}
	return name
}
