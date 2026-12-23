import assert from 'node:assert/strict';
import fs from 'node:fs';
import { recordUI, nm, nmJSON, serve, browser, step, view, state, selectInspector } from './lib.mjs';

const dir = fs.mkdtempSync('/tmp/nm-creative-') + '/song';
await nm(['init', dir]);
const cmd = (...args) => nmJSON(dir, ...args);
await cmd('track', 'add', '--instrument', 'keys');
await cmd('clip', 'add', '--track', 't1', '--length', '4');
await cmd('note', 'add', '--clip', 'c1', '--pitch', '69', '--start', '0', '--length', '2');
const sets = [
  ['pitchshift','octaver','detune','granular','formant','comb','resonator','vocoder'],
  ['beatrepeat','stutter','reverser','tapestop','trancegate','stepfilter','lofi','radio'],
  ['amp','booster','fuzz','distortion','octavefuzz','wah','autowah','overdrive','cabinet'],
];
for (const set of sets.slice(1)) await cmd('track', 'add', '--instrument', 'keys');
await cmd('track', 'add', '--kind', 'audio');
await cmd('clip', 'generate', '--track', 't4', '--type', 'tone', '--hz', '440');
const srv = await serve(dir, 8650 + Math.floor(Math.random() * 100));
const { b, page, errors } = await browser();
try {
  await page.goto(srv.url);
  await page.waitForFunction(() => window.nm?.S.p);
  await view(page, 'arrange');
  for (const [j, effects] of sets.entries()) {
    await selectInspector(page, 'track', 't' + (j + 1));
    for (const type of effects) {
      await step(page, type, () => page.select('#inspector [aria-label="Add effect"]', type));
      assert.equal((await state(page)).tracks[j].inserts.at(-1).type, type);
    }
  }
  await step(page, 'IR', () => page.select('#inspector [aria-label="Effect asset ir"]', 'a1'));
  assert.equal((await state(page)).tracks[2].inserts.at(-1).assets.ir, 'a1');
  await selectInspector(page, 'track', 't1');
  await step(page, 'carrier', () => page.select('#inspector [aria-label="Key input for vocoder"]', 't4'));
  assert.equal((await state(page)).tracks[0].inserts.at(-1).sidechain, 't4');
  await page.$eval('[aria-label="Search vocoder presets"]', el => { el.closest("details").open = true; });
  await page.type('[aria-label="Search vocoder presets"]', 'robot');
  const fx = '[aria-label="Effect preset"]';
  await page.waitForFunction(sel => document.querySelectorAll(sel)[7].options.length === 2, {}, fx);
  await step(page, 'vocoder preset', () => page.evaluate(sel => {
    const el = document.querySelectorAll(sel)[7];
    el.value = 'vocoder/robot-bass';
    el.dispatchEvent(new Event('change'));
  }, fx));
  assert.equal((await state(page)).tracks[0].inserts[7].params.frequency, 55);
  for (const type of ['spectralblur','spectralfreeze','talkbox']) {
    await step(page, type, () => page.select('#inspector [aria-label="Add effect"]', type));
    assert.equal((await state(page)).tracks[0].inserts.at(-1).type, type);
  }
  await selectInspector(page, 'track', 't2');
  for (const type of ['eq','compressor']) {
    await step(page, type, () => page.select('#inspector [aria-label="Add effect"]', type));
    await page.waitForFunction(type => [...document.querySelectorAll('#inspector output.ui-hint')].some(el=>el.value.includes(type==='eq'?' Hz →':' dBFS →')), {}, type);
  }
  await view(page, 'library');
  await page.waitForFunction(() => [...document.querySelectorAll('button')].some(x => x.textContent === 'Tune meter'));
  await page.evaluate(() => [...document.querySelectorAll('button')].find(x => x.textContent === 'Tune meter').click());
  await page.waitForFunction(() => document.body.textContent.includes('A4 · 440.'));
  fs.writeFileSync(dir + '/input.nam', JSON.stringify({ architecture: 'Linear', config: { receptive_field: 1 }, weights: [0.25] }));
  const model = await page.waitForSelector('[accept=".nam"]');
  await step(page, 'import model', () => model.uploadFile(dir + '/input.nam'));
  await view(page, 'arrange');
  await selectInspector(page, 'track', 't4');
  await step(page, 'model effect', () => page.select('#inspector [aria-label="Add effect"]', 'nam'));
  await step(page, 'model slot', () => page.select('#inspector [aria-label="Effect asset model"]', 'a2'));
  assert.equal((await state(page)).tracks[3].inserts[0].assets.model, 'a2');
  assert.deepEqual(errors, []);
  await recordUI(page);
} finally {
  await b.close();
  await srv.stop();
}
const r = await cmd('master', 'analyze');
assert.ok(r.result.stats.lufsIntegrated > -90);
console.log('Insert controls and CLI render passed.');
