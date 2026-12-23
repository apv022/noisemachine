// Shared helpers for the browser tests. Test-only: drives the real UI in
// headless Chromium through puppeteer-core. See tests/browser/README.md.
import { spawn } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import puppeteer from 'puppeteer-core';

export const NM = process.env.NM || 'noisemachine';
export const CHROME = process.env.CHROME || '/tmp/chromium';
export const sleep = ms => new Promise(r => setTimeout(r, ms));

export function nm(args, opts = {}) {
  return new Promise((resolve, reject) => {
    const p = spawn(NM, args, { stdio: ['pipe', 'pipe', 'pipe'], ...opts });
    let out = '', err = '';
    p.stdout.on('data', d => out += d); p.stderr.on('data', d => err += d);
    if (opts.input) { p.stdin.end(opts.input); } else p.stdin.end();
    p.on('close', code => code === 0 ? resolve(out) : reject(new Error(`noisemachine ${args.join(' ')} → ${code}\n${err}${out}`)));
  });
}
export async function nmJSON(dir, ...args) { return JSON.parse(await nm(['--local', '-C', dir, '--json', ...args])); }

export async function serve(dir, port) {
  const p = spawn(NM, ['serve', '-C', dir, '--addr', `127.0.0.1:${port}`, '--no-open'], { stdio: ['ignore', 'pipe', 'pipe'] });
  let log = '';
  p.stdout.on('data', d => log += d); p.stderr.on('data', d => log += d);
  for (let i = 0; i < 100 && !/open: http/.test(log); i++) await sleep(50);
  if (!/open: http/.test(log)) throw new Error('server did not start: ' + log);
  return { proc: p, url: `http://127.0.0.1:${port}/`, log: () => log, stop: () => new Promise(r => { if (p.exitCode !== null || p.signalCode !== null) return r(); p.on('close', r); p.kill('SIGINT'); }) };
}

export async function browser({ fakeAudio, width = 1400, height = 900, mobile = false } = {}) {
  const args = ['--no-sandbox', '--no-zygote', '--headless=new', '--autoplay-policy=no-user-gesture-required',
    '--use-fake-ui-for-media-stream', '--use-fake-device-for-media-stream', '--use-gl=angle', '--use-angle=swiftshader'];
  if (fakeAudio) args.push(`--use-file-for-fake-audio-capture=${fakeAudio}%noloop`);
  const b = await puppeteer.launch({ executablePath: CHROME, headless: 'shell', args });
  const page = await b.newPage();
  await page.setViewport({ width, height, isMobile: mobile, hasTouch: mobile, deviceScaleFactor: 1 });
  const errors = [];
  page.on('pageerror', e => errors.push('pageerror: ' + e.message));
  page.on('console', m => { if (m.type() === 'error') errors.push('console: ' + m.text()); });
  page.on('dialog', d => d.accept(page._nextPrompt ?? undefined));
  return { b, page, errors };
}

// ---- UI helpers: every action goes through a real DOM control ----
export const rev = page => page.evaluate(() => window.nm && window.nm.S.p ? window.nm.S.p.revision : -1);
export const state = page => page.evaluate(() => JSON.parse(JSON.stringify(window.nm.S.p)));

// Waits until the project revision has moved past `before` and no request is in flight.
export async function settled(page, before, timeout = 20000) {
  const t0 = Date.now();
  for (;;) {
    const ok = await page.evaluate(b => window.nm && window.nm.S.p && window.nm.S.p.revision > b && document.getElementById('save-state').dataset.state === 'saved', before);
    if (ok) return rev(page);
    if (Date.now() - t0 > timeout) throw new Error(`no new revision after ${timeout} ms (still at ${await rev(page)}); last status: ${await page.$eval('#status-msg', e => e.textContent)}`);
    await sleep(40);
  }
}
// Runs an action that should change the project, then waits for it to land.
export async function step(page, label, fn) {
  const before = await rev(page);
  await fn();
  const r = await settled(page, before);
  if (process.env.VERBOSE) console.log(`  ✓ ${label} (rev ${r})`);
  return r;
}

export async function byText(page, selector, text, root) {
  const h = await page.evaluateHandle((sel, txt, rootSel) => {
    const scope = rootSel ? document.querySelector(rootSel) : document;
    const want = txt.toLowerCase();
    return [...scope.querySelectorAll(sel)].find(e => e.offsetParent !== null && e.textContent.trim().toLowerCase().startsWith(want)) || null;
  }, selector, text, root || null);
  const el = h.asElement();
  if (!el) throw new Error(`no visible ${selector} starting with "${text}"${root ? ' in ' + root : ''}`);
  return el;
}
export async function click(page, selector, text, root) { const el = await byText(page, selector, text, root); await el.click(); return el; }
export async function view(page, name) { await page.click(`[data-view="${name}"]`); await sleep(120); }

// A labelled form control in the inspector or a card: finds the <label> by text, returns its control.
export async function field(page, label, root = '#inspector') {
  const h = await page.evaluateHandle((lbl, rootSel) => {
    const want = lbl.toLowerCase();
    const scope = document.querySelector(rootSel) || document;
    const l = [...scope.querySelectorAll('label, .nm-field')].find(e => e.offsetParent !== null && (e.querySelector('.nm-field-label') || e).textContent.trim().toLowerCase().startsWith(want));
    return l ? l.querySelector('input, select, textarea') : null;
  }, label, root);
  const el = h.asElement();
  if (!el) throw new Error(`no field "${label}" in ${root}`);
  return el;
}
// Types a value into an input the way a person does (select all, type, Enter, blur) so `change` fires.
export async function typeInto(page, el, value) {
  await el.focus();
  await el.evaluate(e => { try { e.select(); } catch { /* not selectable */ } });
  await page.keyboard.press('Backspace');
  await el.type(String(value));
  await page.keyboard.press('Tab');
}
export async function choose(el, value) { await el.select(String(value)); }
export async function selectInspector(page, kind, id) {
  // Select by clicking the thing itself on the timeline.
  if (kind === 'track') await page.click(`.nm-thead[data-id="${id}"] .nm-tname`);
  else if (kind === 'clip') await page.click(`.nm-clip[data-id="${id}"] .nm-clipname`, { offset: { x: 2, y: 2 } }).catch(async () => page.click(`.nm-clip[data-id="${id}"]`));
  await sleep(120);
}

export function normalize(p, opts = {}) {
  // A project with ids, timestamps and file names replaced by stable descriptions, for UI ↔ CLI comparison.
  const ids = new Map();
  const tracks = p.tracks.map(t => ({ t, key: `${t.kind}:${t.name}` }));
  tracks.forEach(({ t, key }) => ids.set(t.id, 'track:' + key));
  ids.set('master', 'master');
  for (const { t } of tracks) for (const fx of t.inserts || []) ids.set(fx.id, `${ids.get(t.id)}/fx:${fx.type}`);
  for (const fx of (p.master && p.master.inserts) || []) ids.set(fx.id, `master/fx:${fx.type}`);
  for (const a of p.assets || []) ids.set(a.id, `asset:${a.origin}:${a.frames}`);
  const r = v => (typeof v === 'number' ? Math.round(v * 1000) / 1000 : v);
  const param = s => s.replace(/fx\/([a-z0-9]+)\//, (_, id) => `fx/${(ids.get(id) || id).split('fx:')[1]}/`);
  const track = t => ({
    kind: t.kind, name: t.name, gain: r(t.gain), pan: r(t.pan), mute: t.mute, solo: t.solo, output: ids.get(t.output) || t.output || '',
    instrument: t.instrument ? { type: t.instrument.type, preset: t.instrument.preset || '', params: Object.fromEntries(Object.entries(t.instrument.params || {}).map(([k, v]) => [k, r(v)])) } : null,
    inserts: (t.inserts || []).map(f => ({ type: f.type, bypass: f.bypass, mix: r(f.mix), params: Object.fromEntries(Object.entries(f.params || {}).map(([k, v]) => [k, r(v)])) })),
    sends: (t.sends || []).map(s => ({ bus: ids.get(s.bus) || s.bus, level: r(s.level), pre: !!s.pre })),
    automation: (t.automation || []).map(a => ({ param: param(a.param), points: a.points.map(x => [r(x.beat), r(x.value), x.curve || '']) })),
    clips: (t.clips || []).map(c => ({ kind: c.kind, start: r(c.start), length: r(c.length), muted: !!c.muted, transpose: c.transpose || 0, loop: r(c.loopLength || 0),
      notes: opts.notes ? (c.notes || []).map(n => [n.pitch, r(n.start), r(n.length), r(n.velocity)]).sort((a, b) => a[1] - b[1] || a[0] - b[0]) : (c.notes || []).length,
      asset: c.asset ? ids.get(c.asset) : '', gain: r(c.gain || 0),
      ...(opts.notes ? { name: c.name || '', fadeIn: r(c.fadeIn || 0), fadeOut: r(c.fadeOut || 0), reverse: !!c.reverse, pitch: c.pitch || 0, pitchMode: c.pitchMode || "note", pitchScale: c.pitchScale || "project", pitchMarkers: c.pitchMarkers || [], pitchTarget: c.pitchTarget || 0, pitchAmount: c.pitchAmount || 0, tuneStart: c.tuneStart || 0, tuneEnd: c.tuneEnd || 0, swing: r(c.swing ?? -1), offset: r(c.offset || 0), takeGroup: c.takeGroup ? 'g' : '' } : {}) })),
    ...(opts.notes ? { zones: (t.zones || []).map(z => ({ asset: ids.get(z.asset), root: z.root, low: z.low, high: z.high })) } : {}),
  });
  return {
    tempo: p.tempo, timeSig: `${p.timeSigNum}/${p.timeSigDen}`, key: `${p.keyRoot} ${p.scale}`, swing: r(p.swing), recordOffsetMs: r(p.recordOffsetMs || 0),
    tracks: p.tracks.map(track), master: track(p.master),
    sections: (p.sections || []).map(s => ({ name: s.name, start: r(s.start), length: r(s.length) })),
    markers: (p.markers || []).map(m => ({ name: m.name, beat: r(m.beat) })),
    ...(opts.notes ? { loop: p.loop, metronome: p.metronome, tempoPoints: (p.tempoPoints || []).map(x => [r(x.beat), r(x.bpm)]), userPresets: (p.userPresets || []).map(u => u.name) } : {}),
  };
}

export function diff(a, b, path = '') {
  const out = [];
  if (typeof a !== typeof b || Array.isArray(a) !== Array.isArray(b)) { out.push(`${path}: ${JSON.stringify(a)} ≠ ${JSON.stringify(b)}`); return out; }
  if (a && typeof a === 'object') {
    const keys = new Set([...Object.keys(a), ...Object.keys(b)]);
    for (const k of keys) out.push(...diff(a[k], b[k], path + (Array.isArray(a) ? `[${k}]` : '.' + k)));
  } else if (a !== b) out.push(`${path}: ${JSON.stringify(a)} ≠ ${JSON.stringify(b)}`);
  return out;
}

export function padWav(src, dst, leadSec) {
  // Writes a copy of a 16-bit PCM WAV with leading silence (for the fake browser microphone).
  const b = fs.readFileSync(src);
  const dataAt = b.indexOf('data') + 8;
  const fmt = b.indexOf('fmt ') + 8;
  const ch = b.readUInt16LE(fmt + 2), rate = b.readUInt32LE(fmt + 4);
  const pad = Buffer.alloc(Math.round(leadSec * rate) * ch * 2);
  const data = Buffer.concat([pad, b.subarray(dataAt), Buffer.alloc(rate * ch * 2)]);
  const hdr = Buffer.from(b.subarray(0, dataAt));
  hdr.writeUInt32LE(36 + data.length, 4); hdr.writeUInt32LE(data.length, dataAt - 4);
  fs.mkdirSync(path.dirname(dst), { recursive: true });
  fs.writeFileSync(dst, Buffer.concat([hdr, data]));
  return dst;
}

// Sets a slider (range input) the way a keyboard user lands on a value: value + input + change events.
export async function slide(el, value) {
  await el.evaluate((e, v) => { e.focus(); e.value = v; e.dispatchEvent(new Event('input', { bubbles: true })); e.dispatchEvent(new Event('change', { bubbles: true })); }, String(value));
}
export async function aria(page, label, root = 'body') {
  const el = await page.$(`${root} [aria-label="${label}"]`);
  if (!el) throw new Error(`no control labelled "${label}" in ${root}`);
  return el;
}
export async function openEditor(page, clipId) {
  await view(page, 'arrange');
  await page.click(`.nm-clip[data-id="${clipId}"]`, { count: 2 });
  await page.waitForFunction(id => window.nm.S.view === 'editor' && window.nm.S.editClip === id, {}, clipId);
  await sleep(150);
}
export async function openMore(page) {
  await page.evaluate(() => { const d = document.querySelector('#v-editor details.nm-more'); if (d && !d.open) d.querySelector('summary').click(); });
  await sleep(100);
}
// The clip that `track` (name) has at `start` beats.
export function clipAt(p, trackName, start) {
  const t = p.tracks.find(x => x.name === trackName);
  return t && t.clips.find(c => Math.abs(c.start - start) < 1e-6);
}
export const trackNamed = (p, name) => p.tracks.find(t => t.name === name);
// A step that types into a field, skipped when the field already holds the value (no change → no revision).
export async function stepType(page, label, el, value) {
  const cur = await el.evaluate(e => e.value);
  if (String(cur) === String(value)) { if (process.env.VERBOSE) console.log(`  · ${label} (already ${value})`); return; }
  return step(page, label, () => typeInto(page, el, value));
}
export async function stepSlide(page, label, el, value) {
  const cur = await el.evaluate(e => parseFloat(e.value));
  if (Math.abs(cur - value) < 1e-9) { if (process.env.VERBOSE) console.log(`  · ${label} (already ${value})`); return; }
  return step(page, label, () => slide(el, value));
}

// Capture only commands the app logged, without reading project files or
// inferring equivalence from an action. A later assertion failure discards it.
export async function recordUI(page) {
  const dir = process.env.NM_UI_REPORTS;
  if (!dir) return;
  const uiActs = await page.evaluate(() => window.__nmActs);
  if (!Array.isArray(uiActs)) throw new Error('No browser action log');
  const name = path.basename(process.argv[1], '.mjs');
  process.once('exit', code => {
    if (code === 0) fs.writeFileSync(path.join(dir, name + '-' + process.pid + '.json'), JSON.stringify({ ok: true, uiActs }));
  });
}
