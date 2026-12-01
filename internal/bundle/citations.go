package bundle

import (
	"fmt"
	"sort"
	"strings"

	"deepread/internal/markdown"
)

// CitationError identifies one invalid statement/source/block relationship.
// It implements ErrorCode so CLI and export callers can retain a stable,
// machine-readable validation failure without importing the view package.
type CitationError struct {
	Code      string `json:"code"`
	Statement string `json:"statement,omitempty"`
	SourceID  string `json:"sourceId,omitempty"`
	BlockID   string `json:"blockId,omitempty"`
	Path      string `json:"path,omitempty"`
	Message   string `json:"message"`
}

func (e *CitationError) Error() string {
	location := e.Path
	if location == "" {
		location = "citation"
	}
	return fmt.Sprintf("%s (%s): %s", e.Code, location, e.Message)
}

func (e *CitationError) ErrorCode() string { return e.Code }

// ValidateCitations verifies the complete citation graph against the current
// document and the modules in the current view. No fallback to a section's
// first paragraph is permitted: every declared block must be explicit, live,
// and owned by the section bound to its source ID.
func ValidateCitations(docBytes []byte, manifest Manifest, citations CitationMap, modules []ModuleBinding) error {
	blocks := ExtractBlocks(docBytes, manifest)
	blockByID := make(map[string]Block, len(blocks))
	for _, block := range blocks {
		blockByID[block.ID] = block
	}
	moduleByStatement := make(map[string]ModuleBinding, len(modules))
	for _, module := range modules {
		moduleByStatement[module.Statement] = module
	}

	for _, statement := range sortedCitationStatements(citations) {
		sources := citations[statement]
		module, ok := moduleByStatement[statement]
		if !ok {
			return &CitationError{
				Code: "CITATION_STATEMENT_NOT_FOUND", Statement: statement,
				Path:    "/citations/" + statement,
				Message: fmt.Sprintf("cited statement %q does not exist in the current view", statement),
			}
		}
		bindings := moduleCitationSections(module)
		for _, sourceID := range sortedCitationSources(sources) {
			ids := sources[sourceID]
			binding, ok := bindings[sourceID]
			if !ok {
				return &CitationError{
					Code: "CITATION_SOURCE_MISMATCH", Statement: statement, SourceID: sourceID,
					Path:    "/citations/" + statement + "/" + sourceID,
					Message: fmt.Sprintf("source %q does not belong to statement %q", sourceID, statement),
				}
			}
			for i, blockID := range ids {
				path := fmt.Sprintf("/citations/%s/%s/%d", statement, sourceID, i)
				block, ok := blockByID[strings.TrimSpace(blockID)]
				if !ok {
					return &CitationError{
						Code: "CITATION_BLOCK_NOT_FOUND", Statement: statement, SourceID: sourceID, BlockID: blockID,
						Path: path, Message: fmt.Sprintf("cited block %q does not exist in the current document", blockID),
					}
				}
				if markdown.NormalizeHeadingText(block.SectionHeading) != markdown.NormalizeHeadingText(binding.Heading) || block.SectionOccurrence != binding.Occurrence {
					return &CitationError{
						Code: "CITATION_BLOCK_SECTION_MISMATCH", Statement: statement, SourceID: sourceID, BlockID: blockID,
						Path:    path,
						Message: fmt.Sprintf("block %q belongs to section %q occurrence %d, not source section %q occurrence %d", blockID, block.SectionHeading, block.SectionOccurrence, binding.Heading, binding.Occurrence),
					}
				}
			}
		}
	}
	return nil
}

// PruneCitations removes only orphaned or inconsistent inherited entries.
// Valid citations belonging to untouched modules are preserved verbatim.
func PruneCitations(docBytes []byte, manifest Manifest, citations CitationMap, modules []ModuleBinding) CitationMap {
	blocks := ExtractBlocks(docBytes, manifest)
	blockByID := make(map[string]Block, len(blocks))
	for _, block := range blocks {
		blockByID[block.ID] = block
	}
	moduleByStatement := make(map[string]ModuleBinding, len(modules))
	for _, module := range modules {
		moduleByStatement[module.Statement] = module
	}
	out := CitationMap{}
	for _, statement := range sortedCitationStatements(citations) {
		module, ok := moduleByStatement[statement]
		if !ok {
			continue
		}
		bindings := moduleCitationSections(module)
		for _, sourceID := range sortedCitationSources(citations[statement]) {
			binding, ok := bindings[sourceID]
			if !ok {
				continue
			}
			ids := make([]string, 0, len(citations[statement][sourceID]))
			for _, blockID := range citations[statement][sourceID] {
				block, ok := blockByID[blockID]
				if !ok || markdown.NormalizeHeadingText(block.SectionHeading) != markdown.NormalizeHeadingText(binding.Heading) || block.SectionOccurrence != binding.Occurrence {
					continue
				}
				ids = append(ids, blockID)
			}
			if len(ids) == 0 {
				continue
			}
			if out[statement] == nil {
				out[statement] = map[string][]string{}
			}
			out[statement][sourceID] = ids
		}
	}
	return out
}

// MergeCitationsForCommit validates newly supplied citations strictly, overlays
// them on the inherited map, then prunes inherited entries orphaned by the new
// view. Explicit bad input is never silently discarded.
func MergeCitationsForCommit(docBytes []byte, manifest Manifest, inherited, supplied CitationMap, modules []ModuleBinding) (CitationMap, error) {
	if supplied != nil {
		if err := ValidateCitations(docBytes, manifest, supplied, modules); err != nil {
			return nil, err
		}
	}
	merged := CitationMap{}
	for statement, sources := range inherited {
		for sourceID, ids := range sources {
			if merged[statement] == nil {
				merged[statement] = map[string][]string{}
			}
			merged[statement][sourceID] = append([]string(nil), ids...)
		}
	}
	for statement, sources := range supplied {
		for sourceID, ids := range sources {
			if merged[statement] == nil {
				merged[statement] = map[string][]string{}
			}
			merged[statement][sourceID] = append([]string(nil), ids...)
		}
	}
	return PruneCitations(docBytes, manifest, merged, modules), nil
}

func moduleCitationSections(module ModuleBinding) map[string]SourceBinding {
	out := make(map[string]SourceBinding, len(module.Sections)+1)
	for _, binding := range module.Sections {
		occurrence := binding.Occurrence
		if occurrence < 1 {
			occurrence = 1
		}
		binding.Occurrence = occurrence
		out[binding.SourceID] = binding
	}
	if len(out) == 0 && module.SourceID != "" {
		occurrence := module.Occurrence
		if occurrence < 1 {
			occurrence = 1
		}
		out[module.SourceID] = SourceBinding{SourceID: module.SourceID, Heading: module.Heading, Occurrence: occurrence}
	}
	return out
}

func sortedCitationStatements(citations CitationMap) []string {
	out := make([]string, 0, len(citations))
	for statement := range citations {
		out = append(out, statement)
	}
	sort.Strings(out)
	return out
}

func sortedCitationSources(sources map[string][]string) []string {
	out := make([]string, 0, len(sources))
	for sourceID := range sources {
		out = append(out, sourceID)
	}
	sort.Strings(out)
	return out
}
