// Acceptance demo A: the same song as scripts/demo-b.sh, made only through the
// web UI's own controls (clicks, selects, typing, keyboard), in headless Chromium.
// The hummed take and the overdub come in through the browser's microphone path
// (getUserMedia → AudioWorklet → WAV upload), fed by Chromium's file-backed fake
// capture device. That is a real capture pipeline, but not a real microphone.
//
//   node tests/browser/demo-a.mjs [PROJECT_DIR]
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { nm, serve, browser, sleep, step, view, click, field, typeInto, choose, state, rev, settled, padWav, stepType, stepSlide, byText, slide, aria, openEditor, openMore, clipAt, trackNamed, selectInspector } from './lib.mjs';

const here = path.dirname(fileURLToPath(import.meta.url));
const repo = path.resolve(here, '../..');
const DIR = path.resolve(process.argv[2] || '/tmp/nm-demo-a');
const PORT = 7790 + Math.floor(Math.random() * 100);
const t0 = Date.now();
const log = (...a) => console.log(`[${((Date.now() - t0) / 1000).toFixed(1)}s]`, ...a);
const report = { steps: [], measurements: {}, uiActs: [] };
const collect = async page => { try { report.uiActs.push(...await page.evaluate(() => globalThis.__nmActs || [])); } catch (_) {} };

fs.rmSync(DIR, { recursive: true, force: true });
await nm(['init', DIR, '--name', 'Demo A']);
const hum = padWav(path.join(repo, 'testdata/hum-hook.wav'), path.join(DIR, '..', 'demo-a-fixtures/hum-hook-padded.wav'), 1.0);
const overdub = padWav(path.join(repo, 'testdata/overdub-riff.wav'), path.join(DIR, '..', 'demo-a-fixtures/overdub-padded.wav'), 1.0);
const srv = await serve(DIR, PORT);

async function openBrowser(fake) {
  const br = await browser({ fakeAudio: fake });
  await br.page.goto(srv.url, { waitUntil: 'load' });
  await br.page.waitForFunction(() => window.nm && window.nm.S.p && document.getElementById('save-state').dataset.state === 'saved');
  return br;
}

// Records one take through the Capture view. Returns the take's track id.
async function recordTake(page, mode, seconds) {
  await view(page, 'capture');
  await click(page, '.nm-seg button', mode === 'hum' ? 'Hum' : 'Audio take');
  const r0 = await rev(page);
  await click(page, 'button', 'Enable input');
  await page.waitForFunction(() => [...document.querySelectorAll('button')].some(b => b.textContent === 'Input on'), { timeout: 10000 });
  log(`   input: ${await page.evaluate(() => [...document.querySelectorAll('#v-capture button')].map(b => b.textContent).join('|'))}`);
  const startedAt = Date.now();
  await click(page, 'button', '● Record');
  await sleep(seconds * 1000);
  await click(page, 'button', '■ Stop and keep');
  const tStop = Date.now();
  if (mode === 'hum') {
    await page.waitForFunction(() => /notes from the take/.test(document.getElementById('status-msg').textContent), { timeout: 30000 });
    report.measurements.humStopToNotesMs = Date.now() - tStop;
    report.measurements.humStatus = await page.$eval('#status-msg', e => e.textContent);
  } else {
    await page.waitForFunction(() => /^Kept take/.test(document.getElementById('status-msg').textContent), { timeout: 30000 });
  }
  await settled(page, r0);
  return Date.now() - startedAt;
}

let page, br, srv2;
process.on('unhandledRejection', async e => { console.error(e); if (page) await page.screenshot({ path: '/tmp/demo-a-fail.png' }); process.exit(1); });
try {
  // ---- 1. song settings ----
  br = await openBrowser(hum);
  page = br.page;
  log('1. tempo, key, scale');
  await stepType(page, 'tempo', await page.$('#tempo'), 112);
  await step(page, 'key', async () => choose(await page.$('#key'), 'D'));
  await step(page, 'scale', async () => choose(await page.$('#scale'), 'minor'));

  // ---- 2. hum a hook through the microphone path ----
  log('2. hum → notes through the browser capture path');
  await view(page, 'capture');
  await step(page, 'count-in off', async () => choose(await byText(page, 'label', 'Count-in').then(l => l.$('select')), '0'));
  await recordTake(page, 'hum', 7.2);
  let p = await state(page);
  console.log(JSON.stringify(report.measurements), JSON.stringify(p.tracks.map(t => ({ id: t.id, kind: t.kind, clips: t.clips.map(c => [c.id, c.kind, (c.notes || []).length, c.start, c.length]) }))));
  const raw = p.tracks.find(t => t.kind === 'audio');
  const hookT = p.tracks.find(t => t.kind === 'instrument');
  const hookC = hookT.clips[0];
  log(`   ${hookC.notes.length} notes; ${report.measurements.humStatus}`);
  await view(page, 'arrange');
  await step(page, 'mute raw take', () => page.click(`.nm-thead[data-id="${raw.id}"] button[title="Mute"]`));

  // ---- 3. fix one note by ear: select the 4th note, arrow down ----
  log('3. fix the 4th note (select it, ↓)');
  await page.click(`.nm-clip[data-id="${hookC.id}"]`, { count: 2 });
  await page.waitForSelector('.nm-note');
  const n4 = [...hookC.notes].sort((a, b) => a.start - b.start)[3];
  await page.click(`.nm-note[data-id="${n4.id}"]`);
  await step(page, 'note down a semitone', () => page.keyboard.press('ArrowDown'));
  p = await state(page);
  if (p.tracks.find(t => t.id === hookT.id).clips[0].notes.find(n => n.id === n4.id).pitch !== n4.pitch - 1) throw new Error('note did not move down');


  // ---- 4. change the instrument; name the track; clip length 8 ----
  log('4. instrument, names, clip length');
  await view(page, 'arrange');
  await selectInspector(page, 'track', hookT.id);
  p = await state(page);
  if (p.tracks.find(t => t.id === hookT.id).instrument.type !== 'lead') await step(page, 'type lead', async () => choose(await aria(page, 'Instrument type'), 'lead'));
  p = await state(page);
  if (p.tracks.find(t => t.id === hookT.id).instrument.preset !== 'lead/saw-lead') await step(page, 'preset saw-lead', async () => choose(await aria(page, 'Preset'), 'lead/saw-lead'));
  await stepType(page, 'name Hook', await aria(page, 'Track name', '#inspector'), 'Hook');
  await selectInspector(page, 'track', raw.id);
  await stepType(page, 'name raw take', await aria(page, 'Track name', '#inspector'), 'Audio hook');
  await selectInspector(page, 'clip', hookC.id);
  await stepType(page, 'clip length 8', await field(page, 'Length (beats)'), 8);

  // ---- 5. drums and bass ----
  log('5. drums and bass');
  async function instrumentTrack(inst, name, clipName, gen) {
    await view(page, 'arrange');
    const r0 = await rev(page);
    await choose(await page.$('#v-arrange .nm-toolbar select'), 'instrument:' + inst);
    await settled(page, r0);
    let q = await state(page);
    const t = q.tracks[q.tracks.length - 1];
    await stepType(page, 'name ' + name, await aria(page, 'Track name', '#inspector'), name);
    // double-click the empty lane at bar 1 → a one-bar clip
    const lane = await page.$(`.nm-trow[data-track="${t.id}"] .nm-lane`);
    const bb = await lane.boundingBox();
    await step(page, 'new clip', () => page.mouse.click(bb.x + 6, bb.y + bb.height / 2, { count: 2 }));
    q = await state(page);
    const c = q.tracks.find(x => x.id === t.id).clips[0];
    await selectInspector(page, 'clip', c.id);
    await stepType(page, 'clip length', await field(page, 'Length (beats)'), 8);
    await stepType(page, 'clip name', await field(page, 'Name'), clipName);
    await openEditor(page, c.id);
    await generate(gen);
    return { t, c };
  }
  async function generate({ style, bars, seed, root, replace = true }) {
    await openMore(page);
    await choose(await aria(page, 'Pattern style', '#v-editor'), style);
    await typeInto(page, await aria(page, 'Bars', '#v-editor'), bars);
    if (seed !== undefined) await typeInto(page, await aria(page, 'Seed', '#v-editor'), seed);
    if (root) await typeInto(page, await aria(page, 'Root note', '#v-editor'), root);
    const box = await byText(page, '#v-editor label.nm-inline', 'replace');
    const cb = await box.$('input');
    if ((await cb.evaluate(e => e.checked)) !== replace) await cb.click();
    await step(page, 'generate ' + style, () => click(page, '#v-editor button', 'Generate'));
  }
  const drums = await instrumentTrack('drums', 'Drums', 'beat A', { style: 'motorik', bars: 2, seed: 3 });
  // the bass generator ignores the seed in demo B (it passes none), so leave the field as the project default
  const bass = await instrumentTrack('bass', 'Bass', 'bass A', { style: 'root-pulse', bars: 2, root: 'D2' });

  // ---- 6. two contrasting sections ----
  log('6. sections A and B');
  await view(page, 'arrange');
  await step(page, 'add section', () => click(page, '#v-arrange .nm-toolbar button', 'Section'));
  p = await state(page);
  await page.click(`.nm-section[data-id="${p.sections[0].id}"]`); await sleep(120);
  await stepType(page, 'section length 2 bars', await field(page, 'Length (bars)'), 2);
  await step(page, 'copy section', () => click(page, '#inspector button', 'Copy'));
  p = await state(page);
  const secB = p.sections.find(s => s.start === 8);
  await page.click(`.nm-section[data-id="${secB.id}"]`); await sleep(120);
  await stepType(page, 'name B', await field(page, 'Name'), 'B');
  p = await state(page);
  await openEditor(page, clipAt(p, 'Drums', 8).id);
  await generate({ style: 'breakbeat', bars: 2, seed: 9 });
  await openEditor(page, clipAt(p, 'Bass', 8).id);
  await generate({ style: 'octave-bounce', bars: 2, root: 'D2' });
  await openEditor(page, clipAt(p, 'Hook', 8).id);
  await openMore(page);
  await step(page, 'hook +12', () => click(page, '#v-editor .nm-fs button', '+12'));
  await step(page, 'snap to key', () => click(page, '#v-editor .nm-fs button', 'Snap to key'));
  await choose(await aria(page, 'Variation', '#v-editor'), 'ratchet');
  await typeInto(page, await aria(page, 'Variation amount', '#v-editor'), 0.3);
  await typeInto(page, await aria(page, 'Seed', '#v-editor'), 4);
  await step(page, 'vary ratchet', () => click(page, '#v-editor button', 'Vary'));
  // marker "drop" at bar 3: click the ruler there, press Marker, rename it
  await view(page, 'arrange');
  const ruler = await page.$('#v-arrange .nm-ruler');
  const rb = await ruler.boundingBox();
  const zoom = await page.evaluate(() => window.nm.S.zoom);
  await page.mouse.click(rb.x + 176 + 8 * zoom, rb.y + 8); await sleep(150);
  await step(page, 'marker', () => click(page, '#v-arrange .nm-toolbar button', 'Marker'));
  p = await state(page);
  await page.click(`.nm-marker[data-id="${p.markers[0].id}"]`); await sleep(120);
  await stepType(page, 'name drop', await field(page, 'Name'), 'drop');

  // ---- 7. overdub on a new audio track, latency compensation 12 ms ----
  log('7. overdub through the capture path');
  await page.evaluate(() => window.nm.select(null, null));
  await stepType(page, 'latency 12 ms', await field(page, 'Latency offset ms'), 12);
  await page.mouse.click(rb.x + 177, rb.y + 8); await sleep(150); // playhead to bar 1
  await collect(page); await br.b.close();
  br = await openBrowser(overdub);
  page = br.page;
  await view(page, 'capture');
  await recordTake(page, 'audio', 11.2);
  p = await state(page);
  const od = p.tracks[p.tracks.length - 1];
  await view(page, 'arrange');
  await selectInspector(page, 'track', od.id);
  await stepType(page, 'name overdub', await aria(page, 'Track name', '#inspector'), 'Audio overdub');

  // ---- 8. effects, a reverb bus, sends, automation ----
  log('8. effects, bus, sends, automation');
  const H = trackNamed(p, 'Hook');
  async function addFx(trackId, type, preset) {
    await view(page, 'arrange');
    await selectInspector(page, 'track', trackId);
    await step(page, 'add ' + type, async () => choose(await aria(page, 'Add effect', '#inspector'), type));
    if (preset) {
      const sels = await page.$$('#inspector [aria-label="Effect preset"]');
      await step(page, 'preset ' + preset, () => choose(sels[sels.length - 1], preset));
    }
    const q = await state(page);
    const tr = trackId === 'master' ? q.master : q.tracks.find(x => x.id === trackId);
    return tr.inserts[tr.inserts.length - 1];
  }
  await addFx(H.id, 'delay', 'delay/tape-echo');
  await view(page, 'mixer');
  await step(page, 'effect bus', () => click(page, '#v-mixer button', '+ Effect bus'));
  p = await state(page);
  const VB = p.tracks[p.tracks.length - 1];
  await stepType(page, 'name Space', await aria(page, 'Track name', '#inspector'), 'Space');
  const rv = await addFx(VB.id, 'reverb');
  await stepSlide(page, 'reverb wet', await aria(page, 'Dry/wet', '#inspector'), 1);
  await view(page, 'mixer');
  await step(page, 'send hook→Space', async () => choose(await aria(page, 'Add a send from Hook', '#v-mixer'), VB.id));
  await stepSlide(page, 'send level -9', await aria(page, 'Send level to Space', `#v-mixer .nm-strip[data-id="${H.id}"]`), -9);
  await step(page, 'send overdub→Space', async () => choose(await aria(page, 'Add a send from Audio overdub', '#v-mixer'), VB.id));
  await stepSlide(page, 'send level -14', await aria(page, 'Send level to Space', `#v-mixer .nm-strip[data-id="${od.id}"]`), -14);
  const flt = await addFx(bass.t.id, 'filter');
  await stepType(page, 'resonance 0.5', await aria(page, 'Resonance value', `#inspector .nm-fx[data-id="${flt.id}"]`), 0.5);
  // automation: two points typed into the inspector's point form
  const autoSel = await aria(page, 'Parameter to automate', '#inspector');
  await choose(autoSel, `fx/${flt.id}/cutoff`);
  await typeInto(page, await aria(page, 'Automation point position (bar:beat)', '#inspector'), '1:1');
  await typeInto(page, await aria(page, 'Automation point value', '#inspector'), 300);
  await step(page, 'cutoff point 1', () => click(page, '#inspector button', 'Add point'));
  await choose(await aria(page, 'Parameter to automate', '#inspector'), `fx/${flt.id}/cutoff`);
  await typeInto(page, await aria(page, 'Automation point position (bar:beat)', '#inspector'), '5:1');
  await typeInto(page, await aria(page, 'Automation point value', '#inspector'), 4000);
  await step(page, 'cutoff point 2', () => click(page, '#inspector button', 'Add point'));
  await addFx(drums.t.id, 'compressor', 'compressor/glue');

  // ---- 9. mix ----
  log('9. levels, pan, master limiter');
  await view(page, 'mixer');
  const fader = (id, what) => aria(page, `${what}`, `#v-mixer .nm-strip[data-id="${id}"]`);
  await stepSlide(page, 'overdub -6', await fader(od.id, 'Audio overdub gain'), -6);
  await stepSlide(page, 'overdub pan', await fader(od.id, 'Audio overdub pan'), -0.3);
  await stepSlide(page, 'drums -3', await fader(drums.t.id, 'Drums gain'), -3);
  await stepSlide(page, 'bass -4', await fader(bass.t.id, 'Bass gain'), -4);
  await stepSlide(page, 'hook -5', await fader(H.id, 'Hook gain'), -5);
  await stepSlide(page, 'hook pan', await fader(H.id, 'Hook pan'), 0.15);
  await page.click('#v-mixer .nm-strip[data-kind="master"] .nm-stripname'); await sleep(120);
  await step(page, 'master limiter', async () => choose(await aria(page, 'Add effect', '#inspector'), 'limiter'));
  await stepType(page, 'ceiling -1', await aria(page, 'Ceiling value (dBFS)', '#inspector'), -1);

  // ---- 10. preview in the browser ----
  log('10. play the song in the browser');
  const tPlay = Date.now();
  await page.click('#btn-play');
  await page.waitForFunction(() => window.nm.audio.playing, { timeout: 30000 });
  report.measurements.playClickToSoundMs = Date.now() - tPlay;
  const pos0 = await page.evaluate(() => [window.nm.audio.position(), performance.now()]);
  await sleep(3000);
  const pos1 = await page.evaluate(() => [window.nm.audio.position(), performance.now()]);
  report.measurements.playbackDriftMsOver3s = Math.round(((pos1[0] - pos0[0]) - (pos1[1] - pos0[1]) / 1000) * 1000 * 10) / 10;
  await page.click('#btn-stop');

  // ---- 11. save, close everything, reopen ----
  log('11. reopen');
  const before = await state(page);
  await collect(page); await br.b.close();
  await srv.stop();
  srv2 = await serve(DIR, PORT + 1);
  br = await browser({});
  page = br.page;
  await page.goto(srv2.url, { waitUntil: 'load' });
  await page.waitForFunction(() => window.nm && window.nm.S.p && document.getElementById('save-state').dataset.state === 'saved');
  const after = await state(page);
  if (after.revision !== before.revision || JSON.stringify(after.tracks) !== JSON.stringify(before.tracks)) throw new Error('project changed across reopen');
  report.reopenedAtRevision = after.revision;

  // ---- 12. undo / redo with the toolbar buttons ----
  await step(page, 'undo', () => page.click('#btn-undo'));
  await step(page, 'redo', () => page.click('#btn-redo'));

  // ---- 13. export mix, stems, MIDI ----
  log('13. export');
  await view(page, 'export');
  await typeInto(page, await field(page, 'Name', '#v-export'), 'final');
  await choose(await field(page, 'Sample rate', '#v-export'), '48000');
  await choose(await field(page, 'Bit depth', '#v-export'), '24');
  await choose(await field(page, 'Stems', '#v-export'), 'both');
  const tR = Date.now();
  await click(page, '#v-export button', 'Render');
  await page.waitForSelector('#v-export table.nm-files', { timeout: 120000 });
  report.measurements.exportClickToResultMs = Date.now() - tR;
  report.export = JSON.parse(await page.evaluate(() => JSON.stringify(window.nm.S.lastExport || null)));
  report.finalState = await state(page);
  await collect(page);
  fs.writeFileSync(path.join(DIR, 'demo-a-report.json'), JSON.stringify(report, null, 1));
  log('done:', DIR);
  console.log(JSON.stringify(report.measurements, null, 1));
  console.log('errors:', br.errors);
} catch (e) {
  console.error(e);
  if (page) await page.screenshot({ path: '/tmp/demo-a-fail.png' });
  process.exitCode = 1;
} finally {
  if (br) await br.b.close().catch(() => {});
  await srv.stop().catch(() => {});
  if (srv2) await srv2.stop();
}
