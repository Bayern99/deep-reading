package testkit

// Synthetic support for the #34 Reviewed Reading Record suites. Every fixture is
// original synthetic prose: no periodical text, no private artwork, and no
// machine paths ever enter a fixture.

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"time"

	"deepread/internal/bundle"
	"deepread/internal/review"
	"deepread/internal/view"
	"deepread/internal/viz"
)

// ReviewProse is one synthetic prose block: an H1, an H2, or a paragraph.
type ReviewProse struct {
	Kind string // "h1", "h2", "p"
	EN   string
	ZH   string
}

// ReviewImage is one generated original figure of a reviewed chapter.
type ReviewImage struct {
	Path      string // chapter-relative, e.g. assets/figure-1.png
	Alt       string
	AltZH     string
	Seed      int
	Caption   string
	CaptionZH string
}

// ReviewContext exposes the live chapters' blocks and figure digest to the
// record builder, so a fixture never hard-codes a content-addressed id.
type ReviewContext struct {
	Blocks      []bundle.Block
	ImagePath   string
	ImageDigest string
}

// Block resolves the live block whose normalized text equals text.
func (c ReviewContext) Block(text string) (bundle.Block, error) {
	want := bundle.NormalizeBlockText(text)
	for _, block := range c.Blocks {
		if bundle.NormalizeBlockText(block.Text) == want {
			return block, nil
		}
	}
	return bundle.Block{}, fmt.Errorf("synthetic chapter has no block with text %q", text)
}

// ReviewedFixture is a materialized synthetic chapter carrying a review record.
type ReviewedFixture struct {
	Dir         string
	DocPath     string
	Manifest    bundle.Manifest
	Blocks      []bundle.Block
	ImagePath   string
	ImageDigest string
	Record      review.Record
}

// BuildReviewedChapter writes one synthetic chapter, its parallel zh-CN
// translation, one generated original image, and the reviewed record the build
// callback returns.
func BuildReviewedChapter(root, title string, prose []ReviewProse, figure *ReviewImage, build func(ReviewContext) (review.Record, error)) (*ReviewedFixture, error) {
	dir := root
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o755); err != nil {
		return nil, err
	}
	var raw strings.Builder
	translations := map[string]string{}
	for _, block := range prose {
		if block.Kind == "h1" || block.Kind == "h2" {
			raw.WriteString(strings.Repeat("#", map[string]int{"h1": 1, "h2": 2}[block.Kind]) + " " + block.EN + "\n\n")
		} else {
			raw.WriteString(block.EN + "\n\n")
		}
		translations[bundle.NormalizeBlockText(block.EN)] = block.ZH
	}
	imagePath := ""
	imageDigest := ""
	if figure != nil {
		payload, err := reviewPNG(figure.Seed)
		if err != nil {
			return nil, err
		}
		imagePath = figure.Path
		absolute := filepath.Join(dir, filepath.FromSlash(figure.Path))
		if err := os.MkdirAll(filepath.Dir(absolute), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(absolute, payload, 0o644); err != nil {
			return nil, err
		}
		imageDigest = bundle.SHA256Hex(payload)
		raw.WriteString("![" + figure.Alt + "](" + figure.Path + ")\n\n")
		if figure.Caption != "" {
			if figure.CaptionZH == "" {
				return nil, fmt.Errorf("synthetic figure %q has no zh-CN caption", figure.Path)
			}
			raw.WriteString(figure.Caption + "\n\n")
		}
		translations[bundle.NormalizeBlockText(figure.Alt)] = figure.AltZH
		if figure.Caption != "" {
			translations[bundle.NormalizeBlockText(figure.Caption)] = figure.CaptionZH
		}
	}
	docPath := filepath.Join(dir, "chapter.md")
	docRaw := raw.String()
	if err := os.WriteFile(docPath, []byte(docRaw), 0o644); err != nil {
		return nil, err
	}
	manifest := bundle.Manifest{
		SchemaVersion: bundle.ManifestSchemaVersion,
		BundleID:      "RV",
		DocID:         "chapter.md",
		Revision:      0,
		SourceDigest:  bundle.SHA256Hex([]byte(docRaw)),
		Profile:       bundle.ProfileCanvas,
		Reader:        &bundle.ReaderConfig{SourceLang: "en", TargetLang: "zh-CN", Mode: bundle.ReadModeTranslated},
	}
	if err := bundle.SaveManifest(docPath, manifest); err != nil {
		return nil, err
	}
	blocks := bundle.ExtractBlocks([]byte(docRaw), manifest)
	entries := make([]bundle.TranslationEntry, 0, len(blocks))
	for _, block := range blocks {
		zh, ok := translations[bundle.NormalizeBlockText(block.Text)]
		if !ok {
			return nil, fmt.Errorf("synthetic reviewed fixture has no zh-CN translation for %q", block.Text)
		}
		entries = append(entries, bundle.TranslationEntry{ID: block.ID, SourceHash: block.SourceHash, Text: zh})
	}
	if _, err := bundle.ApplyTranslations(docPath, "zh-CN", entries); err != nil {
		return nil, err
	}
	record, err := build(ReviewContext{Blocks: blocks, ImagePath: imagePath, ImageDigest: imageDigest})
	if err != nil {
		return nil, err
	}
	fixture := &ReviewedFixture{
		Dir: dir, DocPath: docPath, Manifest: manifest, Blocks: blocks,
		ImagePath: imagePath, ImageDigest: imageDigest, Record: record,
	}
	if err := review.Save(docPath, record); err != nil {
		return nil, err
	}
	_ = title
	return fixture, nil
}

// CompileReviewed compiles and commits the fixture's record for one language.
func (f *ReviewedFixture) CompileReviewed(lang string) (review.CommitResult, error) {
	return review.Commit(f.DocPath, review.CommitOptions{Lang: lang, WriteCitations: true})
}

// TranslatedSidecarPath returns the v3 sidecar path of the fixture.
func (f *ReviewedFixture) TranslatedSidecarPath() string { return bundle.ViewPath(f.DocPath) }

// reviewPNG draws one deterministic synthetic figure: never a private scan.
func reviewPNG(seed int) ([]byte, error) {
	const width, height = 160, 90
	canvas := image.NewRGBA(image.Rect(0, 0, width, height))
	background := color.RGBA{R: 248, G: 246, B: 241, A: 255}
	axes := color.RGBA{R: 38, G: 44, B: 52, A: 255}
	bar := color.RGBA{R: uint8(60 + seed*17), G: uint8(96 + seed*11), B: 120, A: 255}
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			canvas.Set(x, y, background)
		}
	}
	for x := 12; x < width-8; x++ {
		canvas.Set(x, height-12, axes)
	}
	for y := 10; y < height-12; y++ {
		canvas.Set(12, y, axes)
	}
	for index := 0; index < 3; index++ {
		heightBar := 16 + (index*11+seed*7)%48
		left := 24 + index*40
		for x := left; x < left+24; x++ {
			for y := height - 13 - heightBar; y < height-13; y++ {
				canvas.Set(x, y, bar)
			}
		}
	}
	var buffer bytes.Buffer
	if err := png.Encode(&buffer, canvas); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

// CompileStatements validates a compiled statement set as a formal delivery.
func CompileStatements(docPath string, statements []string, sources map[string]view.SourceRef, profile string) error {
	docBytes, err := os.ReadFile(docPath)
	if err != nil {
		return err
	}
	_, err = view.ValidateForDelivery(docPath, docBytes, statements, sources, profile, "", "")
	return err
}

// LocalizedNumber builds one structured reviewed amount with per-language unit
// labels. Every fixture that quotes a unit must use it: a translated delivery
// may never print an English unit inside Chinese prose.
func LocalizedNumber(amount, unit string, labels map[string]string) *review.Number {
	return &review.Number{Amount: amount, Unit: unit, UnitLabels: labels}
}

// ---------------------------------------------------------------------------
// Editorial graphics fixture (ADR 0008 S3–S4: Plot, Diagram, AnnotatedImage,
// faithful metric tables). Every label is original synthetic wording.
// ---------------------------------------------------------------------------

const (
	// GraphicRiskProse is the reported-risk paragraph.
	GraphicRiskProseEN = "The reviewed risk reduction is 36 percent at 4,000 steps and 47 percent at 7,000 steps."
	GraphicRiskProseZH = "经审阅的风险降低为：四千步时 36%，七千步时 47%。"
	// GraphicAssumptionProse is the note that the source never explains its 2%.
	GraphicAssumptionProseEN = "The report adds a further 2 percent without stating whether it means percentage points or a relative reduction."
	GraphicAssumptionProseZH = "报告再加 2%，但没有说明是百分点还是相对降低。"
	// GraphicFlowProse is the review-loop paragraph.
	GraphicFlowProseEN = "A review step feeds corrected samples back to the intake stage."
	GraphicFlowProseZH = "复核环节把修正后的样本回填到采集阶段。"
	// GraphicTableProse is the indicator-table paragraph.
	GraphicTableProseEN = "Four synthetic indicators describe the same river reach."
	GraphicTableProseZH = "四项合成指标描述同一段河道。"
)

// BuildGraphicChapter writes one synthetic reviewed chapter that declares a Plot,
// a cyclic Diagram, an AnnotatedImage, and four faithful metric tables.
func BuildGraphicChapter(root string) (*ReviewedFixture, error) {
	prose := []ReviewProse{
		{Kind: "h1", EN: "Synthetic Graphic Ledger", ZH: "合成图形账本"},
		{Kind: "h2", EN: "Steps and risk", ZH: "步骤与风险"},
		{Kind: "p", EN: GraphicRiskProseEN, ZH: GraphicRiskProseZH},
		{Kind: "p", EN: GraphicAssumptionProseEN, ZH: GraphicAssumptionProseZH},
		{Kind: "h2", EN: "How the review loop works", ZH: "复核回路如何工作"},
		{Kind: "p", EN: GraphicFlowProseEN, ZH: GraphicFlowProseZH},
		{Kind: "p", EN: GraphicTableProseEN, ZH: GraphicTableProseZH},
	}
	figure := &ReviewImage{
		Path: "assets/figure-1.png", Alt: "Synthetic overview chart of the river reach", AltZH: "合成河道总览图",
		Seed: 5, Caption: "Synthetic overview of the same river reach.", CaptionZH: "同一段河道的合成总览图。",
	}
	return BuildReviewedChapter(root, "Synthetic Graphic Ledger", prose, figure, func(ctx ReviewContext) (review.Record, error) {
		riskBlock, err := ctx.Block(GraphicRiskProseEN)
		if err != nil {
			return review.Record{}, err
		}
		assumptionBlock, err := ctx.Block(GraphicAssumptionProseEN)
		if err != nil {
			return review.Record{}, err
		}
		flowBlock, err := ctx.Block(GraphicFlowProseEN)
		if err != nil {
			return review.Record{}, err
		}
		tableBlock, err := ctx.Block(GraphicTableProseEN)
		if err != nil {
			return review.Record{}, err
		}
		value := func(amount string) *review.Number {
			return LocalizedNumber(amount, "%", map[string]string{"zh-CN": "%", "en": "%", "ja": "%"})
		}
		expressions := []review.Expression{
			{ID: "title:chapter", Langs: map[string]review.ExpressionText{
				"zh-CN": {Text: "合成图形账本"}, "en": {Text: "Synthetic Graphic Ledger"}}},
		}
		for _, claim := range []struct{ id, zh, en string }{
			{"c-risk", "报告的风险降低为四千步 36%、七千步 47%。", "The reported risk reduction is 36% at 4,000 steps and 47% at 7,000 steps."},
			{"c-risk-gap", "一万步的降低值在原文中没有报告。", "The source does not report the reduction at 10,000 steps."},
			{"c-assumption", "报告再加 2%，但没有说明是百分点还是相对降低。", "The report adds a further 2% without stating whether it is percentage points or relative."},
			{"q-assumption", "该 2% 的口径在原文中没有说明。", "The source never states the basis of that 2%."},
			{"c-intake", "采集样本是流程的第一步。", "Sample intake is the first step."},
			{"c-validation", "校验口径是流程的第二步。", "Definition validation is the second step."},
			{"c-review", "复核环节是流程的第三步。", "The review step is the third step."},
			{"c-feedback", "复核结果会回填到采集环节。", "The review result feeds back into intake."},
			{"c-figure", "原始总览图由两处证据标注。", "The original overview figure carries two callouts."},
			{"c-tables", "四项指标描述同一段河道。", "Four indicators describe the same river reach."},
		} {
			expressions = append(expressions, review.Expression{
				ID: "claim:" + claim.id,
				Langs: map[string]review.ExpressionText{
					"zh-CN": {Text: claim.zh},
					"en":    {Text: claim.en},
				},
			})
		}
		expressions = append(expressions,
			review.Expression{ID: "media:m-figure", Langs: map[string]review.ExpressionText{
				"zh-CN": {Text: "原始总览图"}, "en": {Text: "Original overview figure"}}},
			review.Expression{ID: "caption:m-figure", Langs: map[string]review.ExpressionText{
				"zh-CN": {Text: "同一段河道的合成总览图。"}, "en": {Text: "Synthetic overview of the same river reach."}}},
		)
		record := review.Record{
			SchemaVersion: review.SchemaVersion,
			ChapterID:     "graphics",
			Langs:         []string{"zh-CN", "en"},
			Expressions:   expressions,
			Evidence: []review.Evidence{
				{ID: "e-risk", ChapterID: "graphics", BlockID: riskBlock.ID, SourceHash: riskBlock.SourceHash,
					Excerpt: riskBlock.Text, ExcerptHash: bundle.BlockSourceHash(bundle.NormalizeBlockText(riskBlock.Text))},
				{ID: "e-assumption", ChapterID: "graphics", BlockID: assumptionBlock.ID, SourceHash: assumptionBlock.SourceHash,
					Excerpt: assumptionBlock.Text, ExcerptHash: bundle.BlockSourceHash(bundle.NormalizeBlockText(assumptionBlock.Text))},
				{ID: "e-flow", ChapterID: "graphics", BlockID: flowBlock.ID, SourceHash: flowBlock.SourceHash,
					Excerpt: flowBlock.Text, ExcerptHash: bundle.BlockSourceHash(bundle.NormalizeBlockText(flowBlock.Text))},
				{ID: "e-table", ChapterID: "graphics", BlockID: tableBlock.ID, SourceHash: tableBlock.SourceHash,
					Excerpt: tableBlock.Text, ExcerptHash: bundle.BlockSourceHash(bundle.NormalizeBlockText(tableBlock.Text))},
				{ID: "e-figure", ChapterID: "graphics", AssetPath: ctx.ImagePath, AssetSHA256: ctx.ImageDigest, FigureIndex: 1},
			},
			Claims: []review.Claim{
				{ID: "c-risk", Kind: review.KindReported, Evidence: []string{"e-risk"},
					Meaning: review.Meaning{Subject: "报告的风险降低", Unit: "%", Period: "2024",
						Definition: "风险降低", GeographyLevel: "区域", Value: value("36")}},
				{ID: "c-risk-gap", Kind: review.KindAttributed, Evidence: []string{"e-risk", "e-assumption"},
					Meaning: review.Meaning{Subject: "一万步的降低值未报告", Unit: "%", Period: "2024", Definition: "风险降低"}},
				{ID: "c-assumption", Kind: review.KindAttributed, Evidence: []string{"e-assumption"},
					Meaning:  review.Meaning{Subject: "未说明口径的 2%", Unit: "%", Period: "2024", Definition: "风险降低"},
					Requires: []string{"q-assumption"}},
				{ID: "q-assumption", Kind: review.KindAttributed, Evidence: []string{"e-assumption"},
					Meaning: review.Meaning{Subject: "假设口径未说明的限定"}},
				{ID: "c-intake", Kind: review.KindReported, Evidence: []string{"e-flow"}, Meaning: review.Meaning{Subject: "采集样本"}},
				{ID: "c-validation", Kind: review.KindReported, Evidence: []string{"e-flow"}, Meaning: review.Meaning{Subject: "校验口径"}},
				{ID: "c-review", Kind: review.KindReported, Evidence: []string{"e-flow"}, Meaning: review.Meaning{Subject: "复核环节"}},
				{ID: "c-feedback", Kind: review.KindReported, Evidence: []string{"e-flow"}, Meaning: review.Meaning{Subject: "复核回填"}},
				{ID: "c-figure", Kind: review.KindReported, Evidence: []string{"e-figure", "e-table"}, Meaning: review.Meaning{Subject: "原始图表证据"}},
				{ID: "c-tables", Kind: review.KindReported, Evidence: []string{"e-table"}, Meaning: review.Meaning{Subject: "四项指标表"}},
			},
			Path: []review.PathItem{
				{ID: "path-risk", Kind: review.PathClaim, Heading: "Steps and risk", ClaimIDs: []string{"c-risk"}},
				{ID: "path-gap", Kind: review.PathClaim, ClaimIDs: []string{"c-risk-gap"}},
				{ID: "path-assumption", Kind: review.PathClaim, ClaimIDs: []string{"c-assumption"}},
				{ID: "path-caveat", Kind: review.PathClaim, ClaimIDs: []string{"q-assumption"}},
				{ID: "path-flow", Kind: review.PathClaim, Heading: "How the review loop works", ClaimIDs: []string{"c-intake", "c-validation", "c-review", "c-feedback"}},
				{ID: "path-figure", Kind: review.PathClaim, ClaimIDs: []string{"c-figure"}},
				{ID: "path-media", Kind: review.PathMedia, MediaID: "m-figure"},
				{ID: "path-tables", Kind: review.PathClaim, ClaimIDs: []string{"c-tables"}},
			},
			Media: []review.Media{{
				ID: "m-figure", AssetPath: ctx.ImagePath, AssetSHA256: ctx.ImageDigest,
				Role: review.MediaPrimaryEvidence, Disposition: review.DispositionKeepOnPath, Target: "c-figure",
			}},
			Graphics: GraphicDeclarations(ctx, riskBlock.ID, assumptionBlock.ID),
		}
		return record, nil
	})
}

// GraphicDeclarations returns the four editorial graphics the reviewed chapter
// declares. Evidence block ids are passed in so a hotspot always points at a live
// paragraph.
func GraphicDeclarations(ctx ReviewContext, riskBlockID, assumptionBlockID string) []review.Graphic {
	point := func(value float64) *float64 { return &value }
	return []review.Graphic{
		{
			ID: "p-risk", Kind: review.GraphicPlot,
			Title: "步骤数与风险降低", Subtitle: "报告值与两种未说明口径的假设",
			Note: "合成数据：36% 与 47% 为报告值，一万步为原文未报告。", Source: "来源：合成报告，2024。",
			Requires: []string{"q-assumption"},
			Plot: &viz.Plot{
				ID: "p-risk", Title: "步骤数与风险降低", Strategy: viz.StrategyReflow,
				X: viz.PlotAxis{Label: "步骤数", Scale: "band"},
				Y: viz.PlotAxis{Label: "风险降低（%）", Scale: "linear", Unit: "%", Ticks: 4},
				Series: []viz.PlotSeries{
					{ID: "reported", Name: "报告值", ClaimID: "c-risk", Kind: "line",
						Meta: viz.SeriesMeta{Unit: "%", Period: "2024", Definition: "风险降低", GeographyLevel: "区域"},
						Points: []viz.Point{
							{X: "4000", Y: point(36), ClaimID: "c-risk"},
							{X: "7000", Y: point(47), ClaimID: "c-risk"},
							{X: "10000", Unreported: true, ClaimID: "c-risk-gap"},
						}},
					{ID: "points", Name: "百分点假设", ClaimID: "c-assumption", Kind: "line", Dash: true,
						Meta: viz.SeriesMeta{Unit: "%", Period: "2024", Definition: "风险降低", GeographyLevel: "区域"},
						Points: []viz.Point{
							{X: "4000", Y: point(36)},
							{X: "7000", Y: point(47)},
							{X: "10000", Y: point(49), ClaimID: "c-assumption"},
						}},
					{ID: "relative", Name: "相对假设", ClaimID: "c-assumption", Kind: "line", Dash: true,
						Meta: viz.SeriesMeta{Unit: "%", Period: "2024", Definition: "风险降低", GeographyLevel: "区域"},
						Points: []viz.Point{
							{X: "4000", Y: point(36)},
							{X: "7000", Y: point(47)},
							{X: "10000", Y: point(48.06), ClaimID: "c-assumption"},
						}},
				},
				Unreported: []viz.UnreportedRegion{{ID: "gap", From: 2, To: 2.95, ClaimID: "c-risk-gap"}},
				Annotations: []viz.PlotAnnotation{
					{ID: "a-points", Text: "假设：+2 个百分点", ClaimID: "c-assumption", Mark: "callout", X: "10000", Y: point(49)},
					{ID: "a-relative", Text: "假设：相对降低 2%", ClaimID: "c-assumption", Mark: "text", X: "4000", Y: point(36)},
				},
			},
		},
		{
			ID: "d-loop", Kind: review.GraphicDiagram,
			Title: "采集与复核回路", Note: "合成流程：复核结果回填采集环节。", Source: "来源：合成流程说明。",
			Diagram: &viz.Diagram{
				ID: "d-loop", Title: "采集与复核回路", Strategy: viz.StrategyReflow, Direction: "right",
				Nodes: []viz.DNode{
					{ID: "n1", Label: "采集样本", ClaimID: "c-intake", Group: "g-main"},
					{ID: "n2", Label: "校验口径", ClaimID: "c-validation", Group: "g-main"},
					{ID: "n3", Label: "复核环节", ClaimID: "c-review", Group: "g-main"},
				},
				Edges: []viz.DEdge{
					{ID: "e1", From: "n1", To: "n2", Kind: viz.EdgeSequence, Label: "移交", ClaimID: "c-validation"},
					{ID: "e2", From: "n2", To: "n3", Kind: viz.EdgeSequence, Label: "提交", ClaimID: "c-review"},
					{ID: "e3", From: "n3", To: "n1", Kind: viz.EdgeFeedback, Label: "反馈修正", ClaimID: "c-feedback"},
				},
				Groups: []viz.DGroup{{ID: "g-main", Label: "主流程"}},
			},
		},
		{
			ID: "img-evidence", Kind: review.GraphicAnnotatedImage,
			Title: "原始总览图的标注", Note: "合成标注：两处证据各绑定一个段落。",
			Image: &viz.AnnotatedImage{
				ID: "img-evidence", Title: "原始总览图的标注", Strategy: viz.StrategyReflow,
				Src: "assets/figure-1.png", Alt: "合成河道总览图", Width: 160, Height: 90,
				Hotspots: []viz.Hotspot{
					{Number: 1, Label: "报告的风险降低", ClaimID: "c-risk", EvidenceBlock: riskBlockID, X: 22, Y: 34, Size: 44},
					{Number: 2, Label: "未说明口径的 2%", ClaimID: "c-assumption", EvidenceBlock: assumptionBlockID, X: 68, Y: 62, Size: 44},
				},
			},
		},
		{
			ID: "t-indicators", Kind: review.GraphicMetricTables,
			Title: "四项指标表", Note: "合成指标：每项指标保留单位与对照列。",
			Source: "来源：合成指标表。",
			Tables: []viz.TableSpec{
				indicatorTable("t1", "流量", "立方米每秒", "Latest", []viz.TableRow{
					{Cells: []string{"春季", "82.4", "立方米每秒"}, ComparisonCells: []string{"Spring"}, ClaimID: "c-tables"},
					{Cells: []string{"秋季", "61.2", "立方米每秒"}, ComparisonCells: []string{"Autumn"}, ClaimID: "c-tables"},
				}),
				indicatorTable("t2", "含沙量", "克每升", "Latest", []viz.TableRow{
					{Cells: []string{"上游", "1.20", "克每升"}, ComparisonCells: []string{"Upstream"}, ClaimID: "c-tables"},
					{Cells: []string{"下游", "3.45", "克每升"}, ComparisonCells: []string{"Downstream"}, ClaimID: "c-tables"},
				}),
				indicatorTable("t3", "水位", "米", "Latest", []viz.TableRow{
					{Cells: []string{"汛期", "4.8", "米"}, ComparisonCells: []string{"Flood season"}, ClaimID: "c-tables"},
					{Cells: []string{"枯期", "1.6", "米"}, ComparisonCells: []string{"Dry season"}, ClaimID: "c-tables"},
				}),
				indicatorTable("t4", "监测站", "个", "Latest", []viz.TableRow{
					{Cells: []string{"自动", "24", "个"}, ComparisonCells: []string{"Automatic"}, ClaimID: "c-tables"},
					{Cells: []string{"人工", "6", "个"}, ComparisonCells: []string{"Manual"}, ClaimID: "c-tables"},
				}),
			},
		},
	}
}

func indicatorTable(id, subject, unit, comparison string, rows []viz.TableRow) viz.TableSpec {
	return viz.TableSpec{
		ID: id, Title: subject, ComparisonLabel: "对照",
		Columns: []viz.ColumnSpec{
			{Label: "指标", Comparison: "Indicator", Kind: "label"},
			{Label: "最新", Comparison: comparison, Kind: "value"},
			{Label: "单位", Comparison: "Unit", Kind: "unit"},
		},
		Rows: rows,
	}
}

// AttachBriefedReviewRecord writes and compiles one approved, minimal Reviewed
// Reading Record for one chapter of a book fixture: one claim over its first
// paragraph, the parallel wording for lang, and a reading path that presents it.
//
// A design brief's signature may only declare claim ids its reviewed record
// carries, so a briefed fixture chapter must be a reviewed chapter. This helper
// keeps such a fixture two lines long instead of a hand-written record per test.
func AttachBriefedReviewRecord(chapter Chapter, claimID, lang, surface string) error {
	docBytes, err := os.ReadFile(chapter.DocPath)
	if err != nil {
		return err
	}
	manifest, _, err := bundle.LoadManifest(chapter.DocPath, docBytes)
	if err != nil {
		return err
	}
	blocks := bundle.ExtractBlocks(docBytes, manifest)
	target := bundle.Block{}
	for _, block := range blocks {
		if block.Kind == bundle.BlockKindParagraph {
			target = block
			break
		}
	}
	if target.ID == "" {
		return fmt.Errorf("chapter %s has no paragraph to bind a reviewed claim to", chapter.DocPath)
	}
	record := review.Record{
		SchemaVersion: review.SchemaVersion,
		ChapterID:     chapter.Slug,
		Langs:         []string{"en", lang},
		Evidence: []review.Evidence{{
			ID: "e-brief", BlockID: target.ID, SourceHash: target.SourceHash,
			Excerpt: target.Text, ExcerptHash: bundle.BlockSourceHash(bundle.NormalizeBlockText(target.Text)),
		}},
		Claims: []review.Claim{{
			ID: claimID, Kind: review.KindReported, Evidence: []string{"e-brief"},
			Meaning: review.Meaning{Subject: "经审阅的合成主张", Unit: "份", Precision: "0",
				Value: &review.Number{Amount: "1", Unit: "份"}},
		}},
		Path: []review.PathItem{{
			ID: "path-" + claimID, Kind: review.PathClaim, Heading: target.Text, ClaimIDs: []string{claimID},
		}},
		Expressions: []review.Expression{{
			ID: "claim:" + claimID,
			Langs: map[string]review.ExpressionText{
				"en": {Text: "The reviewed synthetic claim.", BlockRef: target.ID},
				lang: {Text: "经审阅的合成主张。", BlockRef: target.ID},
			},
		}},
	}
	record = review.SignWithSurface(record, "synthetic-brief-reviewer", review.VerdictApproved,
		"approved with chapter design", "2026-12-06T00:00:00Z", surface)
	if err := review.Save(chapter.DocPath, record); err != nil {
		return err
	}
	_, err = review.Commit(chapter.DocPath, review.CommitOptions{
		Lang: lang, WriteCitations: true, RequireApproved: true,
		PresentationSurface: surface, Now: time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC),
	})
	return err
}
