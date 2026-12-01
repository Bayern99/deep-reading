# DeepRead (`deepread`)

[中文说明](README.zh-CN.md) · [Host Agent Manual (`SKILL.md`)](SKILL.md) · [ADR 0006](docs/adr/0006-headless-go-deepread-engine.md) · [ADR 0007](docs/adr/0007-dual-face-genui-and-translation-layer.md) · [ADR 0008](docs/adr/0008-reviewed-reading-and-editorial-studio.md)

A headless, single-binary Go deep-reading engine and agent skill for Markdown and EPUB long-form texts. Designed to be installed and operated directly by AI agents (cloud computers, Muse, group bots, Claude Code, Codex, Pi, Antigravity) to deliver **one** offline HTML reader: a **full-information structured reading canvas** (`dual` default — zero dense walls of prose while preserving ~95%+ of facts, actors, quotes, original charts, causal SVGs, interactive sliders/toggles, tables, and timelines) paired with the immutable verbatim prose + parallel translation layer (`中文 / EN / 双语`), plus optional `--face inline` (paragraph-interleaved prose) and `--face hybrid` (masthead hero + paragraph-interleaved prose), with one-way `Mark Go Go` v3 compatibility.

> Built as a clean-slate pure-Go rewrite (`v0.2.0`), replacing an earlier retired Python prototype; `v0.3.0` adds the translation layer, the canvas profile, and multi-chapter book export; [`v0.4.0-rc.1`](docs/releases/v0.4.0-rc.1.md) is the first release candidate for reviewed reading, the editorial studio, the formal delivery gate, `deepread verify`, and run provenance. GitHub `latest` stays on the last stable tag until `v0.4.0`.

---

## For Humans: Send This Prompt to Your Agent

You do not need to install this manually. Copy and send the prompt below to your cloud-computer agent or coding agent:

```text
Please install and configure `deepread` from https://github.com/Bayern99/deep-reading on this machine.
Read the repository README and follow the "For Agents: Self-Install & Verification Runbook" section step by step:
1. Download the right `deepread` static binary for this OS/arch from the latest GitHub Release (verify SHA-256) and put it on PATH.
2. Install `SKILL.md` into your active skills directory so you can use `deepread` in future sessions.
3. Run the smoke test in a temporary directory and clean it up.
4. Report back the binary path, skill path, and smoke-test result. Do not ask me to run commands manually unless network access is blocked.
```

---

## For Agents: Self-Install & Verification Runbook

Read this section carefully and execute it end to end. Do not guess flags or skip verification.

### Done Criteria

Setup is complete only when all three hold:
1. `deepread` is executable on `PATH` (e.g. `~/.local/bin/deepread`) and `deepread catalog` exits `0`.
2. `SKILL.md` is installed verbatim in the host agent's skill directory.
3. The temporary-directory smoke test below exits `0`, produces a non-empty HTML file, and cleans up after itself.

### Step 1: Detect Platform

Map `uname -s` and `uname -m` to the exact release binary name:

| OS (`uname -s`) | Arch (`uname -m`) | Release asset |
|---|---|---|
| `Linux` | `x86_64` / `amd64` | `deepread-linux-amd64` |
| `Linux` | `aarch64` / `arm64` | `deepread-linux-arm64` |
| `Darwin` | `arm64` | `deepread-darwin-arm64` |
| Windows | `amd64` | `deepread-windows-amd64.exe` |

Check if already installed before downloading:

```bash
command -v deepread && deepread catalog >/dev/null 2>&1 && echo "ALREADY_INSTALLED"
```

### Step 2: Install Binary and `SKILL.md`

Pick the **first** available path below.

#### Path A — Direct Download from Public GitHub Release (Preferred, No Go or `gh` Auth Required)

Download the latest **stable** release binary, `SKILL.md`, and `SHA256SUMS.txt` directly via `curl` (or `gh release download` if preferred). For the current Release Candidate, replace `releases/latest/download` with `releases/download/v0.4.0-rc.1` and see [the RC notes](docs/releases/v0.4.0-rc.1.md):

```bash
ASSET="deepread-linux-amd64" # Replace using the platform table above
BASE="https://github.com/Bayern99/deep-reading/releases/latest/download"
TMP_DL="$(mktemp -d)"

curl -fsSL "$BASE/$ASSET" -o "$TMP_DL/$ASSET"
curl -fsSL "$BASE/SKILL.md" -o "$TMP_DL/SKILL.md"
curl -fsSL "$BASE/SHA256SUMS.txt" -o "$TMP_DL/SHA256SUMS.txt"

# Verify checksum (Linux: sha256sum, macOS: shasum -a 256)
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

Persist `$HOME/.local/bin` on `PATH` in the shell profile (e.g. `~/.bashrc` or `~/.zshrc`) if it is not already present.

#### Path B — Build from Source (Fallback when Go Is Installed)

If `curl` to GitHub Releases is unavailable and the repository is cloned locally with `go` installed:

```bash
mkdir -p "$HOME/.local/bin"
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o "$HOME/.local/bin/deepread" ./cmd/deepread
export PATH="$HOME/.local/bin:$PATH"
```

#### If Neither Path Works

Stop immediately and tell the user which prerequisite is missing:
- Either enable outbound access to `github.com` (or download from `https://github.com/Bayern99/deep-reading/releases/latest`), **or**
- Send the release binary (`$ASSET`) and `SKILL.md` directly.

### Step 3: Register `SKILL.md`

Place `SKILL.md` verbatim into your host's skill directory (check which skill directory your runtime actually scans; do not overwrite unrelated skills):

- Claude Code: `~/.claude/skills/deepread/SKILL.md`
- Codex: `~/.codex/skills/deepread/SKILL.md`
- Cross-agent / generic hosts (Muse, Pi, OpenClaw, Antigravity, etc.): check your host's configured skills directory (often `~/.agents/skills/deepread/SKILL.md` or `<workspace>/skills/deepread/SKILL.md`).

Never summarize or truncate `SKILL.md`—keep the full file intact. Remove `$TMP_DL` once copied.

### Step 4: Mandatory Smoke Test

Run this exact self-contained check before reporting completion:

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

### Step 5: Report Back to the User

Reply concisely with:
1. Binary path (`which deepread`) and verified asset name.
2. Installed `SKILL.md` path.
3. Smoke-test result (`SMOKE_TEST_OK`).
4. One line letting the user know they can now send any `.md` article or `.epub` book to start deep reading.

---

## Operating Contract (Summary)

Read [SKILL.md](SKILL.md) in full before running your first real deep-reading task. Core invariants:

- **Step 0 reading contract**: decide `targetLang`, `mode`, `scope`, and delivery (**one** unified offline HTML) before writing anything. If the user already named a language, adopt it immediately and do not ask again. For more than 5 content chapters without an explicit chapter/topic/all scope, present the ingested section groups and proposed tiers, then wait for user confirmation before editing.
- **One document per bundle directory**: Every article or EPUB chapter owns its own directory (`<doc>.md`, `assets/`, `.deepread/`). Never mix two documents in one directory.
- **Prose-by-Reference**: Original prose paragraphs are never rewritten, and translations never overwrite them; GenUI scaffolds live in `.<doc>.genui.json` (full 50-component canvas by default, `--profile margin` for the legacy 10 primitives) and translations live in `.deepread/translations/<lang>.json`.
- **Parallel translation layer**: `deepread blocks` lists the live units, `deepread translate` stores `{id, sourceHash, text}` batches from JSON, `{"entries":[…]}` or JSONL, and `inspect` reports `coveragePct`/`staleBlocks`. Export refuses translated/bilingual output until coverage is 100% with zero stale blocks.
- **Two-phase EPUB, one unified HTML**: `deepread ingest book.epub -o <dir>` extracts `index.md`, `book.json` (section hierarchy, stable IDs, post-clean counts, roles, and source-image occurrences), and isolated chapter bundles under `chapters/<NN>-<slug>/chapter.md`. Confirm `.deepread/reading-plan.json` with `deepread plan`; deliver with `deepread export --book <dir> --chapters <spec> -o <one>.html`.
- **Dual-face offline reader**: `深读 ↔ 原文` switching, `查看原文 ↗` paragraph anchors from `--cite`, reactive islands pre-rendered by Go, and a single constant runtime script pinned by a SHA-256 CSP hash (`--no-js` for a static page). Images inline under hard byte budgets (512 KiB/image, 1.5 MiB page) or ship beside the HTML with `--external-assets`.
- **Formal gate, no silent fallback**: `export` defaults to the strict editorial delivery gate, stages the rendered bytes, re-verifies the staged document (duplicate dom ids, empty reading faces, dangling jumps and unbound claims, invisible citations, leaked synthetic headings, residual downloader watermarks, banned generic tables, broken raster assets, stale flagship reviews), and only then publishes atomically. A failure leaves any previous delivery untouched and exits `3`. `--compat-upstream` is the only way to relax the scope, and it is recorded in run provenance.
- **Run provenance**: every formal export writes `<out>.run-provenance.json` and an invisible `<meta name="deepread-provenance">` head summary. `deepread verify <out.html>` re-runs the same gate against a published file, so a delivery can be re-audited offline.
- **Short-code feedback loop**: Every module shows `<bundleId>·<statement>@r<rev>` so readers can reply in chat and trigger idempotent `note add` + compacted CAS `patch`.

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
deepread export    <doc.md> -o <out.html> [--compat-upstream]  # or: <doc1.md> <doc2.md> … / --book <dir> --chapters <spec>
deepread export    --review-sheet <book-dir> -o <review-sheet.html>  # or --book <dir> --review-sheet
deepread verify    <out.html> [--json] [--book <book-dir>|--doc <doc.md>]... [--provenance <path>]
deepread review    status|validate|compile <doc.md> [--lang <bcp47>] [--require-approved] [--no-citations]
deepread review    revise <doc.md> --patch-file <file|-> [--dry-run] [--msg-id <id>] [--note <noteId>] [--expected-sha256 <hash>]
# Large books require a confirmed plan unless --chapters, --all-chapters, or --scope is explicit.
```

### Formal delivery gate, run provenance, and `deepread verify`

`export` is a release gate, not a renderer. It defaults to the strict editorial scope, stages the
rendered bytes and their run provenance in the destination directory, re-runs every final-output check
against that staged document, and only then publishes both files as one atomic pair. When any check or
rename fails the staging files are removed, a pre-existing `<out>.html` + `<out>.run-provenance.json`
pair stays byte-for-byte untouched, and the command exits `3` with the offending chapter / module /
block / id in `error.issues`. The default scope has no silent fallback: `--compat-upstream` is an explicit opt-out
for unmodified upstream `Mark Go Go` bundles, and it records the narrower verified scope.

Published deliveries are self-describing. The reader UI shows nothing, while `<head>` carries an
invisible `<meta name="deepread-provenance">` summary and the file beside it records the rest:

| Artifact | Naming | Contents |
| --- | --- | --- |
| HTML delivery | `/path/out.html` | one offline reader; no timestamp, no self-referential hash |
| Run provenance | `/path/out.run-provenance.json` | `schemaVersion`, `binaryVersion`/`binaryCommit`, `skillSha256`, `inputFingerprint`, `cleanRulesVersion`, `readingPlanSummary`, `chapters[]` (slug/stableId/prefix/docId/bundleId/role/tier/revision/contentHash/reviewStatus), `exportOptions`, `validationScope`, `compatMode`, `generatedAt` (RFC3339 UTC), and `htmlSha256` |

The naming rule is deterministic: strip a trailing `.html`/`.htm` and append `.run-provenance.json`.
Two exports of the same fixed input produce byte-identical HTML; only `generatedAt` differs in the
external JSON.

```bash
deepread verify out.html                       # auto-discovers out.run-provenance.json
deepread verify out.html --book books/example  # also re-checks clean rules and every per-chapter review record
deepread verify out.html --doc bundles/essay/essay.md   # also re-checks the input fingerprint
deepread verify multi.html --doc a.md --doc b.md        # multi-document delivery, in export order
deepread verify out.html --json                # machine-readable report
```

`verify` exits `0` with a report (`ok`, `checks`, `compatMode`, `chapterCount`, `provenance`) or
`3` with structured per-issue diagnostics. A delivery exported before run provenance existed still
verifies standalone from the document's own `data-tier` / `data-lang-mode` attributes.

`--doc` is repeatable and each document is bound to the chapter it was exported as (`c01`, `c02`, …)
from run provenance, `book.json`, or the rendered chapter attributes — never a hardcoded `c01`. The
reported `checks` list is exactly the `validationScope.checks` the delivery recorded, so
`--book` verification also names `clean-rules-version`. Both the HTML and its `.run-provenance.json`
publish as one atomic pair: if either rename fails, the pre-existing pair is restored byte-for-byte.

### Reviewed Reading Record: one claim SSOT per chapter

A chapter may carry `.deepread/review-record.json` (`schemaVersion: 1`) beside the untouched original
and the parallel translation. It is the editable source for both the `Mark Go Go v3` sidecar and the
rich reader, so a corrected figure or a reworded caveat updates every face from one place.

| Section | What it pins |
| --- | --- |
| `evidence[]` | block id + `sourceHash`, optional byte range / excerpt digest / occurrence, or an original image asset digest |
| `claims[]` | kind (`reported` · `quote` · `attributed` · `inferred` · `computed`), evidence ids, `meaning` (subject, event, period, event/published/target year, unit, geography, definition, denominator, baseline, precision, value), and `requires[]` |
| `path[]` | the ordered default reading flow (`claim` · `relation` · `comparison` · `timeline` · `calculation` · `media` · `group`) |
| `relations[]` | `qualification` · `causal` · `temporal` · `comparison`; a shared axis across mismatched geography, period, unit, or definition is rejected |
| `calculations[]` | whitelisted exact `math/big.Rat` operators (`add` · `sub` · `mul` · `div` · `pct_point_add` · `pct_point_sub` · `relative_remaining_reduction` · `ratio` · `pct_change`) with inputs, unit, assumption, precision, and rounding |
| `media[]` | every original chapter image: role, disposition, target, reason |
| `expressions[]` | per-id multilingual wording with `{{claim:id}}`, `{{calc:id}}`, and `{{value:claim-id}}` slots resolved from Go-computed values; a declared target language must exist on every expression, and `meaning.value.unitLabels` localizes the unit per language |
| `graphics[]` | the editorial figures of the chapter: `plot` (declarative marks, scales, facets/small multiples, reference rules, callouts, and explicit `unreported` dashed regions), `diagram` (nodes, edges, and groups only — zero host coordinates), `annotated_image` (numbered claim-bound hotspots on the original raster figure), `metric_tables` (faithful multi-column tables with a localized comparison layer), and `art` (a sanitized, scoped custom SVG fragment whose factual text is claim-bound) |
| `signals[]` | the chapter's declarative interactions: `highlight` · `select` · `step` · `predict` · `sort`/`filter` · `toggle-voice` · `scenario`/`probe`; each references live claim ids only and compiles into `data-*` attributes plus one inert JSON payload |
| `reviews[]` | reviewer, verdict, and the semantic / presentation digests the verdict depends on |

```bash
deepread review status   <doc.md>
deepread review validate <doc.md> [--require-approved]
deepread review compile  <doc.md> --lang <bcp47> [--no-citations] [--require-approved] [--model <m>] [--request <r>]
deepread review revise   <doc.md> --patch-file <file|-> [--lang <bcp47>] [--msg-id <id>]
                         [--note <noteId>]... [--expected-sha256 <hash>] [--dry-run] [--force]
                         [--approve --reviewer <name>]
```

`review compile` validates the record against the live chapter, recomputes every derived value, and
publishes the v3 sidecar (with `.genui.prev.json`, `.deepread/history/rN/`, and the record's mirror
hash) plus `.deepread/citations.json` from that single record as **one atomic generation**. Rejections keep stable codes and exit `3`: `EVIDENCE_SOURCE_MISMATCH`,
`TEMPORAL_EVIDENCE_CONFLICT`, `COMPUTED_MARKED_REPORTED`, `CALC_MISSING_BASELINE`,
`CALC_ASSUMPTION_UNIT_CONFLICT`, `CALC_CYCLE`, `CALC_DIVIDE_BY_ZERO`, `CALC_OUTPUT_MISMATCH`,
`INCOMPARABLE_AXIS`, `UNACCOUNTED_MEDIA`, `MEDIA_PRIMARY_NOT_ON_PATH`, `REQUIRES_NOT_ON_PATH`,
`EXPRESSION_MISSING`, `EXPRESSION_LANG_MISSING`, `EXPRESSION_VALUE_MISMATCH`, `STALE_REVIEW_RECORD`,
`STALE_PRESENTATION_REVIEW`. Wording-only drift stays a distinct `stale_presentation` status in
`review status`, but it blocks a formal delivery exactly like `stale_semantic` until the record is
re-approved: a hand-edited figure must never ship as if the reviewer had seen it.

### Declarative graphics: Plot, Diagram, AnnotatedImage, metric tables

`graphics[]` is the editorial design layer. The host declares data and composition; Go decides every
coordinate, label position, and type size with a conservative full-width CJK plus proportional Latin
glyph table, so nothing is measured in a browser at delivery time and no coordinate is ever
hand-typed for a routine diagram.

- **Meaning first.** Units, periods, geographies, definitions, denominators, and baselines come from
  the bound claim's `meaning`. Series with different meanings never share an axis
  (`INCOMPARABLE_AXIS`, the `c13`/`c80` rule): use faceted small multiples, which must each state
  their own geography/period/definition header (`FACET_HEADER_INCOMPLETE`), separated figures, or a
  table. Money natures (pledge, valuation, five-year spend) are typed as well.
- **No invented facts.** A series, rule, annotation, or hotspot with no `claimId` is rejected
  (`UNBOUND_PLOT_FACT`). Uniform-value bars and two-bar filler charts are rejected
  (`MEANINGLESS_PLOT`), and a source gap stays a gap: an `unreported` region renders as a dashed
  `原文未报告` / `Unreported in source` band and a line series is never interpolated across it
  (`PLOT_UNREPORTED_INTERPOLATED`).
- **Measured geometry.** Every compiled figure is re-checked at 360px and 390px before export:
  `SVG_TEXT_OVERFLOW`, `SVG_TEXT_OVERLAP`, `SVG_FONT_TOO_SMALL` (below 12px effective type),
  `SVG_LOW_CONTRAST` (WCAG AA), and `SVG_TOUCH_TARGET_TOO_SMALL` (below 44px). A figure declares its
  narrow-screen strategy (`reflow`, `vertical`, `scroll_with_overview`, `summary_expand`), so a
  600px-wide responsive figure cannot ship 7px type.
- **Diagrams are laid out here.** Deterministic layered layout (cycle detection, topological layers,
  barycenter crossing reduction, measured node and edge labels, a dedicated feedback lane that keeps
  every cycle edge) — the EPL-2.0 `elk-go` port is deliberately not vendored. A `flow` graph with
  declared quantities must conserve them (`FLOW_NOT_CONSERVED`).
- **Two outputs, one record.** The rich HTML renders the measured figure plus its faithful metric
  table, the localized callout legend, and the mandatory qualifications beside it; the v3 sidecar
  compiles to a 100% catalog-compatible fallback (a multi-column table or the original image), so
  `Mark Go Go` compatibility is unchanged and a `--compat-upstream` export keeps the pure v3 face.
- **`deepread verify` re-measures every delivered `<svg>` figure** from the HTML itself
  (`figure-geometry`), re-validates every scoped Art stylesheet and hit plate against the same
  allowlists (`declarative-signal-integrity`), and refuses any delivered subresource that would load a
  remote origin (`offline-resource-integrity`), so a tampered or hand-edited page fails publication with
  the same codes.

### Declarative interactions, per-view islands, and the scoped Art primitive

`signals[]` turn a reviewed chapter's claim-bound marks into reading interactions without a single line
of agent-authored JavaScript. Go compiles each signal into `data-*` attributes plus one inert
`<script type="application/json">` payload; the one constant runtime (still pinned by its exact SHA-256
`script-src` CSP hash) reads them. With `--no-js` no `<script>` element is emitted at all and every
frame stays in the reading order.

- `highlight` — one shared key cross-highlights the same measurement across views (a figure mark, a
  tier plate, a step frame) on hover, focus, or click; `Escape` or a second click clears it.
- `select` — any claim-bound graphic mark opens an anchored evidence drawer with the exact localized
  evidence excerpt (translated block, original wording, or both), a real `Jump to source` link to the
  paragraph visible in the current language, and `Return to mark`, which restores focus to the mark that
  opened it.
- `step` — a `steps` container advances through `IntersectionObserver` while scrolling or through
  keyboard prev/next controls; `aria-current="step"` marks the active rung and every frame stays
  readable without scripting.
- `predict` — guess, then reveal. A predict signal is refused at compile time (`PREDICT_MISSING_ANSWER`,
  exit `3`) unless the bound source records the answer; with scripting off the answer sits behind a
  native `<details>` disclosure.
- `sort` / `filter` — deterministic client-side sorting and filtering, enabled **only** on a table
  declared `sortable: true` whose rows share one unit, period, geography level, and definition.
  Anything else is `INCOMPARABLE_SORT_FORBIDDEN` (exit `3`).
- `toggle-voice` — filter the chapter's editorial voices or direct quotations; the state lives in a data
  attribute, so it survives a language switch, and every voice stays visible without scripting.
- `scenario` / `probe` — switch between exact reported assumptions (`47% + 2 pp = 49%` vs relative
  `48.06%`) and step across discrete reported points. A point the source never reports renders
  `原文未报告` / `Unreported in source`; a probe or scenario that would interpolate is
  `PROBE_NOT_REPORTED` / `SIGNAL_SCENARIO_INTERPOLATES`.

Reactive `Source` islands are split per view: dimensions are grouped by the child regions and actions
they actually affect, so two independent reactive views inside the same `Source` never multiply each
other past the 64-combination cap. A single view that still exceeds the cap degrades to a static,
completely readable render with a `REACTIVE_STATE_EXPLOSION` warning.

`art` is the one custom graphic primitive, and it is gated hard. A host authors an inert SVG fragment
plus CSS rules that Go scopes to the figure container, a decorative alignment grid computed in Go, and
Go-measured `<text>` placement through the same geometry checker as every other figure. Anything else is
rejected at compile time: `url(...)` beyond a same-document fragment, `@import`,
`<image>`/`xlink:href`/`<use>`, `<script>`, `<style>`, `<foreignObject>`, `on*` handlers, `style=""`,
`javascript:`, `expression()`, and any `scale()`/`matrix()` transform (`ART_UNSAFE_SVG`,
`ART_UNSAFE_CSS`), plus any factual run with a number and no live claim binding (`ART_UNBOUND_FACT`) or
overflowing / sub-12px type (`SVG_TEXT_OVERFLOW`, `SVG_FONT_TOO_SMALL`).

Scoped CSS is a strict allowlist, not a blocklist. A rule may only set the SVG presentation properties
(`fill`, `stroke`, `opacity`, `font-weight`, `letter-spacing`, `text-anchor`, `rx`/`ry`, …) with a hex
color, a keyword, a plain number, or a documented `var(--token)`; `font-size`, `display`, `visibility`,
`position`, `content`, `transform`, and every function other than a numeric `rgb()`/`hsl()` are
refused. A selector is exactly `#<fig-id>` plus descendant spaces, allowlisted SVG tags, `.class`,
`[data-…]`, and `:hover`/`:focus`/`:focus-visible`/`:active` — so scoped CSS cannot escape the figure
and hide the book. A factual number is recognised in any script (ASCII, `４２％`, `五十`, `四成`) and in
`<desc>`/`aria-label` too, authored ids are namespaced with the figure id, and the delivered stylesheet
plus hit-plate nesting are re-validated by `deepread verify` (`ART_UNSAFE_CSS`, `ART_UNSAFE_SVG`). `Art` compiles into a valid v3 fallback (a faithful table of
its bound facts), and `--disable-art` keeps that v3 fallback instead of the custom figure, so an operator
can drop the primitive cleanly if blind evaluation finds it adds no review gain over `Plot`/`Diagram`.

A delivery is one offline file, so no media, frame, stylesheet, or `<use>` may load a remote origin: a
remote image reference is neutralized to its alt text and `deepread verify` reports
`EXTERNAL_RESOURCE_FORBIDDEN` for any delivered subresource that would leave the file (prose hyperlinks
keep their external `href`).

`EXPRESSION_LANG_MISSING` is what stops a silent language fallback: when `zh-CN` is declared (or is
the requested formal target), every expression — claim, caveat, calculation, assumption, relation,
title, and media caption — must carry that language. `EXPRESSION_VALUE_MISMATCH` is what stops a
numeric edit: wording that prints a figure for a quantified claim without a `{{value:}}`/`{{calc:}}`
slot must agree with the reviewed value.

#### Partial revision and the dependency impact preview

`review revise` applies a structured JSON patch to the record by id — a claim (`meaning`, `evidence`,
`requires`, `kind`, `value`, …), an expression per language, or evidence / relation / calculation /
media / path entries — instead of retyping a fact across headings, charts, timelines, and languages:

```bash
deepread review revise bundles/essay/essay.md --dry-run --patch-file - <<'JSON'
{"claims":[{"id":"c-target","evidence":["e-published"],"meaning":{"targetYear":"2026"}}],
 "expressions":[{"id":"claim:c-target","langs":{
   "zh-CN":{"text":"该计划的目标年份是 2026 年。"},
   "en":{"text":"The plan's target year is 2026."}}}]}
JSON
```

`--dry-run` makes **zero** disk writes and reports the full transitive dependency impact from the
record's own graph — `evidence -> claims -> calculations -> calculations -> result claims ->
relations -> path/figure/expression slots -> citations -> requires[]`, including `claim:`/`evidence:`
calculation inputs and `{{calc:}}`/`{{claim:}}`/`{{value:}}` slot references:
`invalidationKind` (`semantic` vs `presentation`), `affectedClaims`, `affectedCalculations`,
`affectedRelations`, `affectedPathItems`, `affectedMedia`, `affectedExpressions` (per language, and
only the languages a wording-only patch actually touched), `affectedCitations`,
`caveatsNeedingReReview` (the union of the pre- and post-revision `requires[]`, so a **removed**
caveat is listed too), and the `unaffectedClaims` / `preservedReviews` whose prior per-claim review
fingerprint is carried over without re-review.

A commit publishes the record (with generation metadata, the preserved review fingerprints, and an
idempotency ledger), the recompiled `Mark Go Go v3` sidecar and its `.genui.prev.json` undo copy (written
**before** the new sidecar lands), the `.deepread/history/rN/` snapshot, `.deepread/citations.json`, and
the attributed note ledger as one generation. Any failure — including a mid-publish write or rename
error — restores every file byte-for-byte, keeps its original permission bits, and removes the staging
debris. A publish also journals its intent (`.deepread/publish-intent.json` + a pending snapshot), so a
process killed mid-publish is rolled back automatically by the next `review compile`/`review revise`
before the CAS check runs, instead of surfacing a false `UPSTREAM_SIDECAR_CONFLICT`.

A revision **never approves itself**. Without an explicit `--approve --reviewer <name>` it commits the
record, sidecar, citations, and preserved unaffected fingerprints but leaves the changed claims
`stale_semantic` (or `stale_presentation`) — `review validate --require-approved` keeps exiting `3`
until a named reviewer signs it.

`--msg-id <id>` makes an exact repeat within the rolling 64-message idempotency window an idempotent
no-op (`"idempotentReplay": true`, no new history revision, no double note resolution). The canonical
payload includes the patch, the language, the sorted `--note` ids, and whether approval was requested,
so reusing the same id with a different payload exits `5` with `MSG_ID_CONFLICT`. The revision refuses to overwrite a sidecar that no longer
matches the generation recorded in the record: the recorded SHA-256 mirror hash (plus
`--expected-sha256`) is a CAS gate, the command exits `5` with `UPSTREAM_SIDECAR_CONFLICT` and a
statement-level diff centred on the first divergence, and `--force` is the explicit reconcile opt-out.

Compiling or revising a record preserves extension keys the binary does not model — at the top level of
`review-record.json` and inside each entry object — so a host agent's own metadata survives.

Formal `export` and `verify` re-run the record gate whenever the file exists: the v3 sidecar must be
the compiled fallback of the record, every `requires[]` caveat, reported input, formula, assumption,
and recomputed result must be visible on the default reading path (`REQUIRES_NOT_VISIBLE`,
`CALCULATION_NOT_VISIBLE`, `PRIMARY_MEDIA_NOT_VISIBLE`), and every `primary_evidence` image must render.
Hidden is hidden: inline `display:none` / `visibility:hidden` / `opacity:0` / `font-size:0` /
zero-size boxes, screen-reader-only classes, and a `<noscript>` wrapper in a JS-enabled delivery all
count as invisible. The banned generic key-value table rule is editorial and only scans the GenUI
surface, so a table printed by the immutable original or its translation is always exempt.
Bundles without a record — legacy `v3` and `margin` — keep reading, verifying, and exporting unchanged.

### Editorial design layer: briefs, chapter themes, and the offline review sheet

A flagship chapter is designed before it is composed. `.deepread/design-brief.json` (`schemaVersion: 1`)
records seven editorial decisions, validated deterministically in Go (exit `3`, exact field path):

| Field | Decision | Rejection |
| --- | --- | --- |
| `readerQuestions` | the questions this chapter answers | `DESIGN_BRIEF_INCOMPLETE` |
| `genre` | `investigative_dossier` · `policy_analysis` · `science_explainer` · `profile_obituary` · `field_report` · `data_brief` | `DESIGN_BRIEF_INCOMPLETE` |
| `spine` | the narrative argument shape (string or summary/beats) + fingerprint | `DESIGN_BRIEF_INCOMPLETE` |
| `signature` | `kind` + **live `boundClaimIds`** (mandatory; a flagship chapter without `.deepread/review-record.json` may not declare them) | `SIGNATURE_UNBOUND_CLAIM` |
| `rhythm` | section pacing / cadence plan | `DESIGN_BRIEF_INCOMPLETE` |
| `artDirection` | bounded chapter tokens: `paper` · `surface` · `ink` · `muted` · `accent` · `accentSoft` · `density` · `voice` · `headerStyle` | `THEME_CONTRAST_TOO_LOW`, `INVALID_THEME_TOKEN` |
| `avoid` | the anti-patterns this piece rejects | `DESIGN_BRIEF_INCOMPLETE` |

Contrast is measured in pure Go: **≥ 4.5:1** for `ink` on `paper`/`surface` and `muted` on `paper`,
**≥ 3.0:1** for `accent` on `paper`/`surface`. The validated tokens are injected as CSS custom
properties scoped strictly to that chapter's container (`#c01`, `#c02`, …), so each genre can have its
own voice while the book frame — navigation, TOC, typography legibility baseline, reader controls —
stays immutable.

The canvas catalog is organized by **reader cognitive task** (mechanism, comparison, chronology,
calculation, bounded scenario, voice, provenance, artwork) and **six genre design-decision contrasts**;
it contains no fixed act count and no copyable pill-`ListItem` + `Quote` recipe. Repeating one
multi-medium module recipe three times is rejected with `MONOTONE_VIEW` (registry `CX-27-02`).

```bash
deepread design-context --book books/example --json      # tiers, genres, spines, themes, skeletons, collisions[]
deepread export --review-sheet books/example -o review-sheet.html
deepread export --book books/example --review-sheet -o review-sheet.html
```

`design-context` reports a `SKELETON_COLLISION` (and an explicit review prompt) when two flagship
chapters share the same narrative spine or module skeleton fingerprint. The **review sheet** is one
single-file offline HTML with zero external URLs and no browser: a full-book thumbnail grid (title,
genre, spine, theme swatches, signature preview, collision badges) plus side-by-side **390px and
1440px** framed previews of each flagship chapter's opener and signature graphic.

`.deepread/review-record.json` accepts up to **three** presentation-only `visualReviews[]` rounds
(`round`, `verdict`, `presentationDigest`); a fourth is rejected (`VISUAL_REVIEW_ROUNDS_EXCEEDED`).
A theme or `artDirection` edit moves only the **presentation digest** — the reviewed facts
(`semanticDigest`) stay byte-identical, and a formal delivery still needs the presentation
re-approved (`STALE_PRESENTATION_REVIEW`).

### Studio layout containers, optional chrome, and the Issue Map

A reviewed chapter is no longer a column of identical cards. `.deepread/review-record.json` accepts a
`layout[]` array of five **Studio layout container primitives**, each bound to live claim ids only:

| Container | Reader experience | Rule |
| --- | --- | --- |
| `opener` | headline, standfirst/deck, evidence-bound serif pull-quote, optional drop cap | needs `standfirst` or `pullQuote` |
| `spread` | full-bleed editorial spread for a signature graphic or plate | at least one claim |
| `margin` | main prose column + marginalia rail (dated claims render as a chronology) | `claimIds` + non-empty `aside` |
| `split` | two-pane comparison on wide screens, stacked and sequential at 360/390px | exactly 2 non-empty `panes` |
| `steps` | sticky visual stage + progressive step ladder, fully sequential without scripting | `stage` + ≥ 2 `steps` |

The layout is **presentation only**: it enters the presentation digest, so rearranging a page never
invalidates a reviewed claim, while a visual review still records which arrangement it approved.
Invalid containers are rejected with stable `LAYOUT_*` codes (unknown claim, duplicate placement,
missing structure). Each container cell compiles to its own `Source`/`Col` module built from
**existing upstream primitives**, so the sidecar remains a 100% `Mark Go Go` v3 compiled fallback
(`version: 3`, `openui-lang/1.0`, `markgogo.dev:genui/v3`, one `createSurface`); layout canvases are
exempt from the single-column card-stack monotony rule only.

**Optional module chrome (D6).** `chrome` is `card` (default, unchanged for legacy bundles),
`minimal`, or `frameless`. Lightweight chrome drops the redundant card header/footer: the source
anchors stay attached to the block as compact `§1` / `⋯` controls (44px targets, keyboard reachable)
and the feedback shortcode moves behind a disclosure, so provenance is never hidden — only
de-emphasized.

**Issue Map (`本期地图`).** Every multi-chapter delivery opens with a section-grouped entrance. Flagship
chapters show their accent swatch, a deterministic inline-SVG signature thumbnail (no external URL),
and their primary `readerQuestions[0]`; standard and read-only chapters stay compact tier entries. The
entrance links are the same `data-chapter-link` controls the TOC uses, so chapter stepping, deep
links, reload, browser history, and `--no-js` navigation keep the single `#21` contract.

All of it is verified in real Chrome at 360/390/768/1440px × translated/original/bilingual ×
scripting on/off with zero findings; registry cases `CX-36-01`/`CX-36-02` pin the chrome and Issue
Map shapes.

## Development & Verification

```bash
make check        # CGO_ENABLED=0 vet, test, -race, and staged distribution check
make cross-build  # Static binaries for darwin/arm64, linux/amd64, linux/arm64, windows/amd64
```

The #21–#36 counterexample registry runs inside `go test ./...` and prints a `confirmed / reproduced / passing` report against original synthetic fixtures (`internal/testkit/`, `internal/export/counterexamples_test.go`). Real browsers are an optional developer/CI tool, never a runtime dependency:

```bash
go test -run TestCounterexampleRegistry -v ./internal/export/       # confirmed / reproduced / passing
go run ./internal/testkit/synthbook -o /tmp/deepread-synth           # offline synthetic exports
python3 scripts/verify_browser.py --html /tmp/deepread-synth/export/translated.html
python3 scripts/verify_browser.py --self-check --require-browser    # positive/negative controls only
```

`make browser` runs the whole width × language × scripting matrix against the synthetic book; it is optional and never part of `make check`.

The harness drives an installed Headless Chrome over the Chrome DevTools Protocol (Python standard library only) at 360/390/768/1440px × translated/original/bilingual × `--no-js`. It measures overflow and clipping, SVG label clipping and overlap in one common screen coordinate space, every visible text node below 12px, WCAG AA contrast with alpha and ancestor `opacity` compositing, touch targets (standalone list links included), duplicate DOM ids, chapter stepping through the visible chapter's own controls, cold-start `#cXX` deep links plus reload plus browser back/forward, focus styles before vs after each keyboard stop, indicator images under emulated `print` media, and any non-`file:`/`data:` request as a hard failure. Language modes switch only through the real visible controls, and a mode a document does not ship is reported as *not measured* rather than as a pass; with `--no-js` the static DOM is measured untouched. `--signals` additionally exercises the declarative interaction contract in the same Chrome (one executable script plus the inert payload, the evidence drawer with `Jump to source` and `Return to mark`, the step ladder, scenario/probe switching, deterministic sorting, the voice filter, and state survival across a language switch). `--self-check` also runs a known-good three-chapter control (must pass `--strict` with zero findings) and a known-bad control (all planted defects must be reported). Without Chrome it prints an explicit skip and exits `0`, or exits `2` with `--require-browser`.

See [AGENTS.md](AGENTS.md) for contributor invariants, [SKILL.md](SKILL.md) for the complete host-agent manual and exit codes (`0`–`5`), [ADR 0007](docs/adr/0007-dual-face-genui-and-translation-layer.md) for the dual-face/translation decisions, [ADR 0008](docs/adr/0008-reviewed-reading-and-editorial-studio.md) for the reviewed-reading, editorial-design, and deterministic-compiler architecture, and [UPSTREAM.md](UPSTREAM.md) for `Mark Go Go` (`f203c83`) attribution.
