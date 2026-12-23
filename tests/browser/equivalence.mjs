// UI ↔ CLI equivalence: the same musical operation done through the real UI control
// (in headless Chromium) and through the real CLI command, from identical copies
// of one project. After every operation the two normalized projects must match.
//
//   NM=/path/to/noisemachine node equivalence.mjs
//
// Writes /tmp/nm-equiv/equivalence-report.json (one row per operation).
import fs from 'node:fs';
import path from 'node:path';
import { execFileSync } from 'node:child_process';
import { nm, nmJSON, serve, browser, sleep, step, stepType, slide, view, aria, field, click, choose, openEditor, openMore, selectInspector, state, normalize, diff, NM } from './lib.mjs';

const ROOT = '/tmp/nm-equiv';
const repo = path.resolve(path.dirname(new URL(import.meta.url).pathname), '../..');
const FIX = path.join(repo, 'testdata/hum-hook.wav');
fs.rmSync(ROOT, { recursive: true, force: true });
fs.mkdirSync(ROOT, { recursive: true });
const BASE = path.join(ROOT, 'base'), U = path.join(ROOT, 'ui'), C = path.join(ROOT, 'cli');

// ---- a small shared starting project, built with the CLI ----
await nm(['init', BASE, '--name', 'Equivalence']);
const cli = (...a) => nm(['--local', '-C', C, '-q', ...a]);
const base = (...a) => nm(['--local', '-C', BASE, '-q', ...a]);
await base('track', 'set', '--track', 'master', '--gain', '-9');
await base('project', 'set', '--tempo', '120');
await base('track', 'add', '--instrument', 'keys', '--name', 'Keys');
await base('clip', 'add', '--track', 't1', '--start', '0', '--length', '8', '--name', 'riff');
for (const [p, s, l] of [['C4', 0, 1], ['E4', 1, 1], ['G4', 2, 2]]) await base('note', 'add', '--clip', 'c1', '--pitch', p, '--start', String(s), '--length', String(l));
await base('track', 'add', '--instrument', 'drums', '--name', 'Drums');
await base('clip', 'add', '--track', 't2', '--start', '0', '--length', '4', '--name', 'beat');
await base('track', 'add', '--kind', 'audio', '--name', 'Take');
await base('asset', 'import', '--path', FIX);
await base('clip', 'add', '--track', 't3', '--asset', 'a1', '--start', '0');
execFileSync('cp', ['-a', BASE, U]);
execFileSync('cp', ['-a', BASE, C]);

const port = 7900 + Math.floor(Math.random() * 80);
const srv = await serve(U, port);
const br = await browser({ width: 1440, height: 950 });
const { page } = br;
const rows = [];
let failed = 0;
const ui = () => state(page);
const cliState = () => JSON.parse(fs.readFileSync(path.join(C, 'project.json'), 'utf8'));
const noteId = (p, clip, pitch) => p.tracks.flatMap(t => t.clips).find(c => c.id === clip).notes.find(n => n.pitch === pitch).id;

async function op(name, uiId, command, doUI, cliArgs) {
  let err = '';
  try {
    await doUI();
    const args = typeof cliArgs === 'function' ? await cliArgs() : cliArgs;
    if (args) await cli(...args);
  } catch (e) { err = String(e.message || e).split('\n')[0]; }
  await sleep(60);
  const d = err ? [] : diff(normalize(await ui(), { notes: true }), normalize(cliState(), { notes: true }));
  const ok = !err && d.length === 0;
  if (!ok) failed++;
  rows.push({ op: name, ui: uiId, command, ok, error: err || undefined, diff: d.length ? d.slice(0, 6) : undefined });
  console.log(`${ok ? 'ok  ' : 'FAIL'} ${name.padEnd(34)} ${uiId.padEnd(24)} ${command}${err ? '  ' + err : ''}${d.length ? '\n     ' + d.slice(0, 4).join('\n     ') : ''}`);
}
const press = async key => { await page.evaluate(() => document.activeElement && document.activeElement.blur()); await page.keyboard.press(key); };
const clickNote = async (id, mods = []) => {
  for (const m of mods) await page.keyboard.down(m);
  await page.click(`.nm-note[data-id="${id}"]`, { offset: { x: 3, y: 3 } });
  for (const m of mods) await page.keyboard.up(m);
  await sleep(80);
};

try {
  await page.goto(srv.url, { waitUntil: 'load' });
  await page.waitForFunction(() => window.nm && window.nm.S.p && window.nm.S.p.revision >= 0);
  await sleep(300);
  let p = await ui();

  // ---- song settings ----
  await op('tempo 100', 'transport:tempo', 'project.set', async () => stepType(page, 'tempo', await page.$('#tempo'), 100), ['project', 'set', '--tempo', '100']);
  await op('swing 0.2', 'transport:swing', 'project.set', async () => step(page, 'swing', async () => slide(await page.$('#swing'), 0.2)), ['project', 'set', '--swing', '0.2']);
  await op('key E', 'transport:key', 'project.set', () => step(page, 'key', async () => choose(await page.$('#key'), 'E')), ['project', 'set', '--key', 'E']);
  await op('loop on (L)', 'transport:loop', 'loop.set', () => step(page, 'loop', () => press('l')), ['loop', 'set', '--enabled']);
  await op('metronome on', 'transport:metronome', 'metronome.set', () => step(page, 'metro', () => page.click('#btn-metro')), ['metronome', 'set', '--enabled']);

  // ---- piano roll ----
  await openEditor(page, 'c1');
  const e4 = noteId(p, 'c1', 64), g4 = noteId(p, 'c1', 67);
  await op('note up a semitone (↑)', 'key:arrows-notes', 'note.set', async () => { await clickNote(e4); await step(page, 'up', () => page.keyboard.press('ArrowUp')); }, ['note', 'set', '--clip', 'c1', '--notes', e4, '--semitones', '1']);
  await op('velocity 0.5', 'pianoroll:velocity', 'note.set', () => step(page, 'vel', async () => slide(await aria(page, 'Velocity of selected notes'), 0.5)), ['note', 'set', '--clip', 'c1', '--notes', e4, '--velocity', '0.5']);
  await op('octave up', 'pianoroll:octave', 'note.set', () => step(page, 'oct', () => click(page, '#v-editor button', 'Oct +')), ['note', 'set', '--clip', 'c1', '--notes', e4, '--octaves', '1']);
  await op('split note at playhead', 'pianoroll:split', 'note.split', async () => {
    await clickNote(g4);
    await page.evaluate(() => window.nm.seek(3)); await sleep(150);
    await step(page, 'split', () => click(page, '#v-editor button', 'Split'));
  }, ['note', 'split', '--clip', 'c1', '--note', g4, '--at', '3']);
  p = await ui();
  const halves = p.tracks[0].clips[0].notes.filter(n => n.pitch === 67).map(n => n.id);
  await op('merge two notes', 'pianoroll:merge', 'note.merge', async () => {
    await clickNote(halves[0]); await clickNote(halves[1], ['Shift']);
    await step(page, 'merge', () => click(page, '#v-editor button', 'Merge'));
  }, ['note', 'merge', '--clip', 'c1', '--notes', halves.join(',')]);
  const grid = await page.evaluate(() => window.nm.S.grid);
  await op('draw a note (double-click)', 'pianoroll:draw-note', 'note.add', async () => {
    const c4 = noteId(await ui(), 'c1', 60);
    await page.$eval(`.nm-note[data-id="${c4}"]`, e => e.scrollIntoView({ block: 'center', inline: 'nearest' }));
    await sleep(100);
    const bb = await (await page.$(`.nm-note[data-id="${c4}"]`)).boundingBox();
    const ez = await page.evaluate(() => window.nm.S.ezoom);
    const rh = bb.height + 2;
    await step(page, 'draw', () => page.mouse.click(bb.x + 4 * ez + 3, bb.y - 1 - 12 * rh + rh / 2, { count: 2 }));
  }, ['note', 'add', '--clip', 'c1', '--pitch', '72', '--start', '4', '--length', String(grid), '--velocity', '0.8']);
  p = await ui();
  const drawn = noteId(p, 'c1', 72);
  await op('nudge note right (→, 1/32 grid)', 'key:arrows-notes', 'note.set', async () => {
    await choose(await page.evaluateHandle(() => [...document.querySelectorAll('#v-editor select')].find(s => [...s.options].some(o => o.text === '1/32'))), '0.125');
    await sleep(100); await clickNote(drawn);
    await step(page, 'nudge', () => page.keyboard.press('ArrowRight'));
  }, ['note', 'set', '--clip', 'c1', '--notes', drawn, '--delta', '0.125']);
  await op('quantize selection (Q)', 'key:q', 'clip.quantize', async () => {
    await choose(await page.evaluateHandle(() => [...document.querySelectorAll('#v-editor select')].find(s => [...s.options].some(o => o.text === '1/32'))), '0.5');
    await sleep(100); await clickNote(drawn);
    await step(page, 'q', () => page.keyboard.press('q'));
  }, ['clip', 'quantize', '--clip', 'c1', '--grid', '0.5', '--strength', '1', '--notes', drawn]);
  await op('delete note (Delete)', 'key:delete', 'note.remove', async () => { await clickNote(drawn); await step(page, 'del', () => page.keyboard.press('Delete')); }, ['note', 'remove', '--clip', 'c1', '--notes', drawn]);
  await op('transpose clip +1', 'pianoroll:transpose', 'clip.transpose', async () => { await page.evaluate(() => window.nm.S.selNotes.clear()); await openEditor(page, 'c1'); await openMore(page); const b = await byTextIn('#v-editor .nm-fs', 'button', '+1'); await b.evaluate(e => e.scrollIntoView({ block: 'center' })); await step(page, 'tr', () => b.click()); }, ['clip', 'transpose', '--clip', 'c1', '--semitones', '1']);

  // ---- step sequencer ----
  await openEditor(page, 'c2');
  const g2 = await page.evaluate(() => window.nm.S.grid);
  await op('toggle kick step 5', 'steps:toggle', 'note.add', () => step(page, 'step', async () => (await page.$('[aria-label="Kick step 5"]')).click()), ['note', 'add', '--clip', 'c2', '--pitch', '36', '--start', String(4 * g2), '--length', String(g2), '--velocity', '0.8']);
  const nSteps = Math.round(4 / g2);
  await op('euclid hats', 'steps:euclid', 'pattern.euclid', async () => {
    const hats = await page.evaluate(() => [...document.querySelectorAll('.nm-slabel')].map(e => e.firstChild.textContent).find(l => /hat/i.test(l)));
    rows.hatLabel = hats;
    await step(page, 'euclid', async () => (await page.evaluateHandle(l => [...document.querySelectorAll('.nm-slabel')].find(e => e.firstChild.textContent === l).querySelector('button'), hats)).click());
  }, async () => {
    const st = await ui();
    const hatPitch = st.tracks[1].clips[0].notes.map(n => n.pitch).find(x => x !== 36);
    return ['pattern', 'euclid', '--clip', 'c2', '--pitch', String(hatPitch), '--hits', '4', '--steps', String(nSteps), '--grid', String(g2)];
  });

  // ---- arrangement ----
  await view(page, 'arrange');
  await op('duplicate clip (Ctrl+D)', 'key:ctrl+d', 'clip.duplicate', async () => { await selectInspector(page, 'clip', 'c1'); await step(page, 'dup', async () => { await page.keyboard.down('Control'); await page.keyboard.press('d'); await page.keyboard.up('Control'); }); }, ['clip', 'duplicate', '--ids', 'c1']);
  await op('split clip at playhead (S)', 'key:s', 'clip.split', async () => { await page.evaluate(() => window.nm.seek(2)); await sleep(120); await selectInspector(page, 'clip', 'c1'); await step(page, 'split', () => page.keyboard.press('s')); }, ['clip', 'split', '--ids', 'c1', '--at', '2']);
  await op('marker at playhead (M)', 'key:m', 'marker.add', () => step(page, 'm', () => press('m')), ['marker', 'add', '--beat', '2', '--name', 'Marker 1']);
  p = await ui();
  const dupId = p.tracks[0].clips.find(c => c.start === 8).id;
  await op('delete clip (Delete)', 'key:delete', 'clip.remove', async () => { await selectInspector(page, 'clip', dupId); await step(page, 'del', () => page.keyboard.press('Delete')); }, ['clip', 'remove', '--ids', dupId]);
  await op('audio clip gain −3 dB', 'clip:gain', 'clip.set', async () => { await selectInspector(page, 'clip', 'c3'); await stepType(page, 'gain', await field(page, 'Gain dB'), -3); }, ['clip', 'set', '--clip', 'c3', '--gain', '-3']);
  await op('audio clip fade in 0.05 s', 'clip:fade-handles', 'clip.set', async () => stepType(page, 'fade', await field(page, 'Fade in s'), 0.05), ['clip', 'set', '--clip', 'c3', '--fade-in', '0.05']);
  await op('audio clip reverse', 'clip:reverse', 'clip.set', async () => step(page, 'rev', async () => (await field(page, 'Reverse')).click()), ['clip', 'set', '--clip', 'c3', '--reverse']);
  await op('mute Drums', 'mixer:mute', 'track.set', () => step(page, 'mute', () => page.click('.nm-thead[data-id="t2"] button[title="Mute"]')), ['track', 'set', '--track', 't2', '--mute']);
  await op('solo Keys', 'mixer:solo', 'track.set', () => step(page, 'solo', () => page.click('.nm-thead[data-id="t1"] button[title="Solo"]')), ['track', 'set', '--track', 't1', '--solo']);
  await op('unsolo Keys for audio export', 'mixer:solo', 'track.set', () => step(page, 'unsolo', () => page.click('.nm-thead[data-id="t1"] button[title="Solo"]')), ['track', 'set', '--track', 't1', '--solo=false']);
  await op('duplicate track', 'tracks:duplicate', 'track.duplicate', async () => { await selectInspector(page, 'track', 't1'); await step(page, 'dup', () => click(page, '#inspector button', 'Duplicate')); }, ['track', 'duplicate', '--track', 't1']);
  await op('move track down', 'tracks:drag-reorder', 'track.move', async () => { await selectInspector(page, 'track', 't1'); await step(page, 'down', async () => (await aria(page, 'Move track down')).click()); }, ['track', 'move', '--track', 't1', '--index', '1']);
  await op('instrument cutoff 1200 Hz', 'instrument:knob', 'instrument.param', async () => {
    await selectInspector(page, 'track', 't1');
    const box = await page.evaluateHandle(() => [...document.querySelectorAll('#inspector input.nm-pval')].find(e => /^Filter cutoff value/.test(e.getAttribute('aria-label'))));
    await box.asElement().evaluate(e => { let d = e.closest('details'); while (d) { d.open = true; d = d.parentElement.closest('details'); } e.scrollIntoView({ block: 'center' }); });
    await stepType(page, 'cutoff', box.asElement(), 1200);
  }, ['instrument', 'param', '--track', 't1', '--param', 'filter.cutoff', '--value', '1200']);
  await op('save preset (prompt)', 'instrument:save-preset', 'preset.save', async () => { page._nextPrompt = 'dark-keys'; await step(page, 'preset', () => click(page, '#inspector button', 'Save preset')); page._nextPrompt = undefined; }, ['preset', 'save', '--track', 't1', '--name', 'dark-keys']);
  await op('add delay', 'fx:add', 'fx.add', async () => step(page, 'fx', async () => choose(await aria(page, 'Add effect', '#inspector'), 'delay')), ['fx', 'add', '--track', 't1', '--type', 'delay']);
  await op('add filter', 'fx:add', 'fx.add', async () => step(page, 'fx', async () => choose(await aria(page, 'Add effect', '#inspector'), 'filter')), ['fx', 'add', '--track', 't1', '--type', 'filter']);
  p = await ui();
  const [dl, fl] = p.tracks.find(t => t.id === 't1').inserts.map(f => f.id);
  await op('move filter before delay', 'fx:drag-reorder', 'fx.move', async () => step(page, 'mv', async () => (await page.$(`#inspector .nm-fx[data-id="${fl}"] [aria-label="Move effect earlier"]`)).click()), ['fx', 'move', '--effect', fl, '--index', '0']);
  await op('delay dry/wet 0.4', 'fx:mix', 'fx.set', async () => step(page, 'mix', async () => slide(await page.$(`#inspector .nm-fx[data-id="${dl}"] [aria-label="Dry/wet"]`), 0.4)), ['fx', 'set', '--effect', dl, '--mix', '0.4']);
  await op('bypass delay', 'fx:bypass', 'fx.set', async () => step(page, 'byp', async () => (await page.$(`#inspector .nm-fx[data-id="${dl}"] [aria-label="delay on/off"]`)).click()), ['fx', 'set', '--effect', dl, '--bypass']);
  await op('remove filter', 'fx:remove', 'fx.remove', async () => step(page, 'rm', async () => (await byTextIn(`#inspector .nm-fx[data-id="${fl}"]`, 'button', 'Remove')).click()), ['fx', 'remove', '--effect', fl]);
  await op('add sampler track', 'tracks:add', 'track.add', async () => step(page, 'add', async () => choose(await aria(page, 'Add track'), 'instrument:sampler')), ['track', 'add', '--kind', 'instrument', '--instrument', 'sampler']);
  p = await ui();
  const smp = p.tracks[p.tracks.length - 1].id;
  await op('sampler zone from project audio', 'sampler:add-zone', 'zone.add', async () => step(page, 'zone', () => click(page, '#inspector button', 'Add zone')), ['zone', 'add', '--track', smp, '--asset', 'a1', '--root', '60']);
  await op('tempo change at bar 3', 'timeline:tempo-point', 'tempo.set-point', async () => {
    await page.evaluate(() => window.nm.select(null, null)); await sleep(120);
    const at = await aria(page, 'Tempo change position', '#inspector'), bpm = await aria(page, 'New tempo', '#inspector');
    await at.evaluate(e => { e.value = '3:1'; }); await bpm.evaluate(e => { e.value = '90'; });
    await step(page, 'tp', () => click(page, '#inspector button', 'Add'));
  }, ['tempo', 'set-point', '--beat', '3:1', '--bpm', '90']);
  await op('add section', 'arrange:add-section', 'section.add', async () => { await page.evaluate(() => window.nm.seek(0)); await sleep(100); await step(page, 'sec', () => click(page, '#v-arrange .nm-toolbar button', 'Section')); }, ['section', 'add', '--name', 'A', '--start', '0', '--length', '16']);
  await op('undo', 'edit:undo', 'undo', () => step(page, 'undo', () => page.click('#btn-undo')), ['undo']);
  await op('redo', 'edit:redo', 'redo', () => step(page, 'redo', () => page.click('#btn-redo')), ['redo']);
  await op('undo (Ctrl+Z)', 'key:ctrl+z', 'undo', () => step(page, 'undo', async () => { await press('Escape'); await page.keyboard.down('Control'); await page.keyboard.press('z'); await page.keyboard.up('Control'); }), ['undo']);
  await op('remove track (confirm)', 'tracks:remove', 'track.remove', async () => { await selectInspector(page, 'track', smp); await step(page, 'rm', () => click(page, '#inspector button', 'Remove')); }, ['track', 'remove', '--ids', smp]);

  // ---- more edits: drags, removals, sampler zones, latency, presets ----
  // Setup steps that are not under test run the same CLI command on both copies
  // (through the running server for the UI copy, so the page updates).
  const both = async (...a) => {
    await nm(['-C', U, '-q', ...a]); await cli(...a);
    const want = JSON.parse(fs.readFileSync(path.join(U, 'project.json'), 'utf8')).revision;
    await page.waitForFunction(r => window.nm.S.p.revision >= r, {}, want); await sleep(200);
  };
  const clipStart = async id => (await ui()).tracks.flatMap(t => t.clips).find(c => c.id === id).start;
  await view(page, 'arrange');
  let before = await clipStart('c1');
  await op('nudge clip right (→)', 'key:arrows', 'clip.move', async () => { await selectInspector(page, 'clip', 'c1'); await step(page, 'nudge', () => page.keyboard.press('ArrowRight')); },
    async () => ['clip', 'move', '--ids', 'c1', '--delta', String(+((await clipStart('c1')) - before).toFixed(6))]);
  before = await clipStart('c1');
  await op('drag clip along the timeline', 'timeline:drag-clip', 'clip.move', async () => {
    const z = await page.evaluate(() => window.nm.S.zoom);
    const bb = await (await page.$('.nm-clip[data-id="c1"]')).boundingBox();
    const x = bb.x + bb.width / 2, y = bb.y + bb.height / 2;
    await step(page, 'drag', async () => { await page.mouse.move(x, y); await page.mouse.down(); await page.mouse.move(x + z, y, { steps: 4 }); await page.mouse.move(x + 2 * z, y, { steps: 4 }); await page.mouse.up(); });
  }, async () => ['clip', 'move', '--ids', 'c1', '--delta', String(+((await clipStart('c1')) - before).toFixed(6))]);
  await op('trim audio clip start (handle)', 'timeline:trim-handles', 'clip.trim', async () => {
    const z = await page.evaluate(() => window.nm.S.zoom);
    const hb = await (await page.$('.nm-clip[data-id="c3"] .nm-handle.l')).boundingBox();
    const x = hb.x + hb.width / 2, y = hb.y + hb.height / 2;
    await step(page, 'trim', async () => { await page.mouse.move(x, y); await page.mouse.down(); await page.mouse.move(x + z / 2, y, { steps: 3 }); await page.mouse.move(x + z, y, { steps: 3 }); await page.mouse.up(); });
  }, async () => ['clip', 'trim', '--clip', 'c3', '--start', String(await clipStart('c3'))]);
  await selectInspector(page, 'clip', 'c3');
  const currentAudio = (await ui()).tracks.flatMap(t => t.clips).find(c => c.id === 'c3');
  const exactStart = +(currentAudio.start + 0.0625).toFixed(6);
  const exactEnd = +(currentAudio.start + currentAudio.length - 0.0625).toFixed(6);
  await op('trim exact audio start', 'clip:trim-start', 'clip.trim',
    async () => stepType(page, 'trim start', await field(page, 'Trim start (beat)'), exactStart),
    ['clip', 'trim', '--clip', 'c3', '--start', String(exactStart)]);
  await selectInspector(page, 'clip', 'c3');
  await op('trim exact audio end', 'clip:trim-end', 'clip.trim',
    async () => stepType(page, 'trim end', await field(page, 'Trim end (beat)'), exactEnd),
    ['clip', 'trim', '--clip', 'c3', '--end', String(exactEnd)]);
  await selectInspector(page, 'clip', 'c3');
  if ((await ui()).tracks.flatMap(t => t.clips).find(c => c.id === 'c3').reverse) {
    await op('return audio clip forward', 'clip:reverse', 'clip.set',
      async () => step(page, 'forward', async () => (await field(page, 'Reverse')).click()),
      ['clip', 'set', '--clip', 'c3', '--reverse=false']);
    await selectInspector(page, 'clip', 'c3');
  }
  await op('set tuning target A4', 'clip:pitch-target', 'clip.set',
    async () => stepType(page, 'tune target', await field(page, 'Tune target (MIDI)'), 69),
    ['clip', 'set', '--clip', 'c3', '--pitchTarget', '69']);
  await selectInspector(page, 'clip', 'c3');
  await op('set tuning strength', 'clip:pitch-amount', 'clip.set',
    async () => stepType(page, 'tune strength', await field(page, 'Tune strength'), 0.5),
    ['clip', 'set', '--clip', 'c3', '--pitchAmount', '0.5']);
  await selectInspector(page, 'clip', 'c3');
  await op('tune to project scale', 'clip:pitch-mode', 'clip.set',
    () => step(page, 'tune mode', async () => choose(await field(page, 'Tune mode'), 'scale')),
    ['clip', 'set', '--clip', 'c3', '--pitchMode', 'scale']);
  await selectInspector(page, 'clip', 'c3');
  await op('override scale on clip', 'clip:pitch-scale', 'clip.set',
    () => step(page, 'clip scale', async () => choose(await field(page, 'Clip scale'), 'chromatic')),
    ['clip', 'set', '--clip', 'c3', '--pitchScale', 'chromatic']);
  await selectInspector(page, 'clip', 'c3');
  await op('set tuning region start', 'clip:tune-start', 'clip.set',
    async () => stepType(page, 'tune from', await field(page, 'Tune from (s)'), 0.2),
    ['clip', 'set', '--clip', 'c3', '--tuneStart', '0.2']);
  await selectInspector(page, 'clip', 'c3');
  await op('set tuning region end', 'clip:tune-end', 'clip.set',
    async () => stepType(page, 'tune to', await field(page, 'Tune to (s)'), 1.3),
    ['clip', 'set', '--clip', 'c3', '--tuneEnd', '1.3']);
  await selectInspector(page, 'clip', 'c3');
  await op('mark individual notes', 'clip:pitch-mode', 'clip.set',
    () => step(page, 'marker mode', async () => choose(await field(page, 'Tune mode'), 'markers')),
    ['clip', 'set', '--clip', 'c3', '--pitchMode', 'markers']);
  await selectInspector(page, 'clip', 'c3');
  await op('set note targets', 'clip:pitch-markers', 'clip.set',
    async () => stepType(page, 'pitch markers', await field(page, 'Pitch markers'), '0.45=63, 1.05=64'),
    ['clip', 'set', '--clip', 'c3', '--pitchMarkers', '[{"at":0.45,"target":63},{"at":1.05,"target":64}]']);
  await op('instrument type: pad', 'instrument:type', 'instrument.set', async () => { await selectInspector(page, 'track', 't1'); await step(page, 'type', async () => choose(await aria(page, 'Instrument type', '#inspector'), 'pad')); }, ['instrument', 'set', '--track', 't1', '--type', 'pad']);
  const presetName = await page.evaluate(() => [...document.querySelector('#inspector [aria-label="Preset"]').options].map(o => o.value).find(v => v && v.startsWith('pad/')));
  await op('instrument preset ' + presetName, 'instrument:preset', 'instrument.set', async () => step(page, 'preset', async () => choose(await aria(page, 'Preset', '#inspector'), presetName)), ['instrument', 'set', '--track', 't1', '--preset', presetName]);
  await both('automation', 'add-point', '--track', 't1', '--param', 'gain', '--beat', '0', '--value', '-6');
  await both('automation', 'add-point', '--track', 't1', '--param', 'gain', '--beat', '4', '--value', '0');
  await page.evaluate(() => { window.nm.S.autoLane = window.nm.S.autoLane || {}; window.nm.S.autoLane.t1 = 'gain'; window.nm.S.showAuto = true; });
  await op('delete automation point (right-click)', 'automation:delete-point', 'automation.remove-point', async () => {
    await page.evaluate(() => window.nm.refresh(true)); await sleep(200);
    const pt = await page.evaluateHandle(() => [...document.querySelectorAll('.nm-autosvg circle')].find(c => /^1:1:/.test(c.textContent) || c.getAttribute('cx') === '0'));
    await step(page, 'rmpt', () => pt.asElement().click({ button: 'right' }));
  }, ['automation', 'remove-point', '--track', 't1', '--param', 'gain', '--beat', '0']);
  await op('clear automation lane', 'automation:clear', 'automation.clear', async () => step(page, 'clr', async () => (await page.evaluateHandle(() => [...document.querySelectorAll('.nm-ahead button')].find(b => b.textContent.trim() === 'Clear'))).asElement().click()), ['automation', 'clear', '--track', 't1', '--param', 'gain']);
  await page.evaluate(() => { window.nm.S.autoLane.t1 = null; window.nm.refresh(true); }); await sleep(200);
  await both('section', 'add', '--name', 'Verse', '--start', '0', '--length', '8');
  let secId = (await ui()).sections.find(x => x.name === 'Verse').id;
  await op('remove section', 'arrange:remove-section', 'section.remove', async () => { await page.click(`.nm-section[data-id="${secId}"]`); await sleep(150); await step(page, 'rmsec', () => click(page, '#inspector button', 'Remove section')); }, ['section', 'remove', '--section', secId]);
  const mk = (await ui()).markers[0].id;
  await op('remove marker', 'timeline:remove-marker', 'marker.remove', async () => { await page.click(`.nm-marker[data-id="${mk}"]`); await sleep(150); await step(page, 'rmmk', () => click(page, '#inspector button', 'Remove marker')); }, ['marker', 'remove', '--marker', mk]);
  await op('remove tempo change', 'timeline:tempo-point-remove', 'tempo.remove-point', async () => { await page.evaluate(() => window.nm.select(null, null)); await sleep(150); await step(page, 'rmtp', async () => (await aria(page, 'Remove tempo change', '#inspector')).click()); },
    async () => ['tempo', 'remove-point', '--id', cliState().tempoPoints[0].id]);
  await both('track', 'add', '--kind', 'bus', '--name', 'Verb');
  const bus = (await ui()).tracks.find(t => t.name === 'Verb').id;
  await both('send', 'add', '--track', 't1', '--bus', bus, '--level', '-10');
  const sendId = (await ui()).tracks.find(t => t.id === 't1').sends[0].id;
  await op('remove send (mixer ×)', 'mixer:remove-send', 'send.remove', async () => { await view(page, 'mixer'); await step(page, 'rmsend', async () => (await page.$('#v-mixer [aria-label="Remove send"]')).click()); }, ['send', 'remove', '--send', sendId]);
  await both('track', 'add', '--kind', 'instrument', '--instrument', 'sampler', '--name', 'Smp');
  const smp2 = (await ui()).tracks.find(t => t.name === 'Smp').id;
  await both('zone', 'add', '--track', smp2, '--asset', 'a1', '--root', '60');
  const zid = (await ui()).tracks.find(t => t.id === smp2).instrument.zones[0].id;
  await view(page, 'arrange');
  await op('sampler zone gain −4 dB', 'sampler:zone-edit', 'zone.set', async () => {
    await selectInspector(page, 'track', smp2);
    const g = await page.evaluateHandle(() => [...document.querySelectorAll('#inspector .nm-zone label.nm-zf')].find(l => l.firstChild.textContent === 'gain dB').querySelector('input'));
    await g.asElement().evaluate(e => { let d = e.closest('details'); while (d) { d.open = true; d = d.parentElement.closest('details'); } e.scrollIntoView({ block: 'center' }); });
    await stepType(page, 'zgain', g.asElement(), -4);
  }, ['zone', 'set', '--track', smp2, '--zone', zid, '--gain', '-4']);
  await op('sampler zone velocity layer', 'sampler:zone-edit', 'zone.set', async () => {
    await selectInspector(page, 'track', smp2);
    const g = await page.evaluateHandle(() => [...document.querySelectorAll('#inspector .nm-zone label.nm-zf')].find(l => l.firstChild.textContent === 'velocity min').querySelector('input'));
    await g.asElement().evaluate(e => { let d = e.closest('details'); while (d) { d.open = true; d = d.parentElement.closest('details'); } e.scrollIntoView({ block: 'center' }); });
    await stepType(page, 'zvel', g.asElement(), 0.4);
  }, ['zone', 'set', '--track', smp2, '--zone', zid, '--vel-low', '0.4']);
  await op('remove sampler zone', 'sampler:zone-remove', 'zone.remove', async () => step(page, 'rmz', async () => (await aria(page, 'Remove zone', '#inspector')).click()), ['zone', 'remove', '--track', smp2, '--zone', zid]);
  await op('recording latency 25 ms', 'capture:latency', 'record.set-latency', async () => {
    await view(page, 'capture');
    const inp = await page.evaluateHandle(() => [...document.querySelectorAll('#v-capture label')].find(l => /Compensation ms/.test(l.textContent)).querySelector('input'));
    await inp.asElement().evaluate(e => { let d = e.closest('details'); while (d) { d.open = true; d = d.parentElement.closest('details'); } });
    await stepType(page, 'lat', inp.asElement(), 25);
  }, ['record', 'set-latency', '--ms', '25']);
  await op('delete user preset', 'instrument:delete-preset', 'preset.delete', async () => { await view(page, 'library'); await step(page, 'rmpre', async () => (await page.evaluateHandle(() => [...document.querySelectorAll('#v-library button')].find(b => b.textContent.trim() === 'Delete'))).asElement().click()); }, ['preset', 'delete', '--name', 'user/keys/dark-keys']);
  await view(page, 'arrange');
  await selectInspector(page, 'clip', 'c2'); await sleep(200);
  await page.click('.nm-clip[data-id="c2"]', { count: 2 });
  await page.waitForFunction(() => window.nm.S.editClip === 'c2' && document.querySelector('.nm-slabel')); await sleep(150);
  const g3 = await page.evaluate(() => window.nm.S.grid);
  await op('type a snare row (prompt)', 'steps:row', 'pattern.steps', async () => {
    page._nextPrompt = 'x...X...x...X...';
    const btn = (await page.evaluateHandle(() => [...document.querySelectorAll('#v-editor .nm-slabel')].find(e => /^snare$/i.test(e.firstChild.textContent.trim())).querySelectorAll('button')[1])).asElement();
    await step(page, 'row', () => btn.click());
    page._nextPrompt = undefined;
  }, () => ['pattern', 'steps', '--clip', 'c2', '--pitch', '38', '--steps', 'x...X...x...X...', '--grid', String(g3)]);
  await view(page, 'arrange');

  // ---- drag and drop a WAV onto the Take lane ----
  const wavB64 = fs.readFileSync(FIX).toString('base64');
  await op('drop WAV on a lane', 'timeline:drop-asset', 'asset.import + clip.add', async () => {
    const lane = (await page.evaluateHandle(() => document.querySelector('.nm-thead[data-id="t3"]').parentElement.querySelector('.nm-lane'))).asElement();
    const bb = await lane.boundingBox();
    // The timeline can extend beyond the viewport at desktop zoom.
    const right = await page.$eval('#v-arrange .nm-scroll', el => el.getBoundingClientRect().right);
    const dropX = Math.min(bb.x + bb.width * 0.6, right - 80);
    await step(page, 'drop', () => page.evaluate((b64, x, y) => {
      const bin = Uint8Array.from(atob(b64), c => c.charCodeAt(0));
      const dt = new DataTransfer();
      dt.items.add(new File([bin], 'hum-hook.wav', { type: 'audio/wav' }));
      const el = document.elementFromPoint(x, y).closest('.nm-lane');
      el.dispatchEvent(new DragEvent('dragover', { dataTransfer: dt, bubbles: true, clientX: x, clientY: y }));
      el.dispatchEvent(new DragEvent('drop', { dataTransfer: dt, bubbles: true, clientX: x, clientY: y }));
    }, wavB64, dropX, bb.y + bb.height / 2));
    await sleep(300);
  }, async () => {
    const st = await ui();
    const c = st.tracks.find(t => t.id === 't3').clips.at(-1);
    await cli('asset', 'import', '--path', FIX);
    return ['clip', 'add', '--track', 't3', '--asset', 'a1', '--start', String(c.start)];
  });

  const splitAudio = (await ui()).tracks.find(t => t.id === 't3').clips.at(-1);
  const splitBeat = Math.round((splitAudio.start + splitAudio.length / 2) * 1e6) / 1e6;
  await op('split audio at playhead', 'key:s', 'clip.split', async () => {
    await view(page, 'arrange');
    await selectInspector(page, 'clip', splitAudio.id);
    await page.evaluate(at => window.nm.seek(at), splitBeat);
    await step(page, 'split audio', () => press('s'));
  }, ['clip', 'split', '--ids', splitAudio.id, '--at', String(splitBeat)]);

  // ---- MIDI export bytes and import ----
  await view(page, 'export');
  const nameField = await page.$('#v-export input[name="name"]');
  await nameField.evaluate(e => { e.value = 'equiv'; });
  await click(page, '#v-export button', 'MIDI only');
  await sleep(600);
  await cli('midi', 'export', '--name', 'equiv.mid');
  const mu = fs.readFileSync(path.join(U, 'renders/equiv.mid')), mc = fs.readFileSync(path.join(C, 'renders/equiv.mid'));
  const midiSame = Buffer.compare(mu, mc) === 0;
  if (!midiSame) failed++;
  rows.push({ op: 'export MIDI', ui: 'export:midi', command: 'midi.export', ok: midiSame, note: `${mu.length} bytes, byte-identical: ${midiSame}` });
  console.log(`${midiSame ? 'ok  ' : 'FAIL'} export MIDI (byte compare, ${mu.length} bytes)`);
  await op('import MIDI file', 'library:import-midi', 'midi.import', async () => {
    await view(page, 'library');
    const input = await page.evaluateHandle(() => [...document.querySelectorAll('#v-library input[type=file]')].find(e => /mid/.test(e.accept)));
    await step(page, 'imp', () => input.asElement().uploadFile(path.join(C, 'renders/equiv.mid')));
  }, ['midi', 'import', '--path', path.join(C, 'renders/equiv.mid')]);

  // ---- render: export from both sides and compare the audio ----
  await view(page, 'export');
  await page.evaluate(() => { const f = document.querySelector('#v-export form'); f.elements.name.value = 'eq'; });
  await click(page, '#v-export button', 'Render');
  await page.waitForFunction(() => window.nm.S.lastExport && /eq$/.test(window.nm.S.lastExport.absFolder), { timeout: 60000 });
  const form = await page.evaluate(() => Object.fromEntries(new FormData(document.querySelector('#v-export form'))));
  const exportOptions = ['--rate', form.rate || '48000', '--bits', form.bits || '24', '--stems', form.stems || 'none', '--tail', form.tail || 'auto', '--tail-seconds', form.tailSeconds || '4'];
  await cli('render', 'export', '--name', 'eq', ...exportOptions);
  // The fixture's first two notes are already on D4 and F4. Move them
  // toward D#4 and E4 and require a real audio difference versus bypass.
  const control = path.join(ROOT, 'control');
  execFileSync('cp', ['-a', C, control]);
  await nmJSON(control, 'clip', 'set', '--clip', 'c3', '--pitchAmount', '0');
  await nmJSON(control, 'render', 'export', '--name', 'bypass', ...exportOptions);
  for (const dir of ['stems', 'stems-dry']) {
    const files = root => path.join(root, 'renders/eq', dir);
    for (const name of fs.readdirSync(files(C))) {
      if (!fs.readFileSync(path.join(files(C), name)).equals(fs.readFileSync(path.join(files(U), name)))) {
        throw new Error('stem differs: ' + name);
      }
    }
  }
  for (const root of [C, U]) {
    const asset = JSON.parse(fs.readFileSync(path.join(root, 'project.json'))).assets[0];
    if (!fs.readFileSync(path.join(root, asset.file)).equals(fs.readFileSync(FIX))) throw new Error('source changed');
  }
  const cmp = execFileSync('python3', ['-c', `
import wave,sys,struct
def rd(f):
  w=wave.open(f);n=w.getnframes();b=w.readframes(n);sw=w.getsampwidth();
  return b,sw,n
a=rd(sys.argv[1]);b=rd(sys.argv[2])
c=rd(sys.argv[3])
assert a[2]==c[2] and a[0]!=c[0], "marker bypass must change PCM without changing duration"
print(a[2],b[2],a[0]==b[0])`, path.join(U, 'renders/eq/mix.wav'), path.join(C, 'renders/eq/mix.wav'), path.join(control, 'renders/bypass/mix.wav')]).toString().trim().split(' ');
  const same = cmp[2] === 'True';
  if (!same) failed++;
  rows.push({ op: 'render export mix', ui: 'export:render', command: 'render.export', ok: same, note: `frames ${cmp[0]} vs ${cmp[1]}, byte-identical: ${same}` });
  console.log(`${same ? 'ok  ' : 'FAIL'} render export mix: frames ${cmp[0]} vs ${cmp[1]}, identical ${same}`);
} catch (e) {
  console.error('ERROR', e);
  failed++;
  await page.screenshot({ path: '/tmp/equiv-fail.png' }).catch(() => {});
} finally {
  const acts = await page.evaluate(() => globalThis.__nmActs || []).catch(() => []);
  await br.b.close().catch(() => {});
  await srv.stop();
  try {
    const hit = await import('./move-hit.mjs');
    acts.push(...hit.acts);
    rows.push({ op: 'move isolated hit and compare exports', ui: 'clip:move-hit', command: 'clip.move-hit', ok: true });
    rows.push({ op: 'clear hit move', ui: 'clip:clear-hit', command: 'clip.move-hit', ok: true });
  } catch (e) {
    failed++;
    rows.push({ op: 'isolated hit timing', command: 'clip.move-hit', ok: false, error: String(e) });
    console.error(e);
  }
  fs.writeFileSync(path.join(ROOT, 'equivalence-report.json'), JSON.stringify({ ok: failed === 0, failed, rows, uiActs: acts, errors: br.errors }, null, 1));
  console.log(`\n${rows.length} operations, ${failed} failed; page errors: ${br.errors.length}`); for (const e of br.errors) console.log("  " + e);
  process.exit(failed ? 1 : 0);
}

async function byTextIn(root, sel, text) {
  const h = await page.evaluateHandle((r, s, t) => [...document.querySelectorAll(`${r} ${s}`)].find(e => e.textContent.trim().startsWith(t)), root, sel, text);
  return h.asElement();
}
