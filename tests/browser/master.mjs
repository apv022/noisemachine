import assert from 'node:assert/strict';
import fs from 'node:fs';
import { nm, nmJSON, serve, browser, click, view } from './lib.mjs';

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
  await view(page, 'export');
  for (const action of ['Analyze mix', 'Analyze reference', 'Balance faders', 'Add style', 'Match reference', 'Auto master']) {
    await click(page, '#v-export button', action);
    await page.waitForFunction(label => label === 'Add style' ?
      document.querySelector('#v-export')?.textContent.includes('Style added.') :
      document.querySelector('#master-report')?.textContent.startsWith(label), {}, action);
    if (action === "Match reference") assert.match(await page.$eval("#master-report", el => el.textContent), /-16\.00 LUFS/);
    console.log(action, await page.evaluate(() => document.querySelector('#master-report')?.textContent));
  }
  assert.deepEqual(errors, []);
} finally {
  await b.close();
  await srv.stop();
}
const result = await cmd('master', 'analyze');
assert.ok(Math.abs(result.result.stats.lufsIntegrated + 14) <= .3);
assert.ok(result.result.stats.truePeakDbfs <= -1);
