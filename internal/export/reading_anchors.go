package export

import (
	"fmt"
	"html"
	"strings"
	"unicode"

	"deepread/internal/bundle"
	"deepread/internal/markdown"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	gmrenderer "github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/util"
)

// readingAnchorOptions binds one AST rendering pass to the logical blocks
// extracted from the immutable source document. translated and original faces
// use the same logical IDs; originalBranch changes only physical DOM IDs.
type readingAnchorOptions struct {
	sections       []markdown.Section
	sectionOffset  int
	blocks         []bundle.Block
	prefix         string
	manifest       bundle.Manifest
	reverse        map[string][]string
	bilingual      bool
	originalBranch bool
	dualLanguage   bool
	sourceLang     string
}

// renderReadingMarkdown parses and renders Markdown once. Logical anchors are
// emitted by the block node renderers themselves, not inferred by a second
// regular-expression pass over HTML tags.
func renderReadingMarkdown(raw string, images *imageTransformer, refs []parser.Reference, opts readingAnchorOptions) (string, error) {
	transformers := []util.PrioritizedValue{util.Prioritized(safeLinkTransformer{}, 900)}
	if images != nil {
		transformers = append(transformers, util.Prioritized(images, 901))
	}
	anchors := &readingAnchorRenderer{opts: opts, open: map[ast.Node]bundle.Block{}}
	renderer := goldmark.New(
		goldmark.WithExtensions(extension.GFM),
		goldmark.WithParserOptions(parser.WithASTTransformers(transformers...)),
		goldmark.WithRendererOptions(gmrenderer.WithNodeRenderers(util.Prioritized(anchors, 100))),
	)
	pc := parser.NewContext()
	for _, ref := range refs {
		pc.AddReference(ref)
	}
	var out strings.Builder
	source := []byte(markdown.StripNotes(raw))
	if err := renderer.Convert(source, &out, parser.WithContext(pc)); err != nil {
		return "", err
	}
	if images != nil && images.err != nil {
		return "", images.err
	}
	if anchors.blockIndex != len(opts.blocks) {
		return "", fmt.Errorf("AST logical block alignment consumed %d of %d blocks", anchors.blockIndex, len(opts.blocks))
	}
	if anchors.sectionIndex != len(opts.sections) {
		return "", fmt.Errorf("AST section alignment consumed %d of %d headings", anchors.sectionIndex, len(opts.sections))
	}
	return out.String(), nil
}

type readingAnchorRenderer struct {
	opts         readingAnchorOptions
	sectionIndex int
	blockIndex   int
	open         map[ast.Node]bundle.Block
}

func (r *readingAnchorRenderer) RegisterFuncs(reg gmrenderer.NodeRendererFuncRegisterer) {
	reg.Register(ast.KindHeading, r.renderHeading)
	reg.Register(ast.KindParagraph, r.renderParagraph)
	reg.Register(ast.KindListItem, r.renderListItem)
	reg.Register(extast.KindTableCell, r.renderTableCell)
}

func (r *readingAnchorRenderer) branchPrefix() string {
	if r.opts.dualLanguage && r.opts.originalBranch {
		return r.opts.prefix + "-orig"
	}
	return r.opts.prefix
}

func (r *readingAnchorRenderer) reverseHTML(blockID string) string {
	var out strings.Builder
	for _, statement := range r.opts.reverse[blockID] {
		target := r.opts.prefix + "-g-" + safeAnchorToken(statement)
		out.WriteString(`<a class="dr-citation-reverse" href="#` + target + `" data-jump-genui="#` + target + `">↩ 图解</a>`)
	}
	return out.String()
}

func (r *readingAnchorRenderer) takeBlock(kinds ...string) (bundle.Block, error) {
	if r.blockIndex >= len(r.opts.blocks) {
		return bundle.Block{}, fmt.Errorf("AST produced an unexpected %s block after all logical blocks were consumed", strings.Join(kinds, "/"))
	}
	block := r.opts.blocks[r.blockIndex]
	matched := false
	for _, kind := range kinds {
		if block.Kind == kind {
			matched = true
			break
		}
	}
	if !matched {
		return bundle.Block{}, fmt.Errorf("AST logical block alignment at %s: rendered %s, next logical block %s is %s", block.ID, strings.Join(kinds, "/"), block.ID, block.Kind)
	}
	r.blockIndex++
	return block, nil
}

func (r *readingAnchorRenderer) renderHeading(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	n := node.(*ast.Heading)
	if !entering {
		if block, ok := r.open[n]; ok && r.opts.bilingual && block.Kind != bundle.BlockKindImageAlt {
			_, _ = fmt.Fprintf(w, `<span class="dr-orig-inline" lang="%s">%s</span>`, html.EscapeString(r.sourceLanguage()), html.EscapeString(block.Text))
		}
		_, _ = fmt.Fprintf(w, "</h%d>\n", n.Level)
		return ast.WalkContinue, nil
	}
	if r.sectionIndex >= len(r.opts.sections) {
		return ast.WalkStop, fmt.Errorf("AST produced more headings than the logical section map")
	}
	section := r.opts.sections[r.sectionIndex]
	sectionNumber := r.opts.sectionOffset + r.sectionIndex + 1
	r.sectionIndex++

	synthetic := r.opts.manifest.IsSynthetic(section.Heading, section.Occurrence)
	block := bundle.Block{}
	var err error
	logicalID := ""
	if synthetic {
		logicalID = syntheticSectionBlockID(section)
	} else {
		block, err = r.takeBlock(bundle.BlockKindHeading)
		if err != nil {
			return ast.WalkStop, err
		}
		logicalID = block.ID
		r.open[n] = block
	}
	prefix := r.branchPrefix()
	sectionID := fmt.Sprintf("%s-s%02d", prefix, sectionNumber)
	blockDOMID := prefix + "-" + logicalID
	_, _ = fmt.Fprintf(w, `<span id="%s" class="dr-block-anchor" aria-hidden="true"></span>`, blockDOMID)
	class := ""
	generated := ""
	if synthetic {
		class = "dr-sec-break"
		metadata := syntheticSectionMetadata(r.opts.manifest, section)
		generated = ` data-synthetic-heading="true" data-generated="true"`
		if language := syntheticSectionLanguage(r.opts.manifest, metadata, section); language != "" {
			generated += ` data-heading-language="` + html.EscapeString(language) + `"`
		}
	}
	targetOnly := synthetic && r.opts.originalBranch && syntheticHeadingIsTargetOnly(r.opts.manifest, section)
	if targetOnly {
		class += " dr-synthetic-placeholder"
	}
	_, _ = fmt.Fprintf(w, `<h%d id="%s" data-block-id="%s" data-block="%s" class="%s"%s>`, n.Level, sectionID, logicalID, logicalID, class, generated)
	if targetOnly {
		// Keep a zero-height logical anchor in the source face without leaking
		// target-language generated text into the original HTML branch.
		return ast.WalkSkipChildren, nil
	}
	_, _ = w.WriteString(r.reverseHTML(logicalID))
	return ast.WalkContinue, nil
}

func (r *readingAnchorRenderer) renderParagraph(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	n := node.(*ast.Paragraph)
	if _, inList := n.Parent().(*ast.ListItem); inList {
		if entering {
			_, _ = w.WriteString("<p>")
		} else {
			_, _ = w.WriteString("</p>\n")
		}
		return ast.WalkContinue, nil
	}
	if !entering {
		if block, ok := r.open[n]; ok && r.opts.bilingual && block.Kind != bundle.BlockKindImageAlt {
			_, _ = fmt.Fprintf(w, `<span class="dr-orig-inline" lang="%s">%s</span>`, html.EscapeString(r.sourceLanguage()), html.EscapeString(block.Text))
		}
		_, _ = w.WriteString("</p>\n")
		return ast.WalkContinue, nil
	}
	if strings.TrimSpace(plainInlineText(n, source)) == "" {
		_, _ = w.WriteString("<p>")
		return ast.WalkContinue, nil
	}
	block, err := r.takeBlock(bundle.BlockKindParagraph, bundle.BlockKindQuote, bundle.BlockKindImageAlt)
	if err != nil {
		return ast.WalkStop, err
	}
	r.open[n] = block
	prefix := r.branchPrefix()
	_, _ = fmt.Fprintf(w, `<p id="%s-%s" data-block-id="%s" data-block="%s" class="dr-reading-block">`, prefix, block.ID, block.ID, block.ID)
	_, _ = w.WriteString(r.reverseHTML(block.ID))
	return ast.WalkContinue, nil
}

func (r *readingAnchorRenderer) renderListItem(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	n := node.(*ast.ListItem)
	if !entering {
		if block, ok := r.open[n]; ok && r.opts.bilingual {
			_, _ = fmt.Fprintf(w, `<span class="dr-orig-inline" lang="%s">%s</span>`, html.EscapeString(r.sourceLanguage()), html.EscapeString(block.Text))
		}
		_, _ = w.WriteString("</li>\n")
		return ast.WalkContinue, nil
	}
	ownText := ""
	for child := n.FirstChild(); child != nil; child = child.NextSibling() {
		switch child.(type) {
		case *ast.Paragraph, *ast.TextBlock:
			ownText += plainInlineText(child, source) + " "
		}
	}
	if strings.TrimSpace(ownText) == "" {
		_, _ = w.WriteString("<li>")
		return ast.WalkContinue, nil
	}
	block, err := r.takeBlock(bundle.BlockKindListItem)
	if err != nil {
		return ast.WalkStop, err
	}
	r.open[n] = block
	prefix := r.branchPrefix()
	_, _ = fmt.Fprintf(w, `<li id="%s-%s" data-block-id="%s" data-block="%s" class="dr-reading-block">`, prefix, block.ID, block.ID, block.ID)
	_, _ = w.WriteString(r.reverseHTML(block.ID))
	if first := n.FirstChild(); first != nil {
		if _, tight := first.(*ast.TextBlock); !tight {
			_ = w.WriteByte('\n')
		}
	}
	return ast.WalkContinue, nil
}

func (r *readingAnchorRenderer) renderTableCell(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	n := node.(*extast.TableCell)
	tag := "td"
	if n.Parent() != nil && n.Parent().Kind() == extast.KindTableHeader {
		tag = "th"
	}
	if !entering {
		if block, ok := r.open[n]; ok && r.opts.bilingual {
			_, _ = fmt.Fprintf(w, `<span class="dr-orig-inline" lang="%s">%s</span>`, html.EscapeString(r.sourceLanguage()), html.EscapeString(block.Text))
		}
		_, _ = fmt.Fprintf(w, "</%s>\n", tag)
		return ast.WalkContinue, nil
	}
	alignment := ""
	if n.Alignment != extast.AlignNone {
		alignment = ` style="text-align:` + n.Alignment.String() + `"`
	}
	if strings.TrimSpace(plainInlineText(n, source)) == "" {
		_, _ = fmt.Fprintf(w, "<%s%s>", tag, alignment)
		return ast.WalkContinue, nil
	}
	block, err := r.takeBlock(bundle.BlockKindTableCell)
	if err != nil {
		return ast.WalkStop, err
	}
	r.open[n] = block
	prefix := r.branchPrefix()
	_, _ = fmt.Fprintf(w, `<%s id="%s-%s" data-block-id="%s" data-block="%s" class="dr-reading-block"%s>`, tag, prefix, block.ID, block.ID, block.ID, alignment)
	_, _ = w.WriteString(r.reverseHTML(block.ID))
	return ast.WalkContinue, nil
}

func (r *readingAnchorRenderer) sourceLanguage() string {
	if r.opts.sourceLang != "" {
		return r.opts.sourceLang
	}
	if r.opts.manifest.Reader != nil && r.opts.manifest.Reader.SourceLang != "" {
		return r.opts.manifest.Reader.SourceLang
	}
	return "en"
}

func syntheticSectionBlockID(section markdown.Section) string {
	identity := fmt.Sprintf("synthetic:%s#%d", markdown.NormalizeHeadingText(section.Heading), section.Occurrence)
	return "b" + bundle.BlockSourceHash(identity)
}

func syntheticSectionMetadata(manifest bundle.Manifest, section markdown.Section) bundle.SyntheticSection {
	normalized := markdown.NormalizeHeadingText(section.Heading)
	for _, metadata := range manifest.SyntheticSections {
		if markdown.NormalizeHeadingText(metadata.Heading) == normalized && metadata.Occurrence == section.Occurrence {
			return metadata
		}
	}
	return bundle.SyntheticSection{}
}

func syntheticSectionLanguage(manifest bundle.Manifest, metadata bundle.SyntheticSection, section markdown.Section) string {
	if metadata.Language != "" {
		return metadata.Language
	}
	if metadata.TargetLang != "" {
		return metadata.TargetLang
	}
	if manifest.Reader != nil && manifest.Reader.TargetLang != "" && (metadata.Generated || strings.ContainsFunc(section.Heading, func(r rune) bool { return unicode.Is(unicode.Han, r) })) {
		return manifest.Reader.TargetLang
	}
	return ""
}

func syntheticHeadingIsTargetOnly(manifest bundle.Manifest, section markdown.Section) bool {
	metadata := syntheticSectionMetadata(manifest, section)
	language := syntheticSectionLanguage(manifest, metadata, section)
	if language == "" {
		return false
	}
	source := "en"
	if manifest.Reader != nil && manifest.Reader.SourceLang != "" {
		source = manifest.Reader.SourceLang
	}
	return !strings.EqualFold(language, source)
}

func plainInlineText(n ast.Node, source []byte) string {
	var out strings.Builder
	_ = ast.Walk(n, func(current ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch typed := current.(type) {
		case *ast.Text:
			segment := typed.Segment
			if segment.Start >= 0 && segment.Stop <= len(source) && segment.Start <= segment.Stop {
				out.Write(segment.Value(source))
			}
		case *ast.String:
			out.Write(typed.Value)
		case *ast.AutoLink:
			out.Write(typed.Label(source))
		}
		return ast.WalkContinue, nil
	})
	return out.String()
}
