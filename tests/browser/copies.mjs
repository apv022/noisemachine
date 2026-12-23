import assert from 'node:assert/strict';
import fs from 'node:fs';
import { recordUI, nm, nmJSON, serve, browser, click, step, view, state, sleep } from './lib.mjs';

const dir = fs.mkdtempSync('/tmp/nm-copies-') + '/song';
await nm(['init', dir]);
const cmd = (...args) => nmJSON(dir, ...args);
await cmd('track', 'add', '--kind', 'audio');
await cmd('clip', 'generate', '--track', 't1', '--type', 'tone');
const srv = await serve(dir, 8650 + Math.floor(Math.random() * 100));
const { b, page, errors } = await browser();
try {
  await page.goto(srv.url);
  await page.waitForFunction(() => window.nm?.S.p);
  await view(page, 'library');
  const act = label => click(page, '#project-copies button', label);
  const setName = async name => page.$eval('#project-copies input', (el, value) => { el.value = value; }, name);
  await setName('First');
  await step(page, 'save', () => act('Save snapshot'));
  assert.ok((await state(page)).snapshots.First);
  const copy = async (label, name, result) => {
    await setName(name);
    await act(label);
    for (let i = 0; i < 100 && !fs.existsSync(dir + '/renders/' + result); i++) await sleep(50);
    await sleep(250);
    assert.ok(fs.existsSync(dir + '/renders/' + result));
  };
  await copy('Create ZIP', 'First', 'First.zip');
  await copy('Save a copy', 'Second', 'Second/project.json');
  await page.type('#project-copies [aria-label="Archive file"]', 'First.zip');
  await copy('Unpack into named copy', 'Third', 'Third/project.json');
  await step(page, 'remove', () => act('Remove snapshot'));
  assert.deepEqual(errors, []);
  await recordUI(page);
} finally {
  await b.close();
  await srv.stop();
}
for (const copy of ['Second', 'Third']) {
  const project = dir + '/renders/' + copy;
  await nmJSON(project, 'track', 'set', '--track', 't1', '--gain', '-8');
  await nmJSON(project, 'snapshot', 'restore', '--name', 'First');
  await nmJSON(project, 'render', 'export', '--name', 'test');
}
const mix = name => fs.readFileSync(dir + '/renders/' + name + '/renders/test/mix.wav');
assert.ok(mix('Second').equals(mix('Third')));
console.log('Snapshot, save as, ZIP and restored audio passed.');
