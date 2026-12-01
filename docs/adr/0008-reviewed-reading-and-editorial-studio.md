# ADR 0008: Reviewed Reading, the Editorial Design Layer, and the Deterministic Compiler

- **Status:** Accepted (implementation sliced across #30–#39; #40 is the human evaluation gate)
- **Date:** 2026-12-01
- **Extends:** [ADR 0006](0006-headless-go-deepread-engine.md) headless Go capability layer and Prose-by-Reference; [ADR 0007](0007-dual-face-genui-and-translation-layer.md) dual-face runner, parallel translation layer, reactive islands, one constant CSP-pinned runtime, and multi-chapter book export.
- **Supersedes:** the implicit single-column `Source` card-stack topology, the one-global-theme policy, and the single fixed page recipe (the matching `SKILL.md`/catalog rewrite lands with #35; registry case `CX-27-01` tracks the gap). The 50-component canvas catalog, the byte-compatible `margin` profile, the translation layer, `--no-js` degradation, and one-way `Mark Go Go` v3 compatibility all stand.
- **Consolidates:** design review #27 (main proposal plus the round-2 GenUI expression review) and the confirmed audit findings in #21–#26, under parent PRD #28.

## Context

`deepread` v0.3.0 (`3c63e9d`) is a correct but limited reader. End-to-end audits of a real 93-chapter periodical exposed two structural ceilings that individual guardrail patches cannot raise:

1. **Fact and provenance ceiling (#21–#26).** The unit of editorial work is a canvas module, not an evidenced claim. Editors transcribe one fact separately into a heading, a narrative line, a chart label, a timeline node, and a `--cite` argument, so a correction has to find every copy. The delivered book misbound a year to the wrong event, published a precise derived value with no stated assumption, dropped the caveat that decided the article's conclusion, drew incomparable quantities on one axis, and left four indicator tables out of the reading path. Navigation, citation, language, and DOM identity were also inconsistent across chapters and language modes.
2. **Editorial design and expression ceiling (#27 round-2).** Even with correct facts the pipeline can only produce one page. `Source` cannot enter a layout container, every module receives identical chrome, one `#866e5d` theme covers the entire book, `Chart` is a fixed 600px template with six types, `Svg` requires hand-typed coordinates and default 14px labels, and interaction exists only as whole-module precomputed states. A sports feature, a semiconductor analysis, and an obituary therefore share the same skeleton.

Adding quotas, bumping SVG font sizes, or improving preview buttons raises the floor by one notch while keeping the same template and the same duplicated facts. The architecture, not the guardrails, has to change.

## Decision

### 1. Four layers, one direction

```text
Immutable Original / Parallel Translation            (unchanged, byte-for-byte)
  └─ Reviewed Reading Record        Claim SSOT        (.deepread/, claims + evidence + requires[])
       └─ Editorial Design Layer    Brief + Studio    (layout, plot, diagram, annotated image, art, signals)
            └─ Deterministic Go Compiler              (measure, layout, check geometry, compile)
                 ├─ Mark Go Go v3 sidecar             (compiled fallback, 100% v3 compatible)
                 └─ Rich single-file offline HTML     (constant SHA-256-CSP runtime + run provenance)
```

Each layer may only reference the layer above it. The Editorial Design Layer references claim ids and source blocks; it cannot introduce a fact. The compiler may not invent evidence, and a rendering or geometry check may never be used to justify a claim.

**Reviewed Reading Record (Claim SSOT).** One versioned record per chapter beside the untouched original and the complete translation. Each claim carries `id`, `kind` (reported fact, quotation, attributed judgement, editorial inference, calculation), `evidence[]` (`blockID`, `sourceHash`, optional byte range/excerpt digest, figure occurrence and asset digest), `meaning` (subject, event, period, unit, geography, definition, denominator, baseline, precision), and `requires[]` (critical qualifications). A record also stores ordered reading paths, named relations (qualification, causation, sequence, comparison) with ordered endpoints and the reader question they answer, the disposition of every source figure, per-claim language expressions, and the reviewer verdicts with the digests those verdicts depend on. Changing meaning invalidates the dependent reviews; changing layout only invalidates layout and visibility checks.

**Editorial Design Layer.** For every flagship chapter the host writes a Design Brief answering seven questions (`readerQuestions`, `genre`, `spine`, `signature`, `rhythm`, `artDirection`, `avoid`), then composes a Studio Expression out of declarative primitives: layout containers (`Spread`, `Margin`, `Split`, `Steps`, `Opener`), the `Plot` grammar, `Diagram`, `AnnotatedImage`, restricted `Art`, and interaction signals. The compiler validates that the signature graphic is bound to claims, that chapter tokens meet contrast, and that the skeleton does not duplicate another flagship chapter in the same delivery.

**Deterministic Go compiler.** Everything that can be decided without taste is decided in Go inside the `CGO_ENABLED=0` binary: glyph measurement, plot and diagram geometry, overflow/overlap/clipping detection, minimum type size, contrast, and comparability typing. The same record compiles to both the legacy-compatible `v3` sidecar and the rich HTML. Nothing is measured in a browser at delivery time.

### 2. D1 — Zero agent JavaScript: declarative expression, constant runtime, scoped `Art`

Host agents never write JavaScript, and no export may contain script other than the one constant runtime. All new interaction (`highlight`, `select`, `step`, `predict`, `sort`/`filter`, `toggle-voice`, `scenario`/`probe`) is a generic behaviour of that constant `runtimeJS`, driven only by `data-*` attributes and inert `<script type="application/json">` data blocks, so `script-src 'sha256-…'` remains a single fixed hash and the runtime is never templated with document data. Optional `Art` permits only the sanitized SVG subset plus scoped CSS that forbids `url()`, `@import`, and every external resource, with Go-measured text; any factual label inside `Art` must bind to a claim. Sandboxed iframes and agent-authored scripts are rejected: they break the offline, single-file, CSP-pinned delivery contract.

### 3. D2 — Per-view precomputed interaction states

Retain Go precomputation (`internal/export/islands.go`) and split the state space per viewing face and signal instead of per whole `Source`, so a scenario can grow within the same budget. Above the per-view combination cap the compiler degrades to the default state with a warning rather than shipping a page that cannot render. A JavaScript expression interpreter is explicitly out of scope until blind evaluation shows a hard ceiling that precomputation cannot reach; if it is ever added, Go and JavaScript evaluators must be pinned to one shared test-vector set.

### 4. D3 — Record as source, `v3` as compiled fallback

The Reviewed Reading Record, Design Brief, and Studio Expression are the editable source and live under `.deepread/`. Go compiles them into:

- a **pure legacy-component `Mark Go Go` v3 sidecar** — `version: 3`, `language: "openui-lang/1.0"`, `catalogId: "markgogo.dev:genui/v3"`, a single `createSurface`, `fnv1a32` hashes, `.genui.prev.json`, unchanged attributed notes — used as the deterministic fallback and compatibility representation;
- the **rich single-file offline HTML** reader.

Legacy `v3` and `margin` bundles stay readable, and old sidecars migrate chapter by chapter. Compatibility exports require an explicit `--compat-upstream` and record the narrower verified scope in run provenance, so a compatibility read can never be presented as a reviewed delivery. Because both outputs come from one record, a "record → v3 → HTML" consistency fixture is mandatory.

### 5. D4 — Typography and pure-Go text measurement

System font stacks remain the baseline (with an optional subsetted Latin display face), because embedding CJK webfont binaries contradicts the one-file offline contract. The binary ships a conservative glyph-width table (full-width CJK and Latin metrics) and checks the bounding box of every `Plot`, `Diagram`, `AnnotatedImage`, and `Art` label at compile time. No browser, no font server, and no external measuring service is involved.

### 6. D5 — Book-level frame with chapter-scoped tokens

Navigation, body readability, and control ergonomics are fixed once per book. Chapter-level `artDirection` tokens may change accent, type pairing, density, and motif within bounded ranges, and Go verifies WCAG AA contrast for every resulting pair. A chapter may look like itself; the book must still feel like one book, and no chapter may invent a new interaction idiom.

### 7. D6 — Optional module chrome

The `section.dr-module` header/footer becomes optional. Feedback short codes move into a subtle hover or "more" menu, and provenance attaches directly to marks, paragraphs, captions, and table cells instead of only to the whole module. Progressive disclosure may not hide a required caveat or a primary source figure.

### 8. Mandatory caveat co-display (`requires[]`)

A claim's `requires[]` entries are rendered on the default reading path, in every language mode, next to the claim and next to any heading, figure, caption, or timeline node that presents it. The compiler expands `requires[]` from the record, so a reading path only names the main claim, and it rejects a delivery in which a required qualification is absent from the visible default path. A decorative collapse, hover-only card, tooltip, or full-text-only footnote does not satisfy this rule. This is the `c26` failure made structurally impossible: "the increase is mostly mandatory dues, on limited information" travels with the amount.

### 9. Comparability and calculation rules

- A shared axis requires matching dimension, population, definition, and observation period. Otherwise `Plot` rejects the shared scale and the host must use small multiples, row-wise explanation, or a table that keeps geography, period, and definition explicit. This is the `c13`/`c80` rule.
- Derived values are computed only through a whitelisted rational arithmetic record with input ids, units, baseline, assumption, precision, and rounding. A missing baseline, conflicting units, or a dependency cycle rejects the exact value. A derived value is visually separated from reported values and labelled as an assumption-based calculation: `47% + 2 pp = 49%` and `1 − (1 − 0.47) × (1 − 0.02) = 48.06%` may coexist as conditional results, and neither may be presented as reported. This is the `c82` rule.
- Timeline nodes distinguish a dated event from a target date, and a year inferred from a relative expression is never rendered as a printed year. This is the `c24` rule.

### 10. Pure-Go layered `Diagram` layout

`Diagram` is laid out in Go: topological layering, stable reading-order tie-breaking, an explicit channel for feedback edges that must never be deleted for space, Go-measured labels, and a narrow-screen strategy that reflows to vertical order or to a table that preserves endpoints and edge labels, then falls back to text. Hand-written coordinates are not accepted for routine diagrams, and published spatial artwork goes through `AnnotatedImage` instead. The layout is implemented in this repository: the EPL-2.0 `d2lang/elk-go` port is not vendored, so the MIT-licensed single binary keeps no copyleft dependency, and the only layout behaviours we ship are the ones we can test.

### 11. Verification gates that ship with the repository

- **Counterexample registry (#21–#27).** Every confirmed failure class has an entry with id, source issue, trigger, expected reader-visible result, and status, plus an executable synthetic case. Fixtures are original synthetic multi-chapter books: no real periodical prose, no private images, no machine paths. Baseline runs report `confirmed / reproduced / passing`; a still-unfixed class is recorded as reproduced instead of failing the build, and flips to passing when its fixing slice lands.
- **Automated browser verification.** `scripts/verify_browser.py` drives a locally installed Headless Chrome over the Chrome DevTools Protocol (Python standard library only) against offline exports at 360, 390, 768, and 1440px in translated, original, and bilingual modes with and without scripting. It measures every `<svg>` label in one common screen coordinate space (`getBoundingClientRect()` of each `<text>` against its `<svg>` and its siblings) so viewBox overflow and true label overlap are found, walks every visible text node for type below 12px, computes WCAG AA contrast with alpha *and* ancestor `opacity` compositing, measures standalone list links as touch targets (≥ 44px), switches language only through the real visible controls (a mode the document does not ship is reported as not measured, never as a pass), steps chapters through the controls of the visible chapter, cold-starts `#cXX` deep links plus reload plus browser back/forward, compares focus styles before and after each keyboard stop, emulates `print` media for indicator images, and fails on any non-`file:`/`data:` request so an export can never depend on the network. With `--no-js` it never mutates `data-lang-mode` or `hidden`: it measures the static DOM as shipped. `--self-check` also runs a known-good three-chapter positive control (must exit 0 with zero findings) and a known-bad negative control (8px text, `opacity: 0.2` text, an SVG label past its right edge, and two overlapping SVG labels must all be reported), so the harness cannot silently stop discriminating. Headless Chrome is a developer/CI tool: it is never a `deepread` runtime dependency, and the Go binary keeps its own structural and geometry checks.
- **Go floor.** Every slice keeps `CGO_ENABLED=0 go test ./...`, `go test -race -count=1 ./...`, `CGO_ENABLED=0 go vet ./...`, the three-platform cross-build, and `python3 scripts/check_distribution.py` green.
- **Quantitative release gates (PRD #28).** A delivery is not accepted unless the de-texted distinctiveness score is **≥ 80%**, head-to-head blind preference against frontier chat GenUI is **≥ 60%**, reader accuracy improves with **B − A ≥ 0** against the current pipeline, the reading-time ratio is **B/A ≤ 0.50**, the paired revision-cost ratio is **ΣC_B / ΣC_A ≤ 0.10**, and the automated browser matrix reports **0 defects across 4 viewport widths × 3 language modes**. The numbers are gates, not targets: a slice that regresses one of them is not shippable.
- **Human evaluation (#40).** Twelve plus six held-out real articles, blind answer keys, de-texted distinctiveness, head-to-head blind preference against frontier chat GenUI, reader accuracy/time, and paired revision cost. Engineering proceeds AFK; the human gate does not block it and is not replaced by it.

### 12. Publication, scope confirmation, and run provenance

- **Tiered reading-plan gating (#26).** Every chapter carries a reading tier (`flagship`, `standard`, `read_only`, `exclude`) in a confirmed `.deepread/reading-plan.json`. A book with more than five content chapters (`MultiChapterPlanThreshold = 5`) may not be compiled until the plan has been explicitly confirmed (or an explicit `--chapters` / `--scope` / `--all-chapters` override is passed): the compiler compares the plan with `book.json` and rejects an absent, partial, foreign, or unconfirmed plan with `READING_PLAN_REQUIRED`. Confirmation is the host's decision, never a compiler default, so a large multi-chapter scope can neither expand nor shrink silently. A confirmed plan compiles unchanged, which is the positive control `CX-26-02` pins.
- **Atomic per-generation snapshot publish and rollback.** One compile produces one immutable generation under `.deepread/snapshots/<generation>/` holding the record, the brief, the expression, the translations, the `v3` sidecar, and the rendered HTML, plus the digests every gate observed. The delivery becomes current through a single atomic pointer swap (`.deepread/current`), so a reader sees either the whole previous generation or the whole new one and never a partially published file. A failed gate discards the generation and leaves the previous pointer intact; rollback republishes an earlier generation with the same swap and records why. Run provenance therefore names one generation, not a mutable directory.
- **Formal `deepread verify` and the provenance gate (#25).** `deepread verify` re-opens a published delivery and re-runs the structural, editorial, geometry, translation-coverage, and provenance checks against the digests recorded in its generation: source digest, clean-rule inputs, claim record, and sidecar hashes. Each failure carries a stable code (`STALE_CLEAN_RULES`, `PROVENANCE_MISMATCH`, `GENERIC_KV_TABLE`, `UNTRANSLATED_GENUI`, `READING_PLAN_REQUIRED`, …), and `export` refuses to label a delivery reviewed when `verify` has not passed or when a compatibility export sits outside the verified scope. Registry cases `CX-25-01`, `CX-25-03`, and `CX-25-04` pin the banned-table, stale-clean-rules, and provenance-pass shapes respectively.

## Consequences

- **Positive.** A fact exists once. A correction updates one claim and the compiler re-renders every affected figure, heading, caption, language, and back-link. Caveats and primary evidence are on the default reading path by construction. Each flagship chapter can be designed for its own argument while the book frame stays consistent. The delivery remains one offline file with one constant CSP-pinned script and no external runtime binary.
- **Positive.** Failure classes become executable: the registry pins each confirmed defect to an original synthetic fixture, and the browser harness measures the defects the Go binary cannot see, without gaining a runtime browser dependency.
- **Negative.** The compiler and the runtime grow substantially, and the record, brief, and expression formats need migration and consistency fixtures. Flagship chapters cost the host far more time and tokens than the v0.3 parallel batch (initial estimate 20–40 minutes each, including review), so the standard tier must rely on Go's automatic layout rather than on design skill.
- **Negative.** Design freedom creates new failure modes: a weak model can produce a legal but incoherent page. That is why the prerequisites are mandatory co-display, comparability typing, measured geometry, and an independent visual review loop capped at three rounds — not looser guardrails.
- **Migration.** `version: 3`, `openui-lang/1.0`, `markgogo.dev:genui/v3`, `fnv1a32`, single `createSurface`, `.genui.prev.json`, attributed `<!-- note … -->` comments, immutable prose, 100% parallel translation coverage, and `CGO_ENABLED=0` all remain unchanged. Existing bundles open unchanged; compatibility exports must state their narrower verified scope in provenance.
- **Rejected.** Agent-authored or sandboxed JavaScript; bundling a headless browser or external converter; vendoring EPL-2.0 layout code; embedding CJK webfont binaries; tracking private periodicals, answer keys, or generated HTML in Git; and treating a compatibility read as a reviewed delivery.
