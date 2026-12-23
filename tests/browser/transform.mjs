// Independent pitch, duration and formants through the clip inspector.
import assert from 'node:assert/strict';
import fs from 'node:fs';
import { execFileSync } from 'node:child_process';
import { recordUI, nm, nmJSON, serve, browser, step, stepType, choose, field, selectInspector, click, view, state } from './lib.mjs';

const levels = process.argv.includes('--levels');
const comp = process.argv.includes('--comp');
const dir = fs.mkdtempSync('/tmp/nm-transform-');
const cli = dir + '/cli', ui = dir + '/ui', src = dir + '/voice.wav';
execFileSync('python3', ['-c', `
import wave, math, struct, sys
with wave.open(sys.argv[1],'wb') as f:
    f.setparams((1,2,48000,0,'NONE',''))
    f.writeframes(b''.join(struct.pack('<h', round(8000*math.sin(2*math.pi*220*i/48000))) for i in range(48000)))
`, src]);
await nm(['init', cli]);
const cmd = (...args) => nmJSON(cli, ...args);
await cmd('project', 'set', '--tempo', '120');
await cmd('track', 'add', '--kind', 'audio');
await cmd('asset', 'import', '--path', src);
await cmd('clip', 'add', '--track', 't1', '--asset', 'a1');
fs.cpSync(cli, ui, { recursive: true });
const clip = () => JSON.parse(fs.readFileSync(cli + '/project.json')).tracks[0].clips[comp ? 1 : 0];
if (levels) {
  for (const root of [cli, ui]) await nmJSON(root, 'clip', 'add', '--track', 't1', '--asset', 'a1', '--start', '1.5');
  await cmd('clip', 'set', '--clip', 'c1', '--gainPoints', '[{"at":0,"db":-6},{"at":1,"db":0}]');
  await cmd('clip', 'set', '--clip', 'c1', '--channelMode', 'mono');
  await cmd('clip', 'crossfade', '--clip', 'c1');
  assert.equal(clip().fadeOut, .25);
  await cmd('undo');
  assert.equal(clip().fadeOut, 0);
  await cmd('redo');
  for (const [mode, target] of [['rms', -18], ['lufs', -16]]) {
    await cmd('clip', 'normalize', '--clip', 'c1', '--mode', mode, '--target', String(target));
    assert.ok(Number.isFinite(clip().gain));
    await cmd('undo');
  }
  await cmd('clip', 'normalize', '--clip', 'c1', '--mode', 'peak', '--target', '-1');
  assert.ok(clip().gain > 11 && clip().gain < 14);
} else if (comp) {
  for (const root of [cli, ui]) await nmJSON(root, 'record', 'add-take', '--asset', 'a1', '--track', 't1');
  await cmd('warp', 'set', '--clip', 'c2', '--markers', '[{"src":0.5,"at":1.25}]');
  await cmd('clip', 'comp', '--clip', 'c2', '--parts', '[{"clip":"c1","from":0.5,"to":1}]');
} else {
  await cmd('clip', 'set', '--clip', 'c1', '--stretch', '1.5', '--semitones', '5', '--stretchMode', 'vocal', '--formant', '2');
  const edited = clip();
  assert.equal(edited.length, 3);
  await cmd('undo');
  assert.equal(clip().length, 2);
  await cmd('redo');
  assert.deepEqual(clip(), edited);
  await cmd('clip', 'trim', '--clip', 'c1', '--start', '0.75');
  assert.equal(clip().offset, 0.25);
  await cmd('undo');
  await cmd('clip', 'split', '--ids', 'c1', '--at', '1.5');
  assert.equal(JSON.parse(fs.readFileSync(cli + '/project.json')).tracks[0].clips[1].offset, 0.5);
  await cmd('undo');
}
const edited = clip();
await cmd('render', 'export', '--name', 'voice');
const srv = await serve(ui, 8400 + Math.floor(Math.random() * 100));
const { b, page, errors } = await browser();
try {
  await page.goto(srv.url);
  await page.waitForSelector('.nm-clip[data-id="c1"]');
  await selectInspector(page, 'clip', comp ? 'c2' : 'c1');
  if (levels) {
    const open = async () => {
      await page.waitForSelector('#clip-levels');
      await page.$eval('#clip-levels', e => { e.open = true; });
    };
    await open();
    await page.type('#clip-levels textarea', '0 -6\n1 0');
    await step(page, 'gain envelope', () => click(page, '#clip-levels button', 'Set gain points'));
    await open();
    await step(page, 'mono', () => page.select('#clip-levels [aria-label="Input channels"]', 'mono'));
    await open();
    await step(page, 'crossfade', () => click(page, '#clip-levels button', 'Crossfade next overlap'));
    await open();
    await step(page, 'peak', () => click(page, '#clip-levels button', 'Normalize clip'));
  } else if (comp) {
    await view(page, 'vocal');
    const lane = '#v-vocal .nm-takelane';
    await page.waitForSelector(lane + ' input');
    await page.$$eval(lane + ' input', ([from,to]) => {
      from.value = .5;
      to.value = 1;
    });
    await step(page, 'add take section', () => click(page, lane + ' button', 'Add section'));
    assert.deepEqual((await state(page)).tracks[0].clips[1].comp, edited.comp);
    await step(page, 'remove take section', () => click(page, '#v-vocal button', 'Remove c1'));
    assert.ok(!(await state(page)).tracks[0].clips[1].comp?.length);
    await view(page, 'arrange');
    await selectInspector(page, 'clip', 'c2');
    await stepType(page, 'Warp markers', await field(page, 'Warp markers'), '0.5=1.25');
    await stepType(page, 'Comp sections', await field(page, 'Comp sections'), 'c1 0.5-1');
  } else {
    for (const [label, value] of [['Duration ratio', 1.5], ['Pitch only', 5], ['Formant', 2]]) {
      await stepType(page, label, await field(page, label), value);
    }
    await step(page, 'vocal', async () => choose(await field(page, 'Stretch mode'), 'vocal'));
  }
  await page.reload();
  await page.waitForSelector('.nm-clip[data-id="c1"]');
  assert.deepEqual((await state(page)).tracks[0].clips[comp ? 1 : 0], edited);
  await view(page, 'export');
  await page.evaluate(() => { document.querySelector('#v-export form').elements.name.value = 'voice'; });
  await click(page, '#v-export button', 'Render');
  await page.waitForFunction(() => window.nm.S.lastExport?.absFolder.endsWith('/voice'));
  if (levels) {
    await view(page, 'arrange');
    await selectInspector(page, 'track', 't1');
    const print = label => step(page, label, () => click(page, '#track-print button', label));
    await print('Freeze');
    await page.reload();
    await page.waitForSelector('.nm-clip[data-id="c1"]');
    assert.ok((await state(page)).tracks[0].frozen);
    await selectInspector(page, 'track', 't1');
    await print('Unfreeze');
    await print('Join all clips');
    assert.equal((await state(page)).tracks[0].clips.length, 1);
    await print('Bounce');
    const tracks = (await state(page)).tracks;
    assert.ok(tracks[0].mute && tracks[1].clips.length === 1);
  }
  assert.deepEqual(errors, []);
  await recordUI(page);
} finally {
  await b.close();
  await srv.stop();
}
const mix = root => fs.readFileSync(root + '/renders/voice/mix.wav');
assert.ok(mix(cli).equals(mix(ui)), 'CLI and inspector renders differ');
console.log(levels ? 'Gain envelope, mono, crossfade and normalization match.' : comp ? 'Warp and comp inspector and CLI renders match.' : 'Inspector and CLI transforms match after undo, redo, reload and export.');
