import assert from 'node:assert/strict';
import fs from 'node:fs';
import { nm, nmJSON, serve, browser, step, view, state, selectInspector } from './lib.mjs';

const dir = fs.mkdtempSync('/tmp/nm-creative-') + '/song';
await nm(['init', dir]);
const cmd = (...args) => nmJSON(dir, ...args);
await cmd('track', 'add', '--instrument', 'keys');
await cmd('clip', 'add', '--track', 't1', '--length', '4');
await cmd('note', 'add', '--clip', 'c1', '--pitch', '69', '--start', '0', '--length', '2');
const srv = await serve(dir, 8650 + Math.floor(Math.random() * 100));
const { b, page, errors } = await browser();
try {
  await page.goto(srv.url);
  await page.waitForFunction(() => window.nm?.S.p);
  await view(page, 'arrange');
  await selectInspector(page, 'track', 't1');
  for (const type of ['pitchshift','octaver','detune','granular','formant','comb','resonator','vocoder']) {
    await step(page, type, () => page.select('#inspector [aria-label="Add effect"]', type));
    assert.equal((await state(page)).tracks[0].inserts.at(-1).type, type);
  }
  assert.deepEqual(errors, []);
} finally {
  await b.close();
  await srv.stop();
}
const r = await cmd('master', 'analyze');
assert.ok(r.result.stats.lufsIntegrated > -90);
console.log('Insert controls and CLI render passed.');
