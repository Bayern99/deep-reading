package review_test

// Positive and negative synthetic archetypes for the editorial graphics layer
// (ADR 0008 S3–S4). Every fixture is original synthetic prose: no periodical
// text, no private artwork, no machine paths.

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"deepread/internal/review"
	"deepread/internal/testkit"
	"deepread/internal/viz"
)

func buildGraphicsFixture(t *testing.T) (*testkit.ReviewedFixture, review.Record) {
	t.Helper()
	fixture, err := testkit.BuildGraphicChapter(t.TempDir())
	if err != nil {
		t.Fatalf("build graphics fixture: %v", err)
	}
	return fixture, fixture.Record
}

func TestGraphicsCompileToRichFigureAndVF3Fallback(t *testing.T) {
	fixture, record := buildGraphicsFixture(t)
	compiled, err := review.Compile(record, inputFor(t, fixture), review.CompileOptions{Lang: "zh-CN", RequireApproved: false})
	if err != nil {
		t.Fatalf("compile reviewed chapter with graphics: %v", err)
	}
	if compiled.Report.Graphics != 4 {
		t.Fatalf("expected four declared graphics, got %d", compiled.Report.Graphics)
	}
	statements := strings.Join(compiled.Statements, "\n")
	for _, graphic := range record.Graphics {
		module := review.GraphicModuleName(graphic.ID)
		if !strings.Contains(statements, module+" = Source(") {
			t.Fatalf("the v3 fallback has no module %q:\n%s", module, statements)
		}
	}
	// The v3 fallback is a faithful table, never a coordinate figure.
	if !strings.Contains(statements, "Table([") {
		t.Fatalf("the compiled fallback carries no table:\n%s", statements)
	}
	if strings.Contains(statements, "Plot(") || strings.Contains(statements, "Diagram(") {
		t.Fatal("the v3 sidecar may not carry non-catalog graphics components")
	}
	for _, graphic := range record.Graphics {
		graphicID := graphic.ID
		figure, err := review.GraphicFigure(record, graphic, "zh-CN", nil)
		if err != nil {
			t.Fatalf("render %s: %v", graphicID, err)
		}
		if graphic.Kind != review.GraphicMetricTables && figure.SVG == "" && figure.Body == "" {
			t.Fatalf("graphic %q compiled to no visual", graphicID)
		}
		if len(figure.Tables) == 0 {
			t.Fatalf("graphic %q compiled to no faithful table", graphicID)
		}
	}
}

// TestGraphicsRejectIncomparableMoneyNatures pins the c80 failure class: a pledge,
// a valuation, and a five-year spend never share one axis.
func TestGraphicsRejectIncomparableMoneyNatures(t *testing.T) {
	fixture, record := buildGraphicsFixture(t)
	point := func(value float64) *float64 { return &value }
	record.Graphics = append(record.Graphics, review.Graphic{
		ID: "p-money", Kind: review.GraphicPlot, Title: "三种金额共用一条轴",
		Plot: &viz.Plot{
			ID: "p-money", Title: "三种金额共用一条轴", Strategy: viz.StrategyReflow,
			X: viz.PlotAxis{Label: "口径", Scale: "band"},
			Y: viz.PlotAxis{Label: "金额", Scale: "linear", Unit: "百万合成信用单位"},
			Series: []viz.PlotSeries{
				{ID: "pledge", Name: "承诺金额", ClaimID: "c-money-pledge", Kind: "bar",
					Points: []viz.Point{{X: "承诺", Y: point(120)}, {X: "追加", Y: point(80)}}},
				{ID: "valuation", Name: "公司估值", ClaimID: "c-money-valuation", Kind: "bar",
					Points: []viz.Point{{X: "承诺", Y: point(800)}, {X: "追加", Y: point(910)}}},
				{ID: "spend", Name: "五年支出", ClaimID: "c-money-spend", Kind: "bar",
					Points: []viz.Point{{X: "承诺", Y: point(640)}, {X: "追加", Y: point(700)}}},
			},
		},
	})
	record.Claims = append(record.Claims,
		review.Claim{ID: "c-money-pledge", Kind: review.KindReported, Evidence: []string{"e-table"},
			Meaning: review.Meaning{Subject: "承诺金额", Unit: "百万合成信用单位", Period: "2024", Definition: "认捐承诺"}},
		review.Claim{ID: "c-money-valuation", Kind: review.KindReported, Evidence: []string{"e-table"},
			Meaning: review.Meaning{Subject: "公司估值", Unit: "百万合成信用单位", Period: "2024", Definition: "估值"}},
		review.Claim{ID: "c-money-spend", Kind: review.KindReported, Evidence: []string{"e-table"},
			Meaning: review.Meaning{Subject: "五年支出", Unit: "百万合成信用单位", Period: "2024-2029", Definition: "五年支出"}},
	)
	_, err := review.Validate(record, review.ValidateOptions{Input: inputFor(t, fixture), Lang: "zh-CN"})
	assertCode(t, err, "INCOMPARABLE_AXIS")
}

// TestGraphicsAcceptSeparatedMoneyNatures is the positive control for c80: the
// same three amounts are legal once each keeps its own facet and header.
func TestGraphicsAcceptSeparatedMoneyNatures(t *testing.T) {
	fixture, record := buildGraphicsFixture(t)
	point := func(value float64) *float64 { return &value }
	record.Graphics = append(record.Graphics, review.Graphic{
		ID: "p-money", Kind: review.GraphicPlot, Title: "三种金额各自成图",
		Plot: &viz.Plot{
			ID: "p-money", Title: "三种金额各自成图", Strategy: viz.StrategyReflow,
			X: viz.PlotAxis{Label: "年份", Scale: "band"},
			Y: viz.PlotAxis{Label: "金额", Scale: "linear", Unit: "百万合成信用单位"},
			Facets: []viz.Facet{
				{ID: "pledge", Header: "认捐承诺 · 单年", Geography: "甲区", Period: "2024", Definition: "认捐承诺",
					Series: []viz.PlotSeries{{ID: "a", Name: "承诺金额", ClaimID: "c-money-pledge", Kind: "bar",
						Points: []viz.Point{{X: "2024", Y: point(120)}, {X: "2025", Y: point(80)}}}}},
				{ID: "valuation", Header: "项目估值 · 单年", Geography: "甲区", Period: "2024", Definition: "估值",
					Series: []viz.PlotSeries{{ID: "b", Name: "公司估值", ClaimID: "c-money-valuation", Kind: "bar",
						Points: []viz.Point{{X: "2024", Y: point(800)}, {X: "2025", Y: point(910)}}}}},
				{ID: "spend", Header: "五年支出 · 2024–2029", Geography: "甲区", Period: "2024-2029", Definition: "五年支出",
					Series: []viz.PlotSeries{{ID: "c", Name: "五年支出", ClaimID: "c-money-spend", Kind: "bar",
						Points: []viz.Point{{X: "2024", Y: point(640)}, {X: "2025", Y: point(700)}}}}},
			},
		},
	})
	record.Claims = append(record.Claims,
		review.Claim{ID: "c-money-pledge", Kind: review.KindReported, Evidence: []string{"e-table"},
			Meaning: review.Meaning{Subject: "承诺金额", Unit: "百万合成信用单位", Period: "2024", Definition: "认捐承诺", Geography: "甲区"}},
		review.Claim{ID: "c-money-valuation", Kind: review.KindReported, Evidence: []string{"e-table"},
			Meaning: review.Meaning{Subject: "公司估值", Unit: "百万合成信用单位", Period: "2024", Definition: "估值", Geography: "甲区"}},
		review.Claim{ID: "c-money-spend", Kind: review.KindReported, Evidence: []string{"e-table"},
			Meaning: review.Meaning{Subject: "五年支出", Unit: "百万合成信用单位", Period: "2024-2029", Definition: "五年支出", Geography: "甲区"}},
	)
	report, err := review.Validate(record, review.ValidateOptions{Input: inputFor(t, fixture), Lang: "zh-CN"})
	if err != nil {
		t.Fatalf("separated money natures must validate: %v", err)
	}
	if report.Graphics != 5 {
		t.Fatalf("expected five declared graphics, got %d", report.Graphics)
	}
}

func TestGraphicsRejectUnboundAndMeaninglessFigures(t *testing.T) {
	fixture, record := buildGraphicsFixture(t)
	point := func(value float64) *float64 { return &value }
	cases := []struct {
		name    string
		graphic review.Graphic
		code    string
	}{
		{
			name: "unbound numbers",
			graphic: review.Graphic{ID: "p-unbound", Kind: review.GraphicPlot, Title: "无绑定数字",
				Plot: &viz.Plot{ID: "p-unbound", Title: "无绑定数字", Strategy: viz.StrategyReflow,
					X: viz.PlotAxis{Label: "步骤", Scale: "band"}, Y: viz.PlotAxis{Label: "风险", Scale: "linear"},
					Series: []viz.PlotSeries{{ID: "s", Name: "风险", Kind: "line",
						Points: []viz.Point{{X: "4000", Y: point(36)}, {X: "7000", Y: point(47)}}}}}},
			code: "UNBOUND_PLOT_FACT",
		},
		{
			name: "uniform values",
			graphic: review.Graphic{ID: "p-uniform", Kind: review.GraphicPlot, Title: "数值全部相同",
				Plot: &viz.Plot{ID: "p-uniform", Title: "数值全部相同", Strategy: viz.StrategyReflow,
					X: viz.PlotAxis{Label: "地区", Scale: "band"}, Y: viz.PlotAxis{Label: "数值", Scale: "linear"},
					Series: []viz.PlotSeries{{ID: "s", Name: "数值", ClaimID: "c-tables", Kind: "bar",
						Points: []viz.Point{{X: "甲", Y: point(50)}, {X: "乙", Y: point(50)}, {X: "丙", Y: point(50)}}}}}},
			code: "MEANINGLESS_PLOT",
		},
		{
			name: "two-bar filler",
			graphic: review.Graphic{ID: "p-filler", Kind: review.GraphicPlot, Title: "两根柱子",
				Plot: &viz.Plot{ID: "p-filler", Title: "两根柱子", Strategy: viz.StrategyReflow,
					X: viz.PlotAxis{Label: "地区", Scale: "band"}, Y: viz.PlotAxis{Label: "数值", Scale: "linear"},
					Series: []viz.PlotSeries{{ID: "s", Name: "数值", ClaimID: "c-tables", Kind: "bar",
						Points: []viz.Point{{X: "甲", Y: point(12)}, {X: "乙", Y: point(31)}}}}}},
			code: "MEANINGLESS_PLOT",
		},
		{
			name: "responsive width too wide",
			graphic: review.Graphic{ID: "p-wide", Kind: review.GraphicPlot, Title: "过宽的响应图",
				Plot: &viz.Plot{ID: "p-wide", Title: "过宽的响应图", Strategy: viz.StrategyReflow, Width: 600,
					X: viz.PlotAxis{Label: "步骤", Scale: "band"}, Y: viz.PlotAxis{Label: "风险", Scale: "linear"},
					Series: []viz.PlotSeries{{ID: "s", Name: "风险", ClaimID: "c-tables", Kind: "line",
						Points: []viz.Point{{X: "4000", Y: point(36)}, {X: "7000", Y: point(47)}}}}}},
			code: "SVG_FONT_TOO_SMALL",
		},
		{
			name: "two-column table",
			graphic: review.Graphic{ID: "t-narrow", Kind: review.GraphicMetricTables, Title: "两列表",
				Tables: []viz.TableSpec{{ID: "t-narrow", Title: "两列表",
					Columns: []viz.ColumnSpec{{Label: "指标", Kind: "label"}, {Label: "数值", Kind: "value"}},
					Rows:    []viz.TableRow{{Cells: []string{"流量", "82.4"}, ClaimID: "c-tables"}}}}},
			code: "METRIC_TABLE_TOO_NARROW",
		},
		{
			name: "small hotspot",
			graphic: review.Graphic{ID: "img-small", Kind: review.GraphicAnnotatedImage, Title: "过小的标注",
				Image: &viz.AnnotatedImage{ID: "img-small", Src: "assets/figure-1.png", Alt: "合成图",
					Hotspots: []viz.Hotspot{{Number: 1, Label: "证据", ClaimID: "c-risk", EvidenceBlock: "b1", X: 10, Y: 10, Size: 28}}}},
			code: viz.CodeTouchTooSmall,
		},
		{
			name: "unconserved flow",
			graphic: review.Graphic{ID: "d-flow", Kind: review.GraphicDiagram, Title: "不守恒的流量",
				Diagram: &viz.Diagram{ID: "d-flow", Title: "不守恒的流量", Strategy: viz.StrategyReflow,
					Nodes: []viz.DNode{
						{ID: "in", Label: "进水", ClaimID: "c-risk", Value: point(120)},
						{ID: "out", Label: "出水", ClaimID: "c-review", Value: point(60)},
					},
					Edges: []viz.DEdge{{ID: "f1", From: "in", To: "out", Kind: viz.EdgeFlow, Value: point(80), ClaimID: "c-risk"}}}},
			code: "FLOW_NOT_CONSERVED",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			mutated := record
			mutated.Graphics = append(append([]review.Graphic(nil), record.Graphics...), testCase.graphic)
			_, err := review.Validate(mutated, review.ValidateOptions{Input: inputFor(t, fixture), Lang: "zh-CN"})
			assertCode(t, err, testCase.code)
		})
	}
}

// TestGraphicsInvalidateTheReviewWhenAFactMoves pins the record contract: a
// graphic carries facts, so editing it makes the approval stale.
func TestGraphicsInvalidateTheReviewWhenAFactMoves(t *testing.T) {
	fixture, record := buildGraphicsFixture(t)
	signed := review.Sign(record, "synthetic-reviewer", review.VerdictApproved, "graphics reviewed", "2026-12-01T00:00:00Z")
	before := review.ComputeDigests(signed)
	mutated := signed
	mutated.Graphics = append([]review.Graphic(nil), signed.Graphics...)
	mutated.Graphics[0].Title = "步骤数与风险降低（已改）"
	after := review.ComputeDigests(mutated)
	if before.Semantic == after.Semantic {
		t.Fatal("editing a declared graphic must change the semantic digest")
	}
	report, err := review.Validate(mutated, review.ValidateOptions{Input: inputFor(t, fixture)})
	if err != nil {
		t.Fatalf("digest-only mutation must still validate structurally: %v", err)
	}
	if report.Status != review.StatusStaleSemantic {
		t.Fatalf("expected stale_semantic after a graphic edit, got %s", report.Status)
	}
}

// TestGraphicsRejectStaleDatumAgainstReviewedValue covers the stale-figure class:
// a plotted point bound to exactly one reviewed claim may never contradict that
// claim's value, so a Y=999 (or a 240 left behind after the claim moved to 250)
// fails with GRAPHIC_VALUE_MISMATCH instead of shipping beside corrected prose.
func TestGraphicsRejectStaleDatumAgainstReviewedValue(t *testing.T) {
	fixture, err := testkit.BuildSignalChapter(t.TempDir())
	if err != nil {
		t.Fatalf("build signal fixture: %v", err)
	}
	input := review.Input{
		DocBytes:   mustReadFile(t, fixture.DocPath),
		Manifest:   fixture.Manifest,
		Blocks:     fixture.Blocks,
		ChapterDir: fixture.Dir,
	}
	record := fixture.Record
	if _, err := review.Validate(record, review.ValidateOptions{Input: input}); err != nil {
		t.Fatalf("baseline reviewed record is invalid: %v", err)
	}
	stale := record
	stale.Graphics = append([]review.Graphic(nil), record.Graphics...)
	index := -1
	for position, graphic := range stale.Graphics {
		if graphic.ID == "p-funding" && graphic.Plot != nil {
			index = position
			break
		}
	}
	if index < 0 {
		t.Fatalf("signal fixture carries no funding plot")
	}
	plot := *stale.Graphics[index].Plot
	series := append([]viz.PlotSeries(nil), plot.Series...)
	points := append([]viz.Point(nil), series[0].Points...)
	wrong := 999.0
	points[0].Y = &wrong
	series[0].Points = points
	plot.Series = series
	stale.Graphics[index].Plot = &plot

	_, err = review.Validate(stale, review.ValidateOptions{Input: input})
	if err == nil {
		t.Fatal("a plotted datum contradicting its reviewed claim was accepted")
	}
	if !strings.Contains(err.Error(), "GRAPHIC_VALUE_MISMATCH") {
		t.Fatalf("validation error = %v, want GRAPHIC_VALUE_MISMATCH", err)
	}
}

// TestPatchUpdatesGraphicsSignalsAndLayoutTogether proves one partial revision can
// move a claim and the figure, interaction, and container that restate it, and
// that the impact preview names all three instead of leaving a stale figure behind.
func TestPatchUpdatesGraphicsSignalsAndLayoutTogether(t *testing.T) {
	fixture, err := testkit.BuildSignalChapter(t.TempDir())
	if err != nil {
		t.Fatalf("build signal fixture: %v", err)
	}
	graphic, found := fixture.Record.GraphicByID("p-funding")
	if !found {
		t.Fatalf("signal fixture lost its funding plot")
	}
	plot := *graphic.Plot
	series := append([]viz.PlotSeries(nil), plot.Series...)
	points := append([]viz.Point(nil), series[0].Points...)
	raised := 250.0
	points[0].Y = &raised
	series[0].Points = points
	plot.Series = series
	graphic.Plot = &plot
	rawGraphic, err := json.Marshal(graphic)
	if err != nil {
		t.Fatal(err)
	}
	block, found := layoutBlockForTest(fixture.Record, "l-tiers")
	if !found {
		t.Fatalf("signal fixture lost its steps container")
	}
	block.Chrome = review.ChromeMinimal
	rawLayout, err := json.Marshal(block)
	if err != nil {
		t.Fatal(err)
	}
	patch := review.Patch{
		Claims:   []json.RawMessage{json.RawMessage(`{"id":"c-fund-north","meaning":{"value":{"amount":"250"}}}`)},
		Graphics: []json.RawMessage{rawGraphic},
		Layout:   []json.RawMessage{rawLayout},
	}
	after, seeds, err := review.ApplyPatch(fixture.Record, patch, "zh-CN")
	if err != nil {
		t.Fatalf("apply patch: %v", err)
	}
	if len(seeds.Graphics) != 1 || seeds.Graphics[0] != "p-funding" || len(seeds.Layout) != 1 || seeds.Layout[0] != "l-tiers" {
		t.Fatalf("patch seeds = %#v", seeds)
	}
	impact := review.ComputeImpact(fixture.Record, after, seeds, fixture.DocPath, nil)
	if !containsString(impact.AffectedGraphics, "p-funding") {
		t.Fatalf("impact does not name the patched figure: %#v", impact.AffectedGraphics)
	}
	if !containsString(impact.AffectedSignals, "sel-funding") {
		t.Fatalf("impact does not name the signal bound to the patched figure: %#v", impact.AffectedSignals)
	}
	if !containsString(impact.AffectedLayout, "l-tiers") {
		t.Fatalf("impact does not name the patched layout container: %#v", impact.AffectedLayout)
	}
	if !containsString(impact.AffectedClaims, "c-fund-north") {
		t.Fatalf("impact does not name the re-reviewed claim: %#v", impact.AffectedClaims)
	}
}

// layoutBlockForTest resolves one layout container by id.
func layoutBlockForTest(record review.Record, id string) (review.LayoutBlock, bool) {
	for _, block := range record.Layout {
		if block.ID == id {
			return block, true
		}
	}
	return review.LayoutBlock{}, false
}

func mustReadFile(t *testing.T, path string) []byte {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
