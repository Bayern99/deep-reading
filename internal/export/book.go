package export

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"deepread/internal/bundle"
	"deepread/internal/design"
	"deepread/internal/genuikit"
	"deepread/internal/ingest"
	"deepread/internal/markdown"
	"deepread/internal/openuilang"
	"deepread/internal/review"
	"deepread/internal/view"

	xhtml "golang.org/x/net/html"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

type exportChapter struct {
	docPath   string
	prefix    string
	title     string
	stableID  string
	slug      string
	section   string
	role      string
	tier      string
	tocTitle  string
	group     string
	number    int
	snap      bundle.DocSnapshot
	parsed    *view.ParsedView
	validated view.ValidationResult
	program   *openuilang.Program
	session   *openuilang.Session
	root      *openuilang.Element
	images    *imageTransformer
	lang      string
	mode      string
	review    *reviewGate
	brief     *design.Brief
	theme     *design.Theme
	// readerQuestion is the flagship chapter's primary reader question, taken
	// from its design brief so the book entrance states what the piece answers.
	readerQuestion string
	// signatureKind names the flagship chapter's signature graphic for the
	// Issue Map badge.
	signatureKind string
	// layoutIndex caches the compiled layout module placement map for rendering.
	layoutIndex map[string]layoutPlacement
}

const MultiChapterPlanThreshold = 5

// sectionPath accepts both the legacy string representation and the array
// representation emitted by book ingestion. Its string value is the clean,
// display-ready TOC group label.
type sectionPath string

func (p *sectionPath) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "null" {
		*p = ""
		return nil
	}
	if strings.HasPrefix(trimmed, `"`) {
		var legacy string
		if err := json.Unmarshal(data, &legacy); err != nil {
			return err
		}
		*p = sectionPath(strings.TrimSpace(legacy))
		return nil
	}
	var segments []string
	if err := json.Unmarshal(data, &segments); err != nil {
		return fmt.Errorf("sectionPath must be a string or an array of strings: %w", err)
	}
	clean := make([]string, 0, len(segments))
	for _, segment := range segments {
		if segment = strings.TrimSpace(segment); segment != "" {
			clean = append(clean, segment)
		}
	}
	*p = sectionPath(strings.Join(clean, " / "))
	return nil
}

type bookChapterManifest struct {
	Index       int         `json:"index"`
	StableID    string      `json:"stableId"`
	Slug        string      `json:"slug"`
	Title       string      `json:"title"`
	DocPath     string      `json:"docPath"`
	Section     string      `json:"section,omitempty"`
	SectionPath sectionPath `json:"sectionPath,omitempty"`
	Role        string      `json:"role"`
	Topic       string      `json:"topic,omitempty"`
	Group       string      `json:"group,omitempty"`
}

type bookManifest struct {
	Title             string                `json:"title"`
	CleanRulesVersion *int                  `json:"cleanRulesVersion"`
	Chapters          []bookChapterManifest `json:"chapters"`
}

type bookChapterRouting struct {
	stableID string
	slug     string
	section  string
	role     string
	tier     string
}

func exportDocument(docPath, outPath string, opts ExportOptions) (ExportResult, error) {
	if strings.TrimSpace(outPath) == "" {
		return ExportResult{}, fmt.Errorf("export output path is required")
	}
	if err := ensureSafeExportPath(docPath, outPath); err != nil {
		return ExportResult{}, err
	}
	return exportChapters(docPathsWithTitle{paths: []string{docPath}, docPath: docPath}, outPath, opts, nil)
}

type docPathsWithTitle struct {
	paths          []string
	relPaths       []string
	routing        []bookChapterRouting
	chapterInfo    []bookChapterManifest
	bookRoot       *os.Root
	bookDir        string
	bookRaw        []byte
	bookCleanRules *int
	plan           *bundle.ReadingPlan
	title          string
	docPath        string
	aggregate      bool
}

// ExportChapters aggregates independently bundled chapters in the supplied order.
func ExportChapters(docPaths []string, title string, outPath string, opts ExportOptions) (ExportResult, error) {
	if len(docPaths) == 0 {
		return ExportResult{}, fmt.Errorf("at least one chapter is required")
	}
	if strings.TrimSpace(outPath) == "" {
		return ExportResult{}, fmt.Errorf("export output path is required")
	}
	for _, docPath := range docPaths {
		if err := ensureSafeExportPath(docPath, outPath); err != nil {
			return ExportResult{}, err
		}
	}
	opts.Title = strings.TrimSpace(title)
	return exportChapters(docPathsWithTitle{paths: docPaths, title: title, docPath: docPaths[0], aggregate: true}, outPath, opts, nil)
}

// ExportBook securely resolves book.json and every chapter beneath bookDir.
func ExportBook(bookDir string, chapterSelectors []string, outPath string, opts ExportOptions) (ExportResult, error) {
	if strings.TrimSpace(outPath) == "" {
		return ExportResult{}, fmt.Errorf("export output path is required")
	}
	root, err := os.OpenRoot(bookDir)
	if err != nil {
		return ExportResult{}, fmt.Errorf("open book directory: %w", err)
	}
	defer root.Close()
	raw, err := readBookRegularFile(root, "book.json", bundle.MaxBookMetadataBytes)
	if err != nil {
		return ExportResult{}, err
	}
	var metadata bookManifest
	if err := json.Unmarshal(raw, &metadata); err != nil {
		return ExportResult{}, fmt.Errorf("parse book.json: %w", err)
	}
	if len(metadata.Chapters) == 0 {
		return ExportResult{}, fmt.Errorf("book.json contains no chapters")
	}
	contentChapters := 0
	for _, chapter := range metadata.Chapters {
		switch chapter.Role {
		case "cover", "promo", "section_divider":
		default:
			contentChapters++
		}
	}
	if !opts.AllowStaleClean {
		if metadata.CleanRulesVersion != nil && *metadata.CleanRulesVersion < ingest.CurrentCleanRulesVersion {
			return ExportResult{}, fmt.Errorf("%w: book.json cleanRulesVersion=%d, current=%d", ErrStaleCleanRules, *metadata.CleanRulesVersion, ingest.CurrentCleanRulesVersion)
		}
		// Pre-version small books remain readable for backwards compatibility;
		// a large unversioned book is precisely the unsafe legacy path this gate
		// is designed to stop.
		if metadata.CleanRulesVersion == nil && contentChapters > MultiChapterPlanThreshold {
			return ExportResult{}, fmt.Errorf("%w: book.json has no cleanRulesVersion; current=%d", ErrStaleCleanRules, ingest.CurrentCleanRulesVersion)
		}
	}
	plan, hasPlan, err := bundle.ReadReadingPlanInRoot(root)
	if err != nil {
		return ExportResult{}, err
	}
	if hasPlan && plan.ConfirmedByUser {
		identities := make([]bundle.ReadingPlanBookChapter, len(metadata.Chapters))
		for i, chapter := range metadata.Chapters {
			identities[i] = bundle.ReadingPlanBookChapter{Index: chapter.Index, StableID: chapter.StableID, Slug: chapter.Slug, Title: chapter.Title, Role: chapter.Role}
		}
		if err := bundle.ValidateReadingPlanForBook(plan, identities); err != nil {
			return ExportResult{}, err
		}
	}
	explicitScope := len(chapterSelectors) > 0 || opts.AllChapters || strings.TrimSpace(opts.Scope) != ""
	if contentChapters > MultiChapterPlanThreshold && !explicitScope && (!hasPlan || !plan.ConfirmedByUser) {
		return ExportResult{}, fmt.Errorf("%w: %d content chapters exceed the %d-chapter threshold", ErrReadingPlanRequired, contentChapters, MultiChapterPlanThreshold)
	}
	allPaths := make([]string, len(metadata.Chapters))
	allRels := make([]string, len(metadata.Chapters))
	for i, chapter := range metadata.Chapters {
		relClean, resolved, err := resolveBookChapter(root, bookDir, chapter.DocPath)
		if err != nil {
			return ExportResult{}, fmt.Errorf("chapter %d: %w", i+1, err)
		}
		allRels[i] = relClean
		allPaths[i] = resolved
	}
	bookMetaDir := filepath.Join(bookDir, ".deepread")
	for _, protected := range []string{filepath.Join(bookDir, "book.json"), filepath.Join(bookDir, "index.md")} {
		if samePath(protected, outPath) {
			return ExportResult{}, fmt.Errorf("refusing to overwrite protected book file %q", outPath)
		}
	}
	if outCanon, err := canonicalProspectivePath(outPath); err == nil {
		if metaCanon, err := canonicalProspectivePath(bookMetaDir); err == nil && pathWithinOrEqual(outCanon, metaCanon) {
			return ExportResult{}, fmt.Errorf("refusing to overwrite protected book metadata %q", outPath)
		}
	}
	for _, docPath := range allPaths {
		if err := ensureSafeExportPath(docPath, outPath); err != nil {
			return ExportResult{}, err
		}
	}
	if opts.AllChapters && len(chapterSelectors) == 0 {
		chapterSelectors = []string{"all"}
	}
	selectedIdx, err := selectBookChapterIndices(metadata, chapterSelectors, opts.Scope)
	if err != nil {
		return ExportResult{}, err
	}
	// A divider contributes its title as a TOC group for following chapters
	// only in a sequential fallback book. In a structured TOC, an empty
	// sectionPath denotes a root-level chapter and must terminate the group.
	hasStructuredSections := false
	for _, chapter := range metadata.Chapters {
		if chapter.Section != "" || chapter.SectionPath != "" {
			hasStructuredSections = true
			break
		}
	}
	routing := make([]bookChapterRouting, len(metadata.Chapters))
	currentDivider := ""
	applyPlan := hasPlan && (plan.ConfirmedByUser || !explicitScope)
	for i, chapter := range metadata.Chapters {
		section := chapter.Section
		if section == "" && chapter.SectionPath != "" {
			segments := strings.Split(string(chapter.SectionPath), " / ")
			section = segments[len(segments)-1]
		}
		if chapter.Role == "section_divider" {
			currentDivider = chapter.Title
			if section == "" {
				section = currentDivider
			}
		} else if section == "" && !hasStructuredSections {
			section = currentDivider
		}
		role := chapter.Role
		tier := bundle.DefaultTierForRole(role)
		if applyPlan {
			if planned, ok := plan.TierFor(i, chapter.Index, chapter.StableID, chapter.Slug, chapter.Title); ok {
				tier = planned.Tier
				if role == "" {
					role = planned.Role
				}
			}
		}
		routing[i] = bookChapterRouting{stableID: chapter.StableID, slug: chapter.Slug, section: section, role: role, tier: tier}
	}
	selected := make([]string, 0, len(selectedIdx))
	selectedRels := make([]string, 0, len(selectedIdx))
	selectedRouting := make([]bookChapterRouting, 0, len(selectedIdx))
	selectedInfo := make([]bookChapterManifest, 0, len(selectedIdx))
	for _, idx := range selectedIdx {
		route := routing[idx]
		if route.tier == bundle.TierExclude || route.role == "promo" || route.role == "section_divider" {
			continue
		}
		selected = append(selected, allPaths[idx])
		selectedRels = append(selectedRels, allRels[idx])
		selectedRouting = append(selectedRouting, route)
		selectedInfo = append(selectedInfo, metadata.Chapters[idx])
	}
	if len(selected) == 0 {
		return ExportResult{}, fmt.Errorf("%w: the selected chapters are empty after applying roles and tiers", ErrChapterSelection)
	}
	if strings.TrimSpace(opts.Title) == "" {
		opts.Title = metadata.Title
	}
	extraProtected := []string{filepath.Join(bookDir, "book.json"), filepath.Join(bookDir, "index.md"), bookMetaDir}
	input := docPathsWithTitle{paths: selected, relPaths: selectedRels, routing: selectedRouting, chapterInfo: selectedInfo, bookRoot: root, bookDir: bookDir, bookRaw: raw, bookCleanRules: metadata.CleanRulesVersion, title: opts.Title, docPath: filepath.Join(bookDir, "book.json"), aggregate: true}
	if hasPlan {
		planCopy := plan
		input.plan = &planCopy
	}
	return exportChapters(input, outPath, opts, extraProtected, allPaths)
}

func readBookRegularFile(root *os.Root, name string, limit int64) ([]byte, error) {
	data, err := bundle.ReadRegularFileInRoot(root, name, limit)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", name, err)
	}
	return data, nil
}

func secureBookRelative(name string) (string, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" || strings.ContainsRune(trimmed, 0) || strings.Contains(trimmed, `\`) || filepath.IsAbs(trimmed) || strings.HasPrefix(trimmed, "/") {
		return "", fmt.Errorf("%w: unsafe book path %q", ErrUnsafeAssetPath, name)
	}
	clean := path.Clean(trimmed)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("%w: book path %q escapes book directory", ErrUnsafeAssetPath, name)
	}
	return clean, nil
}

func resolveBookChapter(root *os.Root, bookDir, docPath string) (string, string, error) {
	clean, err := secureBookRelative(docPath)
	if err != nil {
		return "", "", err
	}
	if _, err := bundle.ReadRegularFileInRoot(root, clean, 16<<20); err != nil {
		return "", "", fmt.Errorf("%w: chapter %q: %v", ErrUnsafeAssetPath, docPath, err)
	}
	resolved := filepath.Join(bookDir, filepath.FromSlash(clean))
	canonicalRoot, err := canonicalProspectivePath(bookDir)
	if err != nil {
		return "", "", err
	}
	canonicalDoc, err := canonicalProspectivePath(resolved)
	if err != nil {
		return "", "", err
	}
	if !strictPathWithin(canonicalDoc, canonicalRoot) {
		return "", "", fmt.Errorf("%w: chapter %q resolves outside book directory", ErrUnsafeAssetPath, docPath)
	}
	return clean, resolved, nil
}

func selectBookChapterIndices(metadata bookManifest, selectors []string, scope string) ([]int, error) {
	selectAll := func() []int {
		out := make([]int, len(metadata.Chapters))
		for i := range metadata.Chapters {
			out[i] = i
		}
		return out
	}
	if len(selectors) == 0 || len(selectors) == 1 && strings.EqualFold(strings.TrimSpace(selectors[0]), "all") {
		if scope = normalizeScope(scope); scope == "" || scope == "all" || len(selectors) > 0 {
			return selectAll(), nil
		}
		selected := make([]int, 0, len(metadata.Chapters))
		for i, chapter := range metadata.Chapters {
			if bookChapterMatchesScope(chapter, scope) {
				selected = append(selected, i)
			}
		}
		if len(selected) == 0 {
			return nil, fmt.Errorf("%w: scope %q matched no chapter section, title, slug, or role", ErrChapterSelection, strings.TrimSpace(scope))
		}
		return selected, nil
	}
	wanted := map[int]bool{}
	for _, selector := range selectors {
		selector = strings.TrimSpace(selector)
		matched := false
		if start, end, ok := parseChapterRange(selector); ok {
			for i, chapter := range metadata.Chapters {
				number := chapter.Index
				if number == 0 {
					number = i + 1
				}
				if number >= start && number <= end {
					wanted[i] = true
					matched = true
				}
			}
		} else {
			for i, chapter := range metadata.Chapters {
				if selector == chapter.StableID || selector == chapter.Slug || selector == filepath.Base(chapter.DocPath) || selector == strings.TrimSuffix(filepath.Base(chapter.DocPath), filepath.Ext(chapter.DocPath)) || selector == chapter.Title {
					wanted[i] = true
					matched = true
				}
			}
		}
		if !matched {
			return nil, fmt.Errorf("chapter selector %q matched no chapter", selector)
		}
	}
	selected := make([]int, 0, len(wanted))
	for i := range metadata.Chapters {
		if wanted[i] {
			selected = append(selected, i)
		}
	}
	return selected, nil
}

func normalizeScope(scope string) string {
	return strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(scope)), " "))
}

func bookChapterMatchesScope(chapter bookChapterManifest, scope string) bool {
	scope = normalizeScope(scope)
	if scope == "" {
		return false
	}
	if role := normalizeScope(chapter.Role); role != "" && role == scope {
		return true
	}
	candidates := []string{chapter.StableID, chapter.Slug, chapter.Title, chapter.Section, string(chapter.SectionPath)}
	for _, candidate := range candidates {
		normalized := normalizeScope(candidate)
		if normalized != "" && (normalized == scope || strings.Contains(normalized, scope)) {
			return true
		}
	}
	return false
}

func parseChapterRange(raw string) (int, int, bool) {
	parts := strings.Split(raw, "-")
	if len(parts) > 2 {
		return 0, 0, false
	}
	start, err := strconv.Atoi(parts[0])
	if err != nil || start < 1 {
		return 0, 0, false
	}
	end := start
	if len(parts) == 2 {
		end, err = strconv.Atoi(parts[1])
		if err != nil || end < start {
			return 0, 0, false
		}
	}
	return start, end, true
}

func samePath(a, b string) bool {
	aCanon, aErr := canonicalProspectivePath(a)
	bCanon, bErr := canonicalProspectivePath(b)
	return aErr == nil && bErr == nil && strings.EqualFold(aCanon, bCanon)
}

func exportChapters(input docPathsWithTitle, outPath string, opts ExportOptions, extraProtected []string, protectedOverride ...[]string) (ExportResult, error) {
	if len(input.paths) == 0 {
		return ExportResult{}, fmt.Errorf("no chapters selected")
	}
	protectedDocs := input.paths
	if len(protectedOverride) > 0 {
		protectedDocs = protectedOverride[0]
	}
	explicitMaxHTML := opts.MaxHTMLBytes > 0
	if opts.MaxHTMLBytes <= 0 {
		if len(input.paths) > 1 {
			opts.MaxHTMLBytes = DefaultMaxBookHTMLBytes
		} else {
			opts.MaxHTMLBytes = DefaultMaxHTMLBytes
		}
	}
	chapters := make([]*exportChapter, len(input.paths))
	var deliveryIssues []VerifyIssue
	var deliveryCode string
	for i, docPath := range input.paths {
		relPath := ""
		if i < len(input.relPaths) {
			relPath = input.relPaths[i]
		}
		route := bookChapterRouting{}
		if i < len(input.routing) {
			route = input.routing[i]
		}
		chapter, err := prepareExportChapter(input.bookRoot, relPath, docPath, i, opts, route)
		if err != nil {
			var delivery *DeliveryValidationError
			if errors.As(err, &delivery) {
				if deliveryCode == "" {
					deliveryCode = delivery.Code
				}
				for _, issue := range delivery.Issues {
					if issue.Chapter == "" {
						issue.Chapter = firstNonEmptyString(route.slug, route.stableID, fmt.Sprintf("c%02d", i+1))
					}
					deliveryIssues = append(deliveryIssues, issue)
				}
				continue
			}
			return ExportResult{}, err
		}
		if i < len(input.chapterInfo) {
			info := input.chapterInfo[i]
			chapter.tocTitle = strings.TrimSpace(info.Title)
			chapter.group = firstNonEmptyString(string(info.SectionPath), info.Section, info.Topic, info.Group, route.section)
			chapter.number = info.Index
			if chapter.slug == "" {
				chapter.slug = firstNonEmptyString(info.Slug, info.StableID)
			}
		} else {
			chapter.group = route.section
		}
		if chapter.tocTitle == "" {
			chapter.tocTitle = chapter.title
		}
		if chapter.number < 1 {
			chapter.number = i + 1
		}
		chapters[i] = chapter
	}
	if len(deliveryIssues) > 0 {
		return ExportResult{}, &DeliveryValidationError{
			Code:    deliveryCode,
			Message: fmt.Sprintf("%d publication-blocking editorial rejection(s); the delivery was not published", len(deliveryIssues)),
			Issues:  deliveryIssues,
		}
	}
	face := strings.TrimSpace(opts.Face)
	if face == "" {
		face = "read"
		for _, chapter := range chapters {
			if chapter.parsed != nil && len(chapter.validated.Modules) > 0 {
				face = "dual"
				break
			}
		}
	}
	switch face {
	case "inline", "hybrid", "dual", "genui", "read", "margin":
	default:
		return ExportResult{}, fmt.Errorf("invalid export face %q", opts.Face)
	}
	if face == "margin" {
		if len(chapters) != 1 || chapters[0].snap.Manifest.Profile != bundle.ProfileMargin {
			return ExportResult{}, fmt.Errorf("margin face requires one v0.2 margin bundle")
		}
	}
	if face == "genui" {
		for _, chapter := range chapters {
			if chapter.tier != bundle.TierReadOnly && chapter.parsed == nil {
				return ExportResult{}, fmt.Errorf("GenUI face requested but %s has no view", chapter.docPath)
			}
		}
	}
	plainStaticRead := face == "read" && len(chapters) == 1 && chapters[0].mode == bundle.ReadModeOriginal && chapters[0].parsed == nil
	store := &sharedImageStore{external: opts.ExternalAssets, dedupeInline: !opts.NoJS && face != "margin", assets: map[string]*imageAsset{}}
	store.preserveExternalNames = plainStaticRead && !input.aggregate
	for _, chapter := range chapters {
		chapter.images = newImageTransformer(imageOptions{docPath: chapter.docPath, docDir: filepath.Dir(chapter.docPath), external: opts.ExternalAssets, maxImageBytes: opts.MaxImageBytes, shared: store, protectedDocs: protectedDocs, protectedPaths: extraProtected})
	}
	return renderExportDocument(chapters, input, outPath, opts, explicitMaxHTML, face, store)
}

func prepareExportChapter(bookRoot *os.Root, relDocPath, docPath string, index int, opts ExportOptions, route bookChapterRouting) (*exportChapter, error) {
	targetLang := strings.TrimSpace(opts.Lang)
	if targetLang == "" || strings.EqualFold(targetLang, "auto") || strings.EqualFold(targetLang, "original") {
		targetLang = ""
	} else {
		canonical, err := bundle.CanonicalLang(targetLang)
		if err != nil {
			return nil, err
		}
		targetLang = canonical
	}
	var (
		snap bundle.DocSnapshot
		err  error
	)
	if bookRoot != nil && relDocPath != "" {
		snap, err = bundle.LoadDocSnapshotInRoot(bookRoot, relDocPath, docPath, targetLang)
	} else {
		snap, err = bundle.LoadDocSnapshot(docPath, targetLang)
	}
	if err != nil {
		return nil, fmt.Errorf("load bundle snapshot: %w", err)
	}
	mode := strings.TrimSpace(opts.Mode)
	if mode == "" || mode == "auto" {
		mode = bundle.ReadModeOriginal
		if snap.Manifest.Reader != nil && snap.Manifest.Reader.Mode != "" {
			mode = snap.Manifest.Reader.Mode
		}
	}
	if strings.EqualFold(strings.TrimSpace(opts.Lang), "original") {
		mode = bundle.ReadModeOriginal
	}
	if err := bundle.ValidateReadMode(mode); err != nil || mode == "" {
		if err == nil {
			err = fmt.Errorf("invalid empty read mode")
		}
		return nil, err
	}
	sourceLang := "en"
	target := targetLang
	if snap.Manifest.Reader != nil {
		if snap.Manifest.Reader.SourceLang != "" {
			sourceLang = snap.Manifest.Reader.SourceLang
		}
		if target == "" {
			target = snap.Manifest.Reader.TargetLang
		}
	}
	if snap.TranslationStatus != nil && snap.TranslationStatus.Lang != "" {
		target = snap.TranslationStatus.Lang
	}
	lang := target
	if mode == bundle.ReadModeOriginal || lang == "" {
		lang = sourceLang
	}
	if route.tier == "" {
		route.tier = bundle.TierStandard
	}
	chapter := &exportChapter{docPath: docPath, prefix: fmt.Sprintf("c%02d", index+1), title: inferTitle(docPath, string(snap.DocBytes)), stableID: route.stableID, slug: route.slug, section: route.section, role: route.role, tier: route.tier, snap: snap, lang: lang, mode: mode}
	if mode != bundle.ReadModeOriginal && snap.Translation != nil {
		for _, block := range bundle.ExtractBlocks(snap.DocBytes, snap.Manifest) {
			if block.Kind == bundle.BlockKindHeading && block.HeadingLevel == 1 {
				if translated, ok := snap.Translation.Entries[block.ID]; ok && translated.SourceHash == block.SourceHash && strings.TrimSpace(translated.Text) != "" {
					chapter.title = translated.Text
				}
				break
			}
		}
	}
	brief, hasBrief, err := design.Load(docPath)
	if err != nil {
		return nil, err
	}
	presentationSurface := ""
	if hasBrief {
		presentationSurface = brief.PresentationSurface()
	}
	gate, err := loadReviewGate(docPath, snap, lang, !opts.CompatUpstream, presentationSurface)
	if err != nil {
		return nil, err
	}
	chapter.review = gate
	if hasBrief {
		chapter.brief = &brief
		chapter.theme = design.ThemeFor(brief)
		chapter.signatureKind = strings.TrimSpace(brief.Signature.Kind)
		for _, question := range brief.ReaderQuestions {
			if trimmed := strings.TrimSpace(question); trimmed != "" {
				chapter.readerQuestion = trimmed
				break
			}
		}
	}

	if mode == bundle.ReadModeTranslated || mode == bundle.ReadModeBilingual {
		status := snap.TranslationStatus
		if !opts.AllowPartialTranslation {
			incomplete := status == nil || target == "" || status.TranslatedBlocks < status.TotalBlocks || status.StaleBlocks > 0
			if incomplete {
				var missing, stale []string
				if status != nil {
					missing, stale = status.MissingIDs, status.StaleIDs
				} else {
					for _, block := range bundle.ExtractBlocks(snap.DocBytes, snap.Manifest) {
						missing = append(missing, block.ID)
					}
				}
				return nil, fmt.Errorf("%w: missing=[%s] stale=[%s]", bundle.ErrTranslationIncomplete, strings.Join(missing, ","), strings.Join(stale, ","))
			}
		}
	}
	if snap.ViewExists && chapter.tier != bundle.TierReadOnly {
		parsed, err := view.ReadView(snap.ViewBytes)
		if err != nil {
			return nil, fmt.Errorf("read GenUI view: %w", err)
		}
		validated, err := validateExportView(docPath, snap, parsed, opts, targetLang, mode, len(chapter.layoutBlocks()) > 0)
		if err != nil {
			return nil, err
		}
		generatedAt := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
		if parsed.Envelope.GeneratedAt != "" {
			if parsedAt, parseErr := time.Parse(time.RFC3339Nano, parsed.Envelope.GeneratedAt); parseErr == nil {
				generatedAt = parsedAt
			}
		}
		library, err := genuikit.NewLibrary(genuikit.Environment{Now: func() time.Time { return generatedAt }, Location: time.UTC, Random: func() float64 { return 0.5 }})
		if err != nil {
			return nil, err
		}
		program := library.Parse(parsed.JoinedText)
		session := openuilang.NewSession()
		session.Load(program)
		root, problems := session.Render()
		if root == nil || len(program.Errors) > 0 || len(program.Unresolved) > 0 || len(problems) > 0 {
			return nil, fmt.Errorf("evaluate deterministic GenUI view: %v %v %v", program.Errors, program.Unresolved, problems)
		}
		chapter.parsed, chapter.validated, chapter.program, chapter.session, chapter.root = parsed, validated, program, session, root
	}
	if err := bundle.ValidateCitations(snap.DocBytes, snap.Manifest, snap.Citations, view.CitationBindings(chapter.validated.Modules)); err != nil {
		if !opts.CompatUpstream {
			if unbound := formalCitationError(err, chapter, snap); unbound != nil {
				return nil, unbound
			}
		}
		return nil, fmt.Errorf("validate citations for export: %w", err)
	}
	if hasBrief {
		liveClaimIDs := make([]string, 0)
		hasRecord := false
		if chapter.review != nil {
			hasRecord = true
			for _, claim := range chapter.review.Record.Claims {
				liveClaimIDs = append(liveClaimIDs, claim.ID)
			}
		}
		if err := design.Validate(brief, design.Options{
			Flagship:        chapter.tier == bundle.TierFlagship,
			LiveClaimIDs:    liveClaimIDs,
			HasReviewRecord: hasRecord,
			CompatUpstream:  opts.CompatUpstream,
		}); err != nil {
			if issues, ok := err.(*design.Issues); ok {
				for _, issue := range issues.Issues {
					if issue.Chapter == "" {
						issue.Chapter = chapter.prefix
					}
				}
			}
			return nil, err
		}
	}
	return chapter, nil
}

// validateExportView selects the validation scope of a formal delivery. Only an
// explicit --compat-upstream export may fall back to the structural upstream
// entry point; the default is the publication gate.
func validateExportView(docPath string, snap bundle.DocSnapshot, parsed *view.ParsedView, opts ExportOptions, targetLang, mode string, layoutAware bool) (view.ValidationResult, error) {
	if opts.CompatUpstream {
		validated, err := view.ValidateForExport(docPath, snap.DocBytes, parsed.Statements, parsed.Envelope.Sources, snap.Manifest.Profile)
		if err != nil {
			return view.ValidationResult{}, fmt.Errorf("validate upstream-compatible GenUI view for export: %w", err)
		}
		return validated, nil
	}
	validated, err := view.ValidateForDeliveryWithOptions(docPath, snap.DocBytes, parsed.Statements, parsed.Envelope.Sources, snap.Manifest.Profile, targetLang, mode, layoutAware)
	if err != nil {
		var multi *view.ValidationErrors
		if errors.As(err, &multi) && len(multi.Errors) > 0 {
			issues := make([]VerifyIssue, 0, len(multi.Errors))
			for _, validationErr := range multi.Errors {
				issues = append(issues, VerifyIssue{
					Code:    validationErr.Code,
					Module:  validationErr.Statement,
					Message: validationErr.Message,
					Hint:    validationErr.Hint,
				})
			}
			return view.ValidationResult{}, &DeliveryValidationError{
				Code:    multi.Errors[0].Code,
				Message: fmt.Sprintf("%d publication-blocking editorial rejection(s); the delivery was not published", len(issues)),
				Issues:  issues,
			}
		}
		return view.ValidationResult{}, fmt.Errorf("validate GenUI view for formal export: %w", err)
	}
	return validated, nil
}

// formalCitationError upgrades an orphaned citation statement into the stable
// UNBOUND_CLAIM delivery code. Compatibility exports keep the upstream
// CITATION_STATEMENT_NOT_FOUND shape for existing integrations.
func formalCitationError(err error, chapter *exportChapter, snap bundle.DocSnapshot) error {
	var citationErr *bundle.CitationError
	if !errors.As(err, &citationErr) || citationErr.Code != "CITATION_STATEMENT_NOT_FOUND" {
		return nil
	}
	return &UnboundClaimError{
		Chapter:   chapter.prefix,
		Statement: citationErr.Statement,
		Message:   fmt.Sprintf("claim target %q in chapter %s has no live GenUI module to bind to", citationErr.Statement, chapter.prefix),
	}
}

func renderExportDocument(chapters []*exportChapter, input docPathsWithTitle, outPath string, opts ExportOptions, explicitMaxHTML bool, face string, store *sharedImageStore) (ExportResult, error) {
	title := strings.TrimSpace(opts.Title)
	if title == "" {
		title = input.title
	}
	if title == "" {
		title = chapters[0].title
	}
	warnings := designWarnings(chapters)
	moduleCount, islandCount := 0, 0
	totalModules := 0
	for _, chapter := range chapters {
		totalModules += len(chapter.validated.Modules)
	}
	// The reader frame (navigation bar, TOC, face and language controls) is the
	// book's first element: it must stay in view above the book header and the
	// Issue Map, exactly as a sticky navigation bar is expected to behave.
	readerChrome := renderReaderChrome(chapters, face, totalModules)
	issueMap := renderIssueMap(chapters, chapters[0].mode)
	var body strings.Builder
	chapterInfo := make([]ChapterExportInfo, 0, len(chapters))
	for _, chapter := range chapters {
		moduleCount += len(chapter.validated.Modules)
		chapterInfo = append(chapterInfo, ChapterExportInfo{DocPath: chapter.docPath, StableID: chapter.stableID, Title: chapter.title, Role: chapter.role, Tier: chapter.tier})
		chapterFace := face
		if chapter.tier == bundle.TierReadOnly && chapterFace != "margin" {
			chapterFace = "read"
		}
		hasGenUI := len(chapter.validated.Modules) > 0
		translatedTitle := localizedChapterTitle(chapter)
		body.WriteString(`<article class="dr-chapter" id="` + chapter.prefix + `" data-chapter="` + chapter.prefix + `" data-slug="` + html.EscapeString(chapter.slug) + `" data-stable-id="` + html.EscapeString(chapter.stableID) + `" data-has-genui="` + strconv.FormatBool(hasGenUI) + `" data-title-original="` + html.EscapeString(chapter.tocTitle) + `" data-title-translated="` + html.EscapeString(translatedTitle) + `" data-role="` + html.EscapeString(chapter.role) + `" data-tier="` + html.EscapeString(chapter.tier) + chapterDesignAttrs(chapter) + `">`)
		switch chapterFace {
		case "margin":
			margin, _, err := renderLegacyBody(string(chapter.snap.DocBytes), chapter.snap.Manifest, chapter.parsed, chapter.title, chapter.images, true, chapter.prefix, chapter.root)
			if err != nil {
				return ExportResult{}, err
			}
			body.WriteString(margin)
		case "inline", "hybrid":
			rendered, islands, chapterWarnings, err := renderChapterInline(chapter, opts, face == "hybrid")
			if err != nil {
				return ExportResult{}, fmt.Errorf("render %s chapter %s: %w", face, chapter.prefix, err)
			}
			body.WriteString(rendered)
			islandCount += islands
			warnings = append(warnings, chapterWarnings...)
		default:
			if chapterFace == "dual" || chapterFace == "genui" {
				if hasGenUI {
					body.WriteString(`<div class="dr-face dr-face-genui" data-face-panel="genui">`)
					rendered, islands, chapterWarnings, err := renderChapterGenUI(chapter, opts)
					if err != nil {
						return ExportResult{}, fmt.Errorf("render chapter %s: %w", chapter.prefix, err)
					}
					body.WriteString(rendered)
					islandCount += islands
					warnings = append(warnings, chapterWarnings...)
					body.WriteString(`</div>`)
				}
			}
			if chapterFace == "dual" || chapterFace == "genui" || chapterFace == "read" || chapter.parsed == nil {
				reading, err := renderChapterReading(chapter, chapterFace == "dual" || chapterFace == "genui")
				if err != nil {
					return ExportResult{}, fmt.Errorf("render reading face %s: %w", chapter.prefix, err)
				}
				body.WriteString(`<div class="dr-face dr-face-read" data-face-panel="read">` + reading + `</div>`)
			}
		}
		if len(chapters) > 1 {
			body.WriteString(renderChapterNavigation(chapters, chapter))
		}
		body.WriteString(`</article>`)
	}
	backLabel := "← 返回深读"
	if face == "inline" || face == "hybrid" {
		backLabel = "← 返回图解"
	}
	body.WriteString(`<button type="button" class="dr-back-genui" data-back-genui hidden>` + backLabel + `</button>`)
	lang := chapters[0].lang
	if lang == "" {
		lang = "en"
	}
	plainStaticRead := face == "read" && len(chapters) == 1 && chapters[0].mode == bundle.ReadModeOriginal && chapters[0].parsed == nil
	repeatedStaticReadImages := false
	if plainStaticRead && !opts.NoJS && !opts.ExternalAssets {
		for _, asset := range store.assets {
			if asset.refs > 1 && asset.inlineURI != "" {
				repeatedStaticReadImages = true
				break
			}
		}
	}
	runtimeEnabled := !opts.NoJS && face != "margin" && (!plainStaticRead || repeatedStaticReadImages)
	if runtimeEnabled && strings.Contains(body.String(), "<img") {
		body.WriteString(`<dialog class="dr-image-lightbox" id="dr-image-lightbox" data-zoom="fit" aria-label="图片放大预览"><button type="button" class="dr-dialog-zoom" data-lightbox-zoom aria-pressed="false">1:1 原尺寸</button><button type="button" class="dr-dialog-close" data-dialog-close aria-label="关闭图片预览">关闭 ×</button><figure><div class="dr-image-viewport" data-lightbox-viewport><img data-lightbox-image alt=""></div><figcaption data-lightbox-caption></figcaption></figure></dialog>`)
	}
	bodyString := dedupeInlineImagePayloads(body.String(), store)
	if err := validateUniqueDOMIDs(bodyString); err != nil {
		return ExportResult{}, &VerificationError{Code: CodeDuplicateDOMID, Message: err.Error(), Hint: "Give every router popover, module, and block anchor a chapter-scoped unique id."}
	}
	if err := validateCitationTargets(bodyString); err != nil {
		return ExportResult{}, &VerificationError{Code: CodeDanglingJump, Message: err.Error(), Hint: "Re-render the navigation graph so every jump and back-link has a live target."}
	}
	csp := exportContentSecurityPolicy(opts.ExternalAssets, !runtimeEnabled)
	if plainStaticRead && !opts.NoJS && !runtimeEnabled {
		csp = contentSecurityPolicy
		if opts.ExternalAssets {
			csp = externalContentSecurityPolicy
		}
	}
	provenance := buildRunProvenance(chapters, input, opts, face, []byte{})
	budget := &budgetWriter{limit: opts.MaxHTMLBytes, enforce: !opts.ExternalAssets || explicitMaxHTML}
	write := func(s string) error { return budget.WriteString(s) }
	if err := write("<!doctype html>\n<html lang=\"" + html.EscapeString(lang) + "\" data-lang-mode=\"" + html.EscapeString(chapters[0].mode) + "\" data-face=\"" + html.EscapeString(face) + "\" data-face-mode=\"" + html.EscapeString(face) + "\" data-active-chapter=\"" + chapters[0].prefix + "\">\n<head>\n<meta charset=\"utf-8\">\n<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n<meta http-equiv=\"Content-Security-Policy\" content=\"" + csp + "\">\n" + provenanceMetaTag(provenance) + "\n<title>" + html.EscapeString(title) + "</title>\n<style>" + documentCSS + chapterThemeCSS(chapters) + "</style>\n</head>\n<body>\n"); err != nil {
		return ExportResult{}, err
	}
	if err := write(`<main class="dr-document">` + readerChrome + `<header class="dr-book-header"><h1>` + html.EscapeString(title) + `</h1></header>` + issueMap + bodyString + `</main>` + "\n"); err != nil {
		return ExportResult{}, err
	}
	if runtimeEnabled {
		if err := write("<script>" + runtimeJS + "</script>\n"); err != nil {
			return ExportResult{}, err
		}
	}
	if err := write("</body>\n</html>\n"); err != nil {
		return ExportResult{}, err
	}
	rendered := budget.String()
	provenance.HTMLSHA256 = bundle.SHA256Hex([]byte(rendered))
	rollbackAssets := func() {}
	if opts.ExternalAssets {
		var err error
		rollbackAssets, err = chapters[0].images.commitExternalAssets(outPath)
		if err != nil {
			return ExportResult{}, err
		}
	}
	// Atomic paired release gate: stage the rendered HTML *and* its run
	// provenance beside the destination, re-verify the staged document, and only
	// then swap both into place. Any failure restores the pre-existing pair
	// byte-for-byte.
	provenancePath, verifyReport, err := publishVerifiedPair(outPath, []byte(rendered), provenance, verifyScope{
		compatUpstream: opts.CompatUpstream,
		publishing:     true,
		noJS:           opts.NoJS,
		mode:           chapters[0].mode,
		lang:           lang,
		outPath:        outPath,
		externalAssets: opts.ExternalAssets,
		chapters:       verifyChaptersFor(chapters),
		reviewBindings: reviewBindingsForScope(chapters),
		provenance:     &provenance,
	})
	if err != nil {
		rollbackAssets()
		return ExportResult{}, err
	}
	assetMode := "inline"
	if opts.ExternalAssets {
		assetMode = "external"
	}
	return ExportResult{DocPath: input.docPath, OutPath: outPath, ProvenancePath: provenancePath, Verified: true, Checks: verifyReport.Checks, BundleID: chapters[0].snap.Manifest.BundleID, Revision: chapters[0].snap.Manifest.Revision, Bytes: len([]byte(rendered)), ModuleCount: moduleCount, ImageCount: store.uniqueCount(), AssetMode: assetMode, Warnings: warnings, Face: face, Lang: lang, Mode: chapters[0].mode, ChapterCount: len(chapters), IslandCount: islandCount, Chapters: chapterInfo}, nil
}

// publishVerifiedPair stages the rendered HTML and its run provenance in the
// destination directory, runs the final-output gate against the staged bytes,
// and atomically publishes both files. Either both land or neither does: every
// failure removes the staging files and restores any pre-existing pair to its
// exact prior bytes.
func publishVerifiedPair(outPath string, rendered []byte, provenance RunProvenance, scope verifyScope) (string, VerifyReport, error) {
	dir := filepath.Dir(outPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", VerifyReport{}, fmt.Errorf("create export destination directory: %w", err)
	}
	provenancePath := ProvenancePath(outPath)
	provenanceBytes, err := provenanceToBytes(provenance)
	if err != nil {
		return "", VerifyReport{}, fmt.Errorf("encode run provenance: %w", err)
	}
	// A path that is not a regular file (a directory, a symlink to elsewhere)
	// cannot be atomically replaced, so refuse before touching the delivery.
	for _, target := range []string{outPath, provenancePath} {
		if info, statErr := os.Lstat(target); statErr == nil && !info.Mode().IsRegular() {
			return "", VerifyReport{}, fmt.Errorf("refuse to publish over %q: it is not a regular file", target)
		}
	}
	htmlStaged, err := stageExportFile(dir, rendered)
	if err != nil {
		return "", VerifyReport{}, err
	}
	provenanceStaged, err := stageExportFile(dir, provenanceBytes)
	if err != nil {
		_ = os.Remove(htmlStaged)
		return "", VerifyReport{}, err
	}
	cleanup := func() {
		for _, path := range []string{htmlStaged, provenanceStaged} {
			if path != "" {
				_ = os.Remove(path)
			}
		}
	}
	stagedBytes, err := os.ReadFile(htmlStaged)
	if err != nil {
		cleanup()
		return "", VerifyReport{}, fmt.Errorf("read export staging file: %w", err)
	}
	report, err := verifyRendered(stagedBytes, scope)
	if err != nil {
		cleanup()
		return "", report, err
	}
	// Back up every existing file first so a failed second rename can restore
	// the pair byte-for-byte.
	htmlBackup, err := backupExistingFile(outPath, dir, "html")
	if err != nil {
		cleanup()
		return "", report, err
	}
	provenanceBackup, err := backupExistingFile(provenancePath, dir, "provenance")
	if err != nil {
		_ = restoreBackup(htmlBackup, outPath)
		cleanup()
		return "", report, err
	}
	if err := os.Rename(provenanceStaged, provenancePath); err != nil {
		_ = restoreBackup(provenanceBackup, provenancePath)
		_ = restoreBackup(htmlBackup, outPath)
		cleanup()
		return "", report, fmt.Errorf("publish run provenance: %w", err)
	}
	provenanceStaged = ""
	if err := os.Rename(htmlStaged, outPath); err != nil {
		_ = restoreBackup(provenanceBackup, provenancePath)
		_ = restoreBackup(htmlBackup, outPath)
		cleanup()
		return "", report, fmt.Errorf("publish export: %w", err)
	}
	htmlStaged = ""
	cleanup()
	for _, backup := range []string{htmlBackup, provenanceBackup} {
		if backup != "" {
			_ = os.Remove(backup)
		}
	}
	return provenancePath, report, nil
}

// stageExportFile writes data into a synced temporary file beside the target.
func stageExportFile(dir string, data []byte) (string, error) {
	tmp, err := os.CreateTemp(dir, ".deepread-staging-*")
	if err != nil {
		return "", fmt.Errorf("create export staging file: %w", err)
	}
	stagedPath := tmp.Name()
	fail := func(step string, cause error) (string, error) {
		_ = tmp.Close()
		_ = os.Remove(stagedPath)
		return "", fmt.Errorf("%s export staging file: %w", step, cause)
	}
	if _, err := tmp.Write(data); err != nil {
		return fail("write", err)
	}
	if err := tmp.Sync(); err != nil {
		return fail("flush", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(stagedPath)
		return "", fmt.Errorf("close export staging file: %w", err)
	}
	if err := os.Chmod(stagedPath, 0o644); err != nil {
		_ = os.Remove(stagedPath)
		return "", fmt.Errorf("set export permissions: %w", err)
	}
	return stagedPath, nil
}

// backupExistingFile renames an existing regular file to a sibling backup name
// and returns that name, or "" when nothing existed.
func backupExistingFile(target, dir, kind string) (string, error) {
	info, err := os.Lstat(target)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", fmt.Errorf("inspect existing %s: %w", kind, err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("refuse to publish over %q: it is not a regular file", target)
	}
	backup, err := os.CreateTemp(dir, ".deepread-backup-*")
	if err != nil {
		return "", fmt.Errorf("create %s backup: %w", kind, err)
	}
	backupPath := backup.Name()
	if err := backup.Close(); err != nil {
		_ = os.Remove(backupPath)
		return "", fmt.Errorf("close %s backup: %w", kind, err)
	}
	if err := os.Remove(backupPath); err != nil {
		return "", fmt.Errorf("prepare %s backup: %w", kind, err)
	}
	if err := os.Rename(target, backupPath); err != nil {
		return "", fmt.Errorf("back up existing %s: %w", kind, err)
	}
	return backupPath, nil
}

// restoreBackup puts a backed-up file back, or removes the target when nothing
// existed before publication.
func restoreBackup(backup, target string) error {
	if backup == "" {
		return os.Remove(target)
	}
	return os.Rename(backup, target)
}

// verifyChaptersFor exposes the exporter's routing to the gate so a diagnostic
// names the planned tier even when the HTML carries only the default one.
func verifyChaptersFor(chapters []*exportChapter) []VerifyChapter {
	out := make([]VerifyChapter, 0, len(chapters))
	for _, chapter := range chapters {
		modules := make([]string, 0, len(chapter.validated.Modules))
		for _, module := range chapter.validated.Modules {
			modules = append(modules, module.Statement)
		}
		out = append(out, VerifyChapter{
			Slug:     chapter.slug,
			StableID: chapter.stableID,
			Prefix:   chapter.prefix,
			Role:     chapter.role,
			Tier:     chapter.tier,
			Modules:  modules,
		})
	}
	return out
}

func firstNonEmptyString(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func localizedChapterTitle(chapter *exportChapter) string {
	if chapter.snap.Translation == nil {
		return ""
	}
	for _, block := range bundle.ExtractBlocks(chapter.snap.DocBytes, chapter.snap.Manifest) {
		if block.Kind != bundle.BlockKindHeading || block.HeadingLevel != 1 {
			continue
		}
		entry, ok := chapter.snap.Translation.Entries[block.ID]
		if !ok || entry.SourceHash != block.SourceHash {
			return ""
		}
		title := strings.TrimSpace(entry.Text)
		if _, text, ok := markdown.ATXHeading(title); ok {
			title = strings.TrimSpace(text)
		}
		return title
	}
	return ""
}

func displayChapterTitle(chapter *exportChapter, mode string) string {
	original := firstNonEmptyString(chapter.tocTitle, chapter.title, chapter.prefix)
	translated := localizedChapterTitle(chapter)
	if mode == bundle.ReadModeOriginal || translated == "" {
		return original
	}
	if mode == bundle.ReadModeBilingual && translated != original {
		return translated + " / " + original
	}
	return translated
}

func renderChapterNavigation(chapters []*exportChapter, current *exportChapter) string {
	index := 0
	for i, chapter := range chapters {
		if chapter == current {
			index = i
			break
		}
	}
	var previous, next *exportChapter
	if index > 0 {
		previous = chapters[index-1]
	}
	if index+1 < len(chapters) {
		next = chapters[index+1]
	}
	renderButton := func(step int, adjacent *exportChapter) string {
		target, label := "", "← 上一章"
		if step > 0 {
			label = "下一章 →"
		}
		if adjacent != nil {
			target = adjacent.prefix
			if step < 0 {
				label = "← 上一章：" + displayChapterTitle(adjacent, current.mode)
			} else {
				label = "下一章：" + displayChapterTitle(adjacent, current.mode) + " →"
			}
		}
		disabled := ""
		if adjacent == nil {
			disabled = ` disabled aria-disabled="true"`
		}
		return `<button type="button" data-chapter-step="` + strconv.Itoa(step) + `" data-chapter-target="` + target + `"` + disabled + `><span data-chapter-step-label>` + html.EscapeString(label) + `</span></button>`
	}
	return `<nav class="dr-chapter-nav" aria-label="Chapter navigation">` + renderButton(-1, previous) + renderButton(1, next) + `</nav>`
}

func readerLanguageLabel(lang string) string {
	lang = strings.TrimSpace(strings.ReplaceAll(lang, "_", "-"))
	base := strings.ToLower(strings.SplitN(lang, "-", 2)[0])
	switch base {
	case "zh":
		return "中文"
	case "en":
		return "EN"
	case "fr":
		return "FR"
	case "de":
		return "DE"
	case "es":
		return "ES"
	case "it":
		return "IT"
	case "ja":
		return "日本語"
	case "ko":
		return "한국어"
	case "pt":
		return "PT"
	case "ru":
		return "RU"
	case "":
		return "原文"
	default:
		return strings.ToUpper(base)
	}
}

func renderReaderChrome(chapters []*exportChapter, face string, totalModules int) string {
	var out strings.Builder
	out.WriteString(`<nav class="dr-topbar" aria-label="Reader controls">`)
	if (face == "inline" || face == "hybrid") && totalModules > 0 {
		out.WriteString(`<div class="dr-face-switch"><button type="button" data-inline-view-target="mixed" aria-pressed="true">精读</button><button type="button" data-inline-view-target="genui" aria-pressed="false">图解</button><button type="button" data-inline-view-target="prose" aria-pressed="false">纯文</button></div>`)
	} else if face == "dual" || face == "genui" {
		hasGenUI := len(chapters[0].validated.Modules) > 0
		out.WriteString(`<div class="dr-face-switch"><button type="button" data-face-target="genui" aria-pressed="` + strconv.FormatBool(hasGenUI) + `">深读</button><button type="button" data-face-target="read" aria-pressed="` + strconv.FormatBool(!hasGenUI) + `">原文</button></div>`)
	}
	if len(chapters) > 1 {
		out.WriteString(`<details class="dr-toc" id="dr-toc"><summary>目录</summary><div class="dr-toc-drawer"><label class="dr-toc-search" data-toc-search-wrap><span class="dr-sr-only">搜索目录</span><input type="search" data-toc-search placeholder="搜索目录…" autocomplete="off"></label><span class="dr-toc-count" data-toc-count role="status">` + strconv.Itoa(len(chapters)) + ` / ` + strconv.Itoa(len(chapters)) + `</span>`)
		currentGroup := ""
		groupOpen := false
		for i, chapter := range chapters {
			if i == 0 || chapter.group != currentGroup {
				if groupOpen {
					out.WriteString(`</section>`)
				}
				currentGroup = chapter.group
				groupOpen = true
				out.WriteString(`<section class="dr-toc-group dr-toc-section" data-toc-group data-section="` + html.EscapeString(currentGroup) + `">`)
				if currentGroup != "" {
					out.WriteString(`<h2>` + html.EscapeString(currentGroup) + `</h2>`)
				}
			}
			original := firstNonEmptyString(chapter.tocTitle, chapter.title)
			translated := localizedChapterTitle(chapter)
			searchText := strings.Join([]string{original, translated, chapter.group, chapter.prefix}, " ")
			out.WriteString(`<a href="#` + chapter.prefix + `" data-chapter-link="` + chapter.prefix + `" data-tier="` + html.EscapeString(chapter.tier) + `" data-search-text="` + html.EscapeString(searchText) + `"><span class="dr-toc-index">` + fmt.Sprintf("%02d", chapter.number) + `</span><span data-toc-title>` + html.EscapeString(displayChapterTitle(chapter, chapters[0].mode)) + `</span></a>`)
		}
		if groupOpen {
			out.WriteString(`</section>`)
		}
		out.WriteString(`</div></details>`)
	}
	if chapters[0].mode != bundle.ReadModeOriginal {
		sourceLabel := readerLanguageLabel(chapterSourceLang(chapters[0]))
		targetLabel := readerLanguageLabel(chapters[0].lang)
		bilingualLabel := targetLabel + " / " + sourceLabel
		out.WriteString(`<div class="dr-language-switch"><button type="button" data-language="translated">` + html.EscapeString(targetLabel) + `</button><button type="button" data-language="original">` + html.EscapeString(sourceLabel) + `</button><button type="button" data-language="bilingual">` + html.EscapeString(bilingualLabel) + `</button></div><span class="dr-language-status" data-language-status data-label-translated="` + html.EscapeString(targetLabel) + `" data-label-original="` + html.EscapeString(sourceLabel) + `" data-label-bilingual="` + html.EscapeString(bilingualLabel) + `" role="status" aria-live="polite">预览语言：` + html.EscapeString(displayLanguageLabel(chapters[0].mode, sourceLabel, targetLabel, bilingualLabel)) + `</span>`)
	}
	out.WriteString(`</nav>`)
	return out.String()
}

func displayLanguageLabel(mode, source, target, bilingual string) string {
	switch mode {
	case bundle.ReadModeOriginal:
		return source
	case bundle.ReadModeBilingual:
		return bilingual
	default:
		return target
	}
}

func activeDOMIDs(rendered string) ([]string, error) {
	// The HTML tokenizer sees actual start-tag attributes, not id= text inside
	// links, scripts, or escaped prose. Template descendants remain inert until
	// cloned, so their state-specific ids do not collide in the live document.
	tokenizer := xhtml.NewTokenizer(strings.NewReader(rendered))
	templateDepth := 0
	var ids []string
	for {
		tokenType := tokenizer.Next()
		switch tokenType {
		case xhtml.ErrorToken:
			if err := tokenizer.Err(); err != nil && err != io.EOF {
				return nil, err
			}
			return ids, nil
		case xhtml.StartTagToken, xhtml.SelfClosingTagToken:
			token := tokenizer.Token()
			if templateDepth == 0 {
				for _, attr := range token.Attr {
					if attr.Key == "id" {
						ids = append(ids, attr.Val)
					}
				}
			}
			if tokenType == xhtml.StartTagToken && token.Data == "template" {
				templateDepth++
			}
		case xhtml.EndTagToken:
			token := tokenizer.Token()
			if token.Data == "template" && templateDepth > 0 {
				templateDepth--
			}
		}
	}
}

func validateUniqueDOMIDs(rendered string) error {
	ids, err := activeDOMIDs(rendered)
	if err != nil {
		return fmt.Errorf("tokenize export HTML: %w", err)
	}
	seen := map[string]struct{}{}
	for _, id := range ids {
		if _, exists := seen[id]; exists {
			return fmt.Errorf("export contains duplicate DOM id %q", id)
		}
		seen[id] = struct{}{}
	}
	return nil
}

func findSourceStatement(value any, statement string) *openuilang.Element {
	var found *openuilang.Element
	walkIslandElements(value, func(el *openuilang.Element) {
		if found == nil && el.Type == "Source" && el.StatementID == statement {
			found = el
		}
	})
	return found
}

func renderSourceElement(chapter *exportChapter, source *openuilang.Element, moduleByStatement map[string]view.ValidatedModule, opts ExportOptions, islands *int, warnings *[]string, popoverSeq *int) (string, error) {
	module, ok := moduleByStatement[source.StatementID]
	if !ok {
		return "", fmt.Errorf("Source statement %q has no validated source binding", source.StatementID)
	}
	content := ""
	if reactiveSource(source) {
		islandID := chapter.prefix + "-i" + strconv.Itoa(*islands+1)
		evaluate := func(values map[string]any) (*openuilang.Element, *openuilang.Session, error) {
			fresh := openuilang.NewSession()
			fresh.Load(chapter.program)
			for target, value := range values {
				fresh.Assign(&openuilang.Binding{Target: target}, value)
			}
			root, problems := fresh.Render()
			if root == nil || len(problems) > 0 {
				return nil, nil, fmt.Errorf("reactive evaluation failed: %v", problems)
			}
			resolved := findSourceStatement(root, source.StatementID)
			if resolved == nil {
				return nil, nil, fmt.Errorf("reactive Source %q disappeared", source.StatementID)
			}
			return resolved, fresh, nil
		}
		island, err := buildReactiveIsland(islandID, source, chapter.session, evaluate, chapter.images, opts.NoJS, popoverSeq)
		if err != nil {
			return "", err
		}
		if island.reactive {
			*islands++
			*warnings = append(*warnings, island.warnings...)
			content = island.html
		}
	}
	if content == "" {
		staticRenderer := &genuiRenderer{images: chapter.images, session: chapter.session, disableControls: true, popoverSeq: popoverSeq, popoverPrefix: chapter.prefix}
		children, err := staticRenderer.renderNodeList(property(source.Props, "children"), false)
		if err != nil {
			return "", err
		}
		content = children
	}
	return renderDualModule(chapter, module, content, popoverSeq, layoutChromeFor(chapter, source.StatementID)), nil
}

func renderChapterGenUI(chapter *exportChapter, opts ExportOptions) (string, int, []string, error) {
	islands := 0
	warnings := []string{}
	popoverSeq := 0
	moduleByStatement := map[string]view.ValidatedModule{}
	for _, module := range chapter.validated.Modules {
		moduleByStatement[module.Statement] = module
	}
	renderer := &genuiRenderer{images: chapter.images, session: chapter.session, disableControls: opts.NoJS, popoverSeq: &popoverSeq, popoverPrefix: chapter.prefix}
	renderer.sourceHandler = func(source *openuilang.Element) (string, error) {
		return renderSourceElement(chapter, source, moduleByStatement, opts, &islands, &warnings, &popoverSeq)
	}
	if len(chapter.layoutBlocks()) > 0 {
		rendered, err := renderChapterLayout(chapter, renderer, moduleByStatement, opts, &islands, &warnings, &popoverSeq)
		if err != nil {
			return rendered, islands, warnings, err
		}
		rendered, err = applyReviewedFigures(chapter, rendered, opts)
		if err != nil {
			return rendered, islands, warnings, err
		}
		rendered, err = applyChapterSignals(chapter, rendered, opts)
		return rendered, islands, warnings, err
	}
	rendered, err := renderer.renderNode(chapter.root, false)
	if err != nil {
		return rendered, islands, warnings, err
	}
	rendered, err = applyReviewedFigures(chapter, rendered, opts)
	if err != nil {
		return rendered, islands, warnings, err
	}
	rendered, err = applyChapterSignals(chapter, rendered, opts)
	return rendered, islands, warnings, err
}

type topLevelSpan struct {
	start int
	end   int
}

func extractTopLevelSpans(doc ast.Node, src []byte) []topLevelSpan {
	var spans []topLevelSpan
	for child := doc.FirstChild(); child != nil; child = child.NextSibling() {
		start, end := astNodeByteSpan(child)
		if start < 0 || end <= start {
			continue
		}
		if end < len(src) {
			if nl := strings.IndexByte(string(src[end:]), '\n'); nl >= 0 {
				end += nl + 1
			} else {
				end = len(src)
			}
		}
		spans = append(spans, topLevelSpan{start: start, end: end})
	}
	return spans
}

func astNodeByteSpan(n ast.Node) (int, int) {
	if lines := n.Lines(); lines != nil && lines.Len() > 0 {
		return lines.At(0).Start, lines.At(lines.Len() - 1).Stop
	}
	start, end := -1, -1
	for child := n.FirstChild(); child != nil; child = child.NextSibling() {
		s, e := astNodeByteSpan(child)
		if s < 0 {
			continue
		}
		if start < 0 || s < start {
			start = s
		}
		if e > end {
			end = e
		}
	}
	return start, end
}

func topLevelEndAfter(spans []topLevelSpan, targetEnd int, fallback int) int {
	for _, sp := range spans {
		if targetEnd >= sp.start && targetEnd <= sp.end {
			return sp.end
		}
	}
	for _, sp := range spans {
		if sp.end >= targetEnd {
			return sp.end
		}
	}
	return fallback
}

func chapterHeaderCutByte(blocks []bundle.Block, spans []topLevelSpan) int {
	foundH1 := false
	cutEnd := -1
	for _, b := range blocks {
		if b.Kind == bundle.BlockKindHeading {
			if !foundH1 {
				if b.HeadingLevel == 1 {
					foundH1 = true
					cutEnd = b.EndByte
				}
				continue
			}
			// Consume an immediately following deck/subtitle (H3+), but stop before H2 sections.
			if b.HeadingLevel >= 3 {
				cutEnd = b.EndByte
				continue
			}
			break
		}
		if foundH1 {
			break
		}
	}
	if cutEnd < 0 {
		return 0
	}
	return topLevelEndAfter(spans, cutEnd, cutEnd)
}

func renderChapterInline(chapter *exportChapter, opts ExportOptions, hybrid bool) (string, int, []string, error) {
	originalRaw := markdown.StripNotes(string(chapter.snap.DocBytes))
	originalBytes := []byte(originalRaw)
	sections := markdown.ExtractSections(originalRaw)
	blocks := bundle.ExtractBlocks(chapter.snap.DocBytes, chapter.snap.Manifest)
	reverse := reverseCitations(chapter.snap.Citations, chapter.validated.Modules)

	referenceParser := goldmark.New(goldmark.WithExtensions(extension.GFM), goldmark.WithParserOptions(parser.WithASTTransformers(util.Prioritized(safeLinkTransformer{}, 900)))).Parser()
	fullPC := parser.NewContext()
	docAST := referenceParser.Parse(text.NewReader(originalBytes), parser.WithContext(fullPC))
	globalRefs := fullPC.References()
	topSpans := extractTopLevelSpans(docAST, originalBytes)

	sectionIndexByKey := make(map[sectionKey]int, len(sections))
	for i, sec := range sections {
		sectionIndexByKey[sectionKey{markdown.NormalizeHeadingText(sec.Heading), sec.Occurrence}] = i
	}
	blockByID := make(map[string]bundle.Block, len(blocks))
	for _, b := range blocks {
		blockByID[b.ID] = b
	}

	islands := 0
	warnings := []string{}
	popoverSeq := 0

	type placedModule struct {
		cutByte int
		order   int
		html    string
	}
	var placed []placedModule

	if chapter.parsed != nil && chapter.root != nil && len(chapter.validated.Modules) > 0 {
		moduleByStatement := make(map[string]view.ValidatedModule, len(chapter.validated.Modules))
		for _, module := range chapter.validated.Modules {
			moduleByStatement[module.Statement] = module
		}
		var sourceElements []*openuilang.Element
		walkIslandElements(chapter.root, func(el *openuilang.Element) {
			if el.Type == "Source" {
				sourceElements = append(sourceElements, el)
			}
		})
		for idx, sourceEl := range sourceElements {
			renderedMod, err := renderSourceElement(chapter, sourceEl, moduleByStatement, opts, &islands, &warnings, &popoverSeq)
			if err != nil {
				return "", 0, nil, err
			}
			// In hybrid mode, elevate the first Source module into the masthead
			// hero canvas right below the article headline/subtitle.
			if hybrid && idx == 0 {
				heroCut := chapterHeaderCutByte(blocks, topSpans)
				heroHTML := `<section class="dr-hybrid-hero" data-hybrid-hero><header class="dr-hybrid-hero-head"><span>核心结构导览</span><span class="dr-hybrid-hero-hint">下滑阅读完整正文与随段图解 ↓</span></header>` + renderedMod + `</section>`
				placed = append(placed, placedModule{cutByte: heroCut, order: idx, html: heroHTML})
				continue
			}
			wrapped := `<div class="dr-inline-module" data-inline-module>` + renderedMod + `</div>`
			module := moduleByStatement[sourceEl.StatementID]

			// Prefer exact paragraph-level placement after the latest cited block.
			cutByte := -1
			if citedSources := chapter.snap.Citations[sourceEl.StatementID]; len(citedSources) > 0 {
				maxBlockEnd := -1
				for _, ids := range citedSources {
					for _, id := range ids {
						if b, ok := blockByID[id]; ok && b.EndByte > maxBlockEnd {
							maxBlockEnd = b.EndByte
						}
					}
				}
				if maxBlockEnd >= 0 {
					cutByte = topLevelEndAfter(topSpans, maxBlockEnd, maxBlockEnd)
				}
			}

			// Fallback to section end when no block citation was provided.
			if cutByte < 0 {
				anchorIdx := -1
				for _, ref := range module.Sections {
					key := sectionKey{markdown.NormalizeHeadingText(ref.Section.Heading), ref.Section.Occurrence}
					if secIdx, ok := sectionIndexByKey[key]; ok && secIdx > anchorIdx {
						anchorIdx = secIdx
					}
				}
				if anchorIdx >= 0 && sections[anchorIdx].Level == 1 && len(sections) > 1 {
					anchorIdx = len(sections) - 1
				}
				if anchorIdx >= 0 && anchorIdx < len(sections) {
					cutByte = markdown.OwnBodyEndByte(originalRaw, sections, anchorIdx)
				} else {
					cutByte = len(originalRaw)
				}
			}
			if cutByte < 0 {
				cutByte = 0
			}
			if cutByte > len(originalRaw) {
				cutByte = len(originalRaw)
			}
			placed = append(placed, placedModule{cutByte: cutByte, order: idx, html: wrapped})
		}
	}

	sort.Slice(placed, func(i, j int) bool {
		if placed[i].cutByte != placed[j].cutByte {
			return placed[i].cutByte < placed[j].cutByte
		}
		return placed[i].order < placed[j].order
	})

	renderProseSlice := func(sliceStart, sliceEnd int) (string, error) {
		if sliceStart >= sliceEnd {
			return "", nil
		}
		sliceRaw := originalRaw[sliceStart:sliceEnd]
		if strings.TrimSpace(sliceRaw) == "" {
			return "", nil
		}
		var sliceSections []markdown.Section
		sectionOffset := -1
		for i, sec := range sections {
			if sec.ByteStart() >= sliceStart && sec.ByteStart() < sliceEnd {
				if sectionOffset < 0 {
					sectionOffset = i
				}
				sliceSections = append(sliceSections, sec)
			}
		}
		if sectionOffset < 0 {
			sectionOffset = 0
		}
		sliceBlocks := make([]bundle.Block, 0, 8)
		for _, b := range blocks {
			if b.StartByte >= sliceStart && b.EndByte <= sliceEnd {
				shifted := b
				shifted.StartByte -= sliceStart
				shifted.EndByte -= sliceStart
				sliceBlocks = append(sliceBlocks, shifted)
			}
		}
		originalHTML, err := renderReadingMarkdown(sliceRaw, chapter.images, globalRefs, readingAnchorOptions{
			sections: sliceSections, sectionOffset: sectionOffset, blocks: sliceBlocks,
			prefix: chapter.prefix, manifest: chapter.snap.Manifest, reverse: reverse,
			originalBranch: true, dualLanguage: chapter.mode != bundle.ReadModeOriginal, sourceLang: chapterSourceLang(chapter),
		})
		if err != nil {
			return "", err
		}
		if chapter.mode == bundle.ReadModeOriginal {
			return `<div class="dr-sec-prose" data-prose-block>` + originalHTML + `</div>`, nil
		}
		translatedRaw := translatedMarkdownSlice(sliceRaw, sliceStart, sliceSections, sliceBlocks, chapter.snap.Translation, chapter.snap.Manifest)
		translatedHTML, err := renderReadingMarkdown(translatedRaw, chapter.images, globalRefs, readingAnchorOptions{
			sections: sliceSections, sectionOffset: sectionOffset, blocks: sliceBlocks,
			prefix: chapter.prefix, manifest: chapter.snap.Manifest, reverse: reverse,
			bilingual: true, dualLanguage: true, sourceLang: chapterSourceLang(chapter),
		})
		if err != nil {
			return "", err
		}
		return `<div class="dr-sec-prose" data-prose-block><div class="dr-translated" lang="` + html.EscapeString(chapter.lang) + `">` + translatedHTML + `</div><div class="dr-orig" lang="` + html.EscapeString(chapterSourceLang(chapter)) + `"><div class="dr-orig-full">` + originalHTML + `</div></div></div>`, nil
	}

	var out strings.Builder
	out.WriteString(`<div class="dr-inline-body">`)
	cursor := 0
	for i := 0; i < len(placed); {
		cut := placed[i].cutByte
		if cut > cursor {
			frag, err := renderProseSlice(cursor, cut)
			if err != nil {
				return "", 0, nil, err
			}
			out.WriteString(frag)
			cursor = cut
		}
		for i < len(placed) && placed[i].cutByte == cut {
			out.WriteString(placed[i].html)
			i++
		}
	}
	if cursor < len(originalRaw) {
		frag, err := renderProseSlice(cursor, len(originalRaw))
		if err != nil {
			return "", 0, nil, err
		}
		out.WriteString(frag)
	}
	if len(chapter.validated.Modules) == 0 {
		out.WriteString(`<p class="dr-inline-empty">本章正文流畅清晰，未附加图解模块。</p>`)
	}
	out.WriteString(`</div>`)
	rendered, err := applyReviewedFigures(chapter, out.String(), opts)
	if err != nil {
		return "", 0, nil, err
	}
	rendered, err = applyChapterSignals(chapter, rendered, opts)
	if err != nil {
		return "", 0, nil, err
	}
	return rendered, islands, warnings, nil
}

func reactiveSource(source *openuilang.Element) bool {
	reactive := false
	walkIslandElements(source, func(el *openuilang.Element) {
		if isIslandControlElement(el) {
			reactive = true
		}
	})
	return reactive
}

// renderDualModule wraps one compiled v3 module in the reader's module frame.
// The chrome decides how much frame that is (ADR 0008 D6): `card` keeps the
// legacy footer with its labelled source chips, while `minimal`/`frameless`
// drop the heavy footer and attach a compact provenance trail directly to the
// block, with the shortcode behind a keyboard-accessible disclosure.
func renderDualModule(chapter *exportChapter, module view.ValidatedModule, content string, popoverSeq *int, chrome string) string {
	revision := chapter.snap.Manifest.Revision
	if revision < 1 {
		revision = 1
	}
	shortCode := fmt.Sprintf("%s·%s@r%d", chapter.snap.Manifest.BundleID, module.Statement, revision)
	moduleAnchor := chapter.prefix + "-g-" + safeAnchorToken(module.Statement)
	if chrome == "" {
		chrome = review.DefaultChrome
	}
	var out strings.Builder
	// Legacy card chrome keeps the exact pre-#36 markup so an existing bundle,
	// its review sheet, and the harness fixtures read byte-identically; the
	// lightweight chrome is an explicit opt-in and names itself in the DOM.
	switch chrome {
	case review.ChromeMinimal:
		out.WriteString(`<section id="` + moduleAnchor + `" class="dr-module dr-chrome-minimal" data-chrome="minimal">`)
	case review.ChromeFrameless:
		out.WriteString(`<section id="` + moduleAnchor + `" class="dr-module dr-chrome-frameless" data-chrome="frameless">`)
	default:
		out.WriteString(`<section id="` + moduleAnchor + `" class="dr-module">`)
	}
	if chrome == review.ChromeCard {
		out.WriteString(content)
		out.WriteString(renderModuleFooter(chapter, module, shortCode, moduleAnchor, popoverSeq, false))
		out.WriteString(`</section>` + "\n")
		return out.String()
	}
	// Lightweight chrome: the provenance trail sits on the block itself and the
	// shortcode lives behind a disclosure, so nothing heavy frames the reading.
	out.WriteString(content)
	out.WriteString(renderModuleFooter(chapter, module, shortCode, moduleAnchor, popoverSeq, true))
	out.WriteString(`</section>` + "\n")
	return out.String()
}

// renderModuleFooter renders the citation back-links and the feedback shortcode.
// compact selects the lightweight inline trail used by minimal/frameless
// chrome: the same targets, in the same order, with the same jump and preview
// contracts, just without the card footer bar.
func renderModuleFooter(chapter *exportChapter, module view.ValidatedModule, shortCode, moduleAnchor string, popoverSeq *int, compact bool) string {
	var out strings.Builder
	if compact {
		out.WriteString(`<p class="dr-citations" data-citations>`)
	} else {
		out.WriteString(`<footer class="dr-module-footer"><div class="dr-source-chips">`)
	}
	chips := 0
	for _, source := range module.Sections {
		targets := chapterCitationTargets(chapter, module.Statement, source)
		for i, target := range targets {
			chips++
			popoverID := nextChapterPopoverID(chapter.prefix, popoverSeq)
			preview := `<span class="dr-preview-text">` + html.EscapeString(target.excerpt) + `</span>`
			if target.translatedExcerpt != "" {
				preview = `<span class="dr-preview-text dr-translated" lang="` + html.EscapeString(chapter.lang) + `">` + html.EscapeString(target.translatedExcerpt) + `</span><span class="dr-preview-text dr-orig" lang="` + html.EscapeString(chapterSourceLang(chapter)) + `">` + html.EscapeString(target.excerpt) + `</span>`
			}
			label, previewLabel := "查看原文 ↗", "预览原文"
			mark := "§1"
			if len(targets) > 1 {
				label = fmt.Sprintf("查看原文 %d ↗", i+1)
				previewLabel = fmt.Sprintf("预览第 %d 段", i+1)
				mark = fmt.Sprintf("§%d", i+1)
			}
			logical := ""
			if target.blockID != "" {
				logical = ` data-jump-block="` + target.blockID + `" data-jump-chapter="` + chapter.prefix + `"`
			}
			if compact {
				out.WriteString(`<span class="dr-source-chip-wrap" data-citation-block="` + target.blockID + `"><a class="dr-source-chip dr-source-mark" href="#` + target.domID + `" data-jump-target="#` + target.domID + `"` + logical + ` data-origin="#` + moduleAnchor + `" aria-label="` + htmlAttr(label) + `"><span aria-hidden="true">` + mark + `</span></a><button type="button" class="dr-preview-button dr-source-mark-preview" popovertarget="` + popoverID + `" aria-label="` + htmlAttr(previewLabel) + `"><span aria-hidden="true">⋯</span></button><span class="dr-source-popover" popover id="` + popoverID + `">` + preview + `</span></span>`)
				continue
			}
			out.WriteString(`<span class="dr-source-chip-wrap" data-citation-block="` + target.blockID + `"><a class="dr-source-chip" href="#` + target.domID + `" data-jump-target="#` + target.domID + `"` + logical + ` data-origin="#` + moduleAnchor + `">` + label + `</a><button type="button" class="dr-preview-button" popovertarget="` + popoverID + `" aria-label="` + previewLabel + `">预览</button><span class="dr-source-popover" popover id="` + popoverID + `">` + preview + `</span></span>`)
		}
	}
	if compact {
		if chips == 0 {
			return ""
		}
		out.WriteString(`</p>`)
		out.WriteString(renderCompactFeedback(shortCode))
		return out.String()
	}
	out.WriteString(`</div><details class="dr-feedback"><summary>反馈码</summary><button type="button" data-copy-code="` + html.EscapeString(shortCode) + `"><code class="dr-shortcode">` + html.EscapeString(shortCode) + `</code><span class="dr-copy-status" data-copy-status aria-live="polite"></span></button></details></footer>`)
	return out.String()
}

// renderCompactFeedback keeps the feedback shortcode reachable and copyable in
// lightweight chrome without a footer bar. The disclosure summary is a real
// focusable control (44px touch target) and the shortcode stays out of the
// reader's way until asked for.
func renderCompactFeedback(shortCode string) string {
	return `<details class="dr-feedback dr-feedback-compact"><summary aria-label="模块反馈码"><span aria-hidden="true">⋯</span></summary><button type="button" data-copy-code="` + html.EscapeString(shortCode) + `"><code class="dr-shortcode">` + html.EscapeString(shortCode) + `</code><span class="dr-copy-status" data-copy-status aria-live="polite"></span></button></details>`
}

func chapterSourceLang(chapter *exportChapter) string {
	if chapter.snap.Manifest.Reader != nil && chapter.snap.Manifest.Reader.SourceLang != "" {
		return chapter.snap.Manifest.Reader.SourceLang
	}
	return "en"
}

func translatedBlockExcerpt(chapter *exportChapter, block bundle.Block) string {
	if chapter.snap.Translation == nil {
		return ""
	}
	entry, ok := chapter.snap.Translation.Entries[block.ID]
	if !ok || entry.SourceHash != block.SourceHash {
		return ""
	}
	return strings.TrimSpace(entry.Text)
}

type chapterCitationTarget struct {
	blockID           string
	domID             string
	excerpt           string
	translatedExcerpt string
}

// chapterCitationTargets preserves every explicitly cited block in order. A
// module without block citations gets a link to its declared section heading,
// never a silent substitute citation to that section's first paragraph.
func chapterCitationTargets(chapter *exportChapter, statement string, source view.ValidatedSourceRef) []chapterCitationTarget {
	blocks := bundle.ExtractBlocks(chapter.snap.DocBytes, chapter.snap.Manifest)
	byID := make(map[string]bundle.Block, len(blocks))
	for _, block := range blocks {
		byID[block.ID] = block
	}
	if citations := chapter.snap.Citations[statement]; citations != nil {
		if ids := citations[source.SourceID]; len(ids) > 0 {
			out := make([]chapterCitationTarget, 0, len(ids))
			for _, id := range ids {
				block, ok := byID[id]
				if !ok {
					continue // shared export validation rejects this before rendering
				}
				out = append(out, chapterCitationTarget{blockID: id, domID: chapter.prefix + "-" + id, excerpt: block.Text, translatedExcerpt: translatedBlockExcerpt(chapter, block)})
			}
			return out
		}
	}
	key := sectionKey{markdown.NormalizeHeadingText(source.Section.Heading), source.Section.Occurrence}
	for _, block := range blocks {
		if block.Kind == bundle.BlockKindHeading && markdown.NormalizeHeadingText(block.SectionHeading) == key.heading && block.SectionOccurrence == key.occurrence {
			return []chapterCitationTarget{{blockID: block.ID, domID: chapter.prefix + "-" + block.ID, excerpt: block.Text, translatedExcerpt: translatedBlockExcerpt(chapter, block)}}
		}
	}
	for _, section := range markdown.ExtractSections(string(chapter.snap.DocBytes)) {
		if (sectionKey{markdown.NormalizeHeadingText(section.Heading), section.Occurrence}) != key {
			continue
		}
		if chapter.snap.Manifest.IsSynthetic(section.Heading, section.Occurrence) {
			id := syntheticSectionBlockID(section)
			translated := ""
			metadata := syntheticSectionMetadata(chapter.snap.Manifest, section)
			if chapter.mode != bundle.ReadModeOriginal {
				translated = metadata.TranslatedHeading
			}
			return []chapterCitationTarget{{blockID: id, domID: chapter.prefix + "-" + id, excerpt: section.Heading, translatedExcerpt: translated}}
		}
	}
	return nil
}

func renderChapterReading(chapter *exportChapter, includeGenUI bool) (string, error) {
	originalRaw := markdown.StripNotes(string(chapter.snap.DocBytes))
	sections := markdown.ExtractSections(originalRaw)
	blocks := bundle.ExtractBlocks(chapter.snap.DocBytes, chapter.snap.Manifest)
	reverse := map[string][]string{}
	if includeGenUI {
		reverse = reverseCitations(chapter.snap.Citations, chapter.validated.Modules)
	}
	dualLanguage := chapter.mode != bundle.ReadModeOriginal
	originalHTML, err := renderReadingMarkdown(originalRaw, chapter.images, nil, readingAnchorOptions{
		sections: sections, blocks: blocks, prefix: chapter.prefix, manifest: chapter.snap.Manifest,
		reverse: reverse, originalBranch: true, dualLanguage: dualLanguage, sourceLang: chapterSourceLang(chapter),
	})
	if err != nil {
		return "", err
	}
	if chapter.mode == bundle.ReadModeOriginal {
		return originalHTML, nil
	}
	translatedRaw := translatedMarkdown(originalRaw, blocks, chapter.snap.Translation, chapter.snap.Manifest)
	translatedHTML, err := renderReadingMarkdown(translatedRaw, chapter.images, nil, readingAnchorOptions{
		sections: sections, blocks: blocks, prefix: chapter.prefix, manifest: chapter.snap.Manifest,
		reverse: reverse, bilingual: true, dualLanguage: true, sourceLang: chapterSourceLang(chapter),
	})
	if err != nil {
		return "", err
	}
	return `<div class="dr-translated" lang="` + html.EscapeString(chapter.lang) + `">` + translatedHTML + `</div><div class="dr-orig" lang="` + html.EscapeString(chapterSourceLang(chapter)) + `"><div class="dr-orig-full">` + originalHTML + `</div></div>`, nil
}

var markdownImageAltRE = regexp.MustCompile(`!\[[^\]]*\]`)

type translationReplacement struct {
	start, end int
	text       string
}

func translatedMarkdown(originalRaw string, blocks []bundle.Block, layer *bundle.TranslationLayer, manifest bundle.Manifest) string {
	return translatedMarkdownSlice(originalRaw, 0, markdown.ExtractSections(originalRaw), blocks, layer, manifest)
}

func translatedMarkdownSlice(sliceRaw string, sliceStart int, sliceSections []markdown.Section, blocks []bundle.Block, layer *bundle.TranslationLayer, manifest bundle.Manifest) string {
	if layer == nil {
		layer = &bundle.TranslationLayer{Entries: map[string]bundle.TranslationEntry{}}
	}
	replacements := make([]translationReplacement, 0, len(blocks))
	for _, section := range sliceSections {
		if !manifest.IsSynthetic(section.Heading, section.Occurrence) {
			continue
		}
		translatedHeading := ""
		for _, synthetic := range manifest.SyntheticSections {
			if strings.EqualFold(strings.Join(strings.Fields(synthetic.Heading), " "), strings.Join(strings.Fields(section.Heading), " ")) && synthetic.Occurrence == section.Occurrence {
				translatedHeading = strings.TrimSpace(synthetic.TranslatedHeading)
				break
			}
		}
		if translatedHeading == "" {
			continue
		}
		relStart := section.ByteStart() - sliceStart
		if relStart < 0 || relStart > len(sliceRaw) {
			continue
		}
		lineEnd := strings.IndexByte(sliceRaw[relStart:], '\n')
		if lineEnd < 0 {
			lineEnd = len(sliceRaw)
		} else {
			lineEnd += relStart
		}
		prefix := strings.Repeat("#", section.Level) + " "
		replacements = append(replacements, translationReplacement{start: relStart, end: lineEnd, text: prefix + translatedHeading})
	}
	for _, block := range blocks {
		entry, ok := layer.Entries[block.ID]
		if !ok || entry.SourceHash != block.SourceHash || block.StartByte < 0 || block.EndByte > len(sliceRaw) || block.StartByte > block.EndByte {
			continue
		}
		text := entry.Text
		if block.Kind == bundle.BlockKindImageAlt {
			segment := sliceRaw[block.StartByte:block.EndByte]
			label := markdownImageAltRE.FindStringIndex(segment)
			if label == nil {
				continue
			}
			escapedAlt := strings.NewReplacer(`\`, `\\`, `[`, `\[`, `]`, `\]`).Replace(text)
			text = segment[:label[0]] + "![" + escapedAlt + "]" + segment[label[1]:]
		}
		replacements = append(replacements, translationReplacement{start: block.StartByte, end: block.EndByte, text: text})
	}
	sort.Slice(replacements, func(i, j int) bool { return replacements[i].start > replacements[j].start })
	out := sliceRaw
	for _, replacement := range replacements {
		out = out[:replacement.start] + replacement.text + out[replacement.end:]
	}
	return out
}

func reverseCitations(citations bundle.CitationMap, modules []view.ValidatedModule) map[string][]string {
	live := make(map[string]bool, len(modules))
	for _, module := range modules {
		live[module.Statement] = true
	}
	out := map[string][]string{}
	for statement, sources := range citations {
		if !live[statement] {
			continue
		}
		for _, ids := range sources {
			for _, id := range ids {
				if len(out[id]) > 0 && out[id][len(out[id])-1] == statement {
					continue
				}
				out[id] = append(out[id], statement)
			}
		}
	}
	for id := range out {
		sort.Strings(out[id])
		unique := out[id][:0]
		for _, statement := range out[id] {
			if len(unique) == 0 || unique[len(unique)-1] != statement {
				unique = append(unique, statement)
			}
		}
		out[id] = unique
	}
	return out
}

func runtimeCSPHash() string {
	sum := sha256.Sum256([]byte(runtimeJS))
	return base64.StdEncoding.EncodeToString(sum[:])
}
