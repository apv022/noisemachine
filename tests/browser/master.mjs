import assert from 'node:assert/strict';
import fs from 'node:fs';
import { recordUI, nm, nmJSON, serve, browser, click, view } from './lib.mjs';

const dir = fs.mkdtempSync('/tmp/nm-master-') + '/song';
await nm(['init', dir]);
const cmd = (...args) => nmJSON(dir, ...args);
await cmd('track', 'add', '--instrument', 'keys');
await cmd('chord', 'add', '--name', 'Am7', '--start', '0', '--length', '8');
await cmd('chord', 'to-clip', '--track', 't1', '--style', 'arpeggio');
await cmd('render', 'export', '--name', 'ref', '--lufs', '-16');
await cmd('asset', 'import', '--path', dir + '/renders/ref/mix.wav');
const srv = await serve(dir, 8650 + Math.floor(Math.random() * 100));
const { b, page, errors } = await browser();
try {
  await page.goto(srv.url);
  await page.waitForFunction(() => window.nm?.S.p);
  await view(page, 'master');
  await click(page, '#v-master button', 'Analyze mix');
  await page.waitForSelector('#studio-master-report', { visible:true });
  assert.match(await page.$eval('#studio-master-report', el => el.textContent), /LUFS/);
  await view(page, 'export');
  for (const action of ['Analyze mix', 'Analyze reference', 'Balance faders', 'Add style', 'Match reference', 'Auto master']) {
    await click(page, '#v-export button', action);
    await page.waitForFunction(label => label === 'Add style' ?
      document.querySelector('#v-export')?.textContent.includes('Style added.') :
      document.querySelector('#master-report')?.textContent.startsWith(label), {}, action);
    if (action === "Match reference") assert.match(await page.$eval("#master-report", el => el.textContent), /-16\.00 LUFS/);
    console.log(action, await page.evaluate(() => document.querySelector('#master-report')?.textContent));
  }
  await click(page, '#v-export button', 'Meter history');
  await page.waitForSelector('#meter-panel');
  const times = await page.evaluate(() => {
    const slider = document.querySelector('#meter-panel input');
    const out = document.querySelector('#meter-panel output');
    const first = out.textContent;
    slider.value = slider.max;
    slider.dispatchEvent(new Event('input'));
    return [first, out.textContent];
  });
  assert.notEqual(...times);
  assert.equal(await page.$$eval('#meter-panel canvas', els => els.length), 3);
  await view(page, 'mixer');
  const openChains = async () => {
    await click(page, '#v-mixer button', 'Effect chains');
    await page.waitForSelector('#chains[open]');
  };
  await openChains();
  await page.select('#chains [name=track]', 'master');
  await page.type('#chains [name=name]', 'My stack');
  await click(page, '#chains button', 'Save chain');
  await page.waitForFunction(() => window.nm.S.p.userPresets.some(x => x.name === 'My stack'));
  await openChains();
  await page.select('#chains [name=chain]', 'My stack');
  await click(page, '#chains button', 'Append chain');
  await page.waitForFunction(() => window.nm.S.p.tracks[0].inserts.length === 6);
  await openChains();
  await page.select('#chains [name=chain]', 'My stack');
  await click(page, '#chains button', 'Remove saved chain');
  await page.waitForFunction(() => window.nm.S.p.userPresets.length === 0);
  assert.deepEqual(errors, []);
  await recordUI(page);
} finally {
  await b.close();
  await srv.stop();
}
await cmd('undo'); // remove
await cmd('undo'); // append
const result = await cmd('master', 'analyze');
assert.ok(Math.abs(result.result.stats.lufsIntegrated + 14) <= .3);
assert.ok(result.result.stats.truePeakDbfs <= -1);
