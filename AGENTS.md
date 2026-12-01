# Agent Instructions / Agent 指示

`deepread` is a headless, single-binary Go capability layer for prose-preserving deep reading of Markdown and EPUB long-form texts: an immutable original, a parallel translation layer, a 50-component GenUI reading canvas, and one unified offline HTML reader. The host agent is the editorial brain; this repository provides the deterministic Go runtime and [SKILL.md](SKILL.md). Follow [ADR 0006](docs/adr/0006-headless-go-deepread-engine.md), [ADR 0007](docs/adr/0007-dual-face-genui-and-translation-layer.md), and [ADR 0008](docs/adr/0008-reviewed-reading-and-editorial-studio.md).

`deepread` 是一个无头、纯 Go 单二进制的长文深读能力层，支持 Markdown 与 EPUB 的原文保真、并行翻译层、50 组件 GenUI 画布与整书单文件 HTML 交付。宿主 Agent 是编辑大脑，本仓库提供确定性 Go 运行时与 [SKILL.md](SKILL.md)。请遵循 [ADR 0006](docs/adr/0006-headless-go-deepread-engine.zh-CN.md)、[ADR 0007](docs/adr/0007-dual-face-genui-and-translation-layer.zh-CN.md) 与 [ADR 0008](docs/adr/0008-reviewed-reading-and-editorial-studio.zh-CN.md)。

## Navigate / 导航

- Quickstart and CLI overview: [README.md](README.md) · [README.zh-CN.md](README.zh-CN.md)
- Host-agent operating manual (Step-0 reading contract, 14-command workflow, exit codes): [SKILL.md](SKILL.md)
- Upstream `Mark Go Go` (`f203c83`) sync attribution: [UPSTREAM.md](UPSTREAM.md)
- Architecture decision records: [ADR 0006](docs/adr/0006-headless-go-deepread-engine.md) · [ADR 0006 (中文)](docs/adr/0006-headless-go-deepread-engine.zh-CN.md) · [ADR 0007](docs/adr/0007-dual-face-genui-and-translation-layer.md) · [ADR 0007 (中文)](docs/adr/0007-dual-face-genui-and-translation-layer.zh-CN.md) · [ADR 0008](docs/adr/0008-reviewed-reading-and-editorial-studio.md) · [ADR 0008 (中文)](docs/adr/0008-reviewed-reading-and-editorial-studio.zh-CN.md)
- Counterexample registry and offline browser harness (ADR 0008 §11): `internal/testkit/` + `internal/export/counterexamples_test.go`, `scripts/verify_browser.py`

## Repository Layout / 代码布局

- `cmd/deepread/` — Thin 14-command CLI (`ingest`, `inspect`, `plan`, `design-context`, `prepare`, `catalog`, `blocks`, `write`, `translate`, `note add`, `patch`, `export`, `verify`, `review`), structured stderr JSON errors, stable exit codes `0..5`.
- `internal/ingest/` — Pure-Go Markdown and EPUB 2/3 secure two-phase ingestion (`os.OpenRoot`, non-blocking regular-file opens, zip-slip/zip-bomb caps, atomic sibling staging, one chapter per isolated directory) plus the persisted reading contract, TOC section hierarchy, content-role triage, and versioned cleaning metadata.
- `internal/bundle/` — Single-doc-per-dir manifest, note ledger, advisory locks (`flock_unix.go`/`flock_other.go`), synthetic H2 `prepare`, attributed `note add`, `inspect`, deterministic translatable `blocks`, the parallel translation layer (`translate.go`), the citation map (`contracts.go`), and the persistent book reading plan (`reading_plan.go`).
- `internal/design/` — Per-chapter flagship Design Brief (`.deepread/design-brief.json`): seven mandatory editorial decisions, live claim binding for the signature graphic, pure-Go WCAG AA chapter-theme contrast, bounded D5 identity tokens scoped to `#cXX`, spine/signature/skeleton fingerprints, and cross-chapter collision aggregation (`deepread design-context`).
- `internal/view/` — Canvas (50-component) and legacy margin (10-primitive) catalogs, reader-first cognitive-task/genre guidance in `genuikit/deepread_ext.go`, zero-fault strict validation, anti-cliché guardrails (`GENERIC_KV_TABLE`, `MONOTONE_VIEW`, `UNTRANSLATED_GENUI`), module skeleton fingerprints, and compacted CAS `patch` (`.genui.json`, `.genui.prev.json`, `.deepread/history/`).
- `internal/export/` — Dual-face reader renderer (GenUI ↔ 原文), Go-precomputed reactive islands, one constant SHA-256-CSP-pinned runtime, pure SVG charts and diagrams, per-chapter theme token injection, the offline `--review-sheet` visual review artifact, `budgetWriter`, dual inline/external raster image modes, multi-chapter aggregation (`book.go`), confirmed-plan/clean-version gates, tier routing, and protected-path collision guards.
- `internal/openuilang/`, `internal/genuikit/`, `internal/markdown/` — Synced pure-Go headless packages from `Mark Go Go` (`f203c83`). Keep upstream files clean; place DeepRead extensions in `deepread_ext.go`.
- `internal/testkit/` — Original synthetic multi-chapter fixture builder, counterexample registry metadata, and a pure-Go conservative glyph-width helper. No real periodical text, images, or machine paths may ever enter a fixture.
- `scripts/verify_browser.py` — Optional developer/CI Headless Chrome harness (CDP over the Python standard library) for offline exports at 360/390/768/1440px × translated/original/bilingual × `--no-js`. Never a `deepread` runtime dependency.

## Engineering Invariants / 工程红线

- **Zero GUI, zero CGO, zero external runtime binaries**: Always keep `CGO_ENABLED=0` cross-builds working across `darwin/arm64`, `linux/amd64`, and `windows/amd64`.
- **One-way `Mark Go Go` v3 compatibility**: Never break `version: 3`, `language: "openui-lang/1.0"`, `catalogId: "markgogo.dev:genui/v3"`, `.genui.prev.json`, `fnv1a32` hashes, or attributed `<!-- note ... -->` parsing. Do not modify the separate `Mark Go Go` repository.
- **Original prose is immutable, translations are parallel**: No command may rewrite, reorder, or translate a prose paragraph in `<doc>.md`. Translations live only in `.deepread/translations/<lang>.json`, keyed by content-addressed block ids with `sourceHash` staleness checks; exported `translated`/`bilingual` pages require 100% coverage with zero stale blocks.
- **Offline reader, no agent-authored JavaScript**: The only script in an export is the constant runtime, pinned by a SHA-256 `script-src` CSP hash; reactive state is pre-rendered by Go and degrades above 64 combinations.
- **One unified HTML per delivery**: Multi-chapter work goes through `export --book`/multi-doc aggregation; per-chapter HTML is not a deliverable.
- **No private books/articles in the tool repo**: Keep real EPUBs, articles, generated bundles, and HTML outputs outside Git tracking. Never bypass `scripts/check_distribution.py`.
- **Verify changes**: Run `CGO_ENABLED=0 go vet ./...`, `CGO_ENABLED=0 go test -count=1 ./...`, and `go test -race -count=1 ./...` after code edits; run `python3 scripts/check_distribution.py --staged` before committing. Keep the #21–#36 counterexample registry green (reproduced-but-unfixed cases must not fail `go test`); run `python3 scripts/verify_browser.py --html <export.html>` when a change touches layout, styling, or the runtime.
- **Bilingual docs & handoff**: Reply to Jerry in Chinese. Keep commit messages and code comments in English. Maintain user-facing documentation in English and Chinese. Ask Jerry before major refactors, permanent deletion of important data, Git history rewrites, merges to `main`, or remote pushes.
