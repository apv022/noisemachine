import assert from 'node:assert/strict';
import fs from 'node:fs';
import { nm, nmJSON, serve, browser, click, view, state } from './lib.mjs';

const dir = fs.mkdtempSync('/tmp/nm-formats-') + '/song';
await nm(['init', dir]);
const cmd = (...args) => nmJSON(dir, ...args);
await cmd('track', 'add', '--instrument', 'keys');
await cmd('track', 'set', '--track', 't1', '--gain', '-8');
await cmd('chord', 'add', '--name', 'Am7', '--start', '0', '--length', '8');
await cmd('chord', 'to-clip', '--track', 't1', '--style', 'arpeggio');
const srv = await serve(dir, 8650 + Math.floor(Math.random() * 100));
const { b, page, errors } = await browser();
try {
  await page.goto(srv.url);
  await page.waitForFunction(() => window.nm?.S.p);
  await view(page, 'export');
  await page.waitForSelector('#v-export input[value="opus"]');
  await page.evaluate(() => {
    const f = document.querySelector('#v-export form');
    for (const box of f.querySelectorAll('input[name="formats"]')) box.checked = true;
    f.elements.name.value = 'all';
    f.elements.stems.value = 'both';
    f.elements.lufs.value = -14;
  });
  await click(page, '#v-export button', 'Render');
  await page.waitForFunction(() => window.nm.S.lastExport?.absFolder.endsWith('/all'));
  const result = await page.evaluate(() => window.nm.S.lastExport);
  assert.equal(result.files.length, 18);
  const mixes = result.files.filter(f => f.kind === 'mix');
  assert.equal(mixes.length, 6);
  for (const f of mixes) {
    console.log(f.path, f.stats.lufsIntegrated, f.stats.truePeakDbfs);
    assert.ok(Math.abs(f.stats.lufsIntegrated + 14) <= .3 && f.stats.truePeakDbfs <= -1);
  }
  await view(page, 'library');
  const input = await page.waitForSelector('input[accept*=".flac"][multiple]');
  await input.uploadFile(...mixes.map(f => dir + '/' + f.path));
  await page.waitForFunction(() => window.nm.S.p.assets.length === 6);
  await page.reload();
  await page.waitForFunction(() => window.nm?.S.p?.assets.length === 6);
  for (const a of (await state(page)).assets) {
    const f = mixes.find(f => f.path.endsWith('.' + a.file.split('.').pop()));
    assert.ok(fs.readFileSync(dir + '/' + a.file).equals(fs.readFileSync(dir + '/' + f.path)));
  }
  assert.deepEqual(errors, []);
} finally {
  await b.close();
  await srv.stop();
}
for (const a of JSON.parse(fs.readFileSync(dir + '/project.json')).assets) await cmd('asset', 'analyze', '--asset', a.id);
console.log('Six mixes, twelve stems, unchanged originals, reload and CLI analysis passed.');
