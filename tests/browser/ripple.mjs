import assert from 'node:assert/strict';
import fs from 'node:fs';
import { recordUI, nm, nmJSON, serve, browser, click, step, state, selectInspector } from './lib.mjs';

const dir = fs.mkdtempSync('/tmp/nm-ripple-') + '/song';
await nm(['init', dir]);
const cmd = (...args) => nmJSON(dir, ...args);
await cmd('track', 'add', '--instrument', 'keys');
await cmd('chord', 'add', '--name', 'Am7', '--start', '0', '--length', '8');
await cmd('chord', 'to-clip', '--track', 't1', '--style', 'arpeggio');
await cmd('marker', 'add', '--name', 'Hook', '--beat', '5');
await cmd('track', 'add', '--kind', 'audio');
const srv = await serve(dir, 8650 + Math.floor(Math.random() * 100));
const { b, page, errors } = await browser();
try {
  await page.goto(srv.url);
  await page.waitForSelector('.nm-clip[data-id="c1"]');
  await selectInspector(page, 'track', 't2');
  await page.click('#generator summary');
  await page.select('#generator select', 'chirp');
  await step(page, 'generate', () => click(page, '#generator button', 'Generate clip'));
  assert.equal((await state(page)).tracks[1].clips[0].name, 'chirp');
  for (const mode of ['insert', 'cut']) {
    await click(page, '#v-arrange button', 'Ripple');
    await page.select('#ripple select', mode);
    await page.evaluate(() => {
      document.querySelector('#ripple [name=at]').value = 2;
      document.querySelector('#ripple [name=length]').value = 3;
    });
    await step(page, mode, () => click(page, '#ripple button', 'Apply to all tracks'));
    const p = await state(page);
    assert.equal(p.markers[0].beat, mode === 'insert' ? 8 : 5);
    assert.equal(p.tracks[0].clips[1].start, mode === 'insert' ? 5 : 2);
  }
  assert.deepEqual(errors, []);
  await recordUI(page);
} finally {
  await b.close();
  await srv.stop();
}
await cmd('undo');
await cmd('undo');
assert.equal(JSON.parse(fs.readFileSync(dir + '/project.json')).tracks[0].clips.length, 1);
console.log('Ripple insert, cut and undo passed.');
