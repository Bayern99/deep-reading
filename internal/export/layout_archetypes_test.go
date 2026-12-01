package export

// End-to-end #36 suites: two synthetic flagship archetypes composed from the
// Studio layout container primitives, the optional lightweight module chrome,
// and the whole-book Issue Map entrance.
//
// Archetype A is a pure typographic profile/obituary: an opener with a serif
// pull-quote and a drop cap, a main column with a side life-chronology, and zero
// charts. Archetype B is a longform sticky-ladder explainer: opener, a sticky
// visual stage with a progressive step list, a full-bleed spread carrying an
// original plate, and a two-pane comparison — all with lightweight chrome.
//
// Both chapters are reviewed records, so the v3 sidecar must stay a 100%
// Mark Go Go v3 compiled fallback built only from upstream primitives, while
// the rich HTML face carries the real editorial containers.
//
// Every string in this file is original synthetic fixture prose.

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"deepread/internal/bundle"
	"deepread/internal/design"
	"deepread/internal/review"
	"deepread/internal/testkit"
	"deepread/internal/view"
)

const (
	profileArchetypeSlug = "profile"
	ladderArchetypeSlug  = "ladder"
	standardSlug         = "brief"
	readOnlySlug         = "appendix"
)

var archetypeNow = time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)

// profileArchetypeProse is the zero-chart typographic chapter.
func profileArchetypeProse() []testkit.Block {
	return []testkit.Block{
		{Kind: "h1", EN: "A Cartographer of Quiet Rivers", ZH: "静河的绘图员"},
		{Kind: "h2", EN: "Life and work", ZH: "生平与工作"},
		{Kind: "p", EN: "Mira began surveying the delta channels in 1968 with a brass level and a paper ledger.", ZH: "米拉在 1968 年开始测量三角洲水道，随身只带一架铜水平仪和一本纸质台账。"},
		{Kind: "p", EN: "She retired in 2025 after cataloguing more than four hundred channel names.", ZH: "她在编目四百多个水道名称后，于 2025 年退休。"},
		{Kind: "h2", EN: "The archive", ZH: "档案"},
		{Kind: "p", EN: "The archive she left is incomplete: the 1974 survey sheets were lost in a flood.", ZH: "她留下的档案并不完整：1974 年的测量表在一场洪水中遗失。"},
		{Kind: "p", EN: "The only account of that flood is a spoken recollection recorded in 2001.", ZH: "关于那场洪水唯一的记载，是 2001 年录下的一段口述回忆。"},
		{Kind: "p", EN: "Her ledger records every bridge she crossed between 1968 and 1999.", ZH: "她的台账记录了她 1968 至 1999 年间走过的每一座桥。"},
		{Kind: "p", EN: "\"We were only ever renaming what the river already knew,\" she said in 1999.", ZH: "「我们不过是在为河流早已知道的名字重新命名，」她在 1999 年说。"},
	}
}

// ladderArchetypeProse is the sticky-ladder explainer with one original plate.
func ladderArchetypeProse() []testkit.Block {
	return []testkit.Block{
		{Kind: "h1", EN: "How a Queue Turns Delay Into Cost", ZH: "排队如何把延迟变成成本"},
		{Kind: "h2", EN: "Baseline", ZH: "基线"},
		{Kind: "p", EN: "In 2020 the queue held 750 gigawatts of proposed capacity.", ZH: "2020 年，排队队列中容纳了 750 吉瓦的拟建容量。"},
		{Kind: "h2", EN: "The ladder", ZH: "阶梯"},
		{Kind: "p", EN: "By 2024 the queue held 2,600 gigawatts, more than three times the 2020 figure.", ZH: "到 2024 年，队列容量达到 2,600 吉瓦，是 2020 年数字的三倍多。"},
		{Kind: "p", EN: "Only about one proposal in five that entered the queue in 2020 reached operation by 2024.", ZH: "2020 年进入队列的项目中，只有约五分之一在 2024 年前投入运行。"},
		{Kind: "p", EN: "The 2023 readiness rule required land and financing proof before a project kept its place.", ZH: "2023 年的准备度规则要求项目在保留队列位置前提供土地与融资证明。"},
		{Kind: "h2", EN: "Two readings", ZH: "两种解读"},
		{Kind: "p", EN: "The operator's filing attributes the drop to the readiness rule.", ZH: "运营方的申报文件将下降归因于准备度规则。"},
		{Kind: "p", EN: "Outside analysts attribute most of it to higher deposit requirements.", ZH: "外部分析师则把大部分原因归于更高的押金要求。"},
		{Kind: "p", EN: "A queue position is not a construction schedule.", ZH: "排队位置不是建设时间表。"},
		{Kind: "image", EN: "assets/plate.png", Alt: "Synthetic plate of proposals waiting in one queue", AltZH: "合成图版：在单一队列中等待的项目"},
		{Kind: "p", EN: "Synthetic plate: proposals waiting in a single queue, drawn for this fixture.", ZH: "合成图版：在单一队列中等待的项目，仅为本夹具绘制。"},
	}
}

func standardChapterProse() []testkit.Block {
	return []testkit.Block{
		{Kind: "h1", EN: "Brief Notes", ZH: "简报笔记"},
		{Kind: "h2", EN: "Two basins", ZH: "两条流域"},
		{Kind: "p", EN: "Two synthetic basins are compared on one shared observation period.", ZH: "两条合成流域在同一观测期上进行比较。"},
	}
}

func readOnlyChapterProse() []testkit.Block {
	return []testkit.Block{
		{Kind: "h1", EN: "Appendix", ZH: "附录"},
		{Kind: "h2", EN: "Method note", ZH: "方法说明"},
		{Kind: "p", EN: "The appendix keeps the original wording of the method note unchanged.", ZH: "附录原样保留方法说明的原文措辞。"},
	}
}

// buildLayoutArchetypeBook materializes the four-chapter book: two reviewed
// flagship archetypes, one standard chapter, and one read-only appendix.
func buildLayoutArchetypeBook(t *testing.T) *testkit.Fixture {
	t.Helper()
	root := t.TempDir()
	plate := mustIndicatorPNG(t, 3)
	plateDir := filepath.Join(root, "book", "chapters", "02-"+ladderArchetypeSlug, "assets")
	if err := os.MkdirAll(plateDir, 0o755); err != nil {
		t.Fatalf("create plate directory: %v", err)
	}
	if err := os.WriteFile(filepath.Join(plateDir, "plate.png"), plate, 0o644); err != nil {
		t.Fatalf("write synthetic plate: %v", err)
	}
	specs := []testkit.ChapterSpec{
		{
			Index: 1, Slug: profileArchetypeSlug, Title: "A Cartographer of Quiet Rivers", Role: testkit.RoleArticle,
			Blocks: profileArchetypeProse(),
		},
		{
			Index: 2, Slug: ladderArchetypeSlug, Title: "How a Queue Turns Delay Into Cost", Role: testkit.RoleArticle,
			Blocks: ladderArchetypeProse(),
		},
		{
			Index: 3, Slug: standardSlug, Title: "Brief Notes", Role: testkit.RoleArticle,
			Head:   `head = Col([Title("简报笔记", "xl"), Text("合成夹具：标准层级篇章。", "sm")])`,
			Blocks: standardChapterProse(),
			Modules: []testkit.Module{{
				Name: "b1", Heading: "Two basins",
				Children: `Title("01 流域对照", "md"), Table(["水域", "记录条数", "观测期"], [["甲河", "120", "2019-2026"], ["乙河", "90", "2019-2026"]])`,
			}},
		},
		{
			Index: 4, Slug: readOnlySlug, Title: "Appendix", Role: testkit.RoleArticle,
			Blocks: readOnlyChapterProse(),
		},
	}
	fixture, err := testkit.BuildMiniBook(root, "Synthetic Issue Map", specs)
	if err != nil {
		t.Fatalf("build layout archetype book: %v", err)
	}
	writeBookSections(t, fixture.BookDir, map[string][]string{
		profileArchetypeSlug: {"Features"},
		ladderArchetypeSlug:  {"Features"},
		standardSlug:         {"Briefs"},
		readOnlySlug:         {"Briefs"},
	})
	writeProfileArchetype(t, fixture)
	writeLadderArchetype(t, fixture, bundle.SHA256Hex(plate))
	plan := testkit.ConfirmReadingPlan(fixture, func(slug string) string {
		switch slug {
		case profileArchetypeSlug, ladderArchetypeSlug:
			return bundle.TierFlagship
		case readOnlySlug:
			return bundle.TierReadOnly
		default:
			return bundle.TierStandard
		}
	})
	if err := testkit.WriteReadingPlan(fixture.BookDir, plan); err != nil {
		t.Fatalf("write reading plan: %v", err)
	}
	return fixture
}

func mustIndicatorPNG(t *testing.T, seed int) []byte {
	t.Helper()
	payload, err := testkit.IndicatorPNG(seed)
	if err != nil {
		t.Fatalf("generate synthetic plate: %v", err)
	}
	return payload
}

// writeBookSections rewrites book.json section paths so the Issue Map has real
// section groups to build.
func writeBookSections(t *testing.T, bookDir string, sections map[string][]string) {
	t.Helper()
	path := filepath.Join(bookDir, "book.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read book.json: %v", err)
	}
	var manifest map[string]any
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatalf("parse book.json: %v", err)
	}
	chapters, _ := manifest["chapters"].([]any)
	for _, entry := range chapters {
		chapter, _ := entry.(map[string]any)
		slug, _ := chapter["slug"].(string)
		if segments, ok := sections[slug]; ok {
			chapter["sectionPath"] = segments
		}
	}
	updated, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatalf("encode book.json: %v", err)
	}
	if err := os.WriteFile(path, append(updated, '\n'), 0o644); err != nil {
		t.Fatalf("write book.json: %v", err)
	}
}

func archetypeBlock(t *testing.T, chapter *testkit.Chapter, text string) bundle.Block {
	t.Helper()
	want := bundle.NormalizeBlockText(text)
	for _, block := range chapter.Blocks {
		if bundle.NormalizeBlockText(block.Text) == want {
			return block
		}
	}
	t.Fatalf("chapter %s has no block %q", chapter.Slug, text)
	return bundle.Block{}
}

func archetypeEvidence(id, chapterID string, block bundle.Block) review.Evidence {
	return review.Evidence{ID: id, ChapterID: chapterID, BlockID: block.ID, SourceHash: block.SourceHash, Excerpt: block.Text}
}

func commitReviewedArchetype(t *testing.T, docPath string, record review.Record, brief design.Brief) {
	t.Helper()
	if err := design.Save(docPath, brief); err != nil {
		t.Fatalf("save design brief %s: %v", filepath.Base(docPath), err)
	}
	surface := brief.PresentationSurface()
	record = review.SignWithSurface(record, "synthetic-reviewer", review.VerdictApproved, "approved for a synthetic fixture", archetypeNow.Format(time.RFC3339), surface)
	if err := review.Save(docPath, record); err != nil {
		t.Fatalf("save review record %s: %v", filepath.Base(docPath), err)
	}
	if _, err := review.Commit(docPath, review.CommitOptions{Lang: "zh-CN", WriteCitations: true, Now: archetypeNow, PresentationSurface: surface, RequireApproved: true}); err != nil {
		t.Fatalf("compile reviewed record %s: %v", filepath.Base(docPath), err)
	}
}

func writeProfileArchetype(t *testing.T, fixture *testkit.Fixture) {
	t.Helper()
	chapter, err := fixture.Chapter(profileArchetypeSlug)
	if err != nil {
		t.Fatal(err)
	}
	start := archetypeBlock(t, chapter, "Mira began surveying the delta channels in 1968 with a brass level and a paper ledger.")
	retire := archetypeBlock(t, chapter, "She retired in 2025 after cataloguing more than four hundred channel names.")
	gap := archetypeBlock(t, chapter, "The archive she left is incomplete: the 1974 survey sheets were lost in a flood.")
	flood := archetypeBlock(t, chapter, "The only account of that flood is a spoken recollection recorded in 2001.")
	ledger := archetypeBlock(t, chapter, "Her ledger records every bridge she crossed between 1968 and 1999.")
	quote := archetypeBlock(t, chapter, "\"We were only ever renaming what the river already knew,\" she said in 1999.")

	record := review.Record{
		SchemaVersion: review.SchemaVersion,
		ChapterID:     profileArchetypeSlug,
		Langs:         []string{"zh-CN", "en"},
		Evidence: []review.Evidence{
			archetypeEvidence("e-start", profileArchetypeSlug, start),
			archetypeEvidence("e-retire", profileArchetypeSlug, retire),
			archetypeEvidence("e-gap", profileArchetypeSlug, gap),
			archetypeEvidence("e-flood", profileArchetypeSlug, flood),
			archetypeEvidence("e-ledger", profileArchetypeSlug, ledger),
			archetypeEvidence("e-quote", profileArchetypeSlug, quote),
		},
		Claims: []review.Claim{
			{ID: "c-open", Kind: review.KindReported, Evidence: []string{"e-start"},
				Meaning: review.Meaning{Subject: "四十年只用铜水平仪与纸质台账"}},
			{ID: "c-quote", Kind: review.KindQuote, Evidence: []string{"e-quote"},
				Meaning: review.Meaning{Subject: "她自称只是为河流重新命名"}},
			{ID: "c-start", Kind: review.KindReported, Evidence: []string{"e-start"},
				Meaning: review.Meaning{Subject: "开始测量三角洲水道", Event: "began surveying", EventYear: "1968"}},
			{ID: "c-retire", Kind: review.KindReported, Evidence: []string{"e-retire"},
				Meaning: review.Meaning{Subject: "编目四百多个水道名称后退休", Event: "retired", EventYear: "2025"}},
			{ID: "c-gap", Kind: review.KindAttributed, Evidence: []string{"e-gap"}, Requires: []string{"q-gap"},
				Meaning: review.Meaning{Subject: "1974 年测量表遗失，档案并不完整"}},
			{ID: "q-gap", Kind: review.KindAttributed, Evidence: []string{"e-flood"},
				Meaning: review.Meaning{Subject: "洪水细节只有一段口述回忆"}},
			{ID: "c-ledger", Kind: review.KindReported, Evidence: []string{"e-ledger"},
				Meaning: review.Meaning{Subject: "台账记录她走过的每一座桥", Event: "crossed", EventYear: "1999"}},
		},
		Path: []review.PathItem{
			{ID: "p-open", Kind: review.PathClaim, Heading: "Life and work", ClaimIDs: []string{"c-open"}},
			{ID: "p-quote", Kind: review.PathClaim, ClaimIDs: []string{"c-quote"}},
			{ID: "p-start", Kind: review.PathClaim, ClaimIDs: []string{"c-start"}},
			{ID: "p-retire", Kind: review.PathClaim, ClaimIDs: []string{"c-retire"}},
			{ID: "p-gap", Kind: review.PathClaim, ClaimIDs: []string{"c-gap"}},
			{ID: "p-gap-note", Kind: review.PathClaim, ClaimIDs: []string{"q-gap"}},
			{ID: "p-ledger", Kind: review.PathClaim, ClaimIDs: []string{"c-ledger"}},
		},
		Expressions: []review.Expression{
			{ID: "claim:c-open", Langs: map[string]review.ExpressionText{
				"zh-CN": {Text: "四十年里，一架铜水平仪和一本纸质台账就是她全部的仪器。"},
				"en":    {Text: "For forty years a brass level and a paper ledger were her only instruments."},
			}},
			{ID: "claim:c-quote", Langs: map[string]review.ExpressionText{
				"zh-CN": {Text: "「我们不过是在为河流早已知道的名字重新命名。」"},
				"en":    {Text: "\"We were only ever renaming what the river already knew.\""},
			}},
			{ID: "claim:c-start", Langs: map[string]review.ExpressionText{
				"zh-CN": {Text: "1968 年，米拉带着一架铜水平仪和一本纸质台账，开始测量三角洲水道。"},
				"en":    {Text: "In 1968 Mira began surveying the delta channels with a brass level and a paper ledger."},
			}},
			{ID: "claim:c-retire", Langs: map[string]review.ExpressionText{
				"zh-CN": {Text: "2025 年，她在编目四百多个水道名称后退休。"},
				"en":    {Text: "In 2025 she retired after cataloguing more than four hundred channel names."},
			}},
			{ID: "claim:c-gap", Langs: map[string]review.ExpressionText{
				"zh-CN": {Text: "她留下的档案并不完整：1974 年的测量表在一场洪水中遗失。"},
				"en":    {Text: "The archive she left is incomplete: the 1974 survey sheets were lost in a flood."},
			}},
			{ID: "claim:q-gap", Langs: map[string]review.ExpressionText{
				"zh-CN": {Text: "关于那场洪水唯一的记载，是 2001 年录下的一段口述回忆。"},
				"en":    {Text: "The only account of that flood is a spoken recollection recorded in 2001."},
			}},
			{ID: "claim:c-ledger", Langs: map[string]review.ExpressionText{
				"zh-CN": {Text: "她的台账记录了她 1968 至 1999 年间走过的每一座桥。"},
				"en":    {Text: "Her ledger records every bridge she crossed between 1968 and 1999."},
			}},
			{ID: "title:chapter", Langs: map[string]review.ExpressionText{
				"zh-CN": {Text: "静河的绘图员"}, "en": {Text: "A Cartographer of Quiet Rivers"},
			}},
			{ID: "title:opener", Langs: map[string]review.ExpressionText{
				"zh-CN": {Text: "她给河流重新命名"}, "en": {Text: "She renamed the rivers"},
			}},
			{ID: "standfirst:opener", Langs: map[string]review.ExpressionText{
				"zh-CN": {Text: "四十年测量、一本台账，以及一段无法核实的口述。"},
				"en":    {Text: "Forty years of surveying, one ledger, and a recollection nobody can check."},
			}},
			{ID: "aside:chronology", Langs: map[string]review.ExpressionText{
				"zh-CN": {Text: "生平年表"}, "en": {Text: "Life chronology"},
			}},
		},
		Layout: []review.LayoutBlock{
			{
				ID: "open", Kind: review.LayoutOpener, Chrome: review.ChromeFrameless,
				Title: "title:opener", Standfirst: "standfirst:opener",
				ClaimIDs: []string{"c-open"}, PullQuote: "c-quote", DropCap: true,
			},
			{
				ID: "record", Kind: review.LayoutMargin, Chrome: review.ChromeFrameless,
				AsideTitle: "aside:chronology",
				ClaimIDs:   []string{"c-gap"},
				Aside:      []string{"c-start", "c-retire", "c-ledger"},
			},
		},
	}
	brief := design.Brief{
		SchemaVersion:   design.SchemaVersion,
		ChapterID:       profileArchetypeSlug,
		ReaderQuestions: []string{"她留下的档案，究竟缺了什么？"},
		Genre:           design.GenreProfileObituary,
		Spine:           design.Spine{Summary: "一生的工作 → 留下的档案 → 无法核实的那一段"},
		Signature:       design.Signature{Kind: "timeline", BoundClaimIDs: []string{"c-start"}, Description: "一条以年份为主键的生平时间线"},
		Rhythm:          design.Rhythm{Summary: "开篇慢，年表紧，档案缺口的段落留白"},
		ArtDirection: &design.ArtDirection{
			Paper: "#f7f3ea", Surface: "#efe7d8", Ink: "#1b1a17", Muted: "#6a6357",
			Accent: "#7a5a3a", AccentSoft: "#e6d8c2",
			Density: design.DensityEditorial, Voice: design.VoiceLiterary, HeaderStyle: design.HeaderRule,
		},
		Avoid: []string{"数据仪表盘", "装饰性数据图表"},
	}
	commitReviewedArchetype(t, chapter.DocPath, record, brief)
}

func writeLadderArchetype(t *testing.T, fixture *testkit.Fixture, plateDigest string) {
	t.Helper()
	chapter, err := fixture.Chapter(ladderArchetypeSlug)
	if err != nil {
		t.Fatal(err)
	}
	baseline := archetypeBlock(t, chapter, "In 2020 the queue held 750 gigawatts of proposed capacity.")
	peak := archetypeBlock(t, chapter, "By 2024 the queue held 2,600 gigawatts, more than three times the 2020 figure.")
	turn := archetypeBlock(t, chapter, "Only about one proposal in five that entered the queue in 2020 reached operation by 2024.")
	rule := archetypeBlock(t, chapter, "The 2023 readiness rule required land and financing proof before a project kept its place.")
	filing := archetypeBlock(t, chapter, "The operator's filing attributes the drop to the readiness rule.")
	outside := archetypeBlock(t, chapter, "Outside analysts attribute most of it to higher deposit requirements.")
	voice := archetypeBlock(t, chapter, "A queue position is not a construction schedule.")
	caption := archetypeBlock(t, chapter, "Synthetic plate: proposals waiting in a single queue, drawn for this fixture.")
	alt := archetypeBlock(t, chapter, "Synthetic plate of proposals waiting in one queue")

	record := review.Record{
		SchemaVersion: review.SchemaVersion,
		ChapterID:     ladderArchetypeSlug,
		Langs:         []string{"zh-CN", "en"},
		Evidence: []review.Evidence{
			archetypeEvidence("e-baseline", ladderArchetypeSlug, baseline),
			archetypeEvidence("e-peak", ladderArchetypeSlug, peak),
			archetypeEvidence("e-turn", ladderArchetypeSlug, turn),
			archetypeEvidence("e-rule", ladderArchetypeSlug, rule),
			archetypeEvidence("e-filing", ladderArchetypeSlug, filing),
			archetypeEvidence("e-outside", ladderArchetypeSlug, outside),
			archetypeEvidence("e-voice", ladderArchetypeSlug, voice),
			archetypeEvidence("e-caption", ladderArchetypeSlug, caption),
			{ID: "e-plate", ChapterID: ladderArchetypeSlug, AssetPath: "assets/plate.png", AssetSHA256: plateDigest, FigureIndex: 1},
			archetypeEvidence("e-alt", ladderArchetypeSlug, alt),
		},
		Claims: []review.Claim{
			{ID: "c-voice", Kind: review.KindQuote, Evidence: []string{"e-voice"},
				Meaning: review.Meaning{Subject: "排队位置不等于建设时间表"}},
			{ID: "c-baseline", Kind: review.KindReported, Evidence: []string{"e-baseline"},
				Meaning: review.Meaning{Subject: "2020 年队列容量 750 吉瓦", Event: "held", EventYear: "2020",
					Value: testkit.LocalizedNumber("750", "gigawatts", map[string]string{"zh-CN": "吉瓦", "en": "gigawatts"})}},
			{ID: "c-peak", Kind: review.KindReported, Evidence: []string{"e-peak"},
				Meaning: review.Meaning{Subject: "2024 年队列容量 2,600 吉瓦", Event: "held", EventYear: "2024",
					Value: testkit.LocalizedNumber("2600", "gigawatts", map[string]string{"zh-CN": "吉瓦", "en": "gigawatts"})}},
			{ID: "c-turn", Kind: review.KindReported, Evidence: []string{"e-turn"},
				Meaning: review.Meaning{Subject: "2020 年入队项目中约五分之一投运", Unit: "percent",
					Value: &review.Number{Amount: "20", Unit: "percent"}}},
			{ID: "c-rule", Kind: review.KindAttributed, Evidence: []string{"e-rule"}, Requires: []string{"q-rule"},
				Meaning: review.Meaning{Subject: "2023 年准备度规则要求土地与融资证明", EventYear: "2023"}},
			{ID: "q-rule", Kind: review.KindAttributed, Evidence: []string{"e-filing"},
				Meaning: review.Meaning{Subject: "归因出自运营方申报文件，不是独立审计"}},
			{ID: "c-reading-a", Kind: review.KindAttributed, Evidence: []string{"e-filing"},
				Meaning: review.Meaning{Subject: "运营方归因于准备度规则"}},
			{ID: "c-reading-b", Kind: review.KindAttributed, Evidence: []string{"e-outside"},
				Meaning: review.Meaning{Subject: "外部分析归因于更高押金"}},
			{ID: "c-plate", Kind: review.KindReported, Evidence: []string{"e-caption"},
				Meaning: review.Meaning{Subject: "合成图版说明"}},
		},
		Path: []review.PathItem{
			{ID: "p-voice", Kind: review.PathClaim, Heading: "Two readings", ClaimIDs: []string{"c-voice"}},
			{ID: "p-baseline", Kind: review.PathClaim, ClaimIDs: []string{"c-baseline"}},
			{ID: "p-peak", Kind: review.PathClaim, ClaimIDs: []string{"c-peak"}},
			{ID: "p-turn", Kind: review.PathClaim, ClaimIDs: []string{"c-turn"}},
			{ID: "p-rule", Kind: review.PathClaim, ClaimIDs: []string{"c-rule"}},
			{ID: "p-rule-note", Kind: review.PathClaim, ClaimIDs: []string{"q-rule"}},
			{ID: "p-reading-a", Kind: review.PathClaim, ClaimIDs: []string{"c-reading-a"}},
			{ID: "p-reading-b", Kind: review.PathClaim, ClaimIDs: []string{"c-reading-b"}},
			{ID: "p-plate", Kind: review.PathClaim, ClaimIDs: []string{"c-plate"}},
			{ID: "p-plate-media", Kind: review.PathMedia, MediaID: "m-plate"},
		},
		Media: []review.Media{{
			ID: "m-plate", AssetPath: "assets/plate.png", AssetSHA256: plateDigest,
			Role: review.MediaPrimaryEvidence, Disposition: review.DispositionKeepOnPath, Target: "c-plate",
		}},
		Expressions: []review.Expression{
			{ID: "claim:c-voice", Langs: map[string]review.ExpressionText{
				"zh-CN": {Text: "「排队位置不是建设时间表。」"}, "en": {Text: "\"A queue position is not a construction schedule.\""},
			}},
			{ID: "claim:c-baseline", Langs: map[string]review.ExpressionText{
				"zh-CN": {Template: "2020 年，队列中容纳了 {{value:c-baseline}} 的拟建容量。"},
				"en":    {Template: "In 2020 the queue held {{value:c-baseline}} of proposed capacity."},
			}},
			{ID: "claim:c-peak", Langs: map[string]review.ExpressionText{
				"zh-CN": {Template: "到 2024 年，队列容量达到 {{value:c-peak}}，是 2020 年的三倍多。"},
				"en":    {Template: "By 2024 the queue held {{value:c-peak}}, more than three times the 2020 figure."},
			}},
			{ID: "claim:c-turn", Langs: map[string]review.ExpressionText{
				"zh-CN": {Template: "2020 年入队的项目中，只有约 {{value:c-turn}} 在 2024 年前投入运行。"},
				"en":    {Template: "Only about {{value:c-turn}} of the proposals that entered the queue in 2020 reached operation by 2024."},
			}},
			{ID: "claim:c-rule", Langs: map[string]review.ExpressionText{
				"zh-CN": {Text: "2023 年的准备度规则要求项目在保留队列位置前提供土地与融资证明。"},
				"en":    {Text: "The 2023 readiness rule required land and financing proof before a project kept its place."},
			}},
			{ID: "claim:q-rule", Langs: map[string]review.ExpressionText{
				"zh-CN": {Text: "该归因出自运营方自己的申报文件，并非独立审计。"},
				"en":    {Text: "That attribution comes from the operator's own filing, not an independent audit."},
			}},
			{ID: "claim:c-reading-a", Langs: map[string]review.ExpressionText{
				"zh-CN": {Text: "运营方的申报文件将下降归因于准备度规则。"},
				"en":    {Text: "The operator's filing attributes the drop to the readiness rule."},
			}},
			{ID: "claim:c-reading-b", Langs: map[string]review.ExpressionText{
				"zh-CN": {Text: "外部分析师则将大部分原因归于更高的押金要求。"},
				"en":    {Text: "Outside analysts attribute most of it to higher deposit requirements."},
			}},
			{ID: "claim:c-plate", Langs: map[string]review.ExpressionText{
				"zh-CN": {Text: "合成图版：在单一队列中等待的项目。"},
				"en":    {Text: "Synthetic plate: proposals waiting in a single queue."},
			}},
			{ID: "media:m-plate", Langs: map[string]review.ExpressionText{
				"zh-CN": {Text: "合成图版：在单一队列中等待的项目"},
				"en":    {Text: "Synthetic plate of proposals waiting in one queue"},
			}},
			{ID: "caption:plate", Langs: map[string]review.ExpressionText{
				"zh-CN": {Text: "合成图版：在单一队列中等待的项目。"},
				"en":    {Text: "Synthetic plate: proposals waiting in a single queue."},
			}},
			{ID: "title:chapter", Langs: map[string]review.ExpressionText{
				"zh-CN": {Text: "排队如何把延迟变成成本"}, "en": {Text: "How a Queue Turns Delay Into Cost"},
			}},
			{ID: "title:opener", Langs: map[string]review.ExpressionText{
				"zh-CN": {Text: "一条队列的三次变形"}, "en": {Text: "Three turns of one queue"},
			}},
			{ID: "standfirst:opener", Langs: map[string]review.ExpressionText{
				"zh-CN": {Text: "基线、峰值与规则：一条队列如何把等待时间折算成成本。"},
				"en":    {Text: "Baseline, peak, and rule: how one queue turns waiting into cost."},
			}},
			{ID: "steps:title", Langs: map[string]review.ExpressionText{
				"zh-CN": {Text: "折算阶梯"}, "en": {Text: "The conversion ladder"},
			}},
			{ID: "step:1", Langs: map[string]review.ExpressionText{"zh-CN": {Text: "基线"}, "en": {Text: "Baseline"}}},
			{ID: "step:2", Langs: map[string]review.ExpressionText{"zh-CN": {Text: "峰值"}, "en": {Text: "Peak"}}},
			{ID: "step:3", Langs: map[string]review.ExpressionText{"zh-CN": {Text: "规则变更"}, "en": {Text: "Rule change"}}},
			{ID: "split:title", Langs: map[string]review.ExpressionText{
				"zh-CN": {Text: "两种归因"}, "en": {Text: "Two attributions"},
			}},
			{ID: "pane:operator", Langs: map[string]review.ExpressionText{"zh-CN": {Text: "运营方说法"}, "en": {Text: "The operator"}}},
			{ID: "pane:analyst", Langs: map[string]review.ExpressionText{"zh-CN": {Text: "外部分析"}, "en": {Text: "Outside analysts"}}},
		},
		Layout: []review.LayoutBlock{
			{
				ID: "open", Kind: review.LayoutOpener, Chrome: review.ChromeMinimal,
				Title: "title:opener", Standfirst: "standfirst:opener", PullQuote: "c-voice",
			},
			{
				ID: "ladder", Kind: review.LayoutSteps, Chrome: review.ChromeMinimal, Title: "steps:title",
				Stage: []string{"c-turn"},
				Steps: []review.LayoutStep{
					{Marker: "01", Title: "step:1", ClaimIDs: []string{"c-baseline"}},
					{Marker: "02", Title: "step:2", ClaimIDs: []string{"c-peak"}},
					{Marker: "03", Title: "step:3", ClaimIDs: []string{"c-rule", "q-rule"}},
				},
			},
			{
				ID: "plate", Kind: review.LayoutSpread, Chrome: review.ChromeMinimal,
				ClaimIDs: []string{"c-plate"}, Caption: "caption:plate",
			},
			{
				ID: "compare", Kind: review.LayoutSplit, Chrome: review.ChromeMinimal, Title: "split:title",
				Panes: []review.LayoutPane{
					{Title: "pane:operator", ClaimIDs: []string{"c-reading-a"}},
					{Title: "pane:analyst", ClaimIDs: []string{"c-reading-b"}},
				},
			},
		},
	}
	brief := design.Brief{
		SchemaVersion:   design.SchemaVersion,
		ChapterID:       ladderArchetypeSlug,
		ReaderQuestions: []string{"一条排队队列，如何在四年里把等待变成成本？"},
		Genre:           design.GenreScienceExplainer,
		Spine:           design.Spine{Summary: "基线 → 峰值 → 折算 → 规则 → 两种归因"},
		Signature:       design.Signature{Kind: "comparison_table", BoundClaimIDs: []string{"c-baseline", "c-peak"}, Description: "同一维度的两期队列容量对照"},
		Rhythm:          design.Rhythm{Summary: "阶梯段落短促，图版整幅，结尾两级归因并置"},
		ArtDirection: &design.ArtDirection{
			Paper: "#f8f6f2", Surface: "#eef1ee", Ink: "#16201d", Muted: "#5f6b65",
			Accent: "#2f5d55", AccentSoft: "#d5e2dc",
			Density: design.DensityCompact, Voice: design.VoiceEditorialSans, HeaderStyle: design.HeaderBanner,
		},
		Avoid: []string{"堆叠的同尺度图表", "无来源的派生百分比"},
	}
	commitReviewedArchetype(t, chapter.DocPath, record, brief)
}

// exportArchetypeBook exports every reading mode of the archetype book.
func exportArchetypeBook(t *testing.T) *synthBook {
	t.Helper()
	fixture := buildLayoutArchetypeBook(t)
	return exportBook(t, fixture, map[string]variantSpec{
		variantTranslated: {mode: bundle.ReadModeTranslated},
		variantOriginal:   {mode: bundle.ReadModeOriginal},
		variantBilingual:  {mode: bundle.ReadModeBilingual},
		variantNoJS:       {mode: bundle.ReadModeTranslated, noJS: true},
	})
}

// TestTypographicProfileArchetype covers the zero-chart opener + margin chapter:
// a v3 fallback built only from upstream primitives, frameless chrome, a serif
// pull-quote with a drop cap, and a side life-chronology.
func TestTypographicProfileArchetype(t *testing.T) {
	book := exportArchetypeBook(t)
	prefix := book.prefixes[profileArchetypeSlug]
	if prefix == "" {
		t.Fatalf("delivery has no chapter for %s: %#v", profileArchetypeSlug, book.prefixes)
	}
	for _, variant := range []string{variantTranslated, variantBilingual, variantNoJS} {
		genui, read, ok := book.panels(variant, prefix)
		if !ok {
			t.Fatalf("%s: chapter %s has no panels", variant, prefix)
		}
		for _, want := range []string{
			`class="dr-layout dr-layout-opener"`,
			`data-drop-cap="true"`,
			`data-chrome="frameless"`,
			`class="dr-layout dr-layout-margin"`,
			`class="dr-layout-rail"`,
			`dr-timeline`,
			`class="dr-citations"`,
		} {
			if !strings.Contains(genui, want) {
				t.Fatalf("%s: profile opener/margin lost %q:\n%s", variant, want, genui)
			}
		}
		if strings.Contains(genui, `class="dr-chart"`) || strings.Contains(genui, "dr-chart-legend") {
			t.Fatalf("%s: the typographic profile archetype must carry zero charts", variant)
		}
		if strings.Contains(genui, `class="dr-module-footer"`) {
			t.Fatalf("%s: frameless chrome still renders the heavy card footer", variant)
		}
		if !strings.Contains(genui, `class="dr-text dr-text-lg">`) || !strings.Contains(genui, `class="dr-text dr-text-sm">四十年里`) {
			t.Fatalf("%s: the opener lost the standfirst/lead pair its drop cap starts on", variant)
		}
		visible := defaultVisibleText(genui)
		for _, want := range []string{"重新命名", "档案并不完整", "口述回忆", "2025", "1968"} {
			if !strings.Contains(visible, want) {
				t.Fatalf("%s: default reading path lost %q:\n%s", variant, want, visible)
			}
		}
		if !strings.Contains(read, "Mira began surveying") {
			t.Fatalf("%s: original prose face lost the immutable source", variant)
		}
	}
	assertCompiledV3Sidecar(t, book.fixture, profileArchetypeSlug)
}

// TestLongformStickyLadderArchetype covers the sticky-step explainer: a stage
// plus progressive steps, a full-bleed spread with the original plate, and a
// two-pane comparison, all sequentially readable with scripting off.
func TestLongformStickyLadderArchetype(t *testing.T) {
	book := exportArchetypeBook(t)
	prefix := book.prefixes[ladderArchetypeSlug]
	if prefix == "" {
		t.Fatalf("delivery has no chapter for %s", ladderArchetypeSlug)
	}
	for _, variant := range []string{variantTranslated, variantBilingual, variantNoJS} {
		genui, _, ok := book.panels(variant, prefix)
		if !ok {
			t.Fatalf("%s: chapter %s has no panels", variant, prefix)
		}
		for _, want := range []string{
			`class="dr-layout dr-layout-steps"`,
			`class="dr-layout-stage"`,
			`class="dr-layout-ladder"`,
			`class="dr-layout dr-layout-spread"`,
			`class="dr-layout dr-layout-split"`,
			`class="dr-layout-pane dr-layout-pane-a"`,
			`data-chrome="minimal"`,
		} {
			if !strings.Contains(genui, want) {
				t.Fatalf("%s: ladder explainer lost %q:\n%s", variant, want, genui)
			}
		}
		if strings.Contains(genui, " hidden") || strings.Contains(genui, `hidden>`) {
			t.Fatalf("%s: a container step is hidden, so the no-js read is not sequential", variant)
		}
		visible := defaultVisibleText(genui)
		for _, want := range []string{"基线", "峰值", "规则变更", "运营方说法", "外部分析"} {
			if !strings.Contains(visible, want) {
				t.Fatalf("%s: step/pane framing lost %q:\n%s", variant, want, visible)
			}
		}
		if !strings.Contains(genui, `alt="合成图版`) && variant != variantOriginal {
			t.Fatalf("%s: the spread lost the primary plate alt text", variant)
		}
	}
	// Without scripting the containers must already be in reading order: the
	// stage before the ladder, pane A before pane B, and the steps in sequence.
	noJS, _, ok := book.panels(variantNoJS, prefix)
	if !ok {
		t.Fatalf("no-js: chapter %s has no panels", prefix)
	}
	ordered := []string{
		`class="dr-layout dr-layout-steps"`,
		`class="dr-layout-stage"`,
		`01 · 基线`,
		`02 · 峰值`,
		`03 · 规则变更`,
		`class="dr-layout dr-layout-spread"`,
		`class="dr-layout dr-layout-split"`,
		`dr-layout-pane-a`,
		`运营方说法`,
		`dr-layout-pane-b`,
		`外部分析`,
	}
	previous := -1
	for _, marker := range ordered {
		index := strings.Index(noJS, marker)
		if index < 0 {
			t.Fatalf("no-js: ladder explainer lost %q", marker)
		}
		if index <= previous {
			t.Fatalf("no-js: %q is out of reading order (%d <= %d)", marker, index, previous)
		}
		previous = index
	}
	assertCompiledV3Sidecar(t, book.fixture, ladderArchetypeSlug)
}

// assertCompiledV3Sidecar proves the reviewed layout chapter still ships a 100%
// Mark Go Go v3 compiled fallback built only from upstream primitives.
func assertCompiledV3Sidecar(t *testing.T, fixture *testkit.Fixture, slug string) {
	t.Helper()
	chapter, err := fixture.Chapter(slug)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(bundle.ViewPath(chapter.DocPath))
	if err != nil {
		t.Fatalf("read sidecar for %s: %v", slug, err)
	}
	parsed, err := view.ReadView(raw)
	if err != nil {
		t.Fatalf("read v3 sidecar for %s: %v", slug, err)
	}
	if parsed.Envelope.Version != 3 || parsed.Envelope.Language != "openui-lang/1.0" {
		t.Fatalf("%s sidecar header = version %d / %q", slug, parsed.Envelope.Version, parsed.Envelope.Language)
	}
	if len(parsed.Envelope.A2UI) != 1 || parsed.Envelope.A2UI[0].CreateSurface == nil {
		t.Fatalf("%s sidecar is not a single createSurface envelope", slug)
	}
	if parsed.Envelope.A2UI[0].CreateSurface.CatalogID != "markgogo.dev:genui/v3" {
		t.Fatalf("%s sidecar catalogId = %q", slug, parsed.Envelope.A2UI[0].CreateSurface.CatalogID)
	}
	for _, statement := range parsed.Statements {
		for _, primitive := range []string{"Spread(", "Margin(", "Split(", "Steps(", "Opener(", "Module(", "Layout("} {
			if strings.Contains(statement, primitive) {
				t.Fatalf("%s sidecar uses the DeepRead-only primitive %s: %s", slug, primitive, statement)
			}
		}
	}
	// The layout compiles to one module per container cell, and every one of
	// them is a plain upstream Source/Col statement.
	record, found, err := review.Load(chapter.DocPath)
	if err != nil || !found {
		t.Fatalf("%s review record: %v", slug, err)
	}
	docBytes := mustReadFile(t, chapter.DocPath)
	manifest, _, err := bundle.LoadManifest(chapter.DocPath, docBytes)
	if err != nil {
		t.Fatalf("%s manifest: %v", slug, err)
	}
	compiled, err := review.Compile(record, review.Input{
		DocBytes: docBytes, Manifest: manifest, Blocks: chapter.Blocks,
	}, review.CompileOptions{Lang: "zh-CN"})
	if err != nil {
		t.Fatalf("%s compile: %v", slug, err)
	}
	if len(compiled.Modules) < 2 {
		t.Fatalf("%s layout compiled to %d module(s), want one per container cell", slug, len(compiled.Modules))
	}
	if _, err := view.ValidateForDeliveryWithOptions(chapter.DocPath, docBytes, parsed.Statements, parsed.Envelope.Sources, bundle.ProfileCanvas, "zh-CN", bundle.ReadModeTranslated, true); err != nil {
		t.Fatalf("%s compiled fallback is not a publishable v3 delivery: %v", slug, err)
	}
}

func mustReadFile(t *testing.T, path string) []byte {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return raw
}

// TestIssueMapBookEntrance covers the section-grouped Issue Map (本期地图): the
// two flagship chapters show their accent, signature thumbnail, and reader
// question, while the standard and read-only chapters stay compact entries with
// working navigation links.
func TestIssueMapBookEntrance(t *testing.T) {
	book := exportArchetypeBook(t)
	doc := book.html[variantTranslated]
	start := strings.Index(doc, `<section class="dr-issue-map"`)
	if start < 0 {
		t.Fatal("delivery has no Issue Map entrance")
	}
	end := strings.Index(doc[start:], `</section></section>`)
	if end < 0 {
		t.Fatalf("Issue Map entrance is not closed:\n%s", doc[start:start+2000])
	}
	issueMap := doc[start : start+end]
	if !strings.Contains(issueMap, `<h2 id="dr-issue-map-title">本期地图</h2>`) {
		t.Fatalf("Issue Map title is not the localized 本期地图:\n%s", issueMap)
	}
	for _, group := range []string{"Features", "Briefs"} {
		if !strings.Contains(issueMap, `data-section="`+group+`"`) || !strings.Contains(issueMap, `<h3>`+group+`</h3>`) {
			t.Fatalf("Issue Map did not group chapters under section %q", group)
		}
	}
	if count := strings.Count(issueMap, `data-issue-flagship="true"`); count != 2 {
		t.Fatalf("flagship entrance entries = %d, want 2", count)
	}
	if count := strings.Count(issueMap, `data-signature-thumb="true"`); count != 2 {
		t.Fatalf("signature thumbnails = %d, want one per flagship chapter", count)
	}
	for _, want := range []string{
		"她留下的档案，究竟缺了什么？",
		"一条排队队列，如何在四年里把等待变成成本？",
	} {
		if !strings.Contains(doc, want) {
			t.Fatalf("Issue Map lost the flagship reader question %q", want)
		}
	}
	for _, want := range []string{">旗舰<", ">标准<", ">仅原文<"} {
		if !strings.Contains(issueMap, want) {
			t.Fatalf("Issue Map lost the tier badge %s:\n%s", want, issueMap)
		}
	}
	for _, prefix := range []string{"c01", "c02", "c03", "c04"} {
		link := `href="#` + prefix + `" data-chapter-link="` + prefix + `"`
		if !strings.Contains(issueMap, link) {
			t.Fatalf("Issue Map has no working entrance link for %s", prefix)
		}
	}
	// The signatures are deterministic inline SVG drawings, never remote assets.
	if !strings.Contains(issueMap, `<svg viewBox="0 0 96 64"`) {
		t.Fatalf("signature thumbnail is not an inline deterministic SVG")
	}
	// The entrance is deterministic: the same book renders the same map.
	second := exportBook(t, book.fixture, map[string]variantSpec{
		variantTranslated: {mode: bundle.ReadModeTranslated},
	})
	if second.html[variantTranslated] != doc {
		t.Fatalf("two exports of the same book produced different Issue Maps")
	}
}

// TestLayoutArchetypesBrowserMatrix runs the real Chrome harness over the
// archetype book at 360/390/768/1440px in translated, original, and bilingual
// modes with and without scripting: zero horizontal overflow, zero layout
// overlap, zero contrast regressions, and full sequential readability of the
// steps and split containers without JavaScript.
func TestLayoutArchetypesBrowserMatrix(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not available; browser matrix skipped")
	}
	chrome := findChromeBinary()
	if chrome == "" {
		t.Skip("no Chrome/Chromium installed; browser matrix skipped")
	}
	fixture := buildLayoutArchetypeBook(t)
	dir := t.TempDir()
	paths := make([]string, 0, 3)
	for _, variant := range []struct {
		name string
		mode string
	}{
		{name: "translated", mode: bundle.ReadModeTranslated},
		{name: "original", mode: bundle.ReadModeOriginal},
		{name: "bilingual", mode: bundle.ReadModeBilingual},
	} {
		outPath := filepath.Join(dir, variant.name+".html")
		if _, err := ExportBook(fixture.BookDir, nil, outPath, ExportOptions{
			Mode: variant.mode, Lang: "zh-CN", AllChapters: true,
		}); err != nil {
			t.Fatalf("export %s archetype delivery: %v", variant.name, err)
		}
		paths = append(paths, outPath)
	}
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	args := []string{filepath.Join(repoRoot, "scripts", "verify_browser.py"),
		"--widths", "360,390,768,1440", "--modes", "translated,original,bilingual",
		"--no-js", "--strict", "--require-browser", "--chrome", chrome}
	for _, path := range paths {
		args = append(args, "--html", path)
	}
	cmd := exec.Command(python, args...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("browser matrix reported defects on the #36 archetypes: %v\n%s", err, output)
	}
	if !strings.Contains(string(output), "Findings: no findings") {
		t.Fatalf("browser matrix did not report a clean pass:\n%s", output)
	}
	for _, marker := range []string{"360px", "390px", "768px", "1440px", "bilingual js=off", "translated js=off"} {
		if !strings.Contains(string(output), marker) {
			t.Fatalf("browser matrix did not cover %s:\n%s", marker, output)
		}
	}
}
