package export

import "html"

const contentSecurityPolicy = "default-src 'none'; style-src 'unsafe-inline'; img-src data:;"
const externalContentSecurityPolicy = "default-src 'none'; style-src 'unsafe-inline'; img-src 'self' data:;"

func exportContentSecurityPolicy(external, noJS bool) string {
	csp := "default-src 'none'; "
	if !noJS {
		csp += "script-src 'sha256-" + runtimeCSPHash() + "'; "
	}
	csp += "style-src 'unsafe-inline'; img-src "
	if external {
		csp += "'self' data:"
	} else {
		csp += "data:"
	}
	return csp + "; connect-src 'none'; base-uri 'none'; form-action 'none'"
}

const documentCSS = `
:root {
  color-scheme: light;
  --paper: #faf8f5;
  --surface: #f2eee8;
  --ink: #1c1b18;
  --muted: #716c63;
  --faint: #979086;
  --rule: #e5e2dc;
  --accent: #866e5d;
  --chart-1: #866e5d;
  --chart-2: #607d78;
  --chart-3: #a47767;
  --chart-4: #6d7891;
  --chart-5: #a18b56;
  --chart-6: #7d6b82;
  --serif: Georgia, "Songti SC", "Noto Serif CJK SC", "Times New Roman", serif;
  --sans: -apple-system, BlinkMacSystemFont, "Segoe UI", "PingFang SC", "Noto Sans CJK SC", Arial, sans-serif;
}
* { box-sizing: border-box; }
html { background: var(--paper); scroll-behavior: smooth; scroll-padding-top: 5rem; }
body { margin: 0; background: var(--paper); color: var(--ink); font-family: var(--serif); font-size: 18px; line-height: 1.8; overflow-x: hidden; overflow-x: clip; text-rendering: optimizeLegibility; -webkit-font-smoothing: antialiased; }
.dr-document { width: min(calc(100% - 2rem), 48rem); margin: 0 auto; padding: 1.25rem 0 7rem; }
h1, h2, h3, p, blockquote, figure { margin-top: 0; }
h1, h2, h3 { font-family: var(--serif); font-weight: 500; line-height: 1.25; }
h1 { margin-bottom: 1.5rem; font-size: clamp(2.05rem, 8vw, 3.6rem); letter-spacing: -0.035em; }
h2 { margin: 3.8rem 0 1.35rem; font-size: clamp(1.65rem, 6vw, 2.25rem); letter-spacing: -0.025em; }
h3 { margin-bottom: 1rem; font-size: 1.5rem; }
p { margin-bottom: 1.35rem; }
a { color: inherit; text-decoration-color: #b7a797; text-underline-offset: 0.2em; overflow-wrap: anywhere; }
button, input, select, textarea { font: inherit; }
button { color: inherit; }
button, a { -webkit-tap-highlight-color: transparent; }
svg { max-width: 100%; }
figure { margin: 1.5rem auto; }
img { display: block; max-width: 100%; height: auto; margin: 1.5rem auto; }
pre, code { font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; }
pre { max-width: 100%; overflow-x: auto; white-space: pre-wrap; overflow-wrap: anywhere; }
table, figure, .dr-module, .dr-chart, .dr-table-wrap { max-width: 100%; }
.dr-book-header { margin: 1.5rem 0 2rem; }
.dr-book-header > h1 { margin-bottom: 0; }
.dr-topbar { position: sticky; z-index: 20; top: 0; display: flex; min-height: 52px; align-items: center; justify-content: space-between; gap: .5rem; margin: 0 -0.25rem 1.25rem; padding: .25rem; background: color-mix(in srgb, var(--paper) 94%, transparent); backdrop-filter: blur(12px); border-bottom: 1px solid var(--rule); font-family: var(--sans); }
.dr-topbar:empty { display: none; }
.dr-topbar button, .dr-topbar summary, .dr-topbar a { min-height: 44px; min-width: 44px; padding: .55rem .8rem; border: 0; border-radius: 999px; background: transparent; cursor: pointer; text-decoration: none; line-height: 1.4; }
.dr-face-switch, .dr-language-switch { display: flex; gap: .2rem; align-items: center; }
.dr-face-switch { padding: .18rem; border-radius: 999px; background: var(--surface); }
.dr-face-switch button[aria-pressed="true"], .dr-language-switch button[aria-pressed="true"] { background: var(--ink); color: var(--paper); }
[data-face-target], [data-inline-view-target], [data-language], [data-chapter-step] { display: none; }
.dr-js [data-face-target], .dr-js [data-inline-view-target], .dr-js [data-language], .dr-js [data-chapter-step] { display: inline-flex; align-items: center; justify-content: center; }
.dr-face { display: block; }
.dr-js[data-face="genui"] [data-face-panel="read"], .dr-js[data-face="read"] [data-face-panel="genui"] { display: none; }
.dr-js[data-face="genui"] [data-face-panel="genui"], .dr-js[data-face="read"] [data-face-panel="read"] { display: block; }
.dr-js[data-face="genui"] .dr-chapter[data-tier="read_only"] [data-face-panel="read"] { display: block; }
.dr-inline-empty { display: none; margin: 2rem 0; color: var(--muted); font-family: var(--sans); font-size: .9375rem; }
.dr-js[data-face="inline"][data-inline-view="prose"] .dr-inline-module,
.dr-js[data-face="hybrid"][data-inline-view="prose"] .dr-inline-module,
.dr-js[data-face="hybrid"][data-inline-view="prose"] .dr-hybrid-hero { display: none; }
.dr-js[data-face="inline"][data-inline-view="genui"] .dr-sec-prose > .dr-translated > :not(h1),
.dr-js[data-face="inline"][data-inline-view="genui"] .dr-sec-prose > .dr-orig > .dr-orig-full > :not(h1),
.dr-js[data-face="inline"][data-inline-view="genui"] .dr-sec-prose > :not(h1):not(.dr-translated):not(.dr-orig),
.dr-js[data-face="hybrid"][data-inline-view="genui"] .dr-sec-prose > .dr-translated > :not(h1),
.dr-js[data-face="hybrid"][data-inline-view="genui"] .dr-sec-prose > .dr-orig > .dr-orig-full > :not(h1),
.dr-js[data-face="hybrid"][data-inline-view="genui"] .dr-sec-prose > :not(h1):not(.dr-translated):not(.dr-orig) { display: none; }
.dr-js[data-face="inline"][data-inline-view="genui"] .dr-inline-empty,
.dr-js[data-face="hybrid"][data-inline-view="genui"] .dr-inline-empty { display: block; }
.dr-hybrid-hero { margin: 1.5rem 0 2.5rem; padding: 1.35rem 1.35rem 1.15rem; border: 1px solid color-mix(in srgb, var(--accent) 32%, var(--rule)); border-top: 3px solid var(--accent); border-radius: 14px; background: color-mix(in srgb, var(--surface) 62%, var(--paper)); }
.dr-hybrid-hero-head { display: flex; align-items: center; justify-content: space-between; gap: .75rem; margin-bottom: .9rem; font-family: var(--sans); font-size: .78rem; letter-spacing: .08em; text-transform: uppercase; color: var(--accent); font-weight: 600; }
.dr-hybrid-hero-hint { color: var(--muted); font-weight: 400; letter-spacing: 0; text-transform: none; }
.dr-hybrid-hero > .dr-module { margin: 0; padding: 0; border-top: 0; }
.dr-hybrid-hero-framing { margin-bottom: 1rem; }
.dr-inline-module > .dr-module { margin: 2rem 0 2.5rem; padding: 1.35rem 1.3rem 1.1rem; border: 1px solid var(--rule); border-left: 3px solid var(--accent); border-radius: 12px; background: color-mix(in srgb, var(--surface) 48%, var(--paper)); }
.dr-js article.dr-chapter[data-chapter][hidden] { display: none; }
.dr-toc { position: relative; font-family: var(--sans); }
.dr-toc summary { cursor: pointer; list-style: none; }
.dr-toc-drawer { position: absolute; right: 0; top: 3rem; display: grid; width: min(24rem, 90vw); max-height: min(36rem, 75vh); overflow-y: auto; padding: .65rem; border: 1px solid var(--rule); border-radius: 12px; background: var(--paper); box-shadow: 0 12px 30px #1c1b1828; }
.dr-toc-search { display: none; position: sticky; top: -.65rem; padding: .35rem 0; background: var(--paper); }
.dr-js .dr-toc-search { display: block; }
.dr-toc-search input { width: 100%; min-height: 44px; padding: .55rem .7rem; border: 1px solid var(--rule); border-radius: 8px; background: var(--paper); color: var(--ink); }
.dr-toc-count { padding: .2rem .5rem .45rem; color: var(--muted); font-size: .75rem; text-align: right; }
.dr-toc-group { display: grid; }
.dr-toc-group[hidden], .dr-toc-drawer a[hidden] { display: none; }
.dr-toc-group > h2 { margin: .75rem .5rem .25rem; color: var(--muted); font-family: var(--sans); font-size: .75rem; font-weight: 600; letter-spacing: .06em; }
.dr-toc-drawer a { display: flex; align-items: flex-start; gap: .65rem; border-radius: 6px; line-height: 1.45; }
.dr-toc-drawer a[aria-current="location"] { background: color-mix(in srgb, var(--accent) 14%, var(--paper)); color: var(--ink); box-shadow: inset 3px 0 0 var(--accent); }
.dr-toc-index { flex: none; min-width: 2ch; color: var(--muted); font-variant-numeric: tabular-nums; }
.dr-chapter-nav { display: flex; justify-content: space-between; margin: 3rem 0; gap: 1rem; font-family: var(--sans); }
.dr-chapter-nav button { flex: 1; min-height: 44px; padding: .6rem 1rem; border: 1px solid var(--rule); border-radius: 8px; background: var(--surface); line-height: 1.45; cursor: pointer; }
.dr-chapter-nav button:last-child { text-align: right; }
.dr-chapter-nav button:disabled { background: var(--paper); color: var(--muted); border-color: var(--rule); cursor: not-allowed; }
.dr-language-status { align-self: center; color: var(--muted); font-size: .75rem; white-space: nowrap; }
.dr-sec-break { display: flex; align-items: center; gap: .85rem; margin: 4rem 0 1.75rem; color: var(--muted); font-family: var(--sans); font-size: .875rem; font-weight: 500; letter-spacing: .06em; line-height: 1.5; }
.dr-sec-break::before, .dr-sec-break::after { content: ""; height: 1px; background: var(--rule); flex: 1; }
.dr-synthetic-placeholder { display: block; height: 0; min-height: 0; margin: 0; padding: 0; overflow: hidden; border: 0; }
.dr-synthetic-placeholder::before, .dr-synthetic-placeholder::after { content: none; display: none; }
.dr-module { margin: 2.75rem 0 3.5rem; padding: 1.5rem 0 0; border-top: 1px solid var(--rule); }
/* Optional module chrome (ADR 0008 D6, #36). Legacy modules keep the card
   frame above; minimal and frameless modules drop the heavy header/footer and
   carry their provenance as a compact, keyboard-reachable trail instead. */
.dr-chrome-minimal { margin: 2.25rem 0 2.75rem; padding: 0; border-top: 1px solid color-mix(in srgb, var(--rule) 60%, transparent); }
.dr-chrome-frameless { margin: 1.75rem 0 2.25rem; padding: 0; border-top: 0; }
.dr-citations { display: flex; flex-wrap: wrap; align-items: center; gap: .1rem .15rem; margin: .75rem 0 0; font-family: var(--sans); font-size: .8125rem; }
.dr-citations .dr-source-chip-wrap { gap: .05rem; }
.dr-citations .dr-source-chip.dr-source-mark { display: inline-flex; min-width: 44px; min-height: 44px; align-items: center; justify-content: center; padding: 0 .5rem; border: 0; border-radius: 8px; background: transparent; color: var(--ink); font-variant-numeric: tabular-nums; text-decoration: none; }
.dr-citations .dr-preview-button.dr-source-mark-preview { display: inline-flex; min-width: 44px; min-height: 44px; align-items: center; justify-content: center; padding: 0; border: 0; border-radius: 8px; background: transparent; color: var(--ink); cursor: pointer; }
.dr-citations .dr-source-chip.dr-source-mark:hover, .dr-citations .dr-source-chip.dr-source-mark:focus-visible,
.dr-citations .dr-preview-button.dr-source-mark-preview:hover, .dr-citations .dr-preview-button.dr-source-mark-preview:focus-visible { background: var(--surface); }
.dr-feedback-compact { margin-top: .15rem; color: var(--muted); font-size: .8125rem; }
.dr-feedback-compact summary { display: inline-flex; min-width: 44px; min-height: 44px; align-items: center; justify-content: center; border-radius: 8px; cursor: pointer; }
.dr-feedback-compact summary:focus-visible, .dr-feedback-compact summary:hover { background: var(--surface); }
/* Studio layout containers (#36). Pure CSS: full-bleed spread, a main column
   with a marginalia rail, a two-pane comparison, a sticky step ladder, and an
   opener. Every container collapses to one sequential column on narrow screens
   and under print, so --no-js and 360px readers get the same order. */
.dr-layout { margin: 2.5rem 0 3rem; }
.dr-layout > .dr-module:first-child { margin-top: 0; }
.dr-layout-spread { margin-inline: calc(-1 * min(1rem, 4vw)); }
.dr-layout-opener { margin-top: .5rem; }
.dr-layout-opener .dr-module, .dr-layout-opener .dr-chrome-frameless { border-top: 0; padding-top: 0; margin-top: 0; }
.dr-layout-margin, .dr-layout-split, .dr-layout-steps { display: grid; grid-template-columns: minmax(0, 1fr); gap: 1.5rem; }
.dr-layout-main, .dr-layout-pane, .dr-layout-stage, .dr-layout-ladder, .dr-layout-rail { min-width: 0; }
.dr-layout-rail { padding-top: .9rem; border-top: 2px solid var(--accent); font-family: var(--sans); }
.dr-layout-rail .dr-title { font-size: 1rem; }
.dr-layout-rail .dr-list { margin-top: .5rem; }
.dr-layout-rail .dr-text, .dr-layout-rail .dr-list-description { font-size: .9375rem; line-height: 1.65; }
.dr-layout-pane { padding: 1rem 1.1rem; border: 1px solid var(--rule); border-radius: 12px; background: var(--paper); }
.dr-layout-pane > .dr-module, .dr-layout-stage > .dr-module, .dr-layout-ladder > .dr-module, .dr-layout-main > .dr-module { margin: 0; }
@media (min-width: 768px) {
  .dr-layout-margin { grid-template-columns: minmax(0, 1fr) minmax(0, 15rem); gap: 1.5rem 2rem; align-items: start; }
  .dr-layout-split { grid-template-columns: repeat(2, minmax(0, 1fr)); }
}
@media (min-width: 900px) {
  .dr-layout-steps { grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); gap: 2rem; align-items: start; }
  .dr-layout-stage { position: sticky; top: 5.25rem; align-self: start; }
}
[data-drop-cap="true"] .dr-module .dr-text-lg + .dr-text-sm::first-letter,
[data-drop-cap="true"] .dr-module .dr-title + .dr-text-sm::first-letter { float: left; margin: .05em .12em 0 0; color: var(--accent); font-size: 3.1em; line-height: .86; font-weight: 500; }
[data-drop-cap="true"] .dr-quote { border-left-width: 3px; }
/* Whole-book Issue Map (本期地图): section-grouped entrance that gives every
   flagship chapter its accent, signature thumbnail, and reader question before
   the reader opens chapter one. */
.dr-issue-map { margin: 1.5rem 0 2.75rem; font-family: var(--sans); }
.dr-issue-head { display: flex; flex-wrap: wrap; align-items: baseline; gap: .35rem .9rem; margin-bottom: 1.35rem; padding-top: 1rem; border-top: 3px solid var(--accent); }
.dr-issue-head h2 { margin: 0; color: var(--ink); font-family: var(--serif); font-size: clamp(1.45rem, 4.5vw, 1.95rem); font-weight: 500; letter-spacing: -.02em; }
.dr-issue-lede { color: var(--muted); font-size: .875rem; }
.dr-issue-group { margin: 0 0 1.6rem; }
.dr-issue-group > h3 { margin: 0 0 .6rem; color: var(--muted); font-size: .75rem; font-weight: 600; letter-spacing: .08em; text-transform: uppercase; }
.dr-issue-list { display: grid; gap: .6rem; margin: 0; padding: 0; list-style: none; }
.dr-issue-list > li { min-width: 0; }
.dr-issue-flagship { display: grid; grid-template-columns: minmax(0, 1fr); gap: .8rem; padding: .9rem; border: 1px solid var(--rule); border-radius: 14px; background: var(--paper); color: var(--ink); text-decoration: none; }
.dr-issue-flagship:hover, .dr-issue-flagship:focus-visible { border-color: var(--accent); box-shadow: inset 0 0 0 1px var(--accent); }
.dr-issue-thumb { display: block; width: 100%; aspect-ratio: 16 / 7; overflow: hidden; border-radius: 10px; background: var(--surface); }
.dr-issue-thumb svg { display: block; width: 100%; height: 100%; }
.dr-issue-body { min-width: 0; }
.dr-issue-title { display: block; color: var(--ink); font-family: var(--serif); font-size: 1.1rem; font-weight: 500; line-height: 1.35; }
.dr-issue-question { display: block; margin-top: .3rem; color: var(--muted); font-family: var(--sans); font-size: .875rem; line-height: 1.55; }
.dr-issue-meta { display: flex; flex-wrap: wrap; gap: .35rem; margin-top: .55rem; }
.dr-issue-entry { display: flex; min-height: 44px; align-items: center; gap: .6rem; padding: .55rem .8rem; border: 1px solid var(--rule); border-radius: 10px; background: var(--paper); color: var(--ink); text-decoration: none; }
.dr-issue-entry:hover, .dr-issue-entry:focus-visible { border-color: var(--accent); }
.dr-issue-entry[data-tier="read_only"] { border-style: dashed; color: var(--ink); }
.dr-issue-index { flex: none; min-width: 2ch; color: var(--muted); font-variant-numeric: tabular-nums; }
.dr-issue-entry-title { min-width: 0; font-size: .9375rem; line-height: 1.4; }
.dr-issue-badge { margin-left: auto; padding: .1rem .5rem; border: 1px solid var(--rule); border-radius: 999px; color: var(--muted); font-size: .75rem; font-weight: 600; letter-spacing: .04em; white-space: nowrap; }
.dr-issue-accent { display: inline-block; width: .7rem; height: .7rem; border-radius: 2px; background: var(--dr-issue-accent, var(--accent)); }
@media (min-width: 640px) {
  .dr-issue-flagship { grid-template-columns: 9.5rem minmax(0, 1fr); align-items: center; }
  .dr-issue-thumb { aspect-ratio: 3 / 2; }
}
.dr-module-meta { display: flex; flex-wrap: wrap; align-items: baseline; gap: .45rem .75rem; margin-bottom: 1.6rem; color: var(--muted); font-family: var(--sans); font-size: .875rem; }
.dr-shortcode { display: inline; min-width: 0; max-width: 100%; padding: 0; background: none; color: var(--accent); font-size: .8rem; font-weight: 600; overflow-wrap: anywhere; word-break: break-word; user-select: text; -webkit-user-select: text; }
.dr-module-footer { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: .75rem; margin-top: 1.4rem; color: var(--muted); font-family: var(--sans); font-size: .875rem; }
.dr-source-chips { display: flex; flex-wrap: wrap; gap: .4rem; }
.dr-source-chip-wrap { position: relative; display: inline-flex; align-items: center; gap: .2rem; }
.dr-source-chip { display: inline-flex; min-height: 44px; align-items: center; padding: .3rem .7rem; border: 1px solid var(--rule); border-radius: 999px; background: var(--paper); color: var(--ink); text-decoration: none; }
.dr-preview-button { display: inline-flex; min-width: 44px; min-height: 44px; align-items: center; justify-content: center; padding: .25rem .6rem; border: 1px solid transparent; border-radius: 999px; background: transparent; color: var(--ink); white-space: nowrap; cursor: pointer; }
.dr-source-popover, .dr-popover-content { width: min(28rem, calc(100vw - 2rem)); max-height: min(70vh, 36rem); overflow: auto; padding: 1rem; border: 1px solid var(--rule); border-radius: 10px; background: var(--paper); color: var(--ink); box-shadow: 0 16px 40px #1c1b1820; line-height: 1.7; }
.dr-source-popover:popover-open, .dr-popover-content:popover-open { position: fixed; inset: auto; margin: 0; }
html:not(.dr-js) .dr-source-popover:popover-open, html:not(.dr-js) .dr-popover-content:popover-open { position: fixed; inset: 10vh 1rem auto; margin: 0; }
.dr-preview-text { display: block; }
.dr-preview-text + .dr-preview-text { margin-top: .75rem; padding-top: .75rem; border-top: 1px solid var(--rule); }
@supports not (position-anchor: --dr-preview) {
  .dr-source-popover:popover-open, .dr-popover-content:popover-open { position: fixed; inset: 10vh 1rem auto; margin: 0; }
}
.dr-feedback { color: var(--muted); }
.dr-feedback summary { display: inline-flex; min-width: 44px; min-height: 44px; align-items: center; justify-content: center; cursor: pointer; }
.dr-feedback button { display: inline-flex; flex-wrap: wrap; align-items: center; justify-content: center; gap: .45rem; min-width: 44px; min-height: 44px; padding: 0; border: 0; background: transparent; cursor: pointer; }
.dr-copy-status { min-width: 0; color: var(--muted); font-family: var(--sans); font-size: .75rem; }
.dr-copied .dr-copy-status { color: #476b58; }
.dr-citation-reverse { float: right; margin-left: .5rem; color: var(--accent); font-family: var(--sans); font-size: .75rem; text-decoration: none; }
.dr-highlight { animation: dr-flash 1.8s ease-out; }
@keyframes dr-flash { 0%, 35% { background: #eadcc6; } 100% { background: transparent; } }
.dr-back-genui { position: fixed; z-index: 30; right: 1rem; bottom: 1rem; min-height: 44px; padding: .6rem 1rem; border: 1px solid var(--rule); border-radius: 999px; background: var(--ink); color: var(--paper); box-shadow: 0 6px 20px #1c1b1825; cursor: pointer; }
.dr-back-genui[hidden] { display: none; }
.dr-col { display: flex; flex-direction: column; min-width: 0; }
.dr-row { display: flex; flex-direction: row; min-width: 0; align-items: flex-start; }
.dr-wrap { flex-wrap: wrap; }
.dr-col > *:last-child { margin-bottom: 0; }
.dr-grid { display: grid; grid-template-columns: repeat(var(--dr-grid-columns, 2), minmax(0, 1fr)); min-width: 0; }
.dr-card { padding: 1rem; border: 1px solid var(--rule); border-radius: 12px; background: var(--paper); }
.dr-card-soft { border-color: transparent; background: var(--surface); }
.dr-divider { margin: 1.5rem 0; border: 0; border-top: 1px solid var(--rule); }
.dr-spacer { flex: 1 1 auto; min-height: 1rem; }
.dr-title { margin: 0 0 1.15rem; color: var(--ink); }
.dr-title-sm { font-size: 1.05rem; } .dr-title-md { font-size: 1.35rem; } .dr-title-lg { font-size: 1.65rem; } .dr-title-xl { font-size: 1.9rem; } .dr-title-2xl { font-size: 2.15rem; } .dr-title-3xl { font-size: 2.4rem; }
.dr-text { margin: 0 0 1.25rem; }
.dr-text-xs { font-size: .875rem; } .dr-text-sm { font-size: .9375rem; } .dr-text-md { font-size: 1rem; } .dr-text-lg { font-size: 1.2rem; }
.dr-weight-medium { font-weight: 500; } .dr-weight-semibold { font-weight: 600; } .dr-italic { font-style: italic; } .dr-line-through { text-decoration: line-through; } .dr-tabular { font-variant-numeric: tabular-nums; }
.dr-caption { margin: .8rem 0 1.5rem; color: var(--muted); font-family: var(--sans); font-size: .875rem; line-height: 1.6; }
.dr-label { color: var(--muted); font-family: var(--sans); font-size: .875rem; font-weight: 500; }
.dr-badge { display: inline-flex; align-items: center; gap: .25rem; padding: .15rem .55rem; border: 1px solid var(--rule); border-radius: 999px; color: var(--muted); font-family: var(--sans); font-size: .8rem; line-height: 1.5; }
.dr-badge-success { color: #476b58; } .dr-badge-warning { color: #8a632e; } .dr-badge-danger { color: #944f49; } .dr-badge-info { color: #4f687d; }
.dr-icon { display: inline-block; flex: none; vertical-align: -.18em; }
.dr-quote { margin: 2.25rem 0; padding: 0 0 0 1.25rem; border-left: 2px solid #b8a391; }
.dr-quote blockquote { margin: 0; font-size: clamp(1.3rem, 5.5vw, 1.7rem); font-style: italic; line-height: 1.5; }
.dr-quote figcaption { margin-top: .8rem; color: var(--muted); font-family: var(--sans); font-size: .875rem; font-style: normal; }
.dr-code { padding: 1rem; border-radius: 8px; background: var(--surface); font-size: .875rem; line-height: 1.65; }
.dr-table-wrap { margin: 1.5rem 0; overflow-x: auto; overscroll-behavior-x: contain; -webkit-overflow-scrolling: touch; }
.dr-table { width: 100%; min-width: 0; table-layout: fixed; border-collapse: collapse; border-top: 1px solid var(--rule); border-bottom: 1px solid var(--rule); font-family: var(--sans); font-size: .875rem; line-height: 1.6; }
.dr-table-wide { min-width: 28rem; table-layout: auto; }
.dr-table th, .dr-table td { padding: .7rem .55rem; border-bottom: 1px solid var(--rule); text-align: left; vertical-align: top; overflow-wrap: anywhere; word-break: normal; }
.dr-table th { color: var(--muted); font-size: .875rem; font-weight: 600; }
.dr-table tr:last-child td { border-bottom: 0; }
.dr-table .dr-num { text-align: right; font-variant-numeric: tabular-nums; }
.dr-table td p { margin: 0; }
.dr-list { margin: 1.5rem 0; padding-left: 1.4rem; }
.dr-list > li { margin: .55rem 0; padding-left: .2rem; }
.dr-list-none { padding-left: 0; list-style: none; }
.dr-list-item { position: relative; }
.dr-list-none:not(.dr-timeline) > .dr-list-item { display: flex; align-items: baseline; gap: .75rem; margin: 0; padding: .7rem 0; border-bottom: 1px solid color-mix(in srgb, var(--rule) 65%, transparent); }
.dr-list-none:not(.dr-timeline) > .dr-list-item:last-child { border-bottom: 0; padding-bottom: .15rem; }
.dr-list-content { flex: 1; min-width: 0; }
.dr-list-title { font-family: var(--sans); font-size: 1rem; font-weight: 600; line-height: 1.5; color: var(--ink); }
.dr-list-description { margin-top: .28rem; color: color-mix(in srgb, var(--ink) 84%, var(--muted)); font-family: var(--sans); font-size: .95rem; line-height: 1.72; }
.dr-list-marker { display: inline-flex; flex: none; align-items: center; justify-content: center; margin-right: .15rem; padding: .1rem .5rem; border-radius: 999px; background: var(--surface); color: var(--accent); font-family: var(--sans); font-size: .78rem; font-weight: 600; white-space: nowrap; }
.dr-timeline > .dr-list-item .dr-list-marker { display: inline-block; padding: 0; background: none; margin-right: .55rem; font-size: .875rem; }
.dr-timeline > .dr-list-item .dr-list-description { color: var(--muted); font-size: .875rem; line-height: 1.6; }
.dr-timeline { position: relative; margin: 1.75rem 0; padding: 0; list-style: none; }
.dr-timeline::before { content: ""; position: absolute; top: .45rem; bottom: .55rem; left: .29rem; width: 1px; background: #cfc5ba; }
.dr-timeline > .dr-list-item { margin: 0; padding: 0 0 1.5rem 1.6rem; }
.dr-timeline > .dr-list-item::before { content: ""; position: absolute; top: .4rem; left: 0; width: .58rem; height: .58rem; border: 2px solid var(--paper); border-radius: 50%; background: var(--accent); }
.dr-chart { margin: 1.75rem 0 1.5rem; overflow-x: auto; overscroll-behavior-x: contain; -webkit-overflow-scrolling: touch; }
.dr-chart svg { display: block; width: 100%; height: auto; overflow: visible; }
.dr-chart-legend { display: flex; flex-wrap: wrap; gap: .5rem 1rem; color: var(--muted); font-family: var(--sans); font-size: .875rem; }
.dr-chart-legend span { display: inline-flex; align-items: center; gap: .3rem; }
.dr-chart-legend i { width: .7rem; height: .7rem; border-radius: 2px; }
.dr-svg-frame { max-width: 100%; overflow-x: auto; overscroll-behavior-x: contain; }
.dr-svg { display: block; width: 100%; height: auto; margin: 1.5rem 0; }
.dr-carousel { display: flex; gap: 1rem; max-width: 100%; overflow-x: auto; scroll-snap-type: x mandatory; overscroll-behavior-x: contain; padding-bottom: .75rem; }
.dr-carousel > * { flex: 0 0 min(var(--dr-carousel-width, 82%), 32rem); scroll-snap-align: start; }
.dr-popover-trigger { padding: 0; border: 0; background: none; cursor: pointer; }
.dr-form fieldset, .dr-radio-group { min-width: 0; margin: 0; padding: 0; border: 0; }
.dr-control { display: flex; flex-direction: column; gap: .4rem; margin: .75rem 0; font-family: var(--sans); }
.dr-control input:not([type="range"]):not([type="checkbox"]):not([type="radio"]), .dr-control select, .dr-control textarea { width: 100%; min-height: 44px; padding: .55rem .7rem; border: 1px solid var(--rule); border-radius: 7px; background: var(--paper); color: var(--ink); }
.dr-control input:disabled, .dr-control select:disabled, .dr-control textarea:disabled, .dr-button:disabled, .dr-segment:disabled { opacity: .62; cursor: not-allowed; }
.dr-choice { display: flex; min-height: 44px; align-items: center; gap: .6rem; font-family: var(--sans); }
.dr-choice input { width: 1.15rem; height: 1.15rem; accent-color: var(--accent); }
.dr-choice small { display: block; color: var(--muted); }
.dr-checked-line { color: var(--muted); text-decoration: line-through; }
.dr-segments { display: flex; flex-wrap: wrap; gap: .25rem; margin: .75rem 0; padding: .25rem; border-radius: 9px; background: var(--surface); }
.dr-segment { flex: 1; min-height: 44px; padding: .45rem .7rem; border: 0; border-radius: 6px; background: transparent; cursor: pointer; font-family: var(--sans); }
.dr-segment[aria-pressed="true"] { background: var(--paper); color: var(--accent); box-shadow: 0 1px 4px #1c1b1810; }
.dr-slider-heading { display: flex; justify-content: space-between; gap: 1rem; }
.dr-slider output { font-variant-numeric: tabular-nums; }
.dr-slider input { width: 100%; min-height: 44px; accent-color: var(--accent); }
.dr-button { display: inline-flex; min-height: 44px; align-items: center; justify-content: center; gap: .4rem; padding: .55rem 1rem; border: 1px solid var(--rule); border-radius: 8px; background: var(--ink); color: var(--paper); text-decoration: none; cursor: pointer; font-family: var(--sans); }
.dr-button-outline, .dr-button-ghost, .dr-button-soft { background: var(--surface); color: var(--ink); }
.dr-block { width: 100%; }
.dr-pressable { display: block; width: 100%; padding: 0; border: 0; background: transparent; text-align: left; cursor: pointer; }
.dr-flashcard { margin: 1.25rem 0; padding: 1rem; border: 1px solid var(--rule); border-radius: 10px; background: var(--surface); }
.dr-flashcard summary { min-height: 44px; cursor: pointer; }
.dr-flash-label { color: var(--muted); font-family: var(--sans); font-size: .75rem; text-transform: uppercase; }
.dr-flash-back { margin-top: 1rem; padding-top: 1rem; border-top: 1px solid var(--rule); }
.dr-celebration { color: var(--accent); font-size: 2rem; letter-spacing: .5em; }
.dr-island-controls { margin-bottom: 1rem; }
.dr-island-output { min-width: 0; }
.dr-sr-only { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0 0 0 0); white-space: nowrap; }
.dr-image-missing { display: block; padding: 1rem; background: var(--surface); color: var(--muted); font-family: var(--sans); }
.dr-zoomable-image { cursor: zoom-in; }
.dr-zoomable-image:focus-visible { outline: 3px solid var(--accent); outline-offset: 3px; }
.dr-image-lightbox { width: min(96vw, 90rem); max-width: 96vw; height: min(92vh, 70rem); max-height: 92vh; padding: 3.5rem 1rem 1rem; border: 1px solid var(--rule); border-radius: 12px; background: var(--paper); color: var(--ink); }
.dr-image-lightbox::backdrop { background: #1c1b18cc; backdrop-filter: blur(4px); }
.dr-image-lightbox figure { display: flex; height: 100%; min-height: 0; margin: 0; flex-direction: column; align-items: stretch; }
.dr-image-viewport { display: flex; flex: 1; min-height: 0; width: 100%; align-items: center; justify-content: center; overflow: auto; overscroll-behavior: contain; -webkit-overflow-scrolling: touch; }
.dr-image-lightbox img { max-width: 100%; max-height: 100%; margin: 0; object-fit: contain; }
.dr-image-lightbox[data-zoom="natural"] .dr-image-viewport { display: block; }
.dr-image-lightbox[data-zoom="natural"] img { max-width: none; max-height: none; width: auto; height: auto; margin: 0; }
.dr-image-lightbox figcaption { flex: none; margin-top: .6rem; color: var(--muted); font-family: var(--sans); font-size: .875rem; text-align: center; }
.dr-dialog-close, .dr-dialog-zoom { position: absolute; top: .5rem; min-width: 44px; min-height: 44px; padding: .45rem .75rem; border: 1px solid var(--rule); border-radius: 999px; background: var(--surface); cursor: pointer; font-family: var(--sans); }
.dr-dialog-close { right: .5rem; }
.dr-dialog-zoom { left: .5rem; }
.dr-js[data-lang-mode="translated"] .dr-orig, .dr-js[data-lang-mode="original"] .dr-translated { display: none; }
.dr-js[data-lang-mode="original"] .dr-orig-full { display: block; }
.dr-js[data-lang-mode="bilingual"] .dr-translated { display: block; }
.dr-js[data-lang-mode="bilingual"] .dr-orig-full { display: none; }
.dr-orig { color: var(--muted); }
.dr-orig-inline { display: none; margin-top: .35rem; color: var(--muted); font-size: .9em; line-height: 1.65; }
.dr-js[data-lang-mode="bilingual"] .dr-orig-inline { display: block; }
.dr-js[data-lang-mode="bilingual"] .dr-reading-block { margin-bottom: 1.65rem; }
/* The static document follows its own delivery mode, so a reader with scripting
   disabled still sees both faces of a bilingual delivery (the constant runtime
   only has to move them when the reader switches language at run time). */
html[data-lang-mode="bilingual"] .dr-orig-inline { display: block; }
html[data-lang-mode="bilingual"] .dr-reading-block { margin-bottom: 1.65rem; }
.dr-fig { margin: 1.75rem 0 1.5rem; font-family: var(--sans); }
.dr-fig-title { font-family: var(--serif); font-size: 1.05rem; font-weight: 600; line-height: 1.5; margin-bottom: .5rem; }
.dr-fig-subtitle { display: block; font-family: var(--sans); font-size: .8rem; font-weight: 400; color: var(--muted); margin-top: .2rem; }
.dr-fig-legend { display: flex; flex-wrap: wrap; gap: .35rem .9rem; margin: 0 0 .5rem; padding: 0; list-style: none; font-size: .8rem; color: var(--muted); }
.dr-fig-legend li { display: inline-flex; align-items: center; gap: .35rem; }
.dr-fig-swatch { display: inline-block; width: .8rem; height: .35rem; border-radius: 2px; }
.dr-fig-swatch[data-dash="true"] { height: 0; border-top: 2px dashed var(--muted); background: none !important; }
.dr-fig-canvas svg, .dr-fig-scroll svg { display: block; width: 100%; height: auto; }
.dr-fig-wide { display: none; }
.dr-fig-canvas { margin: .5rem 0 0; }
.dr-fig-scroll { overflow-x: auto; overscroll-behavior-x: contain; margin: .5rem 0 0; }
.dr-fig-scroll svg { min-width: var(--dr-fig-min-width, 0px); }
.dr-fig-table-wrap { overflow-x: auto; margin: .85rem 0 0; }
.dr-fig-table { width: 100%; border-collapse: collapse; font-size: .8rem; line-height: 1.5; border-top: 1px solid var(--rule); }
.dr-fig-table caption { text-align: left; font-size: .78rem; color: var(--muted); padding: .35rem 0; }
.dr-fig-table th, .dr-fig-table td { text-align: left; padding: .4rem .5rem; border-bottom: 1px solid var(--rule); vertical-align: top; overflow-wrap: anywhere; word-break: normal; hyphens: auto; }
.dr-fig-table th { font-weight: 600; color: var(--ink); }
.dr-fig-table-group th { color: var(--muted); font-weight: 500; }
.dr-fig-compare-cell { color: var(--muted); }
.dr-fig-requires { margin: .6rem 0 0; padding-left: 1.1rem; font-size: .78rem; color: var(--muted); }
.dr-fig-note, .dr-fig-source { margin: .5rem 0 0; font-size: .78rem; color: var(--muted); }
.dr-fig-summary { margin: 0 0 .5rem; font-size: .85rem; color: var(--ink); }
.dr-annotated { margin: .5rem 0 0; }
.dr-annotated-frame { position: relative; display: block; }
.dr-annotated-image { display: block; width: 100%; height: auto; }
.dr-hotspot { position: absolute; transform: translate(-50%, -50%); min-width: 44px; min-height: 44px; border-radius: 999px; border: 2px solid var(--paper); background: var(--ink); color: var(--paper); font-family: var(--sans); font-size: .8rem; font-weight: 600; line-height: 1; cursor: pointer; display: inline-flex; align-items: center; justify-content: center; }
.dr-hotspot:focus-visible { outline: 3px solid var(--accent); outline-offset: 2px; }
.dr-hotspot-legend { margin: .75rem 0 0; padding: 0; list-style: none; font-size: .82rem; color: var(--muted); display: grid; gap: .35rem; }
.dr-hotspot-legend li { display: flex; gap: .5rem; align-items: baseline; }
.dr-hotspot-number { display: inline-flex; align-items: center; justify-content: center; width: 1.6rem; height: 1.6rem; border-radius: 999px; background: var(--ink); color: var(--paper); font-size: .8rem; line-height: 1; flex: none; }
.dr-figure-module .dr-fig { margin-top: .5rem; }
/* Declarative interactive signals (#38). Every panel is static first: with
   scripting off each frame stays in the reading order, and only the JS-only
   affordances (one active scenario/probe frame, the evidence drawer) collapse. */
.dr-signal { margin: 1.1rem 0 0; padding: .9rem 1rem; border: 1px solid var(--rule); border-radius: 12px; background: color-mix(in srgb, var(--surface) 55%, var(--paper)); font-family: var(--sans); }
.dr-signal-eyebrow { margin: 0 0 .45rem; color: var(--accent); font-size: .78rem; font-weight: 600; letter-spacing: .06em; text-transform: uppercase; }
.dr-signal-claim { margin: 0 0 .5rem; font-family: var(--serif); font-size: 1rem; line-height: 1.6; }
.dr-signal-excerpt { margin: .3rem 0 .6rem; padding-left: .8rem; border-left: 2px solid var(--accent); color: var(--muted); font-family: var(--serif); font-size: .95rem; line-height: 1.65; white-space: pre-line; }
.dr-signal-actions { display: flex; flex-wrap: wrap; gap: .4rem; align-items: center; }
.dr-signal-actions .dr-button, .dr-signal-controls .dr-button, .dr-signal-controls .dr-segment { min-height: 44px; }
.dr-signal-controls { display: flex; flex-wrap: wrap; gap: .35rem; align-items: center; margin: .35rem 0 .6rem; }
.dr-signal-status { color: var(--muted); font-size: .8rem; font-variant-numeric: tabular-nums; }
.dr-signal-jump { display: inline-flex; min-height: 44px; align-items: center; color: var(--accent); font-family: var(--sans); font-size: .85rem; text-decoration-color: color-mix(in srgb, var(--accent) 55%, transparent); }
[data-evidence-drawer][hidden] { display: none; }
.dr-fig .dr-fig-mark, .dr-fig .dr-fig-dot, .dr-fig .dr-hotspot { cursor: pointer; }
.dr-cross-highlight { outline: 2px solid var(--accent); outline-offset: 2px; }
svg .dr-cross-highlight { outline: none; filter: drop-shadow(0 0 2px var(--accent)); }
.dr-step-frames { margin: 0; padding: 0; list-style: none; display: grid; gap: .5rem; }
.dr-step-frame { padding: .6rem .75rem; border-left: 2px solid var(--rule); border-radius: 6px; background: var(--paper); }
.dr-js .dr-step-frame[data-step-active="true"] { border-left-color: var(--accent); background: color-mix(in srgb, var(--surface) 70%, var(--paper)); }
.dr-step-label { display: block; font-family: var(--sans); font-size: .95rem; font-weight: 600; }
.dr-step-claim { display: block; margin-top: .25rem; font-size: .85rem; color: var(--muted); }
.dr-signal-static { margin-top: .6rem; }
.dr-signal-static summary { display: flex; min-height: 44px; align-items: center; cursor: pointer; }
.dr-js .dr-signal-static { display: none; }
.dr-scenario-frames, .dr-probe-frames { display: grid; gap: .5rem; }
.dr-js .dr-scenario-frame[data-scenario-active="false"], .dr-js .dr-probe-frame[data-probe-active="false"] { display: none; }
.dr-scenario-value, .dr-probe-value { margin: 0 0 .3rem; font-size: 1.5rem; font-weight: 600; letter-spacing: -.01em; }
.dr-probe-unreported { color: var(--muted); font-size: 1rem; }
.dr-voice-list { margin: 0; padding: 0; list-style: none; display: grid; gap: .5rem; }
.dr-voice-item { padding: .5rem .7rem; border-radius: 8px; background: var(--paper); }
.dr-js .dr-voice-item[data-voice-active="false"] { display: none; }
.dr-voice-quote { margin: 0; font-family: var(--serif); font-size: .95rem; line-height: 1.6; }
.dr-signal-filter { margin: .75rem 0 0; }
.dr-signal-filter label { display: block; margin-bottom: .3rem; }
.dr-signal-filter input { width: 100%; min-height: 44px; padding: .55rem .7rem; border: 1px solid var(--rule); border-radius: 8px; background: var(--paper); color: var(--ink); }
.dr-fig-table th[data-sort-key] { height: 44px; padding-block: .85rem; cursor: pointer; }
.dr-fig-table th[data-sort-key]:focus-visible { outline: 3px solid var(--accent); outline-offset: 2px; }
.dr-predict-choices { display: flex; flex-wrap: wrap; gap: .35rem; margin-bottom: .6rem; }
.dr-predict-answer { margin-top: .7rem; padding-top: .7rem; border-top: 1px solid var(--rule); }
.dr-art-grid { pointer-events: none; }
@media (min-width: 600px) {
  .dr-fig-wide { display: block; }
  .dr-fig-narrow { display: none; }
}
@media (max-width: 600px) {
  .dr-topbar { flex-wrap: wrap; }
  .dr-language-switch { order: 3; width: 100%; justify-content: flex-end; }
  .dr-language-status { order: 4; width: 100%; text-align: right; }
  .dr-grid { grid-template-columns: minmax(0, 1fr); }
  .dr-row { flex-wrap: wrap; }
  .dr-chart svg { min-width: 45rem; }
  .dr-svg { min-width: var(--dr-svg-min-width, 0px); }
  .dr-chapter-nav { gap: .5rem; }
  .dr-chapter-nav button { padding-inline: .55rem; font-size: .8rem; }
}
@media (max-width: 480px) {
  body { font-size: 17px; line-height: 1.8; }
  .dr-document { width: calc(100% - 2rem); padding-top: .75rem; }
  .dr-module { margin-top: 2.25rem; }
  .dr-inline-module > .dr-module { padding: 1.15rem .95rem 1rem; }
  .dr-quote { padding-left: 1rem; }
  .dr-table { width: 100%; min-width: 0; }
  .dr-table-wide { min-width: 28rem; }
  .dr-table th, .dr-table td { padding: .6rem .4rem; }
  .dr-face-switch button, .dr-language-switch button { padding-inline: .65rem; }
}
@media print {
  *, *::before, *::after { -webkit-print-color-adjust: exact !important; print-color-adjust: exact !important; }
  .dr-fig-scroll { overflow: visible; }
  .dr-fig-scroll svg { min-width: 0 !important; }
  .dr-hotspot { border-color: #fff; }
  :root, html, body { background: #fff; }
  .dr-document { width: 100%; max-width: none; padding: 0; }
  .dr-topbar, .dr-back-genui, .dr-chapter-nav, .dr-island-controls, .dr-image-lightbox { display: none !important; }
  .dr-face, .dr-orig, .dr-translated, article.dr-chapter[data-chapter] { display: block !important; }
  article.dr-chapter[data-chapter][hidden] { display: block !important; }
  .dr-js[data-face="inline"] .dr-inline-module,
  .dr-js[data-face="hybrid"] .dr-inline-module,
  .dr-js[data-face="hybrid"] .dr-hybrid-hero,
  .dr-js[data-face="inline"] .dr-sec-prose > .dr-translated > :not(h1),
  .dr-js[data-face="inline"] .dr-sec-prose > .dr-orig > .dr-orig-full > :not(h1),
  .dr-js[data-face="inline"] .dr-sec-prose > :not(h1):not(.dr-translated):not(.dr-orig),
  .dr-js[data-face="hybrid"] .dr-sec-prose > .dr-translated > :not(h1),
  .dr-js[data-face="hybrid"] .dr-sec-prose > .dr-orig > .dr-orig-full > :not(h1),
  .dr-js[data-face="hybrid"] .dr-sec-prose > :not(h1):not(.dr-translated):not(.dr-orig) { display: revert !important; }
  .dr-layout-margin, .dr-layout-split, .dr-layout-steps { display: block; }
  .dr-layout-spread { margin-inline: 0; }
  .dr-layout-stage { position: static; }
  .dr-layout { break-inside: auto; }
  .dr-module, .dr-quote, .dr-chart, .dr-table-wrap, figure, img, svg { break-inside: avoid; }
  .dr-table-wrap, .dr-chart, .dr-svg-frame { overflow-x: visible; }
  .dr-chart svg, .dr-svg { min-width: 0 !important; }
  img, .dr-chart svg, .dr-svg { max-width: 100% !important; height: auto !important; }
}
`

func renderDocument(title, body string) string {
	return renderDocumentWithCSP(title, body, contentSecurityPolicy)
}

func renderDocumentWithCSP(title, body, csp string) string {
	return "<!doctype html>\n<html lang=\"en\">\n<head>\n<meta charset=\"utf-8\">\n<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n<meta http-equiv=\"Content-Security-Policy\" content=\"" + csp + "\">\n<title>" + html.EscapeString(title) + "</title>\n<style>" + documentCSS + "</style>\n</head>\n<body>\n<main class=\"dr-document\">\n" + body + "</main>\n</body>\n</html>\n"
}
