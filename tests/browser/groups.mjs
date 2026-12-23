import assert from 'node:assert/strict';
import fs from 'node:fs';
import { recordUI, nm, nmJSON, serve, browser, click, step, view, state } from './lib.mjs';

const dir = fs.mkdtempSync('/tmp/nm-groups-') + '/song';
await nm(['init', dir]);
const cmd = (...args) => nmJSON(dir, ...args);
await cmd('track', 'add', '--instrument', 'keys');
await cmd('track', 'add', '--kind', 'audio');
const srv = await serve(dir, 8650 + Math.floor(Math.random() * 100));
const { b, page, errors } = await browser();
try {
  await page.goto(srv.url);
  await page.waitForFunction(() => window.nm?.S.p);
  await view(page, 'mixer');
  const open = async () => {
    await click(page, '#v-mixer button', 'Groups and scenes');
    await page.waitForSelector('#mix-settings[open]');
  };
  const apply = label => step(page, label, () => click(page, '#mix-settings button', label));
  await open();
  await page.type('#mix-settings [aria-label=Name]', 'Band');
  await page.select('#mix-settings [aria-label=Members]', 't1', 't2');
  await apply('Create group');
  await open();
  await page.$eval('#mix-settings [aria-label="Group gain"]', el => { el.value = -6; });
  await apply('Update group');
  assert.equal((await state(page)).groups[0].gain, -6);
  await open();
  await page.type('#mix-settings [aria-label=Name]', 'Before');
  await apply('Save scene');
  await step(page, 'mute', () => page.click('#v-mixer .nm-strip[data-id=t1] button[aria-pressed]'));
  assert.equal((await state(page)).tracks[0].mute, true);
  await open();
  await apply('Recall scene');
  assert.equal((await state(page)).tracks[0].mute, false);
  await open();
  await apply('Remove scene');
  await open();
  await apply('Remove group');
  assert.ok(!(await state(page)).tracks[0].group);
  assert.deepEqual(errors, []);
  await recordUI(page);
} finally {
  await b.close();
  await srv.stop();
}
console.log('Mixer groups and scenes passed.');
