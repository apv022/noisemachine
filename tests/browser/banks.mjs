import assert from 'node:assert/strict';
import fs from 'node:fs';
import { execFileSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import { recordUI, nm, nmJSON, serve, browser, step, view, state } from './lib.mjs';

const dir = fs.mkdtempSync('/tmp/nm-banks-');
execFileSync('python3', [fileURLToPath(new URL('../../scripts/test-banks.py', import.meta.url)), dir]);
const cli = dir + '/cli', gui = dir + '/gui';
for (const project of [cli, gui]) await nm(['init', project]);
const cmd = (...args) => nmJSON(cli, ...args).then(r => r.result);
await assert.rejects(cmd('sampler', 'import', '--path', dir + '/invalid.zip'));
assert.equal((await cmd('state', 'get')).tracks.length, 0);
const srv = await serve(gui, 8620 + Math.floor(Math.random() * 80));
const { b, page, errors } = await browser();
try {
  await page.goto(srv.url);
  await page.waitForFunction(() => window.nm?.S.p);
  await view(page, 'library');
  for (const file of ['map.zip', 'kit.h2drumkit', 'tone.sf2']) {
    const input = await page.waitForSelector('[accept*=".sf2"]');
    await step(page, file, () => input.uploadFile(dir + '/' + file));
    const track = await cmd('sampler', 'import', '--path', dir + '/' + file);
    assert.deepEqual((await state(page)).tracks.at(-1).instrument, track.instrument);
  }
  const asset = (await state(page)).assets[0].id;
  page._nextPrompt = '8';
  await step(page, 'slice', () => page.evaluate(() => [...document.querySelectorAll('button')].find(x => x.textContent === 'Slice').click()));
  const slices = await cmd('sampler', 'slice', '--asset', asset, '--count', '8');
  assert.deepEqual((await state(page)).tracks.at(-1).instrument, slices.instrument);
  await cmd('undo');
  assert.equal((await cmd('state', 'get')).tracks.length, 3);
  for (const track of (await cmd('state', 'get')).tracks) {
    const clip = await cmd('clip', 'add', '--track', track.id, '--length', '2');
    await cmd('note', 'add', '--clip', clip.id, '--pitch', '69', '--start', '0', '--length', '1');
    assert.ok((await cmd('master', 'analyze')).stats.lufsIntegrated > -60);
    await cmd('track', 'set', '--track', track.id, '--mute');
  }
  assert.deepEqual(errors, []);
  await recordUI(page);
  console.log('SFZ, Hydrogen, SoundFont and slice controls matched CLI, undo and missing sample rejection passed.');
} finally {
  await b.close();
  await srv.stop();
}
