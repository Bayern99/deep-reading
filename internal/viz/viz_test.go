package viz_test

import (
	"strings"
	"testing"

	"deepread/internal/testkit"
	"deepread/internal/viz"
)

func zhLabels() viz.Labels {
	return viz.Labels{
		Unreported: "原文未报告",
		Unit:       "单位",
		Period:     "观测期",
		Geography:  "地理范围",
		Definition: "定义",
		Reported:   "报告值",
		Computed:   "派生值",
		Assumption: "假设",
		Source:     "来源",
		Table:      "数据表",
		Series:     "序列",
		Value:      "数值",
		Category:   "类别",
		Nodes:      "节点",
		Edges:      "关系",
		From:       "起点",
		To:         "终点",
		EdgeLabel:  "关系",
		NodeLabel:  "节点",
		Feedback:   "反馈",
		Hotspot:    "标注",
		Evidence:   "证据",
		Legend:     "图例",
		Comparison: "对照",
	}
}

// TestMetricsMatchCounterexamplePolicy pins the two independent conservative
// tables together: the counterexample fixtures measure with internal/testkit, so
// the compiler must never be more permissive than the gate they assert.
func TestMetricsMatchCounterexamplePolicy(t *testing.T) {
	samples := []string{
		"Estimated cumulative sediment retention by basin (provisional)",
		"原文未报告",
		"36% → 47% → 49%",
		"甲区 · 单年 · 病例定义 A",
		"",
	}
	for _, sample := range samples {
		for _, size := range []float64{10, 11.5, 13, 14, 18} {
			got := viz.WidthPX(sample, size)
			want := testkit.TextWidthPX(sample, size)
			if diff := got - want; diff > 0.001 || diff < -0.001 {
				t.Fatalf("WidthPX(%q, %.1f) = %.3f, testkit policy = %.3f", sample, size, got, want)
			}
		}
	}
}

func TestGeometryDetectsEveryShippedFailureClass(t *testing.T) {
	base := func(body string) string {
		return `<svg viewBox="0 0 360 200" role="img">` + body + `</svg>`
	}
	options := viz.Options{Background: "#faf8f5", Foreground: "#262c34"}

	t.Run("overflow", func(t *testing.T) {
		geo, ok := viz.ParseSVG(base(`<text x="330" y="40" font-size="14" fill="#262c34">a very long overflowing label</text>`))
		if !ok {
			t.Fatal("parse")
		}
		if diagnostics := viz.Check(geo, options); !diagnostics.Has(viz.CodeTextOverflow) {
			t.Fatalf("expected overflow, got %v", diagnostics.Issues)
		}
	})
	t.Run("overlap", func(t *testing.T) {
		geo, ok := viz.ParseSVG(base(`<text x="10" y="40" font-size="14" fill="#262c34">第一个标签</text><text x="20" y="42" font-size="14" fill="#262c34">第二个标签</text>`))
		if !ok {
			t.Fatal("parse")
		}
		if diagnostics := viz.Check(geo, options); !diagnostics.Has(viz.CodeTextOverlap) {
			t.Fatalf("expected overlap, got %v", diagnostics.Issues)
		}
	})
	t.Run("scaled font", func(t *testing.T) {
		geo, ok := viz.ParseSVG(`<svg viewBox="0 0 600 240" data-dr-strategy="reflow"><text x="10" y="40" font-size="14" fill="#262c34">13px</text></svg>`)
		if !ok {
			t.Fatal("parse")
		}
		diagnostics := viz.Check(geo, options)
		if !diagnostics.Has(viz.CodeFontTooSmall) {
			t.Fatalf("expected scaled-font failure, got %v", diagnostics.Issues)
		}
		// The same figure is legal when it declares that its width is preserved.
		geo.Strategy = viz.StrategyScrollWithOverview
		if diagnostics := viz.Check(geo, options); diagnostics.Has(viz.CodeFontTooSmall) {
			t.Fatalf("scroll_with_overview must not be treated as scaled down: %v", diagnostics.Issues)
		}
	})
	t.Run("contrast", func(t *testing.T) {
		geo, ok := viz.ParseSVG(base(`<text x="10" y="40" font-size="14" fill="#b58b45">低对比</text>`))
		if !ok {
			t.Fatal("parse")
		}
		if diagnostics := viz.Check(geo, options); !diagnostics.Has(viz.CodeLowContrast) {
			t.Fatalf("expected contrast failure, got %v", diagnostics.Issues)
		}
	})
	t.Run("touch target", func(t *testing.T) {
		geo, ok := viz.ParseSVG(base(`<rect class="dr-hotspot" x="10" y="10" width="20" height="20" data-claim="c1"/>`))
		if !ok {
			t.Fatal("parse")
		}
		if diagnostics := viz.Check(geo, options); !diagnostics.Has(viz.CodeTouchTooSmall) {
			t.Fatalf("expected touch-target failure, got %v", diagnostics.Issues)
		}
	})
}

func stepRiskPlot() viz.Plot {
	return viz.Plot{
		ID:       "p82",
		Title:    "步骤数与风险降低",
		Strategy: viz.StrategyReflow,
		X:        viz.PlotAxis{Label: "步骤数", Scale: "band"},
		Y:        viz.PlotAxis{Label: "风险降低（%）", Scale: "linear", Unit: "%"},
		Series: []viz.PlotSeries{
			{
				ID: "reported", Name: "报告值", ClaimID: "c1", Kind: "line",
				Meta:   viz.SeriesMeta{Unit: "%", Period: "2024", Definition: "风险降低", GeographyLevel: "区域"},
				Points: []viz.Point{{X: "4000", Y: viz.FloatPtr(36)}, {X: "7000", Y: viz.FloatPtr(47)}, {X: "10000", Y: nil, Unreported: true}},
			},
			{
				ID: "points", Name: "百分点假设", ClaimID: "c2", Kind: "line", Dash: true,
				Meta:   viz.SeriesMeta{Unit: "%", Period: "2024", Definition: "风险降低", GeographyLevel: "区域", Baseline: "2 个百分点"},
				Points: []viz.Point{{X: "4000", Y: viz.FloatPtr(36)}, {X: "7000", Y: viz.FloatPtr(47)}, {X: "10000", Y: viz.FloatPtr(49)}},
			},
			{
				ID: "relative", Name: "相对假设", ClaimID: "c2", Kind: "line", Dash: true,
				Meta:   viz.SeriesMeta{Unit: "%", Period: "2024", Definition: "风险降低", GeographyLevel: "区域", Baseline: "相对降低 2%"},
				Points: []viz.Point{{X: "4000", Y: viz.FloatPtr(36)}, {X: "7000", Y: viz.FloatPtr(47)}, {X: "10000", Y: viz.FloatPtr(48.06)}},
			},
		},
		Unreported: []viz.UnreportedRegion{{ID: "gap", From: 2.0, To: 2.9, ClaimID: "c3"}},
		Annotations: []viz.PlotAnnotation{
			{ID: "a-points", Text: "假设：+2 个百分点", ClaimID: "c2", Mark: "callout", X: "10000", Y: viz.FloatPtr(49)},
		},
	}
}

func stepRiskBindings() viz.Bindings {
	return viz.Bindings{
		"c1":   {ClaimID: "c1", Kind: "reported", Unit: "%", Period: "2024", Definition: "风险降低", GeographyLevel: "区域"},
		"c2":   {ClaimID: "c2", Kind: "computed", Unit: "%", Period: "2024", Definition: "风险降低", GeographyLevel: "区域", Requires: []string{"假设条件未说明"}},
		"c3":   {ClaimID: "c3", Kind: "reported", Unit: "%", Period: "2024", Definition: "风险降低", GeographyLevel: "区域"},
		"c80a": {ClaimID: "c80a", Kind: "reported", Unit: "USD", Definition: "认捐承诺", MoneyNature: "pledge", Period: "2024"},
		"c80b": {ClaimID: "c80b", Kind: "reported", Unit: "USD", Definition: "估值", MoneyNature: "valuation", Period: "2024"},
		"c80c": {ClaimID: "c80c", Kind: "reported", Unit: "USD", Definition: "五年支出", MoneyNature: "spend", Period: "2024-2029"},
	}
}

func TestPlotAcceptsConditionalCurveWithUnreportedGap(t *testing.T) {
	compiled, diagnostics := viz.CompilePlot(stepRiskPlot(), stepRiskBindings(), viz.CompileOptions{Labels: zhLabels()})
	if !diagnostics.Empty() {
		t.Fatalf("compiled plot failed geometry: %v", diagnostics.Issues)
	}
	if !strings.Contains(compiled.SVG, "原文未报告") {
		t.Fatal("unreported region is not labelled in the reader's language")
	}
	if !strings.Contains(compiled.SVG, "data-dr-strategy=\"reflow\"") {
		t.Fatal("narrow-screen strategy is not declared on the figure")
	}
	if compiled.Table.ID == "" || len(compiled.Rows) == 0 {
		t.Fatal("a plot must carry its faithful metric table")
	}
	found := false
	for _, row := range compiled.Rows {
		if strings.Contains(strings.Join(row, " "), "原文未报告") {
			found = true
		}
	}
	if !found {
		t.Fatalf("the table must state the unreported value explicitly: %v", compiled.Rows)
	}
}

func TestPlotRejectsIncomparableMoneyNatures(t *testing.T) {
	plot := viz.Plot{
		ID: "p80", Title: "三种金额共用一条轴", Strategy: viz.StrategyReflow,
		X: viz.PlotAxis{Label: "口径", Scale: "band"},
		Y: viz.PlotAxis{Label: "金额", Scale: "linear", Unit: "USD"},
		Series: []viz.PlotSeries{
			{ID: "pledge", Name: "认捐", ClaimID: "c80a", Kind: "bar", Points: []viz.Point{{X: "认捐", Y: viz.FloatPtr(120)}}},
			{ID: "valuation", Name: "估值", ClaimID: "c80b", Kind: "bar", Points: []viz.Point{{X: "估值", Y: viz.FloatPtr(800)}}},
			{ID: "spend", Name: "五年支出", ClaimID: "c80c", Kind: "bar", Points: []viz.Point{{X: "五年支出", Y: viz.FloatPtr(640)}}},
		},
	}
	_, diagnostics := viz.CompilePlot(plot, stepRiskBindings(), viz.CompileOptions{Labels: zhLabels()})
	if !diagnostics.Has(viz.CodeIncomparableAxis) {
		t.Fatalf("heterogeneous money natures must be rejected on a shared axis, got %v", diagnostics.Issues)
	}
}

func TestPlotAcceptsSeparatedMoneyNatures(t *testing.T) {
	metro := "甲区"
	plot := viz.Plot{
		ID: "p80", Title: "三种金额各自成图", Strategy: viz.StrategyReflow,
		X: viz.PlotAxis{Label: "口径", Scale: "band"},
		Y: viz.PlotAxis{Label: "金额", Scale: "linear", Unit: "USD"},
		Facets: []viz.Facet{
			{ID: "pledge", Header: "认捐承诺 · 单年", Geography: metro, Period: "2024", Definition: "认捐承诺", Unit: "USD",
				Series: []viz.PlotSeries{{ID: "a", Name: "认捐", ClaimID: "c80a", Kind: "bar", Points: []viz.Point{{X: "2024", Y: viz.FloatPtr(120)}, {X: "2025", Y: viz.FloatPtr(160)}}}}},
			{ID: "valuation", Header: "项目估值 · 单年", Geography: metro, Period: "2024", Definition: "估值", Unit: "USD",
				Series: []viz.PlotSeries{{ID: "b", Name: "估值", ClaimID: "c80b", Kind: "bar", Points: []viz.Point{{X: "2024", Y: viz.FloatPtr(800)}, {X: "2025", Y: viz.FloatPtr(910)}}}}},
			{ID: "spend", Header: "五年支出 · 2024–2029", Geography: metro, Period: "2024-2029", Definition: "五年支出", Unit: "USD",
				Series: []viz.PlotSeries{{ID: "c", Name: "支出", ClaimID: "c80c", Kind: "bar", Points: []viz.Point{{X: "2024", Y: viz.FloatPtr(640)}, {X: "2025", Y: viz.FloatPtr(700)}}}}},
		},
	}
	compiled, diagnostics := viz.CompilePlot(plot, stepRiskBindings(), viz.CompileOptions{Labels: zhLabels()})
	if !diagnostics.Empty() {
		t.Fatalf("separated money natures must compile: %v", diagnostics.Issues)
	}
	if len(compiled.Table.Rows) < 6 {
		t.Fatalf("faceted figure must keep every facet in the table: %v", compiled.Table.Rows)
	}
}

func TestPlotAcceptsFacetedSmallMultiples(t *testing.T) {
	plot := viz.Plot{
		ID: "p13", Title: "不同口径各自成图", Strategy: viz.StrategyReflow,
		X: viz.PlotAxis{Label: "地区", Scale: "band"},
		Y: viz.PlotAxis{Label: "数值", Scale: "linear"},
		Facets: []viz.Facet{
			{ID: "national", Header: "国家级 · 单年", GeographyLevel: "国家级", Period: "2023", Definition: "病例定义 A",
				Series: []viz.PlotSeries{{ID: "a", Name: "单年", ClaimID: "f1", Kind: "bar", Meta: viz.SeriesMeta{GeographyLevel: "国家级", Period: "2023", Definition: "病例定义 A"},
					Points: []viz.Point{{X: "甲区", Y: viz.FloatPtr(120)}, {X: "乙区", Y: viz.FloatPtr(90)}}}}},
			{ID: "regional", Header: "地区级 · 五年", GeographyLevel: "地区级", Period: "2019-2023", Definition: "病例定义 B",
				Series: []viz.PlotSeries{{ID: "b", Name: "五年", ClaimID: "f2", Kind: "bar", Meta: viz.SeriesMeta{GeographyLevel: "地区级", Period: "2019-2023", Definition: "病例定义 B"},
					Points: []viz.Point{{X: "甲区", Y: viz.FloatPtr(640)}, {X: "乙区", Y: viz.FloatPtr(410)}}}}},
		},
	}
	bindings := viz.Bindings{
		"f1": {ClaimID: "f1", Unit: "例", GeographyLevel: "国家级", Period: "2023", Definition: "病例定义 A"},
		"f2": {ClaimID: "f2", Unit: "例", GeographyLevel: "地区级", Period: "2019-2023", Definition: "病例定义 B"},
	}
	compiled, diagnostics := viz.CompilePlot(plot, bindings, viz.CompileOptions{Labels: zhLabels()})
	if !diagnostics.Empty() {
		t.Fatalf("faceted small multiples must compile: %v", diagnostics.Issues)
	}
	if !strings.Contains(compiled.SVG, "国家级 · 单年") || !strings.Contains(compiled.SVG, "地区级 · 五年") {
		t.Fatal("each facet must render its own geography/period/definition header")
	}
}

func TestPlotRejectsUnboundFacts(t *testing.T) {
	plot := viz.Plot{
		ID: "punbound", Title: "无绑定数字", Strategy: viz.StrategyReflow,
		X: viz.PlotAxis{Label: "步骤", Scale: "band"},
		Y: viz.PlotAxis{Label: "风险", Scale: "linear"},
		Series: []viz.PlotSeries{{ID: "s", Name: "风险", Kind: "line",
			Points: []viz.Point{{X: "4000", Y: viz.FloatPtr(36)}, {X: "7000", Y: viz.FloatPtr(47)}}}},
	}
	_, diagnostics := viz.CompilePlot(plot, stepRiskBindings(), viz.CompileOptions{Labels: zhLabels()})
	if !diagnostics.Has("UNBOUND_PLOT_FACT") {
		t.Fatalf("unbound numeric data must be rejected, got %v", diagnostics.Issues)
	}
}

func TestPlotRejectsMeaninglessCharts(t *testing.T) {
	uniform := viz.Plot{
		ID: "puniform", Title: "所有值相同", Strategy: viz.StrategyReflow,
		X: viz.PlotAxis{Label: "地区", Scale: "band"}, Y: viz.PlotAxis{Label: "数值", Scale: "linear"},
		Series: []viz.PlotSeries{{ID: "s", Name: "数值", ClaimID: "c1", Kind: "bar",
			Points: []viz.Point{{X: "甲", Y: viz.FloatPtr(50)}, {X: "乙", Y: viz.FloatPtr(50)}, {X: "丙", Y: viz.FloatPtr(50)}}}},
	}
	if _, diagnostics := viz.CompilePlot(uniform, stepRiskBindings(), viz.CompileOptions{Labels: zhLabels()}); !diagnostics.Has("MEANINGLESS_PLOT") {
		t.Fatalf("uniform bars must be rejected, got %v", diagnostics.Issues)
	}
	filler := viz.Plot{
		ID: "pfiller", Title: "两根柱子", Strategy: viz.StrategyReflow,
		X: viz.PlotAxis{Label: "地区", Scale: "band"}, Y: viz.PlotAxis{Label: "数值", Scale: "linear"},
		Series: []viz.PlotSeries{{ID: "s", Name: "数值", ClaimID: "c1", Kind: "bar",
			Points: []viz.Point{{X: "甲", Y: viz.FloatPtr(12)}, {X: "乙", Y: viz.FloatPtr(31)}}}},
	}
	if _, diagnostics := viz.CompilePlot(filler, stepRiskBindings(), viz.CompileOptions{Labels: zhLabels()}); !diagnostics.Has("MEANINGLESS_PLOT") {
		t.Fatalf("a two-bar filler chart must be rejected, got %v", diagnostics.Issues)
	}
}

func TestPlotRejectsGeometryViolations(t *testing.T) {
	// A 600px-wide responsive figure scales its 13px type to 7.8px at a 360px
	// viewport, which the compiler rejects instead of shipping it.
	plot := stepRiskPlot()
	plot.Series = plot.Series[:1]
	plot.Width = 600
	_, diagnostics := viz.CompilePlot(plot, stepRiskBindings(), viz.CompileOptions{Labels: zhLabels()})
	if !diagnostics.Has(viz.CodeFontTooSmall) {
		t.Fatalf("a responsive figure wider than the narrow viewport must be rejected, got %v", diagnostics.Issues)
	}
	// The same width is legal when the figure declares that it scrolls with an
	// overview, because its type is never scaled down.
	plot.Strategy = viz.StrategyScrollWithOverview
	if _, diagnostics := viz.CompilePlot(plot, stepRiskBindings(), viz.CompileOptions{Labels: zhLabels()}); !diagnostics.Empty() {
		t.Fatalf("scroll_with_overview must compile at 600px, got %v", diagnostics.Issues)
	}
}

func dagDiagram() viz.Diagram {
	return viz.Diagram{
		ID: "d-dag", Title: "分层流程", Strategy: viz.StrategyScrollWithOverview, Direction: "right",
		Nodes: []viz.DNode{
			{ID: "n1", Label: "采集样本", ClaimID: "c1"},
			{ID: "n2", Label: "清洗与校验", ClaimID: "c2"},
			{ID: "n3", Label: "公布指标", ClaimID: "c3"},
		},
		Edges: []viz.DEdge{
			{ID: "e1", From: "n1", To: "n2", Kind: viz.EdgeSequence, Label: "交接", ClaimID: "c2"},
			{ID: "e2", From: "n2", To: "n3", Kind: viz.EdgeCausal, Label: "导致", ClaimID: "c3"},
		},
	}
}

func TestDiagramLaysOutDAGWithoutHostCoordinates(t *testing.T) {
	compiled, diagnostics := viz.CompileDiagram(dagDiagram(), zhLabels(), viz.CompileOptions{})
	if !diagnostics.Empty() {
		t.Fatalf("DAG diagram failed geometry: %v", diagnostics.Issues)
	}
	if !strings.Contains(compiled.SVG, "采集样本") || !strings.Contains(compiled.SVG, "公布指标") {
		t.Fatal("diagram dropped a node label")
	}
	if len(compiled.Table.Rows) != 2 {
		t.Fatalf("accessible table must keep every edge: %v", compiled.Table.Rows)
	}
	if compiled.LayerOf["n1"] != 0 || compiled.LayerOf["n2"] != 1 || compiled.LayerOf["n3"] != 2 {
		t.Fatalf("unexpected layering %v", compiled.LayerOf)
	}
}

func cyclicDiagram() viz.Diagram {
	return viz.Diagram{
		ID: "d-cycle", Title: "带反馈回路的流程", Strategy: viz.StrategyScrollWithOverview, Direction: "right",
		Nodes: []viz.DNode{
			{ID: "n1", Label: "设定目标", ClaimID: "c1"},
			{ID: "n2", Label: "执行", ClaimID: "c2"},
			{ID: "n3", Label: "复核", ClaimID: "c3"},
		},
		Edges: []viz.DEdge{
			{ID: "e1", From: "n1", To: "n2", Kind: viz.EdgeSequence, ClaimID: "c2"},
			{ID: "e2", From: "n2", To: "n3", Kind: viz.EdgeSequence, ClaimID: "c3"},
			{ID: "e3", From: "n3", To: "n1", Kind: viz.EdgeFeedback, Label: "反馈修正", ClaimID: "c1"},
		},
	}
}

func TestDiagramKeepsFeedbackEdgesOnTheirOwnLane(t *testing.T) {
	compiled, diagnostics := viz.CompileDiagram(cyclicDiagram(), zhLabels(), viz.CompileOptions{})
	if !diagnostics.Empty() {
		t.Fatalf("cyclic diagram failed geometry: %v", diagnostics.Issues)
	}
	if len(compiled.Feedback) != 1 {
		t.Fatalf("the feedback edge must be preserved, got %d", len(compiled.Feedback))
	}
	if !strings.Contains(compiled.SVG, "反馈修正") {
		t.Fatal("feedback edge label vanished")
	}
	if !strings.Contains(compiled.SVG, "dr-fig-feedback") {
		t.Fatal("feedback edge is not routed on its dedicated lane")
	}
	if len(compiled.Table.Rows) != 3 {
		t.Fatalf("the accessible table must keep all three relations: %v", compiled.Table.Rows)
	}
}

func TestDiagramRejectsUnconservedFlow(t *testing.T) {
	diagram := viz.Diagram{
		ID: "d-flow", Title: "流量守恒", Strategy: viz.StrategyReflow,
		Nodes: []viz.DNode{
			{ID: "in", Label: "进水", ClaimID: "c1", Value: viz.FloatPtr(120)},
			{ID: "out", Label: "出水", ClaimID: "c2", Value: viz.FloatPtr(60)},
			{ID: "leak", Label: "渗漏", ClaimID: "c3", Value: viz.FloatPtr(40)},
		},
		Edges: []viz.DEdge{
			{ID: "f1", From: "in", To: "out", Kind: viz.EdgeFlow, Value: viz.FloatPtr(80), ClaimID: "c1"},
			{ID: "f2", From: "in", To: "leak", Kind: viz.EdgeFlow, Value: viz.FloatPtr(40), ClaimID: "c1"},
		},
	}
	_, diagnostics := viz.CompileDiagram(diagram, zhLabels(), viz.CompileOptions{})
	if !diagnostics.Has("FLOW_NOT_CONSERVED") {
		t.Fatalf("an unbalanced flow must be rejected, got %v", diagnostics.Issues)
	}
}

func annotatedImage() viz.AnnotatedImage {
	return viz.AnnotatedImage{
		ID: "img1", Title: "原始图片标注", Strategy: viz.StrategyReflow,
		Src: "assets/figure-1.png", Alt: "合成示意图", Width: 160, Height: 90,
		Hotspots: []viz.Hotspot{
			{Number: 1, Label: "第一处证据", ClaimID: "c1", EvidenceBlock: "b12", X: 20, Y: 30, Size: 44},
			{Number: 2, Label: "第二处证据", ClaimID: "c2", EvidenceBlock: "b13", X: 70, Y: 60, Size: 44},
		},
	}
}

func TestAnnotatedImageKeepsLargeTargetsAndAccessibleLegend(t *testing.T) {
	compiled, diagnostics := viz.CompileAnnotatedImage(annotatedImage(), zhLabels(), viz.CompileOptions{})
	if !diagnostics.Empty() {
		t.Fatalf("annotated image rejected: %v", diagnostics.Issues)
	}
	if strings.Count(compiled.Body, "class=\"dr-hotspot\"") != 2 {
		t.Fatalf("expected two hotspots: %s", compiled.Body)
	}
	if !strings.Contains(compiled.Body, `alt="合成示意图"`) {
		t.Fatal("original image lost its alt text")
	}
	if !strings.Contains(compiled.Body, "dr-hotspot-legend") {
		t.Fatal("callout legend must be static, not hover-only")
	}
	small := annotatedImage()
	small.Hotspots[0].Size = 28
	_, diagnostics = viz.CompileAnnotatedImage(small, zhLabels(), viz.CompileOptions{})
	if !diagnostics.Has(viz.CodeTouchTooSmall) {
		t.Fatalf("a 28px hotspot must be rejected, got %v", diagnostics.Issues)
	}
}

func TestMetricTableRendersComparisonLayer(t *testing.T) {
	table := viz.TableSpec{
		ID: "t1", Title: "四项指标", ComparisonLabel: "对照",
		Columns: []viz.ColumnSpec{
			{Label: "指标", Comparison: "Metric", Kind: "label"},
			{Label: "最新", Comparison: "Latest", Kind: "value"},
			{Label: "单位", Comparison: "Unit", Kind: "unit"},
		},
		Rows: []viz.TableRow{{Cells: []string{"铜", "82.4", "指数"}, ClaimID: "c1"}},
	}
	rendered := table.RenderHTML()
	if !strings.Contains(rendered, "指标 · Metric") {
		t.Fatalf("comparison layer missing: %s", rendered)
	}
	if !strings.Contains(rendered, `data-claim="c1"`) {
		t.Fatal("table row lost its claim binding")
	}
}

// TestPlotCompilesBothPhoneAndDesktopLayouts pins the dual-layout design: a
// responsive figure must never be squeezed from 600px into a 298px phone column.
func TestPlotCompilesBothPhoneAndDesktopLayouts(t *testing.T) {
	compiled, diagnostics := viz.CompilePlot(stepRiskPlot(), stepRiskBindings(), viz.CompileOptions{Labels: zhLabels()})
	if !diagnostics.Empty() {
		t.Fatalf("plot failed: %v", diagnostics.Issues)
	}
	if compiled.Width > 360 || compiled.WideWidth < 361 {
		t.Fatalf("expected a narrow and a wide layout, got %d and %d", compiled.Width, compiled.WideWidth)
	}
	if compiled.WideSVG == "" || compiled.WideSVG == compiled.SVG {
		t.Fatal("the wide layout must be measured separately from the phone layout")
	}
	wide, ok := viz.ParseSVG(compiled.WideSVG)
	if !ok || wide.MinViewport != 600 {
		t.Fatalf("wide layout must declare its display breakpoint, got %+v", wide)
	}
	// The phone layout is checked at 360/390px and the wide one only from 600px up.
	options := viz.Options{Background: "#faf8f5", Foreground: "#262c34"}
	narrow, _ := viz.ParseSVG(compiled.SVG)
	narrow.Strategy = compiled.Strategy
	if diagnostics := viz.Check(narrow, options); !diagnostics.Empty() {
		t.Fatalf("phone layout failed geometry: %v", diagnostics.Issues)
	}
	if diagnostics := viz.Check(wide, options); !diagnostics.Empty() {
		t.Fatalf("wide layout failed geometry: %v", diagnostics.Issues)
	}
}

// TestDiagramReflowsVerticallyOnPhones pins the narrow-screen degradation: the
// same declared graph stacks downward and keeps every edge and label.
func TestDiagramReflowsVerticallyOnPhones(t *testing.T) {
	diagram := cyclicDiagram()
	diagram.Strategy = viz.StrategyReflow
	compiled, diagnostics := viz.CompileDiagram(diagram, zhLabels(), viz.CompileOptions{})
	if !diagnostics.Empty() {
		t.Fatalf("diagram failed: %v", diagnostics.Issues)
	}
	if compiled.Direction != "down" {
		t.Fatalf("a responsive diagram must reflow vertically, got %q", compiled.Direction)
	}
	if compiled.WideSVG == "" {
		t.Fatal("a responsive diagram must also carry its wide layout")
	}
	if len(compiled.Feedback) != 1 || !strings.Contains(compiled.SVG, "反馈修正") {
		t.Fatal("the reflowed diagram dropped its feedback edge")
	}
	if len(compiled.Table.Rows) != 3 {
		t.Fatalf("the accessible table must keep every relation: %v", compiled.Table.Rows)
	}
}

func TestFigureHTMLDeclaresStrategyAndTables(t *testing.T) {
	compiled, diagnostics := viz.CompilePlot(stepRiskPlot(), stepRiskBindings(), viz.CompileOptions{Labels: zhLabels()})
	if !diagnostics.Empty() {
		t.Fatalf("plot failed: %v", diagnostics.Issues)
	}
	html := viz.RenderFigure(viz.Figure{
		ID: "p82", Kind: "plot", Title: "步骤数与风险降低", Strategy: compiled.Strategy,
		IntrinsicWidth: compiled.Width, SVG: compiled.SVG,
		WideSVG: compiled.WideSVG, WideWidth: compiled.WideWidth,
		Tables:   []viz.TableSpec{compiled.Table},
		Requires: []string{"限定：假设条件未说明"},
	})
	for _, needle := range []string{
		`data-dr-strategy="reflow"`, `class="dr-fig-table`, "限定：假设条件未说明", "<figure",
		`class="dr-fig-canvas dr-fig-narrow"`, `class="dr-fig-canvas dr-fig-wide"`,
	} {
		if !strings.Contains(html, needle) {
			t.Fatalf("figure HTML missing %q:\n%s", needle, html)
		}
	}
}

// artScratchBindings is the minimal live claim set the viz.Art gate tests bind to.
func artScratchBindings() viz.Bindings { return viz.Bindings{"c1": {ClaimID: "c1"}} }

// artScratchFigure is the smallest safe authored Art the rejection cases mutate.
func artScratchFigure() viz.Art {
	return viz.Art{ID: "art-x", Title: "Synthetic", Width: 300, Height: 150,
		Body: `<text x="10" y="40" font-size="14" data-claim="c1">12 units</text>`}
}

// TestArtScopedCSSRejectsBreakoutAndEscape covers the S6 security regression: a
// declaration or selector outside the strict allowlist is a compile-time
// ART_UNSAFE_CSS rejection instead of a style that hides the whole book or
// loads a remote resource.
func TestArtScopedCSSRejectsBreakoutAndEscape(t *testing.T) {
	cases := []struct {
		name string
		rule viz.ArtRule
	}{
		{"declaration breakout", viz.ArtRule{Selector: ".p", Declarations: "fill:#f2eee8} main, body, .dr-document{display:none !important"}},
		{"style injection", viz.ArtRule{Selector: ".p", Declarations: `fill:#f2eee8</style><img src="https://evil.example/x.png"/><style>`}},
		{"css escape", viz.ArtRule{Selector: ".p", Declarations: `fill:\75 rl(https://evil.example/x)`}},
		{"image-set", viz.ArtRule{Selector: ".p", Declarations: `fill:image-set('//evil.example/x.png')`}},
		{"font size", viz.ArtRule{Selector: ".p", Declarations: "font-size:4px"}},
		{"display", viz.ArtRule{Selector: ".p", Declarations: "display:none"}},
		{"visibility", viz.ArtRule{Selector: ".p", Declarations: "visibility:hidden"}},
		{"transform", viz.ArtRule{Selector: ".p", Declarations: "transform:translate(-999px,0)"}},
		{"content", viz.ArtRule{Selector: ".p", Declarations: `content:"hidden"`}},
		{"undeclared token", viz.ArtRule{Selector: ".p", Declarations: "fill:var(--brand)"}},
		{"keyword", viz.ArtRule{Selector: ".p", Declarations: "fill:hidden"}},
		{"sibling combinator", viz.ArtRule{Selector: "#art-x ~ *", Declarations: "fill:#000000"}},
		{"adjacent combinator", viz.ArtRule{Selector: "#art-x + section", Declarations: "fill:#000000"}},
		{"child combinator", viz.ArtRule{Selector: "#art-x > text", Declarations: "fill:#000000"}},
		{"prefix collision", viz.ArtRule{Selector: "#art-xother", Declarations: "fill:#000000"}},
		{"has selector", viz.ArtRule{Selector: "#art-x:has(*) ~ *", Declarations: "fill:#000000"}},
		{"root selector", viz.ArtRule{Selector: "#art-x :root", Declarations: "fill:#000000"}},
		{"selector list", viz.ArtRule{Selector: "#art-x .a, body", Declarations: "fill:#000000"}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			art := artScratchFigure()
			art.CSS = []viz.ArtRule{testCase.rule}
			_, diagnostics := viz.CompileArt(art, artScratchBindings(), viz.Labels{}, viz.CompileOptions{})
			if !diagnostics.Has(viz.CodeArtUnsafeCSS) {
				t.Fatalf("%s was accepted: %v", testCase.name, diagnostics.Issues)
			}
		})
	}
	for _, rule := range []viz.ArtRule{
		{Selector: ".plate", Declarations: "fill:#f2eee8;stroke:#866e5d;stroke-width:1.2"},
		{Selector: "#art-x text", Declarations: "fill:var(--ink)"},
		{Selector: "#art-x .plate:hover", Declarations: "fill:rgba(18,52,86,0.5)"},
		{Selector: "[data-claim=\"c1\"]", Declarations: "font-weight:600"},
		{Selector: "#art-x g.plate[data-mark=\"grid\"] text", Declarations: "stroke-dasharray:3 4;opacity:0.8"},
	} {
		art := artScratchFigure()
		art.CSS = []viz.ArtRule{rule}
		if _, diagnostics := viz.CompileArt(art, artScratchBindings(), viz.Labels{}, viz.CompileOptions{}); !diagnostics.Empty() {
			t.Fatalf("safe rule %q %q was rejected: %v", rule.Selector, rule.Declarations, diagnostics.Issues)
		}
	}
}

// TestArtFactGateSeesEveryScriptAndAttribute proves a numeral is a fact in any
// script and in any text-bearing surface, and that a scaling transform can never
// shrink type past the measured floor.
func TestArtFactGateSeesEveryScriptAndAttribute(t *testing.T) {
	cases := []struct {
		name string
		body string
		code string
	}{
		{"fullwidth", `<text x="10" y="40" font-size="14">４２％</text>`, viz.CodeArtUnboundFact},
		{"cjk phrase", `<text x="10" y="40" font-size="14">四成</text>`, viz.CodeArtUnboundFact},
		{"cjk compound", `<text x="10" y="40" font-size="14">五十</text>`, viz.CodeArtUnboundFact},
		{"desc", `<desc>about 50 units</desc><rect x="1" y="1" width="10" height="10"/>`, viz.CodeArtUnboundFact},
		{"aria label", `<rect x="1" y="1" width="10" height="10" aria-label="50 units"/>`, viz.CodeArtUnboundFact},
		{"data label", `<rect x="1" y="1" width="10" height="10" data-label="50 units"/>`, viz.CodeArtUnboundFact},
		{"scaled text", `<g transform="scale(0.3)"><text x="10" y="40" font-size="14" data-claim="c1">12 units</text></g>`, viz.CodeArtUnsafeSVG},
		{"matrix text", `<g transform="matrix(0.4 0 0 0.4 0 0)"><text x="10" y="40" font-size="14" data-claim="c1">12 units</text></g>`, viz.CodeArtUnsafeSVG},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			art := artScratchFigure()
			art.Body = testCase.body
			_, diagnostics := viz.CompileArt(art, artScratchBindings(), viz.Labels{}, viz.CompileOptions{})
			if !diagnostics.Has(testCase.code) {
				t.Fatalf("%s: got %v want %s", testCase.name, diagnostics.Issues, testCase.code)
			}
		})
	}
	// An ordinal such as 第一层 is not a fact, so a bound label without a claim
	// stays legal for pure wording.
	art := artScratchFigure()
	art.Body = `<text x="10" y="40" font-size="14">第一层说明文字</text>`
	if _, diagnostics := viz.CompileArt(art, artScratchBindings(), viz.Labels{}, viz.CompileOptions{}); !diagnostics.Empty() {
		t.Fatalf("ordinal wording was treated as a fact: %v", diagnostics.Issues)
	}
}

// TestArtKeepsHitPlatesInsideTheSVGAndNamespacesAuthoredIDs covers the two
// structural regressions: the compiled wrapper must close after the measured hit
// plates, and an authored id may never shadow a book DOM id.
func TestArtKeepsHitPlatesInsideTheSVGAndNamespacesAuthoredIDs(t *testing.T) {
	art := artScratchFigure()
	art.Body = `<defs><clipPath id="cut"><rect x="0" y="0" width="100" height="100"/></clipPath></defs>` +
		`<rect id="dr-runtime" x="1" y="1" width="10" height="10" clip-path="url(#cut)"/>` +
		`<text x="10" y="40" font-size="14" data-claim="c1">12 units</text>`
	compiled, diagnostics := viz.CompileArt(art, artScratchBindings(), viz.Labels{}, viz.CompileOptions{})
	if !diagnostics.Empty() {
		t.Fatalf("safe namespaced declaration was rejected: %v", diagnostics.Issues)
	}
	svg := compiled.SVG
	if !strings.HasSuffix(svg, "</svg>") {
		t.Fatalf("the compiled wrapper must close last: %s", svg)
	}
	hitAt := strings.Index(svg, `class="dr-art-hit"`)
	closeAt := strings.LastIndex(svg, "</svg>")
	if hitAt < 0 || closeAt < hitAt {
		t.Fatalf("the measured hit plates are not inside the SVG: %s", svg)
	}
	if strings.Contains(svg, `id="dr-runtime"`) || strings.Contains(svg, `id="cut"`) {
		t.Fatalf("an authored id was not figure-namespaced: %s", svg)
	}
	if !strings.Contains(svg, `id="art-x-dr-runtime"`) || !strings.Contains(svg, `url(#art-x-cut)`) {
		t.Fatalf("the authored id namespace was not applied consistently: %s", svg)
	}
}
