package view

import (
	"fmt"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"deepread/internal/bundle"
	"deepread/internal/genuikit"
	"deepread/internal/markdown"
	"deepread/internal/openuilang"
)

// ValidationError is a structured rejection (CLI exit code 3) with actionable
// repair guidance for the host Agent.
type ValidationError struct {
	Code      string `json:"code"`
	Statement string `json:"statement,omitempty"`
	Path      string `json:"path,omitempty"`
	Message   string `json:"message"`
	Hint      string `json:"hint,omitempty"`
}

func (e *ValidationError) Error() string {
	if e.Statement != "" {
		return fmt.Sprintf("%s (%s): %s", e.Code, e.Statement, e.Message)
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

// ValidationErrors groups the publication-blocking rejections of one formal
// delivery. A formal export reports the whole repair surface (every banned
// table, in every module) instead of stopping at the first offender.
type ValidationErrors struct {
	Errors []*ValidationError
}

func (e *ValidationErrors) Error() string {
	if e == nil || len(e.Errors) == 0 {
		return "validation failed"
	}
	parts := make([]string, 0, len(e.Errors))
	for _, validationErr := range e.Errors {
		parts = append(parts, validationErr.Error())
	}
	return strings.Join(parts, "; ")
}

// Unwrap exposes every rejection to errors.Is/errors.As callers.
func (e *ValidationErrors) Unwrap() []error {
	if e == nil {
		return nil
	}
	out := make([]error, 0, len(e.Errors))
	for _, validationErr := range e.Errors {
		out = append(out, validationErr)
	}
	return out
}

// ValidationWarning records a permitted but noteworthy structural fallback.
type ValidationWarning struct {
	Code      string `json:"code"`
	Statement string `json:"statement,omitempty"`
	Message   string `json:"message"`
}

var bannedTitles = map[string]bool{
	"summary":           true,
	"executive summary": true,
	"key takeaways":     true,
	"takeaways":         true,
	"tl;dr":             true,
	"tldr":              true,
	"highlights":        true,
	"overview":          true,
	"要点":                true,
	"核心要点":              true,
	"总结":                true,
	"摘要":                true,
	"全文总结":              true,
}

var rootColItemsRe = regexp.MustCompile(`^root\s*=\s*Col\s*\(\s*\[([^\]]*)\]\s*\)\s*$`)
var safeSVGPathRe = regexp.MustCompile(`^[MmLlHhVvCcSsQqTtAaZz0-9eE.,+\-\s]*$`)
var latinWordRe = regexp.MustCompile(`[A-Za-z]+(?:['’\-][A-Za-z]+)*`)

// SourceSpec is the validation-facing name for Mark Go Go's SourceRef.
type SourceSpec = SourceRef

// ValidatedSourceRef binds one source ID to its resolved live section.
type ValidatedSourceRef struct {
	SourceID string
	Section  markdown.Section
}

// ValidatedModule records one verified Source statement. SourceID and Section
// mirror the first entry in Sections for v0.2 callers.
type ValidatedModule struct {
	Statement string
	SourceID  string
	Section   markdown.Section
	ShortCode string
	Sections  []ValidatedSourceRef
	// Skeleton is the module's ordered structural medium fingerprint. It is the
	// monotony guardrail's unit and the cross-chapter collision fingerprint.
	Skeleton string
}

// ValidationResult captures the verified statements, stamped sources, and module list.
type ValidationResult struct {
	Statements []string
	Sources    map[string]SourceRef
	Modules    []ValidatedModule
	Root       *openuilang.Element
	Warnings   []ValidationWarning
}

// ValidateOptions selects structural compatibility and opt-in editorial gates.
type ValidateOptions struct {
	Profile         string // canvas (default) | margin
	TargetLang      string
	Mode            string // original | translated | bilingual
	StrictEditorial bool
	// FormalDelivery restricts strict editorial enforcement to the rules that
	// block publication (banned generic tables, cliché titles, untranslated
	// canvas) and leaves the write-time scaffolding heuristic
	// (PROSE_WRAPPER_REJECTED) to `write`/`patch`. Formal export and
	// `deepread verify` always set it; only an explicit --compat-upstream
	// export may relax it.
	FormalDelivery bool
	// LayoutAware marks a canvas compiled from a reviewed record that carries
	// Studio layout containers (opener, spread, margin, split, steps). Such a
	// canvas is composed as editorial containers around claim-bound blocks, so
	// the single-column card-stack monotony rules and the module budget would
	// reject a legitimate design; the per-container structure is instead
	// validated by the reviewed record's own layout contract.
	LayoutAware bool
}

// ValidateStrict preserves the v0.2 margin validator for existing callers.
func ValidateStrict(docRaw string, statementsText string, rawSources map[string]SourceRef) (*ValidationResult, error) {
	result, err := ValidateWithOptions("", []byte(docRaw), SplitStatementStrings(statementsText), rawSources, ValidateOptions{
		Profile:         bundle.ProfileMargin,
		StrictEditorial: true,
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

// ValidateWithOptions validates already-split OpenUI statements against docBytes.
// docPath is retained in the API for caller context; validation never reads disk.
func ValidateWithOptions(docPath string, docBytes []byte, stmts []string, sourceMap map[string]SourceSpec, opts ValidateOptions) (ValidationResult, error) {
	_ = docPath
	profile, err := normalizeProfile(opts.Profile)
	if err != nil {
		return ValidationResult{}, err
	}
	opts.Profile = profile
	statements := SplitStatementStrings(strings.Join(stmts, "\n"))
	return validateProgram(string(docBytes), statements, sourceMap, opts)
}

// ValidateForExport runs structural, OpenUI, source-resolution, and security
// checks without editorial heuristics, so upstream Mark Go Go views export.
// It is the explicit compatibility entry point behind --compat-upstream and is
// never reached by a formal delivery.
func ValidateForExport(docPath string, docBytes []byte, stmts []string, sourceMap map[string]SourceSpec, profile string) (ValidationResult, error) {
	return ValidateWithOptions(docPath, docBytes, stmts, sourceMap, ValidateOptions{Profile: profile, StrictEditorial: false})
}

// ValidateForDelivery is the formal export gate. It applies the publication
// scope of the editorial rules: a formal delivery can never publish a banned
// generic key-value table, a cliché summary title, or an untranslated canvas.
// It is the default for `deepread export` and `deepread verify`; a legacy or
// upstream bundle must opt in to ValidateForExport with --compat-upstream.
func ValidateForDelivery(docPath string, docBytes []byte, stmts []string, sourceMap map[string]SourceSpec, profile, targetLang, mode string) (ValidationResult, error) {
	return ValidateForDeliveryWithOptions(docPath, docBytes, stmts, sourceMap, profile, targetLang, mode, false)
}

// ValidateForDeliveryWithOptions is ValidateForDelivery with the reviewed-layout
// scope: a chapter compiled from a record carrying Studio layout containers is
// judged by the delivery rules of its own containers instead of the
// single-column card-stack monotony rules.
func ValidateForDeliveryWithOptions(docPath string, docBytes []byte, stmts []string, sourceMap map[string]SourceSpec, profile, targetLang, mode string, layoutAware bool) (ValidationResult, error) {
	return ValidateWithOptions(docPath, docBytes, stmts, sourceMap, ValidateOptions{
		Profile:         profile,
		TargetLang:      targetLang,
		Mode:            mode,
		StrictEditorial: true,
		FormalDelivery:  true,
		LayoutAware:     layoutAware,
	})
}

func normalizeProfile(profile string) (string, error) {
	if strings.TrimSpace(profile) == "" {
		return bundle.ProfileCanvas, nil
	}
	profile = strings.TrimSpace(profile)
	if profile != bundle.ProfileCanvas && profile != bundle.ProfileMargin {
		return "", &ValidationError{Code: "INVALID_PROFILE", Path: "/profile", Message: fmt.Sprintf("unknown view profile %q", profile), Hint: "Use canvas or margin."}
	}
	return profile, nil
}

type validationSectionKey struct {
	norm string
	occ  int
}

type sourceModule struct {
	module  ValidatedModule
	element *openuilang.Element
}

func validateProgram(docRaw string, stmts []string, rawSources map[string]SourceRef, opts ValidateOptions) (ValidationResult, error) {
	empty := ValidationResult{}
	if len(stmts) == 0 {
		return empty, &ValidationError{
			Code:    "EMPTY_STATEMENTS",
			Path:    "/statements",
			Message: "statements cannot be empty; use `root = Col([])` for a zero-module view",
			Hint:    "Provide at least `root = Col([])`.",
		}
	}

	stmtByName := make(map[string]string, len(stmts))
	for _, statement := range stmts {
		names := openuilang.Names(statement)
		if len(names) != 1 {
			return empty, &ValidationError{Code: "INVALID_STATEMENT", Path: "/statements", Message: fmt.Sprintf("invalid statement: %q", statement), Hint: "Write one `name = Component(...)` assignment per statement."}
		}
		if _, duplicate := stmtByName[names[0]]; duplicate {
			return empty, &ValidationError{Code: "DUPLICATE_STATEMENT", Statement: names[0], Message: fmt.Sprintf("statement %q is defined more than once", names[0]), Hint: "Give each statement a unique name."}
		}
		stmtByName[names[0]] = statement
	}
	rootStatement, hasRoot := stmtByName["root"]
	if !hasRoot {
		return empty, &ValidationError{Code: "NO_ROOT", Path: "/root", Message: "missing root statement", Hint: "Start with `root = Col([mod1, mod2])` or `root = Col([])`."}
	}

	var rootRefs []string
	if opts.Profile == bundle.ProfileMargin {
		var err error
		rootRefs, err = marginRootReferences(rootStatement)
		if err != nil {
			return empty, err
		}
		maxModules := 4
		if len(strings.Fields(docRaw)) > 6000 {
			maxModules = 6
		}
		if len(rootRefs) > maxModules {
			return empty, &ValidationError{Code: "TOO_MANY_MODULES", Statement: "root", Message: fmt.Sprintf("%d modules exceeds sparse budget limit %d", len(rootRefs), maxModules), Hint: "Keep only the highest-leverage cognitive scaffolds (typically 0 to 4)."}
		}
	}

	lib, err := genuikit.Library()
	if err != nil {
		return empty, err
	}
	program := lib.Parse(strings.Join(stmts, "\n"))
	session := openuilang.NewSession()
	session.Load(program)
	root, problems := session.Render()
	for _, problem := range append(program.Errors, problems...) {
		return empty, &ValidationError{Code: "OPENUI_ERROR", Statement: problem.StatementID, Path: problem.Path, Message: problem.Message, Hint: "Fix the syntax, argument types, or component properties so zero errors remain."}
	}
	if len(program.Unresolved) > 0 {
		return empty, &ValidationError{Code: "UNRESOLVED_IDENTIFIER", Message: fmt.Sprintf("unresolved identifier(s): %s", strings.Join(program.Unresolved, ", ")), Hint: "Define every referenced statement or remove unused references."}
	}
	if root == nil || root.Type != "Col" {
		return empty, &ValidationError{Code: "INVALID_ROOT", Statement: "root", Message: "root did not evaluate to Col"}
	}

	sections := markdown.ExtractSections(docRaw)
	sectionByKey := make(map[validationSectionKey]markdown.Section, len(sections))
	hasDeepSection := false
	for _, section := range sections {
		sectionByKey[validationSectionKey{markdown.NormalizeHeadingText(section.Heading), section.Occurrence}] = section
		if section.Level >= 2 {
			hasDeepSection = true
		}
	}
	resolver := sourceResolver{
		rawSources:     rawSources,
		sectionByKey:   sectionByKey,
		hasDeepSection: hasDeepSection,
		stampedSources: map[string]SourceRef{},
	}

	if opts.Profile == bundle.ProfileMargin {
		return validateMarginRoot(root, rootRefs, stmtByName, stmts, &resolver, opts)
	}
	return validateCanvasRoot(root, stmts, &resolver, opts, len(strings.Fields(docRaw)))
}

func marginRootReferences(rootStatement string) ([]string, error) {
	match := rootColItemsRe.FindStringSubmatch(strings.TrimSpace(rootStatement))
	if match == nil {
		return nil, &ValidationError{Code: "INVALID_ROOT_TOPOLOGY", Statement: "root", Message: "root must be `root = Col([stmt1, stmt2, ...])` referencing only named top-level Source statements", Hint: "Put each Source in its own named statement (e.g. `capex = Source([\"s1\"], [...])`) and reference it in `root = Col([capex])`."}
	}
	var refs []string
	if inner := strings.TrimSpace(match[1]); inner != "" {
		for _, part := range strings.Split(inner, ",") {
			ref := strings.TrimSpace(part)
			if ref == "" || strings.ContainsAny(ref, "()[]{}\"' \t") {
				return nil, &ValidationError{Code: "INVALID_ROOT_CHILD", Statement: "root", Message: fmt.Sprintf("root child %q must be a named statement identifier, not an inline expression", ref), Hint: "Define each module as its own named statement and list its name in `root = Col([...])`."}
			}
			refs = append(refs, ref)
		}
	}
	return refs, nil
}

type sourceResolver struct {
	rawSources     map[string]SourceRef
	sectionByKey   map[validationSectionKey]markdown.Section
	hasDeepSection bool
	stampedSources map[string]SourceRef
	warnings       []ValidationWarning
}

func (r *sourceResolver) resolve(element *openuilang.Element, profile string) (ValidatedModule, error) {
	statement := element.StatementID
	rawIDs, _ := element.Props.Values["sources"].([]any)
	if profile == bundle.ProfileMargin && len(rawIDs) != 1 {
		return ValidatedModule{}, &ValidationError{Code: "SINGLE_SOURCE_REQUIRED", Statement: statement, Message: fmt.Sprintf("Source %q must cite exactly 1 source id (got %d)", statement, len(rawIDs)), Hint: "Attach each module to one specific non-H1 section so it interleaves unambiguously."}
	}
	if len(rawIDs) == 0 {
		return ValidatedModule{}, &ValidationError{Code: "SOURCE_REQUIRED", Statement: statement, Message: "Source must cite at least one source id"}
	}
	module := ValidatedModule{Statement: statement, Sections: make([]ValidatedSourceRef, 0, len(rawIDs))}
	for _, rawID := range rawIDs {
		sourceID, ok := rawID.(string)
		if !ok || strings.TrimSpace(sourceID) == "" {
			return ValidatedModule{}, &ValidationError{Code: "INVALID_SOURCE_ID", Statement: statement, Message: "Source id must be a non-empty string"}
		}
		target, exists := r.rawSources[sourceID]
		if !exists {
			return ValidatedModule{}, &ValidationError{Code: "MISSING_SOURCE_MAPPING", Statement: statement, Path: "/sources/" + sourceID, Message: fmt.Sprintf("source id %q is not mapped to any document section", sourceID), Hint: fmt.Sprintf("Pass `--source %s=\"Exact Heading\"#1`.", sourceID)}
		}
		occurrence := target.Occurrence
		if occurrence < 1 {
			occurrence = 1
		}
		key := validationSectionKey{markdown.NormalizeHeadingText(target.Heading), occurrence}
		section, found := r.sectionByKey[key]
		if !found {
			return ValidatedModule{}, &ValidationError{Code: "UNKNOWN_SECTION", Statement: statement, Path: "/sources/" + sourceID, Message: fmt.Sprintf("section %q (occurrence %d) does not exist in document", target.Heading, occurrence), Hint: "Run `deepread inspect <doc.md>` to check exact headings, or run `deepread prepare` if the document has no H2 sections."}
		}
		if section.Level == 1 {
			if profile == bundle.ProfileMargin || r.hasDeepSection {
				return ValidatedModule{}, &ValidationError{Code: "H1_SOURCE_FORBIDDEN", Statement: statement, Path: "/sources/" + sourceID, Message: fmt.Sprintf("section %q is an H1 covering the whole document and cannot be cited as a module anchor", section.Heading), Hint: "Cite an H2/H3 section, or run `deepread prepare` to add synthetic H2 anchors."}
			}
			r.warnings = append(r.warnings, ValidationWarning{Code: "H1_SOURCE_ALLOWED", Statement: statement, Message: fmt.Sprintf("H1 %q is cited because the document has no H2+ sections", section.Heading)})
		}
		r.stampedSources[sourceID] = SourceRef{Heading: section.Heading, Occurrence: section.Occurrence, Hash: section.Hash}
		module.Sections = append(module.Sections, ValidatedSourceRef{SourceID: sourceID, Section: section})
	}
	module.SourceID = module.Sections[0].SourceID
	module.Section = module.Sections[0].Section
	return module, nil
}

func validateMarginRoot(root *openuilang.Element, rootRefs []string, stmtByName map[string]string, stmts []string, resolver *sourceResolver, opts ValidateOptions) (ValidationResult, error) {
	empty := ValidationResult{}
	children, _ := root.Props.Values["children"].([]any)
	if len(children) != len(rootRefs) {
		return empty, &ValidationError{Code: "INVALID_ROOT_CHILDREN", Statement: "root", Message: fmt.Sprintf("root evaluated to %d children, expected %d", len(children), len(rootRefs))}
	}
	usedSections := map[validationSectionKey]string{}
	modules := make([]ValidatedModule, 0, len(rootRefs))
	for index, refName := range rootRefs {
		element, ok := children[index].(*openuilang.Element)
		if !ok || element == nil || element.Type != "Source" || !isDirectSourceAssignment(stmtByName[refName], refName) {
			return empty, &ValidationError{Code: "TOP_LEVEL_MUST_BE_SOURCE", Statement: refName, Message: fmt.Sprintf("root child %q must directly define a single `Source(...)` call", refName), Hint: fmt.Sprintf("Write `%s = Source([\"srcId\"], [...])` directly.", refName)}
		}
		module, err := resolver.resolve(element, bundle.ProfileMargin)
		if err != nil {
			return empty, err
		}
		key := validationSectionKey{markdown.NormalizeHeadingText(module.Section.Heading), module.Section.Occurrence}
		if previous, duplicate := usedSections[key]; duplicate {
			return empty, &ValidationError{Code: "DUPLICATE_SECTION_MODULE", Statement: refName, Message: fmt.Sprintf("section %q (occurrence %d) already has module %q; max 1 module per section", module.Section.Heading, module.Section.Occurrence, previous), Hint: "Merge into one focused scaffold or keep only the strongest intervention for this section."}
		}
		usedSections[key] = refName

		hasStructural := false
		if err := walkModuleSubtree(refName, element.Props.Values["children"], &hasStructural, opts.StrictEditorial); err != nil {
			return empty, err
		}
		if opts.StrictEditorial && !opts.FormalDelivery && !hasStructural {
			return empty, &ValidationError{Code: "PROSE_ONLY_SUMMARY_REJECTED", Statement: refName, Message: fmt.Sprintf("module %q contains only text/bullet elements and no structural cognitive primitive", refName), Hint: "Include at least one `Table`, `Chart` (bar/line), `Quote`, or `List` with `timeline=true`, or drop this module if prose alone is sufficient."}
		}
		modules = append(modules, module)
	}
	if err := walkOpenUI(root, func(element *openuilang.Element) error { return validateElementSecurity(element) }); err != nil {
		return empty, err
	}
	if opts.FormalDelivery {
		// The margin profile is a legacy reading face but a formal delivery may
		// still not publish a banned generic key-value dump.
		if err := walkOpenUI(root, func(element *openuilang.Element) error {
			if element.Type == "Table" {
				return validateGenericTablePair(element)
			}
			return nil
		}); err != nil {
			return empty, err
		}
	}
	return ValidationResult{Statements: stmts, Sources: resolver.stampedSources, Modules: modules, Root: root, Warnings: resolver.warnings}, nil
}

func validateCanvasRoot(root *openuilang.Element, stmts []string, resolver *sourceResolver, opts ValidateOptions, words int) (ValidationResult, error) {
	empty := ValidationResult{}
	allowed := map[string]bool{}
	for _, name := range genuikit.ComponentNames() {
		allowed[name] = true
	}
	publication := opts.StrictEditorial || opts.FormalDelivery
	var tableErrors []*ValidationError
	tableErrorStatements := map[string]bool{}
	var sourceModules []sourceModule
	err := walkOpenUI(root, func(element *openuilang.Element) error {
		if !allowed[element.Type] {
			return &ValidationError{Code: "DISALLOWED_COMPONENT", Statement: element.StatementID, Message: fmt.Sprintf("component %q is outside the OpenUI v3 catalog", element.Type)}
		}
		if err := validateElementSecurity(element); err != nil {
			return err
		}
		if publication && element.Type == "Title" {
			if err := validateTitle(element); err != nil {
				return err
			}
		}
		if publication && element.Type == "Table" {
			if err := validateGenericTablePair(element); err != nil {
				if !opts.FormalDelivery {
					return err
				}
				if typed, ok := err.(*ValidationError); ok {
					tableErrors = append(tableErrors, typed)
					tableErrorStatements[typed.Statement] = true
				}
			}
		}
		if element.Type == "Source" {
			module, err := resolver.resolve(element, bundle.ProfileCanvas)
			if err != nil {
				return err
			}
			module.Skeleton = SkeletonKey(ModuleSkeleton(element))
			sourceModules = append(sourceModules, sourceModule{module: module, element: element})
		}
		return nil
	})
	if err != nil {
		return empty, err
	}
	maxModules := 8
	if words > 2500 {
		maxModules = 12
	}
	if opts.LayoutAware {
		// A Studio layout container cell is its own module (a margin rail, a
		// split pane, a step ladder stage), so the single-column budget does not
		// apply; the reviewed record's layout contract bounds the real count.
		maxModules = 24
	}
	if len(sourceModules) > maxModules {
		return empty, &ValidationError{Code: "TOO_MANY_MODULES", Statement: "root", Message: fmt.Sprintf("%d Source modules exceeds canvas budget %d", len(sourceModules), maxModules), Hint: "Keep only high-leverage cognitive scaffolds and combine cross-section synthesis narrowly."}
	}
	modules := make([]ValidatedModule, 0, len(sourceModules))
	for _, source := range sourceModules {
		modules = append(modules, source.module)
		if publication && !tableErrorStatements[source.module.Statement] {
			if err := validateSoleGenericTable(source.element); err != nil {
				if !opts.FormalDelivery {
					return empty, err
				}
				if typed, ok := err.(*ValidationError); ok {
					tableErrors = append(tableErrors, typed)
					tableErrorStatements[typed.Statement] = true
				}
			}
		}
		// Wrapping prose in a Card/Text box stays a write-time heuristic: a
		// delivery may legitimately cite one claim from a text-only module.
		if opts.StrictEditorial && !opts.FormalDelivery {
			if err := validateSubstantiveMedium(source.element); err != nil {
				return empty, err
			}
		}
	}
	if len(tableErrors) > 0 {
		return empty, &ValidationErrors{Errors: tableErrors}
	}
	if publication {
		if !opts.LayoutAware {
			if err := validateMonotoneView(sourceModules); err != nil {
				return empty, err
			}
		}
		if err := validateTranslatedCanvas(root, opts); err != nil {
			return empty, err
		}
	}
	return ValidationResult{Statements: stmts, Sources: resolver.stampedSources, Modules: modules, Root: root, Warnings: resolver.warnings}, nil
}

// isDirectSourceAssignment reports whether stmt is strictly `<name> = Source(...)`
// with nothing following the matching closing parenthesis.
func isDirectSourceAssignment(stmt, name string) bool {
	trimmed := strings.TrimSpace(stmt)
	prefixRe := regexp.MustCompile(`^` + regexp.QuoteMeta(name) + `\s*=\s*Source\s*\(`)
	location := prefixRe.FindStringIndex(trimmed)
	if location == nil {
		return false
	}
	depth := 1
	var inString byte
	escaped := false
	for index := location[1]; index < len(trimmed); index++ {
		char := trimmed[index]
		if escaped {
			escaped = false
			continue
		}
		if inString != 0 {
			if char == '\\' {
				escaped = true
			} else if char == inString {
				inString = 0
			}
			continue
		}
		switch char {
		case '"', '\'':
			inString = char
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return strings.TrimSpace(trimmed[index+1:]) == ""
			}
		}
	}
	return false
}

func walkModuleSubtree(statement string, value any, hasStructural *bool, strictEditorial bool) error {
	switch typed := value.(type) {
	case []any:
		for _, item := range typed {
			if err := walkModuleSubtree(statement, item, hasStructural, strictEditorial); err != nil {
				return err
			}
		}
	case *openuilang.Object:
		if typed == nil {
			return nil
		}
		for _, key := range typed.Keys {
			if err := walkModuleSubtree(statement, typed.Values[key], hasStructural, strictEditorial); err != nil {
				return err
			}
		}
	case *openuilang.Element:
		if typed == nil {
			return nil
		}
		if typed.Type == "Source" {
			return &ValidationError{Code: "NESTED_SOURCE_FORBIDDEN", Statement: statement, Message: "nested Source elements are forbidden", Hint: "Keep Source strictly at top level under root."}
		}
		if !AllowedComponents[typed.Type] {
			return &ValidationError{Code: "DISALLOWED_COMPONENT", Statement: statement, Message: fmt.Sprintf("component %q is outside DeepRead's 10-primitive reading whitelist", typed.Type), Hint: "Run `deepread catalog --profile margin` to see allowed static reading primitives."}
		}
		switch typed.Type {
		case "Table", "Quote":
			*hasStructural = true
		case "Chart":
			chartType, _ := typed.Props.Values["type"].(string)
			if !AllowedChartTypes[chartType] {
				return &ValidationError{Code: "DISALLOWED_CHART_TYPE", Statement: statement, Message: fmt.Sprintf("Chart type %q is not supported in margin (allowed: bar, line)", chartType), Hint: "Use `Chart(\"bar\", ...)` or `Chart(\"line\", ...)`."}
			}
			*hasStructural = true
		case "List":
			if timeline, ok := typed.Props.Values["timeline"].(bool); ok && timeline {
				*hasStructural = true
			}
		case "Title":
			if strictEditorial {
				if err := validateTitle(typed); err != nil {
					return err
				}
			}
		}
		if typed.Props != nil {
			for _, key := range typed.Props.Keys {
				if err := walkModuleSubtree(statement, typed.Props.Values[key], hasStructural, strictEditorial); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func validateTitle(element *openuilang.Element) error {
	text, _ := element.Props.Values["text"].(string)
	if bannedTitles[strings.ToLower(strings.TrimSpace(text))] {
		return &ValidationError{Code: "CLICHE_TITLE_REJECTED", Statement: element.StatementID, Message: fmt.Sprintf("cliché summary title %q is forbidden", text), Hint: "Use a specific, analytical title describing the exact comparison, mechanism, or tension."}
	}
	return nil
}

// walkOpenUI visits every reachable element and checks every evaluated OpenUrl action.
func walkOpenUI(value any, visit func(*openuilang.Element) error) error {
	return walkOpenUIStatement(value, "", visit)
}

func walkOpenUIStatement(value any, inheritedStatement string, visit func(*openuilang.Element) error) error {
	switch typed := value.(type) {
	case []any:
		for _, item := range typed {
			if err := walkOpenUIStatement(item, inheritedStatement, visit); err != nil {
				return err
			}
		}
	case *openuilang.Object:
		if typed != nil {
			for _, key := range typed.Keys {
				if err := walkOpenUIStatement(typed.Values[key], inheritedStatement, visit); err != nil {
					return err
				}
			}
		}
	case *openuilang.Element:
		if typed == nil {
			return nil
		}
		statement := typed.StatementID
		if statement == "" {
			statement = inheritedStatement
			copied := *typed
			copied.StatementID = statement
			typed = &copied
		}
		if err := visit(typed); err != nil {
			return err
		}
		if typed.Props != nil {
			for _, key := range typed.Props.Keys {
				if err := walkOpenUIStatement(typed.Props.Values[key], statement, visit); err != nil {
					return err
				}
			}
		}
	case *openuilang.ActionPlan:
		if typed != nil {
			for _, step := range typed.Steps {
				if step.Type == "open_url" {
					statement := step.StatementID
					if statement == "" {
						statement = inheritedStatement
					}
					if err := validateSafeURL(step.URL, statement); err != nil {
						return err
					}
				}
				if err := walkOpenUIStatement(step.Params, inheritedStatement, visit); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func validateElementSecurity(element *openuilang.Element) error {
	statement := element.StatementID
	if element.Type == "Link" {
		link, _ := element.Props.Values["url"].(string)
		if err := validateSafeURL(link, statement); err != nil {
			return err
		}
	}
	if element.Type == "Svg" {
		viewBox, _ := element.Props.Values["viewBox"].(string)
		label, _ := element.Props.Values["label"].(string)
		if !validViewBox(viewBox) || strings.TrimSpace(label) == "" {
			return &ValidationError{Code: "UNSAFE_SVG", Statement: statement, Message: "Svg requires a finite four-number viewBox and a non-empty accessibility label", Hint: "Use Svg(children, \"0 0 100 100\", \"Short mechanism description\")."}
		}
	}
	if element.Type == "Path" {
		path, _ := element.Props.Values["d"].(string)
		if !safeSVGPathRe.MatchString(path) {
			return &ValidationError{Code: "UNSAFE_SVG", Statement: statement, Message: "Path.d contains characters outside safe SVG path syntax", Hint: "Use only path commands, numbers, separators, and exponents."}
		}
	}
	if isSVGComponent(element.Type) && element.Props != nil {
		for _, key := range element.Props.Keys {
			lowerKey := strings.ToLower(key)
			value, _ := element.Props.Values[key].(string)
			lowerValue := strings.ToLower(value)
			if strings.HasPrefix(lowerKey, "on") || ((lowerKey == "style" || lowerKey == "color" || lowerKey == "fill" || lowerKey == "stroke" || lowerKey == "background") && (strings.Contains(lowerValue, "url(") || strings.Contains(lowerValue, ";") || strings.Contains(lowerValue, "javascript:"))) {
				return &ValidationError{Code: "UNSAFE_SVG", Statement: statement, Message: fmt.Sprintf("unsafe SVG property %s", key), Hint: "Use plain colors and static numeric geometry; never use URLs, event handlers, or style declarations."}
			}
		}
	}
	return nil
}

func isSVGComponent(name string) bool {
	switch name {
	case "Svg", "G", "Circle", "Ellipse", "Rect", "Line", "Path", "Polyline", "Polygon", "SvgText":
		return true
	default:
		return false
	}
}

func validViewBox(raw string) bool {
	parts := strings.FieldsFunc(raw, func(r rune) bool { return unicode.IsSpace(r) || r == ',' })
	if len(parts) != 4 {
		return false
	}
	for _, part := range parts {
		value, err := strconv.ParseFloat(part, 64)
		if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
			return false
		}
	}
	return true
}

func validateSafeURL(raw, statement string) error {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return &ValidationError{Code: "UNSAFE_URL", Statement: statement, Message: fmt.Sprintf("invalid URL %q", raw)}
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http", "https", "mailto":
		return nil
	default:
		return &ValidationError{Code: "UNSAFE_URL", Statement: statement, Message: fmt.Sprintf("URL scheme %q is forbidden", parsed.Scheme), Hint: "Use only http:, https:, or mailto: URLs."}
	}
}

var genericTablePairs = map[string]bool{
	"指标|数值": true, "项目|事实": true, "项目|数值": true, "对象|事实": true,
	"案例|事实": true, "项目|原文事实": true, "metric|value": true, "item|fact": true,
	"key|value": true, "fact|detail": true, "indicator|value": true,
}

var genericFirstColumns = map[string]bool{
	"指标": true, "项目": true, "维度": true, "数据": true, "事实": true, "信息": true,
	"要点": true, "概述": true, "metric": true, "item": true, "field": true, "key": true, "dimension": true,
}

func tableColumns(element *openuilang.Element) []string {
	raw, _ := element.Props.Values["columns"].([]any)
	columns := make([]string, 0, len(raw))
	for _, value := range raw {
		text, _ := value.(string)
		columns = append(columns, text)
	}
	return columns
}

func validateGenericTablePair(element *openuilang.Element) error {
	columns := tableColumns(element)
	if len(columns) != 2 {
		return nil
	}
	if GenericKVTablePair(columns[0], columns[1]) {
		pair := normalizeTableHeader(columns[0]) + "|" + normalizeTableHeader(columns[1])
		return &ValidationError{Code: "GENERIC_KV_TABLE", Statement: element.StatementID, Message: fmt.Sprintf("generic two-column key-value table %q is not a reading scaffold", pair), Hint: "Compare real subjects on meaningful dimensions, or use a mechanism, chart, timeline, or annotated quote."}
	}
	return nil
}

// GenericKVTablePair reports whether two table headers form the banned generic
// key-value dump shape. Export verification reuses this exact list so a
// published table can be classified from rendered HTML alone.
func GenericKVTablePair(first, second string) bool {
	return genericTablePairs[normalizeTableHeader(first)+"|"+normalizeTableHeader(second)]
}

func normalizeTableHeader(raw string) string {
	var b strings.Builder
	depth := 0
	for _, r := range strings.ToLower(strings.TrimSpace(raw)) {
		switch r {
		case '(', '（', '[', '【':
			depth++
			continue
		case ')', '）', ']', '】':
			if depth > 0 {
				depth--
			}
			continue
		}
		if depth > 0 || unicode.IsSpace(r) || unicode.IsPunct(r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func validateSoleGenericTable(source *openuilang.Element) error {
	tables, otherVisuals := 0, 0
	countSourceVisuals(source.Props.Values["children"], &tables, &otherVisuals)
	if tables != 1 || otherVisuals != 0 {
		return nil
	}
	var table *openuilang.Element
	findFirstTable(source.Props.Values["children"], &table)
	if table == nil {
		return nil
	}
	columns := tableColumns(table)
	if len(columns) == 2 && genericFirstColumns[normalizeTableHeader(columns[0])] {
		return &ValidationError{Code: "GENERIC_KV_TABLE", Statement: source.StatementID, Message: "a Source whose only visual block is a generic two-column dump is forbidden", Hint: "Use subject-named columns or add a genuinely different explanatory medium."}
	}
	return nil
}

func validateSubstantiveMedium(source *openuilang.Element) error {
	if hasSubstantiveMedium(source.Props.Values["children"]) {
		return nil
	}
	return &ValidationError{
		Code:      "PROSE_WRAPPER_REJECTED",
		Statement: source.StatementID,
		Message:   "Source contains only text, cards, or badges without a visual, structural, or interactive medium",
		Hint:      "Do not wrap narrative prose in a Card/Text/Badge box — the reader already has the full prose. Emit a Source only when Svg, Chart, multi-column Table, Timeline, comparative Grid (>=2 items), Popover/Flashcard, or an interactive Slider/SegmentedControl reveals structure prose cannot.",
	}
}

func hasSubstantiveMedium(value any) bool {
	switch typed := value.(type) {
	case []any:
		for _, item := range typed {
			if hasSubstantiveMedium(item) {
				return true
			}
		}
	case *openuilang.Object:
		if typed != nil {
			for _, key := range typed.Keys {
				if hasSubstantiveMedium(typed.Values[key]) {
					return true
				}
			}
		}
	case *openuilang.Element:
		if typed == nil || typed.Type == "Source" {
			return false
		}
		switch typed.Type {
		case "Svg", "Chart", "Table", "Quote", "Code", "Image", "Popover", "Flashcard", "Celebration":
			return true
		case "List":
			if timeline, ok := typed.Props.Values["timeline"].(bool); ok && timeline {
				return true
			}
			if items, ok := typed.Props.Values["items"].([]any); ok {
				structured := 0
				for _, item := range items {
					if li, ok := item.(*openuilang.Element); ok && li != nil && li.Type == "ListItem" {
						t, _ := li.Props.Values["title"].(string)
						d, _ := li.Props.Values["description"].(string)
						if strings.TrimSpace(t) != "" && strings.TrimSpace(d) != "" {
							structured++
						}
					}
				}
				if structured >= 2 {
					return true
				}
			}
		case "Grid", "Carousel":
			if children, ok := typed.Props.Values["children"].([]any); ok && len(children) >= 2 {
				return true
			}
		default:
			if interactiveComponents[typed.Type] {
				return true
			}
		}
		if typed.Props != nil {
			for _, key := range typed.Props.Keys {
				if hasSubstantiveMedium(typed.Props.Values[key]) {
					return true
				}
			}
		}
	}
	return false
}

func countSourceVisuals(value any, tables, others *int) {
	switch typed := value.(type) {
	case []any:
		for _, item := range typed {
			countSourceVisuals(item, tables, others)
		}
	case *openuilang.Object:
		if typed != nil {
			for _, key := range typed.Keys {
				countSourceVisuals(typed.Values[key], tables, others)
			}
		}
	case *openuilang.Element:
		if typed == nil {
			return
		}
		switch typed.Type {
		case "Col", "Row", "Box", "Grid", "Card", "Form":
			// Layout wrappers are transparent when identifying the sole visual block.
		case "Title", "Text", "Caption", "Markdown", "Label", "Badge", "Divider", "Spacer":
			// Headings, prose, and badges annotate the visual block.
		case "Table":
			*tables++
		case "Source":
			return
		default:
			*others++
		}
		if typed.Type != "Source" && typed.Props != nil {
			for _, key := range typed.Props.Keys {
				countSourceVisuals(typed.Props.Values[key], tables, others)
			}
		}
	}
}

func findFirstTable(value any, found **openuilang.Element) {
	if *found != nil {
		return
	}
	switch typed := value.(type) {
	case []any:
		for _, item := range typed {
			findFirstTable(item, found)
		}
	case *openuilang.Object:
		if typed != nil {
			for _, key := range typed.Keys {
				findFirstTable(typed.Values[key], found)
			}
		}
	case *openuilang.Element:
		if typed == nil {
			return
		}
		if typed.Type == "Table" {
			*found = typed
			return
		}
		if typed.Type != "Source" && typed.Props != nil {
			for _, key := range typed.Props.Keys {
				findFirstTable(typed.Props.Values[key], found)
			}
		}
	}
}

var interactiveComponents = map[string]bool{
	"Button": true, "IconButton": true, "Pressable": true, "Input": true, "TextArea": true,
	"Select": true, "Checkbox": true, "RadioGroup": true, "SegmentedControl": true,
	"Slider": true, "DatePicker": true, "Timer": true, "Flashcard": true,
}

func sourceCategory(source *openuilang.Element) string {
	return categoryRankedValue(source.Props.Values["children"])
}

func categoryRankedValue(value any) string {
	best, bestRank := "Text", 0
	var visit func(any)
	visit = func(value any) {
		switch typed := value.(type) {
		case []any:
			for _, item := range typed {
				visit(item)
			}
		case *openuilang.Object:
			if typed != nil {
				for _, key := range typed.Keys {
					visit(typed.Values[key])
				}
			}
		case *openuilang.Element:
			if typed == nil || typed.Type == "Source" {
				return
			}
			category, rank := "Text", 0
			switch {
			case typed.Type == "Svg":
				category, rank = "Svg", 8
			case typed.Type == "Chart":
				category, rank = "Chart", 7
			case typed.Type == "Table":
				category, rank = "Table", 6
			case typed.Type == "List" && typed.Props.Values["timeline"] == true:
				category, rank = "Timeline", 5
			case typed.Type == "Grid" || typed.Type == "Card":
				category, rank = "Grid/Card", 4
			case interactiveComponents[typed.Type]:
				category, rank = "Interactive", 3
			case typed.Type == "Quote":
				category, rank = "Quote", 2
			case typed.Type == "Text" || typed.Type == "Markdown":
				category, rank = "Text", 1
			}
			if rank > bestRank {
				best, bestRank = category, rank
			}
			if typed.Props != nil {
				for _, key := range typed.Props.Keys {
					visit(typed.Props.Values[key])
				}
			}
		}
	}
	visit(value)
	return best
}

func validateMonotoneView(sources []sourceModule) error {
	if len(sources) < 3 {
		return nil
	}
	counts := map[string]int{}
	measured := 0
	for _, source := range sources {
		// A compiled graphic fallback (ADR 0008 §4) is a faithful table by
		// contract: the reviewed reader renders the measured Plot, Diagram, or
		// AnnotatedImage itself, so the fallback must not be counted as editorial
		// repetition when the richness check reads the v3 sidecar alone.
		if strings.HasPrefix(source.module.Statement, "graphic_") {
			continue
		}
		measured++
		counts[sourceCategory(source.element)]++
	}
	if measured < 3 {
		return nil
	}
	dominant, maxCount := "", 0
	for _, category := range []string{"Svg", "Chart", "Table", "Timeline", "Grid/Card", "Interactive", "Quote", "Text"} {
		if counts[category] > maxCount {
			dominant, maxCount = category, counts[category]
		}
	}
	if (dominant == "Table" || dominant == "Text") && maxCount*3 > 2*measured {
		return &ValidationError{Code: "MONOTONE_VIEW", Statement: "root", Message: fmt.Sprintf("%d of %d Source blocks are dominated by %s", maxCount, measured, dominant), Hint: "Diversify with a grounded mechanism, chart, timeline, comparison, or interactive scenario; do not repeat the same figures."}
	}
	// A repeated recipe (for example three identical List+Quote modules) is
	// monotony even when no single medium dominates the category ranking.
	// Repeated charts or tables stay legal: small multiples of one measured
	// medium are a reading device, not a copied page skeleton. Every other
	// skeleton repeated three times is a template, not a design decision.
	skeletonCounts := map[string]int{}
	skeletonOrder := []string{}
	for _, source := range sources {
		skeleton := source.module.Skeleton
		if skeleton == "" {
			continue
		}
		if skeletonCounts[skeleton] == 0 {
			skeletonOrder = append(skeletonOrder, skeleton)
		}
		skeletonCounts[skeleton]++
	}
	for _, skeleton := range skeletonOrder {
		count := skeletonCounts[skeleton]
		if count < 3 {
			continue
		}
		if !compositeSkeleton(skeleton) && (skeleton == "Chart" || skeleton == "Table") {
			continue
		}
		return &ValidationError{Code: "MONOTONE_VIEW", Statement: "root", Message: fmt.Sprintf("%d of %d Source blocks repeat the same module skeleton %s", count, len(sources), strings.ReplaceAll(skeleton, "+", " + ")), Hint: "Do not reuse one module recipe across the chapter; design each stretch for its own argument and give the signature graphic its own structure."}
	}
	return nil
}

type renderedTextNode struct {
	text              string
	statement         string
	title             bool
	englishOnlyExempt bool
}

func validateTranslatedCanvas(root *openuilang.Element, opts ValidateOptions) error {
	if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(opts.TargetLang)), "zh") || opts.Mode == bundle.ReadModeOriginal {
		return nil
	}
	var nodes []renderedTextNode
	collectRenderedText(root, &nodes)
	english := 0
	for _, node := range nodes {
		if word := bundle.UnglossedLowercaseLatin(node.text); word != "" {
			return &ValidationError{Code: "UNTRANSLATED_GENUI", Statement: node.statement, Message: fmt.Sprintf("Text %q contains unglossed English word %q mixed into Chinese prose", node.text, word), Hint: "Translate the word, keep a legitimate proper noun/acronym, or add a bilingual parenthetical gloss such as 黑粉（black mass）."}
		}
		if !node.englishOnlyExempt && isEnglishOnly(node.text) {
			if node.title {
				return &ValidationError{Code: "UNTRANSLATED_GENUI", Statement: node.statement, Message: fmt.Sprintf("Title %q remains English-only in a %s %s view", node.text, opts.TargetLang, opts.Mode), Hint: "Translate editorial GenUI text while leaving original quotations and code unchanged."}
			}
			english++
		}
	}
	if len(nodes) >= 2 && english*2 > len(nodes) {
		return &ValidationError{Code: "UNTRANSLATED_GENUI", Statement: "root", Message: fmt.Sprintf("%d of %d eligible rendered text nodes remain English-only", english, len(nodes)), Hint: "Translate GenUI analysis into the target language; fully original Quote, Code, URLs, and short Badge/Label acronyms are exempt, but mixed-language half translations are not."}
	}
	return nil
}

func isEnglishOnly(text string) bool {
	for _, r := range text {
		if unicode.Is(unicode.Han, r) {
			return false
		}
	}
	return len(latinWordRe.FindAllString(text, -1)) >= 3
}

func collectRenderedText(value any, nodes *[]renderedTextNode) {
	switch typed := value.(type) {
	case []any:
		for _, item := range typed {
			collectRenderedText(item, nodes)
		}
	case *openuilang.Object:
		if typed != nil {
			for _, key := range typed.Keys {
				collectRenderedText(typed.Values[key], nodes)
			}
		}
	case *openuilang.Element:
		if typed == nil || typed.Type == "Code" || typed.Props == nil {
			return
		}
		add := func(text string, title, shortExempt bool) {
			if shortExempt && utf8.RuneCountInString(strings.TrimSpace(text)) <= 24 {
				return
			}
			if strings.TrimSpace(text) != "" {
				*nodes = append(*nodes, renderedTextNode{text: text, statement: typed.StatementID, title: title})
			}
		}
		addDirectStrings := func(value any, title, shortExempt bool) {
			switch item := value.(type) {
			case string:
				add(item, title, shortExempt)
			case []any:
				for _, nested := range item {
					if text, ok := nested.(string); ok {
						add(text, title, shortExempt)
					}
				}
			}
		}
		switch typed.Type {
		case "Title":
			addDirectStrings(typed.Props.Values["text"], true, false)
		case "Text", "Caption", "Markdown", "Link", "SvgText":
			addDirectStrings(typed.Props.Values["text"], false, false)
		case "Badge", "Label":
			addDirectStrings(typed.Props.Values["text"], false, true)
		case "ListItem":
			for _, key := range []string{"title", "description", "marker"} {
				addDirectStrings(typed.Props.Values[key], false, false)
			}
		case "Table":
			addDirectStrings(typed.Props.Values["columns"], false, false)
			rows, _ := typed.Props.Values["rows"].([]any)
			for _, row := range rows {
				addDirectStrings(row, false, false)
			}
		case "Quote":
			before := len(*nodes)
			for _, key := range []string{"text", "attribution"} {
				addDirectStrings(typed.Props.Values[key], false, false)
			}
			for i := before; i < len(*nodes); i++ {
				(*nodes)[i].englishOnlyExempt = true
			}
		case "Image":
			addDirectStrings(typed.Props.Values["alt"], false, false)
		case "Button", "IconButton":
			addDirectStrings(typed.Props.Values["label"], false, false)
		case "Input", "TextArea", "Select", "Checkbox", "RadioGroup", "Slider", "DatePicker", "Timer":
			for _, key := range []string{"label", "placeholder"} {
				addDirectStrings(typed.Props.Values[key], false, false)
			}
		case "Flashcard":
			for _, key := range []string{"front", "back", "hint"} {
				addDirectStrings(typed.Props.Values[key], false, false)
			}
		case "Chart":
			if labels, ok := typed.Props.Values["seriesLabels"].(*openuilang.Object); ok {
				for _, key := range labels.Keys {
					addDirectStrings(labels.Values[key], false, false)
				}
			}
		}
		// Recurse only into containers; scalar style/type/URL properties are ignored.
		for _, key := range typed.Props.Keys {
			collectRenderedTextContainers(typed.Props.Values[key], nodes)
		}
	}
}

func collectRenderedTextContainers(value any, nodes *[]renderedTextNode) {
	switch value.(type) {
	case []any, *openuilang.Object, *openuilang.Element:
		collectRenderedText(value, nodes)
	}
}
