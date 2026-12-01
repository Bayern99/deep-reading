package export

// readerBrowserHarness is development-only CDP verification code. It is never
// embedded in an exported reader; runtimeJS remains the only export script.
const readerBrowserHarness = `import { spawn } from 'node:child_process';
import { mkdtempSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { pathToFileURL } from 'node:url';

const [chrome, htmlPath, inlinePath, hybridPath, frenchPath, widePath, noJSPath, interactivePath] = process.argv.slice(2);
if (!chrome || !htmlPath || !inlinePath || !hybridPath || !frenchPath || !widePath || !noJSPath || !interactivePath) throw new Error('usage: reader_runtime_browser_test.mjs <chrome> <reader.html> <inline.html> <hybrid.html> <french.html> <wide.html> <nojs.html> <interactive.html>');
const profile = mkdtempSync(join(tmpdir(), 'deepread-chrome-'));
const browser = spawn(chrome, [
  '--headless=new', '--disable-gpu', '--no-sandbox', '--no-first-run',
  '--disable-background-networking', '--disable-component-update',
  '--remote-debugging-port=0', '--user-data-dir=' + profile, 'about:blank',
], { stdio: ['ignore', 'ignore', 'pipe'] });
let browserLog = '';
const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
const port = await new Promise((resolve, reject) => {
  const timer = setTimeout(() => reject(new Error('Chrome did not expose CDP:\n' + browserLog)), 15000);
  browser.stderr.on('data', (chunk) => {
    browserLog += chunk.toString();
    const match = browserLog.match(/DevTools listening on ws:\/\/127\.0\.0\.1:(\d+)/);
    if (match) { clearTimeout(timer); resolve(Number(match[1])); }
  });
  browser.once('error', (error) => { clearTimeout(timer); reject(error); });
  browser.once('exit', (code) => { clearTimeout(timer); reject(new Error('Chrome exited early (' + code + '):\n' + browserLog)); });
});

let ws;
try {
  const pages = await (await fetch('http://127.0.0.1:' + port + '/json/list')).json();
  const page = pages.find((entry) => entry.type === 'page');
  if (!page) throw new Error('No Chrome page target');
  ws = new WebSocket(page.webSocketDebuggerUrl);
  await new Promise((resolve, reject) => {
    ws.addEventListener('open', resolve, { once: true });
    ws.addEventListener('error', reject, { once: true });
  });
  let sequence = 0;
  const pending = new Map();
  const listeners = new Map();
  ws.addEventListener('message', (event) => {
    const message = JSON.parse(event.data);
    if (message.id) {
      const request = pending.get(message.id);
      if (!request) return;
      pending.delete(message.id);
      clearTimeout(request.timer);
      if (message.error) request.reject(new Error(request.method + ': ' + message.error.message));
      else request.resolve(message.result || {});
      return;
    }
    const callbacks = listeners.get(message.method);
    if (callbacks) callbacks.forEach((callback) => callback(message.params || {}));
  });
  function send(method, params = {}) {
    return new Promise((resolve, reject) => {
      const id = ++sequence;
      const timer = setTimeout(() => { pending.delete(id); reject(new Error('CDP timeout: ' + method)); }, 15000);
      pending.set(id, { resolve, reject, timer, method });
      ws.send(JSON.stringify({ id, method, params }));
    });
  }
  function waitEvent(method) {
    return new Promise((resolve, reject) => {
      const timer = setTimeout(() => { reject(new Error('event timeout: ' + method)); }, 15000);
      const callback = (params) => {
        clearTimeout(timer);
        listeners.set(method, (listeners.get(method) || []).filter((entry) => entry !== callback));
        resolve(params);
      };
      listeners.set(method, [...(listeners.get(method) || []), callback]);
    });
  }
  async function evaluate(expression) {
    const result = await send('Runtime.evaluate', { expression, awaitPromise: true, returnByValue: true, userGesture: true });
    if (result.exceptionDetails) throw new Error('Evaluation failed: ' + JSON.stringify(result.exceptionDetails) + '\n' + expression);
    return result.result ? result.result.value : undefined;
  }
  async function assert(name, expression) {
    const value = await evaluate(expression);
    if (!value) throw new Error('Assertion failed: ' + name + '\n' + expression);
    console.log('ok - ' + name);
  }
  async function click(selector) {
    await evaluate('document.querySelector(' + JSON.stringify(selector) + ').click()');
    await sleep(90);
  }
  async function active(chapter, face) {
    await assert('active ' + chapter + '/' + face, "document.documentElement.getAttribute('data-active-chapter')===" + JSON.stringify(chapter) + " && document.documentElement.getAttribute('data-face')===" + JSON.stringify(face) + " && !document.querySelector('#" + chapter + "').hidden && document.querySelectorAll('article.dr-chapter[data-chapter]:not([hidden])').length===1");
  }
  async function hash(value) {
    await evaluate('location.hash=' + JSON.stringify(value));
    await sleep(160);
  }
  async function navigate(url) {
    const loaded = waitEvent('Page.loadEventFired');
    await send('Page.navigate', { url });
    await loaded;
    await sleep(160);
  }
  async function reload() {
    const loaded = waitEvent('Page.loadEventFired');
    await send('Page.reload', { ignoreCache: true });
    await loaded;
    await sleep(160);
  }
  async function toc(chapter) {
    await evaluate("document.querySelector('#dr-toc').open=true;document.querySelector('[data-chapter-link=\"" + chapter + "\"]').click()");
    await sleep(100);
  }
  async function historyBack() { await evaluate('history.back()'); await sleep(220); }
  async function historyForward() { await evaluate('history.forward()'); await sleep(220); }

  await send('Page.enable');
  await send('Runtime.enable');
  const url = pathToFileURL(htmlPath).href;
  await navigate(url);
  await active('c01', 'read');
  await assert('chapter enumeration excludes html', "document.querySelectorAll('article.dr-chapter[data-chapter]').length===3 && document.querySelectorAll('[data-chapter]').length===3 && !document.documentElement.hasAttribute('data-chapter')");
  await assert('first previous is disabled', "document.querySelector('#c01 [data-chapter-step=\"-1\"]').disabled");
  await assert('query-string id links are valid and repeated', "document.querySelectorAll('#c01 a[href=\"https://example.org/search?id=\"]').length===2");
  await evaluate("document.querySelector('#dr-toc').open=true");
  await assert('Section and SectionPath feed TOC groups', "[...document.querySelectorAll('[data-toc-group] > h2')].map(e=>e.textContent).join('|')==='Front matter|Analysis'");
  await evaluate("document.querySelector('#dr-toc').open=false");

  await click('#c01 [data-chapter-step="1"]'); await active('c02', 'genui');
  await click('#c02 [data-chapter-step="1"]'); await active('c03', 'genui');
  await assert('last next is disabled and adjacent titles exist', "document.querySelector('#c03 [data-chapter-step=\"1\"]').disabled && document.querySelector('#c03 [data-chapter-step=\"-1\"]').textContent.includes('第二章')");
  await click('#c03 [data-chapter-step="-1"]'); await active('c02', 'genui');
  await click('#c02 [data-chapter-step="-1"]'); await active('c01', 'read');

  await toc('c03'); await active('c03', 'genui');
  await assert('TOC closes after navigation', "!document.querySelector('#dr-toc').open && location.hash==='#c03'");
  await hash('#c02'); await active('c02', 'genui');
  await reload(); await active('c02', 'genui');
  await assert('reload canonicalizes initial history state', "history.state && history.state.drReader && history.state.chapter==='c02' && history.state.face==='genui' && history.state.hash==='#c02'");
  await hash('#c03-g-mod3'); await active('c03', 'genui');
  const blockID = await evaluate("document.querySelector('#c02 .dr-reading-block').id");
  const headingBlockID = await evaluate("document.querySelector('#c02 .dr-block-anchor').id");
  await hash('#' + blockID); await active('c02', 'read');
  await assert('block navigation restores focus after reveal', 'document.activeElement.id===' + JSON.stringify(blockID));

  await toc('c02'); await click('#c02 [data-chapter-step="1"]'); await active('c03', 'read');
  await historyBack(); await active('c02', 'read');
  await historyForward(); await active('c03', 'read');
  await historyBack(); await active('c02', 'read');

  await click('[data-face-target="genui"]'); await active('c02', 'genui');
  await click('#c02 [data-jump-target]'); await active('c02', 'read');
  await assert('citation return control appears', "!document.querySelector('[data-back-genui]').hidden");
  await historyBack(); await active('c02', 'genui');
  await assert('history Back restores GenUI and hides return control', "document.querySelector('[data-back-genui]').hidden && history.state.face==='genui'");
  await historyForward(); await active('c02', 'read');
  await assert('history Forward restores citation origin and return control', "!document.querySelector('[data-back-genui]').hidden && history.state.origin==='#c02-g-mod2'");
  await click('[data-language="original"]');
  await reload(); await active('c02', 'read');
  await assert('reload restores saved read/original state', "document.documentElement.getAttribute('data-lang-mode')==='original' && history.state.face==='read' && history.state.language==='original' && history.state.chapter==='c02'");
  await click('[data-language="translated"]');
  await click('#c02 [data-jump-target]');
  await click('#c02 .dr-reading-block [data-jump-genui]'); await active('c02', 'genui');
  await assert('same-chapter paragraph back-link clears return control', "document.querySelector('[data-back-genui]').hidden && location.hash==='#c02-g-mod2'");

  await toc('c01'); await active('c01', 'read');
  await click('[data-face-target="genui"]'); await active('c01', 'read');
  await assert('empty GenUI chapter keeps readable content', "getComputedStyle(document.querySelector('#c01 [data-face-panel=\"read\"]')).display!=='none' && document.querySelector('#c01 [data-face-panel=\"read\"]').textContent.trim().length>0 && !document.querySelector('#c01 [data-face-panel=\"genui\"]')");
  await click('#c01 [data-chapter-step="1"]'); await active('c02', 'genui');

  await assert('all live DOM ids are globally unique', "(()=>{const ids=[...document.querySelectorAll('[id]')].map(e=>e.id);return new Set(ids).size===ids.length;})()");
  for (const chapter of ['c02', 'c03']) {
    await toc(chapter);
    await assert(chapter + ' popover is isolated', "(()=>{const button=document.querySelector('#" + chapter + " .dr-popover-trigger');const target=document.getElementById(button.getAttribute('popovertarget'));if(!target||target.closest('article.dr-chapter').id!=='" + chapter + "'||!target.id.startsWith('" + chapter + "-popover-'))return false;target.showPopover();const open=target.matches(':popover-open');target.hidePopover();return open;})()");
  }
  await toc('c02');
  await evaluate("document.querySelector('#c02 .dr-source-chip-wrap .dr-preview-button').scrollIntoView({block:'center',behavior:'instant'})");
  await sleep(80);
  await click('#c02 .dr-source-chip-wrap .dr-preview-button');
  await assert('Chrome popover aligns near its trigger', "(()=>{const trigger=document.querySelector('#c02 .dr-source-chip-wrap .dr-preview-button');const popover=document.getElementById(trigger.getAttribute('popovertarget'));if(!popover.matches(':popover-open'))return false;const a=trigger.getBoundingClientRect(),b=popover.getBoundingClientRect(),expectedLeft=Math.max(8,Math.min(a.left,innerWidth-b.width-8));return Math.abs(b.left-expectedLeft)<2 && Math.min(Math.abs(b.top-a.bottom),Math.abs(a.top-b.bottom))<12;})()");
  await click('#c02 .dr-source-chip-wrap .dr-preview-button');

  await click('#c02 [data-jump-target]'); await active('c02', 'read');
  await click('[data-face-target="genui"]');
  await assert('manual GenUI switch clears return control', "document.querySelector('[data-back-genui]').hidden");
  await click('#c02 [data-jump-target]'); await click('#c02 [data-chapter-step="1"]'); await active('c03', 'read');
  await assert('chapter navigation clears return control', "document.querySelector('[data-back-genui]').hidden");
  await click('#c03 [data-chapter-step="-1"]'); await click('#c02 [data-jump-target]');
  await toc('c03');
  await assert('TOC navigation clears return control', "document.querySelector('[data-back-genui]').hidden");
  await click('#c03 [data-chapter-step="-1"]'); await click('#c02 [data-jump-target]');
  await hash('#c03');
  await assert('hashchange navigation clears return control', "document.querySelector('[data-back-genui]').hidden");
  await click('#c03 [data-chapter-step="-1"]'); await click('#c02 [data-jump-target]');
  await click('[data-back-genui]'); await active('c02', 'genui');
  await assert('return restores module and cleans itself', "document.querySelector('[data-back-genui]').hidden && location.hash==='#c02-g-mod2'");

  await evaluate("Object.defineProperty(navigator,'clipboard',{configurable:true,value:{writeText:()=>Promise.resolve()}})");
  const shortcode = await evaluate("document.querySelector('#c02 [data-copy-code]').getAttribute('data-copy-code')");
  await evaluate("(()=>{const b=document.querySelector('#c02 [data-copy-code]');for(let i=0;i<5;i++)b.click();})()");
  await sleep(60);
  await assert('rapid copy preserves exact shortcode DOM', "document.querySelector('#c02 [data-copy-code] code.dr-shortcode').textContent===" + JSON.stringify(shortcode) + " && document.querySelector('#c02 [data-copy-status]').textContent==='已复制'");

  await evaluate("document.querySelector('#dr-toc').open=true");
  await sleep(40);
  await evaluate("(()=>{const input=document.querySelector('[data-toc-search]');input.value='第三';input.dispatchEvent(new Event('input',{bubbles:true}));})()");
  await assert('TOC searches localized titles and hides empty groups', "(()=>{const visible=[...document.querySelectorAll('#dr-toc [data-chapter-link]')].filter(a=>!a.hidden);return visible.length===1&&visible[0].getAttribute('data-chapter-link')==='c03'&&document.querySelector('[data-toc-count]').textContent.trim()==='1 / 3';})()");
  await assert('issue map entrance groups chapters and keeps working links', "(()=>{const map=document.querySelector('#dr-issue-map');if(!map)return true;const links=[...map.querySelectorAll('[data-chapter-link]')];return links.length===document.querySelectorAll('article.dr-chapter[data-chapter]').length&&links.every(a=>a.getAttribute('href')==='#'+a.getAttribute('data-chapter-link'));})()");
  await evaluate("document.querySelector('[data-toc-search]').dispatchEvent(new KeyboardEvent('keydown',{key:'Escape',bubbles:true}))");
  await assert('Escape dismisses TOC', "!document.querySelector('#dr-toc').open");
  await evaluate("document.querySelector('#dr-toc').open=true");
  await sleep(30);
  await evaluate("document.querySelector('.dr-book-header h1').click()");
  await assert('outside click dismisses TOC', "!document.querySelector('#dr-toc').open");

  await toc('c02'); await click('[data-language="original"]');
  await assert('language toggle updates GenUI status, TOC, and original preview', "document.documentElement.getAttribute('data-lang-mode')==='original' && document.querySelector('[data-chapter-link=\"c02\"] [data-toc-title]').textContent==='Second' && document.querySelector('[data-language-status]').textContent.includes('EN') && getComputedStyle(document.querySelector('#c02 .dr-source-popover .dr-orig')).display!=='none' && getComputedStyle(document.querySelector('#c02 .dr-source-popover .dr-translated')).display==='none'");
  await click('[data-language="translated"]');
  await assert('translated GenUI preview and TOC are synchronized', "document.querySelector('[data-chapter-link=\"c02\"] [data-toc-title]').textContent==='第二章' && getComputedStyle(document.querySelector('#c02 .dr-source-popover .dr-orig')).display==='none' && getComputedStyle(document.querySelector('#c02 .dr-source-popover .dr-translated')).display!=='none'");
  await click('[data-language="bilingual"]');
  await assert('bilingual GenUI preview has both branches', "getComputedStyle(document.querySelector('#c02 .dr-source-popover .dr-orig')).display!=='none' && getComputedStyle(document.querySelector('#c02 .dr-source-popover .dr-translated')).display!=='none' && document.querySelector('[data-chapter-link=\"c02\"] [data-toc-title]').textContent.includes('Second')");

  const citedLogicalIDs = await evaluate("[...document.querySelectorAll('#c02 [data-jump-block]')].map(a=>a.getAttribute('data-jump-block'))");
  await assert('all three cited paragraphs have independent controls', String(citedLogicalIDs.length)+'===3 && '+String(new Set(citedLogicalIDs).size)+'===3');
  for (const mode of ['translated', 'original', 'bilingual']) {
    await click('[data-language="' + mode + '"]');
    for (let index=0; index<citedLogicalIDs.length; index++) {
      await assert(mode + ' localized preview ' + (index+1), "(()=>{const popover=document.querySelectorAll('#c02 .dr-source-popover')[" + index + "],translated=popover.querySelector('.dr-translated'),original=popover.querySelector('.dr-orig'),mode=document.documentElement.getAttribute('data-lang-mode');return translated.textContent.includes('中文：') && original.textContent.includes('citation evidence') && getComputedStyle(mode==='original'?original:translated).display!=='none';})()");
      await evaluate("document.querySelectorAll('#c02 [data-jump-block]')[" + index + "].click()");
      await sleep(110);
      await active('c02', 'read');
      const physicalID = (mode==='original'?'c02-orig-':'c02-') + citedLogicalIDs[index];
      await assert(mode + ' exact visible citation target ' + (index+1), "location.hash==='" + '#' + physicalID + "' && document.getElementById('" + physicalID + "').getClientRects().length>0 && document.getElementById('" + physicalID + "').classList.contains('dr-highlight')");
      await click('[data-back-genui]');
      await active('c02', 'genui');
      await assert(mode + ' citation returns to exact module ' + (index+1), "location.hash==='#c02-g-mod2' && document.querySelector('[data-back-genui]').hidden");
    }
  }

  await toc('c03'); await click('[data-face-target="read"]');
  await click('#c03 .dr-face-read img');
  await assert('real image opens native dialog with same source', "(()=>{const source=document.querySelector('#c03 .dr-face-read img');const dialog=document.querySelector('#dr-image-lightbox');return dialog.open && dialog.querySelector('[data-lightbox-image]').src===source.src;})()");
  await click('[data-dialog-close]');
  await assert('lightbox close button works', "!document.querySelector('#dr-image-lightbox').open");
  await click('#c03 .dr-face-read img');
  await evaluate("document.querySelector('#dr-image-lightbox').dispatchEvent(new MouseEvent('click',{bubbles:true}))");
  await assert('lightbox backdrop click works', "!document.querySelector('#dr-image-lightbox').open");
  await click('#c03 .dr-face-read img');
  await send('Input.dispatchKeyEvent', { type: 'keyDown', key: 'Escape', code: 'Escape', windowsVirtualKeyCode: 27 });
  await send('Input.dispatchKeyEvent', { type: 'keyUp', key: 'Escape', code: 'Escape', windowsVirtualKeyCode: 27 });
  await sleep(80);
  await assert('Escape closes native lightbox', "!document.querySelector('#dr-image-lightbox').open");

  await send('Emulation.setDeviceMetricsOverride', { width: 390, height: 844, deviceScaleFactor: 1, mobile: true });
  await toc('c02'); await click('[data-face-target="genui"]');
  await assert('390px chart remains legible through horizontal overflow', "(()=>{const chart=document.querySelector('#c02 .dr-chart');const svg=chart.querySelector('svg');const scale=svg.getBoundingClientRect().width/600;const tick=parseFloat(svg.querySelector('.dr-chart-data-label').getAttribute('font-size'));return chart.clientWidth<=390 && svg.getBoundingClientRect().width>=700 && chart.scrollWidth>=svg.getBoundingClientRect().width && tick*scale>=12;})()");
  for (const chapter of ['c01', 'c02', 'c03']) {
    await toc(chapter);
    await assert(chapter + ' has a visible non-empty reading face', "(()=>{const article=document.querySelector('#" + chapter + "');const face=document.documentElement.getAttribute('data-face');const panel=article.querySelector('[data-face-panel=\"'+face+'\"]');return panel && getComputedStyle(panel).display!=='none' && (panel.textContent.trim().length>0 || panel.querySelector('img,svg'));})()");
  }

  await send('Emulation.clearDeviceMetricsOverride');
  for (const item of [{ name: 'inline', path: inlinePath }, { name: 'hybrid', path: hybridPath }]) {
    await navigate(pathToFileURL(item.path).href);
    await active('c01', item.name);
    await toc('c02');
    await assert(item.name + ' preserves its exported layout', "document.documentElement.getAttribute('data-face')==='" + item.name + "' && document.documentElement.getAttribute('data-inline-view')==='mixed'");
    await assert(item.name + ' mixed view shows prose and modules', "document.querySelector('#c02 .dr-sec-prose .dr-reading-block').getClientRects().length>0 && document.querySelector('#c02 .dr-module').getClientRects().length>0");
    await click('[data-inline-view-target="prose"]');
    await assert(item.name + ' prose view hides modules without changing layout', "document.documentElement.getAttribute('data-face')==='" + item.name + "' && document.documentElement.getAttribute('data-inline-view')==='prose' && document.querySelector('#c02 .dr-sec-prose .dr-reading-block').getClientRects().length>0 && document.querySelector('#c02 .dr-module').getClientRects().length===0");
    await click('[data-inline-view-target="genui"]');
    await assert(item.name + ' GenUI view hides prose without changing layout', "document.documentElement.getAttribute('data-face')==='" + item.name + "' && document.documentElement.getAttribute('data-inline-view')==='genui' && document.querySelector('#c02 .dr-module').getClientRects().length>0 && document.querySelector('#c02 .dr-sec-prose .dr-reading-block').getClientRects().length===0");
    await send('Emulation.setEmulatedMedia', { media: 'print' });
    await assert(item.name + ' print in GenUI view reveals all prose images and charts', "(()=>{const images=[...document.querySelectorAll('.dr-sec-prose img')],chart=document.querySelector('#c02 .dr-chart svg');return images.length===4&&images.every(img=>img.getClientRects().length>0&&img.getBoundingClientRect().width>0)&&chart.getClientRects().length>0&&chart.getBoundingClientRect().width>0;})()");
    await send('Emulation.setEmulatedMedia', { media: '' });
    await click('[data-inline-view-target="prose"]');
    await send('Emulation.setEmulatedMedia', { media: 'print' });
    await assert(item.name + ' print in prose view reveals GenUI modules and charts', "(()=>{const module=document.querySelector('#c02 .dr-module'),chart=document.querySelector('#c02 .dr-chart svg');return module.getClientRects().length>0&&chart.getClientRects().length>0&&chart.getBoundingClientRect().width>0&&[...document.querySelectorAll('.dr-sec-prose img')].every(img=>img.getBoundingClientRect().width>0);})()");
    await send('Emulation.setEmulatedMedia', { media: '' });
    await click('[data-inline-view-target="genui"]');
    await hash('#' + headingBlockID);
    await assert(item.name + ' heading block anchor reveals hidden prose on navigation', "document.documentElement.getAttribute('data-inline-view')==='prose' && document.getElementById(" + JSON.stringify(headingBlockID) + ").getClientRects().length>0");
    await click('[data-inline-view-target="genui"]');
    await reload();
    await assert(item.name + ' heading block anchor reveals hidden prose after reload', "location.hash===" + JSON.stringify('#' + headingBlockID) + " && document.documentElement.getAttribute('data-inline-view')==='prose' && document.getElementById(" + JSON.stringify(headingBlockID) + ").getClientRects().length>0");
    await hash('#' + blockID);
    await assert(item.name + ' prose citation hash reveals its hidden target', "document.documentElement.getAttribute('data-inline-view')==='prose' && document.getElementById(" + JSON.stringify(blockID) + ").getClientRects().length>0");
    await click('[data-inline-view-target="mixed"]');
    await click('#c02 [data-jump-target]');
    await assert(item.name + ' citation click reveals prose and return control', "document.documentElement.getAttribute('data-inline-view')==='prose' && !document.querySelector('[data-back-genui]').hidden");
    await click('#c02 .dr-reading-block [data-jump-genui]');
    await assert(item.name + ' same-chapter back-link reveals module and hides return', "document.documentElement.getAttribute('data-inline-view')==='mixed' && document.querySelector('#c02 .dr-module').getClientRects().length>0 && document.querySelector('[data-back-genui]').hidden");
  }

  await navigate(pathToFileURL(frenchPath).href);
  await assert('French controls and initial status use reading contract languages', "document.documentElement.lang==='fr' && document.querySelector('[data-language=\"translated\"]').textContent==='FR' && document.querySelector('[data-language=\"original\"]').textContent==='EN' && document.querySelector('[data-language=\"bilingual\"]').textContent==='FR / EN' && document.querySelector('[data-language-status]').textContent==='预览语言：FR'");
  await click('[data-language="original"]');
  await assert('French original status is EN', "document.querySelector('[data-language-status]').textContent==='预览语言：EN'");
  await click('[data-language="bilingual"]');
  await assert('French bilingual status is language-derived', "document.querySelector('[data-language-status]').textContent==='预览语言：FR / EN'");
  await click('[data-language="translated"]');
  await assert('French translated status is FR', "document.querySelector('[data-language-status]').textContent==='预览语言：FR'");

  await navigate(pathToFileURL(interactivePath).href);
  await click('.dr-island [data-control][data-value-index="1"]');
  await assert('interactive island enters alternate state', "document.querySelector('.dr-island').getAttribute('data-state')==='1' && !document.querySelector('.dr-island-output img')");
  await click('.dr-island [data-control][data-value-index="0"]');
  await evaluate("(()=>{const img=document.querySelector('.dr-island-output img');return img.complete?true:new Promise(resolve=>{img.addEventListener('load',resolve,{once:true});img.addEventListener('error',resolve,{once:true});});})()");
  await assert('island 0-1-0 restores cached image payload', "(()=>{const img=document.querySelector('.dr-island-output img');return document.querySelector('.dr-island').getAttribute('data-state')==='0'&&img&&img.getAttribute('src').startsWith('data:image/png;base64,')&&img.naturalWidth===1;})()");
  await evaluate("document.querySelector('.dr-island-output .dr-popover-trigger').scrollIntoView({block:'center',behavior:'instant'})");
  await click('.dr-island-output .dr-popover-trigger');
  await assert('delegated popover aligns after island replacement', "(()=>{const trigger=document.querySelector('.dr-island-output .dr-popover-trigger'),popover=document.getElementById(trigger.getAttribute('popovertarget'));if(!popover.matches(':popover-open'))return false;const a=trigger.getBoundingClientRect(),b=popover.getBoundingClientRect(),expectedLeft=Math.max(8,Math.min(a.left,innerWidth-b.width-8));return Math.abs(b.left-expectedLeft)<2&&Math.min(Math.abs(b.top-a.bottom),Math.abs(a.top-b.bottom))<12;})()");
  await click('.dr-island-output .dr-popover-trigger');
  await click('.dr-island-output img');
  await assert('restored island image fills the lightbox', "(()=>{const source=document.querySelector('.dr-island-output img'),dialog=document.querySelector('#dr-image-lightbox'),image=dialog.querySelector('[data-lightbox-image]');return dialog.open&&image.src===source.src&&image.naturalWidth===1;})()");
  await click('[data-dialog-close]');

  await navigate(pathToFileURL(noJSPath).href);
  await assert('no-js Chrome keeps links chapters and direct images usable', "!document.querySelector('script') && document.querySelectorAll('#c01 a[href=\"https://example.org/search?id=\"]').length===2 && document.querySelectorAll('article.dr-chapter:not([hidden])').length===3 && [...document.querySelectorAll('article img')].every(i=>i.getAttribute('src').startsWith('data:image/png;base64,')) && !document.querySelector('#dr-image-lightbox')");

  await navigate(pathToFileURL(widePath).href);
  await evaluate("Promise.all([...document.querySelectorAll('article img')].map(img=>img.complete?true:new Promise(resolve=>{img.addEventListener('load',resolve,{once:true});img.addEventListener('error',resolve,{once:true});})))");
  await assert('12 repeated images hydrate as 12 real saveable img elements', "(()=>{const images=[...document.querySelectorAll('article img')];return images.length===12 && images.every(i=>i.getAttribute('src').startsWith('data:image/png;base64,')&&i.naturalWidth===1600) && new Set(images.map(i=>i.src)).size===1;})()");
  await send('Emulation.setDeviceMetricsOverride', { width: 390, height: 844, deviceScaleFactor: 1, mobile: true });
  await sleep(100);
  const inlineWidth = await evaluate("document.querySelector('article img').getBoundingClientRect().width");
  await click('article img');
  await assert('mobile lightbox starts fitted', "document.querySelector('#dr-image-lightbox').open && document.querySelector('[data-lightbox-image]').getBoundingClientRect().width<=" + inlineWidth);
  await click('[data-lightbox-zoom]');
  await assert('390px lightbox 1:1 zoom magnifies and pans a 1600px figure', "(()=>{const image=document.querySelector('[data-lightbox-image]'),viewport=document.querySelector('[data-lightbox-viewport]');return image.getBoundingClientRect().width===1600 && image.getBoundingClientRect().width>" + inlineWidth + " && viewport.scrollWidth>=1600 && viewport.clientWidth<1600 && document.querySelector('[data-lightbox-zoom]').textContent==='适配屏幕';})()");

  console.log('READER_BROWSER_OK');
} finally {
  if (ws) ws.close();
  browser.kill('SIGTERM');
  await sleep(100);
  rmSync(profile, { recursive: true, force: true });
}
`
