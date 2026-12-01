package testkit

// Synthetic reviewer fixtures for the declarative interactive signals and the
// sanitized Art primitive (ADR 0008 S5–S6; #38). Every sentence, figure, and
// label is original synthetic wording: no periodical text, no private artwork,
// and no machine paths.

import (
	"deepread/internal/bundle"
	"deepread/internal/review"
	"deepread/internal/viz"
)

const (
	// SignalFundingProse carries the two funding lanes.
	SignalFundingProseEN = "The synthetic grant totals 240 million units in the north lane and 160 million units in the south lane."
	SignalFundingProseZH = "合成拨款在北向通道为 2.40 亿单位，在南向通道为 1.60 亿单位。"
	// SignalFundingPledgeProse records what the larger number actually is.
	SignalFundingPledgeProseEN = "The report labels the north-lane number as a five-year spending pledge, not a valuation."
	SignalFundingPledgeProseZH = "报告把北向通道的数字标注为五年支出承诺，而非估值。"
	// SignalRiskProse carries the reported risk reduction.
	SignalRiskProseEN = "The modelled risk reduction is 36 percent at 4,000 steps and 47 percent at 7,000 steps."
	SignalRiskProseZH = "模型化的风险降低为：四千步时 36%，七千步时 47%。"
	// SignalAssumptionProse records the unexplained extra two percent.
	SignalAssumptionProseEN = "The report adds a further 2 percent without stating whether it means percentage points or a relative reduction."
	SignalAssumptionProseZH = "报告再加 2%，但没有说明是百分点还是相对降低。"
	// SignalGapProse records the unreported stop.
	SignalGapProseEN = "The source does not report the reduction at 12,000 steps."
	SignalGapProseZH = "一万二千步的降低值在原文中没有报告。"
	// SignalTiersProse introduces the tier ladder.
	SignalTiersProseEN = "The model carries three tiers: intake, validation, and review."
	SignalTiersProseZH = "模型分为三个层级：采集、校验与复核。"
	// SignalVoiceProse introduces the two editorial voices.
	SignalVoiceProseEN = "The piece carries two voices: the analyst's summary and a repair worker's direct account."
	SignalVoiceProseZH = "这篇稿子有两种声音：分析师的总结，以及一位维修工的直接陈述。"
	// SignalAnalystProse is the analyst's summary.
	SignalAnalystProseEN = "The analyst writes that the backlog halves within one cycle."
	SignalAnalystProseZH = "分析师写道，积压在一个周期内减半。"
	// SignalWorkerProse is the worker's direct account.
	SignalWorkerProseEN = "The worker says the backlog only halves when two teams share one queue."
	SignalWorkerProseZH = "这位工人说，只有当两个班组共用一个队列时，积压才会减半。"
	// SignalRegionsProse introduces the comparable regional table.
	SignalRegionsProseEN = "Three comparable regions report the same reviewed spending measure."
	SignalRegionsProseZH = "三个可比地区报告同一项经审阅的支出指标。"
)

// BuildSignalChapter writes one synthetic reviewed chapter that declares the
// four archetypes of #38: a funding figure with a select drawer and a mandatory
// qualification, a dual-assumption scenario with a discrete probe and a predict
// reveal, a cross-view highlight with a step ladder, and a voice filter beside a
// sortable metric table, an incomparable table, and a sanitized Art figure.
func BuildSignalChapter(root string) (*ReviewedFixture, error) {
	prose := []ReviewProse{
		{Kind: "h1", EN: "Synthetic Signal Studio", ZH: "合成信号工作室"},
		{Kind: "h2", EN: "Funding lanes", ZH: "拨款通道"},
		{Kind: "p", EN: SignalFundingProseEN, ZH: SignalFundingProseZH},
		{Kind: "p", EN: SignalFundingPledgeProseEN, ZH: SignalFundingPledgeProseZH},
		{Kind: "h2", EN: "Steps and risk", ZH: "步骤与风险"},
		{Kind: "p", EN: SignalRiskProseEN, ZH: SignalRiskProseZH},
		{Kind: "p", EN: SignalAssumptionProseEN, ZH: SignalAssumptionProseZH},
		{Kind: "p", EN: SignalGapProseEN, ZH: SignalGapProseZH},
		{Kind: "h2", EN: "Model tiers", ZH: "模型层级"},
		{Kind: "p", EN: SignalTiersProseEN, ZH: SignalTiersProseZH},
		{Kind: "h2", EN: "Voices", ZH: "声音"},
		{Kind: "p", EN: SignalVoiceProseEN, ZH: SignalVoiceProseZH},
		{Kind: "p", EN: SignalAnalystProseEN, ZH: SignalAnalystProseZH},
		{Kind: "p", EN: SignalWorkerProseEN, ZH: SignalWorkerProseZH},
		{Kind: "p", EN: SignalRegionsProseEN, ZH: SignalRegionsProseZH},
	}
	return BuildReviewedChapter(root, "Synthetic Signal Studio", prose, nil, func(ctx ReviewContext) (review.Record, error) {
		blocks := map[string]bundle.Block{}
		for _, text := range []string{
			SignalFundingProseEN, SignalFundingPledgeProseEN, SignalRiskProseEN,
			SignalAssumptionProseEN, SignalGapProseEN, SignalTiersProseEN,
			SignalVoiceProseEN, SignalAnalystProseEN, SignalWorkerProseEN, SignalRegionsProseEN,
		} {
			block, err := ctx.Block(text)
			if err != nil {
				return review.Record{}, err
			}
			blocks[text] = block
		}
		evidence := func(id, text string) review.Evidence {
			block := blocks[text]
			return review.Evidence{ID: id, ChapterID: "signals", BlockID: block.ID, SourceHash: block.SourceHash,
				Excerpt: block.Text, ExcerptHash: bundle.BlockSourceHash(bundle.NormalizeBlockText(block.Text))}
		}
		claimText := map[string]struct{ zh, en string }{
			"c-fund-north":       {"北向通道的五年支出承诺", "North-lane five-year spending pledge"},
			"q-fund-pledge":      {"该数字是支出承诺，不是估值", "The figure is a spending pledge, not a valuation"},
			"c-fund-south":       {"南向通道的拨款", "South-lane grant"},
			"c-fund-east":        {"东向通道的拨款", "East-lane grant"},
			"c-risk":             {"报告的风险降低", "Reported risk reduction"},
			"c-risk-gap":         {"一万二千步的降低值未报告", "The reduction at 12,000 steps is unreported"},
			"c-assumption":       {"未说明口径的 2%", "The unexplained 2 percent"},
			"q-assumption":       {"该 2% 的口径在原文中没有说明", "The source never states the basis of that 2 percent"},
			"c-tier-intake":      {"采集层级", "Intake tier"},
			"c-tier-validation":  {"校验层级", "Validation tier"},
			"c-tier-review":      {"复核层级", "Review tier"},
			"c-voice-analyst":    {"分析师的总结", "The analyst's summary"},
			"c-voice-worker":     {"维修工的直接陈述", "The worker's direct account"},
			"c-region-east":      {"东区支出", "East-region spending"},
			"c-region-west":      {"西区支出", "West-region spending"},
			"c-region-north":     {"北区支出", "North-region spending"},
			"c-region-global":    {"全球口径的另一项支出", "A globally scoped spending measure"},
			"c-region-last-year": {"上一年度的支出", "Previous-year spending"},
		}
		expressions := []review.Expression{
			{ID: "title:chapter", Langs: map[string]review.ExpressionText{
				"zh-CN": {Text: "合成信号工作室"}, "en": {Text: "Synthetic Signal Studio"}}},
			{ID: "answer:risk", Langs: map[string]review.ExpressionText{
				"zh-CN": {Text: "49 个百分点口径"}, "en": {Text: "49 percentage-point reading"}}},
			{ID: "voice:analyst", Langs: map[string]review.ExpressionText{
				"zh-CN": {Text: "分析师"}, "en": {Text: "Analyst"}}},
			{ID: "voice:worker", Langs: map[string]review.ExpressionText{
				"zh-CN": {Text: "只看工人原话"}, "en": {Text: "Direct quotes only"}}},
			{ID: "step:intake", Langs: map[string]review.ExpressionText{
				"zh-CN": {Text: "第一层：采集"}, "en": {Text: "Tier one: intake"}}},
			{ID: "step:validate", Langs: map[string]review.ExpressionText{
				"zh-CN": {Text: "第二层：校验"}, "en": {Text: "Tier two: validation"}}},
			{ID: "step:review", Langs: map[string]review.ExpressionText{
				"zh-CN": {Text: "第三层：复核"}, "en": {Text: "Tier three: review"}}},
		}
		for id, text := range claimText {
			expressions = append(expressions, review.Expression{ID: "claim:" + id, Langs: map[string]review.ExpressionText{
				"zh-CN": {Text: text.zh}, "en": {Text: text.en}}})
		}
		claims := []review.Claim{
			{ID: "c-fund-north", Kind: review.KindReported, Evidence: []string{"e-funding"},
				Meaning: review.Meaning{Subject: "北向通道五年支出承诺", Unit: "百万单位", Period: "2024", GeographyLevel: "区域", Definition: "拨款",
					Value: LocalizedNumber("240", "百万单位", map[string]string{"zh-CN": "百万单位", "en": "million units", "ja": "百万単位"})},
				Requires: []string{"q-fund-pledge"}},
			{ID: "q-fund-pledge", Kind: review.KindAttributed, Evidence: []string{"e-pledge"},
				Meaning: review.Meaning{Subject: "支出承诺而非估值"}},
			{ID: "c-fund-south", Kind: review.KindReported, Evidence: []string{"e-funding"},
				Meaning: review.Meaning{Subject: "南向通道拨款", Unit: "百万单位", Period: "2024", GeographyLevel: "区域", Definition: "拨款",
					Value: LocalizedNumber("160", "百万单位", map[string]string{"zh-CN": "百万单位", "en": "million units", "ja": "百万単位"})}},
			{ID: "c-fund-east", Kind: review.KindReported, Evidence: []string{"e-funding"},
				Meaning: review.Meaning{Subject: "东向通道拨款", Unit: "百万单位", Period: "2024", GeographyLevel: "区域", Definition: "拨款",
					Value: LocalizedNumber("120", "百万单位", map[string]string{"zh-CN": "百万单位", "en": "million units", "ja": "百万単位"})}},
			{ID: "c-risk", Kind: review.KindReported, Evidence: []string{"e-risk"},
				Meaning: review.Meaning{Subject: "报告的风险降低", Unit: "%", Period: "2024", GeographyLevel: "区域", Definition: "风险降低",
					Value: LocalizedNumber("36", "%", map[string]string{"zh-CN": "%", "en": "%", "ja": "%"})}},
			{ID: "c-risk-gap", Kind: review.KindAttributed, Evidence: []string{"e-gap"},
				Meaning: review.Meaning{Subject: "一万二千步的降低值未报告", Unit: "%", Period: "2024", Definition: "风险降低"}},
			{ID: "c-assumption", Kind: review.KindAttributed, Evidence: []string{"e-assumption"},
				Meaning:  review.Meaning{Subject: "未说明口径的 2%", Unit: "%", Period: "2024", Definition: "风险降低"},
				Requires: []string{"q-assumption"}},
			{ID: "q-assumption", Kind: review.KindAttributed, Evidence: []string{"e-assumption"},
				Meaning: review.Meaning{Subject: "该 2% 的口径未说明"}},
			{ID: "c-tier-intake", Kind: review.KindReported, Evidence: []string{"e-tiers"}, Meaning: review.Meaning{Subject: "采集层级"}},
			{ID: "c-tier-validation", Kind: review.KindReported, Evidence: []string{"e-tiers"}, Meaning: review.Meaning{Subject: "校验层级"}},
			{ID: "c-tier-review", Kind: review.KindReported, Evidence: []string{"e-tiers"}, Meaning: review.Meaning{Subject: "复核层级"}},
			{ID: "c-voice-analyst", Kind: review.KindAttributed, Evidence: []string{"e-analyst"}, Meaning: review.Meaning{Subject: "分析师总结"}},
			{ID: "c-voice-worker", Kind: review.KindAttributed, Evidence: []string{"e-worker"}, Meaning: review.Meaning{Subject: "维修工原话"}},
			{ID: "c-region-east", Kind: review.KindReported, Evidence: []string{"e-regions"},
				Meaning: review.Meaning{Subject: "东区支出", Unit: "百万单位", Period: "2024", GeographyLevel: "区域", Definition: "支出"}},
			{ID: "c-region-west", Kind: review.KindReported, Evidence: []string{"e-regions"},
				Meaning: review.Meaning{Subject: "西区支出", Unit: "百万单位", Period: "2024", GeographyLevel: "区域", Definition: "支出"}},
			{ID: "c-region-north", Kind: review.KindReported, Evidence: []string{"e-regions"},
				Meaning: review.Meaning{Subject: "北区支出", Unit: "百万单位", Period: "2024", GeographyLevel: "区域", Definition: "支出"}},
			{ID: "c-region-global", Kind: review.KindReported, Evidence: []string{"e-regions"},
				Meaning: review.Meaning{Subject: "全球口径支出", Unit: "百万单位", Period: "2023", GeographyLevel: "全球", Definition: "总支出"}},
			{ID: "c-region-last-year", Kind: review.KindReported, Evidence: []string{"e-regions"},
				Meaning: review.Meaning{Subject: "上一年度支出", Unit: "百万单位", Period: "2023", GeographyLevel: "区域", Definition: "支出"}},
		}
		point := func(value float64) *float64 { return &value }
		table := func(id string, rows []viz.TableRow) viz.TableSpec {
			return viz.TableSpec{
				ID: id, Title: "区域支出", Sortable: true,
				Columns: []viz.ColumnSpec{
					{Label: "地区", Kind: "label"},
					{Label: "支出", Kind: "value"},
					{Label: "单位", Kind: "unit"},
				},
				Rows: rows,
			}
		}
		mixed := table("t-mixed", []viz.TableRow{
			{Cells: []string{"全球", "980", "百万单位"}, ClaimID: "c-region-global"},
			{Cells: []string{"北区", "240", "百万单位"}, ClaimID: "c-region-north"},
			{Cells: []string{"上一年度", "210", "百万单位"}, ClaimID: "c-region-last-year"},
		})
		mixed.Sortable = false
		record := review.Record{
			SchemaVersion: review.SchemaVersion,
			ChapterID:     "signals",
			Langs:         []string{"zh-CN", "en"},
			Expressions:   expressions,
			Evidence: []review.Evidence{
				evidence("e-funding", SignalFundingProseEN),
				evidence("e-pledge", SignalFundingPledgeProseEN),
				evidence("e-risk", SignalRiskProseEN),
				evidence("e-assumption", SignalAssumptionProseEN),
				evidence("e-gap", SignalGapProseEN),
				evidence("e-tiers", SignalTiersProseEN),
				evidence("e-voices", SignalVoiceProseEN),
				evidence("e-analyst", SignalAnalystProseEN),
				evidence("e-worker", SignalWorkerProseEN),
				evidence("e-regions", SignalRegionsProseEN),
			},
			Claims: claims,
			Path: []review.PathItem{
				{ID: "path-funding", Kind: review.PathClaim, Heading: "Funding lanes", ClaimIDs: []string{"c-fund-north"}},
				{ID: "path-pledge", Kind: review.PathClaim, ClaimIDs: []string{"q-fund-pledge"}},
				{ID: "path-south", Kind: review.PathClaim, ClaimIDs: []string{"c-fund-south"}},
				{ID: "path-east", Kind: review.PathClaim, ClaimIDs: []string{"c-fund-east"}},
				{ID: "path-risk", Kind: review.PathClaim, Heading: "Steps and risk", ClaimIDs: []string{"c-risk"}},
				{ID: "path-assumption", Kind: review.PathClaim, ClaimIDs: []string{"c-assumption"}},
				{ID: "path-caveat", Kind: review.PathClaim, ClaimIDs: []string{"q-assumption"}},
				{ID: "path-gap", Kind: review.PathClaim, ClaimIDs: []string{"c-risk-gap"}},
				{ID: "path-tiers", Kind: review.PathClaim, Heading: "Model tiers", ClaimIDs: []string{"c-tier-intake", "c-tier-validation", "c-tier-review"}},
				{ID: "path-voices", Kind: review.PathClaim, Heading: "Voices", ClaimIDs: []string{"c-voice-analyst", "c-voice-worker"}},
				{ID: "path-regions", Kind: review.PathClaim, ClaimIDs: []string{"c-region-east", "c-region-west", "c-region-north"}},
				{ID: "path-mixed", Kind: review.PathClaim, ClaimIDs: []string{"c-region-global", "c-region-last-year"}},
			},
			Graphics: []review.Graphic{
				{
					ID: "p-funding", Kind: review.GraphicPlot,
					Title: "拨款通道", Note: "合成数据：两个通道的拨款与承诺。", Source: "来源：合成拨款表。",
					Requires: []string{"q-fund-pledge"},
					Plot: &viz.Plot{
						ID: "p-funding", Title: "拨款通道", Strategy: viz.StrategyReflow,
						X: viz.PlotAxis{Label: "通道", Scale: "band"},
						Y: viz.PlotAxis{Label: "金额（百万单位）", Scale: "linear", Unit: "百万单位", Ticks: 4},
						Series: []viz.PlotSeries{{
							ID: "lanes", Name: "拨款", ClaimID: "c-fund-north", Kind: "bar",
							Meta: viz.SeriesMeta{Unit: "百万单位", Period: "2024", GeographyLevel: "区域", Definition: "拨款"},
							Points: []viz.Point{
								{X: "北向", Y: point(240), ClaimID: "c-fund-north"},
								{X: "南向", Y: point(160), ClaimID: "c-fund-south"},
								{X: "东向", Y: point(120), ClaimID: "c-fund-east"},
							},
						}},
					},
				},
				{
					ID: "p-risk", Kind: review.GraphicPlot,
					Title: "步骤数与风险降低", Subtitle: "报告值与两种未说明口径的假设",
					Note: "合成数据：36% 与 47% 为报告值，一万二千步为原文未报告。", Source: "来源：合成报告，2024。",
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
									{X: "12000", Unreported: true, ClaimID: "c-risk-gap"},
								}},
							{ID: "points", Name: "百分点假设", ClaimID: "c-assumption", Kind: "line", Dash: true,
								Meta: viz.SeriesMeta{Unit: "%", Period: "2024", Definition: "风险降低", GeographyLevel: "区域"},
								Points: []viz.Point{
									{X: "4000", Y: point(36)},
									{X: "7000", Y: point(47)},
									{X: "12000", Y: point(49), ClaimID: "c-assumption"},
								}},
							{ID: "relative", Name: "相对假设", ClaimID: "c-assumption", Kind: "line", Dash: true,
								Meta: viz.SeriesMeta{Unit: "%", Period: "2024", Definition: "风险降低", GeographyLevel: "区域"},
								Points: []viz.Point{
									{X: "4000", Y: point(36)},
									{X: "7000", Y: point(47)},
									{X: "12000", Y: point(48.06), ClaimID: "c-assumption"},
								}},
						},
						Unreported: []viz.UnreportedRegion{{ID: "gap", From: 2, To: 2.95, ClaimID: "c-risk-gap"}},
						Annotations: []viz.PlotAnnotation{
							{ID: "a-points", Text: "假设：+2 个百分点", ClaimID: "c-assumption", Mark: "callout", X: "12000", Y: point(49)},
						},
					},
				},
				{
					ID: "d-tiers", Kind: review.GraphicDiagram,
					Title: "三层模型", Note: "合成流程：三层依次移交。", Source: "来源：合成流程说明。",
					Diagram: &viz.Diagram{
						ID: "d-tiers", Title: "三层模型", Strategy: viz.StrategyReflow, Direction: "right",
						Nodes: []viz.DNode{
							{ID: "t1", Label: "采集", ClaimID: "c-tier-intake", Group: "g-tiers"},
							{ID: "t2", Label: "校验", ClaimID: "c-tier-validation", Group: "g-tiers"},
							{ID: "t3", Label: "复核", ClaimID: "c-tier-review", Group: "g-tiers"},
						},
						Edges: []viz.DEdge{
							{ID: "te1", From: "t1", To: "t2", Kind: viz.EdgeSequence, Label: "移交", ClaimID: "c-tier-validation"},
							{ID: "te2", From: "t2", To: "t3", Kind: viz.EdgeSequence, Label: "提交", ClaimID: "c-tier-review"},
						},
						Groups: []viz.DGroup{{ID: "g-tiers", Label: "模型"}},
					},
				},
				{
					ID: "t-regions", Kind: review.GraphicMetricTables,
					Title: "可比区域支出", Note: "合成指标：三个地区共用同一口径。", Source: "来源：合成指标表。",
					Tables: []viz.TableSpec{table("t-regions", []viz.TableRow{
						{Cells: []string{"东区", "210.5", "百万单位"}, ClaimID: "c-region-east"},
						{Cells: []string{"西区", "188.2", "百万单位"}, ClaimID: "c-region-west"},
						{Cells: []string{"北区", "240.0", "百万单位"}, ClaimID: "c-region-north"},
					})},
				},
				{
					ID: "t-incomparable", Kind: review.GraphicMetricTables,
					Title: "不同口径的支出", Note: "合成指标：口径不同，因此不可排序。", Source: "来源：合成指标表。",
					Tables: []viz.TableSpec{mixed},
				},
				{
					ID: "art-tiers", Kind: review.GraphicArt,
					Title: "层级示意", Note: "合成示意图：三层在同一画布上。", Source: "来源：合成示意图。",
					Art: &viz.Art{
						ID: "art-tiers", Title: "层级示意", Width: 300, Height: 150, Strategy: viz.StrategyReflow,
						Grid: viz.ArtGrid{Columns: 3, Rows: 1},
						Body: `<rect class="plate" x="12" y="24" width="84" height="44" rx="6"/>` +
							`<text x="20" y="52" font-size="14" data-claim="c-tier-intake">1 intake</text>` +
							`<rect class="plate" x="108" y="24" width="84" height="44" rx="6"/>` +
							`<text x="116" y="52" font-size="14" data-claim="c-tier-validation">2 validate</text>` +
							`<rect class="plate" x="204" y="24" width="84" height="44" rx="6"/>` +
							`<text x="212" y="52" font-size="14" data-claim="c-tier-review">3 review</text>` +
							`<path d="M 96 46 L 108 46" stroke="#866e5d" stroke-width="2"/>` +
							`<path d="M 192 46 L 204 46" stroke="#866e5d" stroke-width="2"/>`,
						CSS: []viz.ArtRule{{Selector: ".plate", Declarations: "fill:#f2eee8;stroke:#866e5d;stroke-width:1.2"}},
						TextBindings: []viz.ArtTextBinding{
							{Text: "1 intake", ClaimID: "c-tier-intake"},
							{Text: "2 validate", ClaimID: "c-tier-validation"},
							{Text: "3 review", ClaimID: "c-tier-review"},
						},
					},
				},
			},
			Layout: []review.LayoutBlock{
				{ID: "l-tiers", Kind: review.LayoutSteps, Chrome: review.ChromeFrameless,
					Title: "三层模型",
					Stage: []string{"c-tier-review"},
					Steps: []review.LayoutStep{
						{Marker: "1", Title: "step:intake", ClaimIDs: []string{"c-tier-intake"}},
						{Marker: "2", Title: "step:validate", ClaimIDs: []string{"c-tier-validation"}},
						{Marker: "3", Title: "step:review", ClaimIDs: []string{"c-tier-review"}},
					}},
			},
			Signals: []review.Signal{
				{ID: "sel-funding", Kind: review.SignalSelect, Target: "p-funding", ClaimIDs: []string{"c-fund-north", "c-fund-south"}},
				{ID: "hl-tiers", Kind: review.SignalHighlight, Key: "tier", ClaimIDs: []string{"c-tier-intake", "c-tier-validation", "c-tier-review"}},
				{ID: "st-tiers", Kind: review.SignalStep, Target: "l-tiers", Steps: []review.StepRung{
					{ID: "s1", Label: "step:intake", ClaimIDs: []string{"c-tier-intake"}},
					{ID: "s2", Label: "step:validate", ClaimIDs: []string{"c-tier-validation"}},
					{ID: "s3", Label: "step:review", ClaimIDs: []string{"c-tier-review"}},
				}},
				{ID: "sc-risk", Kind: review.SignalScenario, Target: "p-risk", Scenarios: []review.ScenarioVariant{
					{ID: "points", Label: "百分点口径：+2 个百分点", Value: "49", ClaimIDs: []string{"c-assumption"}},
					{ID: "relative", Label: "相对口径：相对降低 2%", Value: "48.06", ClaimIDs: []string{"c-assumption"}},
				}},
				{ID: "pr-risk", Kind: review.SignalProbe, Target: "p-risk", Probes: []review.ProbeStop{
					{ID: "p4000", Label: "四千步", X: "4000", ClaimID: "c-risk", Reported: true},
					{ID: "p7000", Label: "七千步", X: "7000", ClaimID: "c-risk", Reported: true},
					{ID: "p12000", Label: "一万二千步", X: "12000", ClaimID: "c-risk-gap", Reported: false},
				}},
				{ID: "pd-risk", Kind: review.SignalPredict, Target: "p-risk",
					Answer: "answer:risk", AnswerEvidence: "e-risk",
					Choices: []review.PredictChoice{
						{ID: "c49", Label: "49 个百分点口径"},
						{ID: "c4806", Label: "48.06 相对口径"},
					}},
				{ID: "srt-regions", Kind: review.SignalSort, Target: "t-regions", SortColumn: "value"},
				{ID: "flt-regions", Kind: review.SignalFilter, Target: "t-regions"},
				{ID: "vo-voices", Kind: review.SignalVoice, Voices: []review.VoiceGroup{
					{ID: "v-analyst", Label: "voice:analyst", ClaimIDs: []string{"c-voice-analyst"}},
					{ID: "v-worker", Label: "voice:worker", ClaimIDs: []string{"c-voice-worker"}, Direct: true},
				}},
			},
		}
		return record, nil
	})
}
