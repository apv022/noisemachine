import assert from 'node:assert/strict';
import fs from 'node:fs';
import { recordUI, nm, nmJSON, serve, browser, step, view, state, selectInspector } from './lib.mjs';

const dir = fs.mkdtempSync('/tmp/nm-instruments-') + '/song';
await nm(['init', dir]);
const cmd = (...args) => nmJSON(dir, ...args);
await cmd('track', 'add', '--instrument', 'fm6');
await cmd('chord', 'add', '--name', 'Am7', '--start', '0', '--length', '4');
await cmd('chord', 'to-clip', '--track', 't1', '--style', 'arpeggio');
await cmd('track', 'add', '--kind', 'bus');
const single = Buffer.alloc(155);
single[134] = 31;
single.write('Glass', 145);
fs.writeFileSync(dir + '/voice.syx', single);
const srv = await serve(dir, 8650 + Math.floor(Math.random() * 100));
const { b, page, errors } = await browser();
try {
  await page.goto(srv.url);
  await page.waitForFunction(() => window.nm?.S.p);
  await view(page, 'library');
  fs.writeFileSync(dir + '/test.scl', 'Fifths\n2\n3/2\n2/1\n');
  const scale = await page.waitForSelector('[accept=".scl"]');
  await step(page, 'Scala', () => scale.uploadFile(dir + '/test.scl'));
  assert.equal((await state(page)).tuning.name, 'Fifths');
  await step(page, 'reset', () => page.evaluate(() => [...document.querySelectorAll('button')].find(b => b.textContent === 'Reset tuning').click()));
  assert.ok(!(await state(page)).tuning);
  const upload = await page.waitForSelector('[accept=".syx"]');
  await step(page, 'syx', () => upload.uploadFile(dir + '/voice.syx'));
  await view(page, 'arrange');
  await selectInspector(page, 'track', 't1');
  const preset = 'select[aria-label=Preset]';
  for (const name of ['user/fm6/01-Glass', 'fm6/morning']) {
    await page.waitForSelector(preset + ' option[value="' + name + '"]');
    await step(page, name, () => page.select(preset, name));
    assert.equal((await state(page)).tracks[0].instrument.preset, name);
  }
  await page.evaluate(() => [...document.querySelectorAll("#inspector label")].find(x => x.textContent.includes("Match preset levels")).querySelector("input").click());
  for (const type of ['organ','epiano','pluck','bell','strings','brass','choir','chip','sub808','mallet']) {
    await step(page, type, () => page.select('select[aria-label="Instrument type"]', type));
    const name = type + '/silver-trail';
    await page.waitForSelector(preset + ' option[value="' + name + '"]');
    await step(page, name, () => page.select(preset, name));
    assert.equal((await state(page)).tracks[0].instrument.preset, name);
  }
  await step(page, 'drums', () => page.select('select[aria-label="Instrument type"]', 'drumkit2'));
  await page.waitForSelector(preset + ' option[value="drumkit2/trap"]');
  await step(page, 'trap', () => page.select(preset, 'drumkit2/trap'));
  assert.ok(Math.abs((await state(page)).tracks[0].instrument.presetTrim + 9.89) < 0.02);
  await page.click('#drum-outputs summary');
  await step(page, 'kick bus', () => page.select('#drum-outputs [aria-label="kick output"]', 't2'));
  assert.equal((await state(page)).tracks[0].outputs.kick, 't2');
  await step(page, 'back to FM', () => page.select('select[aria-label="Instrument type"]', 'fm6'));
  assert.deepEqual(errors, []);
  await recordUI(page);
} finally {
  await b.close();
  await srv.stop();
}
const r = await cmd('master', 'analyze');
assert.ok(r.result.stats.lufsIntegrated > -60 && r.result.stats.truePeakDbfs < 0);
console.log('Bank import, preset selection and ten instruments and measured output passed.');
