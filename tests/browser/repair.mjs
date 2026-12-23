import assert from 'node:assert/strict';
import fs from 'node:fs';
import { recordUI, nm, nmJSON, serve, browser, step, view, state, selectInspector } from './lib.mjs';
const dir = fs.mkdtempSync('/tmp/nm-repair-') + '/song';
await nm(['init', dir]);
const cmd = (...args) => nmJSON(dir, ...args);
await cmd('track', 'add', '--kind', 'audio');
await cmd('clip', 'generate', '--track', 't1', '--type', 'noise');
const srv = await serve(dir, 8700 + Math.floor(Math.random() * 100));
const { b, page, errors } = await browser();
try {
  await page.goto(srv.url);
  await page.waitForFunction(() => window.nm?.S.p);
  await view(page, 'arrange');
  await selectInspector(page, 'clip', 'c1');
  for (const [label, op] of [['Learn noise','learn'], ['Auto repair','auto'], ['Declip source','run']]) {
    await page.evaluate(text => [...document.querySelectorAll('#clip-levels button')].find(b => b.textContent === text).click(), label);
    await page.waitForFunction(name => window.__nmActs.some(([,command,ok]) => command === name && ok), {}, "repair." + op);
  }
  assert.ok((await state(page)).tracks[0].inserts[0].data.profile.length);
  await view(page, 'library');
  for (const label of ['Split stems', 'Karaoke']) {
    await step(page, label, () => page.evaluate(text => [...document.querySelectorAll('button')].find(b => b.textContent === text).click(), label));
  }
  await page.evaluate(() => [...document.querySelectorAll('button')].find(b => b.textContent === 'Estimate music').click());
  await page.waitForFunction(() => [...document.querySelectorAll('button')].some(b => b.textContent.includes(' attacks')));
  await step(page, 'beatbox', () => page.evaluate(() => [...document.querySelectorAll('button')].find(b => b.textContent === 'Beatbox to drums').click()));
  assert.ok((await state(page)).tracks.at(-1).clips[0].notes.length);
  const tracks = (await state(page)).tracks.slice(1, -1);
  assert.deepEqual(tracks.map(t => t.name), ['Vocals','Bass','Drums','Other','Karaoke']);
  assert.ok(tracks.every(t => t.mute));
  assert.deepEqual(errors, []);
  await recordUI(page);
} finally {
  await b.close();
  await srv.stop();
}
await cmd('undo');
await cmd('undo');
await cmd('undo');
assert.equal((await cmd('state', 'get')).result.tracks.length, 1);
assert.ok((await cmd('master', 'analyze')).result.stats.lufsIntegrated > -90);
console.log('Repair controls and CLI analysis passed.');
