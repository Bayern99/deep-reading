package testkit

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"deepread/internal/bundle"
	"deepread/internal/ingest"
	"deepread/internal/view"
)

// Content roles mirror the taxonomy consumed by reading-plan export gating.
// The shared fixture deliberately includes excluded and read-only roles so the
// counterexamples exercise the integrated #30 behavior.
const (
	RoleCover          = "cover"
	RolePromo          = "promo"
	RoleSectionDivider = "section_divider"
	RoleArticle        = "article"
	RoleIndicatorTable = "indicator_table"
)

// Block is one synthetic Markdown block. Kind is "h1", "h2", "p", "table", or
// "image" (EN is then the chapter-relative asset path and Alt/AltZH carry the
// accessible description).
type Block struct {
	Kind  string
	EN    string
	ZH    string     // optional curated zh-CN rendering (mini fixtures)
	Rows  [][]string // table rows; Rows[0] is the header row.
	Alt   string     // image blocks: the accessible description
	AltZH string     // image blocks: the curated zh-CN description
}

// Module is one synthetic GenUI Source module. Children is the openui-lang
// expression list placed inside Source([...], [...]); all fixture text is
// synthetic Chinese, matching the fixture's zh-CN reading contract.
type Module struct {
	Name     string
	SourceID string
	Heading  string
	Children string
	Cites    []int // indexes into ChapterSpec.Blocks cited by this module
}

// ChapterSpec declares one synthetic chapter of the fixture book.
type ChapterSpec struct {
	Index     int
	Slug      string
	Title     string
	Role      string
	Blocks    []Block
	Modules   []Module
	Lax       bool             // write a legacy sidecar without editorial heuristics
	Head      string           // optional `head = ...` statement
	Data      string           // optional extra data statements (stepData, ...)
	DeadLinks map[string][]int // statement -> block indexes; statements with no module
	// Synthetic marks generated H2 anchors the way `deepread prepare` records
	// them in the manifest (#24: the EN face must not show target-language
	// generated headings).
	Synthetic []bundle.SyntheticSection
}

// Chapter describes one materialized fixture chapter.
type Chapter struct {
	Index   int
	Slug    string
	Title   string
	Role    string
	Prefix  string
	DocPath string
	Blocks  []bundle.Block
}

// Fixture is a materialized synthetic multi-chapter book on disk.
type Fixture struct {
	Root     string
	BookDir  string
	Title    string
	Chapters []Chapter
}

// Chapter returns the chapter with the given slug.
func (f *Fixture) Chapter(slug string) (*Chapter, error) {
	for i := range f.Chapters {
		if f.Chapters[i].Slug == slug {
			return &f.Chapters[i], nil
		}
	}
	return nil, fmt.Errorf("fixture has no chapter %q", slug)
}

// BlockID resolves the live content-addressed block id for a chapter's exact
// synthetic text (whitespace-normalized), so counterexamples never hard-code
// fnv1a32 hashes.
func (f *Fixture) BlockID(slug, text string) (string, error) {
	chapter, err := f.Chapter(slug)
	if err != nil {
		return "", err
	}
	want := bundle.NormalizeBlockText(text)
	for _, block := range chapter.Blocks {
		if bundle.NormalizeBlockText(block.Text) == want {
			return block.ID, nil
		}
	}
	return "", fmt.Errorf("chapter %s has no block with text %q", slug, text)
}

// BuildBook materializes the synthetic counterexample book under root.
//
// The book keeps the *reader-visible* failure shapes that characterize a
// delivery: chapters without a GenUI view, a promotional page in the reading
// order, a section divider, a four-table indicator page, a swapped-year
// timeline, an unspecified derived percentage, incomparable axes, an
// overflowing SVG label, a repeated popover id, and a multi-paragraph citation.
//
// Inputs that a strict gate is expected to *reject* (banned key-value tables, a
// stale clean rule, an unconfirmed large book, an unbound claim, a stale
// citation with no module) deliberately live in their own minimal fixtures
// (see the CX-25/CX-26 cases) so one future rejection cannot abort the shared
// book before the other counterexamples run.
func BuildBook(root string) (*Fixture, error) {
	return buildBook(root, "Synthetic Field Notes", syntheticBook())
}

// BuildMiniBook materializes an isolated synthetic book from explicit specs.
// Cases that expect a strict gate to reject their input use this so the shared
// book never has to contain a rejection-triggering document.
func BuildMiniBook(root, title string, specs []ChapterSpec) (*Fixture, error) {
	return buildBook(root, title, specs)
}

func buildBook(root, title string, specs []ChapterSpec) (*Fixture, error) {
	fixture := &Fixture{Root: root, BookDir: filepath.Join(root, "book"), Title: title}
	if err := os.MkdirAll(filepath.Join(fixture.BookDir, "chapters"), 0o755); err != nil {
		return nil, err
	}
	type bookEntry struct {
		Index    int    `json:"index"`
		StableID string `json:"stableId"`
		Slug     string `json:"slug"`
		Title    string `json:"title"`
		Role     string `json:"role"`
		DocPath  string `json:"docPath"`
	}
	entries := make([]bookEntry, 0, len(specs))
	for _, spec := range specs {
		dirName := fmt.Sprintf("%02d-%s", spec.Index, spec.Slug)
		dir := filepath.Join(fixture.BookDir, "chapters", dirName)
		docPath := filepath.Join(dir, "chapter.md")
		if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o755); err != nil {
			return nil, err
		}
		raw := renderMarkdown(spec)
		if err := os.WriteFile(docPath, []byte(raw), 0o644); err != nil {
			return nil, err
		}
		manifest := bundle.Manifest{
			SchemaVersion:     bundle.ManifestSchemaVersion,
			BundleID:          fmt.Sprintf("T%02d", spec.Index),
			DocID:             "chapter.md",
			Revision:          1,
			SourceDigest:      bundle.SHA256Hex([]byte(raw)),
			Profile:           bundle.ProfileCanvas,
			Reader:            &bundle.ReaderConfig{SourceLang: "en", TargetLang: "zh-CN", Mode: bundle.ReadModeTranslated},
			SyntheticSections: spec.Synthetic,
		}
		if err := bundle.SaveManifest(docPath, manifest); err != nil {
			return nil, err
		}
		blocks := bundle.ExtractBlocks([]byte(raw), manifest)
		entriesZH, err := translateBlocks(blocks, blockOverrides(spec))
		if err != nil {
			return nil, fmt.Errorf("chapter %s: %w", spec.Slug, err)
		}
		if _, err := bundle.ApplyTranslations(docPath, "zh-CN", entriesZH); err != nil {
			return nil, fmt.Errorf("chapter %s translations: %w", spec.Slug, err)
		}
		if len(spec.Modules) > 0 {
			statements, sources := moduleStatements(spec)
			var viewErr error
			if spec.Lax {
				// Legacy-style sidecar: structural checks only, no editorial
				// heuristics. This is how a pre-#25 bundle reaches export.
				viewErr = writeLegacyView(docPath, statements, sources)
			} else {
				_, viewErr = view.Write(docPath, view.WriteOptions{
					StatementsText: statements, Sources: sources, Profile: bundle.ProfileCanvas,
				})
			}
			if viewErr != nil {
				return nil, fmt.Errorf("chapter %s view: %w", spec.Slug, viewErr)
			}
			citations, err := citationsFor(spec, blocks)
			if err != nil {
				return nil, fmt.Errorf("chapter %s citations: %w", spec.Slug, err)
			}
			if len(citations) > 0 {
				if err := bundle.SaveCitations(docPath, citations); err != nil {
					return nil, err
				}
			}
		}
		fixture.Chapters = append(fixture.Chapters, Chapter{
			Index: spec.Index, Slug: spec.Slug, Title: spec.Title, Role: spec.Role,
			Prefix: fmt.Sprintf("c%02d", spec.Index), DocPath: docPath, Blocks: blocks,
		})
		entries = append(entries, bookEntry{
			Index: spec.Index, StableID: spec.Slug, Slug: spec.Slug, Title: spec.Title, Role: spec.Role,
			DocPath: filepath.ToSlash(filepath.Join("chapters", dirName, "chapter.md")),
		})
	}
	bookJSON, err := json.MarshalIndent(struct {
		Title             string      `json:"title"`
		CleanRulesVersion int         `json:"cleanRulesVersion"`
		Chapters          []bookEntry `json:"chapters"`
	}{Title: fixture.Title, CleanRulesVersion: ingest.CurrentCleanRulesVersion, Chapters: entries}, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(fixture.BookDir, "book.json"), append(bookJSON, '\n'), 0o644); err != nil {
		return nil, err
	}
	return fixture, nil
}

func renderMarkdown(spec ChapterSpec) string {
	var out strings.Builder
	for _, block := range spec.Blocks {
		switch block.Kind {
		case "h1":
			out.WriteString("# " + block.EN + "\n\n")
		case "h2":
			out.WriteString("## " + block.EN + "\n\n")
		case "image":
			out.WriteString("![" + block.Alt + "](" + block.EN + ")\n\n")
		case "table":
			for rowIndex, row := range block.Rows {
				out.WriteString("| " + strings.Join(row, " | ") + " |\n")
				if rowIndex == 0 {
					separators := make([]string, len(row))
					for i := range separators {
						separators[i] = "---"
					}
					out.WriteString("| " + strings.Join(separators, " | ") + " |\n")
				}
			}
			out.WriteString("\n")
		default:
			out.WriteString(block.EN + "\n\n")
		}
	}
	return out.String()
}

func moduleStatements(spec ChapterSpec) (string, map[string]view.SourceRef) {
	head := spec.Head
	if head == "" {
		head = `head = Col([Title("合成篇章", "xl"), Text("纯原创合成夹具，仅用于回归测试。", "sm")])`
	}
	var out strings.Builder
	out.WriteString("root = Col([head")
	for _, module := range spec.Modules {
		out.WriteString(", " + module.Name)
	}
	out.WriteString("])\n")
	out.WriteString(head + "\n")
	sources := map[string]view.SourceRef{}
	for _, module := range spec.Modules {
		sourceID := module.SourceID
		if sourceID == "" {
			sourceID = "s1"
		}
		out.WriteString(fmt.Sprintf("%s = Source([%q], [%s])\n", module.Name, sourceID, module.Children))
		if _, seen := sources[sourceID]; !seen {
			sources[sourceID] = view.SourceRef{Heading: module.Heading, Occurrence: 1}
		}
	}
	if spec.Data != "" {
		out.WriteString(spec.Data + "\n")
	}
	return out.String(), sources
}

func citationsFor(spec ChapterSpec, blocks []bundle.Block) (bundle.CitationMap, error) {
	citations := bundle.CitationMap{}
	blockID := func(index int) (string, error) {
		if index < 0 || index >= len(blocks) {
			return "", fmt.Errorf("block index %d out of range (%d blocks)", index, len(blocks))
		}
		return blocks[index].ID, nil
	}
	for _, module := range spec.Modules {
		if len(module.Cites) == 0 {
			continue
		}
		sourceID := module.SourceID
		if sourceID == "" {
			sourceID = "s1"
		}
		ids := make([]string, 0, len(module.Cites))
		for _, index := range module.Cites {
			id, err := blockID(index)
			if err != nil {
				return nil, err
			}
			ids = append(ids, id)
		}
		if citations[module.Name] == nil {
			citations[module.Name] = map[string][]string{}
		}
		citations[module.Name][sourceID] = ids
	}
	for statement, indexes := range spec.DeadLinks {
		ids := make([]string, 0, len(indexes))
		for _, index := range indexes {
			id, err := blockID(index)
			if err != nil {
				return nil, err
			}
			ids = append(ids, id)
		}
		if citations[statement] == nil {
			citations[statement] = map[string][]string{}
		}
		citations[statement]["s1"] = ids
	}
	return citations, nil
}

// writeLegacyView writes a v3 sidecar the way a pre-#25 upstream or older
// DeepRead writer could have: full structural and security validation, but no
// editorial heuristics. Formal `export` re-reads it with the same lax entry
// point, which is the #25 hole the registry reproduces.
func writeLegacyView(docPath, statements string, sources map[string]view.SourceRef) error {
	docBytes, err := os.ReadFile(docPath)
	if err != nil {
		return err
	}
	validated, err := view.ValidateWithOptions(docPath, docBytes, view.SplitStatementStrings(statements), sources, view.ValidateOptions{
		Profile: bundle.ProfileCanvas, StrictEditorial: false,
	})
	if err != nil {
		return err
	}
	raw, err := view.BuildCompactedEnvelope(validated.Statements, validated.Sources, "synthetic-fixture", "counterexample registry", time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		return err
	}
	_, err = view.CommitViewFile(docPath, raw, "", 1)
	return err
}

// blockOverrides maps a fixture block's exact source text to its curated
// zh-CN rendering, so a mini fixture carries its own translations.
func blockOverrides(spec ChapterSpec) map[string]string {
	overrides := map[string]string{}
	for _, block := range spec.Blocks {
		if block.Kind == "image" {
			if block.AltZH != "" {
				overrides[bundle.NormalizeBlockText(block.Alt)] = block.AltZH
			}
			continue
		}
		if block.ZH != "" {
			overrides[bundle.NormalizeBlockText(block.EN)] = block.ZH
		}
	}
	return overrides
}

func translateBlocks(blocks []bundle.Block, overrides map[string]string) ([]bundle.TranslationEntry, error) {
	entries := make([]bundle.TranslationEntry, 0, len(blocks))
	for _, block := range blocks {
		text, err := syntheticTranslation(block.Text, overrides)
		if err != nil {
			return nil, fmt.Errorf("block %s (%s): %w", block.ID, block.Kind, err)
		}
		entries = append(entries, bundle.TranslationEntry{ID: block.ID, SourceHash: block.SourceHash, Text: text})
	}
	return entries, nil
}

// syntheticTranslation returns the zh-CN rendering of a fixture block. Values
// without letters (numbers, units, date ranges) are language-neutral and pass
// through unchanged; every other string must be curated, so a fixture edit can
// never silently ship an untranslated paragraph.
func syntheticTranslation(text string, overrides map[string]string) (string, error) {
	if !strings.ContainsFunc(text, unicode.IsLetter) {
		return text, nil
	}
	if zh, ok := overrides[bundle.NormalizeBlockText(text)]; ok {
		return zh, nil
	}
	if zh, ok := syntheticZH[text]; ok {
		return zh, nil
	}
	return "", fmt.Errorf("missing synthetic translation for %q", text)
}

func syntheticBook() []ChapterSpec {
	return []ChapterSpec{
		{
			Index: 1, Slug: "cover", Title: "Synthetic Field Notes", Role: RoleCover,
			Blocks: []Block{
				{Kind: "h1", EN: "Synthetic Field Notes"},
				{Kind: "h2", EN: "Cover"},
				{Kind: "p", EN: "A synthetic issue assembled only for regression testing. Every name, figure, and quotation in this book is invented."},
			},
		},
		{
			Index: 2, Slug: "promo", Title: "Featured Tools", Role: RolePromo,
			Blocks: []Block{
				{Kind: "h1", EN: "Featured Tools"},
				{Kind: "p", EN: "Install Notebook Lite, Step Coach, and Focus Bell from the partner page."},
				{Kind: "p", EN: "Fictional promotions belong outside the reading order."},
			},
		},
		{
			Index: 3, Slug: "section-field-notes", Title: "Section Two · Field Notes", Role: RoleSectionDivider,
			Blocks: []Block{
				{Kind: "h1", EN: "Section Two · Field Notes"},
				{Kind: "p", EN: "Field notes open with one synthetic long read."},
			},
		},
		{
			Index: 4, Slug: "quiet-rivers", Title: "The Ledger of Quiet Rivers", Role: RoleArticle, Lax: true,
			Head: `head = Col([Title("静河账本", "xl"), Text("合成示例：一条河流的五年计划与它的不确定之处。", "sm")])`,
			Data: "stepData = [{step: \"4000\", reduction: 36}, {step: \"7000\", reduction: 47}, {step: \"10000\", reduction: 49}]\nmixData = [{region: \"甲区\", oneYear: 120, fiveYear: 640}, {region: \"乙区\", oneYear: 90, fiveYear: 410}]",
			Blocks: []Block{
				{Kind: "h1", EN: "The Ledger of Quiet Rivers"},
				{Kind: "h2", EN: "Where the water went"},
				{Kind: "p", EN: "In March 2024 the riverside observatory was founded as a volunteer group."},
				{Kind: "p", EN: "In July 2026 it published a five-year plan that runs to 2030."},
				{Kind: "p", EN: "Most of the new funding comes from mandatory membership dues rather than voluntary grants, and the figures rest on limited public information."},
				{Kind: "h2", EN: "Measure and method"},
				{Kind: "p", EN: "Reported reductions are 36% and 47% against the same 2,000-step baseline, and the report adds a further 2% without saying whether that means percentage points or a relative reduction."},
				{Kind: "p", EN: "Country totals cover a single year, regional totals cover five years, and the two definitions of a recorded case differ."},
				{Kind: "h2", EN: "What remains uncertain"},
				{Kind: "p", EN: "The survey label reads Estimated cumulative sediment retention by basin, 2019-2026 (provisional)."},
				{Kind: "p", EN: "The plan assumes rainfall returns to the 1990-2020 average."},
				{Kind: "p", EN: "If the assumption fails, the schedule slips but the target year stays 2030."},
			},
			Modules: []Module{
				{
					Name: "m1", Heading: "Where the water went",
					Children: `Title("01 时间线", "md"), List([ListItem("计划发布", "五年计划公布。", "2024"), ListItem("观测站成立", "志愿团体注册。", "2026")], "none", true)`,
				},
				{
					Name: "m2", Heading: "Where the water went",
					Children: `Title("02 报告降幅", "md"), Chart("bar", stepData, "step", ["reduction"], "number", false, 220, {reduction: "风险降低"}), Caption("合成数据：36% 与 47% 为报告值，49% 是未说明假设的派生值。")`,
				},
				{
					Name: "m3", Heading: "Where the water went",
					Children: `Title("03 不可比口径", "md"), Chart("bar", mixData, "region", ["oneYear", "fiveYear"], "number", false, 240, {oneYear: "国家级（单年）", fiveYear: "地区级（五年）"}), Caption("合成数据：两种观测期与两种病例定义共用同一坐标轴。")`,
				},
				{
					Name: "m4", Heading: "Measure and method",
					Children: `Title("04 长标签", "md"), Svg([Rect(0, 0, 220, 80, "surface"), SvgText("Estimated cumulative sediment retention by basin (provisional)", 4, 44)], "0 0 220 80", "带长标签的合成示意图")`,
				},
				{
					Name: "m5", Heading: "Measure and method",
					Children: `Title("05 术语", "md"), Popover(Badge("术语", "info"), Text("观测期：数据覆盖的时间范围。")), Text("术语条目保存为合成词汇表内容。")`,
				},
				{
					Name: "m6", Heading: "Where the water went", Cites: []int{2, 3, 4},
					Children: `Title("06 资金限定", "md"), Text("新增资金大多来自强制会费。")`,
				},
			},
		},
		{
			Index: 5, Slug: "markets", Title: "Markets in Brief", Role: RoleIndicatorTable,
			Blocks: []Block{
				{Kind: "h1", EN: "Markets in Brief"},
				{Kind: "p", EN: "Four indicator tables copied from the synthetic source."},
				{Kind: "table", Rows: [][]string{
					{"Commodity", "Unit", "Latest", "Change"},
					{"Copper", "index", "82.4", "-0.6"},
					{"Timber", "index", "61.2", "0.4"},
					{"Water rights", "index", "44.8", "-1.1"},
				}},
				{Kind: "table", Rows: [][]string{
					{"Series", "Unit", "Latest", "Year on year"},
					{"Freight", "index", "118.0", "2.3"},
					{"Storage", "index", "97.5", "-0.2"},
					{"Insurance", "index", "133.6", "1.9"},
				}},
				{Kind: "table", Rows: [][]string{
					{"Market", "Currency", "Close", "Change"},
					{"River bonds", "EUR", "101.25", "0.15"},
					{"Delta futures", "EUR", "88.40", "-0.30"},
					{"Port leases", "EUR", "75.10", "0.05"},
				}},
				{Kind: "table", Rows: [][]string{
					{"Indicator", "Unit", "Provisional"},
					{"Sediment load", "kt", "18.4"},
					{"Flow volume", "Mm3", "210.7"},
					{"Rainfall", "mm", "820"},
				}},
			},
		},
		{
			Index: 6, Slug: "generated-headings", Title: "Generated Headings", Role: RoleArticle,
			Synthetic: []bundle.SyntheticSection{{Heading: "§1 · 合成小节", Occurrence: 1, TranslatedHeading: "§1 · 合成小节"}},
			Blocks: []Block{
				{Kind: "h1", EN: "Generated Headings"},
				{Kind: "h2", EN: "§1 · 合成小节"},
				{Kind: "p", EN: "Original prose sits under a generated heading."},
			},
		},
		{
			Index: 7, Slug: "farewell", Title: "A Quiet Farewell", Role: RoleArticle, Lax: true,
			Head: `head = Col([Title("安静的告别", "xl"), Text("合成示例：一位档案管理员的退休。", "sm")])`,
			Blocks: []Block{
				{Kind: "h1", EN: "A Quiet Farewell"},
				{Kind: "h2", EN: "Farewell notes"},
				{Kind: "p", EN: "The archivist retired in 2025 after forty years of cataloguing river names."},
				{Kind: "p", EN: "She kept a notebook of every bridge she crossed."},
			},
			Modules: []Module{
				{
					Name: "n1", Heading: "Farewell notes", Cites: []int{2},
					Children: `Title("01 术语与声音", "md"), Popover(Badge("术语", "info"), Text("档案管理员：负责编目与保存记录的人。")), Quote("河流记得每一次改道。", "合成档案")`,
				},
			},
		},
	}
}

// syntheticZH is the curated zh-CN rendering of every synthetic fixture block.
// Values that contain no letters are passed through without an entry.
var syntheticZH = map[string]string{
	// Chapter 1 — cover.
	"Synthetic Field Notes": "合成田野笔记",
	"Cover":                 "封面",
	"A synthetic issue assembled only for regression testing. Every name, figure, and quotation in this book is invented.": "本合成样本仅用于回归测试；书中所有人名、数字与引文均为虚构。",

	// Chapter 2 — promotional page.
	"Featured Tools": "推荐工具",
	"Install Notebook Lite, Step Coach, and Focus Bell from the partner page.": "从合作页面安装 Notebook Lite、Step Coach 与 Focus Bell。",
	"Fictional promotions belong outside the reading order.":                   "虚构的推广内容不应进入阅读顺序。",

	// Chapter 3 — section divider.
	"Section Two · Field Notes":                      "第二部分 · 田野笔记",
	"Field notes open with one synthetic long read.": "田野笔记以一篇合成长文开篇。",

	// Chapter 4 — flagship long read.
	"The Ledger of Quiet Rivers": "静河账本",
	"Where the water went":       "水的去向",
	"In March 2024 the riverside observatory was founded as a volunteer group.":                                                                      "2024 年 3 月，河畔观测站作为志愿团体成立。",
	"In July 2026 it published a five-year plan that runs to 2030.":                                                                                  "2026 年 7 月，该站发布了一项持续到 2030 年的五年计划。",
	"Most of the new funding comes from mandatory membership dues rather than voluntary grants, and the figures rest on limited public information.": "新增资金大多来自强制会员费，而不是自愿捐赠；这些数字也建立在有限的公开信息之上。",
	"Measure and method": "测量与方法",
	"Reported reductions are 36% and 47% against the same 2,000-step baseline, and the report adds a further 2% without saying whether that means percentage points or a relative reduction.": "相对于同一个 2,000 步基准，报告给出的降幅是 36% 与 47%；报告还补充了「再降 2%」，但没有说明这是百分点还是相对下降。",
	"Country totals cover a single year, regional totals cover five years, and the two definitions of a recorded case differ.":                                                                "国家级合计只覆盖单一年份，地区级合计覆盖五年，两者对「记录病例」的定义也不相同。",
	"What remains uncertain": "仍不确定之处",
	"The survey label reads Estimated cumulative sediment retention by basin, 2019-2026 (provisional).": "调查标签写作「2019–2026 年各流域累积泥沙截留估算（初步）」。",
	"The plan assumes rainfall returns to the 1990-2020 average.":                                       "该计划假设降雨回到 1990–2020 年的平均水平。",
	"If the assumption fails, the schedule slips but the target year stays 2030.":                       "若该假设不成立，进度会推迟，但目标年仍是 2030 年。",

	// Chapter 5 — indicator tables.
	"Markets in Brief": "市场简报",
	"index":            "指数", "kt": "千吨", "Mm3": "百万立方米", "mm": "毫米", "EUR": "欧元",
	"Four indicator tables copied from the synthetic source.": "四张来自合成来源的指标表。",
	"Commodity": "商品", "Unit": "单位", "Latest": "最新", "Change": "变动",
	"Copper": "铜", "Timber": "木材", "Water rights": "水权",
	"Series": "序列", "Year on year": "同比",
	"Freight": "运费", "Storage": "仓储", "Insurance": "保险",
	"Market": "市场", "Currency": "币种", "Close": "收盘",
	"River bonds": "河流债券", "Delta futures": "三角洲期货", "Port leases": "港口租约",
	"Indicator": "指标", "Provisional": "初步", "Metric": "指标", "Value": "数值",
	"Sediment load": "泥沙负荷", "Flow volume": "流量", "Rainfall": "降雨",

	// Chapter 6 — generated headings.
	"Generated Headings":                             "生成标题",
	"§1 · 合成小节":                                      "§1 · 合成小节",
	"Original prose sits under a generated heading.": "原文段落位于一个生成的小节标题之下。",

	// Chapter 7 — second article.
	"A Quiet Farewell": "安静的告别",
	"Farewell notes":   "告别笔记",
	"The archivist retired in 2025 after forty years of cataloguing river names.": "这位档案管理员在整理河流名称四十年后，于 2025 年退休。",
	"She kept a notebook of every bridge she crossed.":                            "她把走过的每一座桥都记在笔记本里。",
}
