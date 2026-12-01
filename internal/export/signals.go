package export

// Declarative interactive signals on the rich reading face (ADR 0008 S5; #38).
//
// The review layer validates every signal; this file compiles it into the one
// delivery: data attributes the constant runtime reads, inert JSON payloads it
// may consult, and static markup that stays 100% readable with scripting off.
// Nothing here interpolates authored code, and every value a panel shows comes
// from the reviewed record (a claim, its evidence excerpt, or a reported point).

import (
	"encoding/json"
	"strconv"
	"strings"

	"deepread/internal/review"
)

// signalPayload is the inert JSON block a chapter carries. It is a
// `<script type="application/json">` element: it never executes, so the CSP
// script hash still covers exactly one script, and a --no-js export carries none.
type signalPayload struct {
	Signals map[string]signalPayloadEntry `json:"signals"`
}

type signalPayloadEntry struct {
	Kind   string                       `json:"kind"`
	Claims map[string]signalClaimRecord `json:"claims,omitempty"`
}

// signalClaimRecord is one localized evidence record for a bound claim.
type signalClaimRecord struct {
	// Label is the reviewed claim wording per language mode.
	Label langPair `json:"label"`
	// Excerpt is the exact evidence excerpt per language mode.
	Excerpt langPair `json:"excerpt"`
	Jump    string   `json:"jump"`
	Block   string   `json:"block,omitempty"`
	Chapter string   `json:"chapter,omitempty"`
}

type langPair struct {
	Original   string `json:"original"`
	Translated string `json:"translated"`
}

// applyChapterSignals wires every declared signal into the rendered chapter.
func applyChapterSignals(chapter *exportChapter, rendered string, opts ExportOptions) (string, error) {
	if chapter == nil || chapter.review == nil || opts.CompatUpstream {
		return rendered, nil
	}
	signals := chapter.review.Record.Signals
	if len(signals) == 0 {
		return rendered, nil
	}
	payload := signalPayload{Signals: map[string]signalPayloadEntry{}}
	out := rendered
	for _, signal := range signals {
		// Signal ids are chapter-scoped: two chapters may both declare a
		// `sel-funding`, and the runtime keys every payload by this id.
		scoped := signal
		scoped.ID = chapter.prefix + "-" + signal.ID
		if entry, ok := chapter.signalPayloadEntry(scoped); ok {
			payload.Signals[scoped.ID] = entry
		}
		switch strings.ToLower(strings.TrimSpace(signal.Kind)) {
		case review.SignalHighlight:
			out = wireHighlightSignal(chapter, out, scoped)
		case review.SignalSelect:
			out = wireSelectSignal(chapter, out, scoped, opts)
		case review.SignalStep:
			out = wireStepSignal(chapter, out, scoped)
		case review.SignalPredict:
			out = wirePredictSignal(chapter, out, scoped)
		case review.SignalSort, review.SignalFilter:
			out = wireTableSignal(chapter, out, scoped, opts)
		case review.SignalVoice:
			out = wireVoiceSignal(chapter, out, scoped)
		case review.SignalScenario:
			out = wireScenarioSignal(chapter, out, scoped)
		case review.SignalProbe:
			out = wireProbeSignal(chapter, out, scoped)
		}
	}
	if !opts.NoJS {
		payloadJSON, err := json.Marshal(payload)
		if err != nil {
			return "", err
		}
		out += "\n<script type=\"application/json\" data-dr-signals=\"" + htmlAttr(chapter.prefix) + "\">" + string(payloadJSON) + "</script>"
	}
	return out, nil
}

// signalPayloadEntry collects the localized evidence records of one signal.
func (c *exportChapter) signalPayloadEntry(signal review.Signal) (signalPayloadEntry, bool) {
	entry := signalPayloadEntry{Kind: strings.ToLower(strings.TrimSpace(signal.Kind)), Claims: map[string]signalClaimRecord{}}
	record := c.review.Record
	for _, claimID := range signalClaimIDsFor(signal) {
		claim, ok := record.ClaimByID(claimID)
		if !ok {
			continue
		}
		originalLabel, translatedLabel := claimWording(c, claim)
		originalExcerpt, translatedExcerpt, blockID := c.claimEvidence(claim)
		jump := ""
		if blockID != "" {
			jump = "#" + c.prefix + "-" + blockID
		}
		entry.Claims[claimID] = signalClaimRecord{
			Label:   langPair{Original: originalLabel, Translated: translatedLabel},
			Excerpt: langPair{Original: originalExcerpt, Translated: translatedExcerpt},
			Jump:    jump,
			Block:   blockID,
			Chapter: c.prefix,
		}
	}
	if len(entry.Claims) == 0 {
		return signalPayloadEntry{}, false
	}
	return entry, true
}

func signalClaimIDsFor(signal review.Signal) []string {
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
	for _, id := range signal.ClaimIDs {
		add(id)
	}
	for _, scenario := range signal.Scenarios {
		for _, id := range scenario.ClaimIDs {
			add(id)
		}
	}
	for _, step := range signal.Steps {
		for _, id := range step.ClaimIDs {
			add(id)
		}
	}
	for _, voice := range signal.Voices {
		for _, id := range voice.ClaimIDs {
			add(id)
		}
	}
	for _, probe := range signal.Probes {
		add(probe.ClaimID)
	}
	return out
}

// claimWording resolves a claim's reviewed wording in the original and target
// languages.
func claimWording(c *exportChapter, claim review.Claim) (original, translated string) {
	record := c.review.Record
	original = strings.TrimSpace(claim.Meaning.Subject)
	if original == "" {
		original = claim.ID
	}
	translated = original
	if expression, ok := record.ExpressionFor("claim:" + claim.ID); ok {
		if text, ok := expression.Langs["en"]; ok && strings.TrimSpace(text.Text) != "" {
			original = text.Text
		}
		if text, ok := expression.Langs[c.review.Lang]; ok && strings.TrimSpace(text.Text) != "" {
			translated = text.Text
		}
	}
	return original, translated
}

// claimEvidence returns the exact source excerpt and its live translation.
func (c *exportChapter) claimEvidence(claim review.Claim) (original, translated, blockID string) {
	for _, evidenceID := range claim.Evidence {
		evidence, ok := c.review.Record.EvidenceByID(evidenceID)
		if !ok {
			continue
		}
		text := strings.TrimSpace(evidence.Excerpt)
		if text == "" {
			continue
		}
		original = text
		translated = text
		blockID = strings.TrimSpace(evidence.BlockID)
		if blockID != "" && c.snap.Translation != nil {
			if entry, ok := c.snap.Translation.Entries[blockID]; ok && strings.TrimSpace(entry.Text) != "" && entry.SourceHash == evidence.SourceHash {
				translated = entry.Text
			}
		}
		return original, translated, blockID
	}
	return "", "", ""
}

// signalLocalized renders one localized label with both language modes and the
// data attributes the constant runtime re-localizes on a language switch.
func (c *exportChapter) signalLocalized(kind string) (text, attrs string) {
	original := review.Label("en", kind)
	translated := review.Label(c.review.Lang, kind)
	if strings.TrimSpace(translated) == "" || c.review.Lang == "" || strings.EqualFold(c.review.Lang, "en") {
		translated = original
	}
	static := translated
	if c.lang == "" || strings.EqualFold(c.lang, "en") {
		static = original
	}
	return static, ` data-label-original="` + htmlAttr(original) + `" data-label-translated="` + htmlAttr(translated) + `"`
}

// signalLocalizedText is signalLocalized for arbitrary wording.
func (c *exportChapter) signalLocalizedText(original, translated string) (string, string) {
	if strings.TrimSpace(translated) == "" {
		translated = original
	}
	static := translated
	if c.lang == "" || strings.EqualFold(c.lang, "en") {
		static = original
	}
	return static, ` data-label-original="` + htmlAttr(original) + `" data-label-translated="` + htmlAttr(translated) + `"`
}

// signalJumpHTML renders a real in-document jump to the visible paragraph of a
// claim's evidence, so the drawer's "Jump to source" is a link, not a script.
func signalJumpHTML(chapter *exportChapter, blockID, text string, attrs string) string {
	if strings.TrimSpace(blockID) == "" {
		return ""
	}
	target := "#" + chapter.prefix + "-" + blockID
	return `<a class="dr-signal-jump" href="` + htmlAttr(target) + `" data-jump-target="` + htmlAttr(target) +
		`" data-jump-block="` + htmlAttr(blockID) + `" data-jump-chapter="` + htmlAttr(chapter.prefix) + `"` + attrs + `>` + text + `</a>`
}

// signalModuleRegion resolves the module section a graphic target renders in.
func signalModuleRegion(rendered, prefix, graphicID string) (start, end int, ok bool) {
	anchor := prefix + "-g-" + safeAnchorToken(review.GraphicModuleName(graphicID))
	open := `<section id="` + anchor + `"`
	start = strings.Index(rendered, open)
	if start < 0 {
		return 0, 0, false
	}
	closeAt := strings.Index(rendered[start:], "</section>")
	if closeAt < 0 {
		return 0, 0, false
	}
	return start, start + closeAt, true
}

// insertIntoRegion inserts markup just before a region's end offset.
func insertIntoRegion(rendered string, start, end int, markup string) string {
	if end < start || end > len(rendered) {
		return rendered
	}
	return rendered[:end] + markup + rendered[end:]
}

// wireHighlightSignal adds one shared cross-view highlight key to every element
// that already carries the signal's claim binding, in every view of the chapter.
func wireHighlightSignal(chapter *exportChapter, rendered string, signal review.Signal) string {
	key := strings.TrimSpace(signal.Key)
	if key == "" {
		return rendered
	}
	for _, claimID := range signal.ClaimIDs {
		claimID = strings.TrimSpace(claimID)
		if claimID == "" {
			continue
		}
		needle := `data-claim="` + htmlAttr(claimID) + `"`
		rendered = strings.ReplaceAll(rendered, needle, needle+` data-signal-highlight="`+htmlAttr(key)+`"`)
	}
	return rendered
}

// wireSelectSignal makes every claim-bound mark of the target figure a real
// keyboard target and attaches the localized evidence drawer.
func wireSelectSignal(chapter *exportChapter, rendered string, signal review.Signal, opts ExportOptions) string {
	if opts.NoJS {
		// A static delivery keeps the figure and its faithful table; there is no
		// drawer to open and no dead focus target.
		return rendered
	}
	start, end, ok := signalModuleRegion(rendered, chapter.prefix, signal.Target)
	if !ok {
		return rendered
	}
	region := rendered[start:end]
	labelText, _ := chapter.signalLocalized("evidence")
	for _, claimID := range signal.ClaimIDs {
		claimID = strings.TrimSpace(claimID)
		if claimID == "" {
			continue
		}
		region = wireClaimMarks(region, claimID, signal.ID, labelText)
	}
	region = strings.Replace(region, `<figure class="dr-fig dr-fig-`, `<figure data-signal-select="`+htmlAttr(signal.ID)+`" class="dr-fig dr-fig-`, 1)
	{
		jumpText, _ := chapter.signalLocalized("jump")
		returnText, returnAttrs := chapter.signalLocalized("return")
		closeText, closeAttrs := chapter.signalLocalized("close")
		claimLabel, claimLabelAttrs := chapter.signalLocalized("evidence")
		drawer := `<div class="dr-signal dr-signal-select" data-evidence-drawer="` + htmlAttr(signal.ID) + `" data-signal-select="` + htmlAttr(signal.ID) + `" role="group" aria-label="` + htmlAttr(claimLabel) + `" hidden>` +
			`<p class="dr-signal-eyebrow"` + claimLabelAttrs + `>` + htmlAttr(claimLabel) + `</p>` +
			`<p class="dr-signal-claim" data-evidence-claim></p>` +
			`<blockquote class="dr-signal-excerpt" data-evidence-excerpt></blockquote>` +
			`<div class="dr-signal-actions">` +
			`<a class="dr-button dr-button-soft" data-evidence-jump href="#">` + jumpText + `</a>` +
			`<button type="button" class="dr-button dr-button-ghost" data-evidence-return` + returnAttrs + `>` + returnText + `</button>` +
			`<button type="button" class="dr-button dr-button-ghost" data-evidence-close` + closeAttrs + `>` + closeText + `</button>` +
			`</div></div>`
		// The drawer is appended inside the same module so it stays in reading
		// order and inherits the module's citation context.
		region += drawer
	}
	return rendered[:start] + region + rendered[end:]
}

// selectableMarkClasses are the figure marks that can carry a real 44px hit
// target. A data label, a legend row, or a hairline series is never turned into
// a focus target: it would ship an unreadable earpiece-sized button.
var selectableMarkClasses = []string{"dr-fig-mark", "dr-fig-node", "dr-hotspot", "dr-art-hit"}

// wireClaimMarks makes every claim-bound mark of one claim a keyboard target and
// the anchor of the evidence drawer.
func wireClaimMarks(region, claimID, signalID, label string) string {
	needle := `data-claim="` + htmlAttr(claimID) + `"`
	var out strings.Builder
	out.Grow(len(region))
	rest := region
	for {
		at := strings.Index(rest, needle)
		if at < 0 {
			out.WriteString(rest)
			return out.String()
		}
		out.WriteString(rest[:at])
		tagStart := strings.LastIndex(rest[:at], "<")
		tagEnd := strings.Index(rest[at:], ">")
		if tagStart < 0 || tagEnd < 0 {
			out.WriteString(rest[at:])
			return out.String()
		}
		tagEnd += at
		tag := rest[tagStart:tagEnd]
		out.WriteString(rest[at : at+len(needle)])
		if selectableMark(tag) {
			out.WriteString(` data-claim-id="` + htmlAttr(claimID) + `" data-evidence-target="` + htmlAttr(signalID) + `"` +
				` tabindex="0" role="button" aria-label="` + htmlAttr(label) + `"`)
		}
		rest = rest[at+len(needle):]
	}
}

// selectableMark reports whether one rendered tag is a mark large enough to be a
// real pointer target.
func selectableMark(tag string) bool {
	lower := strings.ToLower(tag)
	for _, class := range selectableMarkClasses {
		if strings.Contains(lower, class) {
			return true
		}
	}
	return false
}

// wireStepSignal turns a Studio steps container into a keyboard- and
// scroll-driven ladder whose frames all stay readable without scripting.
func wireStepSignal(chapter *exportChapter, rendered string, signal review.Signal) string {
	container := `<div class="dr-layout dr-layout-steps" data-layout="` + htmlAttr(signal.Target) + `"`
	at := strings.Index(rendered, container)
	if at < 0 {
		return rendered
	}
	openEnd := strings.Index(rendered[at:], ">")
	if openEnd < 0 {
		return rendered
	}
	openEnd += at
	prevText, _ := chapter.signalLocalizedText("Previous step", "上一步")
	nextText, _ := chapter.signalLocalizedText("Next step", "下一步")
	stepText, _ := chapter.signalLocalized("step")
	var panel strings.Builder
	panel.WriteString(`<div class="dr-signal dr-signal-step" data-signal-step="` + htmlAttr(signal.ID) + `" data-step-count="` + strconv.Itoa(len(signal.Steps)) + `">`)
	panel.WriteString(`<div class="dr-signal-controls" role="group" aria-label="` + htmlAttr(stepText) + `">`)
	panel.WriteString(`<button type="button" class="dr-button dr-button-ghost" data-step-move="-1">` + prevText + `</button>`)
	panel.WriteString(`<button type="button" class="dr-button dr-button-ghost" data-step-move="1">` + nextText + `</button>`)
	panel.WriteString(`<span class="dr-signal-status" data-step-status aria-live="polite">1 / ` + strconv.Itoa(len(signal.Steps)) + `</span>`)
	panel.WriteString(`</div><ol class="dr-step-frames">`)
	for index, step := range signal.Steps {
		label := review.SignalText(chapter.review.Record, chapter.review.Lang, step.Label)
		original := review.SignalText(chapter.review.Record, "en", step.Label)
		static, attrs := chapter.signalLocalizedText(original, label)
		current := "false"
		if index == 0 {
			current = "true"
		}
		panel.WriteString(`<li class="dr-step-frame" data-step-frame="` + strconv.Itoa(index) + `" data-step-active="` + current + `"`)
		if index == 0 {
			panel.WriteString(` aria-current="step"`)
		}
		panel.WriteString(`><span class="dr-step-label"` + attrs + `>` + htmlAttr(static) + `</span>`)
		for _, claimID := range step.ClaimIDs {
			if record, ok := chapter.review.Record.ClaimByID(claimID); ok {
				_, _, blockID := chapter.claimEvidence(record)
				if jump := signalJumpHTML(chapter, blockID, claimWordingText(chapter, record), ""); jump != "" {
					panel.WriteString(`<span class="dr-step-claim">` + jump + `</span>`)
				}
			}
		}
		panel.WriteString(`</li>`)
	}
	panel.WriteString(`</ol></div>`)
	rendered = rendered[:openEnd+1] + panel.String() + rendered[openEnd+1:]
	rendered = strings.Replace(rendered, container, container+` data-signal-step-container="`+htmlAttr(signal.ID)+`"`, 1)
	return rendered
}

// claimWordingText returns the localized claim wording for a static label.
func claimWordingText(chapter *exportChapter, claim review.Claim) string {
	_, translated := claimWording(chapter, claim)
	if chapter.lang == "" || strings.EqualFold(chapter.lang, "en") {
		original, _ := claimWording(chapter, claim)
		return original
	}
	return translated
}

// wirePredictSignal adds the predict-before-reveal interaction. With scripting
// off the recorded answer stays behind a native disclosure.
func wirePredictSignal(chapter *exportChapter, rendered string, signal review.Signal) string {
	start, end, ok := signalModuleRegion(rendered, chapter.prefix, signal.Target)
	if !ok {
		return rendered
	}
	region := rendered[start:end]
	predictText, predictAttrs := chapter.signalLocalized("predict")
	revealText, revealAttrs := chapter.signalLocalized("reveal")
	answerText, answerAttrs := chapter.signalLocalized("source-answer")
	evidence, _ := chapter.review.Record.EvidenceForSignalAnswer(signal.AnswerEvidence)
	answer := strings.TrimSpace(signal.Answer)
	if expression, ok := chapter.review.Record.ExpressionFor(answer); ok {
		answer = review.SignalText(chapter.review.Record, chapter.review.Lang, expression.ID)
	}
	translatedAnswer := answer
	if expression, ok := chapter.review.Record.ExpressionFor(strings.TrimSpace(signal.Answer)); ok {
		translatedAnswer = review.SignalText(chapter.review.Record, chapter.review.Lang, expression.ID)
	}
	originalAnswer := answer
	if expression, ok := chapter.review.Record.ExpressionFor(strings.TrimSpace(signal.Answer)); ok {
		originalAnswer = review.SignalText(chapter.review.Record, "en", expression.ID)
	}
	static, staticAttrs := chapter.signalLocalizedText(originalAnswer, translatedAnswer)
	excerptOriginal, excerptTranslated, blockID := chapter.claimEvidence(review.Claim{Evidence: []string{signal.AnswerEvidence}})
	if excerptOriginal == "" && strings.TrimSpace(evidence.Excerpt) != "" {
		excerptOriginal = strings.TrimSpace(evidence.Excerpt)
		excerptTranslated = excerptOriginal
	}
	staticExcerpt, excerptAttrs := chapter.signalLocalizedText(excerptOriginal, excerptTranslated)
	jumpText, jumpAttrs := chapter.signalLocalized("jump")
	var panel strings.Builder
	panel.WriteString(`<div class="dr-signal dr-signal-predict" data-signal-predict="` + htmlAttr(signal.ID) + `">`)
	panel.WriteString(`<p class="dr-signal-eyebrow"` + predictAttrs + `>` + htmlAttr(predictText) + `</p>`)
	panel.WriteString(`<div class="dr-predict-choices" role="group" aria-label="` + htmlAttr(predictText) + `">`)
	for index, choice := range signal.Choices {
		label := review.SignalText(chapter.review.Record, chapter.review.Lang, choice.Label)
		original := review.SignalText(chapter.review.Record, "en", choice.Label)
		text, attrs := chapter.signalLocalizedText(original, label)
		panel.WriteString(`<button type="button" class="dr-segment" data-predict-choice="` + strconv.Itoa(index) + `" aria-pressed="false"` + attrs + `>` + htmlAttr(text) + `</button>`)
	}
	panel.WriteString(`</div>`)
	panel.WriteString(`<button type="button" class="dr-button" data-predict-reveal` + revealAttrs + `>` + revealText + `</button>`)
	panel.WriteString(`<div class="dr-predict-answer" data-predict-answer hidden>`)
	panel.WriteString(`<p class="dr-signal-eyebrow"` + answerAttrs + `>` + answerText + `</p>`)
	panel.WriteString(`<p class="dr-signal-claim"` + staticAttrs + `>` + htmlAttr(static) + `</p>`)
	if staticExcerpt != "" {
		panel.WriteString(`<blockquote class="dr-signal-excerpt"` + excerptAttrs + `>` + htmlAttr(staticExcerpt) + `</blockquote>`)
	}
	panel.WriteString(signalJumpHTML(chapter, blockID, jumpText, jumpAttrs))
	panel.WriteString(`<p class="dr-signal-status" data-predict-compare aria-live="polite"` +
		` data-label-original="Matches your guess" data-label-translated="与你猜的一致"` +
		` data-label-miss-original="The source records a different answer" data-label-miss-translated="原文记录的是另一个答案"></p>`)
	panel.WriteString(`</div>`)
	// The scripting-off path: the recorded answer is one native disclosure away.
	panel.WriteString(`<details class="dr-signal-static" data-predict-static>`)
	panel.WriteString(`<summary` + revealAttrs + `>` + revealText + `</summary>`)
	panel.WriteString(`<p class="dr-signal-claim"` + staticAttrs + `>` + htmlAttr(static) + `</p>`)
	if staticExcerpt != "" {
		panel.WriteString(`<blockquote class="dr-signal-excerpt"` + excerptAttrs + `>` + htmlAttr(staticExcerpt) + `</blockquote>`)
	}
	panel.WriteString(signalJumpHTML(chapter, blockID, jumpText, jumpAttrs))
	panel.WriteString(`</details>`)
	panel.WriteString(`</div>`)
	region += panel.String()
	rendered = rendered[:start] + region + rendered[end:]
	return rendered
}

// wireTableSignal enables deterministic client-side sorting/filtering on a
// table that the review layer has already proven comparable.
func wireTableSignal(chapter *exportChapter, rendered string, signal review.Signal, opts ExportOptions) string {
	needle := `data-dr-table="` + htmlAttr(signal.Target) + `"`
	at := strings.Index(rendered, needle)
	if at < 0 {
		return rendered
	}
	tableOpen := strings.LastIndex(rendered[:at], "<table")
	if tableOpen < 0 {
		return rendered
	}
	openEnd := strings.Index(rendered[tableOpen:], ">")
	if openEnd < 0 {
		return rendered
	}
	openEnd += tableOpen
	attribute := ` data-signal-sort="` + htmlAttr(signal.ID) + `"`
	if strings.EqualFold(strings.TrimSpace(signal.Kind), review.SignalFilter) {
		attribute = ` data-signal-filter="` + htmlAttr(signal.ID) + `"`
	}
	rendered = rendered[:openEnd] + attribute + rendered[openEnd:]
	if opts.NoJS {
		return rendered
	}
	// Sort/filter affordances are keyboard reachable only while scripting is on;
	// with scripting off the table stays a plain, fully readable table.
	headEnd := strings.Index(rendered[openEnd:], "</thead>")
	if headEnd < 0 {
		return rendered
	}
	head := rendered[openEnd : openEnd+headEnd]
	if !strings.Contains(head, "data-sort-key") {
		return rendered
	}
	sortText, sortAttrs := chapter.signalLocalized("sort")
	updated := strings.ReplaceAll(head, `<th scope="col" data-sort-key="`, `<th scope="col" tabindex="0" role="button" aria-label="`+htmlAttr(sortText)+`"`+sortAttrs+` data-sort-key="`)
	rendered = rendered[:openEnd] + updated + rendered[openEnd+headEnd:]
	filterText, filterAttrs := chapter.signalLocalized("filter")
	wrap := strings.LastIndex(rendered[:tableOpen], `<div class="dr-fig-table-wrap">`)
	if wrap >= 0 {
		control := `<div class="dr-signal dr-signal-filter"><label class="dr-label" for="` + htmlAttr(signal.ID) + `-filter"` + filterAttrs + `>` + filterText + `</label>` +
			`<input type="search" id="` + htmlAttr(signal.ID) + `-filter" data-signal-filter-input="` + htmlAttr(signal.ID) + `" autocomplete="off" placeholder="` + htmlAttr(filterText) + `"></div>`
		rendered = rendered[:wrap] + control + rendered[wrap:]
	}
	return rendered
}

// wireVoiceSignal renders the editorial-voice filter. Every voice keeps its
// quote cards, so nothing disappears from a --no-js reading.
func wireVoiceSignal(chapter *exportChapter, rendered string, signal review.Signal) string {
	if strings.TrimSpace(signal.Target) != "" {
		if _, end, ok := signalModuleRegion(rendered, chapter.prefix, signal.Target); ok {
			return rendered[:end] + chapter.voicePanel(signal) + rendered[end:]
		}
	}
	// Chapter-wide voice filter: appended at the end of the chapter body.
	return rendered + chapter.voicePanel(signal)
}

func (c *exportChapter) voicePanel(signal review.Signal) string {
	allText, allAttrs := c.signalLocalized("all-voices")
	var panel strings.Builder
	panel.WriteString(`<div class="dr-signal dr-signal-voice" data-signal-voice="` + htmlAttr(signal.ID) + `" data-voice-filter="all">`)
	panel.WriteString(`<div class="dr-signal-controls" role="group" aria-label="` + htmlAttr(allText) + `">`)
	panel.WriteString(`<button type="button" class="dr-segment" data-voice-target="all" aria-pressed="true"` + allAttrs + `>` + allText + `</button>`)
	for _, voice := range signal.Voices {
		label := review.SignalText(c.review.Record, c.review.Lang, voice.Label)
		original := review.SignalText(c.review.Record, "en", voice.Label)
		static, attrs := c.signalLocalizedText(original, label)
		panel.WriteString(`<button type="button" class="dr-segment" data-voice-target="` + htmlAttr(voice.ID) + `" aria-pressed="false" data-voice-direct="` + strconv.FormatBool(voice.Direct) + `"` + attrs + `>` + htmlAttr(static) + `</button>`)
	}
	panel.WriteString(`</div><ul class="dr-voice-list">`)
	for _, voice := range signal.Voices {
		for _, claimID := range voice.ClaimIDs {
			claim, ok := c.review.Record.ClaimByID(claimID)
			if !ok {
				continue
			}
			_, _, blockID := c.claimEvidence(claim)
			text := claimWordingText(c, claim)
			jumpText, jumpAttrs := c.signalLocalized("jump")
			panel.WriteString(`<li class="dr-voice-item" data-voice-item="` + htmlAttr(voice.ID) + `" data-voice-active="true" data-claim="` + htmlAttr(claim.ID) + `">`)
			panel.WriteString(`<blockquote class="dr-voice-quote">` + htmlAttr(text) + `</blockquote>`)
			if jump := signalJumpHTML(c, blockID, jumpText, jumpAttrs); jump != "" {
				panel.WriteString(jump)
			}
			panel.WriteString(`</li>`)
		}
	}
	panel.WriteString(`</ul></div>`)
	return panel.String()
}

// wireScenarioSignal renders the exact reported assumption variants.
func wireScenarioSignal(chapter *exportChapter, rendered string, signal review.Signal) string {
	_, end, ok := signalModuleRegion(rendered, chapter.prefix, signal.Target)
	if !ok {
		return rendered
	}
	scenarioText, scenarioAttrs := chapter.signalLocalized("scenario")
	var panel strings.Builder
	panel.WriteString(`<div class="dr-signal dr-signal-scenario" data-signal-scenario="` + htmlAttr(signal.ID) + `">`)
	panel.WriteString(`<p class="dr-signal-eyebrow"` + scenarioAttrs + `>` + htmlAttr(scenarioText) + `</p>`)
	panel.WriteString(`<div class="dr-signal-controls" role="group" aria-label="` + htmlAttr(scenarioText) + `">`)
	for index, scenario := range signal.Scenarios {
		label := review.SignalText(chapter.review.Record, chapter.review.Lang, scenario.Label)
		original := review.SignalText(chapter.review.Record, "en", scenario.Label)
		static, attrs := chapter.signalLocalizedText(original, label)
		pressed := "false"
		if index == 0 {
			pressed = "true"
		}
		panel.WriteString(`<button type="button" class="dr-segment" data-scenario-option="` + strconv.Itoa(index) + `" aria-pressed="` + pressed + `"` + attrs + `>` + htmlAttr(static) + `</button>`)
	}
	panel.WriteString(`</div><div class="dr-scenario-frames">`)
	for index, scenario := range signal.Scenarios {
		active := "false"
		if index == 0 {
			active = "true"
		}
		panel.WriteString(`<div class="dr-scenario-frame" data-scenario-frame="` + strconv.Itoa(index) + `" data-scenario-active="` + active + `">`)
		if value := strings.TrimSpace(scenario.Value); value != "" {
			panel.WriteString(`<p class="dr-scenario-value dr-tabular">` + htmlAttr(value) + `</p>`)
		}
		for _, claimID := range scenario.ClaimIDs {
			claim, ok := chapter.review.Record.ClaimByID(claimID)
			if !ok {
				continue
			}
			_, _, blockID := chapter.claimEvidence(claim)
			jumpText, jumpAttrs := chapter.signalLocalized("jump")
			panel.WriteString(`<p class="dr-signal-claim">` + htmlAttr(claimWordingText(chapter, claim)) + ` ` + signalJumpHTML(chapter, blockID, jumpText, jumpAttrs) + `</p>`)
		}
		panel.WriteString(`</div>`)
	}
	panel.WriteString(`</div></div>`)
	rendered = rendered[:end] + panel.String() + rendered[end:]
	return rendered
}

// wireProbeSignal renders the discrete probe stops. A stop the source never
// reports says so; it is never interpolated.
func wireProbeSignal(chapter *exportChapter, rendered string, signal review.Signal) string {
	_, end, ok := signalModuleRegion(rendered, chapter.prefix, signal.Target)
	if !ok {
		return rendered
	}
	probeText, probeAttrs := chapter.signalLocalized("probe")
	unreportedText, unreportedAttrs := chapter.signalLocalized("unreported")
	_, reportedAttrs := chapter.signalLocalized("reported")
	var panel strings.Builder
	panel.WriteString(`<div class="dr-signal dr-signal-probe" data-signal-probe="` + htmlAttr(signal.ID) + `" data-probe-count="` + strconv.Itoa(len(signal.Probes)) + `">`)
	panel.WriteString(`<p class="dr-signal-eyebrow"` + probeAttrs + `>` + htmlAttr(probeText) + `</p>`)
	panel.WriteString(`<div class="dr-signal-controls" role="group" aria-label="` + htmlAttr(probeText) + `">`)
	for index, probe := range signal.Probes {
		label := review.SignalText(chapter.review.Record, chapter.review.Lang, probe.Label)
		original := review.SignalText(chapter.review.Record, "en", probe.Label)
		if strings.TrimSpace(label) == "" {
			label, original = probe.X, probe.X
		}
		static, attrs := chapter.signalLocalizedText(original, label)
		pressed := "false"
		if index == 0 {
			pressed = "true"
		}
		panel.WriteString(`<button type="button" class="dr-segment" data-probe-target="` + strconv.Itoa(index) + `" aria-pressed="` + pressed + `"` + attrs + `>` + htmlAttr(static) + `</button>`)
	}
	panel.WriteString(`</div><div class="dr-probe-frames">`)
	reported := map[string]string{}
	if graphic, ok := chapter.review.Record.GraphicByID(signal.Target); ok && graphic.Plot != nil {
		for _, series := range graphic.Plot.Series {
			for _, point := range series.Points {
				if point.Y == nil || point.Unreported {
					continue
				}
				reported[strings.TrimSpace(point.X)] = strconv.FormatFloat(*point.Y, 'f', -1, 64)
			}
		}
	}
	for index, probe := range signal.Probes {
		active := "false"
		if index == 0 {
			active = "true"
		}
		panel.WriteString(`<div class="dr-probe-frame" data-probe-frame="` + strconv.Itoa(index) + `" data-probe-active="` + active + `">`)
		if probe.Reported {
			value := reported[strings.TrimSpace(probe.X)]
			if value == "" {
				value = probe.X
			}
			panel.WriteString(`<p class="dr-probe-value dr-tabular"` + reportedAttrs + `>` + htmlAttr(value) + `</p>`)
		} else {
			panel.WriteString(`<p class="dr-probe-value dr-probe-unreported"` + unreportedAttrs + `>` + htmlAttr(unreportedText) + `</p>`)
		}
		if claim, ok := chapter.review.Record.ClaimByID(probe.ClaimID); ok {
			_, _, blockID := chapter.claimEvidence(claim)
			jumpText, jumpAttrs := chapter.signalLocalized("jump")
			panel.WriteString(`<p class="dr-signal-claim">` + htmlAttr(claimWordingText(chapter, claim)) + ` ` + signalJumpHTML(chapter, blockID, jumpText, jumpAttrs) + `</p>`)
		}
		panel.WriteString(`</div>`)
	}
	panel.WriteString(`</div></div>`)
	rendered = rendered[:end] + panel.String() + rendered[end:]
	return rendered
}
