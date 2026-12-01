package bundle

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const ReadingPlanSchemaVersion = 1

const (
	TierFlagship = "flagship"
	TierStandard = "standard"
	TierReadOnly = "read_only"
	TierExclude  = "exclude"
)

var ErrInvalidReadingPlan = errors.New("invalid reading plan")

// ReadingPlan is the durable editorial scope contract for an EPUB book. The
// Chapters map is keyed by stableId when available; slug, title, and one-based
// index are also accepted by the CLI and export resolver.
type ReadingPlan struct {
	SchemaVersion   int                           `json:"schemaVersion"`
	Scope           string                        `json:"scope"`
	ConfirmedByUser bool                          `json:"confirmedByUser"`
	ConfirmedNote   string                        `json:"confirmedNote,omitempty"`
	Chapters        map[string]ReadingPlanChapter `json:"chapters"`
}

type ReadingPlanChapter struct {
	Tier   string `json:"tier"`
	Role   string `json:"role,omitempty"`
	Reason string `json:"reason,omitempty"`
}

type ReadingPlanOptions struct {
	Init          bool
	Show          bool
	Confirm       bool
	Scope         string
	ConfirmedNote string
	Assignments   map[string][]string
}

// ReadingPlanBookChapter is the stable book identity used to validate plan
// coverage. A confirmed plan must explicitly account for every chapter.
type ReadingPlanBookChapter struct {
	Index    int    `json:"index"`
	StableID string `json:"stableId"`
	Slug     string `json:"slug"`
	Title    string `json:"title"`
	Role     string `json:"role"`
}

type planBookManifest struct {
	Chapters []ReadingPlanBookChapter `json:"chapters"`
}

func ReadingPlanPath(bookDir string) string {
	return filepath.Join(bookDir, ".deepread", "reading-plan.json")
}

// DefaultTierForRole provides a conservative proposal, never a confirmation.
func DefaultTierForRole(role string) string {
	switch role {
	case "cover", "promo", "section_divider":
		return TierExclude
	case "brief", "indicator_table":
		return TierReadOnly
	default:
		return TierStandard
	}
}

func ValidReadingTier(tier string) bool {
	switch tier {
	case TierFlagship, TierStandard, TierReadOnly, TierExclude:
		return true
	}
	return false
}

// ConfigureReadingPlan initializes, updates, confirms, or reads a book plan.
// A book-root advisory lock covers the entire read-modify-write transaction,
// and the final rename is rooted in the opened .deepread directory.
func ConfigureReadingPlan(bookDir string, opts ReadingPlanOptions) (ReadingPlan, error) {
	root, err := os.OpenRoot(bookDir)
	if err != nil {
		return ReadingPlan{}, fmt.Errorf("open book directory: %w", err)
	}
	defer root.Close()
	metaRoot, err := openReadingPlanMetaRoot(root)
	if err != nil {
		return ReadingPlan{}, err
	}
	defer metaRoot.Close()
	lock, err := openRegularLockInRoot(metaRoot, ".lock")
	if err != nil {
		return ReadingPlan{}, fmt.Errorf("open book reading-plan lock: %w", err)
	}
	defer lock.Close()
	unlock, err := lockFileExclusive(lock)
	if err != nil {
		return ReadingPlan{}, fmt.Errorf("acquire book reading-plan lock: %w", err)
	}
	defer unlock()
	return configureReadingPlanLocked(root, metaRoot, opts)
}

func openReadingPlanMetaRoot(root *os.Root) (*os.Root, error) {
	if err := root.Mkdir(".deepread", 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
		return nil, fmt.Errorf("create book metadata directory: %w", err)
	}
	info, err := root.Lstat(".deepread")
	if err != nil {
		return nil, fmt.Errorf("inspect book metadata directory: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return nil, fmt.Errorf("%w: book .deepread must be a real directory, not a symlink", ErrInvalidReadingPlan)
	}
	metaRoot, err := root.OpenRoot(".deepread")
	if err != nil {
		return nil, fmt.Errorf("open book metadata directory: %w", err)
	}
	return metaRoot, nil
}

func configureReadingPlanLocked(root, metaRoot *os.Root, opts ReadingPlanOptions) (ReadingPlan, error) {
	rawBook, err := ReadRegularFileInRoot(root, "book.json", MaxBookMetadataBytes)
	if err != nil {
		return ReadingPlan{}, fmt.Errorf("open book.json: %w", err)
	}
	var book planBookManifest
	if err := json.Unmarshal(rawBook, &book); err != nil {
		return ReadingPlan{}, fmt.Errorf("parse book.json: %w", err)
	}
	if len(book.Chapters) == 0 {
		return ReadingPlan{}, fmt.Errorf("%w: book.json contains no chapters", ErrInvalidReadingPlan)
	}

	plan := ReadingPlan{}
	planExists := true
	rawPlan, err := ReadRegularFileInRoot(metaRoot, "reading-plan.json", 1<<20)
	if errors.Is(err, fs.ErrNotExist) {
		planExists = false
	} else if err != nil {
		return ReadingPlan{}, err
	} else if err := json.Unmarshal(rawPlan, &plan); err != nil {
		return ReadingPlan{}, fmt.Errorf("%w: parse reading-plan.json: %v", ErrInvalidReadingPlan, err)
	}
	if !planExists {
		if !opts.Init && !opts.Confirm {
			return ReadingPlan{}, fmt.Errorf("%w: reading-plan.json not found (run `deepread plan <book-dir> --init` first)", fs.ErrNotExist)
		}
		plan = proposedReadingPlan(book)
	}
	if plan.Chapters == nil {
		plan.Chapters = map[string]ReadingPlanChapter{}
	}
	if plan.SchemaVersion == 0 {
		plan.SchemaVersion = ReadingPlanSchemaVersion
	}
	hasAssignments := false
	for _, selectors := range opts.Assignments {
		if len(selectors) > 0 {
			hasAssignments = true
			break
		}
	}
	scopeProvided := strings.TrimSpace(opts.Scope) != ""
	if opts.Show && (opts.Init || opts.Confirm || hasAssignments || scopeProvided) {
		return ReadingPlan{}, fmt.Errorf("%w: --show is read-only and cannot be combined with plan mutations", ErrInvalidReadingPlan)
	}
	if scopeProvided {
		plan.Scope = strings.TrimSpace(opts.Scope)
	}
	if strings.TrimSpace(plan.Scope) == "" && !plan.ConfirmedByUser {
		plan.Scope = "selected chapters"
	}
	if opts.Init {
		// Ensure chapters added since an earlier proposal receive a default tier.
		defaults := proposedReadingPlan(book)
		for key, chapter := range defaults.Chapters {
			if _, exists := plan.Chapters[key]; !exists {
				plan.Chapters[key] = chapter
			}
		}
	}
	if err := applyPlanAssignments(&plan, book, opts.Assignments); err != nil {
		return ReadingPlan{}, err
	}
	// Scope and tier changes describe a new editorial selection. They cannot
	// inherit approval of the previous selection; an explicit same-command
	// confirmation is the only exception.
	if (opts.Init || hasAssignments || scopeProvided) && !opts.Confirm {
		plan.ConfirmedByUser = false
		plan.ConfirmedNote = ""
	}
	if opts.Confirm {
		plan.ConfirmedByUser = true
		plan.ConfirmedNote = strings.TrimSpace(opts.ConfirmedNote)
	}
	if err := ValidateReadingPlanForBook(plan, book.Chapters); err != nil {
		return ReadingPlan{}, err
	}
	if opts.Show {
		return plan, nil
	}
	if !opts.Init && !opts.Confirm && !hasAssignments && !scopeProvided {
		return plan, nil
	}
	data, err := json.MarshalIndent(plan, "", "  ")
	if err != nil {
		return ReadingPlan{}, err
	}
	if err := writeReadingPlanAtomic(metaRoot, append(data, '\n')); err != nil {
		return ReadingPlan{}, fmt.Errorf("write reading plan: %w", err)
	}
	return plan, nil
}

func writeReadingPlanAtomic(metaRoot *os.Root, data []byte) error {
	var tmp *os.File
	var tmpName string
	for attempts := 0; attempts < 100; attempts++ {
		var nonce [12]byte
		if _, err := rand.Read(nonce[:]); err != nil {
			return err
		}
		tmpName = ".reading-plan-" + hex.EncodeToString(nonce[:]) + ".tmp"
		var err error
		tmp, err = metaRoot.OpenFile(tmpName, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o644)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return err
		}
		break
	}
	if tmp == nil {
		return fmt.Errorf("allocate rooted reading-plan temporary file")
	}
	defer metaRoot.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return metaRoot.Rename(tmpName, "reading-plan.json")
}

func proposedReadingPlan(book planBookManifest) ReadingPlan {
	plan := ReadingPlan{SchemaVersion: ReadingPlanSchemaVersion, Scope: "selected chapters", Chapters: map[string]ReadingPlanChapter{}}
	for i, chapter := range book.Chapters {
		key := chapter.StableID
		if key == "" {
			key = chapter.Slug
		}
		if key == "" {
			key = strconv.Itoa(i + 1)
		}
		plan.Chapters[key] = ReadingPlanChapter{Tier: DefaultTierForRole(chapter.Role), Role: chapter.Role}
	}
	return plan
}

func applyPlanAssignments(plan *ReadingPlan, book planBookManifest, assignments map[string][]string) error {
	// Fixed tier order makes a selector appearing under several flags deterministic.
	for _, tier := range []string{TierFlagship, TierStandard, TierReadOnly, TierExclude} {
		for _, selector := range assignments[tier] {
			matched := false
			for i, chapter := range book.Chapters {
				if !planChapterSelectorMatches(selector, i, chapter.Index, chapter.StableID, chapter.Slug, chapter.Title) {
					continue
				}
				key := chapter.StableID
				if key == "" {
					key = chapter.Slug
				}
				if key == "" {
					key = strconv.Itoa(i + 1)
				}
				entry := plan.Chapters[key]
				entry.Tier = tier
				if entry.Role == "" {
					entry.Role = chapter.Role
				}
				plan.Chapters[key] = entry
				matched = true
			}
			if !matched {
				return fmt.Errorf("%w: chapter selector %q for tier %s matched no chapter", ErrNotFound, selector, tier)
			}
		}
	}
	return nil
}

func planChapterSelectorMatches(selector string, zeroIndex, index int, stableID, slug, title string) bool {
	selector = strings.TrimSpace(selector)
	if selector == "all" {
		return true
	}
	if index == 0 {
		index = zeroIndex + 1
	}
	if selector == stableID || selector == slug || selector == title || selector == strconv.Itoa(index) {
		return true
	}
	parts := strings.Split(selector, "-")
	if len(parts) <= 2 {
		start, err := strconv.Atoi(parts[0])
		if err == nil && start >= 1 {
			end := start
			if len(parts) == 2 {
				end, err = strconv.Atoi(parts[1])
			}
			return err == nil && end >= start && index >= start && index <= end
		}
	}
	return false
}

func ValidateReadingPlan(plan ReadingPlan) error {
	if plan.SchemaVersion != ReadingPlanSchemaVersion {
		return fmt.Errorf("%w: unsupported schemaVersion %d", ErrInvalidReadingPlan, plan.SchemaVersion)
	}
	if strings.TrimSpace(plan.Scope) == "" {
		return fmt.Errorf("%w: scope must not be empty", ErrInvalidReadingPlan)
	}
	for key, chapter := range plan.Chapters {
		if strings.TrimSpace(key) == "" || !ValidReadingTier(chapter.Tier) {
			return fmt.Errorf("%w: chapter %q has unsupported tier %q", ErrInvalidReadingPlan, key, chapter.Tier)
		}
	}
	return nil
}

// ValidateReadingPlanForBook additionally enforces complete, unambiguous
// coverage for confirmed plans. Unmentioned chapters must never silently
// inherit the default included tier, and keys from another book are rejected.
func ValidateReadingPlanForBook(plan ReadingPlan, chapters []ReadingPlanBookChapter) error {
	if err := ValidateReadingPlan(plan); err != nil {
		return err
	}
	if !plan.ConfirmedByUser {
		return nil
	}
	if len(chapters) == 0 {
		return fmt.Errorf("%w: confirmed plan cannot cover a book with no chapters", ErrInvalidReadingPlan)
	}
	if len(plan.Chapters) == 0 {
		return fmt.Errorf("%w: confirmed plan has no chapter assignments", ErrInvalidReadingPlan)
	}
	keys := make([]string, 0, len(plan.Chapters))
	for key := range plan.Chapters {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		matched := false
		for i, chapter := range chapters {
			index := chapter.Index
			if index == 0 {
				index = i + 1
			}
			if key == chapter.StableID || key == chapter.Slug || key == chapter.Title || key == strconv.Itoa(index) {
				matched = true
				break
			}
		}
		if !matched {
			return fmt.Errorf("%w: confirmed plan contains unknown chapter %q", ErrInvalidReadingPlan, key)
		}
	}
	for i, chapter := range chapters {
		if _, ok := plan.TierFor(i, chapter.Index, chapter.StableID, chapter.Slug, chapter.Title); !ok {
			identity := chapter.StableID
			if identity == "" {
				identity = chapter.Slug
			}
			if identity == "" {
				identity = strconv.Itoa(i + 1)
			}
			return fmt.Errorf("%w: confirmed plan has no assignment for current book chapter %q", ErrInvalidReadingPlan, identity)
		}
	}
	return nil
}

func ReadReadingPlanInRoot(root *os.Root) (ReadingPlan, bool, error) {
	raw, err := ReadRegularFileInRoot(root, ".deepread/reading-plan.json", 1<<20)
	if errors.Is(err, fs.ErrNotExist) {
		return ReadingPlan{}, false, nil
	}
	if err != nil {
		return ReadingPlan{}, true, err
	}
	var plan ReadingPlan
	if err := json.Unmarshal(raw, &plan); err != nil {
		return ReadingPlan{}, true, fmt.Errorf("%w: parse reading-plan.json: %v", ErrInvalidReadingPlan, err)
	}
	if err := ValidateReadingPlan(plan); err != nil {
		return ReadingPlan{}, true, err
	}
	return plan, true, nil
}

// TierFor resolves stableId, slug, title, and one-based index keys. The bool is
// false when the plan has no explicit entry for this chapter.
func (p ReadingPlan) TierFor(zeroIndex, index int, stableID, slug, title string) (ReadingPlanChapter, bool) {
	if index == 0 {
		index = zeroIndex + 1
	}
	for _, key := range []string{stableID, slug, strconv.Itoa(index), title} {
		if key == "" {
			continue
		}
		if chapter, ok := p.Chapters[key]; ok {
			return chapter, true
		}
	}
	return ReadingPlanChapter{}, false
}
