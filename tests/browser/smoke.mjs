// UI smoke tests that are not one-operation equivalences: live updates from a second
// client, stale revisions, invalid edits, shortcuts, the narrow touch layout and a
// medium-size project under UI load. Writes /tmp/nm-smoke/smoke-report.json.
//
//   NM=/path/to/noisemachine node smoke.mjs
import fs from 'node:fs';
import path from 'node:path';
import { nm, serve, browser, sleep, step, view, state, rev, typeInto } from './lib.mjs';

const ROOT = '/tmp/nm-smoke';
fs.rmSync(ROOT, { recursive: true, force: true });
fs.mkdirSync(ROOT, { recursive: true });
const checks = [];
const uiActs = [];
let failed = 0;
const check = (name, ok, detail) => { checks.push({ name, ok: !!ok, detail }); if (!ok) failed++; console.log(`${ok ? 'ok  ' : 'FAIL'} ${name}${detail !== undefined ? '  ' + JSON.stringify(detail) : ''}`); };
const toasts = page => page.$$eval('#toasts .nm-toast', ts => ts.map(t => [t.dataset.tone, t.textContent]));

// ---- small project for behaviour checks ----
const S1 = path.join(ROOT, 'small');
await nm(['init', S1, '--name', 'Smoke']);
const q = (dir, ...a) => nm(['--local', '-C', dir, '-q', ...a]);
await q(S1, 'track', 'add', '--instrument', 'drums', '--name', 'Drums');
await q(S1, 'clip', 'add', '--track', 't1', '--start', '0', '--length', '8');
await q(S1, 'pattern', 'generate', '--clip', 'c1', '--style', 'four-floor', '--bars', '2');
await q(S1, 'track', 'add', '--instrument', 'keys', '--name', 'Keys');
await q(S1, 'clip', 'add', '--track', 't2', '--start', '0', '--length', '4');

let port = 7700 + Math.floor(Math.random() * 80);
let srv = await serve(S1, port);
let br = await browser({ width: 1366, height: 900 });
let page = br.page;
try {
  await page.goto(srv.url, { waitUntil: 'load' });
  await page.waitForFunction(() => window.nm && window.nm.S.p);
  await sleep(300);

  // 1. a second client (the CLI, through the running server) changes the song; the UI follows live
  const t0 = Date.now();
  await nm(['-C', S1, '-q', 'project', 'set', '--tempo', '97']);
  await page.waitForFunction(() => window.nm.S.p.tempo === 97 && document.getElementById('tempo').value === '97', { timeout: 5000 });
  check('UI shows a CLI edit without reload', true, { ms: Date.now() - t0 });

  // 2. stale revision: the UI acts on an old revision, gets a conflict, shows the latest state, and a retry works
  const r0 = await rev(page);
  await page.evaluate(() => { window.nm.api.revision = 1; });
  await page.click('.nm-thead[data-id="t1"] button[title="Mute"]');
  await sleep(600);
  const tt = await toasts(page);
  const p1 = await state(page);
  check('stale revision is refused with a plain message', tt.some(([tone, m]) => tone === 'warn' && /changed in another window/.test(m)) && p1.tracks[0].mute === false && p1.revision === r0, { toasts: tt.map(x => x[1]) });
  await step(page, 'retry mute', () => page.click('.nm-thead[data-id="t1"] button[title="Mute"]'));
  check('retry after the conflict lands', (await state(page)).tracks[0].mute === true);

  // 3. invalid edits are refused, explained, and leave the project unchanged
  const r1 = await rev(page);
  const tempo = await page.$('#tempo');
  await typeInto(page, tempo, 5000);
  await sleep(700);
  const t2 = await toasts(page);
  check('tempo 5000 is refused with a reason', (await rev(page)) === r1 && (await state(page)).tempo === 97 && t2.some(([tone, m]) => tone === 'error' && /tempo/i.test(m)), { toast: t2.filter(x => x[0] === 'error').map(x => x[1]).slice(-1) });
  check('the field shows the real tempo again', await page.$eval('#tempo', e => e.value) === '97', await page.$eval('#tempo', e => e.value));

  // 4. shortcuts
  await page.evaluate(() => document.activeElement && document.activeElement.blur());
  const views = [];
  for (const k of ['2', '3', '4', '5', '6', '1']) { await page.keyboard.press(k); await sleep(80); views.push(await page.evaluate(() => window.nm.S.view)); }
  check('number keys switch views', views.join(',') === 'editor,capture,mixer,export,library,arrange', views);
  await view(page, 'capture');
  await page.select('#cap-form [name=quant]', '0.5');
  await page.click('#cap-form [name=keysnap]');
  await page.click('#cap-form [name=droplow]');
  await page.select('#cap-form [name=preset]', 'lead/saw-lead');
  await view(page, 'arrange');
  await view(page, 'capture');
  const draft = await page.$eval('#cap-form', f => {
    const { quant, keysnap, droplow, preset } = f.elements;
    return [quant.value, keysnap.checked, droplow.checked, preset.value];
  });
  check('Capture settings survive a redraw', JSON.stringify(draft) === JSON.stringify(['0.5', true, true, 'lead/saw-lead']), draft);
  await view(page, 'arrange');
  await page.keyboard.press('?'); await sleep(100);
  check('? opens the shortcut help', await page.$eval('#help', d => d.open));
  await page.keyboard.press('Escape'); await sleep(100);
  const before = await page.evaluate(() => globalThis.__nmActs.length);
  await page.keyboard.press(' '); await sleep(1500);
  await page.keyboard.press(' '); await sleep(400);
  const acts = await page.evaluate(n => globalThis.__nmActs.slice(n), before);
  check('Space plays and stops', acts.some(a => a[0] === 'shortcut:space' && a[1] === 'playback.play' && a[2]) && acts.some(a => a[0] === 'shortcut:space' && a[1] === 'playback.stop' && a[2]), acts);
  const errs = br.errors.filter(e => !/CommandError|400 \(Bad Request\)|409 \(Conflict\)/.test(e));
  check('no unexpected page errors', errs.length === 0, errs);
} catch (e) { check('small project checks ran', false, String(e.stack || e)); }
uiActs.push(...await page.evaluate(() => globalThis.__nmActs || []).catch(() => [])); await br.b.close(); await srv.stop();

// ---- MIDI keyboard step input, with a simulated Web MIDI device ----
// No MIDI hardware exists on the test machine, so the browser's MIDI access is
// replaced by a fake input that sends note-on messages; the UI code path from
// the message onward is the real one.
port++;
srv = await serve(S1, port);
br = await browser({ width: 1366, height: 900 });
page = br.page;
try {
  await page.evaluateOnNewDocument(() => {
    const input = { id: 'fake-1', name: 'Simulated keyboard', onmidimessage: null };
    window.__fakeMidi = input;
    navigator.requestMIDIAccess = async () => ({ inputs: new Map([[input.id, input]]), outputs: new Map(), onstatechange: null });
  });
  await page.goto(srv.url, { waitUntil: 'load' });
  await page.waitForFunction(() => window.nm && window.nm.S.p);
  await page.click('.nm-clip[data-id="c2"]', { count: 2 });
  await page.waitForFunction(() => window.nm.S.view === 'editor');
  await page.evaluate(() => { window.nm.S.cursor = 0; window.nm.S.grid = 0.5; });
  await page.evaluate(() => [...document.querySelectorAll('#v-editor button')].find(b => b.textContent.trim() === 'MIDI in').click());
  await page.waitForFunction(() => /Listening to Simulated keyboard/.test(document.getElementById('v-editor').textContent));
  const send = (bytes) => page.evaluate(b => window.__fakeMidi.onmidimessage({ data: new Uint8Array(b) }), bytes);
  await step(page, 'chord', async () => { await send([0x90, 60, 100]); await send([0x90, 64, 90]); await send([0x90, 67, 80]); });
  await send([0x80, 60, 0]); // note-off is ignored
  await step(page, 'single', () => send([0x90, 62, 127]));
  const notes = (await state(page)).tracks[1].clips[0].notes.map(n => [n.pitch, n.start, n.length, n.velocity]).sort((a, b) => a[1] - b[1] || a[0] - b[0]);
  const want = [[60, 0, 0.5, 0.787], [64, 0, 0.5, 0.709], [67, 0, 0.5, 0.63], [62, 0.5, 0.5, 1]];
  const acts = await page.evaluate(() => globalThis.__nmActs.filter(a => a[0] === 'midi:step-input'));
  check('MIDI step input: chord then a note land at the playhead (simulated device)', JSON.stringify(notes) === JSON.stringify(want) && acts.length === 2 && acts.every(a => a[1] === 'note.add' && a[2]), { notes, acts });
} catch (e) { check('MIDI step input check ran', false, String(e.stack || e)); }
uiActs.push(...await page.evaluate(() => globalThis.__nmActs || []).catch(() => [])); await br.b.close(); await srv.stop();

// ---- narrow touch layout (phone-size viewport, touch input) ----
port++;
srv = await serve(S1, port);
br = await browser({ width: 390, height: 844, mobile: true });
page = br.page;
try {
  await page.goto(srv.url, { waitUntil: 'load' });
  await page.waitForFunction(() => window.nm && window.nm.S.p);
  await sleep(400);
  const overflow = await page.evaluate(() => ({ sw: document.documentElement.scrollWidth, w: innerWidth }));
  check('narrow: no sideways page scroll', overflow.sw <= overflow.w + 1, overflow);
  const small = await page.evaluate(() => [...document.querySelectorAll('button, select, input:not([type=hidden]), [role=tab]')]
    .filter(e => e.offsetParent !== null).map(e => { const r = e.getBoundingClientRect(); return [e.getAttribute('aria-label') || e.title || e.textContent.trim().slice(0, 16) || e.id, Math.round(r.width), Math.round(r.height)]; })
    .filter(([, w, h]) => w < 32 || h < 32));
  check('narrow: visible controls are at least 32 px', small.length === 0, small.slice(0, 8));
  await page.tap('.nm-clip[data-id="c1"]'); await sleep(150);
  await page.tap('[data-view="inspector"]'); await sleep(200);
  const sheet = await page.evaluate(() => { const i = document.getElementById('inspector'); const r = i.getBoundingClientRect(); return { show: document.body.classList.contains('nm-show-inspector'), top: Math.round(r.top), h: Math.round(r.height), vis: r.height > 0 && r.top < innerHeight }; });
  check('narrow: Inspect opens the inspector as a sheet', sheet.show && sheet.vis, sheet);
  await page.tap('[data-view="inspector"]'); await sleep(150);
  await page.tap('[data-view="editor"]'); await sleep(200);
  await page.evaluate(() => [...document.querySelectorAll('#v-editor button')].find(b => b.textContent.trim() === 'Steps').click()); await sleep(200);
  const cell = await page.$('[aria-label^="Snare step 1"]') || await page.$('.nm-step');
  await cell.evaluate(e => e.scrollIntoView({ block: 'center', inline: 'center' }));
  const label = await cell.evaluate(e => e.getAttribute('aria-label'));
  await step(page, 'tap a step', () => cell.tap());
  check('narrow: tapping a step toggles it', true, label);
  await page.screenshot({ path: path.join(ROOT, 'narrow.png') });
} catch (e) { check('narrow layout checks ran', false, String(e.stack || e)); }
uiActs.push(...await page.evaluate(() => globalThis.__nmActs || []).catch(() => [])); await br.b.close(); await srv.stop();

// ---- medium project under UI load ----
const M = path.join(ROOT, 'medium');
await nm(['init', M, '--name', 'Medium']);
const ops = [];
const kinds = ['keys', 'bass', 'lead', 'pad', 'drums'];
let clipN = 0, noteN = 0;
for (let t = 0; t < 20; t++) {
  const trackOp = ops.length;
  ops.push({ command: 'track.add', args: { instrument: kinds[t % 5], name: `T${t + 1}` } });
  for (let c = 0; c < 24; c++) {
    const notes = [];
    for (let i = 0; i < 16; i++) notes.push({ pitch: 48 + ((t * 7 + c * 3 + i * 5) % 24), start: i * 0.5, length: 0.4, velocity: 0.6 + (i % 4) * 0.1 });
    ops.push({ command: 'clip.add', args: { track: '$' + trackOp + '.id', start: c * 8, length: 8, notes } });
    clipN++; noteN += notes.length;
  }
}
fs.writeFileSync(path.join(ROOT, 'medium-ops.json'), JSON.stringify(ops));
let tb = Date.now();
await nm(['--local', '-C', M, '-q', 'batch', '--ops', '@' + path.join(ROOT, 'medium-ops.json')]);
const buildMs = Date.now() - tb;
const medium = { tracks: 20, clips: clipN, notes: noteN, buildMs, projectBytes: fs.statSync(path.join(M, 'project.json')).size };
port++;
srv = await serve(M, port);
br = await browser({ width: 1440, height: 950 });
page = br.page;
try {
  tb = Date.now();
  await page.goto(srv.url, { waitUntil: 'load' });
  await page.waitForFunction(() => window.nm && window.nm.S.p && document.querySelectorAll('.nm-clip').length > 0, { timeout: 30000 });
  medium.loadToTimelineMs = Date.now() - tb;
  medium.clipsDrawn = await page.$$eval('.nm-clip', e => e.length);
  const rt = [];
  for (let i = 0; i < 5; i++) {
    const t1 = Date.now();
    await step(page, 'mute', () => page.click('.nm-thead[data-id="t3"] button[title="Mute"]'));
    rt.push(Date.now() - t1);
  }
  medium.editRoundTripMs = { median: rt.sort((a, b) => a - b)[2], all: rt };
  tb = Date.now();
  await page.click('.nm-clip[data-id="c2"]', { count: 2 });
  await page.waitForFunction(() => window.nm.S.view === 'editor' && document.querySelectorAll('.nm-note').length > 0);
  medium.openEditorMs = Date.now() - tb;
  tb = Date.now();
  await page.keyboard.press('4');
  await page.waitForFunction(() => document.querySelectorAll('#v-mixer .nm-strip').length >= 21);
  medium.openMixerMs = Date.now() - tb;
  const m = await page.metrics();
  medium.jsHeapMB = +(m.JSHeapUsedSize / 1048576).toFixed(1);
  check('medium project loads and stays responsive', medium.loadToTimelineMs < 10000 && medium.editRoundTripMs.median < 2000, medium);
  tb = Date.now();
  const out = JSON.parse(await nm(['-C', M, '--json', 'render', 'export', '--name', 'm', '--tail', 'auto']));
  medium.renderSec = out.result.renderSec; medium.musicSec = out.result.musicSec; medium.renderWallMs = Date.now() - tb;
  medium.renderSpeedX = +(out.result.musicSec / out.result.renderSec).toFixed(1);
  check('medium project renders', out.ok, { renderSec: medium.renderSec, musicSec: medium.musicSec, x: medium.renderSpeedX });
} catch (e) { check('medium project checks ran', false, String(e.stack || e)); }
uiActs.push(...await page.evaluate(() => globalThis.__nmActs || []).catch(() => [])); await br.b.close(); await srv.stop();

fs.writeFileSync(path.join(ROOT, 'smoke-report.json'), JSON.stringify({ ok: failed === 0, failed, checks, medium, uiActs }, null, 1));
console.log(`\n${checks.length} checks, ${failed} failed`);
process.exit(failed ? 1 : 0);
