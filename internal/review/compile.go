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
	// PresentationSurface is the chapter design surface that participates in the
	// presentation digest only.
	PresentationSurface string
}

// Compiled is the deterministic output of one record: the v3 statement set, the
// stamped sources, and the bidirectional citation map. The same record also
// feeds the rich reader, so a corrected figure cannot diverge between the v3
// fallback, the HTML, and the citations.
type Compiled struct {
	Lang   string `json:"lang"`
	Module string `json:"module"`
	// Modules lists every compiled v3 module statement in reading order. A
	// chapter with Studio layout containers compiles one module per container
	// cell; a legacy chapter compiles exactly one, DefaultModule.
	Modules        []string                  `json:"modules,omitempty"`
	Title          string                    `json:"title"`
	Statements     []string                  `json:"statements"`
	Sources        map[string]view.SourceRef `json:"sources"`
	Citations      bundle.CitationMap        `json:"citations"`
	Report         *Report                   `json:"report"`
	Computed       []Computed                `json:"computed,omitempty"`
	ClaimText      map[string]string         `json:"claimText,omitempty"`
	EvidenceBlocks []string                  `json:"evidenceBlocks,omitempty"`
}

// compileGroup is one v3 module being filled: a Studio layout container cell or
// the residual claim module.
type compileGroup struct {
	name     string
	kind     string
	block    *LayoutBlock
	role     string
	children []string
	sources  []string
}

type builder struct {
	record   Record
	lang     string
	blocks   map[string]bundle.Block
	context  ResolveContext
	computed map[string]Computed

	sourceOrder []string
	sourceRefs  map[string]view.SourceRef
	citations   bundle.CitationMap
	children    []string

	current    string
	groups     map[string]*compileGroup
	groupOrder []string

	rendered    map[string]bool
	media       map[string]bool
	cite        map[string]bool
	sequence    []string
	sequenceSet map[string]bool
	texts       map[string]string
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
	report, err := Validate(record, ValidateOptions{Input: input, Lang: lang, RequireApproved: opts.RequireApproved, PresentationSurface: opts.PresentationSurface})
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
		record:      record,
		lang:        lang,
		blocks:      blocks,
		context:     NewResolveContext(record, lang, input.Blocks, computed),
		computed:    computedByID,
		sourceRefs:  map[string]view.SourceRef{},
		citations:   bundle.CitationMap{},
		groups:      map[string]*compileGroup{},
		rendered:    map[string]bool{},
		media:       map[string]bool{},
		cite:        map[string]bool{},
		sequenceSet: map[string]bool{},
		texts:       map[string]string{},
	}

	// Studio layout containers first, in the order the host composed them.
	for _, block := range record.Layout {
		if err := b.renderLayoutBlock(block); err != nil {
			return nil, err
		}
	}

	// Residual claims: everything on the reading path the layout did not place.
	b.beginGroup(module, "residual", nil, "body")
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
	b.endGroup()
	// A primary-evidence image must never be dropped because no path step named
	// it explicitly.
	for _, media := range record.Media {
		if media.Role == MediaPrimaryEvidence && media.Disposition == DispositionKeepOnPath && !b.media[media.ID] {
			b.renderMedia(media)
		}
	}
	filled := make([]*compileGroup, 0, len(b.groupOrder))
	for _, name := range b.groupOrder {
		group := b.groups[name]
		if group == nil || len(group.children) == 0 {
			continue
		}
		filled = append(filled, group)
	}
	if len(filled) == 0 {
		return nil, newError("COMPILE_EMPTY_VIEW", "path",
			"the record produced no renderable claim",
			"Place at least one claim on the reading path.")
	}

	title := b.context.TextOr("title:chapter", firstNonEmpty(record.ChapterID, "Reviewed reading"))
	headName := "review_head"
	// The declared graphics compile to their own v3 fallback modules after the
	// layout/claim modules, so the sidecar stays a 100% compatible representation.
	graphicStatements, err := b.graphicStatements()
	if err != nil {
		return nil, err
	}
	rootRefs := make([]string, 0, len(filled)+1+len(graphicStatements))
	rootRefs = append(rootRefs, headName)
	modules := make([]string, 0, len(filled)+len(graphicStatements))
	for _, group := range filled {
		rootRefs = append(rootRefs, group.name)
		modules = append(modules, group.name)
	}
	for _, graphic := range record.Graphics {
		name := GraphicModuleName(graphic.ID)
		if graphicStatementNamed(graphicStatements, name) {
			rootRefs = append(rootRefs, name)
			modules = append(modules, name)
		}
	}

	statements := make([]string, 0, len(filled)+2+len(graphicStatements))
	statements = append(statements, fmt.Sprintf("root = Col([%s])", strings.Join(rootRefs, ", ")))
	statements = append(statements, fmt.Sprintf("%s = Col([Text(%s, \"lg\")])", headName, jsonString(title)))
	for _, group := range filled {
		if len(group.sources) == 0 {
			statements = append(statements, fmt.Sprintf("%s = Col([%s])", group.name, strings.Join(group.children, ", ")))
			continue
		}
		ids := make([]string, 0, len(group.sources))
		for _, sourceID := range group.sources {
			ids = append(ids, jsonString(sourceID))
		}
		statements = append(statements, fmt.Sprintf("%s = Source([%s], [%s])", group.name, strings.Join(ids, ", "), strings.Join(group.children, ", ")))
	}
	statements = append(statements, graphicStatements...)

	out := &Compiled{
		Lang:           lang,
		Module:         modules[0],
		Modules:        modules,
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

// beginGroup starts filling one compiled module.
func (b *builder) beginGroup(name, kind string, block *LayoutBlock, role string) {
	b.current = name
	b.children = nil
	b.groups[name] = &compileGroup{name: name, kind: kind, block: block, role: role}
	b.groupOrder = append(b.groupOrder, name)
}

// endGroup stores the children accumulated since beginGroup.
func (b *builder) endGroup() {
	group := b.groups[b.current]
	if group != nil {
		group.children = append(group.children, b.children...)
	}
	b.children = nil
}

// textOrID resolves an expression id (`title:opener`) or returns the literal.
func (b *builder) textOrID(value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return ""
	}
	if text, ok := b.context.Text(trimmed); ok && strings.TrimSpace(text) != "" {
		return text
	}
	return trimmed
}

// renderLayoutBlock compiles one Studio layout container into the v3 modules the
// rich reader and the exporter both consume. Every emitted primitive is an
// existing Mark Go Go v3 component, so the sidecar stays 100% upstream-valid.
func (b *builder) renderLayoutBlock(block LayoutBlock) error {
	names := LayoutModuleNames(block)
	for index := range names {
		if existing, taken := b.groups[names[index]]; taken && existing != nil {
			return newError("LAYOUT_INVALID_ID", "layout/"+block.ID,
				fmt.Sprintf("layout block %q compiles to the module name %q more than once", block.ID, names[index]),
				"Give every layout container a unique id.")
		}
	}
	role := "body"
	switch block.Kind {
	case LayoutOpener:
		b.beginGroup(names[0], LayoutOpener, &block, role)
		b.emitHeading(block.Title, "2xl")
		if standfirst := b.textOrID(block.Standfirst); standfirst != "" {
			b.children = append(b.children, fmt.Sprintf("Text(%s, \"lg\")", jsonString(standfirst)))
		}
		// The lead body follows the standfirst (so the opener's drop cap has a
		// paragraph to start), and the evidence-bound pull-quote closes the
		// opening spread.
		if err := b.renderClaims(block.ClaimIDs); err != nil {
			return err
		}
		if pull := strings.TrimSpace(block.PullQuote); pull != "" {
			if claim, ok := b.record.ClaimByID(pull); ok {
				if err := b.renderClaim(claim); err != nil {
					return err
				}
			}
		}
		b.endGroup()
	case LayoutSpread:
		b.beginGroup(names[0], LayoutSpread, &block, role)
		b.emitHeading(block.Title, "md")
		if err := b.renderClaims(block.ClaimIDs); err != nil {
			return err
		}
		if caption := b.textOrID(block.Caption); caption != "" {
			b.children = append(b.children, fmt.Sprintf("Caption(%s)", jsonString(caption)))
		}
		b.endGroup()
	case LayoutMargin:
		b.beginGroup(names[0], LayoutMargin, &block, LayoutModuleRole(0, LayoutMargin))
		b.emitHeading(block.Title, "md")
		if err := b.renderClaims(block.ClaimIDs); err != nil {
			return err
		}
		b.endGroup()
		b.beginGroup(names[1], LayoutMargin, &block, LayoutModuleRole(1, LayoutMargin))
		b.emitHeading(block.AsideTitle, "sm")
		if err := b.renderRailClaims(block.Aside); err != nil {
			return err
		}
		b.endGroup()
	case LayoutSplit:
		for paneIndex := 0; paneIndex < 2; paneIndex++ {
			b.beginGroup(names[paneIndex], LayoutSplit, &block, LayoutModuleRole(paneIndex, LayoutSplit))
			if paneIndex < len(block.Panes) {
				pane := block.Panes[paneIndex]
				b.emitHeading(pane.Title, "md")
				if err := b.renderClaims(pane.ClaimIDs); err != nil {
					return err
				}
			} else {
				b.emitHeading("", "md")
			}
			b.endGroup()
		}
	case LayoutSteps:
		b.beginGroup(names[0], LayoutSteps, &block, LayoutModuleRole(0, LayoutSteps))
		b.emitHeading(block.Title, "md")
		if err := b.renderClaims(block.Stage); err != nil {
			return err
		}
		b.endGroup()
		b.beginGroup(names[1], LayoutSteps, &block, LayoutModuleRole(1, LayoutSteps))
		for _, step := range block.Steps {
			heading := b.textOrID(step.Title)
			if marker := strings.TrimSpace(step.Marker); marker != "" {
				heading = marker + " · " + heading
			}
			if strings.TrimSpace(heading) != "" {
				b.children = append(b.children, fmt.Sprintf("Title(%s, \"md\")", jsonString(heading)))
			}
			if err := b.renderClaims(step.ClaimIDs); err != nil {
				return err
			}
		}
		b.endGroup()
	}
	return nil
}

func (b *builder) emitHeading(value, size string) {
	if text := b.textOrID(value); text != "" {
		b.children = append(b.children, fmt.Sprintf("Title(%s, %s)", jsonString(text), jsonString(size)))
	}
}

// renderClaims renders the claim-bound blocks of one container in order.
func (b *builder) renderClaims(ids []string) error {
	for _, id := range nonEmptyLayoutIDs(ids) {
		claim, ok := b.record.ClaimByID(id)
		if !ok {
			continue
		}
		if err := b.renderClaim(claim); err != nil {
			return err
		}
	}
	return nil
}

// renderRailClaims renders the marginalia rail. A dated chronology becomes one
// timeline list (so a life reads as a life), and any other rail renders its
// claims in place with their mandatory qualifications beside them.
func (b *builder) renderRailClaims(ids []string) error {
	claims := make([]Claim, 0, len(ids))
	chronology := true
	for _, id := range nonEmptyLayoutIDs(ids) {
		claim, ok := b.record.ClaimByID(id)
		if !ok {
			continue
		}
		if strings.TrimSpace(claim.Meaning.EventYear) == "" {
			chronology = false
		}
		claims = append(claims, claim)
	}
	if !chronology || len(claims) == 0 {
		for _, claim := range claims {
			if err := b.renderClaim(claim); err != nil {
				return err
			}
		}
		return nil
	}
	items := make([]string, 0, len(claims))
	for _, claim := range claims {
		if b.rendered[claim.ID] {
			continue
		}
		b.rendered[claim.ID] = true
		text := b.claimText(claim)
		if err := b.citeClaim(claim); err != nil {
			return err
		}
		items = append(items, fmt.Sprintf("ListItem(%s, \"\", %s)",
			jsonString(text), jsonString(strings.TrimSpace(claim.Meaning.EventYear))))
	}
	if len(items) > 0 {
		b.children = append(b.children, fmt.Sprintf("List([%s], \"none\", true)", strings.Join(items, ", ")))
	}
	for _, claim := range claims {
		if err := b.renderRequires(claim); err != nil {
			return err
		}
	}
	return nil
}

// claimText resolves and records a claim's wording in the delivery language.
func (b *builder) claimText(claim Claim) string {
	text := b.context.TextOr("claim:"+claim.ID, firstNonEmpty(claim.Meaning.Subject, claim.ID))
	b.texts[claim.ID] = text
	return text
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
	text := b.claimText(claim)
	if claim.Kind == KindQuote {
		b.children = append(b.children, fmt.Sprintf("Quote(%s)", jsonString(text)))
	} else {
		b.children = append(b.children, fmt.Sprintf("Text(%s, \"sm\")", jsonString(text)))
	}
	if err := b.citeClaim(claim); err != nil {
		return err
	}
	if err := b.renderRequires(claim); err != nil {
		return err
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
		// One block may be cited by more than one module (a caveat and the claim
		// it qualifies can sit in different container cells), so the duplicate
		// guard is per module; the evidence-block sequence stays global.
		key := b.current + "|" + sourceID + "|" + block.ID
		if b.cite[key] {
			continue
		}
		b.cite[key] = true
		if b.citations[b.current] == nil {
			b.citations[b.current] = map[string][]string{}
		}
		b.citations[b.current][sourceID] = append(b.citations[b.current][sourceID], block.ID)
		if group := b.groups[b.current]; group != nil && !containsModuleSource(group.sources, sourceID) {
			group.sources = append(group.sources, sourceID)
		}
		if !b.sequenceSet[block.ID] {
			b.sequenceSet[block.ID] = true
			b.sequence = append(b.sequence, block.ID)
		}
	}
	return nil
}

// renderRequires emits the mandatory caveat co-display: the qualification is a
// plain visible Text node right beside the claim, never a popover, tooltip, or
// collapse (ADR 0008 §8).
func (b *builder) renderRequires(claim Claim) error {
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

// containsModuleSource reports whether one compiled module already cites a
// source id, so a module's Source([...]) list never repeats an id.
func containsModuleSource(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
