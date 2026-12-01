# DeepRead（`deepread`）

[English README](README.md) · [宿主 Agent 手册（`SKILL.md`）](SKILL.md) · [ADR 0006](docs/adr/0006-headless-go-deepread-engine.zh-CN.md) · [ADR 0007](docs/adr/0007-dual-face-genui-and-translation-layer.zh-CN.md) · [ADR 0008](docs/adr/0008-reviewed-reading-and-editorial-studio.zh-CN.md)

一套无头、纯 Go 单二进制的长文深读能力层与 Agent 技能，面向 Markdown 与 EPUB 长文。专为由 AI Agent（云电脑、Muse、群机器人、Claude Code、Codex、Pi、Antigravity 等）自主安装与调用而设计：交付**一份**离线 HTML 阅读器——正面默认是**去文字墙、全信息量结构化精读画布**（`dual` 默认，保留约 95%+ 原文事实、人物案例、原声金句与原刊图表，结合胶囊标签要点、因果 SVG、可交互滑块/切换、对比表与时间线），背面是逐字节不可变的完整原文与并行翻译层（`中文 / EN / 双语` 一键切换，每幕支持 `查看原文 ↗` / `预览`）；同时提供 `--face inline`（段落级交错互动长文）与 `--face hybrid`（篇首导览画布 + 段落级伴读），保持与 `Mark Go Go` v3 磁盘格式的单向兼容。

> 本仓库自 `v0.2.0` 起采用全新的纯 Go 架构实现，取代早期已退役的 Python 原型；`v0.3.0` 增加翻译层、canvas 画布与整书单文件导出；[`v0.4.0-rc.1`](docs/releases/v0.4.0-rc.1.md) 是审读记录、编辑工作室、正式导出门禁、`deepread verify` 与运行溯源的首个 Release Candidate。GitHub 的 `latest` 在 `v0.4.0` 正式发布前仍指向最近的稳定版。

---

## 给人类用户：直接把下面这段提示词发给你的 Agent / 云电脑

你不需要手动装环境或敲命令。直接复制下面这段话，发给你的云电脑 Agent 或编程 Agent：

```text
请在这台机器上帮我安装并配置 `deepread`（仓库地址：https://github.com/Bayern99/deep-reading）。
请阅读仓库 README，并严格按「给 Agent 的自安装与自检手册」执行：
1. 从最新 GitHub Release 下载对应系统架构的 `deepread` 静态二进制（校验 SHA-256）并放入 PATH。
2. 把 `SKILL.md` 原样安装到你当前生效的 skills 目录，以便后续会话直接调用。
3. 在临时目录跑通冒烟自检，并在验证通过后清理临时目录。
4. 向我汇报：二进制路径、SKILL.md 路径与自检结果。除非网络受限，否则不要让我手动敲命令。
```

---

## 给 Agent 的自安装与自检手册

请完整阅读并按步骤执行，不要猜测命令参数，也不要跳过冒烟自检。

### 完成判定标准（Done Criteria）

仅当以下三项全部满足时才算配置完成：
1. `deepread` 已位于 `PATH`（例如 `~/.local/bin/deepread`）且可执行，`deepread catalog` 退出码为 `0`。
2. `SKILL.md` 已原样落盘到当前宿主 Agent 的 skills 目录。
3. 下方临时目录冒烟自检退出码为 `0`、产出非空 HTML，且已清理临时目录。

### 第 1 步：识别当前平台

将 `uname -s` 与 `uname -m` 映射到对应的 Release 产物名：

| 系统（`uname -s`） | 架构（`uname -m`） | Release 产物名 |
|---|---|---|
| `Linux` | `x86_64` / `amd64` | `deepread-linux-amd64` |
| `Linux` | `aarch64` / `arm64` | `deepread-linux-arm64` |
| `Darwin` | `arm64` | `deepread-darwin-arm64` |
| Windows | `amd64` | `deepread-windows-amd64.exe` |

先检查是否已安装：

```bash
command -v deepread && deepread catalog >/dev/null 2>&1 && echo "ALREADY_INSTALLED"
```

### 第 2 步：获取二进制与 `SKILL.md`

按顺序选用**第一条可行路径**。

#### 路径 A — 直接从公开 GitHub Release 下载（推荐，无需 Go 或 `gh` 登录）

直接使用 `curl` 下载最新**稳定版** Release 的二进制、`SKILL.md` 与 `SHA256SUMS.txt`。若要安装当前 Release Candidate，把 `releases/latest/download` 换成 `releases/download/v0.4.0-rc.1`，并阅读 [RC 发行说明](docs/releases/v0.4.0-rc.1.md)：

```bash
ASSET="deepread-linux-amd64" # 按上表替换为当前平台产物名
BASE="https://github.com/Bayern99/deep-reading/releases/latest/download"
TMP_DL="$(mktemp -d)"

curl -fsSL "$BASE/$ASSET" -o "$TMP_DL/$ASSET"
curl -fsSL "$BASE/SKILL.md" -o "$TMP_DL/SKILL.md"
curl -fsSL "$BASE/SHA256SUMS.txt" -o "$TMP_DL/SHA256SUMS.txt"

# 校验 SHA-256（Linux 用 sha256sum，macOS 用 shasum -a 256）
(
  cd "$TMP_DL"
  if command -v sha256sum >/dev/null 2>&1; then
    grep -E "  (${ASSET}|SKILL\.md)$" SHA256SUMS.txt | sha256sum -c -
  else
    grep -E "  (${ASSET}|SKILL\.md)$" SHA256SUMS.txt | shasum -a 256 -c -
  fi
)

mkdir -p "$HOME/.local/bin"
install -m 0755 "$TMP_DL/$ASSET" "$HOME/.local/bin/deepread"
export PATH="$HOME/.local/bin:$PATH"
```

若 `$HOME/.local/bin` 尚未加入持久 `PATH`，请追加到对应 shell 配置文件（如 `~/.bashrc` 或 `~/.zshrc`）。

#### 路径 B — 本地源码编译（已有代码仓库且安装了 Go 时作为兜底）

```bash
mkdir -p "$HOME/.local/bin"
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o "$HOME/.local/bin/deepread" ./cmd/deepread
export PATH="$HOME/.local/bin:$PATH"
```

#### 若两条路径均不可用

立即停止并向用户明确说明缺少哪一项前置条件：
- 允许访问 `github.com`（或手动从 `https://github.com/Bayern99/deep-reading/releases/latest` 下载），**或者**
- 由用户直接发送对应平台的二进制文件（`$ASSET`）与 `SKILL.md`。

### 第 3 步：注册 `SKILL.md`

先确认当前宿主运行时实际扫描的 skills 目录，再将 `SKILL.md` **原样复制**过去（不要覆盖无关技能，也不要删改或摘要 `SKILL.md`，因为其中包含精确 CLI 语法、退出码 `0`–`5` 与防套话规则）：

- Claude Code：`~/.claude/skills/deepread/SKILL.md`
- Codex：`~/.codex/skills/deepread/SKILL.md`
- 通用宿主（Muse、Pi、OpenClaw、Antigravity 等）：放入宿主配置的 skills 目录（常见为 `~/.agents/skills/deepread/SKILL.md` 或 `<workspace>/skills/deepread/SKILL.md`）。

复制完成后删除 `$TMP_DL`。

### 第 4 步：必须执行的冒烟自检

在向用户汇报“已就绪”之前，必须执行以下完整闭环测试：

```bash
TMP_SMOKE="$(mktemp -d)"
cat > "$TMP_SMOKE/sample.md" <<'EOF'
# Smoke Test

## Why Sparse Reading Works

Long prose loses coherence when rewritten into bullet cards. Keeping the original paragraphs untouched while adding one focused diagram preserves the author's voice and clarifies structure.
EOF

deepread ingest "$TMP_SMOKE/sample.md" -o "$TMP_SMOKE/bundle" >/dev/null
deepread catalog >/dev/null
cat <<'EOF' | deepread write "$TMP_SMOKE/bundle/sample.md" --statements - --source s1="Why Sparse Reading Works"#1 >/dev/null
root = Col([mode_check])
mode_check = Source(["s1"], [Title("Reading Mode Comparison", "md"), Table(["Mode", "Prose", "Scaffold"], [["Summary card", "Rewritten", "Redundant"], ["DeepRead", "Untouched", "Sparse table"]])])
EOF
deepread export "$TMP_SMOKE/bundle/sample.md" -o "$TMP_SMOKE/out.html" >/dev/null
test -s "$TMP_SMOKE/out.html" && echo "SMOKE_TEST_OK"
rm -rf "$TMP_SMOKE"
```

### 第 5 步：向用户汇报就绪状态

用简洁四点回报：
1. 二进制路径（`which deepread`）及已校验的产物名；
2. `SKILL.md` 安装路径；
3. 冒烟自检结果（`SMOKE_TEST_OK`）；
4. 提示用户现在可以直接发来任意 `.md` 长文或 `.epub` 电子书开始深读。

---

## 运行约束速览

在承接第一篇真实深读任务前，请完整阅读 [SKILL.md](SKILL.md)。核心红线：

- **第 0 步阅读契约先行**：动手前先定下 `targetLang`、`mode`、`scope` 与交付形态（**一份**统一离线 HTML）。用户已经说明语言就立即采用，不得重复询问；但超过 5 个内容章节且未明确章节/topic/全部时，必须先展示导入后的栏目分组与建议档位，等待用户确认后再开始编辑。
- **一目录一文档**：每篇文章或 EPUB 章节独占一个工作目录（`<doc>.md`、`assets/`、`.deepread/`），严禁混放两篇主文章。
- **Prose-by-Reference（正文永不改写/永不就地翻译）**：原文段落一字不改；认知支架保存在 `.<doc>.genui.json`（默认 50 组件 canvas，`--profile margin` 回落旧 10 原语），译文保存在 `.deepread/translations/<lang>.json`。
- **并行翻译层**：`deepread blocks` 列出实时可译单元，`deepread translate` 接收 JSON、`{"entries":[…]}` 或 JSONL 的 `{id, sourceHash, text}` 批次，`inspect` 回报 `coveragePct`/`staleBlocks`；覆盖率未达 100% 或有过期块时，`export` 拒绝输出 translated/bilingual 页面。
- **EPUB 两阶段 + 单一 HTML**：`deepread ingest book.epub -o <dir>` 纯 Go 安全拆出 `index.md`、`book.json`（栏目层级、稳定 ID、清洗后字数、内容角色与原图出现清单）及每章独立的 `chapters/<NN>-<slug>/chapter.md`；用 `deepread plan` 确认 `.deepread/reading-plan.json`，再用 `deepread export --book <dir> --chapters <spec> -o <one>.html` 交付，**绝不**给用户一堆 `chapter.html`。
- **离线双面阅读器**：`深读 ↔ 原文` 同页切换、`--cite` 生成的 `查看原文 ↗` 段落锚点、Go 预渲染的响应式孤岛，以及由 SHA-256 CSP 哈希锁定的唯一常量运行时脚本（`--no-js` 可产出静态页）。图片按硬预算内联（单图 512 KiB / 整页 1.5 MiB），或用 `--external-assets` 拷贝到 HTML 旁。
- **正式门禁，无静默降级**：`export` 默认启用严格编辑门禁，先把渲染结果写入目标目录的暂存文件，对暂存文件跑完整终检（重复 DOM id、空阅读面、断链跳转与未绑定主张、不可见引用锚点、英文面泄漏合成 `§` 标题、残留下载站水印、被禁通用两列表、损坏的原图资产、旗舰评审记录过期），全部通过后才原子替换发布。任一项失败都会删除暂存文件、保持既有交付零字节不变，并以退出码 `3` 返回。`--compat-upstream` 是唯一的显式放宽开关，且会记录在运行溯源中。
- **运行溯源**：每次正式导出都会写 `<out>.run-provenance.json`，并在 `<head>` 内嵌不可见的 `<meta name="deepread-provenance">` 摘要。`deepread verify <out.html>` 可对已发布文件重跑同一门禁，离线复核交付。
- **短码批注闭环**：每个模块展示始终可见的可选中短码（`<bundleId>·<statement>@r<rev>`），群聊回复即可驱动幂等 `note add` + 压实 CAS `patch` 局部重生成。

```bash
deepread ingest    <article.md|book.epub> -o <bundle-dir> [--lang <bcp47>] [--source-lang <bcp47>] [--mode original|translated|bilingual]
deepread inspect   <doc.md> [--heading <h> [--occurrence <n>] | --lines <a:b>]
deepread plan      <book-dir> [--init|--show|--confirm] [--scope <scope>] [--flagship <spec>] [--standard <spec>] [--read-only <spec>] [--exclude <spec>]
deepread design-context --book <book-dir> [--json]
deepread prepare   <doc.md> --breaks <file|->
deepread catalog   [--profile canvas|margin]
deepread blocks    <doc.md>
deepread write     <doc.md> --statements <file|-> --source <id>="<Heading>"[#<occ>] [--cite <stmt>:<srcId>=<blockId>] [--profile canvas|margin]
deepread translate <doc.md> --lang <bcp47> --input <file|-> [--mode translated|bilingual]
deepread note add  <doc.md> (--node <stmt> [--source <srcId>] | --heading <h>) --text "<note>" [--rev <r>] [--msg-id <id>]
deepread patch     <doc.md> --replace <stmt> --expect-hash <sha256> --statements <file|-> [--resolve-note <id>]
deepread export    <doc.md> -o <out.html> [--compat-upstream] # 或：<doc1.md> <doc2.md> … / --book <dir> --chapters <spec>
deepread export    --review-sheet <book-dir> -o <review-sheet.html>  # 或 --book <dir> --review-sheet
deepread verify    <out.html> [--json] [--book <book-dir>|--doc <doc.md>]... [--provenance <path>]
deepread review    status|validate|compile <doc.md> [--lang <bcp47>] [--require-approved] [--no-citations]
deepread review    revise <doc.md> --patch-file <file|-> [--dry-run] [--msg-id <id>] [--note <noteId>] [--expected-sha256 <hash>]
# 多章大书默认需要已确认计划；显式 --chapters、--all-chapters 或 --scope 可覆盖范围门禁。
```

### 正式门禁、运行溯源与 `deepread verify`

`export` 是发布门禁而不是渲染器：默认严格编辑范围，先把渲染字节与运行溯源一并写入目标目录的暂存文件，对暂存文档重跑全部终检，通过后才将两个文件作为一对原子发布。任一项检查或改名失败即删除全部暂存文件、既有的 `<out>.html` 与 `<out>.run-provenance.json` 这一对保持逐字节不变，并以退出码 `3` 在 `error.issues` 里逐条给出章节 / 模块 / 块 / id。默认范围没有静默降级：`--compat-upstream` 是面向未修改上游 `Mark Go Go` 包的显式开关，并把更窄的已验证范围记录进溯源。

已发布交付自带说明：阅读器界面不显示任何工程信息，`<head>` 内嵌不可见的 `<meta name="deepread-provenance">` 摘要，其余信息写在同一目录的 JSON 中：

| 产物 | 命名 | 内容 |
| --- | --- | --- |
| HTML 交付 | `/path/out.html` | 单文件离线阅读器；不含时间戳，也不含自引用哈希 |
| 运行溯源 | `/path/out.run-provenance.json` | `schemaVersion`、`binaryVersion`/`binaryCommit`、`skillSha256`、`inputFingerprint`、`cleanRulesVersion`、`readingPlanSummary`、`chapters[]`（slug/stableId/prefix/docId/bundleId/role/tier/revision/contentHash/reviewStatus）、`exportOptions`、`validationScope`、`compatMode`、`generatedAt`（RFC3339 UTC）与 `htmlSha256` |

命名规则固定：去掉结尾 `.html`/`.htm` 后追加 `.run-provenance.json`。同一固定输入连续导出两次得到逐字节相同的 HTML，只有外部 JSON 的 `generatedAt` 不同。

```bash
deepread verify out.html                       # 自动发现 out.run-provenance.json
deepread verify out.html --book books/example  # 同时复核清洗规则版本与每章审读记录
deepread verify out.html --doc bundles/essay/essay.md   # 同时复核输入指纹
deepread verify multi.html --doc a.md --doc b.md        # 多文档交付，按导出顺序传入
deepread verify out.html --json                # 机器可读报告
```

`verify` 成功时退出 `0` 并输出报告（`ok`、`checks`、`compatMode`、`chapterCount`、`provenance`），失败时退出 `3` 并给出结构化诊断。对没有运行溯源的旧交付，`verify` 仍能依据文档自身的 `data-tier` / `data-lang-mode` 独立复核。

`--doc` 可重复传入，每份文档都按它真实的章节前缀（`c01`、`c02` …）绑定——来源依次为运行溯源、`book.json` 与渲染出的章节属性，绝不硬编码 `c01`。报告里的 `checks` 与交付记录的 `validationScope.checks` 完全一致，因此 `--book` 复核也会列出 `clean-rules-version`。HTML 与 `.run-provenance.json` 作为一对原子发布：任一改名失败都会把既有的一对文件逐字节还原。

### 审读记录：每章一份主张 SSOT

章节可以带一份 `.deepread/review-record.json`（`schemaVersion: 1`），与不可变的原文、并行的译文并列。它同时是 `Mark Go Go v3` 回退与富阅读页的可编辑源头：改一个数字或一句限定，所有语言、v3 侧车与引用图一起更新。

| 区块 | 固定了什么 |
| --- | --- |
| `evidence[]` | 块 id + `sourceHash`，可选字节区间 / 摘录摘要 / 出现次序号，或原图资产摘要 |
| `claims[]` | 类型（`reported` · `quote` · `attributed` · `inferred` · `computed`）、证据 id、`meaning`（主体、事件、时期、发生年/发布年/目标年、单位、地理、定义、分母、基准、精度、数值）与 `requires[]` |
| `path[]` | 默认阅读路径顺序（`claim` · `relation` · `comparison` · `timeline` · `calculation` · `media` · `group`） |
| `relations[]` | `qualification` · `causal` · `temporal` · `comparison`；跨不同地理层级、观测期、单位或定义共用坐标轴会被拒绝 |
| `calculations[]` | 白名单精确 `math/big.Rat` 算子（`add` · `sub` · `mul` · `div` · `pct_point_add` · `pct_point_sub` · `relative_remaining_reduction` · `ratio` · `pct_change`），含输入、单位、假设、精度与取整 |
| `media[]` | 章内每张原图：角色、处置、目标、理由 |
| `expressions[]` | 按 id 的多语言表述，支持 `{{claim:id}}`、`{{calc:id}}`、`{{value:claim-id}}` 槽位，由 Go 计算值填充；记录声明的目标语言必须在每条表述里存在，`meaning.value.unitLabels` 按语言本地化单位 |
| `graphics[]` | 本章的编辑图形：`plot`（声明式 mark、刻度、分面小多图、参考线、标注，以及显式的 `unreported` 虚线区间）、`diagram`（只声明节点、关系与分组——宿主零坐标）、`annotated_image`（在原图上叠加编号且绑定主张的热点）、`metric_tables`（保留单位与对照层的多列指标表）、`art`（经净化的、作用域受限的自定义 SVG 片段，其中的事实文本必须绑定主张） |
| `signals[]` | 本章的声明式交互：`highlight` · `select` · `step` · `predict` · `sort`/`filter` · `toggle-voice` · `scenario`/`probe`；只引用现存 claim id，编译为 `data-*` 属性与一份惰性 JSON 载荷 |
| `reviews[]` | 审阅人、结论，以及结论所依赖的语义摘要与呈现摘要 |

```bash
deepread review status   <doc.md>
deepread review validate <doc.md> [--require-approved]
deepread review compile  <doc.md> --lang <bcp47> [--no-citations] [--require-approved] [--model <m>] [--request <r>]
deepread review revise   <doc.md> --patch-file <file|-> [--lang <bcp47>] [--msg-id <id>]
                         [--note <noteId>]... [--expected-sha256 <hash>] [--dry-run] [--force]
                         [--approve --reviewer <name>]
```

`review compile` 会先按当前章节校验记录、用精确有理数重算每个派生值，再把 v3 侧车（含 `.genui.prev.json`、`.deepread/history/rN/` 与记录里的镜像哈希）、`.deepread/citations.json`、注记账本与记录本身作为**一个原子代次**发布。拒绝项带稳定代码并以 `3` 退出：`EVIDENCE_SOURCE_MISMATCH`、`TEMPORAL_EVIDENCE_CONFLICT`、`COMPUTED_MARKED_REPORTED`、`CALC_MISSING_BASELINE`、`CALC_ASSUMPTION_UNIT_CONFLICT`、`CALC_CYCLE`、`CALC_DIVIDE_BY_ZERO`、`CALC_OUTPUT_MISMATCH`、`INCOMPARABLE_AXIS`、`UNACCOUNTED_MEDIA`、`MEDIA_PRIMARY_NOT_ON_PATH`、`REQUIRES_NOT_ON_PATH`、`EXPRESSION_MISSING`、`EXPRESSION_LANG_MISSING`、`EXPRESSION_VALUE_MISMATCH`、`STALE_REVIEW_RECORD`、`STALE_PRESENTATION_REVIEW`。仅措辞变化在 `review status` 里保持独立状态 `stale_presentation`，但它与 `stale_semantic` 一样阻断正式交付，直到记录被重新批准——手工改过的数字绝不能在“审阅者看过”的名义下发布。

### 声明式图形：Plot、Diagram、AnnotatedImage 与指标表

`graphics[]` 是编辑设计层。宿主只声明数据与构图，坐标、标签位置与字号全部由 Go 用保守的全宽 CJK 加比例拉丁字形表决定：交付时不在浏览器里测量，常规图形也不再手写坐标。

- **意义优先。** 单位、观测期、地理范围、定义、分母与基准都来自所绑定主张的 `meaning`；含义不同的序列绝不共用一条轴（`INCOMPARABLE_AXIS`，即 `c13`/`c80` 规则），应改用分面小多图（每个分面必须写明自己的地理/观测期/定义表头，`FACET_HEADER_INCOMPLETE`）、各自成图或表格。金额性质（认捐、估值、五年支出）同样带类型。
- **不发明事实。** 序列、参考线、标注或热点没有 `claimId` 会被拒绝（`UNBOUND_PLOT_FACT`）；全部同值的柱状图与两根柱子的凑数图会被拒绝（`MEANINGLESS_PLOT`）；原文缺口保持缺口：`unreported` 区间渲染为虚线「原文未报告」带，折线绝不跨缺口插值（`PLOT_UNREPORTED_INTERPOLATED`）。
- **几何被测量。** 每张编译后的图形在导出前按 360px 与 390px 复检：`SVG_TEXT_OVERFLOW`、`SVG_TEXT_OVERLAP`、`SVG_FONT_TOO_SMALL`（等效字号低于 12px）、`SVG_LOW_CONTRAST`（WCAG AA）、`SVG_TOUCH_TARGET_TOO_SMALL`（低于 44px）。图形必须声明窄屏策略（`reflow`、`vertical`、`scroll_with_overview`、`summary_expand`），600px 宽的响应式图形无法把 7px 字号塞进交付。
- **图由本仓库布局。** 确定性分层布局（环检测、拓扑分层、重心法减少交叉、按测量放置节点与关系标签、独立反馈车道保留每条环边）——EPL-2.0 的 `elk-go` 移植被明确拒绝。声明了流量的 `flow` 图必须守恒（`FLOW_NOT_CONSERVED`）。
- **一份记录，两种输出。** 富 HTML 渲染测量后的图形、忠实指标表、本地化标注图例与其旁的强制限定；v3 侧车编译成 100% 目录兼容的回退（多列表格或原图），`Mark Go Go` 兼容性不变，`--compat-upstream` 导出仍保持纯 v3 面。
- **`deepread verify` 会从 HTML 本身重新测量每张 `<svg>` 图形**（`figure-geometry`），用同一套白名单重新校验每份作用域 Art 样式表与命中板（`declarative-signal-integrity`），并拒绝任何会加载远程来源的交付子资源（`offline-resource-integrity`、`EXTERNAL_RESOURCE_FORBIDDEN`），被篡改或手改过的页面会以同样的代码被拒绝发布。

### 声明式交互、按视图拆分的孤岛与受限自绘原语 Art

`signals[]` 让已审阅章节里绑定主张的标记变成阅读交互，而**不需要一行 Agent 撰写的 JavaScript**。Go 把每个信号编译成 `data-*` 属性加一份惰性的 `<script type="application/json">` 载荷，由唯一常量运行时（仍以精确 SHA-256 `script-src` CSP 哈希锁定）读取。`--no-js` 下不输出任何 `<script>` 元素，每一帧都留在阅读顺序里。

- `highlight`：同一个键把同一测量在多个视图之间交叉高亮（图上的标记、层级图版、步骤帧），悬停、聚焦或点击触发，`Escape` 或再次点击清除。
- `select`：任何绑定主张的图形标记都能打开定位到标记的证据抽屉，显示精确的本地化原文摘录（译文段、原文措辞或双语），一个真正的「跳转到原文」链接指向当前语言下可见的段落，以及「回到标记」按钮把焦点还给触发它的标记。
- `step`：`steps` 容器可随滚动通过 `IntersectionObserver` 推进，也可用键盘上一步/下一步控件推进；`aria-current="step"` 标记当前层级，关闭脚本时每一帧仍完整可读。
- `predict`：先猜后揭晓。若所绑定的来源没有记录答案，编译期直接拒绝（`PREDICT_MISSING_ANSWER`，退出码 `3`）；关闭脚本时答案收在原生 `<details>` 折叠项后。
- `sort` / `filter`：确定性的客户端排序与筛选，**只**对声明了 `sortable: true` 且各行共用同一单位、观测期、地理层级与定义的表格开放；其余一律 `INCOMPARABLE_SORT_FORBIDDEN`（退出码 `3`）。
- `toggle-voice`：筛选本章的编辑声音或直接引语；状态写在 data 属性上，因此切换语言后仍然保留，关闭脚本时所有声音都可见。
- `scenario` / `probe`：在原文明确报告的两种口径之间切换（`47% + 2 个百分点 = 49%` 与相对口径 `48.06%`），并在离散的报告点之间逐点探测。原文没有报告的点显示「原文未报告」／`Unreported in source`；任何需要插值的探测或口径都报 `PROBE_NOT_REPORTED` / `SIGNAL_SCENARIO_INTERPOLATES`。

响应式 `Source` 孤岛按视图拆分：维度按其真正影响的子区域与动作分组，因此同一个 `Source` 内两个互相独立的响应式视图不会再互相乘到 64 种状态上限之外；若单个视图仍然超限，则降级为静态且完全可读的渲染并给出 `REACTIVE_STATE_EXPLOSION` 警告。

`art` 是唯一的自绘图形原语，门禁很硬。宿主撰写惰性 SVG 片段加 CSS 规则，Go 把规则严格限定在图形容器内（`#<fig-id> ...`），按需生成由 Go 计算的装饰对齐网格，并复用与其他图形相同的几何检查器测量 `<text>` 位置。其余一律在编译期拒绝：除同文档片段外的 `url(...)`、`@import`、`<image>`/`xlink:href`/`<use>`、`<script>`、`<style>`、`<foreignObject>`、`on*` 事件属性、`style=""`、`javascript:`、`expression()`，以及任何 `scale()`/`matrix()` 变换（`ART_UNSAFE_SVG`、`ART_UNSAFE_CSS`），以及任何带数字却没有绑定现存主张的事实文本（`ART_UNBOUND_FACT`），或溢出／等效字号低于 12px 的文本（`SVG_TEXT_OVERFLOW`、`SVG_FONT_TOO_SMALL`）。

作用域 CSS 是严格白名单而非黑名单：只能设置 SVG 呈现属性（`fill`、`stroke`、`opacity`、`font-weight`、`letter-spacing`、`text-anchor`、`rx`/`ry` 等），值只能是十六进制颜色、关键字、纯数字或已登记的 `var(--token)`；`font-size`、`display`、`visibility`、`position`、`content`、`transform`，以及除数值型 `rgb()`/`hsl()` 之外的所有函数都会被拒绝。选择器只能是 `#<fig-id>` 加后代空格、白名单 SVG 标签、`.class`、`[data-…]` 与 `:hover`/`:focus`/`:focus-visible`/`:active`，因此作用域 CSS 永远无法逃出图形容器去隐藏整本书。任意文字系统里的数字（ASCII、`４２％`、`五十`、`四成`）以及 `<desc>`/`aria-label` 中的数字都算事实，作者 `id` 会加上图形 id 前缀，交付后的样式表与命中板嵌套由 `deepread verify` 重新校验（`ART_UNSAFE_CSS`、`ART_UNSAFE_SVG`）。`Art` 编译成合法的 v3 回退（其绑定事实的忠实表格）；`--disable-art` 保留该 v3 回退而不呈现自绘图，因此若盲评认为它相对 `Plot`/`Diagram` 没有带来审阅增益，运营方可以干净地关掉这个原语。

一份交付就是一个离线文件，因此任何媒体、框架、样式表或 `<use>` 都不得加载远程来源：远程图片会退化为其替代文字，`deepread verify` 对任何会离开文件的子资源报 `EXTERNAL_RESOURCE_FORBIDDEN`（正文超链接仍保留外部 `href`）。

`EXPRESSION_LANG_MISSING` 拦住静默语言回退：当 `zh-CN` 已被声明（或就是请求的正式目标语言）时，每条表述——主张、限定、计算、假设、关系、标题与图注——都必须带该语言。`EXPRESSION_VALUE_MISMATCH` 拦住数字漂移：量化主张的表述若手写数字（没有 `{{value:}}`/`{{calc:}}` 槽位），必须与审阅值一致。

#### 局部修订与依赖影响预览

`review revise` 按 id 接受结构化 JSON 补丁——主张（`meaning`、`evidence`、`requires`、`kind`、`value` 等）、按语言的表述，或 evidence / relation / calculation / media / path 条目——不必再把同一个事实分别重写进标题、图表、时间线与各语言：

```bash
deepread review revise bundles/essay/essay.md --dry-run --patch-file - <<'JSON'
{"claims":[{"id":"c-target","evidence":["e-published"],"meaning":{"targetYear":"2026"}}],
 "expressions":[{"id":"claim:c-target","langs":{
   "zh-CN":{"text":"该计划的目标年份是 2026 年。"},
   "en":{"text":"The plan's target year is 2026."}}}]}
JSON
```

`--dry-run` **零**磁盘写入，并依据记录自身的依赖图（`证据 -> 主张 -> 计算 -> 计算 -> 计算结果主张 -> 关系 -> 路径/图/表述槽位 -> 引用 -> requires[]`，包含 `claim:`/`evidence:` 计算输入与 `{{calc:}}`/`{{claim:}}`/`{{value:}}` 槽位引用）输出完整传递影响：`invalidationKind`（`semantic` 与 `presentation`）、`affectedClaims`、`affectedCalculations`、`affectedRelations`、`affectedPathItems`、`affectedMedia`、按语言列出的 `affectedExpressions`（纯措辞补丁只报实际改动的语言）、`affectedCitations`、`caveatsNeedingReReview`（修订前后 `requires[]` 的并集，因此**被删除**的限定同样会被列出），以及无需重审、按逐主张指纹保留既有审阅状态的 `unaffectedClaims` / `preservedReviews`。

提交时，记录（含代次元数据、保留的审阅指纹与 `msgId` 幂等账本）、重新编译的 `Mark Go Go v3` 侧车与 `.genui.prev.json` 撤销副本（**先于**新侧车落地写入）、`.deepread/history/rN/` 快照、`.deepread/citations.json` 与带归属的注记账本作为**一个代次**一起发布。任一步失败（包括发布中途的写入或改名错误）都会把所有文件逐字节还原、保留原有权限位并清理暂存残片。发布还会先写下发布意图（`.deepread/publish-intent.json` 与待用快照），因此被中途杀掉的进程会在下一次 `review compile`/`review revise` 于 CAS 检查前自动回滚，而不会伪装成 `UPSTREAM_SIDECAR_CONFLICT`。

修订**从不自动批准**。未显式提供 `--approve --reviewer <名称>` 时，它仍会提交记录、侧车、引用图与保留的未受影响指纹，但被改动的会停留在 `stale_semantic`（或 `stale_presentation`），`review validate --require-approved` 继续以 `3` 退出，直到具名审读人签署。

`--msg-id <id>` 让最近 64 条消息滚动幂等窗口内完全相同的重放成为幂等空操作（`"idempotentReplay": true`，不新增历史版本、不重复解决批注）。规范载荷包含补丁、语言、排序去重后的 `--note` id 以及是否请求批准，因此同一 id 搭配不同载荷会以 `5` 退出并报 `MSG_ID_CONFLICT`。修订不会覆盖与记录中代次不再匹配的侧车：记录中的 SHA-256 镜像哈希（以及 `--expected-sha256`）是 CAS 门禁，命令以 `5` 退出并给出 `UPSTREAM_SIDECAR_CONFLICT` 与以首个差异点为中心的语句级差异；需要显式 `--force` 才能覆盖。

编译或修订记录时会保留本二进制未建模的扩展键——`review-record.json` 顶层与每个条目对象内部——宿主 Agent 自己的元数据不会被悄悄丢弃。

正式 `export` 与 `verify` 在记录存在时会重跑该门禁：v3 侧车必须正是这份记录编译出的回退；每条 `requires[]` 限定、报告输入、公式、假设与重算结果都必须出现在默认可见阅读路径上（`REQUIRES_NOT_VISIBLE`、`CALCULATION_NOT_VISIBLE`、`PRIMARY_MEDIA_NOT_VISIBLE`）；`primary_evidence` 原图必须渲染可见。隐藏即不可见：行内 `display:none`、`visibility:hidden`、`opacity:0`、`font-size:0`、零尺寸盒子、仅供读屏的类名，以及启用脚本时被 `<noscript>` 包裹的内容，都按不可见处理。被禁用的通用键值表规则属于编辑规则，只扫描 GenUI 面，因此由不可变原文或其平行译文印出的表格始终豁免。没有记录的旧 `v3` 与 `margin` 包继续按原样读取、校验与导出。

### 编辑设计层：设计简报、章级主题与离线评审单

旗舰章先设计、再写作。`.deepread/design-brief.json`（`schemaVersion: 1`）记录七项编辑决策，由纯 Go 确定性校验（退出码 `3`，并给出精确字段路径）：

| 字段 | 决策 | 拒绝码 |
| --- | --- | --- |
| `readerQuestions` | 本章要回答的问题 | `DESIGN_BRIEF_INCOMPLETE` |
| `genre` | `investigative_dossier` · `policy_analysis` · `science_explainer` · `profile_obituary` · `field_report` · `data_brief` | `DESIGN_BRIEF_INCOMPLETE` |
| `spine` | 叙事论证形状（字符串或 summary/beats）+ 指纹 | `DESIGN_BRIEF_INCOMPLETE` |
| `signature` | `kind` + **真实 `boundClaimIds`**（必须有；旗舰章没有 `.deepread/review-record.json` 时不得声明） | `SIGNATURE_UNBOUND_CLAIM` |
| `rhythm` | 章节节奏 / 段落媒介计划 | `DESIGN_BRIEF_INCOMPLETE` |
| `artDirection` | 有界章级令牌：`paper` · `surface` · `ink` · `muted` · `accent` · `accentSoft` · `density` · `voice` · `headerStyle` | `THEME_CONTRAST_TOO_LOW`、`INVALID_THEME_TOKEN` |
| `avoid` | 本篇明确拒绝的反模式 | `DESIGN_BRIEF_INCOMPLETE` |

对比度由纯 Go 计算：`ink` 对 `paper`/`surface`、`muted` 对 `paper` 均需 **≥ 4.5:1**；`accent` 对 `paper`/`surface` 需 **≥ 3.0:1**。通过校验的令牌以 CSS 自定义属性注入，并**严格限定在该章容器**（`#c01`、`#c02`……）内，因此不同体裁可以各有声音，而书的固定框架——导航、目录、正文字号底线、阅读控件——始终不变。

画布目录按**读者认知任务**（机制、对比、时间线、计算、有界推演、声音、溯源、原图）与**六种体裁的设计决策对照**组织；不再包含固定幕数，也不再提供可复制的「胶囊 ListItem + Quote」配方。同一种多媒介模块配方重复三次会被 `MONOTONE_VIEW` 拒绝（登记用例 `CX-27-02`）。

```bash
deepread design-context --book books/example --json      # 层级、体裁、叙事脊、主题、骨架与 collisions[]
deepread export --review-sheet books/example -o review-sheet.html
deepread export --book books/example --review-sheet -o review-sheet.html
```

`design-context` 在两个旗舰章共用同一叙事脊或模块骨架指纹时报告 `SKELETON_COLLISION`，并给出明确的复核提示。**评审单**是单文件离线 HTML，零外部 URL、无需浏览器：整书缩略图网格（标题、体裁、叙事脊、主题色板、签名图预览、撞形徽标）＋每章首屏与签名图的 **390px 与 1440px** 并排取景预览。

`.deepread/review-record.json` 最多记录 **三轮**仅呈现层的 `visualReviews[]`（`round`、`verdict`、`presentationDigest`）；第四轮会被拒绝（`VISUAL_REVIEW_ROUNDS_EXCEEDED`）。修改主题或 `artDirection` 只移动**呈现摘要**——已审阅的事实（`semanticDigest`）保持逐字节不变——但正式交付仍需重新批准呈现（`STALE_PRESENTATION_REVIEW`）。

### 版式原语容器、可选轻量外框与本期地图

已审阅章节不再是一列同款卡片。`.deepread/review-record.json` 接受 `layout[]`，用五种**版式原语容器**组织区块，且只能引用已存在的 claim id：

| 容器 | 读者体验 | 结构规则 |
| --- | --- | --- |
| `opener` | 开篇标题、导语、由 claim 绑定的衬线引言，可选首字下沉 | 需 `standfirst` 或 `pullQuote` |
| `spread` | 整幅跨栏图版，承载签名图或大幅版面 | 至少一个 claim |
| `margin` | 正文主栏 ＋ 旁注轨道（带年份的 claim 自动成为年表） | `claimIds` ＋ 非空 `aside` |
| `split` | 宽屏双栏对照；360/390px 自动降级为顺序单栏 | 恰好 2 个非空 `panes` |
| `steps` | 粘性视觉舞台 ＋ 递进步骤阶梯；`--no-js` 下整段顺序可读 | `stage` ＋ 至少 2 个 `steps` |

版式**只影响呈现**：它进入呈现摘要，因此重排页面不会让事实审阅失效，而视觉评审仍记录它批准过的具体排布。非法容器以稳定的 `LAYOUT_*` 代码拒绝（未知 claim、重复放置、结构缺失）。每个容器单元编译为独立模块且只使用**上游既有原语**，因此 sidecar 仍是 100% 合法的 `Mark Go Go` v3 回退（`version: 3`、`openui-lang/1.0`、`markgogo.dev:genui/v3`、单一 `createSurface`）；版式画布只豁免「单列卡片堆」单调性规则。

**可选轻量模块外框（D6）**：`chrome` 取 `card`（默认，旧包行为不变）、`minimal` 或 `frameless`。轻量模式去掉多余的卡片页头/页脚：来源锚点仍贴在区块上，以紧凑的 `§1` / `⋯` 控件呈现（44px 触控目标、可键盘访问），反馈短码收进折叠项——来源从不被隐藏，只是被弱化。

**本期地图**：多章交付的开头是按栏目分组的整书入口。旗舰章显示自身强调色、确定性的内联 SVG 签名缩略图（零外部 URL）与首要读者问题；标准/仅原文章为紧凑条目。入口链接与目录同源（`data-chapter-link`），因此章节步进、深链、刷新、浏览器前进后退与 `--no-js` 导航仍然只有一套 `#21` 契约。

以上全部在真实 Chrome 中按 360/390/768/1440px × 中文/EN/双语 × 开启/关闭脚本验证，零 defect；反例 `CX-36-01`/`CX-36-02` 锁定轻量外框与本期地图形态。

## 开发与验证

```bash
make check        # CGO_ENABLED=0 vet、单元测试、竞态检测与暂存分发检查
make cross-build  # 构建 darwin/arm64、linux/amd64、linux/arm64、windows/amd64 静态二进制
```

反例登记册（#21–#36）随 `go test ./...` 执行，基于纯原创合成夹具（`internal/testkit/`、`internal/export/counterexamples_test.go`）输出 `已确认 / 已复现 / 已通过` 报告。真实浏览器只是可选的开发/CI 工具，永不成为运行时依赖：

```bash
go test -run TestCounterexampleRegistry -v ./internal/export/       # 已确认 / 已复现 / 已通过
go run ./internal/testkit/synthbook -o /tmp/deepread-synth           # 生成离线合成导出
python3 scripts/verify_browser.py --html /tmp/deepread-synth/export/translated.html
python3 scripts/verify_browser.py --self-check --require-browser    # 仅跑正/负对照
```

`make browser` 会对合成书跑完整的宽度 × 语言 × 脚本矩阵；它是可选任务，从不属于 `make check`。

该脚本仅用 Python 标准库，通过 Chrome DevTools Protocol 驱动本机 Headless Chrome，在 360/390/768/1440px × 中文/EN/双语 × `--no-js` 下测量：溢出与裁切；把每个 SVG 标签放进同一屏幕坐标系检出裁切与真实重叠；逐一检查可见文本节点是否小于 12px；按 alpha 与祖先 `opacity` 合成后计算 WCAG AA 对比度；触控目标（含独立的列表链接）；重复 DOM ID；只通过当前可见章节自己的控件逐步切换章节；以冷启动 `#cXX` 深链 + 刷新 + 浏览器前进/后退验证定位；对每个键盘焦点停靠点比较聚焦前/后的样式；用 `print` 媒体仿真检查指标图；并把任何非 `file:`／`data:` 请求判为失败。语言只在真实可见控件上切换，文档没有提供的模式记为「未测量」而不是「通过」；`--no-js` 下直接测量未经改写的静态 DOM。`--signals` 还会在同一 Chrome 中验证声明式交互契约（唯一可执行脚本加惰性载荷、带「跳转到原文」与「回到标记」的证据抽屉、步骤阶梯、口径/探测切换、确定性排序、声音筛选，以及切换语言后状态保留）。`--self-check` 还会跑一个已知良好的三章对照（必须以 `--strict` 通过且 0 findings）与一个已知不良对照（所有植入缺陷都必须被报出）。未安装 Chrome 时明确提示跳过并以 `0` 退出，带 `--require-browser` 时以 `2` 退出。

维护者工程红线见 [AGENTS.md](AGENTS.md)，完整宿主 Agent 协议与退出码（`0`–`5`）见 [SKILL.md](SKILL.md)，双面 GenUI 与翻译层决策见 [ADR 0007](docs/adr/0007-dual-face-genui-and-translation-layer.zh-CN.md)，审读记录、编辑设计层与确定性编译器架构见 [ADR 0008](docs/adr/0008-reviewed-reading-and-editorial-studio.zh-CN.md)，上游 `Mark Go Go`（`f203c83`）归属说明见 [UPSTREAM.md](UPSTREAM.md)。
