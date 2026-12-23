import assert from 'node:assert/strict';
import fs from 'node:fs';
import { recordUI, nm, serve, browser, click, step, state } from './lib.mjs';

const dir = fs.mkdtempSync('/tmp/nm-launch-') + '/song';
await nm(['init', dir]);
const cmd = async (...args) => JSON.parse(await nm(['--json', '-C', dir, ...args])).result;
await cmd('track', 'add', '--instrument', 'keys');
await cmd('chord', 'add', '--name', 'Am7', '--start', '0', '--length', '2');
await cmd('chord', 'to-clip', '--track', 't1', '--style', 'arpeggio');
const srv = await serve(dir, 8650 + Math.floor(Math.random() * 100));
const { b, page, errors } = await browser();
try {
  await page.goto(srv.url);
  await page.waitForSelector('.nm-clip[data-id="c1"]');
  const open = async () => {
    await click(page, '#v-arrange button', 'Launcher');
    await page.waitForSelector('#launch[open]');
  };
  await open();
  await page.type('#launch input[aria-label="Row name"]', 'Keys');
  await page.select('#launch [name=t1]', 'c1');
  await step(page, 'save', () => click(page, '#launch button', 'Save row'));
  await cmd('audio', 'set', '--backend', 'null');
  await open();
  await page.select('#launch [aria-label="Launch grid"]', '0');
  await click(page, '#launch button', 'Launch');
  const active = await cmd('audio', 'status');
  assert.ok(active.playing && active.launched?.t1 === 'c1');
  await click(page, '#launch button', 'Return to arrangement');
  await new Promise(resolve => setTimeout(resolve, 200));
  assert.ok(!(await cmd('audio', 'status')).launched);
  await cmd('transport', 'stop');
  await cmd('audio', 'close');
  await step(page, 'write', () => click(page, '#launch button', 'Write clips'));
  assert.equal((await state(page)).tracks[0].clips.length, 2);
  await open();
  await step(page, 'remove', () => click(page, '#launch button', 'Remove row'));
  assert.deepEqual(errors, []);
  await recordUI(page);
} finally {
  await b.close();
  await srv.stop();
}
await cmd('undo');
await cmd('undo');
assert.equal(JSON.parse(fs.readFileSync(dir + '/project.json')).tracks[0].clips.length, 1);
console.log('Launcher row, native null output, arrangement return, write, remove and undo passed.');
